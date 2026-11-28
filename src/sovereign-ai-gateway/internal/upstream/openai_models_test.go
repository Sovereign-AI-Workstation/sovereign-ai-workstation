package upstream

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestListModelsReadsTheDaemonCatalogue(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			t.Errorf("path = %q, want /v1/models", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"a:1"},{"id":""},{"id":"b:2"}]}`))
	}))
	defer ts.Close()

	got, err := NewOpenAICompatible("local", ts.URL+"/v1", time.Second).ListModels(context.Background())
	if err != nil {
		t.Fatalf("ListModels: %v", err)
	}
	if strings.Join(got, ",") != "a:1,b:2" {
		t.Errorf("ids = %v, want [a:1 b:2]", got)
	}
}

func TestListModelsReportsHTTPErrors(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer ts.Close()

	if _, err := NewOpenAICompatible("local", ts.URL+"/v1", time.Second).ListModels(context.Background()); err == nil {
		t.Error("a 500 from the daemon was not reported")
	}
}
