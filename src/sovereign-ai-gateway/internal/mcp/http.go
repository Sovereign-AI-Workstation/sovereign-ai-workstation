package mcp

// Streamable HTTP transport (MCP 2025-03-26 and later), for a tool server that
// runs as its own service rather than as a child of the gateway. Added
// 2026-10-21 for the Structurizr MCP server, which speaks stateless HTTP only.
//
// The trust model is the stdio one: arguments reach this client already
// detokenized (api.executeTool), and the result is tokenized again before it
// leaves for a cloud model. So the endpoint sees plaintext, and the same rule
// holds as for LOCAL_BASE_URL: it must be on this host. config refuses a
// non-loopback URL; this file refuses again at dial time, does not follow
// redirects, and ignores proxy variables, so neither DNS, a 30x nor
// HTTP_PROXY can move the plaintext off the host.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// HTTPProtocolVersion is the revision requested over HTTP. Streamable HTTP does
// not exist in 2024-11-05, which the stdio client still negotiates. The
// server's answer is what is used afterwards.
const HTTPProtocolVersion = "2025-06-18"

// HTTPOptions configures an HTTPClient.
type HTTPOptions struct {
	Name string
	// URL is the MCP endpoint, e.g. http://127.0.0.1:8091/mcp.
	URL string
	// CallTimeout bounds one request when the caller's context has no
	// earlier deadline. Zero means 60 s.
	CallTimeout time.Duration
	Logger      *slog.Logger
}

// HTTPClient drives one MCP server over Streamable HTTP. It satisfies the
// same api.ToolServer interface as Client.
type HTTPClient struct {
	name     string
	endpoint string
	timeout  time.Duration
	http     *http.Client
	log      *slog.Logger

	nextID atomic.Int64

	mu              sync.RWMutex
	sessionID       string
	protocolVersion string
	tools           []Tool
}

// errNotLoopback is returned by the dialer for any non-loopback address.
var errNotLoopback = errors.New("mcp: refusing to connect to a non-loopback address")

func loopbackOnly(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("%w: %s", errNotLoopback, address)
	}
	return nil
}

func newLoopbackHTTPClient() *http.Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second, Control: loopbackOnly}
	return &http.Client{
		Transport: &http.Transport{
			// nil Proxy: HTTP_PROXY in the gateway's environment must not
			// route plaintext tool arguments through a proxy.
			Proxy:                 nil,
			DialContext:           dialer.DialContext,
			MaxIdleConns:          4,
			IdleConnTimeout:       60 * time.Second,
			ResponseHeaderTimeout: 60 * time.Second,
			DisableCompression:    true,
		},
		// A redirect could point anywhere; the response is the answer.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// StartHTTP connects to the server and completes the initialize handshake,
// retrying refused connections until ctx expires: under systemd the server
// and the gateway start side by side, and a JVM listens seconds after its
// unit counts as started. Any other failure is returned at once.
func StartHTTP(ctx context.Context, opts HTTPOptions) (*HTTPClient, error) {
	log := opts.Logger
	if log == nil {
		log = slog.Default()
	}
	timeout := opts.CallTimeout
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	c := &HTTPClient{
		name:     opts.Name,
		endpoint: opts.URL,
		timeout:  timeout,
		http:     newLoopbackHTTPClient(),
		log:      log.With("mcp_server", opts.Name),
	}

	delay := 250 * time.Millisecond
	for {
		err := c.initialize(ctx)
		if err == nil {
			return c, nil
		}
		if !isConnRefused(err) {
			return nil, err
		}
		c.log.Info("mcp server not listening yet; retrying", "retry_in", delay.String())
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("mcp: %s did not come up before the start deadline: %w", c.name, err)
		case <-time.After(delay):
		}
		if delay < 2*time.Second {
			delay *= 2
		}
	}
}

func isConnRefused(err error) bool {
	return errors.Is(err, syscall.ECONNREFUSED)
}

// Name is the server's identifier.
func (c *HTTPClient) Name() string { return c.name }

