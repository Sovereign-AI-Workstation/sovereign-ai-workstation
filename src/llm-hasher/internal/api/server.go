// Package api exposes the two endpoints the rest of the workstation calls:
// POST /v1/tokenize and POST /v1/detokenize.
//
// The contract is the one the Filesystem MCP server's TokenizationInterceptClient
// already speaks — {"text": ..., "session_id": ...} in, {"text": ...} out — so
// the two components interoperate without either being adapted to the other.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/sovereign-workstation/llm-hasher/internal/pipeline"
	"github.com/sovereign-workstation/llm-hasher/internal/vault"
)

// Pipeline is the tokenization service this API fronts.
type Pipeline interface {
	Tokenize(ctx context.Context, sessionID, text string) (*pipeline.TokenizeResult, error)
	Detokenize(ctx context.Context, sessionID, text string) (*pipeline.DetokenizeResult, error)
	DetokenizePartial(ctx context.Context, sessionID, text string) (*pipeline.DetokenizeResult, error)
	Tokens(ctx context.Context, sessionID string) ([]string, error)
}

// Vault is the readiness and statistics surface.
type Vault interface {
	Stats(ctx context.Context) (vault.Stats, error)
}

// HealthChecker is an optional dependency that can report its own liveness —
// the Presidio bridge implements it.
type HealthChecker interface {
	Health(ctx context.Context) error
}

// Server holds the HTTP handlers and their dependencies.
type Server struct {
	pipeline     Pipeline
	vault        Vault
	presidio     HealthChecker
	maxBodyBytes int64
	log          *slog.Logger
}

// Options configures a Server.
type Options struct {
	Pipeline     Pipeline
	Vault        Vault
	Presidio     HealthChecker
	MaxBodyBytes int64
	Logger       *slog.Logger
}

// New builds the Server.
func New(opts Options) *Server {
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &Server{
		pipeline:     opts.Pipeline,
		vault:        opts.Vault,
		presidio:     opts.Presidio,
		maxBodyBytes: opts.MaxBodyBytes,
		log:          logger,
	}
}

// Handler returns the routed mux.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/tokenize", s.handleTokenize)
	mux.HandleFunc("POST /v1/detokenize", s.handleDetokenize)
	mux.HandleFunc("GET /v1/tokens", s.handleTokens)
	mux.HandleFunc("GET /v1/stats", s.handleStats)
	mux.HandleFunc("GET /healthz", s.handleHealthz)
	mux.HandleFunc("GET /readyz", s.handleReadyz)
	return s.withLogging(mux)
}

type textRequest struct {
	Text      string `json:"text"`
	SessionID string `json:"session_id"`
	// Partial is honoured by /v1/detokenize only. It asks for the streaming
	// form: revert what is safe now, hand back the tail that may still be the
	// start of a surrogate. The gateway's sliding window depends on it.
	Partial bool `json:"partial,omitempty"`
}

type tokenizeResponse struct {
	Text      string   `json:"text"`
	SessionID string   `json:"session_id"`
	Entities  []entity `json:"entities"`
}

type entity struct {
	Type  string  `json:"entity_type"`
	Token string  `json:"token"`
	Start int     `json:"start"`
	End   int     `json:"end"`
	Score float64 `json:"score"`
}

type detokenizeResponse struct {
	Text         string `json:"text"`
	SessionID    string `json:"session_id"`
	Replacements int    `json:"replacements"`
	// Pending is present on partial requests: the unmodified tail held back.
	// It is surrogate text the caller sent, never plaintext.
	Pending *string `json:"pending,omitempty"`
}

type errorResponse struct {
	Error string `json:"error"`
}

func (s *Server) handleTokenize(w http.ResponseWriter, r *http.Request) {
	req, ok := s.decode(w, r)
	if !ok {
		return
	}
	if req.Partial {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: `"partial" applies to /v1/detokenize only`})
		return
	}

	result, err := s.pipeline.Tokenize(r.Context(), req.SessionID, req.Text)
	if err != nil {
		// The message must never quote the text: an error body is the one place
		// unredacted content could escape a service whose job is redaction.
		s.log.Error("tokenize failed", "session", req.SessionID, "error", err)
		writeJSON(w, http.StatusBadGateway, errorResponse{Error: "tokenization failed; no text released"})
		return
	}

	entities := make([]entity, 0, len(result.Entities))
	for _, e := range result.Entities {
		entities = append(entities, entity{
			Type: e.Type, Token: e.Token, Start: e.Start, End: e.End, Score: e.Score,
		})
	}

	s.log.Info("tokenized",
		"session", req.SessionID,
		"bytes_in", len(req.Text),
		"bytes_out", len(result.Text),
		"entities", len(entities))

	writeJSON(w, http.StatusOK, tokenizeResponse{
		Text:      result.Text,
		SessionID: req.SessionID,
		Entities:  entities,
	})
}

