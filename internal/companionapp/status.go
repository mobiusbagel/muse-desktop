package companionapp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"musebridge/internal/audit"
)

// ReadStatusSnapshot reads the service's bridge-status.json from
// the data directory. A missing or unparsable file yields the zero
// snapshot (the tray renders that as "no requests yet").
func ReadStatusSnapshot(dataDir string) audit.Snapshot {
	data, err := os.ReadFile(filepath.Join(dataDir, audit.StatusFileName))
	if err != nil {
		return audit.Snapshot{}
	}
	var snap audit.Snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return audit.Snapshot{}
	}
	return snap
}

// TrayStatus is the tray's rendered state: a headline for the
// tooltip and the detail lines for the menu.
type TrayStatus struct {
	ServiceUp bool
	Headline  string
	LastLine  string
	CountLine string
}

// SummarizeStatus shapes the tray's status text from the pipe
// connection state and the service's status snapshot. Pure, so
// the wording is testable off Windows.
//
// serviceUp means "the companion is connected to the service over
// the pipe" — the strongest signal available from the companion's
// seat. The last-request timestamp comes from the service's own
// bridge-status.json, so a connected companion whose snapshot is
// stale still shows the service's last sign of life.
func SummarizeStatus(serviceUp bool, snap audit.Snapshot, version string) TrayStatus {
	st := TrayStatus{ServiceUp: serviceUp}
	if serviceUp {
		st.Headline = "Muse Bridge " + version + " — service up"
	} else {
		st.Headline = "Muse Bridge " + version + " — service down"
	}
	if snap.LastRequestAt == "" {
		st.LastLine = "Last request: none yet"
	} else {
		st.LastLine = "Last request: " + formatStatusTime(snap.LastRequestAt)
		if snap.LastRPCMethod != "" {
			st.LastLine += " (" + snap.LastRPCMethod + ")"
		}
	}
	st.CountLine = "Requests served: " + strconv.FormatInt(snap.TotalRequests, 10)
	return st
}

// formatStatusTime renders the snapshot's ISO timestamp as a
// local clock time for the tray; an unparsable value passes
// through unchanged rather than vanishing.
func formatStatusTime(iso string) string {
	t, err := time.Parse("2006-01-02T15:04:05.000Z07:00", iso)
	if err != nil {
		// The service writes millisecond ISO; tolerate the
		// fraction-less shape too.
		t, err = time.Parse(time.RFC3339, iso)
		if err != nil {
			return iso
		}
	}
	return t.Local().Format("Jan 2, 3:04:05 PM")
}
