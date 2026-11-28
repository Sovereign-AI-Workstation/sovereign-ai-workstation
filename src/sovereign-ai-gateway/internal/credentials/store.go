// Package credentials resolves the upstream API keys the gateway injects into
// outbound requests.
//
// This closes finding #15 of the C4 validation report: all three C4 levels say
// the gateway "injects vaulted API credentials", but no element ever modelled
// where those credentials live. They are not in the tokenization vault — that
// holds the surrogate map and nothing else — and putting them in the agent, the
// Caddyfile or a compose file is exactly the plaintext-token problem the
// architecture review already flagged in the Ansible playbook.
//
// A credential is named by a reference, and the scheme decides custody:
//
//	file:/run/credentials/anthropic.key   systemd LoadCredential, or a 0600 file
//	env:ANTHROPIC_API_KEY                 development only; logged as a warning
//	http://127.0.0.1:3000/v1/secret/...   a local secret API such as Databunker
//
// Values are read at request time, not cached at boot, so rotating a key takes
// effect without restarting the gateway.
package credentials

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// Store resolves credential references to secret values.
type Store struct {
	http *http.Client
	// jsonField is the field to read from an HTTP store's JSON response.
	// Databunker returns {"status":"ok","token":"..."}; other stores differ,
	// so the field is configurable rather than guessed.
	jsonField string
	// authHeader and authValue authenticate to the HTTP store, e.g.
	// X-Bunker-Token for Databunker.
	authHeader string
	authValue  string
	log        *slog.Logger
}

// Options configures a Store.
type Options struct {
	Timeout    time.Duration
	JSONField  string
	AuthHeader string
	AuthValue  string
	Logger     *slog.Logger
}

// New builds a Store.
func New(opts Options) *Store {
	if opts.Timeout <= 0 {
		opts.Timeout = 5 * time.Second
	}
	if opts.JSONField == "" {
		opts.JSONField = "token"
	}
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &Store{
		http: &http.Client{
			Timeout: opts.Timeout,
			// A secret store never needs to redirect, and following one would
			// forward the store's auth header (custom headers such as
			// X-Bunker-Token survive a cross-host redirect) to wherever it
			// points — including off the loopback interface.
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		jsonField:  opts.JSONField,
		authHeader: opts.AuthHeader,
		authValue:  opts.AuthValue,
		log:        logger,
	}
}

// Resolve returns the secret behind a reference.
//
// The returned error never quotes the value, and neither does any log line
// this package writes.
func (s *Store) Resolve(ctx context.Context, reference string) (string, error) {
	reference = strings.TrimSpace(reference)
	if reference == "" {
		return "", fmt.Errorf("credentials: empty reference")
	}

	switch {
	case strings.HasPrefix(reference, "file:"):
		return s.fromFile(strings.TrimPrefix(reference, "file:"))
	case strings.HasPrefix(reference, "env:"):
		return s.fromEnv(strings.TrimPrefix(reference, "env:"))
	case strings.HasPrefix(reference, "http://"), strings.HasPrefix(reference, "https://"):
		return s.fromHTTP(ctx, reference)
	default:
		return "", fmt.Errorf("credentials: reference %q has no scheme; "+
			"use file:, env: or a http(s):// secret-store URL", redactRef(reference))
	}
}

func (s *Store) fromFile(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("credentials: reading %s: %w", path, err)
	}
	// A world-readable key file is a finding, not a preference: every process
	// on the host can read it, which defeats the mTLS boundary entirely.
	if mode := info.Mode().Perm(); mode&0o077 != 0 {
		s.log.Warn("credential file is readable beyond its owner",
			"path", path, "mode", fmt.Sprintf("%04o", mode))
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("credentials: reading %s: %w", path, err)
	}
	value := strings.TrimSpace(string(data))
	if value == "" {
		return "", fmt.Errorf("credentials: %s is empty", path)
	}
	return value, nil
}

func (s *Store) fromEnv(name string) (string, error) {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		return "", fmt.Errorf("credentials: environment variable %s is unset or empty", name)
	}
	// An environment variable is visible in /proc, in `podman inspect`, and in
	// any core dump. Fine for a laptop experiment, not for the boundary this
	// workstation is built around.
	s.log.Warn("upstream credential is coming from the environment; "+
		"move it to file: or a local secret store for production use", "variable", name)
	return value, nil
}

func (s *Store) fromHTTP(ctx context.Context, endpoint string) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", fmt.Errorf("credentials: bad store URL: %w", err)
	}
	if u.Scheme == "http" && !isLoopback(u.Hostname()) {
		return "", fmt.Errorf("credentials: refusing to fetch a secret over plaintext HTTP "+
			"from non-loopback host %q", u.Hostname())
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", fmt.Errorf("credentials: building request: %w", err)
	}
	req.Header.Set("accept", "application/json")
	if s.authHeader != "" && s.authValue != "" {
		req.Header.Set(s.authHeader, s.authValue)
	}

	resp, err := s.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("credentials: secret store unreachable: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if err != nil {
		return "", fmt.Errorf("credentials: reading secret store response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		// The body may echo the secret on some stores, so only the status goes
		// into the error. A 3xx lands here too: redirects are not followed.
		return "", fmt.Errorf("credentials: secret store returned HTTP %d", resp.StatusCode)
	}

	var decoded map[string]any
	if err := json.Unmarshal(body, &decoded); err != nil {
		// A store that returns the bare secret as text is also acceptable.
		if value := strings.TrimSpace(string(body)); value != "" && !strings.HasPrefix(value, "{") {
			return value, nil
		}
		return "", fmt.Errorf("credentials: secret store response is not JSON: %w", err)
	}

	value, ok := decoded[s.jsonField].(string)
	if !ok || strings.TrimSpace(value) == "" {
		return "", fmt.Errorf("credentials: secret store response has no string field %q", s.jsonField)
	}
	return strings.TrimSpace(value), nil
}

func isLoopback(host string) bool {
	switch host {
	case "localhost", "127.0.0.1", "::1", "[::1]":
		return true
	default:
		return false
	}
}

// redactRef keeps a malformed reference out of the logs in case someone pasted
// the secret itself where the reference belongs — which is exactly the mistake
// this error is most likely to be reporting. It used to keep four characters
// at each end; eight characters of a pasted key is eight too many.
func redactRef(ref string) string {
	return fmt.Sprintf("(%d characters, redacted)", len(ref))
}
