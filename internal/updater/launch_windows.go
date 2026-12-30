//go:build windows

package updater

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// LaunchInstallerViaWMI starts the verified installer through WMI
// (Win32_Process.Create), parented to the WMI service — outside
// the bridge service's process tree, so it survives the service
// stopping itself. This is the 0.5.2 mechanism that fixed the
// detached-child-dies-with-the-app failure, ported from
// legacy-electron/src/updater.js (buildWmiCreateCommand /
// defaultLaunchViaWmi). The PowerShell call runs synchronously:
// when this returns nil, the create request has been fully issued
// and the caller may exit safely.
func LaunchInstallerViaWMI(installerPath string) error {
	inner := `"` + installerPath + `" --quiet --from-updater`
	return LaunchViaWMI(inner)
}

// LaunchViaWMI asks WMI to create a process for an arbitrary
// command line. Shared with the 1.0 installer, which launches the
// session companion the same way.
func LaunchViaWMI(commandLine string) error {
	command := buildWMICreateCommand(commandLine)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "powershell.exe",
		"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass",
		"-Command", command)
	cmd.Stdout = nil
	cmd.Stderr = nil
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("WMI launch of installer failed: %w", err)
	}
	return nil
}

// buildWMICreateCommand renders the PowerShell -Command that asks
// WMI to create a process for commandLine and exits non-zero
// unless WMI reports success. The command line is single-quoted
// for PowerShell (embedded single quotes doubled), exactly as
// updater.js's psQuote did.
func buildWMICreateCommand(commandLine string) string {
	return `$r = Invoke-CimMethod -ClassName Win32_Process -MethodName Create -Arguments @{ CommandLine = ` +
		psQuote(commandLine) +
		` }; if ($null -eq $r -or $r.ReturnValue -ne 0) { exit 1 }`
}

func psQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}
