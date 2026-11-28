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
	"time"
)

// AnthropicVersion is the API version header value.
const AnthropicVersion = "2023-06-01"

// defaultMaxTokens is used when a caller omits it. The Messages API requires
// the field, unlike the OpenAI shape the gateway accepts from clients.
const defaultMaxTokens = 4096

// Anthropic talks to the Messages API.
//
// Everything it sends has already passed through llm-hasher. That is enforced
// one layer up, in the API handler, rather than here — a provider that
// tokenized its own payloads would tokenize the local path too, where it is
// unnecessary, and would hide the boundary inside a transport client.
type Anthropic struct {
	baseURL string
	http    *http.Client
}

// NewAnthropic builds a provider. baseURL defaults to the public API.
func NewAnthropic(baseURL string, timeout time.Duration) *Anthropic {
	if baseURL == "" {
		baseURL = "https://api.anthropic.com"
	}
	return &Anthropic{
		baseURL: strings.TrimRight(baseURL, "/"),
		http:    &http.Client{Timeout: timeout},
	}
}

// Name implements Provider.
func (a *Anthropic) Name() string { return "anthropic" }

// RequiresCredential implements Provider.
func (a *Anthropic) RequiresCredential() bool { return true }

// --- wire types -------------------------------------------------------------

type anthropicRequest struct {
	Model       string             `json:"model"`
	MaxTokens   int                `json:"max_tokens"`
	System      string             `json:"system,omitempty"`
	Messages    []anthropicMessage `json:"messages"`
	Tools       []anthropicTool    `json:"tools,omitempty"`
	Temperature *float64           `json:"temperature,omitempty"`
	TopP        *float64           `json:"top_p,omitempty"`
	StopSeqs    []string           `json:"stop_sequences,omitempty"`
	Stream      bool               `json:"stream,omitempty"`
}

type anthropicMessage struct {
	Role    string             `json:"role"`
	Content []anthropicContent `json:"content"`
}

type anthropicContent struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`

	// tool_use
	ID    string          `json:"id,omitempty"`
	Name  string          `json:"name,omitempty"`
	Input json.RawMessage `json:"input,omitempty"`

	// tool_result
	ToolUseID string `json:"tool_use_id,omitempty"`
	Content   string `json:"content,omitempty"`
	IsError   bool   `json:"is_error,omitempty"`
}

type anthropicTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"input_schema"`
}

