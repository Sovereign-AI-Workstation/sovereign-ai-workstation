package vault

import (
	"context"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// fixedDeriver makes collisions reproducible: every value maps to the same
// surrogate on attempt 0, which is the case the retry loop exists for.
type fixedDeriver struct{ token string }

func (f fixedDeriver) Derive(_, _ string, attempt int) string {
	if attempt == 0 {
		return f.token
	}
	return fmt.Sprintf("%s-%d", f.token, attempt)
}

type hashDeriver struct{}

func (hashDeriver) Derive(entityType, value string, attempt int) string {
	return fmt.Sprintf("TOK_%s_%x_%d", entityType, len(value), attempt)
}

func newVault(t *testing.T, d Deriver, ttl time.Duration) *Vault {
	t.Helper()
	key, _ := hex.DecodeString("00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff")
	v, err := Open(Options{
		Path:    filepath.Join(t.TempDir(), "vault.db"),
		Key:     key,
		TTL:     ttl,
		Deriver: d,
	})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = v.Close() })
	return v
}

func TestRoundTrip(t *testing.T) {
	v := newVault(t, hashDeriver{}, time.Hour)
	ctx := context.Background()

	token, err := v.Resolve(ctx, "s1", "EMAIL_ADDRESS", "alice@example.com")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if token == "alice@example.com" {
		t.Fatal("token equals the plaintext")
	}

	got, ok, err := v.Reverse(ctx, "s1", token)
	if err != nil {
		t.Fatalf("Reverse: %v", err)
	}
	if !ok {
		t.Fatal("token did not resolve")
	}
	if got != "alice@example.com" {
		t.Errorf("Reverse = %q, want %q", got, "alice@example.com")
	}
}

func TestResolveIsStable(t *testing.T) {
	v := newVault(t, hashDeriver{}, time.Hour)
	ctx := context.Background()

	first, err := v.Resolve(ctx, "s1", "EMAIL_ADDRESS", "alice@example.com")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	second, err := v.Resolve(ctx, "s1", "EMAIL_ADDRESS", "alice@example.com")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if first != second {
		t.Errorf("same value produced two tokens: %q and %q", first, second)
	}
}

// Two distinct values sharing a token would make detokenization write the
// wrong secret back to disk. The retry loop must break the tie.
func TestCollisionIsBroken(t *testing.T) {
	v := newVault(t, fixedDeriver{token: "SAME"}, time.Hour)
	ctx := context.Background()

	a, err := v.Resolve(ctx, "s1", "SECRET", "value-one")
	if err != nil {
		t.Fatalf("Resolve(one): %v", err)
	}
	b, err := v.Resolve(ctx, "s1", "SECRET", "value-two")
	if err != nil {
		t.Fatalf("Resolve(two): %v", err)
	}
	if a == b {
		t.Fatalf("collision not broken: both values map to %q", a)
	}

	got, ok, err := v.Reverse(ctx, "s1", a)
	if err != nil || !ok || got != "value-one" {
		t.Errorf("Reverse(%q) = %q, %v, %v; want \"value-one\"", a, got, ok, err)
	}
	got, ok, err = v.Reverse(ctx, "s1", b)
	if err != nil || !ok || got != "value-two" {
		t.Errorf("Reverse(%q) = %q, %v, %v; want \"value-two\"", b, got, ok, err)
	}
}

// A token the model invented must not resolve to anything. Rewriting it would
// be a fabrication.
func TestUnknownTokenMisses(t *testing.T) {
	v := newVault(t, hashDeriver{}, time.Hour)
	got, ok, err := v.Reverse(context.Background(), "s1", "TOK_NEVER_MINTED")
	if err != nil {
		t.Fatalf("Reverse: %v", err)
	}
	if ok {
		t.Errorf("unknown token resolved to %q", got)
	}
}

// Cross-path resolution is the reason lookup is not session-scoped by default:
// the MCP server mints a token on the file path, the gateway reverts it on the
// chat path, and those are different processes with different session ids.
func TestReverseAcrossSessions(t *testing.T) {
	v := newVault(t, hashDeriver{}, time.Hour)
	ctx := context.Background()

	token, err := v.Resolve(ctx, "mcp-server-session", "EMAIL_ADDRESS", "alice@example.com")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	got, ok, err := v.Reverse(ctx, "gateway-session", token)
	if err != nil {
		t.Fatalf("Reverse: %v", err)
	}
	if !ok || got != "alice@example.com" {
		t.Errorf("cross-session reverse failed: %q, %v", got, ok)
	}
}

