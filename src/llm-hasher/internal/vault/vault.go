// Package vault is the only place on the workstation where a token can be
// turned back into the secret it replaced.
//
// C4 L2 container: "Local Encrypted Vault"; C4 L3 component: "Sovereign Cache
// Vault". SQLite for durability, AES-256-GCM for the plaintext column, a TTL so
// a mapping evaporates after the session that created it is long finished.
//
// # Why lookup is not session-scoped by default
//
// The same secret is tokenized on two different paths: the filesystem MCP
// server tokenizes a file it reads, and the gateway detokenizes the model's
// streamed answer. Those are separate processes with separate session ids. If
// reverse lookup were keyed by session, a token minted on the file path could
// never be reverted on the chat path, and the developer would read raw tokens
// on screen. Token derivation is already globally deterministic, so the map is
// global too; session_id is retained for audit and TTL refresh. Set
// SessionScoped for stricter isolation where that cross-path flow is not used.
package vault

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	_ "modernc.org/sqlite" // pure-Go driver: no cgo, so the image stays static
)

// maxCollisionAttempts bounds the re-derivation loop. Two distinct plaintexts
// colliding on a 32-byte HMAC-derived surrogate is already vanishingly
// unlikely; eight rounds is a guard against a pathological short-value case,
// not an expected code path.
const maxCollisionAttempts = 8

// ErrCollisionExhausted means a token could not be derived without clashing.
var ErrCollisionExhausted = errors.New("vault: exhausted collision attempts deriving a unique token")

// Deriver produces the surrogate for a value. Implemented by the tokenizer.
type Deriver interface {
	Derive(entityType, value string, attempt int) string
}

// Mapping is one stored token-to-plaintext binding.
type Mapping struct {
	Token      string
	EntityType string
	CreatedAt  time.Time
	ExpiresAt  time.Time
	Hits       int64
}

// Options configures a Vault.
type Options struct {
	// Path is the SQLite file. Its directory is created at 0700 if absent.
	Path string
	// Key is the 32-byte AES-256-GCM key for the plaintext column.
	Key []byte
	// TTL is how long a mapping survives after its last use.
	TTL time.Duration
	// Deriver mints surrogates.
	Deriver Deriver
	// SessionScoped confines reverse lookup to the minting session.
	SessionScoped bool
}

// Vault stores and resolves token mappings.
type Vault struct {
	db            *sql.DB
	aead          cipher.AEAD
	lookupKey     []byte
	ttl           time.Duration
	deriver       Deriver
	sessionScoped bool

	// generation increments on every insert so callers can cache derived
	// structures — the Aho-Corasick automaton — and rebuild only when the token
	// set actually changed.
	generation atomic.Uint64
}

// Open creates or opens the vault at opts.Path.
func Open(opts Options) (*Vault, error) {
	if len(opts.Key) != 32 {
		return nil, fmt.Errorf("vault: key must be 32 bytes, got %d", len(opts.Key))
	}
	if opts.Deriver == nil {
		return nil, errors.New("vault: a Deriver is required")
	}
	if opts.TTL <= 0 {
		return nil, errors.New("vault: TTL must be positive")
	}

	if dir := filepath.Dir(opts.Path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("vault: creating %s: %w", dir, err)
		}
	}

	block, err := aes.NewCipher(opts.Key)
	if err != nil {
		return nil, fmt.Errorf("vault: building cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("vault: building GCM: %w", err)
	}

	// WAL keeps the reader (detokenize) from blocking on the writer
	// (tokenize); busy_timeout absorbs the brief contention that remains.
	dsn := "file:" + opts.Path +
		"?_pragma=journal_mode(WAL)" +
		"&_pragma=busy_timeout(5000)" +
		"&_pragma=synchronous(NORMAL)" +
		"&_pragma=foreign_keys(1)"

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("vault: opening %s: %w", opts.Path, err)
	}
	// A small pool: WAL lets readers run beside the one writer SQLite allows,
	// and busy_timeout makes a second writer wait rather than fail.
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(4)

	v := &Vault{
		db:            db,
		aead:          aead,
		ttl:           opts.TTL,
		deriver:       opts.Deriver,
		sessionScoped: opts.SessionScoped,
	}
	// The forward-lookup index must not reveal plaintext, so it is an HMAC
	// under a subkey derived from — but not equal to — the encryption key.
	mac := hmac.New(sha256.New, opts.Key)
	_, _ = mac.Write([]byte("llm-hasher/lookup-subkey/v1"))
	v.lookupKey = mac.Sum(nil)

	if err := v.migrate(context.Background()); err != nil {
		_ = db.Close()
		return nil, err
	}
	// Restoring the file also restores its tokens, so consumers must not reuse
	// an automaton cached against a pre-restart generation of 0.
	v.generation.Store(uint64(time.Now().UnixNano()))
	return v, nil
}

