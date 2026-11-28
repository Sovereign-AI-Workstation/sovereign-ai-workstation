package api

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sovereign-workstation/llm-hasher/internal/analyzer"
	"github.com/sovereign-workstation/llm-hasher/internal/pipeline"
	"github.com/sovereign-workstation/llm-hasher/internal/tokenizer"
	"github.com/sovereign-workstation/llm-hasher/internal/vault"
)

func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()

	tok, err := tokenizer.New([]byte("0123456789abcdef0123456789abcdef"), tokenizer.StylePreserving)
	if err != nil {
		t.Fatalf("tokenizer.New: %v", err)
	}
	key, _ := hex.DecodeString("00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff")
	store, err := vault.Open(vault.Options{
		Path:    filepath.Join(t.TempDir(), "vault.db"),
		Key:     key,
		TTL:     time.Hour,
		Deriver: tok,
	})
	if err != nil {
		t.Fatalf("vault.Open: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	pipe := pipeline.New(analyzer.NewChain(0.4, nil, nil, analyzer.NewRegexAnalyzer()), store)
	srv := New(Options{Pipeline: pipe, Vault: store, MaxBodyBytes: 1 << 20})

	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts
}

func post(t *testing.T, ts *httptest.Server, path, body string) (int, map[string]any) {
	t.Helper()
	resp, err := ts.Client().Post(ts.URL+path, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	defer func() { _ = resp.Body.Close() }()

	raw, _ := io.ReadAll(resp.Body)
	var decoded map[string]any
	_ = json.Unmarshal(raw, &decoded)
	return resp.StatusCode, decoded
}

// This is the exact contract the Filesystem MCP server's
// TokenizationInterceptClient sends and expects. If it changes, that client
// fails closed and every file read stops working.
func TestMcpClientContract(t *testing.T) {
	ts := newTestServer(t)

	status, body := post(t, ts, "/v1/tokenize",
		`{"text":"AWS_ACCESS_KEY_ID=AKIAIOSFODNN7EXAMPLE","session_id":"mcp-1"}`)
	if status != http.StatusOK {
		t.Fatalf("tokenize returned %d: %+v", status, body)
	}

	text, ok := body["text"].(string)
	if !ok {
		t.Fatalf("response has no string \"text\" field: %+v", body)
	}
	if strings.Contains(text, "AKIAIOSFODNN7EXAMPLE") {
		t.Errorf("secret survived: %q", text)
	}
	if body["session_id"] != "mcp-1" {
		t.Errorf("session_id not echoed: %+v", body["session_id"])
	}

	entities, ok := body["entities"].([]any)
	if !ok || len(entities) != 1 {
		t.Fatalf("want 1 entity, got %+v", body["entities"])
	}
	first, _ := entities[0].(map[string]any)
	if first["entity_type"] != "AWS_ACCESS_KEY_ID" {
		t.Errorf("entity_type = %v", first["entity_type"])
	}
	// The response must never carry the plaintext it just removed.
	rawResponse, _ := json.Marshal(body)
	if strings.Contains(string(rawResponse), "AKIAIOSFODNN7EXAMPLE") {
		t.Error("the tokenize response leaks the plaintext it removed")
	}

	status, body = post(t, ts, "/v1/detokenize",
		`{"text":`+jsonString(text)+`,"session_id":"mcp-1"}`)
	if status != http.StatusOK {
		t.Fatalf("detokenize returned %d: %+v", status, body)
	}
	if got, _ := body["text"].(string); !strings.Contains(got, "AKIAIOSFODNN7EXAMPLE") {
		t.Errorf("detokenize did not restore the key: %q", got)
	}
}

func TestSessionIdDefaults(t *testing.T) {
	ts := newTestServer(t)
	status, body := post(t, ts, "/v1/tokenize", `{"text":"hello"}`)
	if status != http.StatusOK {
		t.Fatalf("status %d: %+v", status, body)
	}
	if body["session_id"] != "default" {
		t.Errorf("session_id = %v, want \"default\"", body["session_id"])
	}
}

func TestRejectsMalformedBody(t *testing.T) {
	ts := newTestServer(t)
	if status, _ := post(t, ts, "/v1/tokenize", `not json`); status != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", status)
	}
	if status, _ := post(t, ts, "/v1/tokenize", `{"txt":"typo"}`); status != http.StatusBadRequest {
		t.Errorf("unknown field should be rejected, got %d", status)
	}
}

func TestRejectsOversizedBody(t *testing.T) {
	ts := newTestServer(t)
	huge := `{"text":"` + strings.Repeat("a", 2<<20) + `"}`
	status, _ := post(t, ts, "/v1/tokenize", huge)
	if status != http.StatusRequestEntityTooLarge {
		t.Errorf("status = %d, want 413", status)
	}
}

func TestWrongMethodIsRejected(t *testing.T) {
	ts := newTestServer(t)
	resp, err := ts.Client().Get(ts.URL + "/v1/tokenize")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("status = %d, want 405", resp.StatusCode)
	}
}

func TestHealthAndReadiness(t *testing.T) {
	ts := newTestServer(t)

	for _, path := range []string{"/healthz", "/readyz"} {
		resp, err := ts.Client().Get(ts.URL + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Errorf("%s returned %d", path, resp.StatusCode)
		}
	}
}

