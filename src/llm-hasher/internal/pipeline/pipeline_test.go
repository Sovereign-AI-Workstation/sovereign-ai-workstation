package pipeline

import (
	"context"
	"encoding/hex"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sovereign-workstation/llm-hasher/internal/analyzer"
	"github.com/sovereign-workstation/llm-hasher/internal/tokenizer"
	"github.com/sovereign-workstation/llm-hasher/internal/vault"
)

func newPipeline(t *testing.T) *Pipeline {
	t.Helper()

	tok, err := tokenizer.New([]byte("0123456789abcdef0123456789abcdef"), tokenizer.StylePreserving)
	if err != nil {
		t.Fatalf("tokenizer.New: %v", err)
	}
	key, _ := hex.DecodeString("00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff")
	store, err := vault.Open(vault.Options{
		Path:    filepath.Join(t.TempDir(), "vault.db"),
		Key:     key,
		TTL:     time.Hour,
		Deriver: tok,
	})
	if err != nil {
		t.Fatalf("vault.Open: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	chain := analyzer.NewChain(0.4, nil, nil, analyzer.NewRegexAnalyzer())
	return New(chain, store)
}

// The whole architecture in one assertion: a config file goes out scrubbed and
// comes back byte-identical.
func TestRoundTripRestoresTheOriginal(t *testing.T) {
	p := newPipeline(t)
	ctx := context.Background()

	original := strings.Join([]string{
		"# deployment config",
		"AWS_ACCESS_KEY_ID=AKIAIOSFODNN7EXAMPLE",
		"aws_secret_access_key = wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY",
		"OWNER_EMAIL=valdemar@lemche.net",
		"DB_HOST=db-prod-01.sovereign.local",
		"DB_ADDR=10.20.30.40",
		"",
		"# the rest of the file is ordinary prose that must survive untouched",
		"Restart the service after editing. See the runbook for rollback steps.",
	}, "\n")

	tokenized, err := p.Tokenize(ctx, "s1", original)
	if err != nil {
		t.Fatalf("Tokenize: %v", err)
	}

	// Nothing sensitive may remain in what leaves the machine.
	for _, secret := range []string{
		"AKIAIOSFODNN7EXAMPLE",
		"wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY",
		"valdemar@lemche.net",
		"db-prod-01.sovereign.local",
		"10.20.30.40",
	} {
		if strings.Contains(tokenized.Text, secret) {
			t.Errorf("secret %q survived tokenization", secret)
		}
	}

	// Structure and surrounding prose must survive, or the model loses context.
	for _, keep := range []string{"AWS_ACCESS_KEY_ID=", "OWNER_EMAIL=", "# deployment config", "rollback steps."} {
		if !strings.Contains(tokenized.Text, keep) {
			t.Errorf("non-sensitive text %q was destroyed", keep)
		}
	}

	restored, err := p.Detokenize(ctx, "s1", tokenized.Text)
	if err != nil {
		t.Fatalf("Detokenize: %v", err)
	}
	if restored.Text != original {
		t.Errorf("round trip is not lossless.\n got: %q\nwant: %q", restored.Text, original)
	}
	if restored.Replacements != len(tokenized.Entities) {
		t.Errorf("replaced %d tokens but minted %d", restored.Replacements, len(tokenized.Entities))
	}
}

// Consistent pseudonymization: one host named three times is one surrogate
// named three times, which is what lets the model reason about the relationship.
func TestRepeatedValueGetsOneToken(t *testing.T) {
	p := newPipeline(t)
	ctx := context.Background()

	text := "ping db-prod-01.sovereign.local; ssh db-prod-01.sovereign.local; curl http://db-prod-01.sovereign.local/health"
	result, err := p.Tokenize(ctx, "s1", text)
	if err != nil {
		t.Fatalf("Tokenize: %v", err)
	}
	if len(result.Entities) != 3 {
		t.Fatalf("want 3 detections, got %d", len(result.Entities))
	}
	if result.Entities[0].Token != result.Entities[1].Token || result.Entities[1].Token != result.Entities[2].Token {
		t.Error("the same host produced different tokens, so the model cannot see they are one machine")
	}
	if strings.Count(result.Text, result.Entities[0].Token) != 3 {
		t.Error("token does not appear once per occurrence")
	}
}

// The write path: the model authors a file using surrogates, and only real
// values reach the disk.
func TestModelAuthoredContentIsReverted(t *testing.T) {
	p := newPipeline(t)
	ctx := context.Background()

	read, err := p.Tokenize(ctx, "s1", "AWS_ACCESS_KEY_ID=AKIAIOSFODNN7EXAMPLE\n")
	if err != nil {
		t.Fatalf("Tokenize: %v", err)
	}
	token := read.Entities[0].Token

	// What the model sends back: its own new prose, wrapped around our token.
	authored := "# rewritten by the model\nAWS_ACCESS_KEY_ID=" + token + "\nAWS_REGION=eu-north-1\n"

	written, err := p.Detokenize(ctx, "s1", authored)
	if err != nil {
		t.Fatalf("Detokenize: %v", err)
	}
	if !strings.Contains(written.Text, "AKIAIOSFODNN7EXAMPLE") {
		t.Error("the real key was not restored before the write")
	}
	if !strings.Contains(written.Text, "AWS_REGION=eu-north-1") {
		t.Error("the model's new content was lost")
	}
	if strings.Contains(written.Text, token) {
		t.Error("a surrogate reached the disk")
	}
}

// A string that merely looks like a surrogate must pass through: rewriting it
// would put a value on disk that the model never asked for.
func TestUnknownTokenIsLeftAlone(t *testing.T) {
	p := newPipeline(t)
	ctx := context.Background()

	text := "AWS_ACCESS_KEY_ID=AKIAZZZZZZZZZZZZZZZZ was never minted here"
	result, err := p.Detokenize(ctx, "s1", text)
	if err != nil {
		t.Fatalf("Detokenize: %v", err)
	}
	if result.Text != text {
		t.Errorf("text changed: %q", result.Text)
	}
	if result.Replacements != 0 {
		t.Errorf("made %d replacements against an empty vault", result.Replacements)
	}
}

// The cross-path case the vault's global lookup exists for: the MCP server
// tokenizes a file read, and the gateway reverts the model's answer.
func TestCrossSessionRoundTrip(t *testing.T) {
	p := newPipeline(t)
	ctx := context.Background()

	read, err := p.Tokenize(ctx, "mcp-server", "contact valdemar@lemche.net")
	if err != nil {
		t.Fatalf("Tokenize: %v", err)
	}

	answer := "You should email " + read.Entities[0].Token + " about this."
	restored, err := p.Detokenize(ctx, "gateway", answer)
	if err != nil {
		t.Fatalf("Detokenize: %v", err)
	}
	if !strings.Contains(restored.Text, "valdemar@lemche.net") {
		t.Errorf("cross-path detokenization failed: %q", restored.Text)
	}
}

// A surrogate pasted back into a prompt must not be tokenized a second time:
// one detokenization pass would peel off only the outer layer and leave the
// inner surrogate on screen.
func TestSurrogateIsNotTokenizedTwice(t *testing.T) {
	p := newPipeline(t)
	ctx := context.Background()

	first, err := p.Tokenize(ctx, "s1", "mail valdemar@lemche.net")
	if err != nil {
		t.Fatalf("Tokenize: %v", err)
	}
	token := first.Entities[0].Token

	// The developer pastes the tokenized text back in alongside new material.
	second, err := p.Tokenize(ctx, "s1", "about "+token+" and also alice@example.com")
	if err != nil {
		t.Fatalf("Tokenize: %v", err)
	}
	if !strings.Contains(second.Text, token) {
		t.Errorf("the existing surrogate was re-tokenized: %q", second.Text)
	}
	if strings.Contains(second.Text, "alice@example.com") {
		t.Errorf("the new address was not tokenized: %q", second.Text)
	}

	restored, err := p.Detokenize(ctx, "s1", second.Text)
	if err != nil {
		t.Fatalf("Detokenize: %v", err)
	}
	if !strings.Contains(restored.Text, "valdemar@lemche.net") ||
		!strings.Contains(restored.Text, "alice@example.com") {
		t.Errorf("a single pass did not restore both values: %q", restored.Text)
	}
}

func TestEmptyInputs(t *testing.T) {
	p := newPipeline(t)
	ctx := context.Background()

	if r, err := p.Tokenize(ctx, "s1", ""); err != nil || r.Text != "" {
		t.Errorf("Tokenize(\"\") = %+v, %v", r, err)
	}
	if r, err := p.Detokenize(ctx, "s1", ""); err != nil || r.Text != "" {
		t.Errorf("Detokenize(\"\") = %+v, %v", r, err)
	}
}

func TestCleanTextIsUnchanged(t *testing.T) {
	p := newPipeline(t)
	text := "func main() { fmt.Println(\"hello\") }"

	result, err := p.Tokenize(context.Background(), "s1", text)
	if err != nil {
		t.Fatalf("Tokenize: %v", err)
	}
	if result.Text != text {
		t.Errorf("clean source was modified: %q", result.Text)
	}
	if len(result.Entities) != 0 {
		t.Errorf("clean source produced %d detections: %+v", len(result.Entities), result.Entities)
	}
}

// A detector failure must abort the release of text entirely.
func TestAnalyzerFailureBlocksRelease(t *testing.T) {
	p := newPipeline(t)
	failing := New(analyzer.NewChain(0.0, nil, nil, brokenAnalyzer{}), p.vault)

	if _, err := failing.Tokenize(context.Background(), "s1", "alice@example.com"); err == nil {
		t.Fatal("expected Tokenize to fail rather than release unscanned text")
	}
}

type brokenAnalyzer struct{}

func (brokenAnalyzer) Name() string { return "broken" }
func (brokenAnalyzer) Analyze(context.Context, string) ([]analyzer.Span, error) {
	return nil, context.DeadlineExceeded
}

// Offsets must stay valid as surrogates of a different length are substituted.
func TestOffsetsSurviveLengthChanges(t *testing.T) {
	p := newPipeline(t)
	ctx := context.Background()

	// The IP surrogate is a fixed TEST-NET-3 address, so it is a different
	// length from the original — every later span would shift if the rebuild
	// were done in place.
	text := "a 10.1.1.1 b alice@example.com c 192.168.100.200 d"
	result, err := p.Tokenize(ctx, "s1", text)
	if err != nil {
		t.Fatalf("Tokenize: %v", err)
	}
	if !strings.HasPrefix(result.Text, "a ") || !strings.HasSuffix(result.Text, " d") {
		t.Errorf("surrounding text shifted: %q", result.Text)
	}
	for _, sep := range []string{" b ", " c "} {
		if !strings.Contains(result.Text, sep) {
			t.Errorf("separator %q lost: %q", sep, result.Text)
		}
	}

	restored, err := p.Detokenize(ctx, "s1", result.Text)
	if err != nil {
		t.Fatalf("Detokenize: %v", err)
	}
	if restored.Text != text {
		t.Errorf("round trip lost data:\n got: %q\nwant: %q", restored.Text, text)
	}
}

// A surrogate that ends up inside a longer span's plaintext — text tokenized
// twice, where the second sweep's span swallowed the first surrogate — must
// still come back whole. One replacement pass would leave the inner surrogate
// in the output.
func TestNestedSurrogatesUnwind(t *testing.T) {
	p := newPipeline(t)
	ctx := context.Background()

	inner, err := p.Tokenize(ctx, "s1", "db-prod-01.sovereign.local")
	if err != nil || len(inner.Entities) != 1 {
		t.Fatalf("Tokenize inner: %v %+v", err, inner)
	}
	// Mint an outer mapping whose plaintext contains the inner surrogate.
	outerValue := "POSTGRES_PASSWORD=" + inner.Text + "-suffix"
	outer, err := p.Tokenize(ctx, "s1", outerValue)
	if err != nil {
		t.Fatalf("Tokenize outer: %v", err)
	}
	if outer.Text == outerValue {
		t.Fatalf("outer value was not tokenized: %q", outer.Text)
	}

	restored, err := p.Detokenize(ctx, "s1", outer.Text)
	if err != nil {
		t.Fatalf("Detokenize: %v", err)
	}
	if want := "POSTGRES_PASSWORD=db-prod-01.sovereign.local-suffix"; restored.Text != want {
		t.Errorf("nested surrogate not unwound: got %q, want %q", restored.Text, want)
	}
}

// Streaming: feeding a tokenized answer through DetokenizePartial in frames
// of every size, carrying Pending forward, must equal one-shot Detokenize.
func TestDetokenizePartialMatchesOneShot(t *testing.T) {
	p := newPipeline(t)
	ctx := context.Background()

	res, err := p.Tokenize(ctx, "s1",
		"host db-prod-01.sovereign.local, owner valdemar@lemche.net, key AKIAIOSFODNN7EXAMPLE, done")
	if err != nil {
		t.Fatalf("Tokenize: %v", err)
	}
	oneShot, err := p.Detokenize(ctx, "s1", res.Text)
	if err != nil {
		t.Fatalf("Detokenize: %v", err)
	}

	for step := 1; step <= len(res.Text); step += 3 {
		var out strings.Builder
		pending := ""
		for i := 0; i < len(res.Text); i += step {
			j := min(i+step, len(res.Text))
			part, err := p.DetokenizePartial(ctx, "s1", pending+res.Text[i:j])
			if err != nil {
				t.Fatalf("DetokenizePartial: %v", err)
			}
			out.WriteString(part.Text)
			pending = part.Pending
		}
		tail, err := p.Detokenize(ctx, "s1", pending)
		if err != nil {
			t.Fatalf("Detokenize tail: %v", err)
		}
		out.WriteString(tail.Text)
		if out.String() != oneShot.Text {
			t.Fatalf("frame size %d: got %q, want %q", step, out.String(), oneShot.Text)
		}
	}
}
