package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/sovereign-workstation/sovereign-ai-gateway/internal/hasher"
	"github.com/sovereign-workstation/sovereign-ai-gateway/internal/mcp"
	"github.com/sovereign-workstation/sovereign-ai-gateway/internal/upstream"
)

// --- fakes ------------------------------------------------------------------

// fakeTokenizer records everything it was asked to scrub, so a test can assert
// on exactly what would have crossed the boundary.
type fakeTokenizer struct {
	mu           sync.Mutex
	tokenized    []string
	detokenized  []string
	mappings     map[string]string // plaintext -> surrogate
	failTokenize bool
	// failAfter, when > 0, lets that many Tokenize calls succeed and fails
	// the rest.
	failAfter int
	calls     int
	failDetok bool
	unhealthy bool
}

func newFakeTokenizer() *fakeTokenizer {
	return &fakeTokenizer{mappings: map[string]string{
		"alice@example.com":          "qmrxc@kzbtwjp.dvo",
		"db-prod-01.sovereign.local": "Kfjxpq-WN-Zbxr-73",
		"/srv/projects/secret.env":   "/srv/projects/xnpaqz.tzk",
	}}
}

func (f *fakeTokenizer) Tokenize(_ context.Context, _ string, text string) (string, error) {
	if f.failTokenize {
		return "", errors.New("llm-hasher unreachable")
	}
	f.mu.Lock()
	f.calls++
	if f.failAfter > 0 && f.calls > f.failAfter {
		f.mu.Unlock()
		return "", errors.New("llm-hasher unreachable")
	}
	f.tokenized = append(f.tokenized, text)
	f.mu.Unlock()

	out := text
	for plain, token := range f.mappings {
		out = strings.ReplaceAll(out, plain, token)
	}
	return out, nil
}

func (f *fakeTokenizer) Detokenize(_ context.Context, _ string, text string) (string, error) {
	if f.failDetok {
		return "", errors.New("llm-hasher unreachable")
	}
	f.mu.Lock()
	f.detokenized = append(f.detokenized, text)
	f.mu.Unlock()

	out := text
	for plain, token := range f.mappings {
		out = strings.ReplaceAll(out, token, plain)
	}
	return out, nil
}

// DetokenizePartial follows llm-hasher's contract: hold back a tail that
// could still become a surrogate, never cut through a complete one.
func (f *fakeTokenizer) DetokenizePartial(ctx context.Context, sessionID, text string) (string, string, error) {
	if f.failDetok {
		return "", "", errors.New("llm-hasher unreachable")
	}
	cut := len(text)
	for _, token := range f.mappings {
		for k := min(len(token), len(text)); k >= 1; k-- {
			if strings.HasSuffix(text, token[:k]) {
				cut = min(cut, len(text)-k)
				break
			}
		}
	}
	for moved := true; moved; {
		moved = false
		for _, token := range f.mappings {
			for from := 0; ; {
				i := strings.Index(text[from:], token)
				if i < 0 {
					break
				}
				if start, end := from+i, from+i+len(token); start < cut && end > cut {
					cut, moved = start, true
				}
				from += i + 1
			}
		}
	}
	released, err := f.Detokenize(ctx, sessionID, text[:cut])
	return released, text[cut:], err
}

func (f *fakeTokenizer) Tokens(context.Context, string) (hasher.TokenStats, error) {
	longest := 0
	for _, t := range f.mappings {
		if len(t) > longest {
			longest = len(t)
		}
	}
	return hasher.TokenStats{Count: len(f.mappings), MaxTokenBytes: longest}, nil
}

func (f *fakeTokenizer) Health(context.Context) error {
	if f.unhealthy {
		return errors.New("down")
	}
	return nil
}

func (f *fakeTokenizer) sawTokenized(substr string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, t := range f.tokenized {
		if strings.Contains(t, substr) {
			return true
		}
	}
	return false
}

// fakeProvider records the request it received, which is the payload that would
// have gone to the provider.
type fakeProvider struct {
	name       string
	needsCred  bool
	mu         sync.Mutex
	received   []upstream.Request
	credential string
	// responses are returned in order; the last one repeats.
	responses []*upstream.Response
	callCount int
	err       error
}

