//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"musebridge/internal/config"
	"musebridge/internal/updater"
)

// windowsOps is the real Ops: registry, SCM, Toolhelp32 process
// enumeration, and WMI launches.
type windowsOps struct{}

func realOps() Ops { return windowsOps{} }

func (windowsOps) IsElevated() (bool, error) {
	token, err := windows.OpenCurrentProcessToken()
	if err != nil {
		return false, err
	}
	defer token.Close()
	return token.IsElevated(), nil
}

func (windowsOps) SelfProfile() (string, bool, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", false, err
	}
	token, err := windows.OpenCurrentProcessToken()
	if err != nil {
		return "", false, err
	}
	defer token.Close()
	user, err := token.GetTokenUser()
	if err != nil {
		return "", false, err
	}
	return home, user.User.Sid.String() == "S-1-5-18", nil
}

// expandEnv expands %VAR% references in a registry string
// (ProfileImagePath is REG_EXPAND_SZ).
func expandEnv(s string) (string, error) {
	src, err := windows.UTF16PtrFromString(s)
	if err != nil {
		return "", err
	}
	n, err := windows.ExpandEnvironmentStrings(src, nil, 0)
	if err != nil || n == 0 {
		return "", err
	}
	buf := make([]uint16, n)
	if _, err := windows.ExpandEnvironmentStrings(src, &buf[0], n); err != nil {
		return "", err
	}
	return windows.UTF16ToString(buf), nil
}

func (windowsOps) Profiles() ([]ProfileInfo, error) {
	key, err := registry.OpenKey(registry.LOCAL_MACHINE,
		`SOFTWARE\Microsoft\Windows NT\CurrentVersion\ProfileList`, registry.ENUMERATE_SUB_KEYS|registry.QUERY_VALUE)
	if err != nil {
		return nil, err
	}
	defer key.Close()
	sids, err := key.ReadSubKeyNames(-1)
	if err != nil {
		return nil, err
	}
	var out []ProfileInfo
	for _, sid := range sids {
		sub, err := registry.OpenKey(key, sid, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		raw, _, err := sub.GetStringValue("ProfileImagePath")
		sub.Close()
		if err != nil || raw == "" {
			continue
		}
		expanded, err := expandEnv(raw)
		if err != nil {
			continue
		}
		profile := expanded
		_, statErr := os.Stat(dataDirForProfile(profile))
		out = append(out, ProfileInfo{ProfileDir: profile, HasDataDir: statErr == nil})
	}
	return out, nil
}

func (windowsOps) Processes() ([]ProcInfo, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snap)
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	var out []ProcInfo
	err = windows.Process32First(snap, &entry)
	for err == nil {
		path := processImagePath(entry.ProcessID)
		out = append(out, ProcInfo{PID: int(entry.ProcessID), ImagePath: path})
		err = windows.Process32Next(snap, &entry)
	}
	return out, nil
}

func processImagePath(pid uint32) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, windows.MAX_PATH*2)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size); err != nil {
		return ""
	}
	return windows.UTF16ToString(buf[:size])
}

func (windowsOps) KillProcess(pid int) error {
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	return windows.TerminateProcess(h, 1)
}

func (windowsOps) RunAndWait(path string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	return cmd.Run()
}

func (windowsOps) LaunchViaWMI(commandLine string) error {
	return updater.LaunchViaWMI(commandLine)
}

func (windowsOps) ServiceState() (bool, serviceRunState, error) {
	m, err := mgr.Connect()
	if err != nil {
		return false, serviceStateUnknown, err
	}
	defer m.Disconnect()
	s, err := m.OpenService(serviceName)
	if err != nil {
		return false, serviceStateUnknown, nil // not installed
	}
	defer s.Close()
	st, err := s.Query()
	if err != nil {
		return true, serviceStateUnknown, err
	}
	return true, runStateFromSvc(st.State), nil
}

// runStateFromSvc maps the SCM's state onto the installer's
// platform-neutral view.
func runStateFromSvc(state svc.State) serviceRunState {
	switch state {
	case svc.Stopped:
		return serviceStateStopped
	case svc.StartPending:
		return serviceStateStartPending
	case svc.StopPending:
		return serviceStateStopPending
	case svc.Running:
		return serviceStateRunning
	case svc.ContinuePending:
		return serviceStateContinuePending
	case svc.PausePending:
		return serviceStatePausePending
	case svc.Paused:
		return serviceStatePaused
	}
	return serviceStateUnknown
}

func (windowsOps) StopService() error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(serviceName)
	if err != nil {
		return err
	}
	defer s.Close()
	_, err = s.Control(svc.Stop)
	return err
}

