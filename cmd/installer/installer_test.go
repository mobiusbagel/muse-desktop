package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeOps implements Ops against a temp directory tree.
type fakeOps struct {
	profile             string
	isSystem            bool
	profiles            []ProfileInfo
	processes           []ProcInfo
	killed              []int
	svcExists           bool
	svcRunning          bool
	svcPath             string
	pointers            map[string]string
	runValues           map[string]string
	uninstallKeyPresent bool
	wmiLaunches         []string
	uninstallerRan      bool
}

func (f *fakeOps) IsElevated() (bool, error)          { return true, nil }
func (f *fakeOps) SelfProfile() (string, bool, error) { return f.profile, f.isSystem, nil }
func (f *fakeOps) Profiles() ([]ProfileInfo, error)   { return f.profiles, nil }
func (f *fakeOps) Processes() ([]ProcInfo, error)     { return f.processes, nil }
func (f *fakeOps) KillProcess(pid int) error {
	f.killed = append(f.killed, pid)
	remaining := f.processes[:0]
	for _, p := range f.processes {
		if p.PID != pid {
			remaining = append(remaining, p)
		}
	}
	f.processes = remaining
	return nil
}
func (f *fakeOps) RunAndWait(path string, args ...string) error {
	f.uninstallerRan = true
	// Simulate the NSIS uninstaller: the install dir goes away.
	return os.RemoveAll(filepath.Dir(path))
}
func (f *fakeOps) LaunchViaWMI(cmd string) error {
	f.wmiLaunches = append(f.wmiLaunches, cmd)
	return nil
}
func (f *fakeOps) ServiceState() (bool, bool, error) { return f.svcExists, f.svcRunning, nil }
func (f *fakeOps) StopService() error                { f.svcRunning = false; return nil }
func (f *fakeOps) InstallOrUpdateService(p string) error {
	f.svcExists = true
	f.svcPath = p
	return nil
}
func (f *fakeOps) StartService() error { f.svcRunning = true; return nil }
func (f *fakeOps) WritePointers(dataDir, installDir, version string) error {
	f.pointers = map[string]string{"data": dataDir, "install": installDir, "version": version}
	return nil
}
func (f *fakeOps) TargetUserSID(string) (string, error) { return "S-1-5-21-TEST", nil }
func (f *fakeOps) UserRunValues(string) (map[string]string, error) {
	out := make(map[string]string, len(f.runValues))
	for k, v := range f.runValues {
		out[k] = v
	}
	return out, nil
}
func (f *fakeOps) SetUserRunValue(_, name, value string) error {
	if f.runValues == nil {
		f.runValues = map[string]string{}
	}
	f.runValues[name] = value
	return nil
}
func (f *fakeOps) DeleteUserRunValue(_, name string) error {
	delete(f.runValues, name)
	return nil
}
func (f *fakeOps) DeleteOldUninstallKey(string) (bool, error) {
	had := f.uninstallKeyPresent
	f.uninstallKeyPresent = false
	return had, nil
}
func (f *fakeOps) OwnSessionID() (uint32, error)        { return 1, nil }
func (f *fakeOps) UserSessionID() (uint32, bool, error) { return 1, true, nil }

func fakePayload(name string, fill byte) Payload {
	b := make([]byte, minPayloadBytes+1024)
	b[0], b[1] = 'M', 'Z'
	for i := 2; i < len(b); i++ {
		b[i] = fill
	}
	return Payload{Name: name, Bytes: b}
}

