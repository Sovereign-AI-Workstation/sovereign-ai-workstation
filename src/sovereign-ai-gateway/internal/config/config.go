// Package config loads the gateway's runtime configuration.
//
// The defaults describe the workstation as the C4 model and the Caddyfile
// define it, so the gateway comes up correctly with no environment at all:
// loopback on 8080 behind Caddy, llm-hasher on 8081, Ollama on 11434.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// MCPServerSpec describes one MCP server subprocess to spawn.
type MCPServerSpec struct {
	// Name namespaces the server's tools, e.g. "filesystem".
	Name string `json:"name"`
	// Command and Args launch it. On this workstation that is normally
	// `podman run --rm -i ...` against the sovereign-mcp-filesystem image.
	Command string   `json:"command"`
	Args    []string `json:"args"`
	// Env is passed verbatim. Nothing is inherited from the gateway's own
	// environment, so an API key here cannot leak into a filesystem tool.
	Env []string `json:"env"`
	// URL selects the Streamable HTTP transport instead of a subprocess, for a
	// server that runs as its own service (Structurizr MCP, 2026-10-21). Set
	// either Command or URL, never both. Must be plain http on loopback: tool
	// arguments are detokenized before they are sent, so this endpoint sees
	// plaintext exactly like a stdio child does.
	URL string `json:"url"`
}

// Config is the fully resolved configuration for one process lifetime.
type Config struct {
	ListenAddr       string
	AllowNonLoopback bool

	// HasherEndpoint is llm-hasher's /v1 base. Must be loopback.
	HasherEndpoint string
	HasherTimeout  time.Duration
	// TokenizationMode "enforce" refuses to send anything off-host without
	// tokenizing it. "disabled" is a development escape hatch that sends raw
	// prompts to the cloud, and is logged as a warning on every startup.
	TokenizationMode string

	// CloudBaseURL, empty for the public Anthropic API.
	CloudBaseURL string
	// CloudCredentialRef names the API key: file:, env: or a secret-store URL.
	CloudCredentialRef string
	// CloudModelPrefixes decide which model names leave the host.
	CloudModelPrefixes []string

	// LocalBaseURL is the on-host OpenAI-compatible endpoint (Ollama). It
	// receives raw, untokenized prompts, so it must be loopback.
	LocalBaseURL string
	// ListLocalModels makes GET /v1/models return the local daemon's models.
	// Off by default: the endpoint then stays empty, as before.
	ListLocalModels bool
	// LocalModelsHide are case-insensitive substrings; a local model whose
	// name contains one is left out of the listing (embedding and base models
	// are not chat models). It only shapes the listing; routing is unchanged.
	LocalModelsHide []string

	UpstreamTimeout time.Duration

	// MCPServers are spawned at startup and their tools offered to the model.
	MCPServers []MCPServerSpec
	// MaxToolIterations bounds the agentic loop. Without it, a model that
	// keeps asking for tools loops until the request times out.
	MaxToolIterations int

	CredentialJSONField  string
	CredentialAuthHeader string
	CredentialAuthValue  string

	MaxBodyBytes   int64
	RequestTimeout time.Duration
	LogLevel       string
}

