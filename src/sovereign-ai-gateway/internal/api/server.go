// Package api is the gateway's HTTP surface and the place the sovereignty
// boundary is actually enforced.
//
// One handler carries the whole policy:
//
//  1. Route the model. A `claude-*` model leaves the host; anything else is
//     served by the local daemon and never touches the network.
//  2. If it leaves the host, tokenize every message first. Failing to reach
//     llm-hasher fails the request — there is no path that sends raw text.
//  3. Inject the API key from the credential store. No client on the
//     workstation holds one.
//  4. Offer the model the tools of the local MCP servers, execute the ones it
//     asks for against those servers, and feed the results back. The cloud
//     never opens a connection inward; every exchange is a request this
//     process initiated.
//  5. Revert surrogates on the way back — through the sliding window when
//     streaming, in one pass when not.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/sovereign-workstation/sovereign-ai-gateway/internal/hasher"
	"github.com/sovereign-workstation/sovereign-ai-gateway/internal/mcp"
	"github.com/sovereign-workstation/sovereign-ai-gateway/internal/upstream"
)

// errNonTextContent is returned for multi-modal content on a route that leaves
// the host: the tokenizer cannot scan it, and forwarding it unscrubbed would
// bypass the boundary. Local models receive inline images (D9).
var errNonTextContent = errors.New("this model leaves the host, and requests to it carry text " +
	"only: an image or audio part cannot be scanned for secrets, and forwarding it unscanned " +
	"would bypass the tokenization boundary")

// errMediaTokenize is the second layer behind errNonTextContent: tokenizeRequest
// can only scrub text, so a request that still carries image parts is refused.
var errMediaTokenize = errors.New("the request carries image parts, which cannot be tokenized")

// toolNameSeparator namespaces a tool by its server. Anthropic restricts tool
// names to [a-zA-Z0-9_-], so a double underscore is used rather than a slash.
const toolNameSeparator = "__"

// Tokenizer is the llm-hasher client.
type Tokenizer interface {
	Tokenize(ctx context.Context, sessionID, text string) (string, error)
	Detokenize(ctx context.Context, sessionID, text string) (string, error)
	// DetokenizePartial is the streaming form, used by the sliding window.
	DetokenizePartial(ctx context.Context, sessionID, text string) (released, pending string, err error)
	// Tokens reports how wide the streaming window must be.
	Tokens(ctx context.Context, sessionID string) (hasher.TokenStats, error)
	Health(ctx context.Context) error
}

// CredentialStore resolves an upstream API key at request time.
type CredentialStore interface {
	Resolve(ctx context.Context, reference string) (string, error)
}

// ToolServer is one MCP server the gateway drives.
type ToolServer interface {
	Name() string
	Tools() []mcp.Tool
	CallTool(ctx context.Context, name string, arguments json.RawMessage) (*mcp.ToolResult, error)
}

// liveness is implemented by tool servers that can report whether their
// subprocess is still running. The MCP client does; test fakes need not.
type liveness interface {
	Alive() bool
}

// Options configures a Server.
type Options struct {
	Router             *upstream.Router
	Tokenizer          Tokenizer
	Credentials        CredentialStore
	CloudCredentialRef string
	ToolServers        []ToolServer
	MaxToolIterations  int
	MaxBodyBytes       int64
	// TokenizationEnforced false sends raw prompts to the cloud. Development
	// only; the composition root warns on every startup that sets it.
	TokenizationEnforced bool
	// ListLocalModels makes GET /v1/models list the local provider's models.
	ListLocalModels bool
	// LocalModelsHide are case-insensitive name substrings left out of the list.
	LocalModelsHide []string
	Logger          *slog.Logger
}

// modelLister is implemented by a local provider that can report its catalogue.
type modelLister interface {
	ListModels(ctx context.Context) ([]string, error)
}

// toolCapable is implemented by a provider that can say whether a model takes
// tool definitions. known is false when it cannot tell.
type toolCapable interface {
	SupportsTools(ctx context.Context, model string) (supported, known bool)
}

