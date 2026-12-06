package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/paulchambaz/flash"
)

func TestLoadConfigDefaults(t *testing.T) {
	cfg := loadConfig("")
	if cfg.Model == "" {
		t.Error("default Model should not be empty")
	}
	if cfg.Threshold == 0 {
		t.Error("default Threshold should not be 0")
	}
	if cfg.Params != flash.DefaultParams() {
		t.Errorf("default Params = %+v, want %+v", cfg.Params, flash.DefaultParams())
	}
	if cfg.ServePort == 0 {
		t.Error("default ServePort should not be 0")
	}
	if cfg.RemotePort == 0 {
		t.Error("default RemotePort should not be 0")
	}
}

func TestLoadConfigDBFallback(t *testing.T) {
	cfg := loadConfig("/some/path/deck.md")
	want := filepath.Join(xdgDataHome(), "flash", "deck.db")
	if cfg.DB != want {
		t.Errorf("DB = %q, want %q", cfg.DB, want)
	}
}

func TestLoadConfigEnvVars(t *testing.T) {
	t.Setenv("FLASH_OLLAMA_URL", "http://custom-ollama:11434/api/chat")
	t.Setenv("FLASH_OLLAMA_USER", "user1")
	t.Setenv("FLASH_OLLAMA_PASS", "pass1")
	t.Setenv("FLASH_OLLAMA_MODEL", "llama3")
	t.Setenv("FLASH_DB", "/env/db.db")
	t.Setenv("FLASH_MAX_INTERVAL", "30d")
	t.Setenv("FLASH_RETENTION", "0.85")
	t.Setenv("FLASH_SERVE_PORT", "9999")
	t.Setenv("FLASH_SERVE_TOKEN", "tok123")
	t.Setenv("FLASH_REMOTE_PORT", "8443")
	t.Setenv("FLASH_REMOTE_TOKEN", "remtok")

	cfg := loadConfig("")

	if cfg.OllamaURL != "http://custom-ollama:11434/api/chat" {
		t.Errorf("OllamaURL = %q", cfg.OllamaURL)
	}
	if cfg.Username != "user1" {
		t.Errorf("Username = %q", cfg.Username)
	}
	if cfg.Password != "pass1" {
		t.Errorf("Password = %q", cfg.Password)
	}
	if cfg.Model != "llama3" {
		t.Errorf("Model = %q", cfg.Model)
	}
	if cfg.DB != "/env/db.db" {
		t.Errorf("DB = %q", cfg.DB)
	}
	if cfg.Params.MaxIntervalDays != 30 {
		t.Errorf("MaxIntervalDays = %v, want 30", cfg.Params.MaxIntervalDays)
	}
	if cfg.Params.Retention != 0.85 {
		t.Errorf("Retention = %v, want 0.85", cfg.Params.Retention)
	}
	if cfg.ServePort != 9999 {
		t.Errorf("ServePort = %d, want 9999", cfg.ServePort)
	}
	if cfg.ServeToken != "tok123" {
		t.Errorf("ServeToken = %q", cfg.ServeToken)
	}
	if cfg.RemotePort != 8443 {
		t.Errorf("RemotePort = %d, want 8443", cfg.RemotePort)
	}
	if cfg.RemoteToken != "remtok" {
		t.Errorf("RemoteToken = %q", cfg.RemoteToken)
	}
}

func TestLoadConfigEnvInvalidValues(t *testing.T) {
	defaults := loadConfig("")

	t.Setenv("FLASH_SERVE_PORT", "not-a-number")
	t.Setenv("FLASH_REMOTE_PORT", "not-a-number")
	t.Setenv("FLASH_MAX_INTERVAL", "not-a-duration")
	t.Setenv("FLASH_RETENTION", "2")

	cfg := loadConfig("")
	if cfg.ServePort != defaults.ServePort {
		t.Errorf("invalid FLASH_SERVE_PORT should keep default %d, got %d", defaults.ServePort, cfg.ServePort)
	}
	if cfg.RemotePort != defaults.RemotePort {
		t.Errorf("invalid FLASH_REMOTE_PORT should keep default %d, got %d", defaults.RemotePort, cfg.RemotePort)
	}
	if cfg.Params != defaults.Params {
		t.Errorf("invalid deck settings should keep defaults %+v, got %+v", defaults.Params, cfg.Params)
	}
}