// Tools returns the capabilities advertised at startup.
func (c *HTTPClient) Tools() []Tool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]Tool, len(c.tools))
	copy(out, c.tools)
	return out
}

// Close ends the session if the server issued one. A stateless server issues
// none, and then there is nothing to release.
func (c *HTTPClient) Close() error {
	c.mu.RLock()
	sid := c.sessionID
	c.mu.RUnlock()
	if sid == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, c.endpoint, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("Mcp-Session-Id", sid)
	if resp, err := c.http.Do(req); err == nil {
		_ = resp.Body.Close()
	}
	return nil
}

func (c *HTTPClient) initialize(ctx context.Context) error {
	initParams := map[string]any{
		"protocolVersion": HTTPProtocolVersion,
		"capabilities":    map[string]any{},
		"clientInfo": map[string]any{
			"name":    "sovereign-ai-gateway",
			"version": "1.0.0",
		},
	}
	raw, err := c.call(ctx, "initialize", initParams)
	if err != nil {
		return fmt.Errorf("mcp: initialize failed for %s: %w", c.name, err)
	}
	var init struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	if err := json.Unmarshal(raw, &init); err != nil {
		return fmt.Errorf("mcp: decoding initialize result from %s: %w", c.name, err)
	}
	if init.ProtocolVersion == "" {
		return fmt.Errorf("mcp: %s returned no protocolVersion", c.name)
	}
	c.mu.Lock()
	c.protocolVersion = init.ProtocolVersion
	c.mu.Unlock()

	if err := c.notify(ctx, "notifications/initialized", map[string]any{}); err != nil {
		return fmt.Errorf("mcp: sending initialized notification to %s: %w", c.name, err)
	}

	raw, err = c.call(ctx, "tools/list", map[string]any{})
	if err != nil {
		return fmt.Errorf("mcp: tools/list failed for %s: %w", c.name, err)
	}
	var listed struct {
		Tools []Tool `json:"tools"`
	}
	if err := json.Unmarshal(raw, &listed); err != nil {
		return fmt.Errorf("mcp: decoding tools/list from %s: %w", c.name, err)
	}
	c.mu.Lock()
	c.tools = listed.Tools
	c.mu.Unlock()

	names := make([]string, 0, len(listed.Tools))
	for _, t := range listed.Tools {
		names = append(names, t.Name)
	}
	c.log.Info("mcp server ready", "transport", "http", "protocol", init.ProtocolVersion, "tools", names)
	return nil
}

// CallTool executes one tool. Same contract as Client.CallTool: a JSON-RPC
// error is a tool result the model sees, a transport failure is an error.
func (c *HTTPClient) CallTool(ctx context.Context, name string, arguments json.RawMessage) (*ToolResult, error) {
	if len(arguments) == 0 {
		arguments = json.RawMessage(`{}`)
	}
	raw, err := c.call(ctx, "tools/call", map[string]any{"name": name, "arguments": arguments})
	if err != nil {
		var rpcErr *jsonRPCError
		if errors.As(err, &rpcErr) {
			return &ToolResult{Content: []ContentBlock{{Type: "text", Text: rpcErr.Message}}, IsError: true}, nil
		}
		return nil, err
	}
	var result ToolResult
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, fmt.Errorf("mcp: decoding tools/call result: %w", err)
	}
	return &result, nil
}

// bounded applies the per-call timeout unless the caller set an earlier one.
// It covers the whole exchange, body included.
func (c *HTTPClient) bounded(ctx context.Context) (context.Context, context.CancelFunc) {
	if d, ok := ctx.Deadline(); ok && time.Until(d) <= c.timeout {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, c.timeout)
}