// hostedToolsFor returns the MCP tools to offer this model (D10). A model the
// provider positively reports as unable to take tools is offered none: the
// daemon would otherwise reject the whole request. Unknown keeps the old
// behaviour. Withholding a tool narrows what the model can do and moves no
// data anywhere, so this is not a boundary decision. Tools the client sent
// itself are never stripped: if it asked, the daemon's refusal is the answer.
func (s *Server) hostedToolsFor(ctx context.Context, provider upstream.Provider, model string) []upstream.Tool {
	if len(s.toolSpecs) == 0 {
		return nil
	}
	if tc, ok := provider.(toolCapable); ok {
		if supported, known := tc.SupportsTools(ctx, model); known && !supported {
			s.log.Debug("model does not take tools; hosted tools not offered", "model", model)
			return nil
		}
	}
	return s.toolSpecs
}

// Server is the gateway's HTTP handler set.
type Server struct {
	router      *upstream.Router
	tokenizer   Tokenizer
	credentials CredentialStore
	credRef     string

	// tools maps a namespaced tool name to the server that owns it.
	tools     map[string]toolBinding
	toolSpecs []upstream.Tool
	servers   []ToolServer

	maxIterations int
	maxBodyBytes  int64
	enforced      bool
	listLocal     bool
	hideModels    []string
	log           *slog.Logger
}

type toolBinding struct {
	server   ToolServer
	realName string
}

// New builds the Server and indexes the tools of every MCP server.
func New(opts Options) *Server {
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	if opts.MaxToolIterations <= 0 {
		opts.MaxToolIterations = 8
	}

	s := &Server{
		router:        opts.Router,
		tokenizer:     opts.Tokenizer,
		credentials:   opts.Credentials,
		credRef:       opts.CloudCredentialRef,
		tools:         map[string]toolBinding{},
		maxIterations: opts.MaxToolIterations,
		maxBodyBytes:  opts.MaxBodyBytes,
		enforced:      opts.TokenizationEnforced,
		listLocal:     opts.ListLocalModels,
		hideModels:    opts.LocalModelsHide,
		log:           logger,
	}

	s.servers = opts.ToolServers
	for _, server := range opts.ToolServers {
		for _, tool := range server.Tools() {
			namespaced := server.Name() + toolNameSeparator + tool.Name
			s.tools[namespaced] = toolBinding{server: server, realName: tool.Name}
			s.toolSpecs = append(s.toolSpecs, upstream.Tool{
				Name:        namespaced,
				Description: tool.Description,
				InputSchema: tool.InputSchema,
			})
		}
	}
	return s
}

// Handler returns the routed mux.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/chat/completions", s.handleChatCompletions)
	mux.HandleFunc("GET /v1/models", s.handleModels)
	mux.HandleFunc("GET /v1/tools", s.handleTools)
	mux.HandleFunc("GET /healthz", s.handleHealthz)
	mux.HandleFunc("GET /readyz", s.handleReadyz)
	return mux
}

type errorBody struct {
	Error struct {
		Message string `json:"message"`
		Type    string `json:"type"`
	} `json:"error"`
}