const schema = `
CREATE TABLE IF NOT EXISTS mappings (
    token        TEXT    NOT NULL PRIMARY KEY,
    entity_type  TEXT    NOT NULL,
    lookup_hash  BLOB    NOT NULL,
    ciphertext   BLOB    NOT NULL,
    session_id   TEXT    NOT NULL,
    created_at   INTEGER NOT NULL,
    expires_at   INTEGER NOT NULL,
    last_used_at INTEGER NOT NULL,
    hits         INTEGER NOT NULL DEFAULT 0
) WITHOUT ROWID;

CREATE UNIQUE INDEX IF NOT EXISTS idx_mappings_lookup  ON mappings(lookup_hash);
CREATE INDEX        IF NOT EXISTS idx_mappings_expires ON mappings(expires_at);
CREATE INDEX        IF NOT EXISTS idx_mappings_session ON mappings(session_id);
`

func (v *Vault) migrate(ctx context.Context) error {
	if _, err := v.db.ExecContext(ctx, schema); err != nil {
		return fmt.Errorf("vault: applying schema: %w", err)
	}
	return nil
}

// Close releases the database handle.
func (v *Vault) Close() error { return v.db.Close() }

// Generation changes whenever the token set changes.
func (v *Vault) Generation() uint64 { return v.generation.Load() }

// Resolve returns the token for value, minting and storing one if this is the
// first time the value has been seen.
//
// Determinism is the contract: the same (entityType, value) always yields the
// same token, so the model can track an entity across a whole codebase.
func (v *Vault) Resolve(ctx context.Context, sessionID, entityType, value string) (string, error) {
	if value == "" {
		return "", errors.New("vault: refusing to tokenize an empty value")
	}
	now := time.Now()
	lookup := v.lookupHash(entityType, value)

	// Fast path: already known. Refresh the TTL so a value in active use does
	// not expire mid-session.
	//
	// The refresh is not best-effort. A row that has expired but not yet been
	// purged is still found here; if Purge deletes it between this SELECT and
	// the UPDATE, returning the token anyway would put a surrogate in the
	// document that no longer maps to anything, and the write-back would land
	// the surrogate on disk in place of the secret. So the UPDATE must hit the
	// row, or the value is minted afresh below.
	var token string
	err := v.db.QueryRowContext(ctx,
		`SELECT token FROM mappings WHERE lookup_hash = ?`, lookup).Scan(&token)
	switch {
	case err == nil:
		res, err := v.db.ExecContext(ctx,
			`UPDATE mappings SET expires_at = ?, last_used_at = ?, hits = hits + 1 WHERE token = ?`,
			now.Add(v.ttl).UnixMilli(), now.UnixMilli(), token)
		if err != nil {
			return "", fmt.Errorf("vault: refreshing mapping TTL: %w", err)
		}
		if n, err := res.RowsAffected(); err == nil && n == 1 {
			return token, nil
		}
		// Purged underneath us: fall through and mint it again.
	case !errors.Is(err, sql.ErrNoRows):
		return "", fmt.Errorf("vault: forward lookup: %w", err)
	}

	ciphertext, err := v.seal(value)
	if err != nil {
		return "", err
	}

	for attempt := 0; attempt < maxCollisionAttempts; attempt++ {
		candidate := v.deriver.Derive(entityType, value, attempt)
		if candidate == "" || candidate == value {
			// A surrogate identical to the input would leave the secret in the
			// document while claiming it had been replaced.
			continue
		}

		_, err := v.db.ExecContext(ctx,
			`INSERT INTO mappings
			   (token, entity_type, lookup_hash, ciphertext, session_id, created_at, expires_at, last_used_at, hits)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1)`,
			candidate, entityType, lookup, ciphertext, sessionID,
			now.UnixMilli(), now.Add(v.ttl).UnixMilli(), now.UnixMilli())
		if err == nil {
			v.generation.Add(1)
			return candidate, nil
		}

		// Either another goroutine inserted the same value between our SELECT
		// and INSERT (lookup_hash conflict — re-read and use theirs), or a
		// different value derived the same token (token conflict — re-derive).
		var existing string
		if lookupErr := v.db.QueryRowContext(ctx,
			`SELECT token FROM mappings WHERE lookup_hash = ?`, lookup).Scan(&existing); lookupErr == nil {
			return existing, nil
		}

		var clash int
		if clashErr := v.db.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM mappings WHERE token = ?`, candidate).Scan(&clash); clashErr == nil && clash > 0 {
			continue // genuine surrogate collision: try the next derivation
		}
		return "", fmt.Errorf("vault: storing mapping: %w", err)
	}
	return "", ErrCollisionExhausted
}

// Reverse returns the plaintext behind a token.
//
// A miss is not an error: the model routinely emits strings that look like
// tokens but were never minted here — hallucinated identifiers, or text that
// merely resembles the surrogate format. Those must pass through untouched.
func (v *Vault) Reverse(ctx context.Context, sessionID, token string) (string, bool, error) {
	query := `SELECT ciphertext FROM mappings WHERE token = ? AND expires_at > ?`
	args := []any{token, time.Now().UnixMilli()}
	if v.sessionScoped {
		query += ` AND session_id = ?`
		args = append(args, sessionID)
	}

	var ciphertext []byte
	err := v.db.QueryRowContext(ctx, query, args...).Scan(&ciphertext)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("vault: reverse lookup: %w", err)
	}

	plaintext, err := v.open(ciphertext)
	if err != nil {
		return "", false, err
	}
	// Reverting a token is a use, and MAPPING_TTL runs from last use. Without
	// this, a value tokenized once and then only ever detokenized — read at the
	// start of a long session, echoed back on every turn — expired 24h after
	// the read however busy the session was. Best-effort: a failed refresh
	// shortens a lifetime but cannot produce a wrong answer.
	now := time.Now()
	_, _ = v.db.ExecContext(ctx,
		`UPDATE mappings SET expires_at = MAX(expires_at, ?), last_used_at = ?, hits = hits + 1 WHERE token = ?`,
		now.Add(v.ttl).UnixMilli(), now.UnixMilli(), token)
	return plaintext, true, nil
}

// IsToken reports whether a value is already a live surrogate.
//
// Tokenizing a surrogate again would nest one inside another, and a single
// detokenization pass peels off only the outer layer — leaving a surrogate on
// disk or on screen. That happens for real whenever a developer pastes an
// earlier tokenized response back into a prompt.
func (v *Vault) IsToken(ctx context.Context, token string) (bool, error) {
	var count int
	err := v.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM mappings WHERE token = ? AND expires_at > ?`,
		token, time.Now().UnixMilli()).Scan(&count)
	if err != nil {
		return false, fmt.Errorf("vault: checking for an existing token: %w", err)
	}
	return count > 0, nil
}

