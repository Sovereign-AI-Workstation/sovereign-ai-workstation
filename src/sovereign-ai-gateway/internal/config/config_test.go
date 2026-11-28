package config

import (
	"os"
	"path/filepath"
	"testing"
)

// The local route is untokenized by design, so its endpoint must be on-host.
func TestLocalBaseURLMustBeLoopback(t *testing.T) {
	for _, u := range []string{"http://127.0.0.1:11434/v1", "http://localhost:1234/v1", "http://[::1]:11434/v1"} {
		t.Setenv("LOCAL_BASE_URL", u)
		if _, err := Load(); err != nil {
			t.Errorf("%s rejected: %v", u, err)
		}
	}
	for _, u := range []string{"http://192.168.1.20:11434/v1", "https://api.openai.com/v1", "not a url"} {
		t.Setenv("LOCAL_BASE_URL", u)
		if _, err := Load(); err == nil {
			t.Errorf("%s accepted; raw prompts would leave the host", u)
		}
	}
}

func TestUnrecognisedBooleanIsAnError(t *testing.T) {
	t.Setenv("ALLOW_NON_LOOPBACK", "ture")
	if _, err := Load(); err == nil {
		t.Error("ALLOW_NON_LOOPBACK=ture accepted")
	}
}

func TestCredentialAuthValueFromFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bunker-token")
	if err := os.WriteFile(path, []byte("from-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREDENTIAL_AUTH_VALUE", "from-env")
	t.Setenv("CREDENTIAL_AUTH_VALUE_FILE", path)
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.CredentialAuthValue != "from-file" {
		t.Errorf("CredentialAuthValue = %q, want the file's value", cfg.CredentialAuthValue)
	}
}

func TestNonLoopbackListenIsRefused(t *testing.T) {
	t.Setenv("LISTEN_ADDR", "0.0.0.0:8080")
	if _, err := Load(); err == nil {
		t.Error("0.0.0.0:8080 accepted")
	}
}

// Listing local models is opt-in; the default keeps /v1/models empty.
func TestListLocalModelsDefaultsOff(t *testing.T) {
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.ListLocalModels {
		t.Error("ListLocalModels defaults to true; /v1/models would stop being empty")
	}
	if len(cfg.LocalModelsHide) == 0 {
		t.Error("LocalModelsHide has no default; embedding models would be offered as chat models")
	}
	t.Setenv("LIST_LOCAL_MODELS", "ture")
	if _, err := Load(); err == nil {
		t.Error("LIST_LOCAL_MODELS=ture accepted")
	}
}

// An HTTP tool server receives detokenized arguments, so it must be on-host.
func TestMCPServerURLMustBeLoopbackHTTP(t *testing.T) {
	ok := []string{"http://127.0.0.1:8091/mcp", "http://localhost:8091/mcp", "http://[::1]:8091/mcp"}
	for _, u := range ok {
		t.Setenv("MCP_SERVERS", `[{"name":"structurizr","url":"`+u+`"}]`)
		cfg, err := Load()
		if err != nil {
			t.Errorf("%s rejected: %v", u, err)
			continue
		}
		if len(cfg.MCPServers) != 1 || cfg.MCPServers[0].URL != u {
			t.Errorf("%s: servers = %+v", u, cfg.MCPServers)
		}
	}
	bad := []string{
		"https://mcp.structurizr.com/mcp", // hosted: plaintext would leave the host
		"http://192.168.1.20:8091/mcp",
		"https://127.0.0.1:8091/mcp", // http only
		"http://user:pw@127.0.0.1:8091/mcp",
		"127.0.0.1:8091",
	}
	for _, u := range bad {
		t.Setenv("MCP_SERVERS", `[{"name":"structurizr","url":"`+u+`"}]`)
		if _, err := Load(); err == nil {
			t.Errorf("%s accepted", u)
		}
	}
}

func TestMCPServerNeedsExactlyOneTransport(t *testing.T) {
	for _, raw := range []string{
		`[{"name":"x"}]`,
		`[{"name":"x","command":"podman","url":"http://127.0.0.1:8091/mcp"}]`,
	} {
		t.Setenv("MCP_SERVERS", raw)
		if _, err := Load(); err == nil {
			t.Errorf("%s accepted", raw)
		}
	}
}
