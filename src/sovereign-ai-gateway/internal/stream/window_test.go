package stream

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// fakeDetok reverts a fixed surrogate set and records every fragment it was
// asked to revert, so a test can assert on what the window actually released.
type fakeDetok struct {
	mappings map[string]string
	seen     []string
	err      error
}

func (f *fakeDetok) Detokenize(_ context.Context, _ string, text string) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	f.seen = append(f.seen, text)
	out := text
	for token, plain := range f.mappings {
		out = strings.ReplaceAll(out, token, plain)
	}
	return out, nil
}

// DetokenizePartial mirrors llm-hasher's contract: hold back any tail that
// could still grow into a token, never cut through a complete one, revert the
// rest.
func (f *fakeDetok) DetokenizePartial(ctx context.Context, sessionID, text string) (string, string, error) {
	if f.err != nil {
		return "", "", f.err
	}
	cut := safeCut(f.mappings, text)
	released, err := f.Detokenize(ctx, sessionID, text[:cut])
	return released, text[cut:], err
}

func safeCut(mappings map[string]string, text string) int {
	cut := len(text)
	for token := range mappings {
		for k := min(len(token), len(text)); k >= 1; k-- {
			if strings.HasSuffix(text, token[:k]) {
				cut = min(cut, len(text)-k)
				break
			}
		}
	}
	for moved := true; moved; {
		moved = false
		for token := range mappings {
			for from := 0; ; {
				i := strings.Index(text[from:], token)
				if i < 0 {
					break
				}
				start, end := from+i, from+i+len(token)
				if start < cut && end > cut {
					cut, moved = start, true
				}
				from = start + 1
			}
		}
	}
	return cut
}

func newFake() *fakeDetok {
	return &fakeDetok{mappings: map[string]string{
		"Kfjxpq-WN-Zbxr-73": "db-prod-01.sovereign.local",
		"qmrxc@kzbtwjp.dvo": "alice@example.com",
	}}
}

