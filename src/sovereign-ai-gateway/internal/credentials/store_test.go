package credentials

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFileReference(t *testing.T) {
	path := filepath.Join(t.TempDir(), "anthropic.key")
	if err := os.WriteFile(path, []byte("sk-ant-test\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := New(Options{}).Resolve(context.Background(), "file:"+path)
	if err != nil || got != "sk-ant-test" {
		t.Errorf("Resolve = %q, %v", got, err)
	}
}

// A redirect from the secret store is refused, so the store's auth header is
// never forwarded to wherever the redirect points.
func TestHTTPStoreRedirectIsNotFollowed(t *testing.T) {
	var leaked string
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		leaked = r.Header.Get("X-Bunker-Token")
		_, _ = w.Write([]byte(`{"token":"from-elsewhere"}`))
	}))
	defer elsewhere.Close()
	store := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, elsewhere.URL, http.StatusFound)
	}))
	defer store.Close()

	s := New(Options{AuthHeader: "X-Bunker-Token", AuthValue: "bunker-secret"})
	if _, err := s.Resolve(context.Background(), store.URL+"/v1/secret/anthropic"); err == nil {
		t.Error("a redirected secret fetch succeeded")
	}
	if leaked != "" {
		t.Errorf("the store's auth header was forwarded through the redirect: %q", leaked)
	}
}

// A secret pasted where the reference belongs must not reappear in the error.
func TestMalformedReferenceIsNotEchoed(t *testing.T) {
	_, err := New(Options{}).Resolve(context.Background(), "sk-ant-api03-verysecretvalue1234")
	if err == nil {
		t.Fatal("a reference with no scheme was accepted")
	}
	if strings.Contains(err.Error(), "sk-a") || strings.Contains(err.Error(), "1234") {
		t.Errorf("error echoes part of the pasted value: %v", err)
	}
}
