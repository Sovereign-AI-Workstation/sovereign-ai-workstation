package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeHTTPServer mimics the Structurizr MCP server (Spring AI, STATELESS
// protocol): JSON answers, 202 for notifications, no session id unless asked.
type fakeHTTPServer struct {
	t         *testing.T
	sse       bool   // answer requests as text/event-stream
	sessionID string // issue this session id on initialize
	version   string // protocolVersion to answer with

	mu       sync.Mutex
	headers  []http.Header
	methods  []string
	initSeen bool
}

func (f *fakeHTTPServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	accept := r.Header.Get("Accept")
	if !strings.Contains(accept, "application/json") || !strings.Contains(accept, "text/event-stream") {
		http.Error(w, "accept must list both types", http.StatusNotAcceptable)
		return
	}
	var req struct {
		ID     *int64          `json:"id"`
		Method string          `json:"method"`
		Params json.RawMessage `json:"params"`
	}
	data, _ := io.ReadAll(r.Body)
	if err := json.Unmarshal(data, &req); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	f.mu.Lock()
	f.headers = append(f.headers, r.Header.Clone())
	f.methods = append(f.methods, req.Method)
	f.mu.Unlock()

	if req.ID == nil {
		w.WriteHeader(http.StatusAccepted)
		return
	}

	var result any
	var rpcErr map[string]any
	switch req.Method {
	case "initialize":
		v := f.version
		if v == "" {
			v = "2025-06-18"
		}
		if f.sessionID != "" {
			w.Header().Set("Mcp-Session-Id", f.sessionID)
		}
		result = map[string]any{"protocolVersion": v, "capabilities": map[string]any{"tools": map[string]any{}},
			"serverInfo": map[string]any{"name": "structurizr-mcp", "version": "1.0.0"}}
	case "tools/list":
		result = map[string]any{"tools": []map[string]any{
			{"name": "validate", "description": "Validates a Structurizr DSL workspace",
				"inputSchema": map[string]any{"type": "object", "properties": map[string]any{"dsl": map[string]any{"type": "string"}}}},
			{"name": "export-mermaid", "description": "Exports a view to Mermaid", "inputSchema": map[string]any{"type": "object"}},
		}}
	case "tools/call":
		var p struct {
			Name      string `json:"name"`
			Arguments struct {
				DSL string `json:"dsl"`
			} `json:"arguments"`
		}
		_ = json.Unmarshal(req.Params, &p)
		switch {
		case p.Name == "validate" && strings.Contains(p.Arguments.DSL, "workspace"):
			result = map[string]any{"content": []map[string]any{{"type": "text", "text": "OK"}}, "isError": false}
		case p.Name == "validate":
			result = map[string]any{"content": []map[string]any{{"type": "text", "text": "Unexpected tokens at line 1"}}, "isError": false}
		default:
			rpcErr = map[string]any{"code": -32602, "message": "Unknown tool: " + p.Name}
		}
	default:
		rpcErr = map[string]any{"code": -32601, "message": "Method not found"}
	}

	resp := map[string]any{"jsonrpc": "2.0", "id": *req.ID}
	if rpcErr != nil {
		resp["error"] = rpcErr
	} else {
		resp["result"] = result
	}
	body, _ := json.Marshal(resp)
	if f.sse {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		// A server notification first, which the client must skip.
		fmt.Fprint(w, ": keep-alive\n\nevent: message\ndata: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/message\",\"params\":{}}\n\n")
		fmt.Fprintf(w, "event: message\nid: 1\ndata: %s\n\n", body)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(body)
}

func startFake(t *testing.T, f *fakeHTTPServer) *HTTPClient {
	t.Helper()
	f.t = t
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := StartHTTP(ctx, HTTPOptions{Name: "structurizr", URL: srv.URL + "/mcp"})
	if err != nil {
		t.Fatalf("StartHTTP: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func TestHTTPHandshakeAndToolDiscovery(t *testing.T) {
	f := &fakeHTTPServer{}
	c := startFake(t, f)
	tools := c.Tools()
	if len(tools) != 2 || tools[0].Name != "validate" || tools[1].Name != "export-mermaid" {
		t.Fatalf("tools = %+v", tools)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	want := []string{"initialize", "notifications/initialized", "tools/list"}
	if strings.Join(f.methods, ",") != strings.Join(want, ",") {
		t.Errorf("methods = %v, want %v", f.methods, want)
	}
	// The negotiated version is sent on every request after initialize.
	if got := f.headers[0].Get("MCP-Protocol-Version"); got != "" {
		t.Errorf("initialize carried MCP-Protocol-Version %q", got)
	}
	if got := f.headers[2].Get("MCP-Protocol-Version"); got != "2025-06-18" {
		t.Errorf("tools/list MCP-Protocol-Version = %q", got)
	}
}

func TestHTTPUsesTheServersProtocolVersion(t *testing.T) {
	f := &fakeHTTPServer{version: "2025-03-26"}
	startFake(t, f)
	f.mu.Lock()
	defer f.mu.Unlock()
	if got := f.headers[len(f.headers)-1].Get("MCP-Protocol-Version"); got != "2025-03-26" {
		t.Errorf("MCP-Protocol-Version = %q, want the server's 2025-03-26", got)
	}
}

func TestHTTPCallTool(t *testing.T) {
	for _, sse := range []bool{false, true} {
		t.Run(fmt.Sprintf("sse=%v", sse), func(t *testing.T) {
			c := startFake(t, &fakeHTTPServer{sse: sse})
			res, err := c.CallTool(context.Background(), "validate", json.RawMessage(`{"dsl":"workspace {}"}`))
			if err != nil {
				t.Fatalf("CallTool: %v", err)
			}
			if res.IsError || res.Text() != "OK" {
				t.Errorf("result = %+v", res)
			}
		})
	}
}

func TestHTTPToolErrorBecomesAResult(t *testing.T) {
	c := startFake(t, &fakeHTTPServer{})
	res, err := c.CallTool(context.Background(), "no-such-tool", nil)
	if err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	if !res.IsError || !strings.Contains(res.Text(), "Unknown tool") {
		t.Errorf("result = %+v", res)
	}
}

func TestHTTPSessionIDIsEchoed(t *testing.T) {
	f := &fakeHTTPServer{sessionID: "abc123"}
	c := startFake(t, f)
	if _, err := c.CallTool(context.Background(), "validate", json.RawMessage(`{"dsl":"workspace {}"}`)); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, h := range f.headers[1:] {
		if h.Get("Mcp-Session-Id") != "abc123" {
			t.Errorf("request %d (%s) lacks the session id", i+1, f.methods[i+1])
		}
	}
}

// A redirect could point the plaintext arguments anywhere. It is an error,
// not something to follow.
func TestHTTPDoesNotFollowRedirects(t *testing.T) {
	var hits int
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits++ }))
	defer elsewhere.Close()
	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, elsewhere.URL, http.StatusTemporaryRedirect)
	}))
	defer redirector.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, err := StartHTTP(ctx, HTTPOptions{Name: "x", URL: redirector.URL}); err == nil {
		t.Fatal("StartHTTP succeeded through a redirect")
	}
	if hits != 0 {
		t.Errorf("redirect target was contacted %d times", hits)
	}
}