func (p *fakeProvider) Name() string             { return p.name }
func (p *fakeProvider) RequiresCredential() bool { return p.needsCred }

func (p *fakeProvider) next(req upstream.Request, credential string) (*upstream.Response, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.received = append(p.received, req)
	p.credential = credential
	if p.err != nil {
		return nil, p.err
	}
	idx := p.callCount
	p.callCount++
	if idx >= len(p.responses) {
		idx = len(p.responses) - 1
	}
	return p.responses[idx], nil
}

func (p *fakeProvider) Complete(_ context.Context, req upstream.Request, credential string) (*upstream.Response, error) {
	return p.next(req, credential)
}

func (p *fakeProvider) Stream(_ context.Context, req upstream.Request, credential string, onDelta upstream.DeltaFunc) (*upstream.Response, error) {
	resp, err := p.next(req, credential)
	if err != nil {
		return nil, err
	}
	// Emit the text a few bytes at a time, which is what makes a surrogate
	// straddle frames the way a real provider does.
	for i := 0; i < len(resp.Text); i += 3 {
		end := i + 3
		if end > len(resp.Text) {
			end = len(resp.Text)
		}
		if err := onDelta(resp.Text[i:end]); err != nil {
			return nil, err
		}
	}
	return resp, nil
}

func (p *fakeProvider) lastRequest() upstream.Request {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.received[len(p.received)-1]
}

func (p *fakeProvider) firstRequest() upstream.Request {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.received[0]
}

type fakeCredentials struct {
	value string
	err   error
}

func (f fakeCredentials) Resolve(context.Context, string) (string, error) {
	return f.value, f.err
}

// fakeToolServer stands in for the Filesystem MCP server subprocess.
type fakeToolServer struct {
	mu       sync.Mutex
	calls    []string
	args     []string
	response string
}

func (f *fakeToolServer) Name() string { return "filesystem" }

