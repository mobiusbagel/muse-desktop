// Package auth owns the per-install bridge token — the same scheme
// as 0.8.x: a random token in bridge-token.txt inside the data
// directory, required as the X-Bridge-Token header on /rpc and
// /storage. /health stays open.
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
)

// TokenFileName is the token file's name inside the data directory
// (unchanged from 0.8.x, so an existing install's token carries
// over in place).
const TokenFileName = "bridge-token.txt"

// FilePath is the token file inside a data directory.
func FilePath(dataDir string) string { return filepath.Join(dataDir, TokenFileName) }

// EnsureToken returns the existing token, or generates and stores a
// new one (32 random bytes, hex). An existing file whose trimmed
// contents are at least 32 characters is kept as-is.
func EnsureToken(dataDir string) (string, error) {
	file := FilePath(dataDir)
	if data, err := os.ReadFile(file); err == nil {
		if existing := strings.TrimSpace(string(data)); len(existing) >= 32 {
			return existing, nil
		}
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	token := hex.EncodeToString(buf)
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return "", err
	}
	// 0600: only the owning user can read it (best effort on Windows).
	if err := os.WriteFile(file, []byte(token+"\n"), 0o600); err != nil {
		return "", err
	}
	return token, nil
}

// Matches reports whether provided equals expected, in constant
// time. Non-matching lengths never match.
func Matches(provided, expected string) bool {
	if len(provided) != len(expected) || len(expected) == 0 {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) == 1
}