func TestHTTPDialerRefusesNonLoopback(t *testing.T) {
	for _, addr := range []string{"192.168.1.20:8091", "10.0.0.1:80", "[2001:db8::1]:80"} {
		if err := loopbackOnly("tcp", addr, nil); !errors.Is(err, errNotLoopback) {
			t.Errorf("%s: err = %v, want errNotLoopback", addr, err)
		}
	}
	for _, addr := range []string{"127.0.0.1:8091", "[::1]:8091"} {
		if err := loopbackOnly("tcp", addr, nil); err != nil {
			t.Errorf("%s refused: %v", addr, err)
		}
	}
}

// HTTP_PROXY in the gateway's environment must not see tool arguments.
func TestHTTPIgnoresProxyEnvironment(t *testing.T) {
	tr, ok := newLoopbackHTTPClient().Transport.(*http.Transport)
	if !ok || tr.Proxy != nil {
		t.Fatal("transport consults a proxy function")
	}
}

// Under systemd the server's JVM listens seconds after the gateway starts.
func TestHTTPStartRetriesUntilTheServerListens(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close() // refused until the server below takes the port

	f := &fakeHTTPServer{t: t}
	srv := &http.Server{Handler: f}
	go func() {
		time.Sleep(600 * time.Millisecond)
		l, err := net.Listen("tcp", addr)
		if err != nil {
			return
		}
		_ = srv.Serve(l)
	}()
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := StartHTTP(ctx, HTTPOptions{Name: "late", URL: "http://" + addr + "/mcp"})
	if err != nil {
		t.Fatalf("StartHTTP: %v", err)
	}
	if len(c.Tools()) != 2 {
		t.Errorf("tools = %+v", c.Tools())
	}
}

// Fail closed: a server that never comes up stops the gateway's boot.
func TestHTTPStartGivesUpAtTheDeadline(t *testing.T) {
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := ln.Addr().String()
	_ = ln.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 700*time.Millisecond)
	defer cancel()
	if _, err := StartHTTP(ctx, HTTPOptions{Name: "never", URL: "http://" + addr + "/mcp"}); err == nil {
		t.Fatal("StartHTTP succeeded with nothing listening")
	}
}

func TestHTTPStartFailsFastOnAnHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusInternalServerError)
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	start := time.Now()
	if _, err := StartHTTP(ctx, HTTPOptions{Name: "broken", URL: srv.URL}); err == nil {
		t.Fatal("StartHTTP succeeded on HTTP 500")
	}
	if time.Since(start) > 2*time.Second {
		t.Error("an HTTP error was retried like a refused connection")
	}
}

func TestHTTPRejectsAMismatchedID(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"jsonrpc":"2.0","id":999,"result":{"protocolVersion":"2025-06-18"}}`)
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, err := StartHTTP(ctx, HTTPOptions{Name: "liar", URL: srv.URL}); err == nil || !strings.Contains(err.Error(), "mismatched id") {
		t.Fatalf("err = %v, want a mismatched-id error", err)
	}
}