func (f *fakeToolServer) Tools() []mcp.Tool {
	return []mcp.Tool{{
		Name:        "read_file",
		Description: "Read a file from the sandbox",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}}}`),
	}}
}

func (f *fakeToolServer) CallTool(_ context.Context, name string, arguments json.RawMessage) (*mcp.ToolResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, name)
	f.args = append(f.args, string(arguments))
	return &mcp.ToolResult{Content: []mcp.ContentBlock{{Type: "text", Text: f.response}}}, nil
}

// --- harness ----------------------------------------------------------------

type harness struct {
	server *httptest.Server
	tok    *fakeTokenizer
	cloud  *fakeProvider
	local  *fakeProvider
	tools  *fakeToolServer
}

func newHarness(t *testing.T, cloudResponses, localResponses []*upstream.Response) *harness {
	t.Helper()

	h := &harness{
		tok:   newFakeTokenizer(),
		cloud: &fakeProvider{name: "anthropic", needsCred: true, responses: cloudResponses},
		local: &fakeProvider{name: "local", responses: localResponses},
		tools: &fakeToolServer{response: "contents read from disk"},
	}

	srv := New(Options{
		Router: &upstream.Router{
			CloudPrefixes: []string{"claude-"},
			Cloud:         h.cloud,
			Local:         h.local,
		},
		Tokenizer:            h.tok,
		Credentials:          fakeCredentials{value: "sk-ant-test"},
		CloudCredentialRef:   "env:TEST",
		ToolServers:          []ToolServer{h.tools},
		MaxToolIterations:    4,
		MaxBodyBytes:         1 << 20,
		TokenizationEnforced: true,
	})

	h.server = httptest.NewServer(srv.Handler())
	t.Cleanup(h.server.Close)
	return h
}

func (h *harness) post(t *testing.T, body string) (int, string) {
	t.Helper()
	resp, err := h.server.Client().Post(
		h.server.URL+"/v1/chat/completions", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(raw)
}

func textResponse(text string) *upstream.Response {
	return &upstream.Response{Text: text, StopReason: "end_turn"}
}

// --- tests ------------------------------------------------------------------

// The central guarantee: nothing sensitive reaches a cloud provider.
func TestCloudRequestIsTokenized(t *testing.T) {
	h := newHarness(t, []*upstream.Response{textResponse("Understood.")}, nil)

	status, body := h.post(t, `{
		"model":"claude-sonnet-5",
		"messages":[
			{"role":"system","content":"You maintain db-prod-01.sovereign.local"},
			{"role":"user","content":"Email alice@example.com about the outage"}
		]
	}`)
	if status != http.StatusOK {
		t.Fatalf("status %d: %s", status, body)
	}

	sent := h.cloud.lastRequest()
	if strings.Contains(sent.System, "db-prod-01.sovereign.local") {
		t.Errorf("the system prompt reached the provider unscrubbed: %q", sent.System)
	}
	if !strings.Contains(sent.System, "Kfjxpq-WN-Zbxr-73") {
		t.Errorf("the system prompt was not tokenized: %q", sent.System)
	}
	for _, m := range sent.Messages {
		if strings.Contains(m.Content, "alice@example.com") {
			t.Errorf("an email address reached the provider: %q", m.Content)
		}
	}
	if h.cloud.credential != "sk-ant-test" {
		t.Errorf("credential = %q, want the value from the store", h.cloud.credential)
	}
}

// The local path is the other half of the hybrid thesis: nothing leaves, so
// nothing is scrubbed, and the local model keeps the context that makes it
// useful for private work.
func TestLocalRequestIsNotTokenized(t *testing.T) {
	h := newHarness(t, nil, []*upstream.Response{textResponse("Done.")})

	status, body := h.post(t, `{
		"model":"qwen2.5-coder:32b",
		"messages":[{"role":"user","content":"Email alice@example.com about the outage"}]
	}`)
	if status != http.StatusOK {
		t.Fatalf("status %d: %s", status, body)
	}

	sent := h.local.lastRequest()
	if !strings.Contains(sent.Messages[0].Content, "alice@example.com") {
		t.Errorf("the local model was given scrubbed text: %q", sent.Messages[0].Content)
	}
	if h.tok.sawTokenized("alice@example.com") {
		t.Error("the local path called the tokenizer, which costs latency for no benefit")
	}
	if h.local.credential != "" {
		t.Errorf("an API key was resolved for the local daemon: %q", h.local.credential)
	}
}

// There must be no path that sends raw text when the tokenizer is unavailable.
func TestTokenizerFailureBlocksTheCloudRequest(t *testing.T) {
	h := newHarness(t, []*upstream.Response{textResponse("never sent")}, nil)
	h.tok.failTokenize = true

	status, body := h.post(t, `{
		"model":"claude-sonnet-5",
		"messages":[{"role":"user","content":"Email alice@example.com"}]
	}`)
	if status != http.StatusBadGateway {
		t.Fatalf("status %d, want 502: %s", status, body)
	}
	if len(h.cloud.received) != 0 {
		t.Fatal("the request reached the provider despite tokenization failing")
	}
	if !strings.Contains(body, "was not sent") {
		t.Errorf("the error should say the request was not sent: %s", body)
	}
}

func TestResponseIsDetokenized(t *testing.T) {
	h := newHarness(t, []*upstream.Response{
		textResponse("Contact qmrxc@kzbtwjp.dvo about Kfjxpq-WN-Zbxr-73."),
	}, nil)

	status, body := h.post(t, `{
		"model":"claude-sonnet-5",
		"messages":[{"role":"user","content":"who owns the db host?"}]
	}`)
	if status != http.StatusOK {
		t.Fatalf("status %d: %s", status, body)
	}
	if !strings.Contains(body, "alice@example.com") || !strings.Contains(body, "db-prod-01.sovereign.local") {
		t.Errorf("surrogates were not reverted for the developer: %s", body)
	}
}

// Showing surrogates while implying they are real values is worse than failing.
func TestDetokenizationFailureFailsTheRequest(t *testing.T) {
	h := newHarness(t, []*upstream.Response{textResponse("Contact qmrxc@kzbtwjp.dvo")}, nil)
	h.tok.failDetok = true

	status, body := h.post(t, `{
		"model":"claude-sonnet-5",
		"messages":[{"role":"user","content":"who?"}]
	}`)
	if status != http.StatusBadGateway {
		t.Fatalf("status %d, want 502: %s", status, body)
	}
	if strings.Contains(body, "qmrxc@kzbtwjp.dvo") {
		t.Error("an unreverted surrogate was returned to the client")
	}
}

// The C4's JSON-RPC Tool Interceptor: the model asks, the gateway executes
// locally, the result goes back on the next outbound request.
func TestToolLoopExecutesLocallyAndContinues(t *testing.T) {
	h := newHarness(t, []*upstream.Response{
		{
			StopReason: "tool_use",
			ToolCalls: []upstream.ToolCall{{
				ID:        "call_1",
				Name:      "filesystem__read_file",
				Arguments: json.RawMessage(`{"path":"/srv/projects/xnpaqz.tzk"}`),
			}},
		},
		textResponse("The file configures the service."),
	}, nil)

	status, body := h.post(t, `{
		"model":"claude-sonnet-5",
		"messages":[{"role":"user","content":"read the config"}]
	}`)
	if status != http.StatusOK {
		t.Fatalf("status %d: %s", status, body)
	}

	h.tools.mu.Lock()
	calls, args := append([]string(nil), h.tools.calls...), append([]string(nil), h.tools.args...)
	h.tools.mu.Unlock()

	if len(calls) != 1 || calls[0] != "read_file" {
		t.Fatalf("tool calls = %v, want one call to the un-namespaced read_file", calls)
	}
	// Arguments must be reverted before the tool runs, or it opens the wrong file.
	if !strings.Contains(args[0], "/srv/projects/secret.env") {
		t.Errorf("tool arguments were not reverted before execution: %s", args[0])
	}

	// The second turn must carry the tool result back.
	if len(h.cloud.received) != 2 {
		t.Fatalf("provider was called %d times, want 2", len(h.cloud.received))
	}
	second := h.cloud.lastRequest()
	var sawToolResult bool
	for _, m := range second.Messages {
		if m.Role == upstream.RoleTool && strings.Contains(m.Content, "contents read from disk") {
			sawToolResult = true
		}
	}
	if !sawToolResult {
		t.Error("the tool result was not fed back to the model")
	}
	if !strings.Contains(body, "configures the service") {
		t.Errorf("the final answer was not returned: %s", body)
	}
}

// A model that keeps asking for tools must not loop until the request times out.
func TestToolLoopIsBounded(t *testing.T) {
	looping := &upstream.Response{
		StopReason: "tool_use",
		ToolCalls: []upstream.ToolCall{{
			ID:        "call_n",
			Name:      "filesystem__read_file",
			Arguments: json.RawMessage(`{"path":"/srv/projects/a"}`),
		}},
	}
	h := newHarness(t, []*upstream.Response{looping}, nil)

	status, body := h.post(t, `{
		"model":"claude-sonnet-5",
		"messages":[{"role":"user","content":"loop forever"}]
	}`)
	if status != http.StatusBadGateway {
		t.Fatalf("status %d, want 502: %s", status, body)
	}
	if len(h.cloud.received) != 4 {
		t.Errorf("provider called %d times, want the 4-iteration cap", len(h.cloud.received))
	}
}

// A tool the gateway does not host belongs to the client, and must come back
// rather than being swallowed or errored.
func TestUnknownToolCallIsReturnedToTheClient(t *testing.T) {
	h := newHarness(t, []*upstream.Response{{
		StopReason: "tool_use",
		ToolCalls: []upstream.ToolCall{{
			ID:        "call_1",
			Name:      "client_side_tool",
			Arguments: json.RawMessage(`{"a":1}`),
		}},
	}}, nil)

	status, body := h.post(t, `{
		"model":"claude-sonnet-5",
		"messages":[{"role":"user","content":"use your own tool"}]
	}`)
	if status != http.StatusOK {
		t.Fatalf("status %d: %s", status, body)
	}
	if !strings.Contains(body, "client_side_tool") {
		t.Errorf("the client's own tool call was not returned: %s", body)
	}
	if !strings.Contains(body, `"finish_reason":"tool_calls"`) {
		t.Errorf("finish_reason should be tool_calls: %s", body)
	}
	h.tools.mu.Lock()
	defer h.tools.mu.Unlock()
	if len(h.tools.calls) != 0 {
		t.Error("the gateway executed a tool it does not host")
	}
}

// Results of tools the *client* ran arrive as role "tool" messages. They were
// skipped by tokenizeRequest and went to the provider raw.
func TestClientToolResultsAreTokenized(t *testing.T) {
	h := newHarness(t, []*upstream.Response{textResponse("ok")}, nil)

	status, body := h.post(t, `{
		"model":"claude-sonnet-5",
		"messages":[
			{"role":"user","content":"check the host"},
			{"role":"assistant","content":"","tool_calls":[{"id":"c1","type":"function",
				"function":{"name":"client_ssh","arguments":"{\"host\":\"db-prod-01.sovereign.local\"}"}}]},
			{"role":"tool","tool_call_id":"c1","content":"login as alice@example.com on db-prod-01.sovereign.local"}
		]
	}`)
	if status != http.StatusOK {
		t.Fatalf("status %d: %s", status, body)
	}

	sent := h.cloud.firstRequest()
	for _, m := range sent.Messages {
		if strings.Contains(m.Content, "alice@example.com") || strings.Contains(m.Content, "db-prod-01") {
			t.Errorf("raw %s message reached the provider: %q", m.Role, m.Content)
		}
		for _, c := range m.ToolCalls {
			if strings.Contains(string(c.Arguments), "db-prod-01") {
				t.Errorf("raw tool-call arguments reached the provider: %s", c.Arguments)
			}
			if !json.Valid(c.Arguments) {
				t.Errorf("tokenized arguments are not JSON: %s", c.Arguments)
			}
		}
	}
}

// A tool call handed back to the client must carry reverted arguments: the
// client runs it against real data, and a surrogate path opens the wrong file.
func TestClientToolCallArgumentsAreReverted(t *testing.T) {
	h := newHarness(t, []*upstream.Response{{
		StopReason: "tool_use",
		ToolCalls: []upstream.ToolCall{{
			ID:        "call_1",
			Name:      "client_side_tool",
			Arguments: json.RawMessage(`{"host":"Kfjxpq-WN-Zbxr-73"}`),
		}},
	}}, nil)

	status, body := h.post(t, `{
		"model":"claude-sonnet-5",
		"messages":[{"role":"user","content":"use your own tool"}]
	}`)
	if status != http.StatusOK {
		t.Fatalf("status %d: %s", status, body)
	}
	if strings.Contains(body, "Kfjxpq-WN-Zbxr-73") || !strings.Contains(body, "db-prod-01.sovereign.local") {
		t.Errorf("client tool-call arguments were not reverted: %s", body)
	}
}

// Everything a gateway-hosted tool returns is scrubbed before it goes out:
// error messages and confirmations echo reverted paths and values.
func TestHostedToolResultsAreTokenized(t *testing.T) {
	h := newHarness(t, []*upstream.Response{
		{
			StopReason: "tool_use",
			ToolCalls: []upstream.ToolCall{{
				ID: "call_1", Name: "filesystem__read_file",
				Arguments: json.RawMessage(`{"path":"/srv/projects/xnpaqz.tzk"}`),
			}},
		},
		textResponse("done"),
	}, nil)
	h.tools.response = "read_file failed: Cannot stat /srv/projects/secret.env (ENOENT)"

	if status, body := h.post(t, `{"model":"claude-sonnet-5","messages":[{"role":"user","content":"read it"}]}`); status != http.StatusOK {
		t.Fatalf("status %d: %s", status, body)
	}
	for _, m := range h.cloud.lastRequest().Messages {
		if m.Role == upstream.RoleTool && strings.Contains(m.Content, "/srv/projects/secret.env") {
			t.Errorf("a reverted path went back to the provider in a tool result: %q", m.Content)
		}
	}
}

// If the tool result cannot be tokenized, the loop stops rather than sending it.
func TestToolResultTokenizationFailureStopsTheLoop(t *testing.T) {
	h := newHarness(t, []*upstream.Response{
		{
			StopReason: "tool_use",
			ToolCalls: []upstream.ToolCall{{
				ID: "call_1", Name: "filesystem__read_file",
				Arguments: json.RawMessage(`{"path":"a"}`),
			}},
		},
		textResponse("never reached"),
	}, nil)
	// Let the prompt through, then fail on the tool result.
	h.tok.failAfter = 1

	status, _ := h.post(t, `{"model":"claude-sonnet-5","messages":[{"role":"user","content":"read it"}]}`)
	if status != http.StatusBadGateway {
		t.Errorf("status %d, want 502", status)
	}
	if n := len(h.cloud.received); n != 1 {
		t.Errorf("provider called %d times, want 1 — the unscrubbed result must not be sent", n)
	}
}

// "developer" is the newer OpenAI name for the system role.
func TestDeveloperRoleBecomesSystem(t *testing.T) {
	h := newHarness(t, []*upstream.Response{textResponse("ok")}, nil)
	if status, body := h.post(t, `{"model":"claude-sonnet-5","messages":[
		{"role":"developer","content":"be terse"},
		{"role":"user","content":"hi"}]}`); status != http.StatusOK {
		t.Fatalf("status %d: %s", status, body)
	}
	sent := h.cloud.firstRequest()
	if sent.System != "be terse" || len(sent.Messages) != 1 {
		t.Errorf("developer turn not folded into system: system=%q messages=%d", sent.System, len(sent.Messages))
	}
}

// Streaming must revert client-bound tool calls too.
func TestStreamingRevertsClientToolCalls(t *testing.T) {
	h := newHarness(t, []*upstream.Response{{
		Text:       "calling",
		StopReason: "tool_use",
		ToolCalls: []upstream.ToolCall{{
			ID: "call_1", Name: "client_side_tool",
			Arguments: json.RawMessage(`{"to":"qmrxc@kzbtwjp.dvo"}`),
		}},
	}}, nil)

	resp, err := h.server.Client().Post(h.server.URL+"/v1/chat/completions", "application/json",
		strings.NewReader(`{"model":"claude-sonnet-5","stream":true,"messages":[{"role":"user","content":"mail her"}]}`))
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	if strings.Contains(string(raw), "qmrxc@kzbtwjp.dvo") || !strings.Contains(string(raw), "alice@example.com") {
		t.Errorf("streamed tool call not reverted: %s", raw)
	}
}

// The whole streaming path, with the surrogate deliberately split across frames.
func TestStreamingRevertsSurrogates(t *testing.T) {
	h := newHarness(t, []*upstream.Response{
		textResponse("You should email qmrxc@kzbtwjp.dvo about the host Kfjxpq-WN-Zbxr-73 before Friday."),
	}, nil)

	resp, err := h.server.Client().Post(h.server.URL+"/v1/chat/completions", "application/json",
		strings.NewReader(`{
			"model":"claude-sonnet-5",
			"stream":true,
			"messages":[{"role":"user","content":"who do I contact?"}]
		}`))
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if got := resp.Header.Get("content-type"); got != "text/event-stream" {
		t.Errorf("content-type = %q", got)
	}

	raw, _ := io.ReadAll(resp.Body)
	assembled := assembleSSE(t, string(raw))

	if !strings.Contains(assembled, "alice@example.com") {
		t.Errorf("surrogate not reverted in the stream: %q", assembled)
	}
	if !strings.Contains(assembled, "db-prod-01.sovereign.local") {
		t.Errorf("hostname surrogate not reverted in the stream: %q", assembled)
	}
	if strings.Contains(assembled, "qmrxc@") || strings.Contains(assembled, "Kfjxpq-") {
		t.Errorf("a surrogate leaked to the client: %q", assembled)
	}
	if !strings.HasSuffix(assembled, "before Friday.") {
		t.Errorf("the tail of the stream was lost: %q", assembled)
	}
	if !strings.Contains(string(raw), "data: [DONE]") {
		t.Error("the stream did not terminate with [DONE]")
	}
}

// Multi-modal content cannot be scanned, so it must be refused rather than
// forwarded around the boundary.
func TestNonTextContentIsRefused(t *testing.T) {
	h := newHarness(t, []*upstream.Response{textResponse("never sent")}, nil)

	status, body := h.post(t, `{
		"model":"claude-sonnet-5",
		"messages":[{"role":"user","content":[
			{"type":"text","text":"what is this?"},
			{"type":"image_url","image_url":{"url":"data:image/png;base64,AAAA"}}
		]}]
	}`)
	if status != http.StatusBadRequest {
		t.Fatalf("status %d, want 400: %s", status, body)
	}
	if len(h.cloud.received) != 0 {
		t.Error("unscannable content reached the provider")
	}
}

func TestStructuredTextContentIsAccepted(t *testing.T) {
	h := newHarness(t, []*upstream.Response{textResponse("ok")}, nil)

	status, body := h.post(t, `{
		"model":"claude-sonnet-5",
		"messages":[{"role":"user","content":[{"type":"text","text":"mail alice@example.com"}]}]
	}`)
	if status != http.StatusOK {
		t.Fatalf("status %d: %s", status, body)
	}
	sent := h.cloud.firstRequest()
	if strings.Contains(sent.Messages[0].Content, "alice@example.com") {
		t.Error("text parts were forwarded unscrubbed")
	}
}

func TestCredentialFailureBlocksTheRequest(t *testing.T) {
	h := &harness{
		tok:   newFakeTokenizer(),
		cloud: &fakeProvider{name: "anthropic", needsCred: true, responses: []*upstream.Response{textResponse("x")}},
		tools: &fakeToolServer{},
	}
	srv := New(Options{
		Router:               &upstream.Router{CloudPrefixes: []string{"claude-"}, Cloud: h.cloud},
		Tokenizer:            h.tok,
		Credentials:          fakeCredentials{err: errors.New("no such credential")},
		CloudCredentialRef:   "file:/nope",
		MaxBodyBytes:         1 << 20,
		TokenizationEnforced: true,
	})
	h.server = httptest.NewServer(srv.Handler())
	defer h.server.Close()

	status, body := h.post(t, `{"model":"claude-sonnet-5","messages":[{"role":"user","content":"hi"}]}`)
	if status != http.StatusBadGateway {
		t.Fatalf("status %d, want 502: %s", status, body)
	}
	if len(h.cloud.received) != 0 {
		t.Error("an unauthenticated request was sent upstream")
	}
}

func TestValidation(t *testing.T) {
	h := newHarness(t, []*upstream.Response{textResponse("x")}, nil)

	if status, _ := h.post(t, `not json`); status != http.StatusBadRequest {
		t.Errorf("malformed body: status %d, want 400", status)
	}
	if status, _ := h.post(t, `{"messages":[{"role":"user","content":"hi"}]}`); status != http.StatusBadRequest {
		t.Errorf("missing model: status %d, want 400", status)
	}
	if status, _ := h.post(t, `{"model":"claude-sonnet-5","messages":[]}`); status != http.StatusBadRequest {
		t.Errorf("empty messages: status %d, want 400", status)
	}
}

// The tools endpoint is how an operator confirms the MCP subprocess came up.
func TestToolsEndpointListsNamespacedTools(t *testing.T) {
	h := newHarness(t, nil, nil)

	resp, err := h.server.Client().Get(h.server.URL + "/v1/tools")
	if err != nil {
		t.Fatalf("GET /v1/tools: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	var body struct {
		Count int      `json:"count"`
		Tools []string `json:"tools"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Count != 1 || body.Tools[0] != "filesystem__read_file" {
		t.Errorf("tools = %+v, want [filesystem__read_file]", body.Tools)
	}
}

