package bridge

import (
	"io/fs"
	"path/filepath"
)

// FolderSizeBytes walks root and sums file sizes; unreadable
// entries are skipped rather than failing the walk (0.8.x's
// folderSizeBytes behavior).
func FolderSizeBytes(root string) int64 {
	var total int64
	_ = filepath.WalkDir(root, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total
}

// StorageInfo builds the /storage payload: {folder, usedBytes}.
func StorageInfo(assistantFolder string) map[string]any {
	return map[string]any{
		"folder":    assistantFolder,
		"usedBytes": FolderSizeBytes(assistantFolder),
	}
}
