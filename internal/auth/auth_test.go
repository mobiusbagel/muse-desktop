package auth

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnsureTokenCreatesThenReuses(t *testing.T) {
	dir := t.TempDir()
	token, err := EnsureToken(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(token) != 64 {
		t.Errorf("token length = %d, want 64 hex chars", len(token))
	}
	data, err := os.ReadFile(filepath.Join(dir, TokenFileName))
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(data)) != token {
		t.Error("stored token differs from returned token")
	}
	again, err := EnsureToken(dir)
	if err != nil {
		t.Fatal(err)
	}
	if again != token {
		t.Error("second EnsureToken should reuse the stored token")
	}
}

func TestEnsureTokenRegeneratesShortFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, TokenFileName), []byte("short\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	token, err := EnsureToken(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(token) != 64 {
		t.Errorf("short stored token should be replaced; got length %d", len(token))
	}
}

func TestEnsureTokenKeepsLongExisting(t *testing.T) {
	dir := t.TempDir()
	existing := strings.Repeat("ab", 32)
	if err := os.WriteFile(filepath.Join(dir, TokenFileName), []byte(existing+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	token, err := EnsureToken(dir)
	if err != nil {
		t.Fatal(err)
	}
	if token != existing {
		t.Error("existing >=32-char token must be preserved (migration path)")
	}
}

func TestMatches(t *testing.T) {
	if !Matches("secret-token", "secret-token") {
		t.Error("identical tokens should match")
	}
	if Matches("secret-token", "secret-tokem") {
		t.Error("different tokens must not match")
	}
	if Matches("short", "short-but-longer") {
		t.Error("different lengths must not match")
	}
	if Matches("", "") {
		t.Error("empty tokens must not match")
	}
}