// The case the whole component exists for: a surrogate arriving one byte at a
// time must still be reverted.
func TestTokenSplitAcrossManyFrames(t *testing.T) {
	fake := newFake()
	var out strings.Builder

	w := NewWriter(context.Background(), Options{
		Sink: &out, Detok: fake, SessionID: "s1", MaxTokenBytes: 17,
	})

	text := "The host Kfjxpq-WN-Zbxr-73 is unreachable, retry against it later please."
	for i := 0; i < len(text); i++ {
		if _, err := w.Write([]byte{text[i]}); err != nil {
			t.Fatalf("Write: %v", err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	got := out.String()
	if !strings.Contains(got, "db-prod-01.sovereign.local") {
		t.Errorf("surrogate not reverted: %q", got)
	}
	if strings.Contains(got, "Kfjxpq-WN-Zbxr-73") {
		t.Errorf("surrogate survived to the developer's screen: %q", got)
	}
	if !strings.HasPrefix(got, "The host ") || !strings.HasSuffix(got, "later please.") {
		t.Errorf("surrounding text damaged: %q", got)
	}
}

// A surrogate landing exactly on a frame boundary is the specific split the
// naive per-frame implementation gets wrong.
func TestTokenSplitExactlyOnFrameBoundary(t *testing.T) {
	fake := newFake()
	var out strings.Builder

	w := NewWriter(context.Background(), Options{
		Sink: &out, Detok: fake, SessionID: "s1", MaxTokenBytes: 17,
	})

	frames := []string{
		"Send the report to qmrxc@",
		"kzbtwjp.dvo when you are done with the migration checklist.",
	}
	for _, f := range frames {
		if _, err := w.Write([]byte(f)); err != nil {
			t.Fatalf("Write: %v", err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	if got := out.String(); !strings.Contains(got, "alice@example.com") {
		t.Errorf("split surrogate not reverted: %q", got)
	}
}

// Nothing may be dropped, and nothing duplicated, however the stream is chunked.
func TestNoLossOrDuplication(t *testing.T) {
	fake := &fakeDetok{mappings: map[string]string{}}
	var out strings.Builder

	w := NewWriter(context.Background(), Options{
		Sink: &out, Detok: fake, SessionID: "s1", MaxTokenBytes: 20,
	})

	want := strings.Repeat("abcdefghij", 40)
	for i := 0; i < len(want); i += 7 {
		end := i + 7
		if end > len(want) {
			end = len(want)
		}
		if _, err := w.Write([]byte(want[i:end])); err != nil {
			t.Fatalf("Write: %v", err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	if out.String() != want {
		t.Errorf("stream corrupted.\n got %d bytes\nwant %d bytes", out.Len(), len(want))
	}
}

// Without Close the retained window is silently lost — up to windowSize bytes
// of the answer.
func TestCloseFlushesTheWindow(t *testing.T) {
	fake := newFake()
	var out strings.Builder

	w := NewWriter(context.Background(), Options{
		Sink: &out, Detok: fake, SessionID: "s1", MaxTokenBytes: 17,
	})

	if _, err := w.Write([]byte("short answer")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if out.Len() != 0 {
		t.Errorf("released %q before Close, but it all sits inside the window", out.String())
	}
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if out.String() != "short answer" {
		t.Errorf("after Close = %q, want %q", out.String(), "short answer")
	}
}

// The defect the fixed window had: a token that ends just past the cut point
// starts before it, so the old writer released its first half on its own and
// neither half ever matched.
func TestTokenStraddlingTheCutIsReverted(t *testing.T) {
	fake := newFake()
	var out strings.Builder
	w := NewWriter(context.Background(), Options{Sink: &out, Detok: fake, SessionID: "s1", MaxTokenBytes: 17})

	text := strings.Repeat("a", 100) + "Kfjxpq-WN-Zbxr-73" + strings.Repeat("b", 75)
	if _, err := w.Write([]byte(text)); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	want := strings.Repeat("a", 100) + "db-prod-01.sovereign.local" + strings.Repeat("b", 75)
	if out.String() != want {
		t.Errorf("got %q", out.String())
	}
}

// Every frame size, every token position: the streamed result must equal the
// one-shot result.
func TestStreamingEqualsOneShotForEveryFrameSize(t *testing.T) {
	text := "Mail qmrxc@kzbtwjp.dvo about Kfjxpq-WN-Zbxr-73; " + strings.Repeat("filler ", 30) +
		"then Kfjxpq-WN-Zbxr-73 again and qmrxc@kzbtwjp.dvo, done."
	want, _ := newFake().Detokenize(context.Background(), "s1", text)

	for frame := 1; frame <= 120; frame++ {
		fake := newFake()
		var out strings.Builder
		w := NewWriter(context.Background(), Options{Sink: &out, Detok: fake, SessionID: "s1", MaxTokenBytes: 17})
		for i := 0; i < len(text); i += frame {
			if _, err := w.Write([]byte(text[i:min(i+frame, len(text))])); err != nil {
				t.Fatalf("frame %d: Write: %v", frame, err)
			}
		}
		if err := w.Close(); err != nil {
			t.Fatalf("frame %d: Close: %v", frame, err)
		}
		if out.String() != want {
			t.Fatalf("frame %d:\n got %q\nwant %q", frame, out.String(), want)
		}
	}
}

// The batch size widens with the longest token, so one-byte deltas do not
// cost one llm-hasher round trip each.
func TestWindowWidensForLongTokens(t *testing.T) {
	fake := newFake()
	var out strings.Builder

	short := NewWriter(context.Background(), Options{Sink: &out, Detok: fake, MaxTokenBytes: 10})
	if short.WindowSize() != MinWindowBytes {
		t.Errorf("WindowSize = %d, want the %d-byte floor", short.WindowSize(), MinWindowBytes)
	}

	long := NewWriter(context.Background(), Options{Sink: &out, Detok: fake, MaxTokenBytes: 512})
	if long.WindowSize() <= 512 {
		t.Errorf("WindowSize = %d, must exceed the 512-byte longest token", long.WindowSize())
	}
}

// A vault that is empty when the stream starts is no reason to stop
// reverting: a tool call inside the response can mint the first tokens, and
// the old writer, having switched itself off, passed them to the screen.
func TestRevertsTokensMintedAfterTheStreamStarted(t *testing.T) {
	fake := newFake()
	var out strings.Builder

	w := NewWriter(context.Background(), Options{
		Sink: &out, Detok: fake, SessionID: "s1", MaxTokenBytes: 0,
	})
	if _, err := w.Write([]byte("the file names Kfjxpq-WN-Zbxr-73 as the primary")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if want := "the file names db-prod-01.sovereign.local as the primary"; out.String() != want {
		t.Errorf("got %q, want %q", out.String(), want)
	}
}

// The local path has nothing to revert and passes bytes straight through.
func TestNoDetokenizerMeansPassThrough(t *testing.T) {
	var out strings.Builder
	w := NewWriter(context.Background(), Options{Sink: &out})
	if _, err := w.Write([]byte("raw local answer")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if out.String() != "raw local answer" {
		t.Errorf("local path buffered or altered output: %q", out.String())
	}
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

// Releasing half a rune would put a replacement character on screen.
func TestNeverSplitsARune(t *testing.T) {
	fake := &fakeDetok{mappings: map[string]string{}}
	var out strings.Builder

	w := NewWriter(context.Background(), Options{
		Sink: &out, Detok: fake, SessionID: "s1", MaxTokenBytes: 4,
	})

	want := strings.Repeat("naïve café — ångström ", 12)
	for _, b := range []byte(want) {
		if _, err := w.Write([]byte{b}); err != nil {
			t.Fatalf("Write: %v", err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	if out.String() != want {
		t.Errorf("multi-byte runes corrupted:\n got %q\nwant %q", out.String(), want)
	}
	for _, fragment := range fake.seen {
		if strings.ContainsRune(fragment, '�') {
			t.Errorf("a released fragment contained a broken rune: %q", fragment)
		}
	}
}

// A detokenizer failure must fail the stream. Emitting the fragment raw would
// show surrogates while implying they are real values.
func TestDetokenizerFailureFailsTheStream(t *testing.T) {
	fake := newFake()
	fake.err = errors.New("llm-hasher unreachable")
	var out strings.Builder

	w := NewWriter(context.Background(), Options{
		Sink: &out, Detok: fake, SessionID: "s1", MaxTokenBytes: 17,
	})

	_, err := w.Write([]byte(strings.Repeat("x", 200)))
	if err == nil {
		err = w.Close()
	}
	if err == nil {
		t.Fatal("expected the stream to fail when detokenization fails")
	}
	if strings.Contains(out.String(), "x") {
		t.Error("released unreverted bytes despite the failure")
	}
}

func TestEmptyStream(t *testing.T) {
	fake := newFake()
	var out strings.Builder

	w := NewWriter(context.Background(), Options{
		Sink: &out, Detok: fake, SessionID: "s1", MaxTokenBytes: 17,
	})
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if out.Len() != 0 {
		t.Errorf("empty stream produced %q", out.String())
	}
	if len(fake.seen) != 0 {
		t.Errorf("empty stream triggered %d detokenize calls", len(fake.seen))
	}
}
