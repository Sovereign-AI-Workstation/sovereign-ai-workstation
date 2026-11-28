package analyzer

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
	"unicode/utf8"
)

// PresidioAnalyzer bridges to a local Microsoft Presidio Analyzer container for
// the semantic entities a regex cannot reach: people, organisations, locations.
//
// C4 L3: the "PII Analyzer Bridge" half that "uses a lightweight NLP model to
// flag semantic entities".
//
// The container is expected on loopback inside the rootless Podman sandbox.
// Nothing here reaches the internet.
type PresidioAnalyzer struct {
	baseURL  string
	client   *http.Client
	language string
	// entities, when non-empty, is sent as the requested entity list. Empty
	// asks Presidio for everything its recognizer registry supports.
	entities []string
}

// NewPresidioAnalyzer builds a bridge to baseURL (e.g. http://127.0.0.1:5001).
func NewPresidioAnalyzer(baseURL string, timeout time.Duration, entities []string) (*PresidioAnalyzer, error) {
	u, err := url.Parse(baseURL)
	if err != nil {
		return nil, fmt.Errorf("presidio: bad base URL %q: %w", baseURL, err)
	}
	if u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("presidio: base URL %q needs a scheme and host", baseURL)
	}
	return &PresidioAnalyzer{
		baseURL:  u.String(),
		client:   &http.Client{Timeout: timeout},
		language: "en",
		entities: entities,
	}, nil
}

// Name implements Analyzer.
func (p *PresidioAnalyzer) Name() string { return "presidio" }

type presidioRequest struct {
	Text     string   `json:"text"`
	Language string   `json:"language"`
	Entities []string `json:"entities,omitempty"`
}

type presidioResult struct {
	EntityType string  `json:"entity_type"`
	Start      int     `json:"start"`
	End        int     `json:"end"`
	Score      float64 `json:"score"`
}

// Analyze posts the document to Presidio's /analyze endpoint.
//
// Presidio reports offsets as Python string indices — code points, not bytes —
// so every result is translated into the byte offsets the rest of this service
// works in. Skipping that step silently corrupts any document containing a
// non-ASCII character before a detection.
func (p *PresidioAnalyzer) Analyze(ctx context.Context, text string) ([]Span, error) {
	if text == "" {
		return nil, nil
	}

	body, err := json.Marshal(presidioRequest{
		Text:     text,
		Language: p.language,
		Entities: p.entities,
	})
	if err != nil {
		return nil, fmt.Errorf("presidio: encoding request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/analyze", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("presidio: building request: %w", err)
	}
	req.Header.Set("content-type", "application/json")
	req.Header.Set("accept", "application/json")

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("presidio: unreachable at %s: %w", p.baseURL, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("presidio: HTTP %d from /analyze: %s", resp.StatusCode, bytes.TrimSpace(snippet))
	}

	var results []presidioResult
	if err := json.NewDecoder(resp.Body).Decode(&results); err != nil {
		return nil, fmt.Errorf("presidio: decoding response: %w", err)
	}

	offsets := runeToByteOffsets(text)
	spans := make([]Span, 0, len(results))
	for _, r := range results {
		start, ok := offsets.byteAt(r.Start)
		if !ok {
			continue
		}
		end, ok := offsets.byteAt(r.End)
		if !ok || end <= start {
			continue
		}
		spans = append(spans, Span{
			Start:  start,
			End:    end,
			Type:   r.EntityType,
			Score:  r.Score,
			Source: "presidio",
		})
	}
	return spans, nil
}

// Health reports whether the Presidio container is answering.
func (p *PresidioAnalyzer) Health(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.baseURL+"/health", nil)
	if err != nil {
		return err
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return fmt.Errorf("presidio: unreachable at %s: %w", p.baseURL, err)
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("presidio: /health returned HTTP %d", resp.StatusCode)
	}
	return nil
}

// offsetTable maps a code-point index to a byte index in the same string.
type offsetTable struct {
	byteOf []int // byteOf[i] is the byte offset of the i-th rune; last entry is len(text)
}

func runeToByteOffsets(text string) offsetTable {
	t := offsetTable{byteOf: make([]int, 0, utf8.RuneCountInString(text)+1)}
	for i := range text {
		t.byteOf = append(t.byteOf, i)
	}
	t.byteOf = append(t.byteOf, len(text))
	return t
}

func (t offsetTable) byteAt(runeIndex int) (int, bool) {
	if runeIndex < 0 || runeIndex >= len(t.byteOf) {
		return 0, false
	}
	return t.byteOf[runeIndex], true
}