func (s *Server) handleDetokenize(w http.ResponseWriter, r *http.Request) {
	req, ok := s.decode(w, r)
	if !ok {
		return
	}

	detokenize := s.pipeline.Detokenize
	if req.Partial {
		detokenize = s.pipeline.DetokenizePartial
	}
	result, err := detokenize(r.Context(), req.SessionID, req.Text)
	if err != nil {
		s.log.Error("detokenize failed", "session", req.SessionID, "error", err)
		writeJSON(w, http.StatusBadGateway, errorResponse{Error: "detokenization failed"})
		return
	}

	// A partial call arrives per streamed fragment, so it logs at debug.
	logAt := s.log.Info
	if req.Partial {
		logAt = s.log.Debug
	}
	logAt("detokenized",
		"session", req.SessionID,
		"bytes_in", len(req.Text),
		"replacements", result.Replacements,
		"partial", req.Partial)

	resp := detokenizeResponse{
		Text:         result.Text,
		SessionID:    req.SessionID,
		Replacements: result.Replacements,
	}
	if req.Partial {
		pending := result.Pending
		resp.Pending = &pending
	}
	writeJSON(w, http.StatusOK, resp)
}

// handleTokens lists live surrogates. It reveals no plaintext, and the gateway
// needs it to size its streaming window against the longest token in play.
func (s *Server) handleTokens(w http.ResponseWriter, r *http.Request) {
	sessionID := r.URL.Query().Get("session_id")
	if sessionID == "" {
		// The same default the POST endpoints apply, so a session-scoped vault
		// lists the bucket that a caller omitting session_id actually wrote to.
		sessionID = "default"
	}
	tokens, err := s.pipeline.Tokens(r.Context(), sessionID)
	if err != nil {
		s.log.Error("listing tokens failed", "error", err)
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "could not list tokens"})
		return
	}
	longest := 0
	for _, t := range tokens {
		if len(t) > longest {
			longest = len(t)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"session_id":      sessionID,
		"count":           len(tokens),
		"max_token_bytes": longest,
		"tokens":          tokens,
	})
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	stats, err := s.vault.Stats(r.Context())
	if err != nil {
		s.log.Error("stats failed", "error", err)
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "could not read vault stats"})
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

// handleHealthz is liveness: the process is up and serving.
func (s *Server) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// handleReadyz is readiness: every dependency needed to tokenize is present.
//
// A configured Presidio that is down makes the service not ready, whatever
// PRESIDIO_REQUIRED says. The analyzer chain fails closed — /v1/tokenize
// refuses every request while any configured detector errors — so reporting
// "degraded, regex only" here would describe a fallback that does not exist
// and let an orchestrator route traffic to a service that will refuse it.
// PRESIDIO_REQUIRED governs startup instead: it refuses to start at all
// without PRESIDIO_URL.
func (s *Server) handleReadyz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()

	if _, err := s.vault.Stats(ctx); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "vault unavailable"})
		return
	}

	if s.presidio != nil {
		if err := s.presidio.Health(ctx); err != nil {
			writeJSON(w, http.StatusServiceUnavailable, errorResponse{
				Error: "presidio unavailable; /v1/tokenize refuses requests until it recovers",
			})
			return
		}
	} else {
		writeJSON(w, http.StatusOK, map[string]string{
			"status": "ready",
			"detail": "regex detection only: PRESIDIO_URL is unset, so names are not redacted",
		})
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

// decode reads and validates a request body, enforcing the size cap.
func (s *Server) decode(w http.ResponseWriter, r *http.Request) (textRequest, bool) {
	var req textRequest
	r.Body = http.MaxBytesReader(w, r.Body, s.maxBodyBytes)

	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeJSON(w, http.StatusRequestEntityTooLarge, errorResponse{
				Error: fmt.Sprintf("body exceeds MAX_BODY_BYTES (%d)", s.maxBodyBytes),
			})
			return req, false
		}
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "body must be JSON with a \"text\" field"})
		return req, false
	}

	if req.SessionID == "" {
		// A shared default keeps a caller that forgets the field working, at
		// the cost of sharing a TTL bucket with every other such caller.
		req.SessionID = "default"
	}
	return req, true
}

func (s *Server) withLogging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		next.ServeHTTP(w, r)
		s.log.Debug("request", "method", r.Method, "path", r.URL.Path, "ms", time.Since(started).Milliseconds())
	})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("content-type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
