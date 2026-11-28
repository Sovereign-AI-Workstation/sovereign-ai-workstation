// Package mcp is the gateway's JSON-RPC Tool Interceptor.
//
// C4 L3 component: "JSON-RPC Tool Interceptor" — described there as the core
// differentiator of the architecture. A frontier model never touches the
// workstation's filesystem. It emits a tool-use request in its *response*; the
// gateway executes that request locally against a sandboxed MCP server it
// spawned itself, and sends the result back on the next request it initiates.
//
// That asymmetry is the point, and it is the correction the C4 validation
// report asks for (finding #11): there is no inbound listener, and the cloud
// never opens a connection into the sovereign host. Every byte of traffic is
// outbound, initiated here.
//
// Transport is newline-delimited JSON over the child process's stdin/stdout,
// matching the Filesystem MCP server's StdioTransportEngine. stderr is drained
// separately into the gateway's log so a chatty child cannot deadlock on a
// full pipe buffer.
package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"
)

// ProtocolVersion is the MCP revision this client negotiates.
const ProtocolVersion = "2024-11-05"

// maxFrameBytes mirrors the server's own frame ceiling.
const maxFrameBytes = 32 * 1024 * 1024

// Tool is one capability the server advertises.
type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

// ToolResult is the outcome of a tools/call.
type ToolResult struct {
	Content []ContentBlock `json:"content"`
	IsError bool           `json:"isError"`
}

// ContentBlock is one piece of a tool result.
type ContentBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// Text flattens a result's blocks into a single string.
func (r ToolResult) Text() string {
	var out string
	for _, c := range r.Content {
		out += c.Text
	}
	return out
}

type jsonRPCRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      *int64 `json:"id,omitempty"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type jsonRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      *int64          `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *jsonRPCError   `json:"error"`
}

type jsonRPCError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

func (e *jsonRPCError) Error() string {
	return fmt.Sprintf("mcp: server error %d: %s", e.Code, e.Message)
}

// Client owns one MCP server subprocess.
type Client struct {
	name string
	cmd  *exec.Cmd
	log  *slog.Logger

	stdin  io.WriteCloser
	stdout *bufio.Reader

	// writeMu serialises frames: two concurrent tool calls must not interleave
	// halves of a line on the child's stdin.
	writeMu sync.Mutex

	nextID  atomic.Int64
	pending sync.Map // int64 -> chan jsonRPCResponse

	tools   []Tool
	toolsMu sync.RWMutex

	closeOnce sync.Once
	done      chan struct{}
	readErr   atomic.Value // error
}

// Options configures a Client.
type Options struct {
	// Name identifies the server in logs and in namespaced tool names.
	Name string
	// Command and Args launch the server, e.g. podman run --rm -i ...
	Command string
	Args    []string
	// Env is the child's entire environment. Nil and empty both mean an empty
	// environment: nothing is inherited from the gateway, so its credential
	// variables cannot leak into a process that touches the filesystem.
	Env    []string
	Logger *slog.Logger
}

// Start launches the server and completes the MCP initialize handshake.
func Start(ctx context.Context, opts Options) (*Client, error) {
	log := opts.Logger
	if log == nil {
		log = slog.Default()
	}

	cmd := exec.Command(opts.Command, opts.Args...)
	// exec.Cmd treats a nil Env as "inherit the parent's environment", which
	// would hand CREDENTIAL_AUTH_VALUE, an env: API key and everything else
	// the gateway was started with to the tool server. A non-nil slice, even
	// an empty one, means exactly that environment and nothing more.
	cmd.Env = append([]string{}, opts.Env...)

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("mcp: opening stdin for %s: %w", opts.Name, err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("mcp: opening stdout for %s: %w", opts.Name, err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, fmt.Errorf("mcp: opening stderr for %s: %w", opts.Name, err)
	}

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("mcp: starting %s (%s): %w", opts.Name, opts.Command, err)
	}

	c := &Client{
		name:   opts.Name,
		cmd:    cmd,
		log:    log.With("mcp_server", opts.Name),
		stdin:  stdin,
		stdout: bufio.NewReaderSize(stdout, 64*1024),
		done:   make(chan struct{}),
	}

	go c.readLoop()
	go c.drainStderr(stderr)

	if err := c.initialize(ctx); err != nil {
		_ = c.Close()
		return nil, err
	}
	return c, nil
}