func TestLoadConfigTOMLFile(t *testing.T) {
	dir := t.TempDir()
	cfgDir := filepath.Join(dir, "flash")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", dir)

	tomlContent := `
ollama_url = "http://toml-ollama/api/chat"
ollama_model = "toml-model"
max_interval = "30d"
working_set = 6
difficulty = "hard"
serve_port = 7777
remote_token = "toml-token"
`
	if err := os.WriteFile(filepath.Join(cfgDir, "flash.cfg"), []byte(tomlContent), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := loadConfig("")

	if cfg.OllamaURL != "http://toml-ollama/api/chat" {
		t.Errorf("OllamaURL = %q", cfg.OllamaURL)
	}
	if cfg.Model != "toml-model" {
		t.Errorf("Model = %q", cfg.Model)
	}
	if cfg.Params.MaxIntervalDays != 30 || cfg.Params.WorkingSet != 6 || cfg.Params.Difficulty != 7 {
		t.Errorf("Params = %+v, want max_interval 30d, working_set 6, difficulty 7", cfg.Params)
	}
	if cfg.ServePort != 7777 {
		t.Errorf("ServePort = %d, want 7777", cfg.ServePort)
	}
	if cfg.RemoteToken != "toml-token" {
		t.Errorf("RemoteToken = %q", cfg.RemoteToken)
	}
}

func TestLoadConfigEnvOverridesToml(t *testing.T) {
	dir := t.TempDir()
	cfgDir := filepath.Join(dir, "flash")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", dir)

	if err := os.WriteFile(filepath.Join(cfgDir, "flash.cfg"), []byte(`ollama_url = "http://toml/api/chat"`), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Setenv("FLASH_OLLAMA_URL", "http://env/api/chat")

	cfg := loadConfig("")
	if cfg.OllamaURL != "http://env/api/chat" {
		t.Errorf("env should override TOML: OllamaURL = %q", cfg.OllamaURL)
	}
}

func TestLoadConfigEnvDBOverride(t *testing.T) {
	t.Setenv("FLASH_DB", "/env/db.db")
	cfg := loadConfig("deck.md")
	if cfg.DB != "/env/db.db" {
		t.Errorf("env FLASH_DB should override XDG fallback: DB = %q", cfg.DB)
	}
}

func TestParamsSet(t *testing.T) {
	p := flash.DefaultParams()
	for _, kv := range [][2]string{{"retention", "0.8"}, {"working_set", "5"}, {"criterion", "2"}, {"max_interval", "6mo"}, {"difficulty", "easy"}} {
		if err := p.Set(kv[0], kv[1]); err != nil {
			t.Fatalf("set %s=%s: %v", kv[0], kv[1], err)
		}
	}
	want := flash.Params{Retention: 0.8, WorkingSet: 5, Criterion: 2, MaxIntervalDays: 180, Difficulty: 3}
	if p != want {
		t.Errorf("params = %+v, want %+v", p, want)
	}
	for _, kv := range [][2]string{{"retention", "0.5"}, {"working_set", "0"}, {"criterion", "9"}, {"max_interval", "2h"}, {"difficulty", "brutal"}, {"pace", "7d"}} {
		if err := p.Set(kv[0], kv[1]); err == nil {
			t.Errorf("set %s=%s: expected an error", kv[0], kv[1])
		}
	}
	if flash.DefaultParams() != flash.DefaultParams() {
		t.Error("zero params should fill with defaults")
	}
}
