package hasher

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRefusesNonLoopbackEndpoint(t *testing.T) {
	for _, u := range []string{"http://10.0.0.5:8081/v1", "http://hasher.sovereign.local/v1"} {
		if _, err := New(u, time.Second); err == nil {
			t.Errorf("%s accepted; raw prompts are POSTed there", u)
		}
	}
}

func TestDetokenizePartialContract(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		_ = json.NewEncoder(w).Encode(map[string]any{"text": "released", "pending": "Kfj"})
	}))
	defer srv.Close()

	c, err := New(srv.URL+"/v1", time.Second)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	released, pending, err := c.DetokenizePartial(context.Background(), "s1", "abc Kfj")
	if err != nil {
		t.Fatalf("DetokenizePartial: %v", err)
	}
	if released != "released" || pending != "Kfj" {
		t.Errorf("got %q / %q", released, pending)
	}
	if got["partial"] != true || got["session_id"] != "s1" {
		t.Errorf("request body %+v lacks partial=true", got)
	}
}

// A far end that ignores "partial" and answers without pending must not be
// mistaken for "nothing pending".
func TestDetokenizePartialRequiresPending(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"text": "everything"})
	}))
	defer srv.Close()

	c, _ := New(srv.URL+"/v1", time.Second)
	if _, _, err := c.DetokenizePartial(context.Background(), "s1", "abc"); err == nil {
		t.Error("a response without pending was accepted")
	}
}
