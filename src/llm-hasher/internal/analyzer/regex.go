package analyzer

import (
	"context"
	"regexp"
	"strconv"
	"strings"
)

// rule is one deterministic pattern in the regex sweep.
type rule struct {
	entity string
	re     *regexp.Regexp
	// group selects which capture group is the sensitive part. 0 means the
	// whole match. Contextual rules such as `api_key = <value>` match the
	// assignment for precision but must only tokenize the value, or the
	// variable name disappears and the file stops being readable.
	group int
	score float64
	// validate rejects a syntactic match that fails a semantic check — the
	// Luhn checksum on a card number, octet bounds on an IPv4 address.
	validate func(string) bool
}

// RegexAnalyzer is the deterministic half of the sweep: structured secrets and
// identifiers whose shape is unambiguous. It has no dependencies and no
// network calls, so it is the detector that still works when Presidio is down.
type RegexAnalyzer struct {
	rules []rule
}

// NewRegexAnalyzer compiles the built-in ruleset. It panics on a malformed
// pattern, which can only be a programming error in this file.
func NewRegexAnalyzer() *RegexAnalyzer {
	return &RegexAnalyzer{rules: builtinRules()}
}

// Name implements Analyzer.
func (r *RegexAnalyzer) Name() string { return "regex" }

// Analyze implements Analyzer. It never returns an error; the signature exists
// to satisfy the interface shared with the Presidio bridge.
func (r *RegexAnalyzer) Analyze(_ context.Context, text string) ([]Span, error) {
	var spans []Span
	for _, rl := range r.rules {
		matches := rl.re.FindAllStringSubmatchIndex(text, -1)
		for _, m := range matches {
			lo, hi := m[0], m[1]
			if rl.group > 0 {
				gi := 2 * rl.group
				if gi+1 >= len(m) || m[gi] < 0 {
					continue
				}
				lo, hi = m[gi], m[gi+1]
			}
			if lo < 0 || hi <= lo {
				continue
			}
			value := text[lo:hi]
			if rl.validate != nil && !rl.validate(value) {
				continue
			}
			spans = append(spans, Span{
				Start:  lo,
				End:    hi,
				Type:   rl.entity,
				Score:  rl.score,
				Source: "regex",
			})
		}
	}
	return spans, nil
}