func TestSessionScopedIsolation(t *testing.T) {
	key, _ := hex.DecodeString("00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff")
	v, err := Open(Options{
		Path:          filepath.Join(t.TempDir(), "vault.db"),
		Key:           key,
		TTL:           time.Hour,
		Deriver:       hashDeriver{},
		SessionScoped: true,
	})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = v.Close() }()

	ctx := context.Background()
	token, err := v.Resolve(ctx, "s1", "EMAIL_ADDRESS", "alice@example.com")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if _, ok, _ := v.Reverse(ctx, "s2", token); ok {
		t.Error("session-scoped vault resolved a token from another session")
	}
	if _, ok, _ := v.Reverse(ctx, "s1", token); !ok {
		t.Error("session-scoped vault failed to resolve its own token")
	}
}

// The TTL is what makes the exposure window finite. An expired mapping must
// stop resolving even before the purge sweep deletes it.
func TestExpiredMappingStopsResolving(t *testing.T) {
	v := newVault(t, hashDeriver{}, 40*time.Millisecond)
	ctx := context.Background()

	token, err := v.Resolve(ctx, "s1", "EMAIL_ADDRESS", "alice@example.com")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	time.Sleep(120 * time.Millisecond)

	if _, ok, _ := v.Reverse(ctx, "s1", token); ok {
		t.Error("expired mapping still resolves")
	}

	n, err := v.Purge(ctx)
	if err != nil {
		t.Fatalf("Purge: %v", err)
	}
	if n != 1 {
		t.Errorf("Purge removed %d rows, want 1", n)
	}
}

// A value still in active use must not expire underneath the session using it.
func TestResolveRefreshesTTL(t *testing.T) {
	v := newVault(t, hashDeriver{}, 200*time.Millisecond)
	ctx := context.Background()

	token, err := v.Resolve(ctx, "s1", "EMAIL_ADDRESS", "alice@example.com")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	for i := 0; i < 3; i++ {
		time.Sleep(80 * time.Millisecond)
		if _, err := v.Resolve(ctx, "s1", "EMAIL_ADDRESS", "alice@example.com"); err != nil {
			t.Fatalf("Resolve refresh: %v", err)
		}
	}
	if _, ok, _ := v.Reverse(ctx, "s1", token); !ok {
		t.Error("mapping expired despite continued use")
	}
}

// MAPPING_TTL runs from last use, and reverting a token is a use: a value read
// once and then only echoed back must not expire under an active session.
func TestReverseRefreshesTTL(t *testing.T) {
	v := newVault(t, hashDeriver{}, 200*time.Millisecond)
	ctx := context.Background()

	token, err := v.Resolve(ctx, "s1", "EMAIL_ADDRESS", "alice@example.com")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	for i := 0; i < 4; i++ {
		time.Sleep(80 * time.Millisecond)
		if _, ok, err := v.Reverse(ctx, "s1", token); err != nil || !ok {
			t.Fatalf("Reverse after %d rounds: ok=%v err=%v", i+1, ok, err)
		}
	}
}

// An expired row that Purge has not yet deleted is found by the forward
// lookup. If the purge wins the race, the value must be minted again rather
// than a dangling token returned.
func TestResolveAfterPurgeRemints(t *testing.T) {
	v := newVault(t, hashDeriver{}, 40*time.Millisecond)
	ctx := context.Background()

	if _, err := v.Resolve(ctx, "s1", "EMAIL_ADDRESS", "alice@example.com"); err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	time.Sleep(80 * time.Millisecond)
	if _, err := v.Purge(ctx); err != nil {
		t.Fatalf("Purge: %v", err)
	}
	token, err := v.Resolve(ctx, "s1", "EMAIL_ADDRESS", "alice@example.com")
	if err != nil {
		t.Fatalf("Resolve after purge: %v", err)
	}
	if got, ok, err := v.Reverse(ctx, "s1", token); err != nil || !ok || got != "alice@example.com" {
		t.Errorf("token minted after purge does not resolve: %q %v %v", got, ok, err)
	}
}

func TestGenerationChangesOnInsert(t *testing.T) {
	v := newVault(t, hashDeriver{}, time.Hour)
	ctx := context.Background()

	before := v.Generation()
	if _, err := v.Resolve(ctx, "s1", "EMAIL_ADDRESS", "alice@example.com"); err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if v.Generation() == before {
		t.Error("generation did not change after an insert, so a cached automaton would go stale")
	}

	mid := v.Generation()
	if _, err := v.Resolve(ctx, "s1", "EMAIL_ADDRESS", "alice@example.com"); err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if v.Generation() != mid {
		t.Error("generation changed on a lookup that inserted nothing")
	}
}

