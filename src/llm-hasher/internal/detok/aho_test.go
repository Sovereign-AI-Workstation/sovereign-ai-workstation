package detok

import (
	"fmt"
	"strings"
	"testing"
)

func TestFindAllSimple(t *testing.T) {
	a := Build([]string{"cat", "dog"})
	matches := a.FindAll("the cat sat by the dog")
	if len(matches) != 2 {
		t.Fatalf("want 2 matches, got %d: %+v", len(matches), matches)
	}
	if got := "the cat sat by the dog"[matches[0].Start:matches[0].End]; got != "cat" {
		t.Errorf("first match = %q, want %q", got, "cat")
	}
	if got := "the cat sat by the dog"[matches[1].Start:matches[1].End]; got != "dog" {
		t.Errorf("second match = %q, want %q", got, "dog")
	}
}

// A token that is a prefix of another must not be matched in place of it: the
// longer surrogate would be left half-substituted, producing text that is
// neither the token nor the secret.
func TestLongestMatchWins(t *testing.T) {
	a := Build([]string{"abc", "abcdef"})
	out, n := a.ReplaceAll("xx abcdef yy", func(p string) (string, bool) {
		return "[" + p + "]", true
	})
	if n != 1 {
		t.Fatalf("want 1 replacement, got %d", n)
	}
	if out != "xx [abcdef] yy" {
		t.Errorf("got %q, want %q", out, "xx [abcdef] yy")
	}
}

// The classic Aho-Corasick case: a pattern reachable only through the suffix
// link of a longer, non-matching path.
func TestSuffixLinkMatch(t *testing.T) {
	a := Build([]string{"she", "he", "hers", "his"})
	text := "ushers"
	matches := a.FindAll(text)
	if len(matches) == 0 {
		t.Fatal("expected at least one match in \"ushers\"")
	}
	got := text[matches[0].Start:matches[0].End]
	// Leftmost-longest at position 1: "she" starts before "hers" does.
	if got != "she" {
		t.Errorf("first match = %q, want %q", got, "she")
	}
}

func TestNonOverlapping(t *testing.T) {
	a := Build([]string{"aba"})
	matches := a.FindAll("ababa")
	if len(matches) != 1 {
		t.Fatalf("want 1 non-overlapping match, got %d: %+v", len(matches), matches)
	}
	if matches[0].Start != 0 || matches[0].End != 3 {
		t.Errorf("match = [%d,%d), want [0,3)", matches[0].Start, matches[0].End)
	}
}

// An unknown pattern must survive untouched. This is the model hallucinating
// something token-shaped: rewriting it would be a fabrication.
func TestReplacerCanDecline(t *testing.T) {
	a := Build([]string{"TOKEN_A", "TOKEN_B"})
	out, n := a.ReplaceAll("keep TOKEN_A drop TOKEN_B", func(p string) (string, bool) {
		if p == "TOKEN_B" {
			return "secret", true
		}
		return "", false
	})
	if n != 1 {
		t.Fatalf("want 1 replacement, got %d", n)
	}
	if out != "keep TOKEN_A drop secret" {
		t.Errorf("got %q", out)
	}
}

func TestEmptyAutomaton(t *testing.T) {
	a := Build(nil)
	out, n := a.ReplaceAll("nothing to do", func(string) (string, bool) { return "x", true })
	if n != 0 || out != "nothing to do" {
		t.Errorf("empty automaton changed the text: %q (%d)", out, n)
	}
	if a.MaxPatternLen() != 0 {
		t.Errorf("MaxPatternLen = %d, want 0", a.MaxPatternLen())
	}
}

func TestEmptyAndDuplicatePatterns(t *testing.T) {
	a := Build([]string{"", "dup", "dup"})
	if a.Size() != 2 {
		t.Fatalf("Size = %d, want 2 (empty dropped, duplicate kept as a pattern)", a.Size())
	}
	out, n := a.ReplaceAll("a dup b", func(string) (string, bool) { return "X", true })
	if n != 1 || out != "a X b" {
		t.Errorf("got %q (%d replacements)", out, n)
	}
}

