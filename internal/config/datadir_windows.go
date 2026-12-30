//go:build windows

package config

import "golang.org/x/sys/windows/registry"

// PinnedDataDir is the exported form of pinnedDataDir, for the
// installer (which resolves the same pin before it writes it).
func PinnedDataDir() string { return pinnedDataDir() }

// pinnedDataDir reads the installer's data-directory pin from
// HKLM. Absent key/value (a machine the installer has not run on)
// yields "", and resolution falls through to the per-user default.
func pinnedDataDir() string {
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, RegistryKeyPath, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer key.Close()
	v, _, err := key.GetStringValue(RegistryDataDirValue)
	if err != nil {
		return ""
	}
	return v
}
