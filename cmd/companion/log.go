package main

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// logLine appends one timestamped line to companion.log in the
// data dir. Since 1.0.2 the companion is linked with the Windows
// GUI subsystem and has no console, so stderr writes would go
// nowhere; startup diagnostics (including the one fatal
// early-exit) land in this file instead. If the file cannot be
// opened the line also goes to stderr — discarded by a GUI build,
// still useful in console dev builds.
func logLine(dataDir, format string, args ...any) {
	line := time.Now().Format("2006-01-02 15:04:05 ") + fmt.Sprintf(format, args...) + "\n"
	f, err := os.OpenFile(filepath.Join(dataDir, "companion.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		fmt.Fprint(os.Stderr, line)
		return
	}
	defer f.Close()
	_, _ = f.WriteString(line)
}