// In enforcing mode a gateway with no tokenizer can serve no cloud traffic, so
// it must not report itself ready.
func TestReadyzFailsWithoutTheTokenizer(t *testing.T) {
	h := newHarness(t, nil, nil)
	h.tok.unhealthy = true

	resp, err := h.server.Client().Get(h.server.URL + "/readyz")
	if err != nil {
		t.Fatalf("GET /readyz: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503", resp.StatusCode)
	}
}

// assembleSSE concatenates the content deltas of a chat.completion.chunk stream.
func assembleSSE(t *testing.T, raw string) string {
	t.Helper()
	var out strings.Builder
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" || payload == "[DONE]" {
			continue
		}
		var chunk chatChunk
		if err := json.Unmarshal([]byte(payload), &chunk); err != nil {
			continue
		}
		for _, c := range chunk.Choices {
			if c.Delta != nil {
				out.WriteString(c.Delta.Content)
			}
		}
	}
	return out.String()
}

// --- /v1/models -------------------------------------------------------------

// listingProvider is a local provider that can report its catalogue.
type listingProvider struct {
	*fakeProvider
	ids []string
	err error
}

func (p *listingProvider) ListModels(context.Context) ([]string, error) { return p.ids, p.err }

func modelsServer(t *testing.T, local upstream.Provider, enabled bool) *httptest.Server {
	t.Helper()
	srv := New(Options{
		Router: &upstream.Router{
			CloudPrefixes: []string{"claude-"},
			Cloud:         &fakeProvider{name: "anthropic", needsCred: true},
			Local:         local,
		},
		Tokenizer:            newFakeTokenizer(),
		Credentials:          fakeCredentials{value: "sk-ant-test"},
		TokenizationEnforced: true,
		ListLocalModels:      enabled,
		LocalModelsHide:      []string{"embed", "-base"},
		MaxBodyBytes:         1 << 20,
	})
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts
}