func (windowsOps) InstallOrUpdateService(exePath string) error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	// One config builder for both branches (serviceconfig.go):
	// the create and update paths must apply identical values.
	// 1.0.0 built this inline with ServiceType left at 0, which
	// CreateService repaired silently but UpdateConfig passed
	// verbatim to ChangeServiceConfig — an invalid dwServiceType
	// that failed every re-run with ERROR_INVALID_PARAMETER.
	sc := serviceConfigFor(exePath)
	cfg := mgr.Config{
		ServiceType:    sc.ServiceType,
		StartType:      sc.StartType,
		ErrorControl:   sc.ErrorControl,
		BinaryPathName: sc.BinaryPathName,
		DisplayName:    sc.DisplayName,
		Description:    sc.Description,
	}
	if s, err := m.OpenService(serviceName); err == nil {
		defer s.Close()
		return s.UpdateConfig(cfg)
	}
	s, err := m.CreateService(serviceName, exePath, cfg)
	if err != nil {
		return err
	}
	return s.Close()
}

func (windowsOps) StartService() error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(serviceName)
	if err != nil {
		return err
	}
	defer s.Close()
	if err := s.Start(); err != nil {
		// Already running is the state the installer wants
		// anyway (e.g. the SCM restarted it first): not a
		// failure. The /health poll in Run() is the real check.
		if errors.Is(err, windows.ERROR_SERVICE_ALREADY_RUNNING) {
			return nil
		}
		return err
	}
	return nil
}

func (windowsOps) WritePointers(dataDir, installDir, version string) error {
	key, _, err := registry.CreateKey(registry.LOCAL_MACHINE, config.RegistryKeyPath, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	if err := key.SetStringValue(config.RegistryDataDirValue, dataDir); err != nil {
		return err
	}
	if err := key.SetStringValue(config.RegistryInstallDirValue, installDir); err != nil {
		return err
	}
	return key.SetStringValue(config.RegistryVersionValue, version)
}

func (windowsOps) TargetUserSID(profileDir string) (string, error) {
	key, err := registry.OpenKey(registry.LOCAL_MACHINE,
		`SOFTWARE\Microsoft\Windows NT\CurrentVersion\ProfileList`, registry.ENUMERATE_SUB_KEYS|registry.QUERY_VALUE)
	if err != nil {
		return "", err
	}
	defer key.Close()
	sids, err := key.ReadSubKeyNames(-1)
	if err != nil {
		return "", err
	}
	want := normPath(profileDir)
	for _, sid := range sids {
		sub, err := registry.OpenKey(key, sid, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		raw, _, err := sub.GetStringValue("ProfileImagePath")
		sub.Close()
		if err != nil {
			continue
		}
		expanded, err := expandEnv(raw)
		if err == nil && normPath(expanded) == want {
			return sid, nil
		}
	}
	return "", fmt.Errorf("no ProfileList entry for %s", profileDir)
}

func userKey(sid, suffix string, access uint32) (registry.Key, error) {
	return registry.OpenKey(registry.USERS, sid+`\`+suffix, access)
}

func (windowsOps) UserRunValues(sid string) (map[string]string, error) {
	key, err := userKey(sid, runKeySuffix, registry.QUERY_VALUE)
	if err != nil {
		return nil, err
	}
	defer key.Close()
	names, err := key.ReadValueNames(-1)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(names))
	for _, name := range names {
		if v, _, err := key.GetStringValue(name); err == nil {
			out[name] = v
		}
	}
	return out, nil
}

func (windowsOps) SetUserRunValue(sid, name, value string) error {
	key, _, err := registry.CreateKey(registry.USERS, sid+`\`+runKeySuffix, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	return key.SetStringValue(name, value)
}

func (windowsOps) DeleteUserRunValue(sid, name string) error {
	key, err := userKey(sid, runKeySuffix, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	return key.DeleteValue(name)
}

func (windowsOps) DeleteOldUninstallKey(sid string) (bool, error) {
	err := registry.DeleteKey(registry.USERS, sid+`\`+oldUninstallKeySuffix)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	// The key may exist but be non-empty (DeleteKey refuses
	// non-empty keys): treat that as "not removed", not fatal.
	return false, nil
}

func (windowsOps) OwnSessionID() (uint32, error) {
	var id uint32
	err := windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &id)
	return id, err
}

func (o windowsOps) UserSessionID() (uint32, bool, error) {
	procs, err := o.Processes()
	if err != nil {
		return 0, false, err
	}
	for _, p := range procs {
		if !strings.EqualFold(filepath.Base(p.ImagePath), "explorer.exe") {
			continue
		}
		var id uint32
		if err := windows.ProcessIdToSessionId(uint32(p.PID), &id); err != nil {
			return 0, false, err
		}
		return id, true, nil
	}
	return 0, false, nil
}
