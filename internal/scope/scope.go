// Package scope resolves and confines fs-tool paths, porting
// 0.8.x's rpc.js path scope: a requested path is resolved against
// the assistant folder, canonicalized (symlinks resolved for the
// deepest existing ancestor, so a not-yet-created file's parent
// still counts), and must land inside the assistant folder or an
// approved folder. Windows paths compare case-folded.
package scope

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Canonical returns the canonical comparison form of p: absolute,
// with symlinks resolved for the deepest existing ancestor and the
// not-yet-existing suffix re-appended. Case-folded on Windows.
func Canonical(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		abs = filepath.Clean(p)
	}
	candidate := abs
	var suffix []string
	for {
		if _, err := os.Lstat(candidate); err == nil {
			break
		}
		parent := filepath.Dir(candidate)
		if parent == candidate {
			break
		}
		suffix = append([]string{filepath.Base(candidate)}, suffix...)
		candidate = parent
	}
	real := candidate
	if resolved, err := filepath.EvalSymlinks(candidate); err == nil {
		real = resolved
	}
	joined := real
	if len(suffix) > 0 {
		parts := append([]string{real}, suffix...)
		joined = filepath.Join(parts...)
	}
	if runtime.GOOS == "windows" {
		joined = strings.ToLower(joined)
	}
	return joined
}

// IsInside reports whether child is dir itself or lives underneath
// it. Both must already be canonical.
func IsInside(child, dir string) bool {
	rel, err := filepath.Rel(dir, child)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel))
}

// Resolve turns an RPC path parameter into a canonical absolute
// path: relative paths are taken relative to the assistant folder.
func Resolve(requested, assistantFolder string) string {
	var abs string
	if filepath.IsAbs(requested) {
		abs = filepath.Clean(requested)
	} else {
		abs = filepath.Join(assistantFolder, requested)
	}
	return Canonical(abs)
}

// InScope reports whether a canonical target is inside the
// assistant folder or any approved folder.
func InScope(canonicalTarget, assistantFolder string, approvedFolders []string) bool {
	if IsInside(canonicalTarget, Canonical(assistantFolder)) {
		return true
	}
	for _, root := range approvedFolders {
		if IsInside(canonicalTarget, Canonical(root)) {
			return true
		}
	}
	return false
}
