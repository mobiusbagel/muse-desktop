package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"runtime"

	"musebridge/internal/bridge"
	"musebridge/internal/config"
)

// Exit codes: 0 success, 2 not elevated, 1 any other failure.
func main() {
	quiet := flag.Bool("quiet", false, "suppress stdout (the install log is still written)")
	fromUpdater := flag.Bool("from-updater", false, "invoked by the service self-updater")
	dir := flag.String("dir", "", "install directory (default: %ProgramFiles%\\Muse Bridge)")
	showVersion := flag.Bool("version", false, "print the installer version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Println("Muse Bridge installer " + bridge.Version)
		return
	}
	if runtime.GOOS != "windows" {
		fmt.Fprintln(os.Stderr, "the Muse Bridge installer only runs on Windows")
		os.Exit(1)
	}

	in := &Installer{
		Ops:          realOps(),
		Payloads:     embeddedPayloads(),
		Version:      bridge.Version,
		InstallDir:   *dir,
		ProgramFiles: os.Getenv("ProgramFiles"),
		Quiet:        *quiet,
		FromUpdater:  *fromUpdater,
		PinReader:    config.PinnedDataDir,
	}
	logPath, err := in.Run()
	if err != nil {
		if errors.Is(err, ErrNotElevated) {
			fmt.Fprintln(os.Stderr, "This installer needs administrator rights (it registers a Windows service). Right-click → Run as administrator.")
			os.Exit(2)
		}
		fmt.Fprintf(os.Stderr, "install failed: %v\n", err)
		if logPath != "" {
			fmt.Fprintf(os.Stderr, "log: %s\n", logPath)
		}
		os.Exit(1)
	}
	fmt.Printf("log: %s\n", logPath)
}