// builtinRules is the ruleset. Scores encode how much a match is trusted:
// 1.0 for a self-identifying credential format, ~0.5 for a shape that has
// plenty of innocent matches. MIN_SCORE then decides where the line falls.
//
// Go's regexp is RE2 — no lookaround and no backreferences — so contextual
// rules capture the value in group 1 rather than asserting around it.
func builtinRules() []rule {
	return []rule{
		// --- Key material: unambiguous, always tokenize ---------------------
		{
			// PEM and OpenSSH keys end in "PRIVATE KEY-----", PGP armour in
			// "PRIVATE KEY BLOCK-----". A block with no END marker (a truncated
			// file, a key pasted half-way) is taken to the end of the text: the
			// base64 body is the secret, and it is there whether or not the
			// footer made it.
			entity: "PRIVATE_KEY_BLOCK",
			re: regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----` +
				`(?:.*?-----END [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----|.*\z)`),
			score: 1.0,
		},
		{
			entity: "AWS_ACCESS_KEY_ID",
			re:     regexp.MustCompile(`\b(?:A3T[A-Z0-9]|AKIA|ASIA|ABIA|ACCA)[A-Z0-9]{16}\b`),
			score:  1.0,
		},
		{
			// The secret itself is 40 chars of base64 alphabet with no marker,
			// so it is only detectable next to its variable name.
			entity: "AWS_SECRET_ACCESS_KEY",
			re:     regexp.MustCompile(`(?i)aws[_\-. ]?(?:secret|sec)[_\-. ]?(?:access[_\-. ]?)?key\s*[:=]\s*["']?([A-Za-z0-9/+=]{40})`),
			group:  1,
			score:  1.0,
		},
		{
			entity: "ANTHROPIC_API_KEY",
			re:     regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_\-]{20,}`),
			score:  1.0,
		},
		{
			entity: "OPENAI_API_KEY",
			re:     regexp.MustCompile(`\bsk-(?:proj-|svcacct-)?[A-Za-z0-9_\-]{20,}`),
			score:  1.0,
		},
		{
			// Classic tokens (ghp_, gho_, ghu_, ghs_, ghr_) and fine-grained
			// personal access tokens (github_pat_).
			entity: "GITHUB_TOKEN",
			re:     regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{36,}|github_pat_[A-Za-z0-9_]{22,})`),
			score:  1.0,
		},
		{
			entity: "SLACK_TOKEN",
			re:     regexp.MustCompile(`\bxox[baprse]-[A-Za-z0-9\-]{10,}`),
			score:  1.0,
		},
		{
			entity: "GOOGLE_API_KEY",
			re:     regexp.MustCompile(`\bAIza[A-Za-z0-9_\-]{35}\b`),
			score:  1.0,
		},
		{
			entity: "JWT",
			re:     regexp.MustCompile(`\beyJ[A-Za-z0-9_\-]{8,}\.eyJ[A-Za-z0-9_\-]{8,}\.[A-Za-z0-9_\-]{8,}`),
			score:  1.0,
		},
		{
			// The catch-all. Deliberately last in intent and generic in shape:
			// anything named like a credential and assigned a value long enough
			// to be one. Resolve() lets the specific rules above win the overlap.
			//
			// The key may be a compound identifier — POSTGRES_PASSWORD,
			// db.password, x-api-key, SECRET_KEY_BASE, dbpassword — so the
			// keyword can carry a prefix and further [_.-]-joined words. A bare
			// \b around the keyword would miss all of those, because "_" is a
			// word character. The key may also be quoted, as in JSON or YAML
			// ("password": ...). The price is the odd false positive such as
			// "bypass: something-long", which costs readability, not secrecy.
			entity: "GENERIC_SECRET",
			re: regexp.MustCompile(`(?i)\b(?:[a-z0-9]+[_.\-])*[a-z0-9]*` +
				`(?:pass(?:word|wd|phrase)?|secret|token|api[_\-]?key|access[_\-]?key|` +
				`private[_\-]?key|client[_\-]?secret|auth[_\-]?token|credentials?|bearer)` +
				`(?:[_.\-][a-z0-9]+)*["']?\s*[:=]\s*["']?([^\s"';,]{8,})`),
			group: 1,
			score: 0.7,
		},
		{
			// An HTTP credential in header form, with or without a scheme:
			// "Authorization: Bearer <t>", "authorization: Basic <b64>",
			// "Authorization": "token <t>" in a JSON dump of headers.
			entity: "HTTP_AUTH_CREDENTIAL",
			re: regexp.MustCompile(`(?i)\b(?:proxy-)?authorization["']?\s*[:=]\s*["']?` +
				`(?:(?:bearer|basic|token|digest)\s+)?([A-Za-z0-9._~+/\-]{8,}=*)`),
			group: 1,
			score: 0.9,
		},
		{
			// A bearer token outside a header line: `curl -H "Bearer ..."` split
			// across arguments, a token quoted in prose. Case-sensitive, because
			// "bearer" in running text is far more often the English word.
			entity: "HTTP_AUTH_CREDENTIAL",
			re:     regexp.MustCompile(`\bBearer\s+([A-Za-z0-9._~+/\-]{16,}=*)`),
			group:  1,
			score:  0.9,
		},

		// --- Direct identifiers ---------------------------------------------
		{
			entity: "EMAIL_ADDRESS",
			re:     regexp.MustCompile(`\b[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}\b`),
			score:  0.95,
		},
		{
			entity:   "IP_ADDRESS",
			re:       regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`),
			score:    0.8,
			validate: validIPv4,
		},
		{
			entity: "MAC_ADDRESS",
			re:     regexp.MustCompile(`\b(?:[0-9A-Fa-f]{2}:){5}[0-9A-Fa-f]{2}\b`),
			score:  0.9,
		},
		{
			entity:   "CREDIT_CARD",
			re:       regexp.MustCompile(`\b(?:\d[ \-]?){12,18}\d\b`),
			score:    0.9,
			validate: luhnValid,
		},
		{
			entity: "IBAN",
			re:     regexp.MustCompile(`\b[A-Z]{2}\d{2}[A-Z0-9]{10,30}\b`),
			score:  0.7,
		},

		// --- Workstation topology -------------------------------------------
		// Internal host names are not PII, but they are exactly the
		// infrastructure detail the hybrid model exists to keep off SaaS.
		{
			// Any number of labels in front of a private suffix, matched without
			// regard to case: db.prod.sovereign.local must be replaced whole, not
			// as "prod.sovereign.local" with its first label left in the clear.
			entity: "INTERNAL_HOSTNAME",
			re: regexp.MustCompile(`(?i)\b(?:[a-z0-9](?:[a-z0-9\-]{0,61}[a-z0-9])?\.)+` +
				`(?:sovereign\.local|internal|lan|home\.arpa)\b`),
			score: 0.9,
		},
		{
			entity: "HOME_DIRECTORY",
			re:     regexp.MustCompile(`(?:/home/|/Users/)([A-Za-z0-9._\-]{2,32})\b`),
			group:  1,
			score:  0.6,
		},
	}
}

// validIPv4 rejects the syntactic matches that are not addresses — version
// strings such as 1.2.3.4444, and anything with an octet above 255.
func validIPv4(s string) bool {
	parts := strings.Split(s, ".")
	if len(parts) != 4 {
		return false
	}
	for _, p := range parts {
		if len(p) > 1 && p[0] == '0' {
			return false // leading zeros: a version string, not an address
		}
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 || n > 255 {
			return false
		}
	}
	return true
}

// luhnValid keeps the card rule from firing on every long digit run — order
// numbers, timestamps, hashes.
func luhnValid(s string) bool {
	digits := make([]int, 0, len(s))
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			digits = append(digits, int(r-'0'))
		case r == ' ' || r == '-':
			// separator
		default:
			return false
		}
	}
	if len(digits) < 13 || len(digits) > 19 {
		return false
	}
	sum := 0
	double := false
	for i := len(digits) - 1; i >= 0; i-- {
		d := digits[i]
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