type fixture struct {
	root       string
	profile    string
	dataDir    string
	oldDir     string
	installDir string
	ops        *fakeOps
	tokenText  string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	root := t.TempDir()
	profile := filepath.Join(root, "Users", "Kris")
	dataDir := dataDirForProfile(profile)
	oldDir := oldInstallDirForProfile(profile)
	installDir := filepath.Join(root, "Program Files", "Muse Bridge")
	fx := &fixture{root: root, profile: profile, dataDir: dataDir, oldDir: oldDir, installDir: installDir}

	// The migrated data dir: token + audit + legacy settings.
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	fx.tokenText = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	if err := os.WriteFile(filepath.Join(dataDir, "bridge-token.txt"), []byte(fx.tokenText), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "bridge-audit.log"), []byte("{\"ts\":\"old\"}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "settings.json"), []byte(`{"assistantFolder":"E:\\Kris\\Desktop\\Muse","bridgeRemoteAccess":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	// The old Electron install.
	if err := os.MkdirAll(oldDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{oldAppExeName, oldUninstallerName} {
		if err := os.WriteFile(filepath.Join(oldDir, name), []byte("old"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// An old shortcut.
	lnk := filepath.Join(profile, "Desktop", "Muse Bridge.lnk")
	if err := os.MkdirAll(filepath.Dir(lnk), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lnk, []byte("lnk"), 0o644); err != nil {
		t.Fatal(err)
	}

	fx.ops = &fakeOps{
		profile:  profile,
		profiles: []ProfileInfo{{ProfileDir: profile, HasDataDir: true}},
		processes: []ProcInfo{
			{PID: 4242, ImagePath: filepath.Join(oldDir, oldAppExeName)},
			{PID: 777, ImagePath: filepath.Join(root, "other", "thing.exe")},
		},
		runValues: map[string]string{
			"Muse Bridge": `"` + filepath.Join(oldDir, oldAppExeName) + `"`,
			"OtherApp":    `"C:\Apps\other.exe"`,
		},
		uninstallKeyPresent: true,
	}
	return fx
}

func (fx *fixture) installer() *Installer {
	return &Installer{
		Ops: fx.ops,
		Payloads: PayloadSet{
			Service:   fakePayload(serviceExeName, 'S'),
			Companion: fakePayload(companionExeName, 'C'),
		},
		Version:     "1.0.0",
		InstallDir:  fx.installDir,
		Quiet:       true,
		PinReader:   func() string { return "" },
		HealthCheck: func(time.Duration) bool { return true },
		Sleep:       func(time.Duration) {},
	}
}

func TestInstallEndToEnd(t *testing.T) {
	fx := newFixture(t)
	logPath, err := fx.installer().Run()
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if logPath != filepath.Join(fx.dataDir, "install.log") {
		t.Errorf("log path = %q", logPath)
	}

	// Token and audit log untouched.
	if got, _ := os.ReadFile(filepath.Join(fx.dataDir, "bridge-token.txt")); string(got) != fx.tokenText {
		t.Errorf("token changed: %q", got)
	}
	if got, _ := os.ReadFile(filepath.Join(fx.dataDir, "bridge-audit.log")); !strings.Contains(string(got), `"old"`) {
		t.Errorf("audit log lost its content: %q", got)
	}
	// Old app killed, unrelated process left alone.
	if len(fx.ops.killed) != 1 || fx.ops.killed[0] != 4242 {
		t.Errorf("killed = %v, want [4242]", fx.ops.killed)
	}
	if !fx.ops.uninstallerRan {
		t.Errorf("old uninstaller was not run")
	}
	if _, err := os.Stat(fx.oldDir); !os.IsNotExist(err) {
		t.Errorf("old install dir still exists")
	}
	if _, err := os.Stat(filepath.Join(fx.profile, "Desktop", "Muse Bridge.lnk")); !os.IsNotExist(err) {
		t.Errorf("old shortcut still exists")
	}
	// Run entries: old removed, unrelated kept, companion added.
	if _, ok := fx.ops.runValues["Muse Bridge"]; ok {
		t.Errorf("old Run entry survived")
	}
	if _, ok := fx.ops.runValues["OtherApp"]; !ok {
		t.Errorf("unrelated Run entry was removed")
	}
	wantCompanion := `"` + filepath.Join(fx.installDir, companionExeName) + `"`
	if got := fx.ops.runValues[companionRunValue]; got != wantCompanion {
		t.Errorf("companion Run entry = %q, want %q", got, wantCompanion)
	}
	if fx.ops.uninstallKeyPresent {
		t.Errorf("old uninstall key survived")
	}
	// New binaries, pointers, service.
	for name, fill := range map[string]byte{serviceExeName: 'S', companionExeName: 'C'} {
		b, err := os.ReadFile(filepath.Join(fx.installDir, name))
		if err != nil {
			t.Fatalf("installed %s: %v", name, err)
		}
		if len(b) < minPayloadBytes || b[2] != fill {
			t.Errorf("installed %s has wrong content", name)
		}
	}
	if fx.ops.pointers["data"] != fx.dataDir || fx.ops.pointers["install"] != fx.installDir || fx.ops.pointers["version"] != "1.0.0" {
		t.Errorf("pointers = %v", fx.ops.pointers)
	}
	if !fx.ops.svcExists || !fx.ops.svcRunning || fx.ops.svcPath != filepath.Join(fx.installDir, serviceExeName) {
		t.Errorf("service state: exists=%v running=%v path=%q", fx.ops.svcExists, fx.ops.svcRunning, fx.ops.svcPath)
	}
	// Companion launched via WMI in the user's session.
	if len(fx.ops.wmiLaunches) != 1 || !strings.Contains(fx.ops.wmiLaunches[0], companionExeName) {
		t.Errorf("WMI launches = %v", fx.ops.wmiLaunches)
	}
	// The log tells the story.
	logText, _ := os.ReadFile(logPath)
	for _, want := range []string{"preserved untouched", "install complete", "seed"} {
		if !strings.Contains(string(logText), want) {
			t.Errorf("install log missing %q:\n%s", want, logText)
		}
	}
}

func TestInstallIdempotentSecondRun(t *testing.T) {
	fx := newFixture(t)
	if _, err := fx.installer().Run(); err != nil {
		t.Fatalf("first Run: %v", err)
	}
	// Second run: no old app anywhere, service exists and runs,
	// the pin now exists (chooseDataDir gets it via PinReader).
	fx.ops.processes = nil
	fx.ops.wmiLaunches = nil
	second := fx.installer()
	second.PinReader = func() string { return fx.dataDir }
	if _, err := second.Run(); err != nil {
		t.Fatalf("second Run: %v", err)
	}
	if got, _ := os.ReadFile(filepath.Join(fx.dataDir, "bridge-token.txt")); string(got) != fx.tokenText {
		t.Errorf("token changed on re-run")
	}
	if !fx.ops.svcRunning {
		t.Errorf("service not running after re-run")
	}
}

func TestInstallRefusesPlaceholderPayload(t *testing.T) {
	fx := newFixture(t)
	in := fx.installer()
	in.Payloads.Service = Payload{Name: serviceExeName, Bytes: []byte("placeholder")}
	if _, err := in.Run(); err == nil || !strings.Contains(err.Error(), "placeholder") {
		t.Errorf("expected a placeholder refusal, got %v", err)
	}
}

func TestChooseDataDir(t *testing.T) {
	profileA := filepath.Join("C:", "Users", "A")
	profileB := filepath.Join("C:", "Users", "B")
	pin := dataDirForProfile(profileA)

	got, prof, err := chooseDataDir(pin, profileB, true, nil)
	if err != nil || got != pin || prof != profileA {
		t.Errorf("pin case: got (%q, %q, %v)", got, prof, err)
	}
	got, prof, err = chooseDataDir("", profileB, false, nil)
	if err != nil || got != dataDirForProfile(profileB) || prof != profileB {
		t.Errorf("self case: got (%q, %q, %v)", got, prof, err)
	}
	one := []ProfileInfo{{ProfileDir: profileA, HasDataDir: true}, {ProfileDir: profileB, HasDataDir: false}}
	got, _, err = chooseDataDir("", `C:\Windows\system32\config\systemprofile`, true, one)
	if err != nil || got != dataDirForProfile(profileA) {
		t.Errorf("SYSTEM one-profile case: got (%q, %v)", got, err)
	}
	none := []ProfileInfo{{ProfileDir: profileA, HasDataDir: false}}
	if _, _, err := chooseDataDir("", "sysprofile", true, none); err == nil {
		t.Errorf("SYSTEM no-profile case should refuse")
	}
	two := []ProfileInfo{{ProfileDir: profileA, HasDataDir: true}, {ProfileDir: profileB, HasDataDir: true}}
	if _, _, err := chooseDataDir("", "sysprofile", true, two); err == nil {
		t.Errorf("SYSTEM two-profile case should refuse to guess")
	}
}

func TestProcessAndRunValueMatching(t *testing.T) {
	oldDir := filepath.Join("C:", "Users", "K", "AppData", "Local", "Programs", "Muse")
	newDir := filepath.Join("C:", "Program Files", "Muse Bridge")
	if !isOldAppProcess(filepath.Join(oldDir, "Muse Bridge.exe"), oldDir) {
		t.Errorf("old exe under old dir should match")
	}
	if !isOldAppProcess(`E:\Tools\Muse-Portable.exe`, oldDir) {
		t.Errorf("portable exe anywhere should match")
	}
	if isOldAppProcess(filepath.Join(newDir, "muse-bridge-service.exe"), oldDir) {
		t.Errorf("new service must not match")
	}
	if isOldAppProcess("", oldDir) {
		t.Errorf("empty path must not match")
	}
	if !isOldRunValue(`"C:\Users\K\AppData\Local\Programs\Muse\Muse Bridge.exe"`, oldDir, newDir) {
		t.Errorf("old Run value should match")
	}
	if isOldRunValue(`"C:\Program Files\Muse Bridge\muse-bridge-companion.exe"`, oldDir, newDir) {
		t.Errorf("companion Run value must not match as old")
	}
	if isOldRunValue(`"C:\Apps\other.exe"`, oldDir, newDir) {
		t.Errorf("unrelated Run value must not match")
	}
}
