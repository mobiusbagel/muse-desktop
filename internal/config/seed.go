package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Legacy settings seeding (milestone 3).
//
// 0.8.x kept the assistant folder and the remote-access switch in
// settings.json in this same data directory. On the first 1.0
// start, if config.toml does not exist yet but settings.json does,
// the two startup values carry over into a seeded config.toml —
// the 1.0 analogue of 0.8.x's own copy-only userData migration.
// settings.json itself is left untouched. The policy half needs no
// seeding: the shipped defaults already equal 0.8.x's effective
// end state (everything allow, chrome.eval allowlist-gated), and
// the 0.8.x eval allowlist lived in Settings, not in a file the
// migration can read.

// legacySettings is the subset of 0.8.x's settings.json the seed
// reads.
type legacySettings struct {
	AssistantFolder    string `json:"assistantFolder"`
	BridgeRemoteAccess *bool  `json:"bridgeRemoteAccess"`
}

// SeededFileText renders the default config.toml with the two
// startup values set explicitly. It is built from DefaultFileText
// by anchored replacement so the comments and policy stay identical
// to the shipped default; the result is round-trip tested through
// the real parser.
func SeededFileText(assistantFolder string, remoteAccess bool) string {
	text := DefaultFileText()
	text = strings.Replace(text,
		"remote_access = true",
		"remote_access = "+strconv.FormatBool(remoteAccess), 1)
	if strings.TrimSpace(assistantFolder) != "" {
		text = strings.Replace(text,
			`# assistant_folder = "C:\\Users\\you\\Muse"`,
			"assistant_folder = "+strconv.Quote(assistantFolder), 1)
	}
	return text
}

// seedFromLegacy writes a seeded config.toml when settings.json
// exists in dataDir. It reports whether a seed file was written.
// A missing or corrupt settings.json is not an error — the caller
// falls back to the plain default.
func seedFromLegacy(dataDir string) (bool, error) {
	raw, err := os.ReadFile(filepath.Join(dataDir, "settings.json"))
	if err != nil {
		return false, nil
	}
	var legacy legacySettings
	if err := json.Unmarshal(raw, &legacy); err != nil {
		return false, nil
	}
	remote := true // the shipped default; settings.json only overrides when present
	if legacy.BridgeRemoteAccess != nil {
		remote = *legacy.BridgeRemoteAccess
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return false, err
	}
	text := SeededFileText(legacy.AssistantFolder, remote)
	if err := os.WriteFile(FilePath(dataDir), []byte(text), 0o644); err != nil {
		return false, err
	}
	return true, nil
}