// Name is the server's identifier.
func (c *Client) Name() string { return c.name }

// Alive reports whether the server's stdout is still open, which is as long as
// the subprocess is running. Nothing restarts an exited server; the gateway's
// /readyz reports it so the failure is visible before the next tool call.
func (c *Client) Alive() bool {
	select {
	case <-c.done:
		return false
	default:
		return true
	}
}

// Tools returns the capabilities advertised at startup.
func (c *Client) Tools() []Tool {
	c.toolsMu.RLock()
	defer c.toolsMu.RUnlock()
	out := make([]Tool, len(c.tools))
	copy(out, c.tools)
	return out
}

// initialize performs the handshake and caches the tool list.
func (c *Client) initialize(ctx context.Context) error {
	initParams := map[string]any{
		"protocolVersion": ProtocolVersion,
		"capabilities":    map[string]any{},
		"clientInfo": map[string]any{
			"name":    "sovereign-ai-gateway",
			"version": "1.0.0",
		},
	}
	if _, err := c.call(ctx, "initialize", initParams); err != nil {
		return fmt.Errorf("mcp: initialize failed for %s: %w", c.name, err)
	}

	// The server treats tools/call before this notification as a protocol error.
	if err := c.notify("notifications/initialized", map[string]any{}); err != nil {
		return fmt.Errorf("mcp: sending initialized notification: %w", err)
	}

	raw, err := c.call(ctx, "tools/list", map[string]any{})
	if err != nil {
		return fmt.Errorf("mcp: tools/list failed for %s: %w", c.name, err)
	}
	var listed struct {
		Tools []Tool `json:"tools"`
	}
	if err := json.Unmarshal(raw, &listed); err != nil {
		return fmt.Errorf("mcp: decoding tools/list from %s: %w", c.name, err)
	}

	c.toolsMu.Lock()
	c.tools = listed.Tools
	c.toolsMu.Unlock()

	names := make([]string, 0, len(listed.Tools))
	for _, t := range listed.Tools {
		names = append(names, t.Name)
	}
	c.log.Info("mcp server ready", "tools", names)
	return nil
}

// CallTool executes one tool and returns its result.
//
// Arguments arrive from the model and are passed through untouched: this
// client does no sandboxing of its own, because the MCP server's own
// PathValidator is the component that owns that decision, and duplicating the
// check here would create two places for the rules to drift apart.
func (c *Client) CallTool(ctx context.Context, name string, arguments json.RawMessage) (*ToolResult, error) {
	if len(arguments) == 0 {
		arguments = json.RawMessage(`{}`)
	}
	params := map[string]any{
		"name":      name,
		"arguments": json.RawMessage(arguments),
	}

	raw, err := c.call(ctx, "tools/call", params)
	if err != nil {
		var rpcErr *jsonRPCError
		if errors.As(err, &rpcErr) {
			// A tool that refuses — a path outside the sandbox, a missing file —
			// is a normal outcome the model should see and react to, not a
			// gateway failure.
			return &ToolResult{
				Content: []ContentBlock{{Type: "text", Text: rpcErr.Message}},
				IsError: true,
			}, nil
		}
		return nil, err
	}

	var result ToolResult
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, fmt.Errorf("mcp: decoding tools/call result: %w", err)
	}
	return &result, nil
}

