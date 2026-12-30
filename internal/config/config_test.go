package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultsMatchShippedState(t *testing.T) {
	cfg := defaults()
	if !cfg.RemoteAccess {
		t.Error("default remote_access should be true (Yeti's effective state)")
	}
	for _, cap := range Capabilities {
		want := ModeAllow
		if cap == "chrome.eval" {
			want = ModeAllowlist
		}
		if got := cfg.EffectiveMode(cap); got != want {
			t.Errorf("default mode for %s = %q, want %q", cap, got, want)
		}
	}
}

func TestParseOverrides(t *testing.T) {
	cfg, err := parse([]byte(`
approved_folders = ["D:\\Extra"]

[bridge]
remote_access = false
assistant_folder = "D:\\Bridge\\Muse"

[capabilities]
"shell.run" = "deny"
"fs.read" = "allow"

[chrome_eval]
allowlist = ["1+1"]
`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.RemoteAccess {
		t.Error("remote_access override not applied")
	}
	if cfg.AssistantFolder != "D:\\Bridge\\Muse" {
		t.Errorf("assistant_folder = %q", cfg.AssistantFolder)
	}
	if got := cfg.EffectiveMode("shell.run"); got != ModeDeny {
		t.Errorf("shell.run mode = %q, want deny", got)
	}
	if got := cfg.EffectiveMode("fs.write"); got != ModeAllow {
		t.Errorf("unset capability fs.write = %q, want default allow", got)
	}
	if len(cfg.ApprovedFolders) != 1 || cfg.ApprovedFolders[0] != "D:\\Extra" {
		t.Errorf("approved folders = %v", cfg.ApprovedFolders)
	}
	if !cfg.IsChromeEvalAllowed("1+1") {
		t.Error("allowlisted expression not recognized")
	}
}

func TestEvalAllowCoercedToAllowlist(t *testing.T) {
	cfg, err := parse([]byte("[capabilities]\n\"chrome.eval\" = \"allow\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.EffectiveMode("chrome.eval"); got != ModeAllowlist {
		t.Errorf("chrome.eval \"allow\" resolved to %q, want allowlist (coercion)", got)
	}
}

func TestUnknownModeFailsClosed(t *testing.T) {
	cfg, err := parse([]byte("[capabilities]\n\"shell.run\" = \"ask\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.EffectiveMode("shell.run"); got != ModeDeny {
		t.Errorf("\"ask\" resolved to %q, want deny (no prompts in 1.0)", got)
	}
}

func TestAllowlistIsByteExact(t *testing.T) {
	cfg := defaults()
	cfg.ChromeEvalAllowlist = []string{"alert(1)"}
	if cfg.IsChromeEvalAllowed("alert(1) ") {
		t.Error("trailing-space variant must not match")
	}
	if cfg.IsChromeEvalAllowed("Alert(1)") {
		t.Error("case variant must not match")
	}
	if !cfg.IsChromeEvalAllowed("alert(1)") {
		t.Error("exact entry must match")
	}
}

func TestShippedDefaultFileParses(t *testing.T) {
	cfg, err := parse([]byte(DefaultFileText()))
	if err != nil {
		t.Fatalf("shipped default config.toml does not parse: %v", err)
	}
	if !cfg.RemoteAccess {
		t.Error("shipped default should have remote_access = true")
	}
	for _, cap := range Capabilities {
		want := ModeAllow
		if cap == "chrome.eval" {
			want = ModeAllowlist
		}
		if got := cfg.EffectiveMode(cap); got != want {
			t.Errorf("shipped default %s = %q, want %q", cap, got, want)
		}
	}
	if len(cfg.ApprovedFolders) != 0 {
		t.Errorf("shipped default approved_folders = %v, want empty", cfg.ApprovedFolders)
	}
}

func TestLoadStartupWritesDefaultFile(t *testing.T) {
	dir := t.TempDir()
	cfg, err := LoadStartup(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.EffectiveMode("shell.run") != ModeAllow {
		t.Error("fresh default config should allow shell.run")
	}
	data, err := os.ReadFile(filepath.Join(dir, "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "[capabilities]") {
		t.Error("written default file lacks the capabilities section")
	}
	// And the written file parses back to the same effective state.
	cfg2 := LoadPolicy(dir)
	if cfg2.EffectiveMode("chrome.eval") != ModeAllowlist {
		t.Error("round-tripped config lost the eval allowlist mode")
	}
}

func TestCorruptConfigFallsBackToDefaults(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte("this is = = not toml [[["), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := LoadPolicy(dir)
	if cfg.EffectiveMode("shell.run") != ModeAllow {
		t.Error("corrupt config should fall back to defaults")
	}
}
