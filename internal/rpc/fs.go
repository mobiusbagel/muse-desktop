package rpc

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"musebridge/internal/audit"
)

// MaxReadBytes is fs.read's hard cap: 1 MB (0.8.x MAX_READ_BYTES).
const MaxReadBytes = 1024 * 1024

const auditCommandCapChars = 500

// listEntry is one fs.list entry. Size is files-only; timestamps
// are stat'd for every entry (0.5.9) — nil when the stat fails.
type listEntry struct {
	Name       string  `json:"name"`
	Type       string  `json:"type"`
	Size       *int64  `json:"size"`
	CreatedAt  *string `json:"createdAt"`
	ModifiedAt *string `json:"modifiedAt"`
}

type listResult struct {
	Path    string      `json:"path"`
	Entries []listEntry `json:"entries"`
}

// fsList ports 0.8.x: entry type from the directory entry itself
// (no symlink following), size/timestamps from a following stat.
func fsList(target string) (any, error) {
	entries, err := os.ReadDir(target)
	if err != nil {
		return nil, &Error{Code: "tool_failed", Message: err.Error()}
	}
	list := make([]listEntry, 0, len(entries))
	for _, entry := range entries {
		item := listEntry{Name: entry.Name(), Type: "other", Size: nil, CreatedAt: nil, ModifiedAt: nil}
		if entry.IsDir() {
			item.Type = "directory"
		} else if entry.Type().IsRegular() {
			item.Type = "file"
		}
		if stat, err := os.Stat(filepath.Join(target, entry.Name())); err == nil {
			if entry.Type().IsRegular() {
				size := stat.Size()
				item.Size = &size
			}
			created := audit.ISO(birthTime(stat))
			modified := audit.ISO(stat.ModTime())
			item.CreatedAt = &created
			item.ModifiedAt = &modified
		}
		// Vanished mid-listing: size and timestamps stay null.
		list = append(list, item)
	}
	// 0.8.x sorted with localeCompare; approximate with a
	// case-insensitive primary key and a byte-wise tie-break.
	sort.SliceStable(list, func(i, j int) bool {
		li, lj := strings.ToLower(list[i].Name), strings.ToLower(list[j].Name)
		if li != lj {
			return li < lj
		}
		return list[i].Name < list[j].Name
	})
	return listResult{Path: target, Entries: list}, nil
}

type readResult struct {
	Path    string `json:"path"`
	Size    int64  `json:"size"`
	Content string `json:"content"`
}

// fsRead ports 0.8.x: files only, 1 MB cap, UTF-8 text.
func fsRead(target string) (any, error) {
	stat, err := os.Stat(target)
	if err != nil {
		return nil, &Error{Code: "tool_failed", Message: err.Error()}
	}
	if !stat.Mode().IsRegular() {
		return nil, errf("invalid_params", "Not a file: %s", target)
	}
	if stat.Size() > MaxReadBytes {
		return nil, errf("too_large",
			"File is %d bytes; fs.read is capped at %d bytes (1 MB).", stat.Size(), MaxReadBytes)
	}
	data, err := os.ReadFile(target)
	if err != nil {
		return nil, &Error{Code: "tool_failed", Message: err.Error()}
	}
	return readResult{Path: target, Size: stat.Size(), Content: string(data)}, nil
}

type writeResult struct {
	Path  string `json:"path"`
	Bytes int    `json:"bytes"`
}

// fsWrite ports 0.8.x: parent folders are created (the target was
// scope-checked before this runs), content written as UTF-8.
func fsWrite(target, content string) (any, error) {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return nil, &Error{Code: "tool_failed", Message: err.Error()}
	}
	if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
		return nil, &Error{Code: "tool_failed", Message: err.Error()}
	}
	return writeResult{Path: target, Bytes: len([]byte(content))}, nil
}
