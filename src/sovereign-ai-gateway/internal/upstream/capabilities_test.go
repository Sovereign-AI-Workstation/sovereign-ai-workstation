package upstream

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func showServer(t *testing.T, caps map[string][]string, status *int) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/show" || r.Method != http.MethodPost {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
		hits.Add(1)
		if status != nil && *status != http.StatusOK {
			w.WriteHeader(*status)
			return
		}
		var req struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		c, ok := caps[req.Model]
		if !ok {
			http.Error(w, `{"error":"model not found"}`, http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"capabilities": c})
	}))
	t.Cleanup(ts.Close)
	return ts, &hits
}

func TestSupportsToolsReadsOllamaCapabilities(t *testing.T) {
	ts, hits := showServer(t, map[string][]string{
		"qwen2.5vl:7b": {"completion", "vision"},
		"qwen3-vl:8b":  {"completion", "vision", "tools", "thinking"},
	}, nil)
	p := NewOpenAICompatible("local", ts.URL+"/v1", time.Second)
	ctx := context.Background()

	if s, k := p.SupportsTools(ctx, "qwen2.5vl:7b"); s || !k {
		t.Errorf("qwen2.5vl:7b = (%v, %v), want (false, true)", s, k)
	}
	if s, k := p.SupportsTools(ctx, "qwen3-vl:8b"); !s || !k {
		t.Errorf("qwen3-vl:8b = (%v, %v), want (true, true)", s, k)
	}
	if s, k := p.SupportsTools(ctx, "qwen2.5vl:7b"); s || !k {
		t.Errorf("cached qwen2.5vl:7b = (%v, %v)", s, k)
	}
	if n := hits.Load(); n != 2 {
		t.Errorf("daemon asked %d times, want 2 (second answer cached)", n)
	}
}

func TestSupportsToolsUnknownCases(t *testing.T) {
	ctx := context.Background()

	ts, _ := showServer(t, map[string][]string{}, nil)
	if _, k := NewOpenAICompatible("local", ts.URL+"/v1", time.Second).SupportsTools(ctx, "missing:1b"); k {
		t.Error("an unknown model was reported as known")
	}

	status := http.StatusInternalServerError
	ts2, hits := showServer(t, map[string][]string{"a:1": {"completion"}}, &status)
	p := NewOpenAICompatible("local", ts2.URL+"/v1", time.Second)
	if _, k := p.SupportsTools(ctx, "a:1"); k {
		t.Error("a daemon error was reported as known")
	}
	if _, k := p.SupportsTools(ctx, "a:1"); k || hits.Load() != 2 {
		t.Errorf("a failure was cached (hits %d)", hits.Load())
	}

	// Not an Ollama-style /v1 base (LM Studio, a proxy): never asks.
	ts3, hits3 := showServer(t, map[string][]string{"a:1": {"completion"}}, nil)
	if _, k := NewOpenAICompatible("lmstudio", ts3.URL+"/api/v0", time.Second).SupportsTools(ctx, "a:1"); k || hits3.Load() != 0 {
		t.Error("a non-/v1 base was queried or reported as known")
	}

	// An Ollama too old to report capabilities.
	old := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"modelfile":"FROM x"}`))
	}))
	defer old.Close()
	if _, k := NewOpenAICompatible("local", old.URL+"/v1", time.Second).SupportsTools(ctx, "a:1"); k {
		t.Error("a response without capabilities was reported as known")
	}
}
