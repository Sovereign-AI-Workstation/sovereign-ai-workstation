// Package tokenizer derives the surrogate that replaces a sensitive value.
//
// C4 L3 component: "FPE Cryptographic Tokenizer".
//
// # What this is, and what it is not
//
// The C4 model calls this Format-Preserving Encryption. It is more precise to
// call it *keyed deterministic format-preserving pseudonymization*, and the
// distinction matters for the threat model:
//
//   - Reversal is by vault lookup, not by decryption. The token carries no
//     recoverable copy of the plaintext, so an attacker who obtains a
//     transcript of tokenized prompts — including one held by the cloud
//     provider — cannot invert it with any key. Compromising the vault file
//     and its AES key is the only path back, and that file never leaves the
//     host.
//   - Determinism is a deliberate leak. The same value always maps to the same
//     token, which is what lets the frontier model reason about relationships
//     ("this host talks to that host") without seeing either name. The cost is
//     that equality is observable across a session. That trade is the entire
//     point of consistent pseudonymization; it is not an accident.
//
// A true FF1/FF3-1 construction would add invertibility-without-a-vault, which
// this design explicitly does not want.
//
// # Format preservation
//
// Structure survives, content does not. Each letter or digit is replaced by
// one of the same class — upper stays upper, lower stays lower, digit stays
// digit — and every separator is passed through untouched. So:
//
//	Server-DB-Prod-01   ->  Kfjxpq-WN-Zbxr-73
//	alice@example.com   ->  qmrxc@kzbtwjp.dvo
//	Søren Ødegård       ->  Uwkho Qjhiqrc
//
// Letters and digits outside ASCII are replaced too, by an ASCII letter or
// digit of the same case: an "Ø" or "å" left in place would carry most of the
// identity of a Nordic name, and a value written entirely in Cyrillic or CJK
// would otherwise come back unchanged and could not be tokenized at all.
//
// The model still sees a hostname-shaped hostname and an email-shaped email,
// keeps its syntactic and grammatical footing, and never sees a real value.
package tokenizer

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"strings"
	"unicode"
)

// Style selects the surrogate shape.
type Style string

const (
	// StylePreserving mirrors the character classes of the original.
	StylePreserving Style = "preserving"
	// StyleMarked emits an unmistakable <TYPE_hash> surrogate. Structure is
	// lost, but nothing downstream can mistake a token for real data — useful
	// when auditing what actually left the machine.
	StyleMarked Style = "marked"
)

// Tokenizer derives surrogates from a keyed hash.
type Tokenizer struct {
	secret []byte
	style  Style
}

// New returns a Tokenizer keyed by secret. The secret must be at least 32
// bytes; it defines the token namespace, so rotating it invalidates every
// mapping already in the vault.
func New(secret []byte, style Style) (*Tokenizer, error) {
	if len(secret) < 32 {
		return nil, fmt.Errorf("tokenizer: secret must be at least 32 bytes, got %d", len(secret))
	}
	if style != StylePreserving && style != StyleMarked {
		return nil, fmt.Errorf("tokenizer: unknown style %q", style)
	}
	return &Tokenizer{secret: secret, style: style}, nil
}

// Derive produces the surrogate for value under entityType.
//
// attempt disambiguates collisions: the vault calls Derive again with an
// incremented attempt when the returned token is already bound to a different
// plaintext. Two distinct values must never share a token, or detokenization
// silently writes the wrong secret back to disk.
func (t *Tokenizer) Derive(entityType, value string, attempt int) string {
	digest := t.digest(entityType, value, attempt)
	if t.style == StyleMarked {
		return markedToken(entityType, digest)
	}
	if tok, ok := preserveFormat(value, digest, entityType); ok {
		return tok
	}
	// Nothing in the value had a class to preserve — a password made only of
	// punctuation, say. A "preserved" token would equal the plaintext, which
	// the vault rightly refuses, so the value gets a marked token instead.
	return markedToken(entityType, digest)
}

