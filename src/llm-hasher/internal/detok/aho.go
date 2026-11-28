// Package detok performs the egress substitution: every live token in a
// document is swapped back for the secret it stands for, in a single pass.
//
// The C4 model specifies Aho-Corasick, and the reason is the shape of the
// problem rather than a preference for the algorithm. A naive implementation
// runs one strings.Replace per token, which is O(tokens x document) — with a
// few thousand mappings in the vault and a large file being written back, that
// is seconds of CPU on the write path of every tool call. Aho-Corasick builds
// one automaton over the whole token set and scans the document once, so the
// cost is O(document + matches) no matter how full the vault gets.
//
// Matching is leftmost-longest and non-overlapping: where one token is a prefix
// of another, the longer wins, which is what keeps a surrogate that happens to
// begin with a shorter surrogate from being cut in half.
package detok

import (
	"sort"
	"strings"
)

// node is one state of the automaton.
type node struct {
	next map[byte]int32
	fail int32
	// patternID is the index of the pattern ending here, or -1.
	patternID int32
	// depth is the pattern length in bytes, used to compute a match's start.
	depth int32
	// suffixLink points at the deepest proper suffix of this state that is
	// itself a pattern, or -1. Without it, a pattern fully contained inside a
	// longer one is missed when the longer one does not match.
	suffixLink int32
}

// Automaton is an immutable, concurrency-safe matcher over a fixed pattern set.
// Build it once per vault generation and share it across requests.
type Automaton struct {
	nodes    []node
	patterns []string
}

// Build compiles the pattern set. Empty patterns are ignored; duplicates are
// harmless. The returned Automaton is read-only and safe for concurrent use.
func Build(patterns []string) *Automaton {
	a := &Automaton{
		nodes:    []node{{next: map[byte]int32{}, fail: 0, patternID: -1, depth: 0, suffixLink: -1}},
		patterns: make([]string, 0, len(patterns)),
	}

	for _, p := range patterns {
		if p == "" {
			continue
		}
		id := int32(len(a.patterns))
		a.patterns = append(a.patterns, p)

		cur := int32(0)
		for i := 0; i < len(p); i++ {
			c := p[i]
			nxt, ok := a.nodes[cur].next[c]
			if !ok {
				nxt = int32(len(a.nodes))
				a.nodes = append(a.nodes, node{
					next:       map[byte]int32{},
					fail:       0,
					patternID:  -1,
					depth:      a.nodes[cur].depth + 1,
					suffixLink: -1,
				})
				a.nodes[cur].next[c] = nxt
			}
			cur = nxt
		}
		// A duplicate pattern simply keeps the first id; both map to the same
		// string, so the substitution is identical either way.
		if a.nodes[cur].patternID < 0 {
			a.nodes[cur].patternID = id
		}
	}

	a.buildFailureLinks()
	return a
}

// buildFailureLinks is the standard BFS over the trie.
func (a *Automaton) buildFailureLinks() {
	queue := make([]int32, 0, len(a.nodes))

	for _, child := range a.nodes[0].next {
		a.nodes[child].fail = 0
		queue = append(queue, child)
	}

	for head := 0; head < len(queue); head++ {
		cur := queue[head]
		for c, child := range a.nodes[cur].next {
			// Walk the failure chain to find the longest proper suffix that
			// can be extended by c.
			f := a.nodes[cur].fail
			for {
				if nxt, ok := a.nodes[f].next[c]; ok {
					a.nodes[child].fail = nxt
					break
				}
				if f == 0 {
					a.nodes[child].fail = 0
					break
				}
				f = a.nodes[f].fail
			}
			fail := a.nodes[child].fail
			if a.nodes[fail].patternID >= 0 {
				a.nodes[child].suffixLink = fail
			} else {
				a.nodes[child].suffixLink = a.nodes[fail].suffixLink
			}
			queue = append(queue, child)
		}
	}
}

// step advances the automaton one byte, following failure links as needed.
func (a *Automaton) step(state int32, c byte) int32 {
	for {
		if nxt, ok := a.nodes[state].next[c]; ok {
			return nxt
		}
		if state == 0 {
			return 0
		}
		state = a.nodes[state].fail
	}
}

// Match is one located pattern occurrence.
type Match struct {
	Start     int
	End       int
	PatternID int32
}

