package analyzer

import (
	"context"
	"strings"
	"testing"
)

func analyze(t *testing.T, text string) []Span {
	t.Helper()
	spans, err := NewRegexAnalyzer().Analyze(context.Background(), text)
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	return spans
}

func detected(spans []Span, text, entityType, value string) bool {
	for _, s := range spans {
		if s.Type == entityType && text[s.Start:s.End] == value {
			return true
		}
	}
	return false
}

func TestDetectsCredentials(t *testing.T) {
	cases := []struct {
		name   string
		text   string
		entity string
		value  string
	}{
		{
			"aws access key",
			"export AWS_ACCESS_KEY_ID=AKIAIOSFODNN7EXAMPLE",
			"AWS_ACCESS_KEY_ID", "AKIAIOSFODNN7EXAMPLE",
		},
		{
			"aws secret",
			"aws_secret_access_key = wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY",
			"AWS_SECRET_ACCESS_KEY", "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY",
		},
		{
			"github token",
			"GITHUB_TOKEN=ghp_016C7e42F292c6912E7710c838347Ae178B4a",
			"GITHUB_TOKEN", "ghp_016C7e42F292c6912E7710c838347Ae178B4a",
		},
		{
			"anthropic key",
			"ANTHROPIC_API_KEY=sk-ant-api03-abcdefghijklmnopqrstuvwxyz012345",
			"ANTHROPIC_API_KEY", "sk-ant-api03-abcdefghijklmnopqrstuvwxyz012345",
		},
		{
			"email",
			"contact: valdemar@lemche.net for access",
			"EMAIL_ADDRESS", "valdemar@lemche.net",
		},
		{
			"internal hostname",
			"proxy_pass https://ollama.sovereign.local:443/",
			"INTERNAL_HOSTNAME", "ollama.sovereign.local",
		},
		{
			"mac address",
			"link/ether a4:bb:6d:9f:12:03 brd ff:ff:ff:ff:ff:ff",
			"MAC_ADDRESS", "a4:bb:6d:9f:12:03",
		},
		// The shapes below all went undetected before the GENERIC_SECRET rule
		// learned that "_" is a word character and that keys can be quoted.
		{
			"env-style compound key",
			"POSTGRES_PASSWORD=hunter2hunter2",
			"GENERIC_SECRET", "hunter2hunter2",
		},
		{
			"env-style token with no known prefix",
			"SENTRY_AUTH_TOKEN=abcdef0123456789",
			"GENERIC_SECRET", "abcdef0123456789",
		},
		{
			"json key",
			`{"password": "hunter2hunter2", "user": "svc"}`,
			"GENERIC_SECRET", "hunter2hunter2",
		},
		{
			"yaml dotted key",
			"spring.datasource.password: s3cr3t-Value",
			"GENERIC_SECRET", "s3cr3t-Value",
		},
		{
			"prefix without separator",
			"dbpassword=CorrectHorse9",
			"GENERIC_SECRET", "CorrectHorse9",
		},
		{
			"authorization header",
			"Authorization: Bearer eyJhbGciOiJIUzI1NiJ9abcdefgh",
			"HTTP_AUTH_CREDENTIAL", "eyJhbGciOiJIUzI1NiJ9abcdefgh",
		},
		{
			"basic auth header",
			"authorization: Basic dXNlcjpwYXNzd29yZA==",
			"HTTP_AUTH_CREDENTIAL", "dXNlcjpwYXNzd29yZA==",
		},
		{
			"fine-grained github pat",
			"token github_pat_11ABCDEFG0123456789_abcdefghijklmnopqrstuvwxyz",
			"GITHUB_TOKEN", "github_pat_11ABCDEFG0123456789_abcdefghijklmnopqrstuvwxyz",
		},
		{
			"multi-label hostname",
			"ssh admin@db.Prod.sovereign.local",
			"INTERNAL_HOSTNAME", "db.Prod.sovereign.local",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if !detected(analyze(t, tc.text), tc.text, tc.entity, tc.value) {
				t.Errorf("%s not detected in %q", tc.entity, tc.text)
			}
		})
	}
}

