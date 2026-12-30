package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveDataDirPrecedence(t *testing.T) {
	base := filepath.Join("base", "cfg")
	joined := filepath.Join(base, "Muse Bridge")
	cases := []struct {
		name   string
		env    string
		pinned string
		want   string
	}{
		{"env beats pin and default", `D:\env-dir`, `C:\Users\k\AppData\Roaming\Muse Bridge`, `D:\env-dir`},
		{"pin beats default", "", `C:\Users\k\AppData\Roaming\Muse Bridge`, `C:\Users\k\AppData\Roaming\Muse Bridge`},
		{"default is user config dir + Muse Bridge", "", "", joined},
	}
	for _, tc := range cases {
		if got := resolveDataDir(tc.env, tc.pinned, base); got != tc.want {
			t.Errorf("%s: resolveDataDir(%q, %q, %q) = %q, want %q", tc.name, tc.env, tc.pinned, base, got, tc.want)
		}
	}
}

func TestDataDirEnvOverride(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MUSE_BRIDGE_DATA_DIR", dir)
	if got := DataDir(); got != dir {
		t.Errorf("DataDir() with env override = %q, want %q", got, dir)
	}
}

func TestSeededFileTextRoundTrips(t *testing.T) {
	text := SeededFileText(`E:\Kris\Desktop\Muse`, false)
	cfg, err := parse([]byte(text))
	if err != nil {
		t.Fatalf("seeded text does not parse: %v", err)
	}
	if cfg.AssistantFolder != `E:\Kris\Desktop\Muse` {
		t.Errorf("assistant folder = %q, want the seeded path", cfg.AssistantFolder)
	}
	if cfg.RemoteAccess {
		t.Errorf("remote access = true, want seeded false")
	}
	// The policy half must stay the shipped default.
	if cfg.Capabilities["shell.run"] != ModeAllow || cfg.Capabilities["chrome.eval"] != ModeAllowlist {
		t.Errorf("seeded capabilities drifted from defaults: %v", cfg.Capabilities)
	}
}

func TestSeededFileTextDefaults(t *testing.T) {
	// No assistant folder, remote on: identical to the plain default.
	if got, want := SeededFileText("", true), DefaultFileText(); got != want {
		t.Errorf("SeededFileText(\"\", true) differs from DefaultFileText()\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

func TestLoadStartupSeedsFromLegacySettings(t *testing.T) {
	dir := t.TempDir()
	settings := `{"assistantFolder": "E:\\Kris\\Desktop\\Muse", "bridgeRemoteAccess": true, "autoCheckUpdates": true, "startAtLogon": true}`
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(settings), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadStartup(dir)
	if err != nil {
		t.Fatalf("LoadStartup: %v", err)
	}
	if cfg.AssistantFolder != `E:\Kris\Desktop\Muse` {
		t.Errorf("assistant folder = %q, want the legacy value", cfg.AssistantFolder)
	}
	if !cfg.RemoteAccess {
		t.Errorf("remote access = false, want the legacy value true")
	}
	// The seed file now exists and settings.json is untouched.
	if _, err := os.Stat(FilePath(dir)); err != nil {
		t.Errorf("config.toml not written: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if err != nil || string(raw) != settings {
		t.Errorf("settings.json was modified (err=%v)", err)
	}
	// A second load reads the seeded file, not the legacy one:
	// change settings.json and confirm nothing moves.
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"assistantFolder": "C:\\elsewhere"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg2, err := LoadStartup(dir)
	if err != nil {
		t.Fatalf("LoadStartup (second): %v", err)
	}
	if cfg2.AssistantFolder != `E:\Kris\Desktop\Muse` {
		t.Errorf("second load assistant folder = %q, want the seeded value to stick", cfg2.AssistantFolder)
	}
}

func TestLoadStartupIgnoresCorruptLegacySettings(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadStartup(dir)
	if err != nil {
		t.Fatalf("LoadStartup: %v", err)
	}
	if cfg.AssistantFolder != DefaultAssistantFolder() {
		t.Errorf("assistant folder = %q, want default %q", cfg.AssistantFolder, DefaultAssistantFolder())
	}
	if !strings.Contains(string(mustRead(t, FilePath(dir))), "remote_access = true") {
		t.Errorf("default config.toml was not written")
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
