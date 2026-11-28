// Package pipeline sequences the two operations the rest of the workstation
// calls: tokenize on the way out, detokenize on the way back.
//
// It is the seam the C4 model draws between the "PII Analyzer Bridge", the
// "FPE Cryptographic Tokenizer" and the "Sovereign Cache Vault" — those three
// never call each other directly, so each can be replaced or tested alone.
package pipeline

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/sovereign-workstation/llm-hasher/internal/analyzer"
	"github.com/sovereign-workstation/llm-hasher/internal/detok"
)

// Vault is the subset of the vault package this pipeline needs.
type Vault interface {
	Resolve(ctx context.Context, sessionID, entityType, value string) (string, error)
	IsToken(ctx context.Context, token string) (bool, error)
	Reverse(ctx context.Context, sessionID, token string) (string, bool, error)
	Tokens(ctx context.Context, sessionID string) ([]string, error)
	Generation() uint64
}

// Entity describes one substitution actually made, for the response body and
// the audit log. The plaintext is never included: this struct crosses a process
// boundary, and the whole point is that the value stays here.
type Entity struct {
	Type  string  `json:"entity_type"`
	Token string  `json:"token"`
	Start int     `json:"start"`
	End   int     `json:"end"`
	Score float64 `json:"score"`
}

// TokenizeResult is the outcome of an ingress pass.
type TokenizeResult struct {
	Text     string
	Entities []Entity
}

// DetokenizeResult is the outcome of an egress pass.
type DetokenizeResult struct {
	Text         string
	Replacements int
	// Pending is set only by DetokenizePartial: the tail of the input that
	// was held back, unmodified, because a surrogate may still be arriving.
	// It holds surrogate text, never plaintext.
	Pending string
}

// maxDetokenizePasses bounds the unwinding of nested surrogates. One pass is
// the normal case; a second is needed when an already-tokenized text was
// tokenized again and a surrogate ended up inside a longer one's plaintext.
const maxDetokenizePasses = 4

// Pipeline wires an analyzer to a vault.
type Pipeline struct {
	analyzer analyzer.Analyzer
	vault    Vault

	// The automaton is expensive to build and changes only when the token set
	// does, so it is cached against the vault's generation counter.
	mu         sync.RWMutex
	cached     *detok.Automaton
	cachedGen  uint64
	cachedSess string
}

// New builds a Pipeline.
func New(a analyzer.Analyzer, v Vault) *Pipeline {
	return &Pipeline{analyzer: a, vault: v}
}

// Tokenize finds sensitive spans and replaces each with its surrogate.
//
// The rebuild walks the resolved spans in order and copies the gaps between
// them, so offsets stay valid throughout — replacing in place would invalidate
// every later span the moment a token differed in length from its plaintext.
func (p *Pipeline) Tokenize(ctx context.Context, sessionID, text string) (*TokenizeResult, error) {
	if text == "" {
		return &TokenizeResult{Text: ""}, nil
	}

	spans, err := p.analyzer.Analyze(ctx, text)
	if err != nil {
		return nil, fmt.Errorf("analysis failed, refusing to release text: %w", err)
	}
	if len(spans) == 0 {
		return &TokenizeResult{Text: text}, nil
	}

	var b strings.Builder
	b.Grow(len(text))
	entities := make([]Entity, 0, len(spans))
	last := 0

	for _, s := range spans {
		value := text[s.Start:s.End]

		// A surrogate can look exactly like the thing it replaced — an email
		// surrogate is still email-shaped — so the analyzer flags it on a
		// second pass. Tokenizing it again would nest two mappings, and one
		// detokenization pass would leave the inner surrogate behind.
		alreadyToken, err := p.vault.IsToken(ctx, value)
		if err != nil {
			return nil, fmt.Errorf("checking whether a %s span is already a token: %w", s.Type, err)
		}
		if alreadyToken {
			continue
		}

		token, err := p.vault.Resolve(ctx, sessionID, s.Type, value)
		if err != nil {
			// Fail closed. A vault error here means we cannot guarantee the
			// value is recoverable later, and emitting it raw is the one
			// outcome this service exists to prevent.
			return nil, fmt.Errorf("could not tokenize a %s span: %w", s.Type, err)
		}
		b.WriteString(text[last:s.Start])
		b.WriteString(token)
		last = s.End

		entities = append(entities, Entity{
			Type:  s.Type,
			Token: token,
			Start: s.Start,
			End:   s.End,
			Score: s.Score,
		})
	}
	b.WriteString(text[last:])

	return &TokenizeResult{Text: b.String(), Entities: entities}, nil
}