func (c *HTTPClient) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	ctx, cancel := c.bounded(ctx)
	defer cancel()
	id := c.nextID.Add(1)
	resp, err := c.post(ctx, jsonRPCRequest{JSONRPC: "2.0", ID: &id, Method: method, Params: params})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("mcp: %s answered %s with HTTP %d", c.name, method, resp.StatusCode)
	}
	if method == "initialize" {
		if sid := resp.Header.Get("Mcp-Session-Id"); sid != "" {
			c.mu.Lock()
			c.sessionID = sid
			c.mu.Unlock()
		}
	}

	body := io.LimitReader(resp.Body, maxFrameBytes+1)
	mediaType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	var msg jsonRPCResponse
	switch mediaType {
	case "application/json":
		data, err := io.ReadAll(body)
		if err != nil {
			return nil, fmt.Errorf("mcp: reading %s response from %s: %w", method, c.name, err)
		}
		if len(data) > maxFrameBytes {
			return nil, fmt.Errorf("mcp: %s response from %s is over the %d-byte limit", method, c.name, maxFrameBytes)
		}
		if err := json.Unmarshal(data, &msg); err != nil {
			return nil, fmt.Errorf("mcp: decoding %s response from %s: %w", method, c.name, err)
		}
	case "text/event-stream":
		found, err := readSSEResponse(body, id)
		if err != nil {
			return nil, fmt.Errorf("mcp: %s stream from %s: %w", method, c.name, err)
		}
		msg = *found
	default:
		return nil, fmt.Errorf("mcp: %s answered %s with content type %q", c.name, method, resp.Header.Get("Content-Type"))
	}

	if msg.ID == nil || *msg.ID != id {
		return nil, fmt.Errorf("mcp: %s answered %s with a mismatched id", c.name, method)
	}
	if msg.Error != nil {
		return nil, msg.Error
	}
	return msg.Result, nil
}

// readSSEResponse returns the JSON-RPC response with the given id from an
// event stream, skipping server notifications and requests on the way.
func readSSEResponse(r io.Reader, id int64) (*jsonRPCResponse, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), maxFrameBytes)
	var data bytes.Buffer
	flush := func() (*jsonRPCResponse, bool) {
		defer data.Reset()
		if data.Len() == 0 {
			return nil, false
		}
		var msg jsonRPCResponse
		if err := json.Unmarshal(data.Bytes(), &msg); err != nil || msg.ID == nil || *msg.ID != id {
			return nil, false
		}
		return &msg, true
	}
	for scanner.Scan() {
		line := scanner.Text()
		switch {
		case line == "":
			if msg, ok := flush(); ok {
				return msg, nil
			}
		case strings.HasPrefix(line, "data:"):
			if data.Len() > 0 {
				data.WriteByte('\n')
			}
			data.WriteString(strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
			if data.Len() > maxFrameBytes {
				return nil, fmt.Errorf("event over the %d-byte limit", maxFrameBytes)
			}
		}
		// event:, id:, retry: and comments carry nothing this client needs.
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if msg, ok := flush(); ok {
		return msg, nil
	}
	return nil, errors.New("stream ended without a response")
}

func (c *HTTPClient) notify(ctx context.Context, method string, params any) error {
	ctx, cancel := c.bounded(ctx)
	defer cancel()
	resp, err := c.post(ctx, jsonRPCRequest{JSONRPC: "2.0", Method: method, Params: params})
	if err != nil {
		return err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64*1024))
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted && resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("mcp: %s answered %s with HTTP %d", c.name, method, resp.StatusCode)
	}
	return nil
}

func (c *HTTPClient) post(ctx context.Context, msg jsonRPCRequest) (*http.Response, error) {
	body, err := json.Marshal(msg)
	if err != nil {
		return nil, fmt.Errorf("mcp: encoding %s: %w", msg.Method, err)
	}
	if len(body) > maxFrameBytes {
		return nil, fmt.Errorf("mcp: %s request is %d bytes, over the %d limit", msg.Method, len(body), maxFrameBytes)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("mcp: building %s request: %w", msg.Method, err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	c.mu.RLock()
	if c.sessionID != "" {
		req.Header.Set("Mcp-Session-Id", c.sessionID)
	}
	if c.protocolVersion != "" {
		req.Header.Set("MCP-Protocol-Version", c.protocolVersion)
	}
	c.mu.RUnlock()

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("mcp: %s to %s: %w", msg.Method, c.name, err)
	}
	return resp, nil
}
