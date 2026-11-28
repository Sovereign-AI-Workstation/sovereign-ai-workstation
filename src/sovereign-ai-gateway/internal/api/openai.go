package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/sovereign-workstation/sovereign-ai-gateway/internal/upstream"
)

// The gateway speaks the OpenAI chat-completions shape because that is what
// every client on this workstation already emits — Continue.dev, AnythingLLM,
// OpenClaw, and anything using the openai SDK against a base-URL override.
// Translating once here means none of them need to know which backend served
// the request, or that the payload was scrubbed on the way out.

type chatRequest struct {
	Model       string        `json:"model"`
	Messages    []chatMessage `json:"messages"`
	Tools       []chatTool    `json:"tools,omitempty"`
	MaxTokens   int           `json:"max_tokens,omitempty"`
	Temperature *float64      `json:"temperature,omitempty"`
	TopP        *float64      `json:"top_p,omitempty"`
	Stop        []string      `json:"stop,omitempty"`
	Stream      bool          `json:"stream,omitempty"`
	// SessionID is a gateway extension. It scopes the surrogate vault so a
	// long-running agent can be given its own TTL bucket; clients that omit it
	// share the default bucket, which is correct for interactive use.
	SessionID string `json:"session_id,omitempty"`
}

type chatMessage struct {
	Role       string          `json:"role"`
	Content    json.RawMessage `json:"content"`
	ToolCalls  []chatToolCall  `json:"tool_calls,omitempty"`
	ToolCallID string          `json:"tool_call_id,omitempty"`
	Name       string          `json:"name,omitempty"`
}

type chatToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type chatTool struct {
	Type     string `json:"type"`
	Function struct {
		Name        string          `json:"name"`
		Description string          `json:"description,omitempty"`
		Parameters  json.RawMessage `json:"parameters,omitempty"`
	} `json:"function"`
}

type chatResponse struct {
	ID      string         `json:"id"`
	Object  string         `json:"object"`
	Created int64          `json:"created"`
	Model   string         `json:"model"`
	Choices []chatChoice   `json:"choices"`
	Usage   upstream.Usage `json:"usage"`
}

type chatChoice struct {
	Index        int          `json:"index"`
	Message      *chatMessage `json:"message,omitempty"`
	Delta        *chatDelta   `json:"delta,omitempty"`
	FinishReason string       `json:"finish_reason"`
}

type chatDelta struct {
	Role      string         `json:"role,omitempty"`
	Content   string         `json:"content,omitempty"`
	ToolCalls []chatToolCall `json:"tool_calls,omitempty"`
}

type chatChunk struct {
	ID      string       `json:"id"`
	Object  string       `json:"object"`
	Created int64        `json:"created"`
	Model   string       `json:"model"`
	Choices []chatChoice `json:"choices"`
}

// textContent flattens OpenAI's content field, which is either a plain string
// or an array of typed parts, into its text. The second result is false when
// any part is not text: an image part cannot be tokenized, so toUpstream
// refuses it on the cloud route and validates it for the local one (D9).
func (m chatMessage) textContent() (string, bool) {
	if len(m.Content) == 0 {
		return "", true
	}

	var asString string
	if err := json.Unmarshal(m.Content, &asString); err == nil {
		return asString, true
	}

	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(m.Content, &parts); err != nil {
		return "", false
	}

	var b strings.Builder
	textOnly := true
	for _, p := range parts {
		switch p.Type {
		case "text", "":
			b.WriteString(p.Text)
		default:
			textOnly = false
		}
	}
	return b.String(), textOnly
}

// contentPart is the subset of OpenAI's content-part schema the local path
// accepts. Re-encoding through this type, rather than forwarding the client's
// bytes, drops any field the gateway has not validated.
type contentPart struct {
	Type     string    `json:"type"`
	Text     string    `json:"text,omitempty"`
	ImageURL *imageURL `json:"image_url,omitempty"`
}

type imageURL struct {
	URL    string `json:"url"`
	Detail string `json:"detail,omitempty"`
}

// localImagePrefixes are the only image sources the local path forwards:
// inline data. A remote URL would make the inference daemon fetch from the
// network — egress from a process with no business on it — so it is refused.
var localImagePrefixes = []string{
	"data:image/png;base64,",
	"data:image/jpeg;base64,",
	"data:image/jpg;base64,",
	"data:image/gif;base64,",
	"data:image/webp;base64,",
}

