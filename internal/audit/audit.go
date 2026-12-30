// Package audit owns the bridge's on-disk records:
//
//   - bridge-audit.log: one JSON line per /rpc call — timestamp,
//     method, a summary of the params (paths and write sizes, never
//     file contents; the deliberate exception is shell.run /
//     chrome.eval, whose summary IS the capped command/expression),
//     the policy decision, and the outcome. Same shape as 0.8.x.
//   - bridge-connections.log: one JSON line per HTTP request —
//     the 1.0 outage diagnostic. It answers "did any request even
//     arrive?" without the RPC layer being involved.
//   - bridge-status.json: a tiny live status snapshot (last request
//     received at, counts) that the session companion's tray reads.
//
// All writes are best effort: a failed write is reported to stderr
// and swallowed — logging must never break a tool call (the 0.8.x
// rule, carried forward).
package audit

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// AuditFileName is the audit log's name inside the data directory
// (unchanged from 0.8.x, so the old log carries over in place).
const AuditFileName = "bridge-audit.log"

// ConnFileName is the connection log's name inside the data directory.
const ConnFileName = "bridge-connections.log"

// StatusFileName is the live status snapshot's name.
const StatusFileName = "bridge-status.json"

// ISO formats a timestamp the way 0.8.x's Date#toISOString did:
// UTC, millisecond precision, trailing Z.
func ISO(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.000Z07:00")
}

// Entry is one audit-log line. Method is nil for rejected-token
// calls and app events, as in 0.8.x.
type Entry struct {
	Ts       string         `json:"ts"`
	Method   any            `json:"method"`
	Params   map[string]any `json:"params"`
	Decision string         `json:"decision"`
	Outcome  string         `json:"outcome"`
	Error    string         `json:"error,omitempty"`
}

// ConnEntry is one connection-log line: a single HTTP request as
// the transport saw it.
type ConnEntry struct {
	Ts        string `json:"ts"`
	Remote    string `json:"remote"`
	Method    string `json:"method"`
	Path      string `json:"path"`
	RPCMethod string `json:"rpcMethod,omitempty"`
	Auth      string `json:"auth"` // "open" | "ok" | "rejected"
	Status    int    `json:"status"`
}

func appendLine(dataDir, name string, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[audit] could not encode entry: %v\n", err)
		return
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "[audit] could not create data dir: %v\n", err)
		return
	}
	f, err := os.OpenFile(filepath.Join(dataDir, name), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[audit] could not open %s: %v\n", name, err)
		return
	}
	defer f.Close()
	if _, err := f.Write(append(data, '\n')); err != nil {
		fmt.Fprintf(os.Stderr, "[audit] could not append to %s: %v\n", name, err)
	}
}

// AppendAudit appends one entry to bridge-audit.log.
func AppendAudit(dataDir string, e Entry) {
	if e.Ts == "" {
		e.Ts = ISO(time.Now())
	}
	if e.Params == nil {
		e.Params = map[string]any{}
	}
	appendLine(dataDir, AuditFileName, e)
}

// AppendConn appends one entry to bridge-connections.log.
func AppendConn(dataDir string, e ConnEntry) {
	if e.Ts == "" {
		e.Ts = ISO(time.Now())
	}
	appendLine(dataDir, ConnFileName, e)
}

// Status is the live request tracker behind bridge-status.json —
// the companion tray's "last request received at" source.
type Status struct {
	mu            sync.Mutex
	LastRequestAt time.Time
	TotalRequests int64
	LastRPCMethod string
}

// Snapshot is the JSON written to bridge-status.json.
type Snapshot struct {
	LastRequestAt string `json:"lastRequestAt,omitempty"`
	TotalRequests int64  `json:"totalRequests"`
	LastRPCMethod string `json:"lastRpcMethod,omitempty"`
}

// Record notes one received HTTP request and rewrites the status
// file (best effort).
func (s *Status) Record(dataDir string, rpcMethod string) {
	s.mu.Lock()
	s.LastRequestAt = time.Now()
	s.TotalRequests++
	if rpcMethod != "" {
		s.LastRPCMethod = rpcMethod
	}
	snap := Snapshot{TotalRequests: s.TotalRequests, LastRPCMethod: s.LastRPCMethod}
	if !s.LastRequestAt.IsZero() {
		snap.LastRequestAt = ISO(s.LastRequestAt)
	}
	s.mu.Unlock()

	data, err := json.Marshal(snap)
	if err != nil {
		return
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return
	}
	_ = os.WriteFile(filepath.Join(dataDir, StatusFileName), append(data, '\n'), 0o644)
}
