// Package stream solves the problem the C4 model calls the Sliding-Window
// Detokenizer.
//
// A frontier model streams its answer back a few characters at a time. A
// surrogate the workstation minted — say `Kfjxpq-WN-Zbxr-73` — has no reason to
// arrive inside a single SSE frame; it routinely straddles two or three. If
// each frame were detokenized on arrival, the halves would each fail to match,
// the token would never be reverted, and the developer would read a surrogate
// on screen while believing they were reading their own data.
//
// # Where the cut goes
//
// An earlier version held back a fixed window — the longest live token's
// length — and released everything before it. That is not enough: a token can
// start before the cut and end after it, and then both halves are released
// separately and neither ever matches. Placing a correct cut needs the live
// token set, which only llm-hasher holds. So the buffer is sent to
// /v1/detokenize with "partial": llm-hasher reverts the longest prefix that no
// surrogate straddles and returns the rest, unmodified, as pending. The writer
// keeps that tail and prepends it to the next fragment; Close sends whatever is
// left through a normal, complete detokenization.
//
// The window size survives only as a batching threshold: the writer waits for
// that many bytes before asking, so a stream of one-character deltas does not
// cost one loopback round trip per character.
//
// Detokenization itself stays delegated. The gateway deliberately does not
// hold a copy of the token-to-plaintext map — llm-hasher is the only process
// that does — which keeps the blast radius of a gateway compromise small.
package stream

import (
	"context"
	"fmt"
	"io"
	"unicode/utf8"
)

// MinWindowBytes is the floor from the C4 model. It is now the smallest batch
// the writer sends to llm-hasher, not a correctness bound.
const MinWindowBytes = 80

// Detokenizer reverts surrogates to plaintext. Implemented by the llm-hasher
// client; a fake stands in for it in tests.
type Detokenizer interface {
	Detokenize(ctx context.Context, sessionID, text string) (string, error)
	// DetokenizePartial reverts the longest safe prefix of text and returns
	// the unmodified remainder, which may be the start of a surrogate.
	DetokenizePartial(ctx context.Context, sessionID, text string) (released, pending string, err error)
}

// Writer buffers a stream and releases it through llm-hasher's partial
// detokenization.
//
// A Writer is not safe for concurrent use: one response, one goroutine.
type Writer struct {
	ctx        context.Context
	sink       io.Writer
	detok      Detokenizer
	sessionID  string
	windowSize int

	buf []byte
	// enabled is false on the local path, where nothing was tokenized and
	// bytes pass straight through.
	enabled bool
}

// Options configures a Writer.
type Options struct {
	// Sink receives released, detokenized bytes.
	Sink io.Writer
	// Detok reverts surrogates. Nil disables reverting (the local path).
	Detok Detokenizer
	// SessionID scopes the detokenization request.
	SessionID string
	// MaxTokenBytes is the longest live token, from GET /v1/tokens. It only
	// widens the batch size; correctness no longer depends on it, which
	// matters because tokens minted by a tool call during the stream are
	// longer than anything the vault held when the stream began.
	MaxTokenBytes int
}

// NewWriter builds a Writer.
//
// Reverting is enabled whenever a Detokenizer is supplied — including when
// the vault is empty at the start of the stream. A tool call in the middle of
// the response can mint the first tokens, and a writer that had switched
// itself off would then pass those surrogates straight to the screen.
func NewWriter(ctx context.Context, opts Options) *Writer {
	windowSize := MinWindowBytes
	if opts.MaxTokenBytes+1 > windowSize {
		windowSize = opts.MaxTokenBytes + 1
	}
	return &Writer{
		ctx:        ctx,
		sink:       opts.Sink,
		detok:      opts.Detok,
		sessionID:  opts.SessionID,
		windowSize: windowSize,
		enabled:    opts.Detok != nil,
	}
}

// WindowSize reports the batch size in bytes.
func (w *Writer) WindowSize() int { return w.windowSize }

// Write accepts a stream fragment. Once enough bytes are buffered it releases
// whatever llm-hasher says is past any surrogate boundary and keeps the rest.
func (w *Writer) Write(p []byte) (int, error) {
	if !w.enabled {
		return w.sink.Write(p)
	}

	w.buf = append(w.buf, p...)
	if len(w.buf) < w.windowSize {
		return len(p), nil
	}

	// Never send half a rune: JSON encoding would turn it into U+FFFD and
	// the bytes that complete it would arrive with nothing to join.
	end := completeRunes(w.buf)
	if end == 0 {
		return len(p), nil
	}

	released, pending, err := w.detok.DetokenizePartial(w.ctx, w.sessionID, string(w.buf[:end]))
	if err != nil {
		// Emitting the fragment raw would show the developer surrogates while
		// implying they are real values. Failing the stream is the honest
		// outcome; the caller turns it into a visible error.
		return 0, fmt.Errorf("stream detokenization failed: %w", err)
	}
	if len(pending) > end {
		return 0, fmt.Errorf("stream detokenization returned more pending text than it was sent")
	}
	if _, err := io.WriteString(w.sink, released); err != nil {
		return 0, err
	}

	rest := w.buf[end:]
	next := make([]byte, 0, len(pending)+len(rest))
	next = append(next, pending...)
	next = append(next, rest...)
	w.buf = next
	return len(p), nil
}

// Close flushes the retained tail through a complete detokenization. It must
// be called, or the end of every response is silently dropped.
func (w *Writer) Close() error {
	if len(w.buf) == 0 {
		return nil
	}
	defer func() { w.buf = nil }()

	if !w.enabled {
		_, err := w.sink.Write(w.buf)
		return err
	}
	reverted, err := w.detok.Detokenize(w.ctx, w.sessionID, string(w.buf))
	if err != nil {
		return fmt.Errorf("stream detokenization failed: %w", err)
	}
	_, err = io.WriteString(w.sink, reverted)
	return err
}

// completeRunes returns the length of the longest prefix of b that does not
// end in the middle of a multi-byte UTF-8 sequence.
func completeRunes(b []byte) int {
	end := len(b)
	// Walk back over at most utf8.UTFMax-1 continuation bytes to the lead byte.
	for i := 1; i < utf8.UTFMax && end-i >= 0; i++ {
		c := b[end-i]
		if c < 0x80 {
			return end // ASCII: nothing pending
		}
		if utf8.RuneStart(c) {
			if utf8.FullRune(b[end-i:]) {
				return end
			}
			return end - i
		}
	}
	return end
}