func markedToken(entityType string, digest []byte) string {
	return fmt.Sprintf("<%s_%s>", sanitizeType(entityType), hex.EncodeToString(digest[:4]))
}

// digest is the keyed derivation. Entity type is mixed in so the same string
// seen as two different entity types yields two different tokens.
func (t *Tokenizer) digest(entityType, value string, attempt int) []byte {
	mac := hmac.New(sha256.New, t.secret)
	_, _ = mac.Write([]byte(entityType))
	_, _ = mac.Write([]byte{0})
	_, _ = mac.Write([]byte(value))
	_, _ = mac.Write([]byte{0})
	var buf [4]byte
	binary.BigEndian.PutUint32(buf[:], uint32(attempt))
	_, _ = mac.Write(buf[:])
	return mac.Sum(nil)
}

const (
	lowerAlphabet = "abcdefghijklmnopqrstuvwxyz"
	upperAlphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	digitAlphabet = "0123456789"
)

// preserveFormat rewrites value character by character from a keystream
// expanded out of digest. It reports false when no character was rewritten,
// because the "token" would then be the plaintext itself.
//
// Some entity types get a dedicated shape because a class-preserving rewrite
// would produce something structurally invalid — an IPv4 octet above 255, a
// MAC address with a "q" in it, or a card number that fails its own checksum —
// and downstream tooling would reject the token before the model ever saw it.
func preserveFormat(value string, digest []byte, entityType string) (string, bool) {
	switch entityType {
	case "IP_ADDRESS":
		if tok, ok := ipv4Token(value, digest); ok {
			return tok, true
		}
	case "CREDIT_CARD":
		if tok, ok := cardToken(value, digest); ok {
			return tok, true
		}
	case "MAC_ADDRESS":
		if tok, ok := hexToken(value, digest); ok {
			return tok, true
		}
	}

	ks := newKeystream(digest)
	var b strings.Builder
	b.Grow(len(value))
	rewritten := 0
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z':
			b.WriteByte(lowerAlphabet[ks.next()%26])
		case r >= 'A' && r <= 'Z':
			b.WriteByte(upperAlphabet[ks.next()%26])
		case r >= '0' && r <= '9':
			b.WriteByte(digitAlphabet[ks.next()%10])
		case unicode.IsUpper(r) || unicode.IsTitle(r):
			b.WriteByte(upperAlphabet[ks.next()%26])
		case unicode.IsLetter(r):
			// Lower-case and caseless scripts (CJK, Arabic, Hebrew) map to
			// lower-case ASCII. Only the class survives, never the rune.
			b.WriteByte(lowerAlphabet[ks.next()%26])
		case unicode.IsDigit(r):
			b.WriteByte(digitAlphabet[ks.next()%10])
		case unicode.IsMark(r):
			// A combining accent belongs to the letter before it, which has
			// already been replaced. Keeping it would leave "é" as "q\u0301".
			continue
		default:
			// Separators and punctuation pass through: they carry the
			// structure the model needs and rarely carry identity.
			b.WriteRune(r)
			continue
		}
		rewritten++
	}
	if rewritten == 0 {
		return "", false
	}
	return b.String(), true
}

// ipv4Token emits an address inside 198.18.0.0/15, the block RFC 2544 reserves
// for benchmarking and IANA lists as not globally reachable, so a leaked token
// can never route anywhere even if something tries to dial it.
//
// The block is chosen for its size. The earlier TEST-NET-3 /24 offered 253
// surrogates: two addresses collided long before that (the birthday bound is
// ~20), and past 253 live addresses every new one exhausted the vault's
// collision retries and failed the whole request. A /15 gives 130,048.
func ipv4Token(value string, digest []byte) (string, bool) {
	if strings.Count(value, ".") != 3 {
		return "", false
	}
	ks := newKeystream(digest)
	n := (ks.next()<<16 | ks.next()<<8 | ks.next()) % (2 * 256 * 254)
	third := n / 254 // 0..511 across 198.18.x and 198.19.x
	host := 1 + n%254
	return fmt.Sprintf("198.%d.%d.%d", 18+third/256, third%256, host), true
}