func TestDetectsPrivateKeyBlock(t *testing.T) {
	text := "before\n-----BEGIN OPENSSH PRIVATE KEY-----\nb3BlbnNzaC1rZXktdjEA\nAAAA\n-----END OPENSSH PRIVATE KEY-----\nafter"
	spans := analyze(t, text)
	var found string
	for _, s := range spans {
		if s.Type == "PRIVATE_KEY_BLOCK" {
			found = text[s.Start:s.End]
		}
	}
	if found == "" {
		t.Fatal("private key block not detected")
	}
	if !strings.HasPrefix(found, "-----BEGIN") || !strings.HasSuffix(found, "PRIVATE KEY-----") {
		t.Errorf("block boundaries wrong: %q", found)
	}
}

// PGP armour ends in "PRIVATE KEY BLOCK-----", which the PEM-only pattern missed.
func TestDetectsPGPPrivateKeyBlock(t *testing.T) {
	text := "-----BEGIN PGP PRIVATE KEY BLOCK-----\n\nlQOYBF0\n=abcd\n-----END PGP PRIVATE KEY BLOCK-----\n"
	if !detected(analyze(t, text), text, "PRIVATE_KEY_BLOCK", strings.TrimSuffix(text, "\n")) {
		t.Fatal("PGP private key block not detected whole")
	}
}

// A key block cut off before its footer still has its secret body in it.
func TestDetectsTruncatedPrivateKeyBlock(t *testing.T) {
	text := "id_rsa:\n-----BEGIN RSA PRIVATE KEY-----\nMIIEowIBAAKCAQEAtruncatedhere"
	want := text[strings.Index(text, "-----BEGIN"):]
	if !detected(analyze(t, text), text, "PRIVATE_KEY_BLOCK", want) {
		t.Fatal("truncated private key block not detected to end of text")
	}
}

// Two complete blocks must be two spans, not one span swallowing the text
// between them.
func TestTwoPrivateKeyBlocksStaySeparate(t *testing.T) {
	block := "-----BEGIN EC PRIVATE KEY-----\nMHcCAQEE\n-----END EC PRIVATE KEY-----"
	text := block + "\nnot a secret\n" + block
	n := 0
	for _, s := range analyze(t, text) {
		if s.Type == "PRIVATE_KEY_BLOCK" {
			if text[s.Start:s.End] != block {
				t.Errorf("block span %q is wrong", text[s.Start:s.End])
			}
			n++
		}
	}
	if n != 2 {
		t.Errorf("found %d blocks, want 2", n)
	}
}

// The catch-all must not fire on words that merely begin with a keyword.
// (A compound key such as TOKEN_STYLE=preserving does match, deliberately: the
// rule cannot tell a setting from a secret, and over-redaction is the safe
// failure.)
func TestGenericSecretIgnoresLookalikes(t *testing.T) {
	for _, text := range []string{
		"tokenizer = preserving-style",
		"passthrough: enabled-by-default",
		"secretary: somebody-else",
	} {
		for _, s := range analyze(t, text) {
			if s.Type == "GENERIC_SECRET" {
				t.Errorf("false positive %q in %q", text[s.Start:s.End], text)
			}
		}
	}
}

// A contextual rule must tokenize only the value. Swallowing the variable name
// as well would leave a file that no longer parses.
func TestContextualRuleCapturesValueOnly(t *testing.T) {
	text := `password = "correct-horse-battery"`
	spans := analyze(t, text)
	for _, s := range spans {
		if s.Type == "GENERIC_SECRET" {
			got := text[s.Start:s.End]
			if got != "correct-horse-battery" {
				t.Errorf("captured %q, want just the value", got)
			}
			return
		}
	}
	t.Fatal("GENERIC_SECRET not detected")
}

func TestIPv4Validation(t *testing.T) {
	text := "server 10.20.30.40 runs version 1.2.3.4444 built on 01.02.03.04"
	spans := analyze(t, text)

	if !detected(spans, text, "IP_ADDRESS", "10.20.30.40") {
		t.Error("valid address not detected")
	}
	for _, s := range spans {
		if s.Type == "IP_ADDRESS" {
			got := text[s.Start:s.End]
			if got == "1.2.3.444" || got == "01.02.03.04" {
				t.Errorf("non-address %q detected as an IP", got)
			}
		}
	}
}