// Detokenize swaps every live token back for its plaintext.
//
// Unknown token-shaped strings are left alone: the model emits plenty of text
// that resembles a surrogate but was never minted here, and rewriting those
// would be a fabrication.
//
// Replacement repeats, up to maxDetokenizePasses, while a pass still changes
// something. Text that has been tokenized twice — a file tokenized by the MCP
// server and then again by the gateway, or a pasted earlier answer — can hold
// a surrogate inside the plaintext of a longer one, and a single pass would
// leave that inner surrogate on disk.
func (p *Pipeline) Detokenize(ctx context.Context, sessionID, text string) (*DetokenizeResult, error) {
	if text == "" {
		return &DetokenizeResult{Text: ""}, nil
	}

	automaton, err := p.automaton(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	out, n, err := p.replace(ctx, automaton, sessionID, text)
	if err != nil {
		return nil, err
	}
	return &DetokenizeResult{Text: out, Replacements: n}, nil
}

// DetokenizePartial is Detokenize for a stream. It reverts the longest prefix
// of text that cannot be cut through a surrogate still arriving, and returns
// the rest unmodified in Pending, for the caller to prepend to the next
// fragment. At the end of the stream the caller sends whatever is pending
// through Detokenize.
func (p *Pipeline) DetokenizePartial(ctx context.Context, sessionID, text string) (*DetokenizeResult, error) {
	if text == "" {
		return &DetokenizeResult{Text: ""}, nil
	}

	automaton, err := p.automaton(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	cut := automaton.SafePrefix(text)
	out, n, err := p.replace(ctx, automaton, sessionID, text[:cut])
	if err != nil {
		return nil, err
	}
	return &DetokenizeResult{Text: out, Replacements: n, Pending: text[cut:]}, nil
}

func (p *Pipeline) replace(ctx context.Context, automaton *detok.Automaton, sessionID, text string) (string, int, error) {
	if automaton.Size() == 0 || text == "" {
		return text, 0, nil
	}

	var reverseErr error
	replacer := func(token string) (string, bool) {
		if reverseErr != nil {
			return "", false
		}
		plaintext, ok, err := p.vault.Reverse(ctx, sessionID, token)
		if err != nil {
			reverseErr = err
			return "", false
		}
		return plaintext, ok
	}

	total := 0
	for pass := 0; pass < maxDetokenizePasses; pass++ {
		out, n := automaton.ReplaceAll(text, replacer)
		if reverseErr != nil {
			return "", 0, fmt.Errorf("could not detokenize: %w", reverseErr)
		}
		text = out
		total += n
		if n == 0 {
			break
		}
	}
	return text, total, nil
}

// Tokens exposes the live token set. The gateway's streaming detokenizer needs
// it to size its sliding window: the window must be at least as wide as the
// longest token, or a surrogate split across two SSE frames is never rejoined.
func (p *Pipeline) Tokens(ctx context.Context, sessionID string) ([]string, error) {
	return p.vault.Tokens(ctx, sessionID)
}

// automaton returns a cached matcher, rebuilding it only when the vault's
// token set has changed since the cached copy was made.
func (p *Pipeline) automaton(ctx context.Context, sessionID string) (*detok.Automaton, error) {
	gen := p.vault.Generation()

	p.mu.RLock()
	if p.cached != nil && p.cachedGen == gen && p.cachedSess == sessionID {
		cached := p.cached
		p.mu.RUnlock()
		return cached, nil
	}
	p.mu.RUnlock()

	tokens, err := p.vault.Tokens(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	built := detok.Build(tokens)

	p.mu.Lock()
	// Another goroutine may have rebuilt at a newer generation while this one
	// was reading; never move the cache backwards.
	if p.cached == nil || p.cachedGen <= gen {
		p.cached, p.cachedGen, p.cachedSess = built, gen, sessionID
	}
	p.mu.Unlock()

	return built, nil
}