// hexToken rewrites the hex digits of a MAC-shaped value as hex digits, keeping
// case and separators, so the surrogate still parses as a hardware address.
func hexToken(value string, digest []byte) (string, bool) {
	const lowerHex, upperHex = "0123456789abcdef", "0123456789ABCDEF"
	ks := newKeystream(digest)
	var b strings.Builder
	b.Grow(len(value))
	rewritten := 0
	for _, r := range value {
		switch {
		case r >= '0' && r <= '9', r >= 'a' && r <= 'f':
			b.WriteByte(lowerHex[ks.next()%16])
		case r >= 'A' && r <= 'F':
			b.WriteByte(upperHex[ks.next()%16])
		case r == ':' || r == '-' || r == '.':
			b.WriteRune(r)
			continue
		default:
			return "", false
		}
		rewritten++
	}
	if rewritten == 0 {
		return "", false
	}
	return b.String(), true
}

// cardToken emits a Luhn-valid number of the same length, keeping any grouping
// separators in place.
func cardToken(value string, digest []byte) (string, bool) {
	var digits []int
	for _, r := range value {
		if r >= '0' && r <= '9' {
			digits = append(digits, int(r-'0'))
		}
	}
	if len(digits) < 13 || len(digits) > 19 {
		return "", false
	}

	ks := newKeystream(digest)
	out := make([]int, len(digits))
	// Leading digit stays in 4..6 so the number keeps a plausible issuer shape,
	// and the last digit is reserved for the checksum.
	out[0] = 4 + int(ks.next()%3)
	for i := 1; i < len(out)-1; i++ {
		out[i] = int(ks.next() % 10)
	}
	out[len(out)-1] = luhnCheckDigit(out[:len(out)-1])

	var b strings.Builder
	b.Grow(len(value))
	idx := 0
	for _, r := range value {
		if r >= '0' && r <= '9' {
			b.WriteByte(byte('0' + out[idx]))
			idx++
		} else {
			b.WriteRune(r)
		}
	}
	return b.String(), true
}

// luhnCheckDigit returns the digit that makes prefix Luhn-valid.
func luhnCheckDigit(prefix []int) int {
	sum := 0
	double := true // the check digit sits at the end, so the last prefix digit doubles
	for i := len(prefix) - 1; i >= 0; i-- {
		d := prefix[i]
		if double {
			if d *= 2; d > 9 {
				d -= 9
			}
		}
		sum += d
		double = !double
	}
	return (10 - sum%10) % 10
}

// keystream expands a 32-byte digest into as many bytes as a value needs, by
// re-hashing with a counter. Values longer than 32 bytes are common — private
// key blocks run to kilobytes — and reusing the digest cyclically would make
// the token visibly periodic.
type keystream struct {
	seed    []byte
	block   []byte
	pos     int
	counter uint32
}

func newKeystream(seed []byte) *keystream {
	ks := &keystream{seed: seed}
	ks.refill()
	return ks
}

func (k *keystream) refill() {
	h := sha256.New()
	_, _ = h.Write(k.seed)
	var buf [4]byte
	binary.BigEndian.PutUint32(buf[:], k.counter)
	_, _ = h.Write(buf[:])
	k.block = h.Sum(nil)
	k.pos = 0
	k.counter++
}

func (k *keystream) next() int {
	if k.pos >= len(k.block) {
		k.refill()
	}
	b := k.block[k.pos]
	k.pos++
	return int(b)
}

// sanitizeType keeps a marked token's type label to characters that survive
// JSON, shell quoting and Markdown without escaping.
func sanitizeType(entityType string) string {
	var b strings.Builder
	for _, r := range entityType {
		switch {
		case r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_':
			b.WriteRune(r)
		case r >= 'a' && r <= 'z':
			b.WriteRune(r - 32)
		default:
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "ENTITY"
	}
	return b.String()
}