func TestTokensListsLiveOnly(t *testing.T) {
	v := newVault(t, hashDeriver{}, time.Hour)
	ctx := context.Background()

	for _, value := range []string{"a@x.com", "bb@x.com", "ccc@x.com"} {
		if _, err := v.Resolve(ctx, "s1", "EMAIL_ADDRESS", value); err != nil {
			t.Fatalf("Resolve: %v", err)
		}
	}
	tokens, err := v.Tokens(ctx, "s1")
	if err != nil {
		t.Fatalf("Tokens: %v", err)
	}
	if len(tokens) != 3 {
		t.Errorf("Tokens returned %d, want 3", len(tokens))
	}
}

func TestStats(t *testing.T) {
	v := newVault(t, hashDeriver{}, time.Hour)
	ctx := context.Background()

	if _, err := v.Resolve(ctx, "s1", "EMAIL_ADDRESS", "a@x.com"); err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if _, err := v.Resolve(ctx, "s1", "IP_ADDRESS", "10.0.0.1"); err != nil {
		t.Fatalf("Resolve: %v", err)
	}

	stats, err := v.Stats(ctx)
	if err != nil {
		t.Fatalf("Stats: %v", err)
	}
	if stats.Live != 2 {
		t.Errorf("Live = %d, want 2", stats.Live)
	}
	if stats.ByType["EMAIL_ADDRESS"] != 1 || stats.ByType["IP_ADDRESS"] != 1 {
		t.Errorf("ByType = %+v", stats.ByType)
	}
}

func TestRejectsEmptyValue(t *testing.T) {
	v := newVault(t, hashDeriver{}, time.Hour)
	if _, err := v.Resolve(context.Background(), "s1", "EMAIL_ADDRESS", ""); err == nil {
		t.Error("expected an error tokenizing an empty value")
	}
}

func TestRejectsWrongKeyLength(t *testing.T) {
	_, err := Open(Options{
		Path:    filepath.Join(t.TempDir(), "vault.db"),
		Key:     []byte("short"),
		TTL:     time.Hour,
		Deriver: hashDeriver{},
	})
	if err == nil {
		t.Error("expected an error for a key that is not 32 bytes")
	}
}

// The MCP server and the gateway hit the vault at once; a value seen for the
// first time by several goroutines must still yield exactly one token.
func TestConcurrentResolveIsConsistent(t *testing.T) {
	v := newVault(t, hashDeriver{}, time.Hour)
	ctx := context.Background()

	const workers = 16
	tokens := make([]string, workers)
	errs := make([]error, workers)

	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			tokens[i], errs[i] = v.Resolve(ctx, "s1", "EMAIL_ADDRESS", "race@example.com")
		}(i)
	}
	close(start)
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("worker %d: %v", i, err)
		}
	}
	for i := 1; i < workers; i++ {
		if tokens[i] != tokens[0] {
			t.Fatalf("workers disagreed: %q vs %q", tokens[0], tokens[i])
		}
	}
}

// The mapping must survive a restart, and must survive it encrypted.
func TestPersistenceAcrossReopen(t *testing.T) {
	key, _ := hex.DecodeString("00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff")
	path := filepath.Join(t.TempDir(), "vault.db")
	ctx := context.Background()

	v1, err := Open(Options{Path: path, Key: key, TTL: time.Hour, Deriver: hashDeriver{}})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	token, err := v1.Resolve(ctx, "s1", "EMAIL_ADDRESS", "alice@example.com")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if err := v1.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	v2, err := Open(Options{Path: path, Key: key, TTL: time.Hour, Deriver: hashDeriver{}})
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer func() { _ = v2.Close() }()

	got, ok, err := v2.Reverse(ctx, "s1", token)
	if err != nil || !ok || got != "alice@example.com" {
		t.Errorf("after reopen Reverse = %q, %v, %v", got, ok, err)
	}
}

// Someone who copies the vault file but not the key must get nothing.
func TestWrongKeyCannotDecrypt(t *testing.T) {
	keyA, _ := hex.DecodeString("00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff")
	keyB, _ := hex.DecodeString("ffeeddccbbaa99887766554433221100ffeeddccbbaa99887766554433221100")
	path := filepath.Join(t.TempDir(), "vault.db")
	ctx := context.Background()

	v1, err := Open(Options{Path: path, Key: keyA, TTL: time.Hour, Deriver: hashDeriver{}})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	token, err := v1.Resolve(ctx, "s1", "EMAIL_ADDRESS", "alice@example.com")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	_ = v1.Close()

	v2, err := Open(Options{Path: path, Key: keyB, TTL: time.Hour, Deriver: hashDeriver{}})
	if err != nil {
		t.Fatalf("reopen with the wrong key should still open the file: %v", err)
	}
	defer func() { _ = v2.Close() }()

	if _, _, err := v2.Reverse(ctx, "s1", token); err == nil {
		t.Error("a vault opened with the wrong key decrypted a record")
	}
}
