// Package config owns the Muse Bridge 1.0 configuration: a single
// commented TOML file (config.toml) in the data directory, replacing
// 0.8.x's permissions.json + the bridge-relevant parts of settings.json.
//
// The 1.0 permissions model is config-only — there are NO prompts.
// Each capability is "allow" or "deny"; chrome.eval additionally has
// an "allowlist" mode (its shipped default) where only byte-exact
// expressions listed in the config may run. The config file and the
// bridge token together are the whole security boundary.
//
// The policy half (capabilities, approved folders, eval allowlist) is
// re-read from disk on every RPC call, exactly like 0.8.x's
// loadPolicy, so hand edits take effect without a restart. The
// startup half (assistant folder, remote access) is read once.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

// Capability keys for the 16 RPC methods (screen.list shares
// screen.capture; chrome.status/chrome.close share chrome.launch;
// chrome.click/chrome.press share chrome.act) — same map as 0.8.x.
var Capabilities = []string{
	"fs.list",
	"fs.read",
	"fs.write",
	"shell.run",
	"screen.capture",
	"chrome.launch",
	"chrome.tabs",
	"chrome.navigate",
	"chrome.snapshot",
	"chrome.act",
	"chrome.type",
	"chrome.eval",
}

// Modes a capability may carry in config.toml.
const (
	ModeAllow     = "allow"
	ModeDeny      = "deny"
	ModeAllowlist = "allowlist" // chrome.eval only: exact expressions in the allowlist may run
)

// Config is the fully-resolved configuration.
type Config struct {
	AssistantFolder     string
	RemoteAccess        bool
	Capabilities        map[string]string
	ApprovedFolders     []string
	ChromeEvalAllowlist []string
}

// DefaultCapabilities returns the shipped defaults: today's effective
// state on Yeti — everything allowed, chrome.eval allowlist-gated.
func DefaultCapabilities() map[string]string {
	caps := make(map[string]string, len(Capabilities))
	for _, c := range Capabilities {
		caps[c] = ModeAllow
	}
	caps["chrome.eval"] = ModeAllowlist
	return caps
}

// DefaultAssistantFolder mirrors 0.8.x: %USERPROFILE%\Muse.
func DefaultAssistantFolder() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "Muse"
	}
	return filepath.Join(home, "Muse")
}

func defaults() *Config {
	return &Config{
		AssistantFolder:     DefaultAssistantFolder(),
		RemoteAccess:        true,
		Capabilities:        DefaultCapabilities(),
		ApprovedFolders:     []string{},
		ChromeEvalAllowlist: []string{},
	}
}

// DataDir is defined in datadir.go (shared between the service
// and the companion; the installer pins one directory for both).

// FilePath is the config file inside a data directory.
func FilePath(dataDir string) string { return filepath.Join(dataDir, "config.toml") }

type tomlFile struct {
	Version int `toml:"version"`
	Bridge  struct {
		RemoteAccess    *bool  `toml:"remote_access"`
		AssistantFolder string `toml:"assistant_folder"`
	} `toml:"bridge"`
	Capabilities    map[string]string `toml:"capabilities"`
	ApprovedFolders []string          `toml:"approved_folders"`
	ChromeEval      struct {
		Allowlist []string `toml:"allowlist"`
	} `toml:"chrome_eval"`
}

// parse merges a TOML document over the defaults. Unknown modes are
// kept verbatim here; EffectiveMode fails closed on them.
func parse(data []byte) (*Config, error) {
	cfg := defaults()
	var tf tomlFile
	if err := toml.Unmarshal(data, &tf); err != nil {
		return nil, err
	}
	if tf.Bridge.RemoteAccess != nil {
		cfg.RemoteAccess = *tf.Bridge.RemoteAccess
	}
	if strings.TrimSpace(tf.Bridge.AssistantFolder) != "" {
		cfg.AssistantFolder = tf.Bridge.AssistantFolder
	}
	for k, v := range tf.Capabilities {
		if _, known := cfg.Capabilities[k]; known {
			cfg.Capabilities[k] = strings.ToLower(strings.TrimSpace(v))
		}
	}
	if tf.ApprovedFolders != nil {
		cfg.ApprovedFolders = tf.ApprovedFolders
	}
	if tf.ChromeEval.Allowlist != nil {
		cfg.ChromeEvalAllowlist = tf.ChromeEval.Allowlist
	}
	return cfg, nil
}

