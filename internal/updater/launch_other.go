//go:build !windows

package updater

import "errors"

// LaunchInstallerViaWMI exists only on Windows (WMI is the
// launcher). The update loop itself is wired into the service's
// Windows build only; this stub keeps the package complete on
// other platforms.
func LaunchInstallerViaWMI(string) error {
	return errors.New("installer launch is only supported on Windows")
}

// LaunchViaWMI: see LaunchInstallerViaWMI.
func LaunchViaWMI(string) error {
	return errors.New("WMI launch is only supported on Windows")
}