func writeError(w http.ResponseWriter, status int, message, kind string) {
	var body errorBody
	body.Error.Message = message
	body.Error.Type = kind
	w.Header().Set("content-type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("content-type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func (s *Server) handleChatCompletions(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, s.maxBodyBytes)

	var req chatRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge,
				fmt.Sprintf("request body exceeds %d bytes", s.maxBodyBytes), "invalid_request_error")
			return
		}
		writeError(w, http.StatusBadRequest, "request body is not valid JSON", "invalid_request_error")
		return
	}
	if req.Model == "" {
		writeError(w, http.StatusBadRequest, "\"model\" is required", "invalid_request_error")
		return
	}
	if len(req.Messages) == 0 {
		writeError(w, http.StatusBadRequest, "\"messages\" must not be empty", "invalid_request_error")
		return
	}

	sessionID := req.SessionID
	if sessionID == "" {
		sessionID = "default"
	}

	provider, leavesHost, err := s.router.Route(req.Model)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error(), "invalid_request_error")
		return
	}

	upstreamReq, err := req.toUpstream(leavesHost)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error(), "invalid_request_error")
		return
	}
	ctx := r.Context()

	// The model is offered the client's own tools plus every tool the local MCP
	// servers expose — unless the daemon says it cannot take tools (D10).
	upstreamReq.Tools = append(upstreamReq.Tools, s.hostedToolsFor(ctx, provider, req.Model)...)

	// --- The boundary ------------------------------------------------------
	if leavesHost && s.enforced {
		if err := s.tokenizeRequest(ctx, sessionID, &upstreamReq); err != nil {
			// Never fall through to sending the raw prompt.
			s.log.Error("tokenization failed; request refused", "model", req.Model, "error", err)
			writeError(w, http.StatusBadGateway,
				"tokenization middleware unavailable; the request was not sent", "tokenization_error")
			return
		}
	}

	credential := ""
	if provider.RequiresCredential() {
		credential, err = s.credentials.Resolve(ctx, s.credRef)
		if err != nil {
			s.log.Error("credential resolution failed", "provider", provider.Name(), "error", err)
			writeError(w, http.StatusBadGateway,
				"could not resolve the upstream API credential", "credential_error")
			return
		}
	}

	if req.Stream {
		s.streamCompletion(w, r, streamParams{
			sessionID:  sessionID,
			provider:   provider,
			request:    upstreamReq,
			credential: credential,
			revert:     leavesHost && s.enforced,
		})
		return
	}

	resp, err := s.runToolLoop(ctx, provider, &upstreamReq, credential, sessionID, leavesHost && s.enforced, nil)
	if err != nil {
		s.log.Error("completion failed", "provider", provider.Name(), "error", err)
		writeError(w, http.StatusBadGateway, err.Error(), "upstream_error")
		return
	}

	text := resp.Text
	calls := resp.ToolCalls
	if leavesHost && s.enforced {
		text, err = s.tokenizer.Detokenize(ctx, sessionID, text)
		if err == nil {
			calls, err = s.revertToolCalls(ctx, sessionID, calls)
		}
		if err != nil {
			s.log.Error("detokenization failed", "error", err)
			writeError(w, http.StatusBadGateway,
				"could not restore the response; it would have contained surrogates", "tokenization_error")
			return
		}
	}

	message := chatMessage{Role: upstream.RoleAssistant}
	message.Content, _ = json.Marshal(text)
	message.ToolCalls = toolCallsToWire(calls)

	writeJSON(w, http.StatusOK, chatResponse{
		ID:      "chatcmpl-" + newID(),
		Object:  "chat.completion",
		Created: time.Now().Unix(),
		Model:   modelOr(resp.Model, req.Model),
		Choices: []chatChoice{{
			Index:        0,
			Message:      &message,
			FinishReason: finishReason(resp.StopReason),
		}},
		Usage: resp.Usage,
	})
}

// tokenizeRequest scrubs every text field that is about to leave the host:
// the system prompt, every message's content — tool results included — and
// the arguments of any tool calls in the history.
//
// Tool results used to be skipped on the grounds that the Filesystem MCP
// server had already tokenized them. But the results in a client's request
// come from tools the *client* ran (Continue, OpenClaw, anything with its own
// tool loop), which nothing had scrubbed; skipping them sent raw file contents
// and command output to the provider. Re-tokenizing text that is already
// tokenized is safe: llm-hasher leaves a span that is already a live
// surrogate alone, and unwinds a nested one on the way back.
//
// Tool-call arguments in the history are the ones the gateway handed back to
// the client reverted (see revertToolCalls), so they hold plaintext again by
// the time the client replays them.
func (s *Server) tokenizeRequest(ctx context.Context, sessionID string, req *upstream.Request) error {
	if req.HasMedia() {
		return errMediaTokenize
	}
	if req.System != "" {
		scrubbed, err := s.tokenizer.Tokenize(ctx, sessionID, req.System)
		if err != nil {
			return fmt.Errorf("tokenizing the system prompt: %w", err)
		}
		req.System = scrubbed
	}

	for i := range req.Messages {
		if req.Messages[i].Content != "" {
			scrubbed, err := s.tokenizer.Tokenize(ctx, sessionID, req.Messages[i].Content)
			if err != nil {
				return fmt.Errorf("tokenizing message %d: %w", i, err)
			}
			req.Messages[i].Content = scrubbed
		}
		for j, call := range req.Messages[i].ToolCalls {
			args, err := s.transformArguments(ctx, sessionID, call.Arguments, s.tokenizer.Tokenize)
			if err != nil {
				return fmt.Errorf("tokenizing tool call %d of message %d: %w", j, i, err)
			}
			req.Messages[i].ToolCalls[j].Arguments = args
		}
	}
	return nil
}