// FindAll returns the leftmost-longest, non-overlapping matches in text.
//
// Selection cannot be folded into the scan. The automaton finds a pattern at
// the byte where it *ends*, so a short pattern that is a prefix of a longer one
// is reported first — committing to it there would substitute half of the
// longer surrogate and leave the tail of a real token in the document. So every
// occurrence is collected first, then the non-overlapping set is chosen.
func (a *Automaton) FindAll(text string) []Match {
	if len(a.patterns) == 0 || text == "" {
		return nil
	}

	occurrences := a.findAllOverlapping(text)
	if len(occurrences) == 0 {
		return nil
	}

	// Leftmost first; at the same start, longest first.
	sort.Slice(occurrences, func(i, j int) bool {
		if occurrences[i].Start != occurrences[j].Start {
			return occurrences[i].Start < occurrences[j].Start
		}
		return occurrences[i].End > occurrences[j].End
	})

	matches := occurrences[:0]
	consumedTo := 0
	for _, m := range occurrences {
		if m.Start < consumedTo {
			continue
		}
		matches = append(matches, m)
		consumedTo = m.End
	}
	return matches
}

// findAllOverlapping reports every pattern occurrence, including nested ones,
// in a single pass over text.
func (a *Automaton) findAllOverlapping(text string) []Match {
	var out []Match
	state := int32(0)
	for i := 0; i < len(text); i++ {
		state = a.step(state, text[i])
		// Walk the suffix chain: a state can terminate one pattern while being
		// the tail of several shorter ones.
		for s := state; s >= 0; s = a.nodes[s].suffixLink {
			if a.nodes[s].patternID < 0 {
				continue
			}
			out = append(out, Match{
				Start:     i + 1 - int(a.nodes[s].depth),
				End:       i + 1,
				PatternID: a.nodes[s].patternID,
			})
		}
	}
	return out
}

// Replacer resolves a matched pattern to its replacement. Returning ok=false
// leaves the matched text in place — which is how an expired mapping degrades:
// the token stays visible rather than becoming the wrong secret.
type Replacer func(pattern string) (replacement string, ok bool)

// ReplaceAll rewrites every match in text and reports how many it made.
func (a *Automaton) ReplaceAll(text string, replace Replacer) (string, int) {
	matches := a.FindAll(text)
	if len(matches) == 0 {
		return text, 0
	}

	var b strings.Builder
	b.Grow(len(text))
	last := 0
	count := 0

	for _, m := range matches {
		pattern := a.patterns[m.PatternID]
		replacement, ok := replace(pattern)
		if !ok {
			continue
		}
		b.WriteString(text[last:m.Start])
		b.WriteString(replacement)
		last = m.End
		count++
	}
	b.WriteString(text[last:])
	return b.String(), count
}

// SafePrefix returns the longest prefix of text that can be detokenized now
// without cutting through a token that is still arriving.
//
// This is what a streaming caller needs, and it cannot be computed from token
// lengths alone. Holding back "the longest token's worth" of bytes is not
// enough: a token can start before that cut and end after it, and releasing
// the part before the cut leaves both halves unmatched for ever. Two things
// can make a byte unsafe to release:
//
//   - it begins the longest suffix of text that is a prefix of some token —
//     the bytes that may yet complete into a surrogate. After scanning text,
//     the automaton's state is exactly that suffix, so its depth is the tail
//     to hold back;
//   - it lies inside a complete match that also covers the cut, in which case
//     the cut moves back to the start of that match.
//
// Matches wholly before the returned index are the same ones ReplaceAll would
// choose on text[:cut], so the prefix can be detokenized independently.
func (a *Automaton) SafePrefix(text string) int {
	if len(a.patterns) == 0 {
		return len(text)
	}
	state := int32(0)
	for i := 0; i < len(text); i++ {
		state = a.step(state, text[i])
	}
	cut := len(text) - int(a.nodes[state].depth)
	for _, m := range a.FindAll(text) {
		if m.Start >= cut {
			break
		}
		if m.End > cut {
			cut = m.Start
			break
		}
	}
	return cut
}

// MaxPatternLen is the longest pattern in the set. A streaming caller needs it
// to size the buffer that holds back a token split across two packets.
func (a *Automaton) MaxPatternLen() int {
	max := 0
	for _, p := range a.patterns {
		if len(p) > max {
			max = len(p)
		}
	}
	return max
}

// Size reports the pattern count, for diagnostics.
func (a *Automaton) Size() int { return len(a.patterns) }
