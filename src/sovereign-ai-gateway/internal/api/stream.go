package api

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/sovereign-workstation/sovereign-ai-gateway/internal/stream"
	"github.com/sovereign-workstation/sovereign-ai-gateway/internal/upstream"
)

type streamParams struct {
	sessionID  string
	provider   upstream.Provider
	request    upstream.Request
	credential string
	// revert is false for the local path, where nothing was tokenized.
	revert bool
}

// streamCompletion runs a streaming request and emits OpenAI-shaped SSE chunks.
//
// The chain is: provider deltas -> sliding window -> SSE frames -> client.
// Putting the window before the SSE encoder rather than after is what makes it
// work: it buffers on *text* boundaries, where surrogates live, not on frame
// boundaries, which are an artefact of the transport.
func (s *Server) streamCompletion(w http.ResponseWriter, r *http.Request, p streamParams) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError,
			"this server cannot stream responses", "server_error")
		return
	}

	ctx := r.Context()

	// The window must be at least as wide as the longest live surrogate, so ask
	// llm-hasher how wide that is before the first byte arrives.
	maxTokenBytes := 0
	if p.revert {
		stats, err := s.tokenizer.Tokens(ctx, p.sessionID)
		if err != nil {
			s.log.Error("could not size the streaming window", "error", err)
			writeError(w, http.StatusBadGateway,
				"tokenization middleware unavailable; the request was not sent", "tokenization_error")
			return
		}
		maxTokenBytes = stats.MaxTokenBytes
	}

	w.Header().Set("content-type", "text/event-stream")
	w.Header().Set("cache-control", "no-cache")
	w.Header().Set("connection", "keep-alive")
	// Caddy is configured with `flush_interval -1` for these routes; this header
	// covers any other proxy that ends up in front of the gateway.
	w.Header().Set("x-accel-buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	id := "chatcmpl-" + newID()
	created := time.Now().Unix()
	model := p.request.Model

	sink := &sseSink{w: w, flusher: flusher, id: id, created: created, model: model}
	opts := stream.Options{
		Sink:          sink,
		SessionID:     p.sessionID,
		MaxTokenBytes: maxTokenBytes,
	}
	if p.revert {
		opts.Detok = s.tokenizer
	}
	window := stream.NewWriter(ctx, opts)

	// Announce the assistant role first, as OpenAI clients expect.
	sink.writeChunk(chatChoice{Index: 0, Delta: &chatDelta{Role: upstream.RoleAssistant}})

	onDelta := func(text string) error {
		_, err := window.Write([]byte(text))
		return err
	}

	resp, err := s.runToolLoop(ctx, p.provider, &p.request, p.credential, p.sessionID, p.revert, onDelta)
	if err != nil {
		// The headers are already sent, so the error has to travel in-band.
		// Flushing the window first would emit a partial answer as if it were
		// complete, so it is discarded.
		s.log.Error("streaming completion failed", "provider", p.provider.Name(), "error", err)
		sink.writeError(err)
		return
	}

	if err := window.Close(); err != nil {
		s.log.Error("flushing the streaming window failed", "error", err)
		sink.writeError(err)
		return
	}

	// Tool calls the gateway did not execute belong to the client; they are
	// emitted whole, since a partial tool call is not actionable, and with
	// their arguments reverted, since the client runs them against real data.
	clientCalls := resp.ToolCalls
	if p.revert {
		clientCalls, err = s.revertToolCalls(ctx, p.sessionID, clientCalls)
		if err != nil {
			s.log.Error("reverting client tool calls failed", "error", err)
			sink.writeError(err)
			return
		}
	}
	if calls := toolCallsToWire(clientCalls); len(calls) > 0 {
		sink.writeChunk(chatChoice{Index: 0, Delta: &chatDelta{ToolCalls: calls}})
	}

	sink.writeChunk(chatChoice{Index: 0, Delta: &chatDelta{}, FinishReason: finishReason(resp.StopReason)})
	sink.writeDone()
}

// sseSink turns released text into OpenAI chat.completion.chunk frames.
type sseSink struct {
	w       http.ResponseWriter
	flusher http.Flusher
	id      string
	created int64
	model   string
}

// Write implements io.Writer, so the sliding window can drive it directly.
func (s *sseSink) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	s.writeChunk(chatChoice{Index: 0, Delta: &chatDelta{Content: string(p)}})
	return len(p), nil
}

func (s *sseSink) writeChunk(choice chatChoice) {
	payload, err := json.Marshal(chatChunk{
		ID:      s.id,
		Object:  "chat.completion.chunk",
		Created: s.created,
		Model:   s.model,
		Choices: []chatChoice{choice},
	})
	if err != nil {
		return
	}
	_, _ = fmt.Fprintf(s.w, "data: %s\n\n", payload)
	s.flusher.Flush()
}

// writeError emits an in-band error frame. Clients that ignore it will simply
// see the stream end without a finish_reason, which is also a failure signal.
func (s *sseSink) writeError(err error) {
	var body errorBody
	body.Error.Message = err.Error()
	body.Error.Type = "upstream_error"
	payload, marshalErr := json.Marshal(body)
	if marshalErr != nil {
		return
	}
	_, _ = fmt.Fprintf(s.w, "data: %s\n\n", payload)
	s.flusher.Flush()
}

func (s *sseSink) writeDone() {
	_, _ = fmt.Fprint(s.w, "data: [DONE]\n\n")
	s.flusher.Flush()
}

func newID() string {
	var buf [12]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(buf[:])
}
