// Package analyzer finds the byte ranges in a document that must never leave
// the workstation in the clear.
//
// C4 L3 component: "PII Analyzer Bridge".
//
// Two detectors are composed: a deterministic regex sweep for structured
// secrets (API keys, private key blocks, card numbers, addresses) and an
// optional bridge to a local Microsoft Presidio container for the semantic
// entities a regex cannot see — people, organisations, locations.
//
// The chain is deliberately fail-closed at the call site: if a configured
// detector errors, Analyze returns the error rather than a partial span set,
// because a partial sweep silently ships whatever the failed detector was
// responsible for finding.
package analyzer

import (
	"context"
	"sort"
)

// Span is one detection: a half-open byte range [Start, End) of the analyzed
// text, the entity type that matched, and the detector's confidence.
type Span struct {
	Start  int     `json:"start"`
	End    int     `json:"end"`
	Type   string  `json:"entity_type"`
	Score  float64 `json:"score"`
	Source string  `json:"source"`
}

// Len is the span's width in bytes.
func (s Span) Len() int { return s.End - s.Start }

// Analyzer finds sensitive spans in text.
type Analyzer interface {
	// Analyze returns detections in no particular order. Offsets are byte
	// offsets into text, not rune offsets.
	Analyze(ctx context.Context, text string) ([]Span, error)
	// Name identifies the detector in logs and in the Source field.
	Name() string
}

// Chain runs several analyzers over the same text and reconciles their output
// into a non-overlapping, left-to-right ordered span list.
type Chain struct {
	analyzers []Analyzer
	minScore  float64
	allow     map[string]bool // nil means "all types"
	deny      map[string]bool
}

// NewChain builds a chain. enabled, when non-empty, restricts output to those
// entity types; disabled is subtracted afterwards.
func NewChain(minScore float64, enabled, disabled []string, analyzers ...Analyzer) *Chain {
	c := &Chain{analyzers: analyzers, minScore: minScore}
	if len(enabled) > 0 {
		c.allow = make(map[string]bool, len(enabled))
		for _, e := range enabled {
			c.allow[e] = true
		}
	}
	if len(disabled) > 0 {
		c.deny = make(map[string]bool, len(disabled))
		for _, d := range disabled {
			c.deny[d] = true
		}
	}
	return c
}

// Name implements Analyzer.
func (c *Chain) Name() string { return "chain" }

// Analyze runs every member analyzer and merges the results.
func (c *Chain) Analyze(ctx context.Context, text string) ([]Span, error) {
	var all []Span
	for _, a := range c.analyzers {
		spans, err := a.Analyze(ctx, text)
		if err != nil {
			// Fail closed: a half-completed sweep is indistinguishable from a
			// clean document to every caller downstream.
			return nil, err
		}
		all = append(all, spans...)
	}

	filtered := all[:0]
	for _, s := range all {
		if s.Score < c.minScore || s.Len() <= 0 {
			continue
		}
		if s.Start < 0 || s.End > len(text) {
			continue
		}
		if c.allow != nil && !c.allow[s.Type] {
			continue
		}
		if c.deny[s.Type] {
			continue
		}
		filtered = append(filtered, s)
	}

	return Resolve(filtered), nil
}

// Resolve turns a possibly overlapping detection set into a non-overlapping
// one, ordered by position.
//
// Overlaps are common and meaningful: the generic "secret assignment" rule and
// the specific "AWS access key" rule will both fire on the same line, and
// Presidio's PERSON often straddles an EMAIL_ADDRESS. The winner is the longest
// span; ties break on the higher score, then on entity type for determinism —
// so a run over identical input always produces an identical token set.
func Resolve(spans []Span) []Span {
	if len(spans) == 0 {
		return nil
	}
	sorted := make([]Span, len(spans))
	copy(sorted, spans)

	sort.Slice(sorted, func(i, j int) bool {
		a, b := sorted[i], sorted[j]
		if a.Len() != b.Len() {
			return a.Len() > b.Len()
		}
		if a.Score != b.Score {
			return a.Score > b.Score
		}
		if a.Start != b.Start {
			return a.Start < b.Start
		}
		return a.Type < b.Type
	})

	var kept []Span
	for _, candidate := range sorted {
		overlaps := false
		for _, k := range kept {
			if candidate.Start < k.End && k.Start < candidate.End {
				overlaps = true
				break
			}
		}
		if !overlaps {
			kept = append(kept, candidate)
		}
	}

	sort.Slice(kept, func(i, j int) bool { return kept[i].Start < kept[j].Start })
	return kept
}