// Load reads configuration from the process environment.
func Load() (*Config, error) {
	cfg := &Config{
		ListenAddr:           env("LISTEN_ADDR", "127.0.0.1:8080"),
		HasherEndpoint:       strings.TrimRight(env("HASHER_ENDPOINT", "http://127.0.0.1:8081/v1"), "/"),
		TokenizationMode:     strings.ToLower(env("TOKENIZATION_MODE", "enforce")),
		CloudBaseURL:         env("CLOUD_BASE_URL", ""),
		CloudCredentialRef:   env("CLOUD_CREDENTIAL_REF", "file:/run/credentials/anthropic.key"),
		CloudModelPrefixes:   listEnv("CLOUD_MODEL_PREFIXES", []string{"claude-"}),
		LocalBaseURL:         env("LOCAL_BASE_URL", "http://127.0.0.1:11434/v1"),
		LocalModelsHide:      listEnv("LOCAL_MODELS_HIDE", []string{"embed", "-base"}),
		CredentialJSONField:  env("CREDENTIAL_JSON_FIELD", "token"),
		CredentialAuthHeader: env("CREDENTIAL_AUTH_HEADER", ""),
		LogLevel:             strings.ToLower(env("LOG_LEVEL", "info")),
	}

	if cfg.TokenizationMode != "enforce" && cfg.TokenizationMode != "disabled" {
		return nil, fmt.Errorf("TOKENIZATION_MODE must be %q or %q, got %q",
			"enforce", "disabled", cfg.TokenizationMode)
	}

	var err error
	if cfg.AllowNonLoopback, err = boolEnv("ALLOW_NON_LOOPBACK", false); err != nil {
		return nil, err
	}
	if cfg.CredentialAuthValue, err = secretEnv("CREDENTIAL_AUTH_VALUE"); err != nil {
		return nil, err
	}
	if cfg.ListLocalModels, err = boolEnv("LIST_LOCAL_MODELS", false); err != nil {
		return nil, err
	}
	if err := checkLoopbackURL("LOCAL_BASE_URL", cfg.LocalBaseURL); err != nil {
		return nil, err
	}
	if cfg.HasherTimeout, err = durationEnv("HASHER_TIMEOUT", 10*time.Second); err != nil {
		return nil, err
	}
	if cfg.UpstreamTimeout, err = durationEnv("UPSTREAM_TIMEOUT", 10*time.Minute); err != nil {
		return nil, err
	}
	if cfg.RequestTimeout, err = durationEnv("REQUEST_TIMEOUT", 15*time.Minute); err != nil {
		return nil, err
	}
	if cfg.MaxBodyBytes, err = intEnv("MAX_BODY_BYTES", 32*1024*1024); err != nil {
		return nil, err
	}
	iterations, err := intEnv("MAX_TOOL_ITERATIONS", 8)
	if err != nil {
		return nil, err
	}
	cfg.MaxToolIterations = int(iterations)

	if err := cfg.checkListenAddr(); err != nil {
		return nil, err
	}
	if cfg.MCPServers, err = loadMCPServers(); err != nil {
		return nil, err
	}
	return cfg, nil
}

// checkListenAddr keeps the gateway on loopback by default.
//
// Caddy terminates TLS and enforces mTLS in front of it; a gateway bound to a
// routable interface would let any process on the network reach the credential
// injector directly, which is the bypass the C4 validation report flags as
// finding #9.
func (c *Config) checkListenAddr() error {
	host, _, err := net.SplitHostPort(c.ListenAddr)
	if err != nil {
		return fmt.Errorf("LISTEN_ADDR %q is not host:port: %w", c.ListenAddr, err)
	}
	if c.AllowNonLoopback {
		return nil
	}
	if host == "" {
		return errors.New("LISTEN_ADDR binds all interfaces; the gateway injects API " +
			"credentials and must sit behind Caddy's mTLS boundary. " +
			"Set ALLOW_NON_LOOPBACK=1 only if something else terminates mTLS")
	}
	if host == "localhost" {
		return nil
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("LISTEN_ADDR host %q is not loopback; the gateway injects API "+
			"credentials and must sit behind Caddy. Set ALLOW_NON_LOOPBACK=1 to override", host)
	}
	return nil
}

// checkLoopbackURL refuses a local-path endpoint that is not on this host.
//
// The local route is the one that is *not* tokenized: a model name without a
// cloud prefix sends the raw prompt to LOCAL_BASE_URL, by design. Pointed at a
// LAN inference box or a hosted OpenAI-compatible API, that design would send
// every unrecognised model's prompt off the host in the clear. There is no
// override; a remote OpenAI-compatible backend belongs behind the tokenized
// cloud path.
func checkLoopbackURL(name, raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return fmt.Errorf("%s %q is not an absolute URL", name, raw)
	}
	host := u.Hostname()
	if host == "localhost" {
		return nil
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return nil
	}
	return fmt.Errorf("%s host %q is not loopback; this endpoint receives untokenized prompts", name, host)
}

// checkToolServerURL keeps an HTTP tool server on this host. Tool arguments
// are reverted to plaintext before the call (api.executeTool), so a remote
// URL would send detokenized workstation data off the host. Plain http only:
// a loopback hop gains nothing from TLS, and https would invite pointing it
// at a hosted MCP endpoint. There is no override.
func checkToolServerURL(name, raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return fmt.Errorf("MCP server %q url %q is not an absolute URL", name, raw)
	}
	if u.Scheme != "http" {
		return fmt.Errorf("MCP server %q url %q: only http on loopback is allowed", name, raw)
	}
	if u.User != nil {
		return fmt.Errorf("MCP server %q url carries credentials; it must not", name)
	}
	host := u.Hostname()
	if host == "localhost" {
		return nil
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return nil
	}
	return fmt.Errorf("MCP server %q host %q is not loopback; tool arguments are plaintext", name, host)
}