// Tokens lists every live token, which is what the detokenizer builds its
// automaton from.
func (v *Vault) Tokens(ctx context.Context, sessionID string) ([]string, error) {
	query := `SELECT token FROM mappings WHERE expires_at > ?`
	args := []any{time.Now().UnixMilli()}
	if v.sessionScoped {
		query += ` AND session_id = ?`
		args = append(args, sessionID)
	}

	rows, err := v.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("vault: listing tokens: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var tokens []string
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			return nil, fmt.Errorf("vault: scanning token: %w", err)
		}
		tokens = append(tokens, t)
	}
	return tokens, rows.Err()
}

// Purge deletes expired mappings and returns how many went. This is the TTL
// actually taking effect: until it runs, an expired row is merely invisible.
func (v *Vault) Purge(ctx context.Context) (int64, error) {
	res, err := v.db.ExecContext(ctx, `DELETE FROM mappings WHERE expires_at <= ?`, time.Now().UnixMilli())
	if err != nil {
		return 0, fmt.Errorf("vault: purging: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, nil
	}
	if n > 0 {
		v.generation.Add(1)
	}
	return n, nil
}

// Stats summarises the vault without exposing any plaintext.
type Stats struct {
	Live    int64            `json:"live_mappings"`
	Expired int64            `json:"expired_mappings"`
	ByType  map[string]int64 `json:"by_entity_type"`
}

// Stats reports counts by entity type.
func (v *Vault) Stats(ctx context.Context) (Stats, error) {
	now := time.Now().UnixMilli()
	s := Stats{ByType: map[string]int64{}}

	if err := v.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM mappings WHERE expires_at > ?`, now).Scan(&s.Live); err != nil {
		return s, fmt.Errorf("vault: counting live mappings: %w", err)
	}
	if err := v.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM mappings WHERE expires_at <= ?`, now).Scan(&s.Expired); err != nil {
		return s, fmt.Errorf("vault: counting expired mappings: %w", err)
	}

	rows, err := v.db.QueryContext(ctx,
		`SELECT entity_type, COUNT(*) FROM mappings WHERE expires_at > ? GROUP BY entity_type`, now)
	if err != nil {
		return s, fmt.Errorf("vault: grouping by entity type: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var t string
		var n int64
		if err := rows.Scan(&t, &n); err != nil {
			return s, err
		}
		s.ByType[t] = n
	}
	return s, rows.Err()
}

// lookupHash is the deterministic, non-reversible forward-lookup index.
func (v *Vault) lookupHash(entityType, value string) []byte {
	mac := hmac.New(sha256.New, v.lookupKey)
	_, _ = mac.Write([]byte(entityType))
	_, _ = mac.Write([]byte{0})
	_, _ = mac.Write([]byte(value))
	return mac.Sum(nil)
}

// seal encrypts plaintext with a fresh nonce, stored as nonce||ciphertext.
func (v *Vault) seal(plaintext string) ([]byte, error) {
	nonce := make([]byte, v.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("vault: generating nonce: %w", err)
	}
	return v.aead.Seal(nonce, nonce, []byte(plaintext), nil), nil
}

// open reverses seal. A failure here means the row was tampered with or the
// key changed; either way the caller must not fall back to anything.
func (v *Vault) open(sealed []byte) (string, error) {
	ns := v.aead.NonceSize()
	if len(sealed) < ns {
		return "", errors.New("vault: stored record is truncated")
	}
	plaintext, err := v.aead.Open(nil, sealed[:ns], sealed[ns:], nil)
	if err != nil {
		return "", fmt.Errorf("vault: decrypting record (wrong key, or the vault was tampered with): %w", err)
	}
	return string(plaintext), nil
}