// Without the Luhn gate the card rule fires on every long digit run — order
// numbers, hashes, timestamps — and the document fills with useless surrogates.
func TestCreditCardLuhnGate(t *testing.T) {
	text := "valid 4111111111111111 invalid 1234567890123456"
	spans := analyze(t, text)

	if !detected(spans, text, "CREDIT_CARD", "4111111111111111") {
		t.Error("Luhn-valid card not detected")
	}
	if detected(spans, text, "CREDIT_CARD", "1234567890123456") {
		t.Error("Luhn-invalid digit run detected as a card")
	}
}

// The generic secret rule and a specific credential rule fire on the same
// bytes constantly; the specific one must win so the surrogate carries the
// right entity type.
func TestResolveKeepsLongestSpan(t *testing.T) {
	spans := []Span{
		{Start: 10, End: 20, Type: "GENERIC_SECRET", Score: 0.7},
		{Start: 10, End: 30, Type: "AWS_SECRET_ACCESS_KEY", Score: 1.0},
		{Start: 40, End: 50, Type: "EMAIL_ADDRESS", Score: 0.95},
	}
	got := Resolve(spans)
	if len(got) != 2 {
		t.Fatalf("want 2 resolved spans, got %d: %+v", len(got), got)
	}
	if got[0].Type != "AWS_SECRET_ACCESS_KEY" {
		t.Errorf("first span = %s, want the longer AWS_SECRET_ACCESS_KEY", got[0].Type)
	}
	if got[0].Start > got[1].Start {
		t.Error("resolved spans are not in document order")
	}
}

func TestResolveIsDeterministic(t *testing.T) {
	spans := []Span{
		{Start: 0, End: 10, Type: "B_TYPE", Score: 0.9},
		{Start: 0, End: 10, Type: "A_TYPE", Score: 0.9},
	}
	first := Resolve(spans)
	for i := 0; i < 20; i++ {
		again := Resolve(spans)
		if len(again) != len(first) || again[0].Type != first[0].Type {
			t.Fatalf("Resolve is not stable: %s then %s", first[0].Type, again[0].Type)
		}
	}
}

func TestChainAppliesMinScoreAndDenyList(t *testing.T) {
	text := "reach me at alice@example.com from 10.0.0.1"

	all := NewChain(0.0, nil, nil, NewRegexAnalyzer())
	spans, err := all.Analyze(context.Background(), text)
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	if !detected(spans, text, "EMAIL_ADDRESS", "alice@example.com") {
		t.Fatal("baseline: email not detected")
	}

	denied := NewChain(0.0, nil, []string{"EMAIL_ADDRESS"}, NewRegexAnalyzer())
	spans, err = denied.Analyze(context.Background(), text)
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	if detected(spans, text, "EMAIL_ADDRESS", "alice@example.com") {
		t.Error("denied entity type still returned")
	}
	if !detected(spans, text, "IP_ADDRESS", "10.0.0.1") {
		t.Error("deny list removed an unrelated entity type")
	}
}

func TestChainAllowList(t *testing.T) {
	text := "reach me at alice@example.com from 10.0.0.1"
	only := NewChain(0.0, []string{"IP_ADDRESS"}, nil, NewRegexAnalyzer())
	spans, err := only.Analyze(context.Background(), text)
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	for _, s := range spans {
		if s.Type != "IP_ADDRESS" {
			t.Errorf("allow list leaked %s", s.Type)
		}
	}
	if len(spans) == 0 {
		t.Error("allow list removed everything")
	}
}

// A detector that errors must fail the whole sweep. A partial span set is
// indistinguishable from a clean document to every caller downstream.
func TestChainFailsClosed(t *testing.T) {
	chain := NewChain(0.0, nil, nil, NewRegexAnalyzer(), failingAnalyzer{})
	if _, err := chain.Analyze(context.Background(), "alice@example.com"); err == nil {
		t.Fatal("expected the chain to surface the detector error")
	}
}

type failingAnalyzer struct{}

func (failingAnalyzer) Name() string { return "failing" }
func (failingAnalyzer) Analyze(context.Context, string) ([]Span, error) {
	return nil, context.DeadlineExceeded
}

func TestEmptyText(t *testing.T) {
	if spans := analyze(t, ""); len(spans) != 0 {
		t.Errorf("empty text produced %d spans", len(spans))
	}
}