// localParts validates a multi-part user turn for the local path (D9) and
// returns it re-encoded. Any part that is not text or an inline image refuses
// the whole request: nothing is silently dropped.
func (m chatMessage) localParts() (json.RawMessage, error) {
	var parts []contentPart
	if err := json.Unmarshal(m.Content, &parts); err != nil {
		return nil, errors.New("message content is neither a string nor an array of content parts")
	}
	if m.Role != upstream.RoleUser {
		return nil, fmt.Errorf("image content is accepted in user turns only, not %q", m.Role)
	}
	for i := range parts {
		p := &parts[i]
		switch p.Type {
		case "text", "":
			p.Type = "text"
			p.ImageURL = nil
		case "image_url":
			if p.ImageURL == nil || !hasAnyPrefix(p.ImageURL.URL, localImagePrefixes) {
				return nil, fmt.Errorf("content part %d: only inline base64 PNG, JPEG, GIF or WebP "+
					"images are forwarded; remote image URLs are refused", i)
			}
			p.Text = ""
		default:
			return nil, fmt.Errorf("content part %d: type %q is not supported; the gateway forwards "+
				"text and inline images only", i, p.Type)
		}
	}
	return json.Marshal(parts)
}

func hasAnyPrefix(s string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// toUpstream converts the wire request into the provider-neutral shape.
//
// leavesHost is the router's verdict for this model. Content that cannot be
// tokenized — any non-text part — is refused when it is true, whatever the
// tokenization mode, and carried through (validated) only when it is false.
func (r *chatRequest) toUpstream(leavesHost bool) (upstream.Request, error) {
	out := upstream.Request{
		Model:       r.Model,
		MaxTokens:   r.MaxTokens,
		Temperature: r.Temperature,
		TopP:        r.TopP,
		Stop:        r.Stop,
	}

	for _, m := range r.Messages {
		text, textOnly := m.textContent()
		var parts json.RawMessage
		if !textOnly {
			if leavesHost {
				return out, errNonTextContent
			}
			var err error
			if parts, err = m.localParts(); err != nil {
				return out, err
			}
		}

		msg := upstream.Message{
			Role:       m.Role,
			Content:    text,
			ToolCallID: m.ToolCallID,
			Parts:      parts,
		}
		for _, tc := range m.ToolCalls {
			args := tc.Function.Arguments
			if strings.TrimSpace(args) == "" {
				args = "{}"
			}
			msg.ToolCalls = append(msg.ToolCalls, upstream.ToolCall{
				ID:        tc.ID,
				Name:      tc.Function.Name,
				Arguments: json.RawMessage(args),
			})
		}

		// "developer" is the newer OpenAI name for the system role. Left as
		// is it would reach the Messages API as a user turn.
		if m.Role == upstream.RoleSystem || m.Role == "developer" {
			if out.System == "" {
				out.System = text
			} else {
				out.System += "\n\n" + text
			}
			continue
		}
		out.Messages = append(out.Messages, msg)
	}

	// Tools the client declared itself, alongside the ones the gateway offers
	// from its own MCP servers.
	for _, t := range r.Tools {
		if t.Function.Name == "" {
			continue
		}
		out.Tools = append(out.Tools, upstream.Tool{
			Name:        t.Function.Name,
			Description: t.Function.Description,
			InputSchema: t.Function.Parameters,
		})
	}
	return out, nil
}

func toolCallsToWire(calls []upstream.ToolCall) []chatToolCall {
	if len(calls) == 0 {
		return nil
	}
	out := make([]chatToolCall, 0, len(calls))
	for _, c := range calls {
		var wire chatToolCall
		wire.ID = c.ID
		wire.Type = "function"
		wire.Function.Name = c.Name
		wire.Function.Arguments = string(c.Arguments)
		out = append(out, wire)
	}
	return out
}

// finishReason maps provider stop reasons onto the OpenAI vocabulary clients
// branch on.
func finishReason(stopReason string) string {
	switch stopReason {
	case "end_turn", "stop_sequence", "stop":
		return "stop"
	case "max_tokens", "length":
		return "length"
	case "tool_use", "tool_calls":
		return "tool_calls"
	case "":
		return "stop"
	default:
		return stopReason
	}
}