// call sends a request and waits for its matching response.
func (c *Client) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	id := c.nextID.Add(1)
	ch := make(chan jsonRPCResponse, 1)
	c.pending.Store(id, ch)
	defer c.pending.Delete(id)

	if err := c.send(jsonRPCRequest{JSONRPC: "2.0", ID: &id, Method: method, Params: params}); err != nil {
		return nil, err
	}

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-c.done:
		if err, ok := c.readErr.Load().(error); ok && err != nil {
			return nil, fmt.Errorf("mcp: %s exited: %w", c.name, err)
		}
		return nil, fmt.Errorf("mcp: %s exited before answering %s", c.name, method)
	case resp := <-ch:
		if resp.Error != nil {
			return nil, resp.Error
		}
		return resp.Result, nil
	}
}

// notify sends a request with no id, which expects no response.
func (c *Client) notify(method string, params any) error {
	return c.send(jsonRPCRequest{JSONRPC: "2.0", Method: method, Params: params})
}

func (c *Client) send(req jsonRPCRequest) error {
	line, err := json.Marshal(req)
	if err != nil {
		return fmt.Errorf("mcp: encoding %s: %w", req.Method, err)
	}
	// A frame is one line, so an embedded newline would desynchronise the
	// server's reader. json.Marshal escapes them, but the length check below
	// guards the other failure mode.
	if len(line) > maxFrameBytes {
		return fmt.Errorf("mcp: %s frame is %d bytes, over the %d limit", req.Method, len(line), maxFrameBytes)
	}

	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if _, err := c.stdin.Write(append(line, '\n')); err != nil {
		return fmt.Errorf("mcp: writing to %s: %w", c.name, err)
	}
	return nil
}

// readLoop consumes response frames until the child's stdout closes.
func (c *Client) readLoop() {
	defer close(c.done)

	for {
		line, err := c.stdout.ReadBytes('\n')
		if len(line) > 0 {
			c.dispatch(line)
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				c.readErr.Store(err)
				c.log.Error("mcp stdout read failed", "error", err)
			}
			return
		}
	}
}

func (c *Client) dispatch(line []byte) {
	var resp jsonRPCResponse
	if err := json.Unmarshal(line, &resp); err != nil {
		// Not a frame we can route. Logging the raw line would risk copying
		// file content into the gateway's log, so only the size is recorded.
		c.log.Warn("unparseable frame from mcp server", "bytes", len(line))
		return
	}
	if resp.ID == nil {
		return // a server-initiated notification; nothing here subscribes yet
	}
	if ch, ok := c.pending.Load(*resp.ID); ok {
		// Non-blocking: the channel holds one response, and a server that
		// answers the same id twice must not wedge the read loop — every
		// later call would then hang until its context expired.
		select {
		case ch.(chan jsonRPCResponse) <- resp:
		default:
			c.log.Warn("duplicate response from mcp server", "id", *resp.ID)
		}
	}
}

// drainStderr forwards the child's diagnostics into the gateway log. Without
// this the child blocks once the stderr pipe buffer fills.
func (c *Client) drainStderr(stderr io.ReadCloser) {
	scanner := bufio.NewScanner(stderr)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		c.log.Debug("mcp server stderr", "line", scanner.Text())
	}
}

// Close shuts the server down: stdin first, so it can exit cleanly, then a
// kill if it does not.
//
// cmd.Wait closes the stdout pipe as soon as the process exits, so it must not
// run until readLoop has drained stdout to EOF — otherwise the final frames
// are lost and readLoop logs a spurious "file already closed".
func (c *Client) Close() error {
	c.closeOnce.Do(func() {
		_ = c.stdin.Close()

		select {
		case <-c.done:
		case <-time.After(5 * time.Second):
			c.log.Warn("mcp server did not exit after stdin closed; killing")
			if c.cmd.Process != nil {
				_ = c.cmd.Process.Kill()
			}
			// A grandchild that inherited stdout could keep it open after the
			// kill; do not let that hang shutdown. Wait closes the pipe.
			select {
			case <-c.done:
			case <-time.After(2 * time.Second):
			}
		}
		_ = c.cmd.Wait()
	})
	return nil
}
