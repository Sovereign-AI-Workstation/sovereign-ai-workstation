// Package config loads llm-hasher's runtime configuration from the environment.
//
// Every value has a conservative default. The two keys — VAULT_KEY and
// TOKEN_SECRET — are never guessable: they are read from the environment or a
// key file, and when neither exists they are generated from crypto/rand and
// written at 0600 beside the vault, never derived from anything predictable.
// A malformed value refuses startup rather than falling back to a default.
package config

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Config is the fully resolved configuration for one process lifetime.
type Config struct {
	// ListenAddr is the TCP address the API binds. Loopback is enforced unless
	// AllowNonLoopback is set, because plaintext is POSTed to this address.
	ListenAddr       string
	AllowNonLoopback bool

	// VaultPath is the SQLite file holding token-to-plaintext mappings.
	VaultPath string
	// VaultKey is the 32-byte AES-256-GCM key protecting the plaintext column.
	VaultKey []byte
	// TokenSecret keys the deterministic pseudonym derivation. Separate from
	// VaultKey so the token namespace survives a vault re-key.
	TokenSecret []byte
	// MappingTTL is how long a mapping stays resolvable after its last use.
	MappingTTL time.Duration
	// PurgeInterval is how often expired mappings are deleted.
	PurgeInterval time.Duration

	// PresidioURL, when set, enables the NLP bridge for entities regexes cannot
	// see (names, organisations, locations). Empty disables it.
	PresidioURL     string
	PresidioTimeout time.Duration
	// PresidioRequired refuses startup when PresidioURL is empty, so a
	// deployment cannot silently run regex-only (and leave names unredacted)
	// because a variable went missing. A configured Presidio that is down is
	// always fatal to tokenize and to readiness, whatever this says.
	PresidioRequired bool
	// MinScore drops detections the analyzers are not confident about.
	MinScore float64

	// TokenStyle selects the shape of emitted tokens: "preserving" mirrors the
	// character classes of the original, "marked" emits an obvious <TYPE_hash>.
	TokenStyle string
	// EnabledEntities, when non-empty, restricts detection to these types.
	EnabledEntities []string
	// DisabledEntities is subtracted after EnabledEntities is applied.
	DisabledEntities []string

	MaxBodyBytes   int64
	RequestTimeout time.Duration
	LogLevel       string

	// GeneratedKeys records which keys were created on this boot, so main can
	// warn: a fresh key makes every previously stored mapping unreadable.
	GeneratedKeys []string
}

// Load reads configuration from the process environment.
func Load() (*Config, error) {
	cfg := &Config{
		ListenAddr:       env("LISTEN_ADDR", "127.0.0.1:8081"),
		VaultPath:        env("VAULT_PATH", "/var/lib/llm-hasher/vault.db"),
		PresidioURL:      strings.TrimRight(env("PRESIDIO_URL", ""), "/"),
		TokenStyle:       strings.ToLower(env("TOKEN_STYLE", "preserving")),
		EnabledEntities:  listEnv("ENABLED_ENTITIES"),
		DisabledEntities: listEnv("DISABLED_ENTITIES"),
		LogLevel:         strings.ToLower(env("LOG_LEVEL", "info")),
	}

	var err error
	if cfg.AllowNonLoopback, err = boolEnv("ALLOW_NON_LOOPBACK", false); err != nil {
		return nil, err
	}
	if cfg.PresidioRequired, err = boolEnv("PRESIDIO_REQUIRED", false); err != nil {
		return nil, err
	}
	if cfg.MappingTTL, err = durationEnv("MAPPING_TTL", 24*time.Hour); err != nil {
		return nil, err
	}
	if cfg.PurgeInterval, err = durationEnv("PURGE_INTERVAL", 10*time.Minute); err != nil {
		return nil, err
	}
	if cfg.PresidioTimeout, err = durationEnv("PRESIDIO_TIMEOUT", 5*time.Second); err != nil {
		return nil, err
	}
	if cfg.RequestTimeout, err = durationEnv("REQUEST_TIMEOUT", 30*time.Second); err != nil {
		return nil, err
	}
	if cfg.MaxBodyBytes, err = intEnv("MAX_BODY_BYTES", 16*1024*1024); err != nil {
		return nil, err
	}
	if cfg.MinScore, err = floatEnv("MIN_SCORE", 0.4); err != nil {
		return nil, err
	}

	if cfg.TokenStyle != "preserving" && cfg.TokenStyle != "marked" {
		return nil, fmt.Errorf("TOKEN_STYLE must be %q or %q, got %q", "preserving", "marked", cfg.TokenStyle)
	}

	if err := cfg.checkListenAddr(); err != nil {
		return nil, err
	}
	if cfg.PresidioURL != "" {
		if _, err := url.Parse(cfg.PresidioURL); err != nil {
			return nil, fmt.Errorf("PRESIDIO_URL is not a URL: %w", err)
		}
	} else if cfg.PresidioRequired {
		return nil, errors.New("PRESIDIO_REQUIRED is set but PRESIDIO_URL is empty; " +
			"refusing to run regex-only, which leaves names, organisations and locations unredacted")
	}

	var generated bool
	if cfg.VaultKey, generated, err = loadKey("VAULT_KEY", "VAULT_KEY_FILE", cfg.VaultPath+".key"); err != nil {
		return nil, err
	} else if generated {
		cfg.GeneratedKeys = append(cfg.GeneratedKeys, "VAULT_KEY")
	}
	if cfg.TokenSecret, generated, err = loadKey("TOKEN_SECRET", "TOKEN_SECRET_FILE", cfg.VaultPath+".token-secret"); err != nil {
		return nil, err
	} else if generated {
		cfg.GeneratedKeys = append(cfg.GeneratedKeys, "TOKEN_SECRET")
	}

	return cfg, nil
}

