// Command gateway is the Sovereign AI Workstation's local AI gateway.
//
// It is the single egress point for model traffic. Clients on the workstation —
// Continue.dev, AnythingLLM, OpenClaw — point at it instead of at a provider,
// and it decides what leaves the machine and in what form:
//
//   - a local model is served from the on-host daemon and nothing goes out;
//   - a frontier model receives only surrogate-substituted text, with the API
//     key injected here from a credential store no client can read;
//   - tool calls the model asks for are executed against local MCP servers
//     this process spawned, so the cloud never opens a connection inward;
//   - the answer is reverted through a sliding window before the developer
//     sees it.
//
// Nothing here degrades gracefully past the boundary. If the tokenizer is
// unreachable, cloud requests fail rather than going out in the clear.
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

	"github.com/sovereign-workstation/sovereign-ai-gateway/internal/api"
	"github.com/sovereign-workstation/sovereign-ai-gateway/internal/config"
	"github.com/sovereign-workstation/sovereign-ai-gateway/internal/credentials"
	"github.com/sovereign-workstation/sovereign-ai-gateway/internal/hasher"
	"github.com/sovereign-workstation/sovereign-ai-gateway/internal/mcp"
	"github.com/sovereign-workstation/sovereign-ai-gateway/internal/upstream"
)

// version is stamped at build time: -ldflags "-X main.version=$(git describe)".
var version = "dev"

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "gateway: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	log := newLogger(cfg.LogLevel)
	log.Info("starting", "version", version, "listen", cfg.ListenAddr)

	enforced := cfg.TokenizationMode == "enforce"
	if !enforced {
		log.Warn("TOKENIZATION_MODE=disabled: prompts will be sent to cloud providers " +
			"with no redaction. This defeats the tokenization boundary and is for " +
			"local development only")
	}

	tokenizer, err := hasher.New(cfg.HasherEndpoint, cfg.HasherTimeout)
	if err != nil {
		return err
	}

	if cfg.CredentialAuthValue != "" && os.Getenv("CREDENTIAL_AUTH_VALUE_FILE") == "" {
		log.Warn("CREDENTIAL_AUTH_VALUE is set in the environment, where /proc and " +
			"`podman inspect` can read it; use CREDENTIAL_AUTH_VALUE_FILE instead")
	}

	credentialStore := credentials.New(credentials.Options{
		JSONField:  cfg.CredentialJSONField,
		AuthHeader: cfg.CredentialAuthHeader,
		AuthValue:  cfg.CredentialAuthValue,
		Logger:     log,
	})

	router := &upstream.Router{
		CloudPrefixes: cfg.CloudModelPrefixes,
		Cloud:         upstream.NewAnthropic(cfg.CloudBaseURL, cfg.UpstreamTimeout),
		Local:         upstream.NewOpenAICompatible("local", cfg.LocalBaseURL, cfg.UpstreamTimeout),
	}
	log.Info("routing configured",
		"cloud_prefixes", cfg.CloudModelPrefixes,
		"local_endpoint", cfg.LocalBaseURL)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	toolServers, closeServers, err := startToolServers(ctx, cfg.MCPServers, log)
	if err != nil {
		return err
	}
	defer closeServers()

	srv := api.New(api.Options{
		Router:               router,
		Tokenizer:            tokenizer,
		Credentials:          credentialStore,
		CloudCredentialRef:   cfg.CloudCredentialRef,
		ToolServers:          toolServers,
		MaxToolIterations:    cfg.MaxToolIterations,
		MaxBodyBytes:         cfg.MaxBodyBytes,
		TokenizationEnforced: enforced,
		ListLocalModels:      cfg.ListLocalModels,
		LocalModelsHide:      cfg.LocalModelsHide,
		Logger:               log,
	})

	httpServer := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       cfg.RequestTimeout,
		// A long completion streams for minutes, so the write deadline has to
		// cover the whole response rather than a single frame.
		WriteTimeout: cfg.RequestTimeout,
		IdleTimeout:  120 * time.Second,
	}

	// A tokenizer that is down at boot is worth reporting immediately, but not
	// worth refusing to start over: it may come up seconds later under systemd,
	// and /readyz already tells an orchestrator the truth in the meantime.
	checkCtx, cancelCheck := context.WithTimeout(ctx, 3*time.Second)
	if err := tokenizer.Health(checkCtx); err != nil {
		log.Warn("llm-hasher is not answering yet; cloud requests will be refused until it is",
			"endpoint", cfg.HasherEndpoint, "error", err)
	} else {
		log.Info("llm-hasher reachable", "endpoint", cfg.HasherEndpoint)
	}
	cancelCheck()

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

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("graceful shutdown: %w", err)
	}
	return nil
}

// startToolServers spawns every configured MCP server and returns a closer.
//
// A server that fails to start aborts the boot. The alternative — carrying on
// with a partial tool set — produces a gateway that looks healthy while the
// model silently cannot read files, which is far harder to diagnose than a
// refusal at startup.
func startToolServers(ctx context.Context, specs []config.MCPServerSpec, log *slog.Logger) ([]api.ToolServer, func(), error) {
	var (
		servers []api.ToolServer
		clients []interface{ Close() error }
	)
	closeAll := func() {
		for _, c := range clients {
			_ = c.Close()
		}
	}

	for _, spec := range specs {
		startCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		var (
			server api.ToolServer
			closer interface{ Close() error }
			err    error
		)
		if spec.URL != "" {
			// A separate service (Streamable HTTP). Same rule as a child:
			// if it does not answer within the start deadline, the gateway
			// refuses to start rather than run with a partial tool set.
			var c *mcp.HTTPClient
			c, err = mcp.StartHTTP(startCtx, mcp.HTTPOptions{Name: spec.Name, URL: spec.URL, Logger: log})
			server, closer = c, c
		} else {
			var c *mcp.Client
			c, err = mcp.Start(startCtx, mcp.Options{
				Name:    spec.Name,
				Command: spec.Command,
				Args:    spec.Args,
				Env:     spec.Env,
				Logger:  log,
			})
			server, closer = c, c
		}
		cancel()
		if err != nil {
			closeAll()
			return nil, func() {}, fmt.Errorf("starting MCP server %q: %w", spec.Name, err)
		}
		clients = append(clients, closer)
		servers = append(servers, server)
	}

	if len(servers) == 0 {
		log.Warn("no MCP servers configured: the model will be offered no tools. " +
			"Set MCP_CONFIG to point at the filesystem server manifest")
	}
	return servers, closeAll, nil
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
	return slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: lvl}))
}
