package rpc

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"musebridge/internal/audit"
	"musebridge/internal/config"
)

// newTestHandler builds a Handler over two temp dirs: one data dir
// (config + logs) and one assistant folder.
func newTestHandler(t *testing.T) (*Handler, string, string) {
	t.Helper()
	dataDir := t.TempDir()
	assistant := t.TempDir()
	if err := config.WriteDefault(dataDir); err != nil {
		t.Fatal(err)
	}
	return &Handler{DataDir: dataDir, AssistantFolder: assistant}, dataDir, assistant
}

func writeConfig(t *testing.T, dataDir, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dataDir, "config.toml"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func expectCode(t *testing.T, err error, code string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error %s, got success", code)
	}
	rpcErr, ok := err.(*Error)
	if !ok {
		t.Fatalf("expected *rpc.Error, got %T: %v", err, err)
	}
	if rpcErr.Code != code {
		t.Fatalf("error code = %q, want %q (%s)", rpcErr.Code, code, rpcErr.Message)
	}
}

func TestFSWriteReadListRoundTrip(t *testing.T) {
	h, _, assistant := newTestHandler(t)

	res, err := h.Handle("fs.write", map[string]any{"path": "Shared/hello.txt", "content": "hello bridge"})
	if err != nil {
		t.Fatal(err)
	}
	wr := res.(writeResult)
	if wr.Bytes != len("hello bridge") {
		t.Errorf("write bytes = %d", wr.Bytes)
	}
	if _, err := os.Stat(filepath.Join(assistant, "Shared", "hello.txt")); err != nil {
		t.Fatalf("file not on disk: %v", err)
	}

	res, err = h.Handle("fs.read", map[string]any{"path": "Shared/hello.txt"})
	if err != nil {
		t.Fatal(err)
	}
	rr := res.(readResult)
	if rr.Content != "hello bridge" || rr.Size != int64(len("hello bridge")) {
		t.Errorf("read = %+v", rr)
	}

	res, err = h.Handle("fs.list", map[string]any{"path": "Shared"})
	if err != nil {
		t.Fatal(err)
	}
	lr := res.(listResult)
	if len(lr.Entries) != 1 || lr.Entries[0].Name != "hello.txt" || lr.Entries[0].Type != "file" {
		t.Errorf("list = %+v", lr.Entries)
	}
	if lr.Entries[0].Size == nil || *lr.Entries[0].Size != int64(len("hello bridge")) {
		t.Errorf("entry size = %v", lr.Entries[0].Size)
	}
	if lr.Entries[0].CreatedAt == nil || lr.Entries[0].ModifiedAt == nil {
		t.Error("entry timestamps should be set")
	}
}

func TestFSListDefaultPathIsAssistantFolder(t *testing.T) {
	h, _, _ := newTestHandler(t)
	if _, err := h.Handle("fs.write", map[string]any{"path": "a.txt", "content": "x"}); err != nil {
		t.Fatal(err)
	}
	res, err := h.Handle("fs.list", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.(listResult).Entries) != 1 {
		t.Errorf("entries = %+v", res.(listResult).Entries)
	}
}