// revertToolCalls detokenizes the arguments of tool calls that are being handed
// back to the client to execute. The model composed them from surrogates; a
// client that runs them as-is would open the wrong file or send the wrong
// value. The input slice is not modified.
func (s *Server) revertToolCalls(ctx context.Context, sessionID string, calls []upstream.ToolCall) ([]upstream.ToolCall, error) {
	if len(calls) == 0 {
		return calls, nil
	}
	out := make([]upstream.ToolCall, len(calls))
	for i, call := range calls {
		args, err := s.transformArguments(ctx, sessionID, call.Arguments, s.tokenizer.Detokenize)
		if err != nil {
			return nil, fmt.Errorf("reverting arguments of tool call %q: %w", call.Name, err)
		}
		call.Arguments = args
		out[i] = call
	}
	return out, nil
}

// transformArguments runs a tool call's JSON arguments through the tokenizer
// in either direction and insists the result is still valid JSON. A surrogate
// standing for a value that contains a quote or a backslash could otherwise
// produce arguments that mean something other than what the model asked for.
func (s *Server) transformArguments(
	ctx context.Context,
	sessionID string,
	arguments json.RawMessage,
	transform func(ctx context.Context, sessionID, text string) (string, error),
) (json.RawMessage, error) {
	if len(arguments) == 0 {
		return arguments, nil
	}
	out, err := transform(ctx, sessionID, string(arguments))
	if err != nil {
		return nil, err
	}
	if !json.Valid([]byte(out)) {
		return nil, errors.New("the arguments are not valid JSON after substitution")
	}
	return json.RawMessage(out), nil
}

// runToolLoop drives the conversation until the model stops asking for tools.
//
// onDelta, when non-nil, streams the text of each assistant turn as it arrives.
func (s *Server) runToolLoop(
	ctx context.Context,
	provider upstream.Provider,
	req *upstream.Request,
	credential, sessionID string,
	tokenized bool,
	onDelta upstream.DeltaFunc,
) (*upstream.Response, error) {
	for iteration := 0; iteration < s.maxIterations; iteration++ {
		var (
			resp *upstream.Response
			err  error
		)
		if onDelta != nil {
			resp, err = provider.Stream(ctx, *req, credential, onDelta)
		} else {
			resp, err = provider.Complete(ctx, *req, credential)
		}
		if err != nil {
			return nil, err
		}

		// Either the model is done, or it asked for tools this gateway does not
		// host — in which case the calls belong to the client, and are returned
		// for it to execute.
		executable := s.executableCalls(resp.ToolCalls)
		if len(executable) == 0 {
			return resp, nil
		}

		s.log.Info("executing tool calls",
			"iteration", iteration+1, "count", len(executable), "provider", provider.Name())

		req.Messages = append(req.Messages, upstream.Message{
			Role:      upstream.RoleAssistant,
			Content:   resp.Text,
			ToolCalls: resp.ToolCalls,
		})

		for _, call := range executable {
			result := s.executeTool(ctx, sessionID, call, tokenized)
			if tokenized {
				// Every tool result is scrubbed before it leaves, not only the
				// ones the MCP server tokenized itself: error messages, write
				// confirmations and directory listings echo real paths and
				// values that were reverted a moment ago in executeTool.
				scrubbed, err := s.tokenizer.Tokenize(ctx, sessionID, result)
				if err != nil {
					return nil, fmt.Errorf("tokenizing the result of %s; refusing to send it: %w", call.Name, err)
				}
				result = scrubbed
			}
			req.Messages = append(req.Messages, upstream.Message{
				Role:       upstream.RoleTool,
				ToolCallID: call.ID,
				Content:    result,
			})
		}
	}

	return nil, fmt.Errorf("the model requested tools %d times without finishing; "+
		"raise MAX_TOOL_ITERATIONS if this is expected", s.maxIterations)
}

// executableCalls filters to the tools this gateway actually hosts.
func (s *Server) executableCalls(calls []upstream.ToolCall) []upstream.ToolCall {
	var out []upstream.ToolCall
	for _, c := range calls {
		if _, ok := s.tools[c.Name]; ok {
			out = append(out, c)
		}
	}
	return out
}

