// Package hasher is the gateway's client for the local tokenization middleware.
//
// It speaks the same contract the Filesystem MCP server uses, so both paths
// through the workstation — chat and file I/O — mint and revert surrogates in
// one shared vault. That is what lets the model read a config file on the file
// path and then talk about its contents on the chat path without either side
// seeing a real value.
//
// The client fails closed everywhere. If llm-hasher is unreachable, a prompt is
// not sent unredacted and a response is not rendered unreverted; the request
// simply fails.
package hasher

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// LoopbackHosts are the only addresses the client will POST plaintext to.
var LoopbackHosts = map[string]bool{
	"localhost": true,
	"127.0.0.1": true,
	"::1":       true,
	"[::1]":     true,
}

// Client talks to llm-hasher over loopback.
type Client struct {
	baseURL string
	http    *http.Client
}

// New builds a client for baseURL, e.g. http://127.0.0.1:8081/v1.
//
// A non-loopback endpoint is refused: raw prompts are POSTed to this address
// before they are scrubbed, so pointing it off-host would put exactly the
// material this architecture protects onto the wire in the clear.
func New(baseURL string, timeout time.Duration) (*Client, error) {
	u, err := url.Parse(baseURL)
	if err != nil {
		return nil, fmt.Errorf("hasher: bad endpoint %q: %w", baseURL, err)
	}
	if !LoopbackHosts[u.Hostname()] {
		return nil, fmt.Errorf("hasher: endpoint host %q is not loopback; raw prompts are "+
			"POSTed there before tokenization", u.Hostname())
	}
	return &Client{
		baseURL: trimSlash(u.String()),
		http:    &http.Client{Timeout: timeout},
	}, nil
}

type textRequest struct {
	Text      string `json:"text"`
	SessionID string `json:"session_id"`
	Partial   bool   `json:"partial,omitempty"`
}

type textResponse struct {
	Text         string  `json:"text"`
	SessionID    string  `json:"session_id"`
	Replacements int     `json:"replacements"`
	Pending      *string `json:"pending"`
	Entities     []struct {
		Type  string `json:"entity_type"`
		Token string `json:"token"`
	} `json:"entities"`
}

// Tokenize scrubs text on its way out of the workstation.
func (c *Client) Tokenize(ctx context.Context, sessionID, text string) (string, error) {
	if text == "" {
		return "", nil
	}
	resp, err := c.post(ctx, "/tokenize", sessionID, text, false)
	if err != nil {
		return "", err
	}
	return resp.Text, nil
}

// Detokenize restores plaintext on its way back to the developer.
func (c *Client) Detokenize(ctx context.Context, sessionID, text string) (string, error) {
	if text == "" {
		return "", nil
	}
	resp, err := c.post(ctx, "/detokenize", sessionID, text, false)
	if err != nil {
		return "", err
	}
	return resp.Text, nil
}

// DetokenizePartial is the streaming form of Detokenize. llm-hasher reverts
// the longest prefix of text that cannot cut through a surrogate still
// arriving, and returns the rest untouched as pending, for the caller to
// prepend to the next fragment. Only llm-hasher knows the live token set, so
// only it can place that cut correctly.
func (c *Client) DetokenizePartial(ctx context.Context, sessionID, text string) (released, pending string, err error) {
	if text == "" {
		return "", "", nil
	}
	resp, err := c.post(ctx, "/detokenize", sessionID, text, true)
	if err != nil {
		return "", "", err
	}
	if resp.Pending == nil {
		// Without pending the far end did not honour partial mode, and
		// treating its answer as complete would re-open the split-surrogate
		// bug. (Current llm-hasher builds reject an unknown field outright.)
		return "", "", fmt.Errorf("hasher: /detokenize ignored \"partial\"; llm-hasher is too old for streaming")
	}
	return resp.Text, *resp.Pending, nil
}

// TokenStats describes the live surrogate set without revealing any plaintext.
type TokenStats struct {
	Count         int `json:"count"`
	MaxTokenBytes int `json:"max_token_bytes"`
}

// Tokens reports how wide the streaming window has to be. A window narrower
// than the longest live token cannot rejoin a surrogate split across frames.
func (c *Client) Tokens(ctx context.Context, sessionID string) (TokenStats, error) {
	var stats TokenStats

	endpoint := c.baseURL + "/tokens?session_id=" + url.QueryEscape(sessionID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return stats, fmt.Errorf("hasher: building tokens request: %w", err)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return stats, fmt.Errorf("hasher: unreachable at %s: %w", c.baseURL, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return stats, fmt.Errorf("hasher: GET /tokens returned HTTP %d", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(&stats); err != nil {
		return stats, fmt.Errorf("hasher: decoding tokens response: %w", err)
	}
	return stats, nil
}

// Health reports whether the middleware is answering.
func (c *Client) Health(ctx context.Context) error {
	// /healthz sits at the service root, not under the /v1 prefix.
	endpoint := trimSuffix(c.baseURL, "/v1") + "/healthz"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("hasher: unreachable at %s: %w", endpoint, err)
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("hasher: /healthz returned HTTP %d", resp.StatusCode)
	}
	return nil
}

func (c *Client) post(ctx context.Context, path, sessionID, text string, partial bool) (*textResponse, error) {
	body, err := json.Marshal(textRequest{Text: text, SessionID: sessionID, Partial: partial})
	if err != nil {
		return nil, fmt.Errorf("hasher: encoding request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("hasher: building request: %w", err)
	}
	req.Header.Set("content-type", "application/json")
	req.Header.Set("accept", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		// No fallback path by design: the alternative to failing here is
		// sending unredacted text to a cloud provider.
		return nil, fmt.Errorf("hasher: unreachable at %s%s; refusing to move text without it: %w",
			c.baseURL, path, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("hasher: %s returned HTTP %d", path, resp.StatusCode)
	}

	var decoded textResponse
	if err := json.NewDecoder(resp.Body).Decode(&decoded); err != nil {
		return nil, fmt.Errorf("hasher: decoding %s response: %w", path, err)
	}
	return &decoded, nil
}

func trimSlash(s string) string {
	for len(s) > 0 && s[len(s)-1] == '/' {
		s = s[:len(s)-1]
	}
	return s
}

func trimSuffix(s, suffix string) string {
	if len(s) >= len(suffix) && s[len(s)-len(suffix):] == suffix {
		return s[:len(s)-len(suffix)]
	}
	return s
}