// Readiness must fail loudly whenever a configured detector is down. The
// chain fails closed, so /v1/tokenize is refusing every request; a 200
// "degraded, regex only" answer described a fallback that never existed.
func TestReadyzFailsWhenPresidioIsDown(t *testing.T) {
	tok, _ := tokenizer.New([]byte("0123456789abcdef0123456789abcdef"), tokenizer.StylePreserving)
	key, _ := hex.DecodeString("00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff")
	store, err := vault.Open(vault.Options{
		Path: filepath.Join(t.TempDir(), "vault.db"), Key: key, TTL: time.Hour, Deriver: tok,
	})
	if err != nil {
		t.Fatalf("vault.Open: %v", err)
	}
	defer func() { _ = store.Close() }()

	pipe := pipeline.New(analyzer.NewChain(0.4, nil, nil, analyzer.NewRegexAnalyzer(), failingAnalyzer{}), store)
	srv := New(Options{Pipeline: pipe, Vault: store, Presidio: downChecker{}, MaxBodyBytes: 1 << 20})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	resp, err := ts.Client().Get(ts.URL + "/readyz")
	if err != nil {
		t.Fatalf("GET /readyz: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503", resp.StatusCode)
	}

	// And the claim readiness makes is the one tokenize honours.
	if status, _ := post(t, ts, "/v1/tokenize", `{"text":"hello Alice"}`); status != http.StatusBadGateway {
		t.Errorf("tokenize with Presidio down returned %d, want 502", status)
	}
}

type failingAnalyzer struct{}

func (failingAnalyzer) Name() string { return "presidio" }
func (failingAnalyzer) Analyze(context.Context, string) ([]analyzer.Span, error) {
	return nil, context.DeadlineExceeded
}

// The gateway's sliding window sends each stream fragment with "partial":
// the reverted prefix comes back in text, the held tail in pending, and the
// two concatenate to the one-shot answer.
func TestPartialDetokenize(t *testing.T) {
	ts := newTestServer(t)

	status, tok := post(t, ts, "/v1/tokenize", `{"text":"mail alice@example.com now","session_id":"s1"}`)
	if status != http.StatusOK {
		t.Fatalf("tokenize failed with %d", status)
	}
	tokenized := tok["text"].(string)
	surrogate := tokenized[len("mail ") : len(tokenized)-len(" now")]

	// Cut the stream inside the surrogate.
	frame := "mail " + surrogate[:5]
	body, _ := json.Marshal(map[string]any{"text": frame, "session_id": "s1", "partial": true})
	status, part := post(t, ts, "/v1/detokenize", string(body))
	if status != http.StatusOK {
		t.Fatalf("partial detokenize failed with %d", status)
	}
	if part["text"] != "mail " || part["pending"] != surrogate[:5] {
		t.Errorf("partial = %+v, want text %q and pending %q", part, "mail ", surrogate[:5])
	}

	rest := part["pending"].(string) + surrogate[5:] + " now"
	body, _ = json.Marshal(map[string]any{"text": rest, "session_id": "s1"})
	_, final := post(t, ts, "/v1/detokenize", string(body))
	if got := part["text"].(string) + final["text"].(string); got != "mail alice@example.com now" {
		t.Errorf("reassembled %q", got)
	}

	// A non-partial response carries no pending field at all.
	if _, ok := final["pending"]; ok {
		t.Error("non-partial response carries a pending field")
	}
}

type downChecker struct{}

func (downChecker) Health(context.Context) error { return context.DeadlineExceeded }

// The gateway sizes its streaming window from this endpoint; if max_token_bytes
// is wrong, a surrogate split across two SSE frames is never rejoined.
func TestTokensEndpoint(t *testing.T) {
	ts := newTestServer(t)

	if status, _ := post(t, ts, "/v1/tokenize",
		`{"text":"key AKIAIOSFODNN7EXAMPLE mail alice@example.com","session_id":"s1"}`); status != http.StatusOK {
		t.Fatalf("tokenize failed with %d", status)
	}

	resp, err := ts.Client().Get(ts.URL + "/v1/tokens?session_id=s1")
	if err != nil {
		t.Fatalf("GET /v1/tokens: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	var body struct {
		Count    int      `json:"count"`
		MaxBytes int      `json:"max_token_bytes"`
		Tokens   []string `json:"tokens"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Count != 2 {
		t.Errorf("count = %d, want 2", body.Count)
	}
	longest := 0
	for _, tk := range body.Tokens {
		if len(tk) > longest {
			longest = len(tk)
		}
	}
	if body.MaxBytes != longest {
		t.Errorf("max_token_bytes = %d, but the longest token is %d bytes", body.MaxBytes, longest)
	}
}

func TestStatsEndpoint(t *testing.T) {
	ts := newTestServer(t)
	if status, _ := post(t, ts, "/v1/tokenize",
		`{"text":"mail alice@example.com","session_id":"s1"}`); status != http.StatusOK {
		t.Fatalf("tokenize failed with %d", status)
	}

	resp, err := ts.Client().Get(ts.URL + "/v1/stats")
	if err != nil {
		t.Fatalf("GET /v1/stats: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	var stats vault.Stats
	if err := json.NewDecoder(resp.Body).Decode(&stats); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if stats.Live != 1 || stats.ByType["EMAIL_ADDRESS"] != 1 {
		t.Errorf("stats = %+v", stats)
	}
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
