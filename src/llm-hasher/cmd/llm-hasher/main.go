// Command llm-hasher is the Sovereign AI Workstation's tokenization middleware.
//
// It is the cryptographic interceptor of the C4 model: the one process that
// knows which real value each surrogate stands for. Everything else on the
// workstation — the gateway on the chat path, the Filesystem MCP server on the
// file path — calls it over loopback and holds no plaintext of its own.
//
//	POST /v1/tokenize    real text  -> surrogates, mapping stored
//	POST /v1/detokenize  surrogates -> real text, mapping looked up
//
// Run it with no configuration and it binds 127.0.0.1:8081, keeps its vault at
// /var/lib/llm-hasher/vault.db, generates its keys on first boot, and detects
// with the built-in regex ruleset. Point PRESIDIO_URL at the local Presidio
// container to add semantic detection.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/sovereign-workstation/llm-hasher/internal/analyzer"
	"github.com/sovereign-workstation/llm-hasher/internal/api"
	"github.com/sovereign-workstation/llm-hasher/internal/config"
	"github.com/sovereign-workstation/llm-hasher/internal/pipeline"
	"github.com/sovereign-workstation/llm-hasher/internal/tokenizer"
	"github.com/sovereign-workstation/llm-hasher/internal/vault"
)

// version is stamped at build time: -ldflags "-X main.version=$(git describe)".
var version = "dev"

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "llm-hasher: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	log := newLogger(cfg.LogLevel)
	log.Info("starting", "version", version, "listen", cfg.ListenAddr, "vault", cfg.VaultPath)

	for _, k := range cfg.GeneratedKeys {
		// Worth shouting about: a regenerated key silently orphans every
		// mapping already in the vault, and tokens in flight stop resolving.
		log.Warn("generated a new key on first boot; existing mappings encrypted "+
			"under a previous key are now unreadable", "key", k)
	}

	tok, err := tokenizer.New(cfg.TokenSecret, tokenizer.Style(cfg.TokenStyle))
	if err != nil {
		return err
	}

	store, err := vault.Open(vault.Options{
		Path:    cfg.VaultPath,
		Key:     cfg.VaultKey,
		TTL:     cfg.MappingTTL,
		Deriver: tok,
	})
	if err != nil {
		return err
	}
	defer func() { _ = store.Close() }()

	detectors := []analyzer.Analyzer{analyzer.NewRegexAnalyzer()}
	var presidio *analyzer.PresidioAnalyzer
	if cfg.PresidioURL != "" {
		presidio, err = analyzer.NewPresidioAnalyzer(cfg.PresidioURL, cfg.PresidioTimeout, nil)
		if err != nil {
			return err
		}
		detectors = append(detectors, presidio)
		log.Info("presidio bridge enabled; tokenize fails closed while it is unreachable", "url", cfg.PresidioURL)
	} else {
		log.Warn("PRESIDIO_URL is unset: detection is regex-only, so names, " +
			"organisations and locations will not be redacted")
	}

	chain := analyzer.NewChain(cfg.MinScore, cfg.EnabledEntities, cfg.DisabledEntities, detectors...)
	pipe := pipeline.New(chain, store)

	srv := api.New(api.Options{
		Pipeline:     pipe,
		Vault:        store,
		Presidio:     healthChecker(presidio),
		MaxBodyBytes: cfg.MaxBodyBytes,
		Logger:       log,
	})

	httpServer := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       cfg.RequestTimeout,
		WriteTimeout:      cfg.RequestTimeout,
		IdleTimeout:       120 * time.Second,
		ErrorLog:          nil,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go purgeLoop(ctx, store, cfg.PurgeInterval, log)

	errCh := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", cfg.ListenAddr)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case err := <-errCh:
		return fmt.Errorf("http server: %w", err)
	case <-ctx.Done():
		log.Info("shutting down")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("graceful shutdown: %w", err)
	}
	return nil
}

// purgeLoop enforces the TTL. Without it the vault grows without bound and the
// "mappings evaporate after the session" property in the C4 model is only a
// claim about queries, not about what is on disk.
//
// The first sweep runs at startup: rows that expired while the service was
// down are deleted now, not PURGE_INTERVAL later.
func purgeLoop(ctx context.Context, store *vault.Vault, every time.Duration, log *slog.Logger) {
	purge := func() {
		n, err := store.Purge(ctx)
		if err != nil {
			log.Error("purging expired mappings failed", "error", err)
			return
		}
		if n > 0 {
			log.Info("purged expired mappings", "count", n)
		}
	}
	purge()

	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			purge()
		}
	}
}

// healthChecker avoids handing the API a non-nil interface wrapping a nil
// pointer, which would make its `if s.presidio != nil` check pass wrongly.
func healthChecker(p *analyzer.PresidioAnalyzer) api.HealthChecker {
	if p == nil {
		return nil
	}
	return p
}

func newLogger(level string) *slog.Logger {
	var lvl slog.Level
	switch level {
	case "debug":
		lvl = slog.LevelDebug
	case "warn":
		lvl = slog.LevelWarn
	case "error":
		lvl = slog.LevelError
	default:
		lvl = slog.LevelInfo
	}
	// Structured JSON on stderr: the workstation's journald picks it up, and
	// stdout stays free for anything that wants to pipe this process.
	return slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: lvl}))
}