func modelIDs(t *testing.T, ts *httptest.Server) []string {
	t.Helper()
	resp, err := ts.Client().Get(ts.URL + "/v1/models")
	if err != nil {
		t.Fatalf("GET /v1/models: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var body struct {
		Object string `json:"object"`
		Data   []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Object != "list" {
		t.Errorf("object = %q, want list", body.Object)
	}
	ids := []string{}
	for _, m := range body.Data {
		ids = append(ids, m.ID)
	}
	return ids
}

func TestModelsStaysEmptyUnlessEnabled(t *testing.T) {
	local := &listingProvider{fakeProvider: &fakeProvider{name: "local"}, ids: []string{"qwen3.8:27b"}}
	if got := modelIDs(t, modelsServer(t, local, false)); len(got) != 0 {
		t.Errorf("models = %v with listing disabled, want none", got)
	}
}

func TestModelsListsLocalChatModelsOnly(t *testing.T) {
	local := &listingProvider{fakeProvider: &fakeProvider{name: "local"}, ids: []string{
		"qwen3.8:27b", "nomic-embed-text:latest", "qwen2.5-coder:1.5b-base",
		"claude-impostor:latest", "gemma4:26b",
	}}
	got := modelIDs(t, modelsServer(t, local, true))
	want := []string{"gemma4:26b", "qwen3.8:27b"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("models = %v, want %v (embedding, base and cloud-prefixed names excluded, sorted)", got, want)
	}
}

// A dead daemon must produce an empty list, not an error body a client might
// mistake for a model.
func TestModelsFailsClosedWhenTheDaemonIsDown(t *testing.T) {
	local := &listingProvider{fakeProvider: &fakeProvider{name: "local"}, err: errors.New("connection refused")}
	if got := modelIDs(t, modelsServer(t, local, true)); len(got) != 0 {
		t.Errorf("models = %v on listing error, want none", got)
	}
}

func TestModelsEmptyWhenLocalProviderCannotList(t *testing.T) {
	if got := modelIDs(t, modelsServer(t, &fakeProvider{name: "local"}, true)); len(got) != 0 {
		t.Errorf("models = %v, want none", got)
	}
}