func TestAdjacentMatches(t *testing.T) {
	a := Build([]string{"ab", "cd"})
	out, n := a.ReplaceAll("abcd", func(p string) (string, bool) { return strings.ToUpper(p), true })
	if n != 2 || out != "ABCD" {
		t.Errorf("got %q (%d replacements), want %q (2)", out, n, "ABCD")
	}
}

// Surrogates and secrets differ in length, and a replacement must never shift
// the offsets used for a later one.
func TestReplacementLengthIndependence(t *testing.T) {
	a := Build([]string{"T1", "T2"})
	out, n := a.ReplaceAll("x T1 y T2 z", func(p string) (string, bool) {
		if p == "T1" {
			return "a-very-long-replacement", true
		}
		return "s", true
	})
	if n != 2 {
		t.Fatalf("want 2 replacements, got %d", n)
	}
	if out != "x a-very-long-replacement y s z" {
		t.Errorf("got %q", out)
	}
}

func TestUTF8Passthrough(t *testing.T) {
	a := Build([]string{"tok"})
	out, n := a.ReplaceAll("naïve tok — dash", func(string) (string, bool) { return "réal", true })
	if n != 1 {
		t.Fatalf("want 1 replacement, got %d", n)
	}
	if out != "naïve réal — dash" {
		t.Errorf("got %q", out)
	}
}

// The reason the C4 model specifies Aho-Corasick rather than a replace loop:
// the cost must not scale with vault size.
func BenchmarkReplaceAllLargeTokenSet(b *testing.B) {
	patterns := make([]string, 5000)
	for i := range patterns {
		patterns[i] = fmt.Sprintf("TOKEN_%06d", i)
	}
	a := Build(patterns)
	text := strings.Repeat("some prose with TOKEN_000042 embedded in it. ", 200)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		a.ReplaceAll(text, func(string) (string, bool) { return "secret", true })
	}
}

// A token that ends just after the cut point must not be split: the prefix
// released before it would leave both halves unmatched.
func TestSafePrefixNeverSplitsAToken(t *testing.T) {
	a := Build([]string{"Kfjxpq-WN-Zbxr-73", "qmrxc@kzbtwjp.dvo", "ab", "abcd"})
	cases := []struct {
		text string
		want int
	}{
		{"hello world", 11},
		{"host Kfjxpq-WN-Zbxr-73 is up", 28},
		// An incomplete token at the tail is held back.
		{"host Kfjxpq-WN", 5},
		// A complete token at the very end is held too, until one more byte
		// (or the end of the stream) proves nothing longer is arriving.
		{"host Kfjxpq-WN-Zbxr-73", 5},
		// "ab" could still grow into "abcd".
		{"xx ab", 3},
		{"xx abcd", 3},
		{"xx abcd.", 8},
	}
	for _, tc := range cases {
		if got := a.SafePrefix(tc.text); got != tc.want {
			t.Errorf("SafePrefix(%q) = %d, want %d", tc.text, got, tc.want)
		}
	}
}

// Property: for every way of splitting a stream into two frames, releasing
// SafePrefix of the buffer and carrying the rest reproduces the one-shot
// result exactly.
func TestSafePrefixStreamingEquivalence(t *testing.T) {
	tokens := []string{"Kfjxpq-WN-Zbxr-73", "qmrxc@kzbtwjp.dvo", "Kfj", "Zbxr"}
	a := Build(tokens)
	repl := func(p string) (string, bool) { return "<" + p + ">", true }
	text := "a Kfjxpq-WN-Zbxr-73 b qmrxc@kzbtwjp.dvo Kfj c Zbxr qmrxc@kz end"
	want, _ := a.ReplaceAll(text, repl)

	for step := 1; step <= len(text); step++ {
		var out strings.Builder
		buf := ""
		for i := 0; i < len(text); i += step {
			j := i + step
			if j > len(text) {
				j = len(text)
			}
			buf += text[i:j]
			cut := a.SafePrefix(buf)
			released, _ := a.ReplaceAll(buf[:cut], repl)
			out.WriteString(released)
			buf = buf[cut:]
		}
		tail, _ := a.ReplaceAll(buf, repl)
		out.WriteString(tail)
		if out.String() != want {
			t.Fatalf("frame size %d: got %q, want %q", step, out.String(), want)
		}
	}
}
