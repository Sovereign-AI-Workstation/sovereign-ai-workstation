package upstream

import (
	"encoding/json"
	"strings"
	"testing"
)

// The two APIs disagree about tool results: OpenAI uses a separate "tool" role,
// Anthropic a tool_result block inside a user turn. Consecutive results must
// merge into one message, or the Messages API rejects the conversation.
func TestToolResultsMergeIntoOneUserTurn(t *testing.T) {
	req := Request{
		Model: "claude-sonnet-5",
		Messages: []Message{
			{Role: RoleUser, Content: "read both files"},
			{Role: RoleAssistant, ToolCalls: []ToolCall{
				{ID: "a", Name: "read_file", Arguments: json.RawMessage(`{"path":"/x"}`)},
				{ID: "b", Name: "read_file", Arguments: json.RawMessage(`{"path":"/y"}`)},
			}},
			{Role: RoleTool, ToolCallID: "a", Content: "contents of x"},
			{Role: RoleTool, ToolCallID: "b", Content: "contents of y"},
		},
	}

	out := toAnthropic(req)
	if len(out.Messages) != 3 {
		t.Fatalf("want 3 messages (user, assistant, merged tool results), got %d", len(out.Messages))
	}

	last := out.Messages[2]
	if last.Role != RoleUser {
		t.Errorf("tool results landed on role %q, want user", last.Role)
	}
	if len(last.Content) != 2 {
		t.Fatalf("want 2 tool_result blocks in one message, got %d", len(last.Content))
	}
	for i, block := range last.Content {
		if block.Type != "tool_result" {
			t.Errorf("block %d has type %q", i, block.Type)
		}
	}
	if last.Content[0].ToolUseID != "a" || last.Content[1].ToolUseID != "b" {
		t.Error("tool_use_ids do not match the calls they answer")
	}
}

func TestSystemTurnsFoldIntoTheTopLevelField(t *testing.T) {
	req := Request{
		System: "base instructions",
		Messages: []Message{
			{Role: RoleSystem, Content: "extra instructions"},
			{Role: RoleUser, Content: "hello"},
		},
	}

	out := toAnthropic(req)
	if !strings.Contains(out.System, "base instructions") || !strings.Contains(out.System, "extra instructions") {
		t.Errorf("system = %q, want both fragments", out.System)
	}
	for _, m := range out.Messages {
		if m.Role == RoleSystem {
			t.Error("a system role survived into the messages array, which the API rejects")
		}
	}
}

// max_tokens is required by the Messages API but optional in the OpenAI shape
// the gateway accepts, so a default has to be supplied.
func TestMaxTokensDefaults(t *testing.T) {
	if got := toAnthropic(Request{}).MaxTokens; got != defaultMaxTokens {
		t.Errorf("MaxTokens = %d, want %d", got, defaultMaxTokens)
	}
	if got := toAnthropic(Request{MaxTokens: 100}).MaxTokens; got != 100 {
		t.Errorf("MaxTokens = %d, want the caller's 100", got)
	}
}

func TestEmptyAssistantTurnIsDropped(t *testing.T) {
	req := Request{Messages: []Message{
		{Role: RoleUser, Content: "hi"},
		{Role: RoleAssistant, Content: ""},
	}}
	out := toAnthropic(req)
	if len(out.Messages) != 1 {
		t.Errorf("an empty assistant turn was forwarded; the API rejects it: %+v", out.Messages)
	}
}

func TestToolSchemaDefaultsWhenAbsent(t *testing.T) {
	out := toAnthropic(Request{Tools: []Tool{{Name: "noop"}}})
	if len(out.Tools) != 1 {
		t.Fatalf("want 1 tool, got %d", len(out.Tools))
	}
	if !json.Valid(out.Tools[0].InputSchema) {
		t.Errorf("input_schema is not valid JSON: %s", out.Tools[0].InputSchema)
	}
}

func TestFromAnthropicSplitsTextAndToolUse(t *testing.T) {
	resp := &anthropicResponse{
		Model:      "claude-sonnet-5",
		StopReason: "tool_use",
		Content: []anthropicContent{
			{Type: "text", Text: "Let me look. "},
			{Type: "tool_use", ID: "call_1", Name: "read_file", Input: json.RawMessage(`{"path":"/x"}`)},
			{Type: "text", Text: "One moment."},
		},
	}
	resp.Usage.InputTokens = 10
	resp.Usage.OutputTokens = 5

	got := fromAnthropic(resp)
	if got.Text != "Let me look. One moment." {
		t.Errorf("Text = %q", got.Text)
	}
	if len(got.ToolCalls) != 1 || got.ToolCalls[0].Name != "read_file" {
		t.Errorf("ToolCalls = %+v", got.ToolCalls)
	}
	if got.Usage.TotalTokens != 15 {
		t.Errorf("TotalTokens = %d, want 15", got.Usage.TotalTokens)
	}
}

