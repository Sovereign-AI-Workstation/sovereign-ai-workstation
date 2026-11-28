package tokenizer

import (
	"fmt"
	"net"
	"strings"
	"testing"
	"unicode"
)

func newTestTokenizer(t *testing.T, style Style) *Tokenizer {
	t.Helper()
	tok, err := New([]byte("0123456789abcdef0123456789abcdef"), style)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return tok
}

func TestRejectsShortSecret(t *testing.T) {
	if _, err := New([]byte("too short"), StylePreserving); err == nil {
		t.Fatal("expected an error for a secret under 32 bytes")
	}
}

// Determinism is the property that lets the model reason about relationships:
// the same host named twice must carry the same surrogate both times.
func TestDeterministic(t *testing.T) {
	tok := newTestTokenizer(t, StylePreserving)
	a := tok.Derive("INTERNAL_HOSTNAME", "db-prod-01.sovereign.local", 0)
	b := tok.Derive("INTERNAL_HOSTNAME", "db-prod-01.sovereign.local", 0)
	if a != b {
		t.Errorf("not deterministic: %q vs %q", a, b)
	}
}

func TestDistinctValuesDistinctTokens(t *testing.T) {
	tok := newTestTokenizer(t, StylePreserving)
	a := tok.Derive("INTERNAL_HOSTNAME", "db-prod-01.sovereign.local", 0)
	b := tok.Derive("INTERNAL_HOSTNAME", "db-prod-02.sovereign.local", 0)
	if a == b {
		t.Errorf("distinct hosts collided on %q", a)
	}
}

// The same string seen as two entity types must not share a surrogate, or
// detokenizing in one context would resolve a value from the other.
func TestEntityTypeIsMixedIn(t *testing.T) {
	tok := newTestTokenizer(t, StylePreserving)
	a := tok.Derive("GENERIC_SECRET", "hunter2hunter2", 0)
	b := tok.Derive("AWS_SECRET_ACCESS_KEY", "hunter2hunter2", 0)
	if a == b {
		t.Errorf("entity type not mixed into derivation: both gave %q", a)
	}
}

func TestAttemptChangesToken(t *testing.T) {
	tok := newTestTokenizer(t, StylePreserving)
	a := tok.Derive("EMAIL_ADDRESS", "alice@example.com", 0)
	b := tok.Derive("EMAIL_ADDRESS", "alice@example.com", 1)
	if a == b {
		t.Error("collision retry produced the same token, so the vault could never break a tie")
	}
}

// Structure survives so the model keeps its syntactic footing; content does not.
func TestFormatPreservation(t *testing.T) {
	tok := newTestTokenizer(t, StylePreserving)

	cases := []struct {
		name  string
		typ   string
		value string
	}{
		{"hostname", "INTERNAL_HOSTNAME", "Server-DB-Prod-01"},
		{"email", "EMAIL_ADDRESS", "alice.smith@example.com"},
		{"aws key", "AWS_ACCESS_KEY_ID", "AKIAIOSFODNN7EXAMPLE"},
		{"path-ish", "HOME_DIRECTORY", "valdemar"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := tok.Derive(tc.typ, tc.value, 0)
			if got == tc.value {
				t.Fatalf("token equals the plaintext: %q", got)
			}
			if len(got) != len(tc.value) {
				t.Errorf("length changed: %q (%d) -> %q (%d)", tc.value, len(tc.value), got, len(got))
			}
			for i := 0; i < len(tc.value); i++ {
				if class(tc.value[i]) != class(got[i]) {
					t.Errorf("character class changed at %d: %q -> %q (%q -> %q)",
						i, tc.value[i], got[i], tc.value, got)
				}
			}
		})
	}
}

// A surrogate address must never route anywhere, so it is pinned to the
// RFC 2544 benchmarking block 198.18.0.0/15.
func TestIPv4TokenIsReserved(t *testing.T) {
	tok := newTestTokenizer(t, StylePreserving)
	got := tok.Derive("IP_ADDRESS", "192.168.1.42", 0)
	ip := net.ParseIP(got)
	_, block, _ := net.ParseCIDR("198.18.0.0/15")
	if ip == nil || !block.Contains(ip) {
		t.Fatalf("IP token %q is not in 198.18.0.0/15", got)
	}
	if got == "192.168.1.42" {
		t.Error("IP token equals the plaintext")
	}
}

// The surrogate space must be large enough that a log file full of addresses
// does not exhaust the vault's eight collision retries. The old /24 gave 253
// values, so 400 addresses produced at most 253 distinct surrogates.
func TestIPv4TokenSpaceIsLarge(t *testing.T) {
	tok := newTestTokenizer(t, StylePreserving)
	seen := map[string]bool{}
	const n = 2000
	for i := 0; i < n; i++ {
		got := tok.Derive("IP_ADDRESS", fmt.Sprintf("10.%d.%d.%d", i/65536, (i/256)%256, i%256), 0)
		parts := strings.Split(got, ".")
		if len(parts) != 4 || parts[3] == "0" || parts[3] == "255" {
			t.Fatalf("surrogate %q is not a usable host address", got)
		}
		seen[got] = true
	}
	// 2000 draws from 130,048 values: expect ~15 collisions, never hundreds.
	if len(seen) < n-60 {
		t.Errorf("only %d distinct surrogates for %d addresses", len(seen), n)
	}
}

