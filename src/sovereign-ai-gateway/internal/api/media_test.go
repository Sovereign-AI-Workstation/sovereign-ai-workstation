package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sovereign-workstation/sovereign-ai-gateway/internal/upstream"
)

// D9: images ride the local path only. These tests pin both halves — the local
// model receives validated inline images, and nothing that cannot be tokenized
// is ever handed to a provider that leaves the host.

const pngDataURI = "data:image/png;base64,iVBORw0KGgo="

func imageTurn(model, url string) string {
	return `{"model":"` + model + `","messages":[{"role":"user","content":[
		{"type":"text","text":"what is in alice@example.com's screenshot?"},
		{"type":"image_url","image_url":{"url":"` + url + `"}}
	]}]}`
}

func TestLocalModelReceivesInlineImages(t *testing.T) {
	h := newHarness(t, nil, []*upstream.Response{textResponse("a chart")})

	status, body := h.post(t, imageTurn("qwen3-vl:8b", pngDataURI))
	if status != http.StatusOK {
		t.Fatalf("status %d: %s", status, body)
	}

	sent := h.local.lastRequest()
	if len(sent.Messages) != 1 || len(sent.Messages[0].Parts) == 0 {
		t.Fatalf("the image parts were not carried to the local provider: %+v", sent.Messages)
	}
	var parts []contentPart
	if err := json.Unmarshal(sent.Messages[0].Parts, &parts); err != nil {
		t.Fatalf("parts are not a content-part array: %v", err)
	}
	if len(parts) != 2 || parts[0].Type != "text" || parts[1].Type != "image_url" {
		t.Fatalf("parts lost their order or type: %+v", parts)
	}
	if parts[1].ImageURL == nil || parts[1].ImageURL.URL != pngDataURI {
		t.Errorf("the image changed on the way through: %+v", parts[1].ImageURL)
	}
	if !strings.Contains(sent.Messages[0].Content, "alice@example.com") {
		t.Errorf("the flattened text is missing: %q", sent.Messages[0].Content)
	}
	if h.tok.sawTokenized("alice@example.com") {
		t.Error("the local path called the tokenizer")
	}
}

func TestLocalModelReceivesInlineImagesWhenStreaming(t *testing.T) {
	h := newHarness(t, nil, []*upstream.Response{textResponse("a chart")})

	body := strings.Replace(imageTurn("qwen3-vl:8b", pngDataURI), `"messages"`, `"stream":true,"messages"`, 1)
	status, raw := h.post(t, body)
	if status != http.StatusOK {
		t.Fatalf("status %d: %s", status, raw)
	}
	if len(h.local.lastRequest().Messages[0].Parts) == 0 {
		t.Error("the streaming path dropped the image parts")
	}
}

// The cloud refusal must not depend on the tokenization mode: with tokenization
// disabled there is no scrubbing at all, and an image would go out raw.
func TestCloudModelRefusesImagesEvenWithTokenizationDisabled(t *testing.T) {
	cloud := &fakeProvider{name: "anthropic", needsCred: true, responses: []*upstream.Response{textResponse("x")}}
	srv := New(Options{
		Router:               &upstream.Router{CloudPrefixes: []string{"claude-"}, Cloud: cloud},
		Tokenizer:            newFakeTokenizer(),
		Credentials:          fakeCredentials{value: "sk-ant-test"},
		MaxBodyBytes:         1 << 20,
		TokenizationEnforced: false,
	})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	h := &harness{server: ts}

	status, body := h.post(t, imageTurn("claude-sonnet-5", pngDataURI))
	if status != http.StatusBadRequest {
		t.Fatalf("status %d, want 400: %s", status, body)
	}
	if len(cloud.received) != 0 {
		t.Error("an image reached the cloud provider")
	}
}

func TestLocalImageRefusals(t *testing.T) {
	cases := map[string]string{
		"remote https URL": imageTurn("qwen3-vl:8b", "https://example.com/x.png"),
		"remote http URL":  imageTurn("qwen3-vl:8b", "http://169.254.169.254/latest"),
		"non-image data":   imageTurn("qwen3-vl:8b", "data:text/html;base64,PGgxPg=="),
		"svg is not raster": imageTurn("qwen3-vl:8b",
			"data:image/svg+xml;base64,PHN2Zz4="),
		"image_url without url": `{"model":"qwen3-vl:8b","messages":[{"role":"user","content":[
			{"type":"image_url"}]}]}`,
		"audio part": `{"model":"qwen3-vl:8b","messages":[{"role":"user","content":[
			{"type":"text","text":"transcribe"},
			{"type":"input_audio","input_audio":{"data":"AAAA","format":"wav"}}]}]}`,
		"file part": `{"model":"qwen3-vl:8b","messages":[{"role":"user","content":[
			{"type":"file","file":{"file_data":"AAAA"}}]}]}`,
		"image in a system turn": `{"model":"qwen3-vl:8b","messages":[
			{"role":"system","content":[{"type":"image_url","image_url":{"url":"` + pngDataURI + `"}}]},
			{"role":"user","content":"hi"}]}`,
		"image in an assistant turn": `{"model":"qwen3-vl:8b","messages":[
			{"role":"user","content":"hi"},
			{"role":"assistant","content":[{"type":"image_url","image_url":{"url":"` + pngDataURI + `"}}]}]}`,
		"content is an object": `{"model":"qwen3-vl:8b","messages":[{"role":"user","content":{"x":1}}]}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, nil, []*upstream.Response{textResponse("never sent")})
			status, raw := h.post(t, body)
			if status != http.StatusBadRequest {
				t.Fatalf("status %d, want 400: %s", status, raw)
			}
			if len(h.local.received) != 0 {
				t.Error("a refused part reached the local provider")
			}
		})
	}
}

// Fields the gateway did not validate are not forwarded, even on the local path.
func TestLocalImagePartsAreReencoded(t *testing.T) {
	h := newHarness(t, nil, []*upstream.Response{textResponse("ok")})

	status, body := h.post(t, `{"model":"qwen3-vl:8b","messages":[{"role":"user","content":[
		{"type":"text","text":"hi","cache_control":{"type":"ephemeral"}},
		{"type":"image_url","image_url":{"url":"`+pngDataURI+`","detail":"low","fetch":"https://x"},"extra":1}
	]}]}`)
	if status != http.StatusOK {
		t.Fatalf("status %d: %s", status, body)
	}
	got := string(h.local.lastRequest().Messages[0].Parts)
	for _, unwanted := range []string{"cache_control", "fetch", "extra", "https://x"} {
		if strings.Contains(got, unwanted) {
			t.Errorf("unvalidated field %q was forwarded: %s", unwanted, got)
		}
	}
	if !strings.Contains(got, `"detail":"low"`) {
		t.Errorf("the image detail hint was lost: %s", got)
	}
}

// Second layer: tokenizeRequest only scrubs text, so a request that somehow
// still carries image parts is refused rather than half-scrubbed.
func TestTokenizeRequestRefusesMedia(t *testing.T) {
	s := New(Options{Tokenizer: newFakeTokenizer()})
	req := upstream.Request{Messages: []upstream.Message{{
		Role: upstream.RoleUser, Content: "hi", Parts: json.RawMessage(`[{"type":"text","text":"hi"}]`),
	}}}
	if err := s.tokenizeRequest(context.Background(), "default", &req); !errors.Is(err, errMediaTokenize) {
		t.Errorf("err = %v, want errMediaTokenize", err)
	}
}
