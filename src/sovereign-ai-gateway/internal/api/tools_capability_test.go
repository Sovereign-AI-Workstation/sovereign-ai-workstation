package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sovereign-workstation/sovereign-ai-gateway/internal/upstream"
)

// D10: hosted tools go only to models the daemon says can take them. Before,
// every request carried them, and Ollama rejected the whole request for a
// model without the "tools" capability (qwen2.5vl:7b, 2026-10-15).

type capableProvider struct {
	*fakeProvider
	supported, known bool
}

func (c *capableProvider) SupportsTools(context.Context, string) (bool, bool) {
	return c.supported, c.known
}

func capabilityHarness(t *testing.T, supported, known bool) (*httptest.Server, *capableProvider) {
	t.Helper()
	local := &capableProvider{
		fakeProvider: &fakeProvider{name: "local", responses: []*upstream.Response{textResponse("ok")}},
		supported:    supported, known: known,
	}
	srv := New(Options{
		Router:       &upstream.Router{CloudPrefixes: []string{"claude-"}, Local: local},
		Tokenizer:    newFakeTokenizer(),
		ToolServers:  []ToolServer{&fakeToolServer{response: "x"}},
		MaxBodyBytes: 1 << 20,
	})
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts, local
}

func hostedToolCount(req upstream.Request) int {
	n := 0
	for _, tool := range req.Tools {
		if tool.Name == "filesystem"+toolNameSeparator+"read_file" {
			n++
		}
	}
	return n
}

func TestHostedToolsOmittedForModelsWithoutTools(t *testing.T) {
	ts, local := capabilityHarness(t, false, true)
	h := &harness{server: ts}

	status, body := h.post(t, `{"model":"qwen2.5vl:7b","messages":[{"role":"user","content":"hi"}]}`)
	if status != http.StatusOK {
		t.Fatalf("status %d: %s", status, body)
	}
	if n := hostedToolCount(local.lastRequest()); n != 0 {
		t.Errorf("hosted tools offered to a model that cannot take them: %d", n)
	}
}

func TestHostedToolsOfferedWhenSupportedOrUnknown(t *testing.T) {
	for _, tc := range []struct {
		name             string
		supported, known bool
	}{
		{"supported", true, true},
		{"unknown", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ts, local := capabilityHarness(t, tc.supported, tc.known)
			h := &harness{server: ts}
			if status, body := h.post(t, `{"model":"qwen3.8:27b","messages":[{"role":"user","content":"hi"}]}`); status != http.StatusOK {
				t.Fatalf("status %d: %s", status, body)
			}
			if n := hostedToolCount(local.lastRequest()); n != 1 {
				t.Errorf("hosted tools offered %d times, want 1", n)
			}
		})
	}
}

// The client's own tools are its explicit choice and are never stripped.
func TestClientToolsKeptForModelsWithoutTools(t *testing.T) {
	ts, local := capabilityHarness(t, false, true)
	h := &harness{server: ts}

	status, body := h.post(t, `{"model":"qwen2.5vl:7b","messages":[{"role":"user","content":"hi"}],
		"tools":[{"type":"function","function":{"name":"lookup","parameters":{"type":"object"}}}]}`)
	if status != http.StatusOK {
		t.Fatalf("status %d: %s", status, body)
	}
	got := local.lastRequest().Tools
	if len(got) != 1 || got[0].Name != "lookup" {
		t.Errorf("tools = %+v, want only the client's own", got)
	}
}