func TestMACTokenStaysHex(t *testing.T) {
	tok := newTestTokenizer(t, StylePreserving)
	const mac = "3C:7C:3F:1A:2B:9e"
	got := tok.Derive("MAC_ADDRESS", mac, 0)
	if got == mac || len(got) != len(mac) {
		t.Fatalf("bad MAC surrogate %q", got)
	}
	if _, err := net.ParseMAC(got); err != nil {
		t.Errorf("MAC surrogate %q does not parse: %v", got, err)
	}
}

// A card surrogate that fails its own checksum would be rejected by whatever
// consumes the document before the model ever sees it.
func TestCreditCardTokenIsLuhnValid(t *testing.T) {
	tok := newTestTokenizer(t, StylePreserving)
	const card = "4111 1111 1111 1111"
	got := tok.Derive("CREDIT_CARD", card, 0)

	if got == card {
		t.Fatal("card token equals the plaintext")
	}
	if len(got) != len(card) {
		t.Errorf("length changed: %q -> %q", card, got)
	}
	if !luhnOK(got) {
		t.Errorf("card token %q fails the Luhn checksum", got)
	}
	// Separators must survive, or the value stops looking like a card number.
	for i := range card {
		if card[i] == ' ' && got[i] != ' ' {
			t.Errorf("separator at %d lost: %q", i, got)
		}
	}
}

func TestMarkedStyle(t *testing.T) {
	tok := newTestTokenizer(t, StyleMarked)
	got := tok.Derive("EMAIL_ADDRESS", "alice@example.com", 0)
	if !strings.HasPrefix(got, "<EMAIL_ADDRESS_") || !strings.HasSuffix(got, ">") {
		t.Errorf("marked token has the wrong shape: %q", got)
	}
}

// Long values must not produce a visibly periodic surrogate — a private key
// block runs to kilobytes, well past one hash block.
func TestLongValueIsNotPeriodic(t *testing.T) {
	tok := newTestTokenizer(t, StylePreserving)
	value := strings.Repeat("a", 256)
	got := tok.Derive("PRIVATE_KEY_BLOCK", value, 0)
	if len(got) != len(value) {
		t.Fatalf("length changed: %d -> %d", len(value), len(got))
	}
	if got[:32] == got[32:64] {
		t.Error("keystream repeats every 32 bytes")
	}
}

// Non-ASCII letters used to pass through, so "Ærø Ångström" kept its initials
// and every diacritic, and a name written only in Cyrillic came back unchanged
// and could not be tokenized at all.
func TestNonASCIILettersAreReplaced(t *testing.T) {
	tok := newTestTokenizer(t, StylePreserving)
	for _, value := range []string{"Ærø Ångström", "Søren Ødegård", "Иван Петров", "李小龍", "José"} {
		got := tok.Derive("PERSON", value, 0)
		if got == value {
			t.Errorf("%q: token equals the plaintext", value)
		}
		for _, r := range got {
			if r > unicode.MaxASCII {
				t.Errorf("%q: non-ASCII rune %q survived in %q", value, r, got)
			}
		}
		// Case and word structure survive.
		if strings.Count(got, " ") != strings.Count(value, " ") {
			t.Errorf("%q: word structure lost in %q", value, got)
		}
	}
	if got := tok.Derive("PERSON", "Ærø", 0); got[0] < 'A' || got[0] > 'Z' {
		t.Errorf("upper-case initial not kept upper-case: %q", got)
	}
}

// A value with nothing to preserve would otherwise produce a "token" equal to
// the plaintext, which the vault refuses eight times and then fails the request.
func TestAllSeparatorValueGetsMarkedToken(t *testing.T) {
	tok := newTestTokenizer(t, StylePreserving)
	got := tok.Derive("GENERIC_SECRET", "!#$%&*()@", 0)
	if got == "!#$%&*()@" || !strings.HasPrefix(got, "<GENERIC_SECRET_") {
		t.Errorf("expected a marked fallback token, got %q", got)
	}
	if again := tok.Derive("GENERIC_SECRET", "!#$%&*()@", 1); again == got {
		t.Error("the fallback token ignores the attempt counter, so collisions cannot be retried")
	}
}

func class(b byte) int {
	switch {
	case b >= 'a' && b <= 'z':
		return 1
	case b >= 'A' && b <= 'Z':
		return 2
	case b >= '0' && b <= '9':
		return 3
	default:
		return 4
	}
}

func luhnOK(s string) bool {
	sum, double := 0, false
	for i := len(s) - 1; i >= 0; i-- {
		c := s[i]
		if c < '0' || c > '9' {
			continue
		}
		d := int(c - '0')
		if double {
			if d *= 2; d > 9 {
				d -= 9
			}
		}
		sum += d
		double = !double
	}
	return sum%10 == 0
}