// Tool arguments arrive as partial JSON spread over many events; a parser that
// reads each fragment alone produces nothing usable.
func TestStreamAssemblesPartialToolArguments(t *testing.T) {
	events := strings.Join([]string{
		`data: {"type":"message_start","message":{"model":"claude-sonnet-5","usage":{"input_tokens":12}}}`,
		`data: {"type":"content_block_start","index":0,"content_block":{"type":"text"}}`,
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Reading "}}`,
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"the file."}}`,
		`data: {"type":"content_block_stop","index":0}`,
		`data: {"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"call_1","name":"read_file"}}`,
		`data: {"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"pa"}}`,
		`data: {"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"th\":\"/srv/x\"}"}}`,
		`data: {"type":"content_block_stop","index":1}`,
		`data: {"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":34}}`,
		`data: {"type":"message_stop"}`,
		"",
	}, "\n\n")

	var streamed strings.Builder
	provider := NewAnthropic("", 0)
	resp, err := provider.consumeStream(strings.NewReader(events), func(text string) error {
		streamed.WriteString(text)
		return nil
	})
	if err != nil {
		t.Fatalf("consumeStream: %v", err)
	}

	if streamed.String() != "Reading the file." {
		t.Errorf("streamed deltas = %q", streamed.String())
	}
	if resp.Text != "Reading the file." {
		t.Errorf("assembled text = %q", resp.Text)
	}
	if len(resp.ToolCalls) != 1 {
		t.Fatalf("want 1 tool call, got %d", len(resp.ToolCalls))
	}
	call := resp.ToolCalls[0]
	if call.ID != "call_1" || call.Name != "read_file" {
		t.Errorf("tool call = %+v", call)
	}
	if !json.Valid(call.Arguments) {
		t.Fatalf("assembled arguments are not valid JSON: %s", call.Arguments)
	}
	var args struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(call.Arguments, &args); err != nil || args.Path != "/srv/x" {
		t.Errorf("arguments = %s, want path /srv/x", call.Arguments)
	}
	if resp.StopReason != "tool_use" {
		t.Errorf("StopReason = %q", resp.StopReason)
	}
	if resp.Usage.PromptTokens != 12 || resp.Usage.CompletionTokens != 34 {
		t.Errorf("usage = %+v", resp.Usage)
	}
}

// An in-band error must surface rather than be reported as a short answer.
func TestStreamSurfacesErrorEvents(t *testing.T) {
	events := `data: {"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}` + "\n\n"

	provider := NewAnthropic("", 0)
	_, err := provider.consumeStream(strings.NewReader(events), func(string) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "Overloaded") {
		t.Fatalf("err = %v, want the upstream error surfaced", err)
	}
}

// A delta callback failure — the sliding window failing to detokenize — must
// abort the stream rather than be swallowed.
func TestStreamAbortsWhenTheDeltaSinkFails(t *testing.T) {
	events := `data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"hi"}}` + "\n\n"

	provider := NewAnthropic("", 0)
	_, err := provider.consumeStream(strings.NewReader(events), func(string) error {
		return errStub
	})
	if err == nil {
		t.Fatal("expected the sink error to abort the stream")
	}
}

// An unrecognised event must not kill a live response: the API adds event types
// over time, and a strict parser would break on the next one.
func TestStreamIgnoresUnknownEvents(t *testing.T) {
	events := strings.Join([]string{
		`data: {"type":"some_future_event","payload":{"whatever":true}}`,
		`data: not-json-at-all`,
		`event: content_block_delta`,
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"still here"}}`,
		"",
	}, "\n\n")

	provider := NewAnthropic("", 0)
	resp, err := provider.consumeStream(strings.NewReader(events), func(string) error { return nil })
	if err != nil {
		t.Fatalf("consumeStream: %v", err)
	}
	if resp.Text != "still here" {
		t.Errorf("Text = %q", resp.Text)
	}
}

func TestRouteSplitsCloudFromLocal(t *testing.T) {
	cloud := NewAnthropic("", 0)
	local := NewOpenAICompatible("local", "http://127.0.0.1:11434/v1", 0)
	router := &Router{CloudPrefixes: []string{"claude-"}, Cloud: cloud, Local: local}

	provider, leaves, err := router.Route("claude-sonnet-5")
	if err != nil || provider.Name() != "anthropic" || !leaves {
		t.Errorf("claude model routed to %v (leaves=%v, err=%v)", provider, leaves, err)
	}

	provider, leaves, err = router.Route("qwen2.5-coder:32b")
	if err != nil || provider.Name() != "local" || leaves {
		t.Errorf("local model routed to %v (leaves=%v, err=%v)", provider, leaves, err)
	}
}

func TestRouteReportsMissingProvider(t *testing.T) {
	router := &Router{CloudPrefixes: []string{"claude-"}}
	if _, _, err := router.Route("claude-sonnet-5"); err == nil {
		t.Error("expected an error when the cloud provider is not configured")
	}
	if _, _, err := router.Route("llama3"); err == nil {
		t.Error("expected an error when the local provider is not configured")
	}
}

var errStub = stubError("sink failed")

type stubError string

func (e stubError) Error() string { return string(e) }
