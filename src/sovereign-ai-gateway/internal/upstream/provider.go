// Package upstream abstracts the model backends the gateway routes to.
//
// Two exist, and the split is the hybrid thesis of the whole workstation made
// executable: local models serve privacy and throughput, frontier models serve
// altitude. The gateway is where the choice is enforced rather than left to
// whichever tool happens to be making the call.
//
//	anthropic  frontier reasoning, over the network, tokenized payloads only
//	openai     the local Ollama or LM Studio endpoint, raw payloads, on-host
//
// The internal request shape below is provider-neutral so the tokenization and
// tool-loop logic above it never branches on which backend is in play — a
// prompt is scrubbed identically whether or not it is about to leave the host.
package upstream

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

// ErrMediaOffHost is returned by a provider that sends requests off the host
// when a message carries non-text parts. The API layer refuses such requests
// before they reach a provider; this is the second layer, so a future caller
// that forgets the first still cannot ship an unscannable image to the cloud.
var ErrMediaOffHost = errors.New("upstream: image content may not leave the host")

// Role values for a Message.
const (
	RoleSystem    = "system"
	RoleUser      = "user"
	RoleAssistant = "assistant"
	RoleTool      = "tool"
)

// Message is one turn in a conversation.
type Message struct {
	Role    string
	Content string
	// ToolCalls is set on an assistant turn that asked for tool execution.
	ToolCalls []ToolCall
	// ToolCallID is set on a tool-result turn, matching the call it answers.
	ToolCallID string
	// Parts carries the turn as an OpenAI content-part array when it holds
	// images. Set only on a user turn routed to the local provider (D9), after
	// the API layer has validated every part; Content then holds the same
	// turn's text, flattened. Providers that leave the host refuse it.
	Parts json.RawMessage
}

// HasMedia reports whether any message carries non-text parts.
func (r Request) HasMedia() bool {
	for _, m := range r.Messages {
		if len(m.Parts) > 0 {
			return true
		}
	}
	return false
}

// ToolCall is the model asking for a local tool to be run.
//
// It arrives in a *response*. Nothing in this package ever accepts an inbound
// connection from a provider — the C4 validation report's finding #11.
type ToolCall struct {
	ID        string
	Name      string
	Arguments json.RawMessage
}

// Tool is a capability offered to the model, sourced from an MCP server.
type Tool struct {
	Name        string
	Description string
	InputSchema json.RawMessage
}

// Request is a provider-neutral completion request.
type Request struct {
	Model       string
	System      string
	Messages    []Message
	Tools       []Tool
	MaxTokens   int
	Temperature *float64
	TopP        *float64
	Stop        []string
}

// Usage reports token counts, passed through for cost accounting.
type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

// Response is a completed turn.
type Response struct {
	Text       string
	ToolCalls  []ToolCall
	StopReason string
	Model      string
	Usage      Usage
}

// DeltaFunc receives text fragments as they arrive. Returning an error aborts
// the stream — which is how a detokenization failure downstream stops the
// response rather than showing surrogates to the developer.
type DeltaFunc func(text string) error

// Provider is a model backend.
type Provider interface {
	// Name identifies the provider in logs and routing decisions.
	Name() string
	// RequiresCredential reports whether Complete and Stream need an API key.
	// The local provider does not, which is why a key is never fetched for it.
	RequiresCredential() bool
	// Complete performs a non-streaming request.
	Complete(ctx context.Context, req Request, credential string) (*Response, error)
	// Stream performs a streaming request, invoking onDelta per text fragment
	// and returning the assembled response.
	Stream(ctx context.Context, req Request, credential string, onDelta DeltaFunc) (*Response, error)
}

// Router picks a provider for a model name.
type Router struct {
	// CloudPrefixes route to the cloud provider. Anything else is local.
	CloudPrefixes []string
	Cloud         Provider
	Local         Provider
}

// Route returns the provider for a model, and whether the request leaves the
// host. The caller uses the second value to decide whether tokenization is
// mandatory — a local model sees raw text by design, since nothing leaves.
func (r *Router) Route(model string) (Provider, bool, error) {
	for _, prefix := range r.CloudPrefixes {
		if prefix != "" && len(model) >= len(prefix) && model[:len(prefix)] == prefix {
			if r.Cloud == nil {
				return nil, false, fmt.Errorf("model %q routes to the cloud provider, which is not configured", model)
			}
			return r.Cloud, true, nil
		}
	}
	if r.Local == nil {
		return nil, false, fmt.Errorf("model %q routes to the local provider, which is not configured", model)
	}
	return r.Local, false, nil
}