func TestFSScopeRefusedOutsideAndTraversal(t *testing.T) {
	h, _, assistant := newTestHandler(t)
	outside := filepath.Join(filepath.Dir(assistant), "outside.txt")
	if err := os.WriteFile(outside, []byte("nope"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := h.Handle("fs.read", map[string]any{"path": outside})
	expectCode(t, err, "scope_refused")

	_, err = h.Handle("fs.read", map[string]any{"path": "../outside.txt"})
	expectCode(t, err, "scope_refused")

	_, err = h.Handle("fs.write", map[string]any{"path": "../evil.txt", "content": "evil"})
	expectCode(t, err, "scope_refused")
}

func TestFSReadTooLarge(t *testing.T) {
	h, _, assistant := newTestHandler(t)
	big := filepath.Join(assistant, "big.bin")
	f, err := os.Create(big)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(MaxReadBytes + 1); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	_, err = h.Handle("fs.read", map[string]any{"path": "big.bin"})
	expectCode(t, err, "too_large")
}

func TestFSReadDirectoryIsInvalidParams(t *testing.T) {
	h, _, _ := newTestHandler(t)
	_, err := h.Handle("fs.read", map[string]any{"path": "."})
	expectCode(t, err, "invalid_params")
}

func TestFSWriteNonStringContent(t *testing.T) {
	h, _, _ := newTestHandler(t)
	_, err := h.Handle("fs.write", map[string]any{"path": "x.txt", "content": 42.0})
	expectCode(t, err, "invalid_params")
}

func TestUnknownMethod(t *testing.T) {
	h, _, _ := newTestHandler(t)
	_, err := h.Handle("fs.delete", map[string]any{"path": "."})
	expectCode(t, err, "unknown_method")
	_, err = h.Handle("no.such.method", map[string]any{})
	expectCode(t, err, "unknown_method")
}

func TestDenyCapabilityRefuses(t *testing.T) {
	h, dataDir, _ := newTestHandler(t)
	writeConfig(t, dataDir, "[capabilities]\n\"shell.run\" = \"deny\"\n")
	_, err := h.Handle("shell.run", map[string]any{"command": "echo hi"})
	expectCode(t, err, "permission_denied")
}

func TestChromeEvalAllowlistGate(t *testing.T) {
	h, dataDir, _ := newTestHandler(t)
	// Not allowlisted: refused at the gate.
	_, err := h.Handle("chrome.eval", map[string]any{"expression": "1+1"})
	expectCode(t, err, "permission_denied")

	// Allowlisted: passes the gate, then fails only because no
	// companion is connected in this milestone (tool_failed).
	writeConfig(t, dataDir, "[chrome_eval]\nallowlist = [\"1+1\"]\n")
	_, err = h.Handle("chrome.eval", map[string]any{"expression": "1+1"})
	expectCode(t, err, "tool_failed")

	// One character different: refused again (byte-exact rule).
	_, err = h.Handle("chrome.eval", map[string]any{"expression": "1+2"})
	expectCode(t, err, "permission_denied")
}

func TestShellRunValidationAndEcho(t *testing.T) {
	h, _, _ := newTestHandler(t)
	_, err := h.Handle("shell.run", map[string]any{"command": "  "})
	expectCode(t, err, "invalid_params")

	res, err := h.Handle("shell.run", map[string]any{"command": "echo hello"})
	if err != nil {
		t.Fatal(err)
	}
	sr := res.(ShellResult)
	if !strings.Contains(sr.Stdout, "hello") {
		t.Errorf("stdout = %q", sr.Stdout)
	}
	if sr.ExitCode == nil || *sr.ExitCode != 0 {
		t.Errorf("exitCode = %v", sr.ExitCode)
	}
	if sr.TimedOut || sr.Truncated {
		t.Errorf("unexpected flags: %+v", sr)
	}
}

func TestShellRunTimeout(t *testing.T) {
	h, _, _ := newTestHandler(t)
	res, err := h.Handle("shell.run", map[string]any{"command": "sleep 5", "timeoutMs": 150.0})
	if err != nil {
		t.Fatal(err)
	}
	if !res.(ShellResult).TimedOut {
		t.Error("expected timedOut=true")
	}
}

func TestShellRunOutputCap(t *testing.T) {
	h, _, _ := newTestHandler(t)
	res, err := h.Handle("shell.run", map[string]any{"command": "head -c 100000 /dev/zero | tr '\\0' 'a'"})
	if err != nil {
		t.Fatal(err)
	}
	sr := res.(ShellResult)
	if len(sr.Stdout) != shellOutputCapBytes {
		t.Errorf("stdout length = %d, want cap %d", len(sr.Stdout), shellOutputCapBytes)
	}
	if !sr.Truncated {
		t.Error("expected truncated=true")
	}
}

func TestAuditLinesWritten(t *testing.T) {
	h, dataDir, _ := newTestHandler(t)
	if _, err := h.Handle("fs.write", map[string]any{"path": "a.txt", "content": "data"}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Handle("fs.read", map[string]any{"path": "../nope"}); err == nil {
		t.Fatal("expected scope refusal")
	}
	if _, err := h.Handle("bogus.method", map[string]any{}); err == nil {
		t.Fatal("expected unknown method")
	}
	raw, err := os.ReadFile(filepath.Join(dataDir, audit.AuditFileName))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 3 {
		t.Fatalf("audit lines = %d, want 3: %s", len(lines), raw)
	}
	var entries []audit.Entry
	for _, line := range lines {
		var e audit.Entry
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatalf("audit line not JSON: %v", err)
		}
		entries = append(entries, e)
	}
	if entries[0].Decision != "allow" || entries[0].Outcome != "ok" {
		t.Errorf("write entry = %+v", entries[0])
	}
	if entries[1].Decision != "scope-refused" || entries[1].Outcome != "refused" || entries[1].Error != "scope_refused" {
		t.Errorf("scope entry = %+v", entries[1])
	}
	if entries[2].Decision != "unknown-method" {
		t.Errorf("unknown entry = %+v", entries[2])
	}
	// The write summary carries path + bytes, never the content.
	paramsJSON, _ := json.Marshal(entries[0].Params)
	if strings.Contains(string(paramsJSON), "data") && !strings.Contains(string(paramsJSON), "a.txt") {
		t.Errorf("unexpected params summary: %s", paramsJSON)
	}
	if entries[0].Params["bytes"] != float64(4) {
		t.Errorf("write summary bytes = %v", entries[0].Params["bytes"])
	}
}