// checkListenAddr refuses a non-loopback bind by default. Callers POST raw
// secrets here; a 0.0.0.0 bind would put them on the wire in the clear.
func (c *Config) checkListenAddr() error {
	host, _, err := net.SplitHostPort(c.ListenAddr)
	if err != nil {
		return fmt.Errorf("LISTEN_ADDR %q is not host:port: %w", c.ListenAddr, err)
	}
	if c.AllowNonLoopback {
		return nil
	}
	// An empty host means "all interfaces" and is never loopback.
	if host == "" {
		return errors.New("LISTEN_ADDR binds all interfaces; set ALLOW_NON_LOOPBACK=1 only behind mTLS")
	}
	if host == "localhost" {
		return nil
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("LISTEN_ADDR host %q is not loopback; raw plaintext is POSTed to this "+
			"address, so binding it elsewhere voids the sovereignty guarantee. "+
			"Set ALLOW_NON_LOOPBACK=1 to override", host)
	}
	return nil
}

// loadKey resolves a 32-byte key from an inline hex value, a key file, or by
// generating one and persisting it at 0600. It reports whether it generated.
func loadKey(inlineVar, fileVar, defaultPath string) (key []byte, generated bool, err error) {
	if raw := strings.TrimSpace(os.Getenv(inlineVar)); raw != "" {
		key, err = hex.DecodeString(raw)
		if err != nil {
			return nil, false, fmt.Errorf("%s must be hex-encoded: %w", inlineVar, err)
		}
		if len(key) != 32 {
			return nil, false, fmt.Errorf("%s must decode to 32 bytes, got %d", inlineVar, len(key))
		}
		return key, false, nil
	}

	path := strings.TrimSpace(os.Getenv(fileVar))
	if path == "" {
		path = defaultPath
	}

	data, readErr := os.ReadFile(path)
	if readErr == nil {
		key, err = hex.DecodeString(strings.TrimSpace(string(data)))
		if err != nil {
			return nil, false, fmt.Errorf("key file %s is not hex: %w", path, err)
		}
		if len(key) != 32 {
			return nil, false, fmt.Errorf("key file %s must hold 32 bytes, got %d", path, len(key))
		}
		return key, false, nil
	}
	if !errors.Is(readErr, os.ErrNotExist) {
		return nil, false, fmt.Errorf("reading key file %s: %w", path, readErr)
	}

	key = make([]byte, 32)
	if _, err = rand.Read(key); err != nil {
		return nil, false, fmt.Errorf("generating key: %w", err)
	}
	if err = os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, false, fmt.Errorf("creating key directory: %w", err)
	}
	// O_EXCL: if another process created the file since the read above, fail
	// rather than overwrite a key that may already protect stored mappings.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, false, fmt.Errorf("creating key file %s: %w", path, err)
	}
	if _, err = f.WriteString(hex.EncodeToString(key) + "\n"); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(path)
		return nil, false, fmt.Errorf("writing key file %s: %w", path, err)
	}
	return key, true, nil
}

func env(name, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(name)); v != "" {
		return v
	}
	return fallback
}

func listEnv(name string) []string {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.ToUpper(strings.TrimSpace(p)); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// boolEnv rejects anything it does not recognise. A typo such as
// PRESIDIO_REQUIRED=ture must not silently read as false.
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

func floatEnv(name string, fallback float64) (float64, error) {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return fallback, nil
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil || v < 0 || v > 1 {
		return 0, fmt.Errorf("%s must be a float in [0,1], got %q", name, raw)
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
		return 0, fmt.Errorf("%s must be a positive Go duration (e.g. 24h), got %q", name, raw)
	}
	return d, nil
}