// secretEnv reads a secret from NAME_FILE (preferred) or NAME. The file form
// keeps the value out of /proc/<pid>/environ and `podman inspect`, which is
// where an environment variable ends up.
func secretEnv(name string) (string, error) {
	if path := strings.TrimSpace(os.Getenv(name + "_FILE")); path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return "", fmt.Errorf("reading %s_FILE: %w", name, err)
		}
		return strings.TrimSpace(string(data)), nil
	}
	return strings.TrimSpace(os.Getenv(name)), nil
}

// loadMCPServers reads the tool-server manifest.
//
// MCP_SERVERS holds inline JSON; MCP_CONFIG points at a file holding the same.
// An empty configuration is valid and simply means the model is offered no
// tools — a chat-only gateway.
func loadMCPServers() ([]MCPServerSpec, error) {
	raw := strings.TrimSpace(os.Getenv("MCP_SERVERS"))
	if raw == "" {
		path := strings.TrimSpace(os.Getenv("MCP_CONFIG"))
		if path == "" {
			return nil, nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil, nil
			}
			return nil, fmt.Errorf("reading MCP_CONFIG %s: %w", path, err)
		}
		raw = string(data)
	}

	// Both a bare array and a {"servers": [...]} wrapper are accepted, because
	// both shapes appear in MCP configuration files in the wild.
	var wrapper struct {
		Servers []MCPServerSpec `json:"servers"`
	}
	if err := json.Unmarshal([]byte(raw), &wrapper); err == nil && wrapper.Servers != nil {
		return validateServers(wrapper.Servers)
	}

	var list []MCPServerSpec
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		return nil, fmt.Errorf("MCP server configuration is not valid JSON: %w", err)
	}
	return validateServers(list)
}

func validateServers(servers []MCPServerSpec) ([]MCPServerSpec, error) {
	seen := map[string]bool{}
	for i, s := range servers {
		if strings.TrimSpace(s.Name) == "" {
			return nil, fmt.Errorf("MCP server %d has no name", i)
		}
		hasCommand := strings.TrimSpace(s.Command) != ""
		hasURL := strings.TrimSpace(s.URL) != ""
		switch {
		case hasCommand && hasURL:
			return nil, fmt.Errorf("MCP server %q sets both command and url; choose one transport", s.Name)
		case !hasCommand && !hasURL:
			return nil, fmt.Errorf("MCP server %q has no command and no url", s.Name)
		case hasURL:
			if err := checkToolServerURL(s.Name, s.URL); err != nil {
				return nil, err
			}
		}
		if seen[s.Name] {
			// Duplicate names would make namespaced tool names ambiguous, and
			// a tool call could be dispatched to the wrong server.
			return nil, fmt.Errorf("MCP server name %q is used twice", s.Name)
		}
		seen[s.Name] = true
	}
	return servers, nil
}

func env(name, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(name)); v != "" {
		return v
	}
	return fallback
}

func listEnv(name string, fallback []string) []string {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return fallback
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// boolEnv rejects anything it does not recognise, so a typo cannot silently
// read as false.
func boolEnv(name string, fallback bool) (bool, error) {
	raw := strings.ToLower(strings.TrimSpace(os.Getenv(name)))
	switch raw {
	case "":
		return fallback, nil
	case "1", "true", "yes", "on":
		return true, nil
	case "0", "false", "no", "off":
		return false, nil
	default:
		return false, fmt.Errorf("%s must be true or false, got %q", name, raw)
	}
}

func intEnv(name string, fallback int64) (int64, error) {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return fallback, nil
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || v <= 0 {
		return 0, fmt.Errorf("%s must be a positive integer, got %q", name, raw)
	}
	return v, nil
}

func durationEnv(name string, fallback time.Duration) (time.Duration, error) {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("%s must be a positive Go duration (e.g. 10m), got %q", name, raw)
	}
	return d, nil
}
