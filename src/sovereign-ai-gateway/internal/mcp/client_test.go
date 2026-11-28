package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// The MCP server is a real subprocess speaking newline-delimited JSON-RPC over
// pipes, so the only honest test is to run one. Rather than depend on Node
// being installed, the test binary re-executes itself in a stub-server mode —
// the standard Go helper-process pattern, and portable to any platform the
// gateway builds on.
const helperEnvVar = "GO_MCP_STUB_SERVER"

func TestMain(m *testing.M) {
	if mode := os.Getenv(helperEnvVar); mode != "" {
		runStubServer(mode)
		return
	}
	os.Exit(m.Run())
}

func startStub(t *testing.T, mode string) *Client {
	t.Helper()

	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("locating the test binary: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	client, err := Start(ctx, Options{
		Name:    "filesystem",
		Command: exe,
		// -test.run selects a test that matches nothing, so the helper does not
		// re-run the suite before reaching its stub-server branch.
		Args: []string{"-test.run=XXX_NO_SUCH_TEST"},
		Env:  append(os.Environ(), helperEnvVar+"="+mode),
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func TestHandshakeAndToolDiscovery(t *testing.T) {
	client := startStub(t, "normal")

	tools := client.Tools()
	if len(tools) != 2 {
		t.Fatalf("want 2 tools, got %d: %+v", len(tools), tools)
	}
	names := []string{tools[0].Name, tools[1].Name}
	if names[0] != "read_file" || names[1] != "write_file" {
		t.Errorf("tools = %v", names)
	}
	if !json.Valid(tools[0].InputSchema) {
		t.Errorf("input schema is not valid JSON: %s", tools[0].InputSchema)
	}
}

func TestCallTool(t *testing.T) {
	client := startStub(t, "normal")

	result, err := client.CallTool(context.Background(), "read_file",
		json.RawMessage(`{"path":"/srv/projects/a.txt"}`))
	if err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	if result.IsError {
		t.Errorf("unexpected error result: %s", result.Text())
	}
	if result.Text() != "contents of /srv/projects/a.txt" {
		t.Errorf("Text() = %q", result.Text())
	}
}

// A tool that refuses — a path outside the sandbox — is a normal outcome the
// model should see and react to, not a gateway failure.
func TestToolErrorBecomesAResultNotAFailure(t *testing.T) {
	client := startStub(t, "normal")

	result, err := client.CallTool(context.Background(), "read_file",
		json.RawMessage(`{"path":"/etc/passwd"}`))
	if err != nil {
		t.Fatalf("CallTool returned a transport error for a refused path: %v", err)
	}
	if !result.IsError {
		t.Error("a refused path should come back as an error result")
	}
	if !strings.Contains(result.Text(), "outside the sandbox") {
		t.Errorf("the refusal reason was lost: %q", result.Text())
	}
}

// Responses can return out of order; each caller must get its own.
func TestConcurrentCallsAreMatchedToTheirResponses(t *testing.T) {
	client := startStub(t, "normal")

	const workers = 8
	type outcome struct {
		want string
		got  string
		err  error
	}
	results := make([]outcome, workers)
	done := make(chan int, workers)

	for i := 0; i < workers; i++ {
		go func(i int) {
			path := fmt.Sprintf("/srv/projects/%d.txt", i)
			res, err := client.CallTool(context.Background(), "read_file",
				json.RawMessage(fmt.Sprintf(`{"path":%q}`, path)))
			results[i] = outcome{want: "contents of " + path, err: err}
			if res != nil {
				results[i].got = res.Text()
			}
			done <- i
		}(i)
	}
	for i := 0; i < workers; i++ {
		<-done
	}

	for i, r := range results {
		if r.err != nil {
			t.Errorf("worker %d: %v", i, r.err)
			continue
		}
		if r.got != r.want {
			t.Errorf("worker %d got %q, want %q — responses were misrouted", i, r.got, r.want)
		}
	}
}

// A server that dies during the handshake must abort startup, so the gateway
// refuses to boot rather than coming up with a silently missing tool set.
func TestStartFailsWhenTheServerDiesDuringHandshake(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("locating the test binary: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	_, err = Start(ctx, Options{
		Name:    "filesystem",
		Command: exe,
		Args:    []string{"-test.run=XXX_NO_SUCH_TEST"},
		Env:     append(os.Environ(), helperEnvVar+"=exit-after-init"),
	})
	if err == nil {
		t.Fatal("expected Start to fail when the server exits mid-handshake")
	}
}

// A server that dies after startup must fail its callers rather than hang them
// until the request deadline.
func TestCallFailsWhenTheServerExits(t *testing.T) {
	client := startStub(t, "exit-after-list")

	deadline := time.Now().Add(5 * time.Second)
	var err error
	for time.Now().Before(deadline) {
		_, err = client.CallTool(context.Background(), "read_file",
			json.RawMessage(`{"path":"/srv/projects/a.txt"}`))
		if err != nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err == nil {
		t.Fatal("expected a call against a dead server to fail")
	}
}

// The child's environment is exactly Options.Env. exec.Cmd would otherwise
// inherit the gateway's own environment — credential variables included.
func TestEnvironmentIsNotInherited(t *testing.T) {
	t.Setenv("GATEWAY_SECRET_PROBE", "leaked")
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("locating the test binary: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	client, err := Start(ctx, Options{
		Name:    "filesystem",
		Command: exe,
		Args:    []string{"-test.run=XXX_NO_SUCH_TEST"},
		Env:     []string{helperEnvVar + "=normal"},
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() { _ = client.Close() }()

	result, err := client.CallTool(ctx, "probe_env", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	if got := result.Text(); got != "" {
		t.Errorf("the gateway's environment leaked into the tool server: %q", got)
	}
}

// Alive turns false once the subprocess is gone, which /readyz reports.
func TestAliveReportsAnExitedServer(t *testing.T) {
	client := startStub(t, "exit-after-list")
	deadline := time.Now().Add(5 * time.Second)
	for client.Alive() && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if client.Alive() {
		t.Error("Alive still true after the server exited")
	}
}

func TestStartFailsOnAMissingCommand(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	_, err := Start(ctx, Options{Name: "nope", Command: "definitely-not-a-real-binary-xyz"})
	if err == nil {
		t.Fatal("expected Start to fail for a missing command")
	}
}

// --- the stub server --------------------------------------------------------

// runStubServer is a minimal MCP server: newline-delimited JSON-RPC on stdio,
// the same framing the real Filesystem MCP server uses.
func runStubServer(mode string) {
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	out := bufio.NewWriter(os.Stdout)
	defer func() { _ = out.Flush() }()

	initialized := false

	for in.Scan() {
		line := strings.TrimSpace(in.Text())
		if line == "" {
			continue
		}

		var req struct {
			ID     *int64          `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			continue
		}

		switch req.Method {
		case "initialize":
			reply(out, req.ID, map[string]any{
				"protocolVersion": ProtocolVersion,
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]any{"name": "stub", "version": "1.0.0"},
			})

		case "notifications/initialized", "initialized":
			initialized = true
			if mode == "exit-after-init" {
				_ = out.Flush()
				os.Exit(0)
			}

		case "tools/list":
			reply(out, req.ID, map[string]any{
				"tools": []map[string]any{
					{
						"name":        "read_file",
						"description": "Read a file inside the sandbox",
						"inputSchema": map[string]any{
							"type":       "object",
							"properties": map[string]any{"path": map[string]any{"type": "string"}},
							"required":   []string{"path"},
						},
					},
					{
						"name":        "write_file",
						"description": "Write a file inside the sandbox",
						"inputSchema": map[string]any{
							"type":       "object",
							"properties": map[string]any{"path": map[string]any{"type": "string"}},
						},
					},
				},
			})
			if mode == "exit-after-list" {
				_ = out.Flush()
				os.Exit(0)
			}

		case "tools/call":
			if !initialized {
				replyError(out, req.ID, -32002, "tools/call before initialized")
				continue
			}
			var params struct {
				Name      string `json:"name"`
				Arguments struct {
					Path string `json:"path"`
				} `json:"arguments"`
			}
			_ = json.Unmarshal(req.Params, &params)

			if params.Name == "probe_env" {
				reply(out, req.ID, map[string]any{
					"content": []map[string]any{{"type": "text", "text": os.Getenv("GATEWAY_SECRET_PROBE")}},
				})
				continue
			}
			if !strings.HasPrefix(params.Arguments.Path, "/srv/projects/") {
				replyError(out, req.ID, -32001,
					fmt.Sprintf("path %q resolves outside the sandbox", params.Arguments.Path))
				continue
			}
			reply(out, req.ID, map[string]any{
				"content": []map[string]any{
					{"type": "text", "text": "contents of " + params.Arguments.Path},
				},
			})

		default:
			replyError(out, req.ID, -32601, "unknown method "+req.Method)
		}
	}
}

func reply(out *bufio.Writer, id *int64, result any) {
	if id == nil {
		return
	}
	payload, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": *id, "result": result})
	_, _ = out.Write(append(payload, '\n'))
	_ = out.Flush()
}

func replyError(out *bufio.Writer, id *int64, code int, message string) {
	if id == nil {
		return
	}
	payload, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      *id,
		"error":   map[string]any{"code": code, "message": message},
	})
	_, _ = out.Write(append(payload, '\n'))
	_ = out.Flush()
}