type anthropicResponse struct {
	ID         string             `json:"id"`
	Model      string             `json:"model"`
	Content    []anthropicContent `json:"content"`
	StopReason string             `json:"stop_reason"`
	Usage      struct {
		InputTokens  int `json:"input_tokens"`
		OutputTokens int `json:"output_tokens"`
	} `json:"usage"`
	Error *struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"error"`
}

// --- translation ------------------------------------------------------------

// toAnthropic converts the neutral request shape into Messages API form.
//
// The two shapes disagree about tool results: OpenAI models them as a separate
// "tool" role, Anthropic as a tool_result block inside a user turn. Consecutive
// tool results therefore have to be merged into one user message, or the API
// rejects the conversation for alternating roles incorrectly.
func toAnthropic(req Request) anthropicRequest {
	out := anthropicRequest{
		Model:       req.Model,
		MaxTokens:   req.MaxTokens,
		System:      req.System,
		Temperature: req.Temperature,
		TopP:        req.TopP,
		StopSeqs:    req.Stop,
	}
	if out.MaxTokens <= 0 {
		out.MaxTokens = defaultMaxTokens
	}

	for _, t := range req.Tools {
		schema := t.InputSchema
		if len(schema) == 0 {
			schema = json.RawMessage(`{"type":"object","properties":{}}`)
		}
		out.Tools = append(out.Tools, anthropicTool{
			Name:        t.Name,
			Description: t.Description,
			InputSchema: schema,
		})
	}

	for _, m := range req.Messages {
		switch m.Role {
		case RoleSystem:
			// A system turn anywhere in the list folds into the top-level field.
			if out.System == "" {
				out.System = m.Content
			} else {
				out.System += "\n\n" + m.Content
			}

		case RoleTool:
			block := anthropicContent{
				Type:      "tool_result",
				ToolUseID: m.ToolCallID,
				Content:   m.Content,
			}
			// Append to the previous user turn when it is already carrying
			// tool results, so a parallel tool call produces one message.
			if n := len(out.Messages); n > 0 && out.Messages[n-1].Role == RoleUser &&
				len(out.Messages[n-1].Content) > 0 &&
				out.Messages[n-1].Content[0].Type == "tool_result" {
				out.Messages[n-1].Content = append(out.Messages[n-1].Content, block)
				continue
			}
			out.Messages = append(out.Messages, anthropicMessage{
				Role:    RoleUser,
				Content: []anthropicContent{block},
			})

		case RoleAssistant:
			var blocks []anthropicContent
			if m.Content != "" {
				blocks = append(blocks, anthropicContent{Type: "text", Text: m.Content})
			}
			for _, tc := range m.ToolCalls {
				input := tc.Arguments
				if len(input) == 0 {
					input = json.RawMessage(`{}`)
				}
				blocks = append(blocks, anthropicContent{
					Type:  "tool_use",
					ID:    tc.ID,
					Name:  tc.Name,
					Input: input,
				})
			}
			if len(blocks) == 0 {
				continue // an empty assistant turn is rejected upstream
			}
			out.Messages = append(out.Messages, anthropicMessage{Role: RoleAssistant, Content: blocks})

		default:
			out.Messages = append(out.Messages, anthropicMessage{
				Role:    RoleUser,
				Content: []anthropicContent{{Type: "text", Text: m.Content}},
			})
		}
	}
	return out
}

func fromAnthropic(resp *anthropicResponse) *Response {
	out := &Response{
		StopReason: resp.StopReason,
		Model:      resp.Model,
		Usage: Usage{
			PromptTokens:     resp.Usage.InputTokens,
			CompletionTokens: resp.Usage.OutputTokens,
			TotalTokens:      resp.Usage.InputTokens + resp.Usage.OutputTokens,
		},
	}
	var text strings.Builder
	for _, block := range resp.Content {
		switch block.Type {
		case "text":
			text.WriteString(block.Text)
		case "tool_use":
			out.ToolCalls = append(out.ToolCalls, ToolCall{
				ID:        block.ID,
				Name:      block.Name,
				Arguments: block.Input,
			})
		}
	}
	out.Text = text.String()
	return out
}

// --- transport --------------------------------------------------------------

// Complete implements Provider.
func (a *Anthropic) Complete(ctx context.Context, req Request, credential string) (*Response, error) {
	if req.HasMedia() {
		return nil, ErrMediaOffHost
	}
	payload := toAnthropic(req)
	payload.Stream = false

	resp, err := a.do(ctx, payload, credential)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 32*1024*1024))
	if err != nil {
		return nil, fmt.Errorf("anthropic: reading response: %w", err)
	}

	var decoded anthropicResponse
	if err := json.Unmarshal(body, &decoded); err != nil {
		return nil, fmt.Errorf("anthropic: decoding response (HTTP %d): %w", resp.StatusCode, err)
	}
	if resp.StatusCode != http.StatusOK {
		if decoded.Error != nil {
			return nil, fmt.Errorf("anthropic: HTTP %d %s: %s", resp.StatusCode, decoded.Error.Type, decoded.Error.Message)
		}
		return nil, fmt.Errorf("anthropic: HTTP %d", resp.StatusCode)
	}
	return fromAnthropic(&decoded), nil
}

// Stream implements Provider, translating Anthropic's SSE event stream into
// plain text deltas.
func (a *Anthropic) Stream(ctx context.Context, req Request, credential string, onDelta DeltaFunc) (*Response, error) {
	if req.HasMedia() {
		return nil, ErrMediaOffHost
	}
	payload := toAnthropic(req)
	payload.Stream = true

	resp, err := a.do(ctx, payload, credential)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 8*1024))
		return nil, fmt.Errorf("anthropic: HTTP %d opening stream: %s", resp.StatusCode, bytes.TrimSpace(body))
	}

	return a.consumeStream(resp.Body, onDelta)
}

// consumeStream assembles the response from the event stream.
//
// Tool arguments arrive as a sequence of partial JSON fragments across many
// input_json_delta events, so each tool_use block accumulates its own buffer
// and is only parsed once its content_block_stop arrives.
func (a *Anthropic) consumeStream(body io.Reader, onDelta DeltaFunc) (*Response, error) {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)

	out := &Response{}
	var text strings.Builder

	// Indexed by content block index, since blocks interleave in the stream.
	type partialTool struct {
		id   string
		name string
		args strings.Builder
	}
	partials := map[int]*partialTool{}

	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data:") {
			continue // `event:` lines are redundant; the payload carries its type
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" || data == "[DONE]" {
			continue
		}

		var evt struct {
			Type  string `json:"type"`
			Index int    `json:"index"`
			Delta struct {
				Type        string `json:"type"`
				Text        string `json:"text"`
				PartialJSON string `json:"partial_json"`
				StopReason  string `json:"stop_reason"`
			} `json:"delta"`
			ContentBlock struct {
				Type  string          `json:"type"`
				ID    string          `json:"id"`
				Name  string          `json:"name"`
				Input json.RawMessage `json:"input"`
			} `json:"content_block"`
			Message struct {
				Model string `json:"model"`
				Usage struct {
					InputTokens int `json:"input_tokens"`
				} `json:"usage"`
			} `json:"message"`
			Usage struct {
				OutputTokens int `json:"output_tokens"`
			} `json:"usage"`
			Error struct {
				Type    string `json:"type"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(data), &evt); err != nil {
			continue // an unrecognised event must not abort a live response
		}

		switch evt.Type {
		case "message_start":
			out.Model = evt.Message.Model
			out.Usage.PromptTokens = evt.Message.Usage.InputTokens

		case "content_block_start":
			if evt.ContentBlock.Type == "tool_use" {
				partials[evt.Index] = &partialTool{id: evt.ContentBlock.ID, name: evt.ContentBlock.Name}
			}

		case "content_block_delta":
			switch evt.Delta.Type {
			case "text_delta":
				text.WriteString(evt.Delta.Text)
				if err := onDelta(evt.Delta.Text); err != nil {
					return nil, err
				}
			case "input_json_delta":
				if p := partials[evt.Index]; p != nil {
					p.args.WriteString(evt.Delta.PartialJSON)
				}
			}

		case "content_block_stop":
			if p := partials[evt.Index]; p != nil {
				args := p.args.String()
				if strings.TrimSpace(args) == "" {
					args = "{}"
				}
				out.ToolCalls = append(out.ToolCalls, ToolCall{
					ID: p.id, Name: p.name, Arguments: json.RawMessage(args),
				})
				delete(partials, evt.Index)
			}

		case "message_delta":
			if evt.Delta.StopReason != "" {
				out.StopReason = evt.Delta.StopReason
			}
			out.Usage.CompletionTokens = evt.Usage.OutputTokens

		case "error":
			return nil, fmt.Errorf("anthropic: stream error %s: %s", evt.Error.Type, evt.Error.Message)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("anthropic: reading stream: %w", err)
	}

	out.Text = text.String()
	out.Usage.TotalTokens = out.Usage.PromptTokens + out.Usage.CompletionTokens
	return out, nil
}

func (a *Anthropic) do(ctx context.Context, payload anthropicRequest, credential string) (*http.Response, error) {
	if credential == "" {
		return nil, fmt.Errorf("anthropic: no API key resolved; refusing to send an unauthenticated request")
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("anthropic: encoding request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.baseURL+"/v1/messages", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("anthropic: building request: %w", err)
	}
	req.Header.Set("content-type", "application/json")
	req.Header.Set("accept", "application/json")
	req.Header.Set("anthropic-version", AnthropicVersion)
	// The key is injected here and nowhere else: no client on the workstation
	// ever holds it, which is the point of routing everything through a gateway.
	req.Header.Set("x-api-key", credential)

	resp, err := a.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("anthropic: request failed: %w", err)
	}
	return resp, nil
}
