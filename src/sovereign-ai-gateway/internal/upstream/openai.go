package upstream

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// OpenAICompatible talks to any server implementing /v1/chat/completions —
// which on this workstation means the bare-metal Ollama daemon, and LM Studio
// when it is the one loaded with a GGUF.
//
// Requests down this path are not tokenized. Nothing leaves the host: the
// daemon runs on loopback under its own unprivileged user with an AppArmor
// profile, and scrubbing here would cost the local model the very context that
// makes it useful for private work. That asymmetry is the hybrid model working
// as designed, and it is why Route reports whether a request leaves the host.
type OpenAICompatible struct {
	name    string
	baseURL string
	http    *http.Client

	// Per-model "does it take tool definitions" answers from the daemon.
	capMu  sync.Mutex
	caps   map[string]capEntry
	capTTL time.Duration
}

type capEntry struct {
	tools bool
	at    time.Time
}

// NewOpenAICompatible builds a provider for baseURL, e.g. http://127.0.0.1:11434/v1.
func NewOpenAICompatible(name, baseURL string, timeout time.Duration) *OpenAICompatible {
	return &OpenAICompatible{
		name:    name,
		baseURL: strings.TrimRight(baseURL, "/"),
		http:    &http.Client{Timeout: timeout},
		caps:    map[string]capEntry{},
		capTTL:  5 * time.Minute,
	}
}

