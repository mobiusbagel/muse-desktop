package main

// The desired MuseBridge service configuration, expressed in
// raw Win32 constants so this file (and its tests) builds on any
// platform. ops_windows.go translates serviceConfig into
// mgr.Config; keeping the values here means the SCM create path
// and the SCM update path can never drift apart.
//
// The 1.0.0 bug lived exactly in that drift: the installer built
// its mgr.Config inline with only DisplayName, Description and
// StartType set, leaving ServiceType at Go's zero value 0.
// mgr.CreateService silently repairs a zero ServiceType to
// SERVICE_WIN32_OWN_PROCESS, so a first install worked — but
// mgr.UpdateConfig passes the value verbatim to
// ChangeServiceConfig, whose dwServiceType accepts only a real
// service type or SERVICE_NO_CHANGE (0xFFFFFFFF). 0 is neither,
// so every re-run (the exists branch) failed with
// ERROR_INVALID_PARAMETER before the service was ever started
// again.

// Win32 service constants (winbase.h / winsvc.h values).
const (
	winServiceTypeOwnProcess uint32 = 0x00000010 // SERVICE_WIN32_OWN_PROCESS
	winServiceStartAutomatic uint32 = 0x00000002 // SERVICE_AUTO_START
	winServiceErrorNormal    uint32 = 0x00000001 // SERVICE_ERROR_NORMAL
)

// serviceConfig is the complete configuration the installer
// applies to the MuseBridge service, on create and on update.
type serviceConfig struct {
	ServiceType    uint32
	StartType      uint32
	ErrorControl   uint32
	BinaryPathName string
	DisplayName    string
	Description    string
}

// serviceConfigFor builds the configuration for exePath. Every
// field is set explicitly — no field may rely on a zero value
// being meaningful to the SCM, because on the update path zero
// is not (see the package comment above).
func serviceConfigFor(exePath string) serviceConfig {
	return serviceConfig{
		ServiceType:    winServiceTypeOwnProcess,
		StartType:      winServiceStartAutomatic,
		ErrorControl:   winServiceErrorNormal,
		BinaryPathName: quoteServiceBinaryPath(exePath),
		DisplayName:    serviceDisplayName,
		Description:    serviceDescription,
	}
}

// quoteServiceBinaryPath returns the binary path in the quoted
// form the SCM stores. The install dir contains spaces
// (C:\Program Files\Muse Bridge\...), and an unquoted path with
// spaces is ambiguous to the SCM's command-line parsing when the
// service starts. mgr.CreateService quotes the path it is handed
// (syscall.EscapeArg); mgr.UpdateConfig passes BinaryPathName
// through verbatim, so the update path must quote it itself.
// Already-quoted input is returned unchanged.
func quoteServiceBinaryPath(p string) string {
	if len(p) >= 2 && p[0] == '"' && p[len(p)-1] == '"' {
		return p
	}
	return `"` + p + `"`
}