// LoadStartup reads the startup configuration. If config.toml does
// not exist, it is seeded from 0.8.x's settings.json when one is
// present (see seed.go) and otherwise written from the commented
// default; the seeded/default file is then parsed like any other.
// A corrupt file falls back to the defaults in memory (the file
// itself is left untouched), mirroring 0.8.x's policy fallback.
func LoadStartup(dataDir string) (*Config, error) {
	file := FilePath(dataDir)
	data, err := os.ReadFile(file)
	if os.IsNotExist(err) {
		seeded, serr := seedFromLegacy(dataDir)
		if serr != nil {
			return nil, fmt.Errorf("seeding config from legacy settings: %w", serr)
		}
		if !seeded {
			if werr := WriteDefault(dataDir); werr != nil {
				return nil, fmt.Errorf("writing default config: %w", werr)
			}
			return defaults(), nil
		}
		data, err = os.ReadFile(file)
		if err != nil {
			return nil, err
		}
	}
	if err != nil {
		return nil, err
	}
	cfg, perr := parse(data)
	if perr != nil {
		fmt.Fprintf(os.Stderr, "[config] could not parse %s; using defaults: %v\n", file, perr)
		return defaults(), nil
	}
	return cfg, nil
}

// LoadPolicy re-reads the policy half of the config for one RPC call.
// Missing or corrupt file → defaults, exactly like LoadStartup.
func LoadPolicy(dataDir string) *Config {
	data, err := os.ReadFile(FilePath(dataDir))
	if err != nil {
		return defaults()
	}
	cfg, perr := parse(data)
	if perr != nil {
		return defaults()
	}
	return cfg
}

// EffectiveMode resolves the mode a call actually runs under:
//   - chrome.eval can never run on a plain capability "allow"
//     (the 0.8.x coercion, carried forward): "allow" means
//     "allowlist" for eval, always.
//   - "allowlist" for any other capability means deny — no list
//     exists for them.
//   - anything unrecognized fails closed to deny (there are no
//     prompts to fall back on in 1.0).
func (c *Config) EffectiveMode(capability string) string {
	mode, ok := c.Capabilities[capability]
	if !ok {
		mode = ModeDeny
	}
	if capability == "chrome.eval" && mode == ModeAllow {
		mode = ModeAllowlist
	}
	switch mode {
	case ModeAllow, ModeDeny:
		return mode
	case ModeAllowlist:
		if capability == "chrome.eval" {
			return ModeAllowlist
		}
		return ModeDeny
	default:
		return ModeDeny
	}
}

// IsChromeEvalAllowed reports whether expression is byte-identical
// to an allowlist entry (the 0.6.1/0.7.0 rule, unchanged).
func (c *Config) IsChromeEvalAllowed(expression string) bool {
	for _, entry := range c.ChromeEvalAllowlist {
		if entry == expression {
			return true
		}
	}
	return false
}

// WriteDefault writes the commented default config.toml.
func WriteDefault(dataDir string) error {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(FilePath(dataDir), []byte(DefaultFileText()), 0o644)
}

// DefaultFileText is the shipped config.toml: fully commented, with
// the effective state Vega and Kris run today.
func DefaultFileText() string {
	return `# Muse Bridge configuration.
#
# This file and the bridge token (bridge-token.txt, in this same
# folder) are the bridge's entire security boundary. There are no
# permission prompts in 1.0: a capability set to "allow" runs
# silently whenever a request carrying the token arrives, a
# capability set to "deny" is refused, and every call is written to
# bridge-audit.log either way. Edit by hand; capability, folder and
# allowlist changes take effect on the very next call (the file is
# re-read per call). Assistant-folder and remote-access changes
# take effect on the next service start.

version = 1

[bridge]
# Also listen on this machine's Tailscale address (100.64.0.0/10),
# not just loopback. Never binds a LAN or public address.
remote_access = true
# The assistant folder: scope for the fs tools and the working
# directory for shell.run. Default is %USERPROFILE%\Muse.
# assistant_folder = "C:\\Users\\you\\Muse"

# Extra folders the fs tools may touch, beyond the assistant
# folder. Absolute paths.
approved_folders = []

# Per-capability policy: "allow" or "deny".
# chrome.eval is special: it has no plain "allow". Its mode is
# "allowlist" — only the exact expressions listed under
# [chrome_eval] below may run. Writing "allow" for chrome.eval is
# treated as "allowlist"; anything unrecognized is treated as
# "deny" (fail closed).
[capabilities]
"fs.list" = "allow"
"fs.read" = "allow"
"fs.write" = "allow"
"shell.run" = "allow"
"screen.capture" = "allow"
"chrome.launch" = "allow"
"chrome.tabs" = "allow"
"chrome.navigate" = "allow"
"chrome.snapshot" = "allow"
"chrome.act" = "allow"
"chrome.type" = "allow"
"chrome.eval" = "allowlist"

# Exact chrome.eval expressions allowed to run without a prompt.
# Byte-identical match: change one character and it is refused.
[chrome_eval]
allowlist = []
`
}