// SupportsTools reports whether the daemon says model accepts tool
// definitions, and whether it could tell at all.
//
// Ollama rejects a request that carries tools for a model without the "tools"
// capability ("… does not support tools", HTTP 400). The gateway offers its
// hosted MCP tools on every request, so without this check every such model —
// qwen2.5vl, the R1 distills — failed through the gateway (found by
// `make verify-models`, 2026-10-15). The answer comes from Ollama's native
// POST /api/show, next to the /v1 base. Anything else — a base URL that does
// not end in /v1, a daemon that is not Ollama, an unknown model, a timeout —
// is "unknown", and the caller keeps today's behaviour. Known answers are
// cached for five minutes; failures are not cached.
func (o *OpenAICompatible) SupportsTools(ctx context.Context, model string) (supported, known bool) {
	native, ok := strings.CutSuffix(o.baseURL, "/v1")
	if !ok || model == "" {
		return false, false
	}

	o.capMu.Lock()
	if e, hit := o.caps[model]; hit && time.Since(e.at) < o.capTTL {
		o.capMu.Unlock()
		return e.tools, true
	}
	o.capMu.Unlock()

	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	body, _ := json.Marshal(map[string]string{"model": model})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, native+"/api/show", bytes.NewReader(body))
	if err != nil {
		return false, false
	}
	req.Header.Set("content-type", "application/json")
	resp, err := o.http.Do(req)
	if err != nil {
		return false, false
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return false, false
	}
	var show struct {
		Capabilities *[]string `json:"capabilities"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&show); err != nil || show.Capabilities == nil {
		return false, false
	}
	tools := false
	for _, c := range *show.Capabilities {
		if c == "tools" {
			tools = true
			break
		}
	}

	o.capMu.Lock()
	o.caps[model] = capEntry{tools: tools, at: time.Now()}
	o.capMu.Unlock()
	return tools, true
}

// Name implements Provider.
func (o *OpenAICompatible) Name() string { return o.name }

// RequiresCredential implements Provider. A loopback daemon needs no key, and
// fetching one would put a secret on a path that does not need it.
func (o *OpenAICompatible) RequiresCredential() bool { return false }

// ListModels returns the model IDs the local daemon reports on GET /models.
// The caller decides what to expose; this only reads the on-host catalogue.
func (o *OpenAICompatible) ListModels(ctx context.Context) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, o.baseURL+"/models", nil)
	if err != nil {
		return nil, err
	}
	resp, err := o.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("local model list: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("local model list: HTTP %d", resp.StatusCode)
	}
	var body struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body); err != nil {
		return nil, fmt.Errorf("local model list: %w", err)
	}
	ids := make([]string, 0, len(body.Data))
	for _, m := range body.Data {
		if m.ID != "" {
			ids = append(ids, m.ID)
		}
	}
	return ids, nil
}

// --- wire types -------------------------------------------------------------

type openAIRequest struct {
	Model       string                 `json:"model"`
	Messages    []openAIRequestMessage `json:"messages"`
	Tools       []openAITool           `json:"tools,omitempty"`
	MaxTokens   int                    `json:"max_tokens,omitempty"`
	Temperature *float64               `json:"temperature,omitempty"`
	TopP        *float64               `json:"top_p,omitempty"`
	Stop        []string               `json:"stop,omitempty"`
	Stream      bool                   `json:"stream"`
}

// openAIMessage is a message as the daemon returns it: content is text.
type openAIMessage struct {
	Role       string           `json:"role"`
	Content    string           `json:"content"`
	ToolCalls  []openAIToolCall `json:"tool_calls,omitempty"`
	ToolCallID string           `json:"tool_call_id,omitempty"`
}

// openAIRequestMessage is a message as the gateway sends it. Content is a
// string, or the validated part array when the turn carries images (D9).
type openAIRequestMessage struct {
	Role       string           `json:"role"`
	Content    json.RawMessage  `json:"content"`
	ToolCalls  []openAIToolCall `json:"tool_calls,omitempty"`
	ToolCallID string           `json:"tool_call_id,omitempty"`
}

// textJSON encodes s as a JSON string. Marshalling a string cannot fail.
func textJSON(s string) json.RawMessage {
	b, _ := json.Marshal(s)
	return b
}

type openAIToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type openAITool struct {
	Type     string `json:"type"`
	Function struct {
		Name        string          `json:"name"`
		Description string          `json:"description,omitempty"`
		Parameters  json.RawMessage `json:"parameters"`
	} `json:"function"`
}

type openAIResponse struct {
	Model   string `json:"model"`
	Choices []struct {
		Message      openAIMessage `json:"message"`
		Delta        openAIMessage `json:"delta"`
		FinishReason string        `json:"finish_reason"`
	} `json:"choices"`
	Usage Usage `json:"usage"`
	Error *struct {
		Message string `json:"message"`
		Type    string `json:"type"`
	} `json:"error"`
}

// --- translation ------------------------------------------------------------

func toOpenAI(req Request) openAIRequest {
	out := openAIRequest{
		Model:       req.Model,
		MaxTokens:   req.MaxTokens,
		Temperature: req.Temperature,
		TopP:        req.TopP,
		Stop:        req.Stop,
	}

	if req.System != "" {
		out.Messages = append(out.Messages, openAIRequestMessage{Role: RoleSystem, Content: textJSON(req.System)})
	}
	for _, m := range req.Messages {
		msg := openAIRequestMessage{Role: m.Role, Content: textJSON(m.Content), ToolCallID: m.ToolCallID}
		if len(m.Parts) > 0 {
			// Already validated by the API layer: text and data-URI image
			// parts only, in the order the client sent them.
			msg.Content = m.Parts
		}
		for _, tc := range m.ToolCalls {
			var call openAIToolCall
			call.ID = tc.ID
			call.Type = "function"
			call.Function.Name = tc.Name
			// The OpenAI shape carries arguments as a JSON *string*, not an
			// object, so the raw message is stringified rather than embedded.
			call.Function.Arguments = string(tc.Arguments)
			msg.ToolCalls = append(msg.ToolCalls, call)
		}
		out.Messages = append(out.Messages, msg)
	}

	for _, t := range req.Tools {
		schema := t.InputSchema
		if len(schema) == 0 {
			schema = json.RawMessage(`{"type":"object","properties":{}}`)
		}
		var tool openAITool
		tool.Type = "function"
		tool.Function.Name = t.Name
		tool.Function.Description = t.Description
		tool.Function.Parameters = schema
		out.Tools = append(out.Tools, tool)
	}
	return out
}

func fromOpenAIMessage(model string, msg openAIMessage, finish string, usage Usage) *Response {
	out := &Response{
		Text:       msg.Content,
		StopReason: finish,
		Model:      model,
		Usage:      usage,
	}
	for _, tc := range msg.ToolCalls {
		args := tc.Function.Arguments
		if strings.TrimSpace(args) == "" {
			args = "{}"
		}
		out.ToolCalls = append(out.ToolCalls, ToolCall{
			ID:        tc.ID,
			Name:      tc.Function.Name,
			Arguments: json.RawMessage(args),
		})
	}
	return out
}

// --- transport --------------------------------------------------------------

// Complete implements Provider.
func (o *OpenAICompatible) Complete(ctx context.Context, req Request, credential string) (*Response, error) {
	payload := toOpenAI(req)
	payload.Stream = false

	resp, err := o.do(ctx, payload, credential)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 32*1024*1024))
	if err != nil {
		return nil, fmt.Errorf("%s: reading response: %w", o.name, err)
	}

	var decoded openAIResponse
	if err := json.Unmarshal(body, &decoded); err != nil {
		return nil, fmt.Errorf("%s: decoding response (HTTP %d): %w", o.name, resp.StatusCode, err)
	}
	if resp.StatusCode != http.StatusOK {
		if decoded.Error != nil {
			return nil, fmt.Errorf("%s: HTTP %d: %s", o.name, resp.StatusCode, decoded.Error.Message)
		}
		return nil, fmt.Errorf("%s: HTTP %d", o.name, resp.StatusCode)
	}
	if len(decoded.Choices) == 0 {
		return nil, fmt.Errorf("%s: response contained no choices", o.name)
	}
	choice := decoded.Choices[0]
	return fromOpenAIMessage(decoded.Model, choice.Message, choice.FinishReason, decoded.Usage), nil
}

// Stream implements Provider.
func (o *OpenAICompatible) Stream(ctx context.Context, req Request, credential string, onDelta DeltaFunc) (*Response, error) {
	payload := toOpenAI(req)
	payload.Stream = true

	resp, err := o.do(ctx, payload, credential)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 8*1024))
		return nil, fmt.Errorf("%s: HTTP %d opening stream: %s", o.name, resp.StatusCode, bytes.TrimSpace(body))
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)

	out := &Response{}
	var text strings.Builder
	// Tool-call fragments arrive spread across chunks, keyed by their index.
	toolNames := map[int]string{}
	toolIDs := map[int]string{}
	toolArgs := map[int]*strings.Builder{}
	var order []int

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" || data == "[DONE]" {
			continue
		}

		var chunk struct {
			Model   string `json:"model"`
			Choices []struct {
				Delta struct {
					Content   string `json:"content"`
					ToolCalls []struct {
						Index    int    `json:"index"`
						ID       string `json:"id"`
						Function struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
				FinishReason string `json:"finish_reason"`
			} `json:"choices"`
			Usage *Usage `json:"usage"`
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}
		if chunk.Model != "" {
			out.Model = chunk.Model
		}
		if chunk.Usage != nil {
			out.Usage = *chunk.Usage
		}
		if len(chunk.Choices) == 0 {
			continue
		}

		choice := chunk.Choices[0]
		if choice.Delta.Content != "" {
			text.WriteString(choice.Delta.Content)
			if err := onDelta(choice.Delta.Content); err != nil {
				return nil, err
			}
		}
		for _, tc := range choice.Delta.ToolCalls {
			if _, seen := toolArgs[tc.Index]; !seen {
				toolArgs[tc.Index] = &strings.Builder{}
				order = append(order, tc.Index)
			}
			if tc.ID != "" {
				toolIDs[tc.Index] = tc.ID
			}
			if tc.Function.Name != "" {
				toolNames[tc.Index] = tc.Function.Name
			}
			toolArgs[tc.Index].WriteString(tc.Function.Arguments)
		}
		if choice.FinishReason != "" {
			out.StopReason = choice.FinishReason
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("%s: reading stream: %w", o.name, err)
	}

	for _, idx := range order {
		args := toolArgs[idx].String()
		if strings.TrimSpace(args) == "" {
			args = "{}"
		}
		out.ToolCalls = append(out.ToolCalls, ToolCall{
			ID:        toolIDs[idx],
			Name:      toolNames[idx],
			Arguments: json.RawMessage(args),
		})
	}
	out.Text = text.String()
	return out, nil
}

func (o *OpenAICompatible) do(ctx context.Context, payload openAIRequest, credential string) (*http.Response, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("%s: encoding request: %w", o.name, err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, o.baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("%s: building request: %w", o.name, err)
	}
	req.Header.Set("content-type", "application/json")
	req.Header.Set("accept", "application/json")
	if credential != "" {
		req.Header.Set("authorization", "Bearer "+credential)
	}

	resp, err := o.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s: request failed: %w", o.name, err)
	}
	return resp, nil
}