// executeTool dispatches one call to its MCP server.
//
// Arguments are reverted first. The model composed them from surrogates it was
// shown, but the tool runs against the real filesystem, so a path or a body
// still carrying a surrogate would address the wrong file or write the wrong
// bytes. The MCP server then re-tokenizes whatever it reads back, so the
// gateway holds plaintext only for the moment between these two calls.
func (s *Server) executeTool(ctx context.Context, sessionID string, call upstream.ToolCall, tokenized bool) string {
	binding, ok := s.tools[call.Name]
	if !ok {
		return fmt.Sprintf("error: no tool named %q is available", call.Name)
	}

	arguments := call.Arguments
	if tokenized && len(arguments) > 0 {
		reverted, err := s.tokenizer.Detokenize(ctx, sessionID, string(arguments))
		if err != nil {
			s.log.Error("detokenizing tool arguments failed", "tool", call.Name, "error", err)
			return "error: could not restore the tool arguments; the call was not made"
		}
		if json.Valid([]byte(reverted)) {
			arguments = json.RawMessage(reverted)
		} else {
			// Reverting a value can only change bytes inside JSON strings, so
			// invalid JSON here means a surrogate stood for something
			// containing a quote or a backslash. Running the tool on the
			// unreverted arguments would act on the wrong target.
			s.log.Error("tool arguments were not valid JSON after detokenization", "tool", call.Name)
			return "error: the tool arguments could not be restored safely; the call was not made"
		}
	}

	result, err := binding.server.CallTool(ctx, binding.realName, arguments)
	if err != nil {
		s.log.Error("tool call failed", "tool", call.Name, "error", err)
		return fmt.Sprintf("error: the tool could not be executed: %v", err)
	}
	return result.Text()
}

func (s *Server) handleModels(w http.ResponseWriter, r *http.Request) {
	// Only the on-host catalogue is ever listed, and only when enabled. The
	// gateway does not enumerate cloud catalogues: doing so would mean an
	// unauthenticated caller could probe which providers are configured. Any
	// failure yields an empty list, never a partial or fabricated one.
	data := []any{}
	if ids := s.localModelIDs(r.Context()); len(ids) > 0 {
		data = make([]any, 0, len(ids))
		for _, id := range ids {
			data = append(data, map[string]any{"id": id, "object": "model", "owned_by": "local"})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"object": "list", "data": data})
}

// localModelIDs returns the sorted, filtered names of the local models.
func (s *Server) localModelIDs(ctx context.Context) []string {
	if !s.listLocal || s.router == nil {
		return nil
	}
	lister, ok := s.router.Local.(modelLister)
	if !ok {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	all, err := lister.ListModels(ctx)
	if err != nil {
		s.log.Warn("listing local models failed; returning an empty list", "error", err)
		return nil
	}
	out := make([]string, 0, len(all))
	for _, id := range all {
		if s.isCloudName(id) || s.isHidden(id) {
			continue
		}
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// isCloudName reports whether a name would route to the cloud provider. Such
// a name is never listed as a local model.
func (s *Server) isCloudName(id string) bool {
	for _, prefix := range s.router.CloudPrefixes {
		if prefix != "" && strings.HasPrefix(id, prefix) {
			return true
		}
	}
	return false
}

func (s *Server) isHidden(id string) bool {
	lower := strings.ToLower(id)
	for _, h := range s.hideModels {
		if h = strings.ToLower(strings.TrimSpace(h)); h != "" && strings.Contains(lower, h) {
			return true
		}
	}
	return false
}

// handleTools lists what the model will be offered, which is the quickest way
// to confirm an MCP server actually came up.
func (s *Server) handleTools(w http.ResponseWriter, _ *http.Request) {
	names := make([]string, 0, len(s.toolSpecs))
	for _, t := range s.toolSpecs {
		names = append(names, t.Name)
	}
	writeJSON(w, http.StatusOK, map[string]any{"count": len(names), "tools": names})
}

func (s *Server) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// handleReadyz reports not-ready when the tokenizer is down, because in
// enforcing mode every cloud request would fail anyway — and a gateway that
// looked healthy while refusing all cloud traffic would be diagnosed slowly.
func (s *Server) handleReadyz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()

	// A tool server whose subprocess has exited cannot be restarted from here,
	// and every tool call to it now fails. That is not-ready, not healthy.
	for _, server := range s.servers {
		if l, ok := server.(liveness); ok && !l.Alive() {
			writeError(w, http.StatusServiceUnavailable,
				fmt.Sprintf("MCP server %q has exited; restart the gateway", server.Name()), "tool_error")
			return
		}
	}

	if err := s.tokenizer.Health(ctx); err != nil {
		if s.enforced {
			writeError(w, http.StatusServiceUnavailable,
				"llm-hasher is unreachable; cloud requests will be refused", "tokenization_error")
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{
			"status": "degraded",
			"detail": "llm-hasher unreachable and tokenization is disabled",
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

func modelOr(reported, requested string) string {
	if reported != "" {
		return reported
	}
	return requested
}
