package companionapp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"musebridge/internal/audit"
)

func TestSummarizeStatus(t *testing.T) {
	down := SummarizeStatus(false, audit.Snapshot{}, "1.0.0")
	if down.ServiceUp || !strings.Contains(down.Headline, "service down") {
		t.Fatalf("down: %+v", down)
	}
	if down.LastLine != "Last request: none yet" {
		t.Fatalf("down last line: %q", down.LastLine)
	}
	up := SummarizeStatus(true, audit.Snapshot{
		LastRequestAt: "2026-12-29T06:15:30.000Z",
		TotalRequests: 42,
		LastRPCMethod: "chrome.snapshot",
	}, "1.0.0")
	if !up.ServiceUp || !strings.Contains(up.Headline, "service up") {
		t.Fatalf("up: %+v", up)
	}
	if !strings.Contains(up.LastLine, "(chrome.snapshot)") || !strings.Contains(up.LastLine, "Last request: ") {
		t.Fatalf("up last line: %q", up.LastLine)
	}
	if up.CountLine != "Requests served: 42" {
		t.Fatalf("count line: %q", up.CountLine)
	}
}

func TestReadStatusSnapshot(t *testing.T) {
	dir := t.TempDir()
	if snap := ReadStatusSnapshot(dir); snap.TotalRequests != 0 || snap.LastRequestAt != "" {
		t.Fatalf("missing file should give zero snapshot: %+v", snap)
	}
	content := `{"lastRequestAt":"2026-12-29T06:15:30.000Z","totalRequests":7,"lastRpcMethod":"fs.list"}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, audit.StatusFileName), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	snap := ReadStatusSnapshot(dir)
	if snap.TotalRequests != 7 || snap.LastRPCMethod != "fs.list" || snap.LastRequestAt == "" {
		t.Fatalf("snapshot: %+v", snap)
	}
	if err := os.WriteFile(filepath.Join(dir, audit.StatusFileName), []byte("{nope"), 0o644); err != nil {
		t.Fatal(err)
	}
	if snap := ReadStatusSnapshot(dir); snap.TotalRequests != 0 {
		t.Fatalf("corrupt file should give zero snapshot: %+v", snap)
	}
}
