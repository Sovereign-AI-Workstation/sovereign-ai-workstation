package upstream

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

var imageParts = json.RawMessage(`[{"type":"text","text":"what is this?"},` +
	`{"type":"image_url","image_url":{"url":"data:image/png;base64,iVBORw0KGgo="}}]`)

// D9: the local provider sends a turn with images as a content-part array, and
// every other turn as a plain string, exactly as before.
func TestOpenAICompatibleSendsPartsAsContentArray(t *testing.T) {
	var got struct {
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(body, &got); err != nil {
			t.Errorf("request is not JSON: %v", err)
		}
		_, _ = w.Write([]byte(`{"model":"qwen3-vl:8b","choices":[{"message":{"role":"assistant","content":"a cat"},"finish_reason":"stop"}]}`))
	}))
	defer ts.Close()

	p := NewOpenAICompatible("local", ts.URL+"/v1", time.Second)
	resp, err := p.Complete(context.Background(), Request{
		Model:  "qwen3-vl:8b",
		System: "be brief",
		Messages: []Message{
			{Role: RoleUser, Content: "what is this?", Parts: imageParts},
			{Role: RoleAssistant, Content: "a cat"},
			{Role: RoleUser, Content: "sure?"},
		},
	}, "")
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if resp.Text != "a cat" {
		t.Errorf("text = %q", resp.Text)
	}
	if len(got.Messages) != 4 {
		t.Fatalf("want system + 3 messages, got %d", len(got.Messages))
	}
	if string(got.Messages[0].Content) != `"be brief"` {
		t.Errorf("system content = %s, want a string", got.Messages[0].Content)
	}
	if string(got.Messages[1].Content) != string(imageParts) {
		t.Errorf("image turn = %s, want the part array", got.Messages[1].Content)
	}
	if string(got.Messages[3].Content) != `"sure?"` {
		t.Errorf("text turn = %s, want a string", got.Messages[3].Content)
	}
}

// Second layer: the cloud provider refuses media itself, before any byte is
// sent, whatever the caller did.
func TestAnthropicRefusesMedia(t *testing.T) {
	var hits atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		http.Error(w, "should not be called", http.StatusTeapot)
	}))
	defer ts.Close()

	a := NewAnthropic(ts.URL, time.Second)
	req := Request{Model: "claude-sonnet-5", Messages: []Message{{Role: RoleUser, Content: "x", Parts: imageParts}}}

	if _, err := a.Complete(context.Background(), req, "k"); !errors.Is(err, ErrMediaOffHost) {
		t.Errorf("Complete err = %v, want ErrMediaOffHost", err)
	}
	if _, err := a.Stream(context.Background(), req, "k", func(string) error { return nil }); !errors.Is(err, ErrMediaOffHost) {
		t.Errorf("Stream err = %v, want ErrMediaOffHost", err)
	}
	if n := hits.Load(); n != 0 {
		t.Errorf("the cloud endpoint was called %d times", n)
	}
}

func TestHasMedia(t *testing.T) {
	if (Request{Messages: []Message{{Content: "x"}}}).HasMedia() {
		t.Error("a text-only request reported media")
	}
	if !(Request{Messages: []Message{{Content: "x"}, {Parts: imageParts}}}).HasMedia() {
		t.Error("a request with parts did not report media")
	}
}
