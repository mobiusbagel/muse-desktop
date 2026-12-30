package main

import (
	"strings"
	"testing"
)

// TestServiceConfigForUpdatePath is the regression test for the
// 1.0.0 re-run bug. The config built here is what the Windows
// exists-branch passes to mgr.UpdateConfig →
// ChangeServiceConfig. In 1.0.0 the equivalent inline config left
// ServiceType at 0 — a value ChangeServiceConfig rejects with
// ERROR_INVALID_PARAMETER (only a real service type or
// SERVICE_NO_CHANGE 0xFFFFFFFF is accepted) — while the create
// branch silently repaired the same zero. Any future change
// that lets a zero or no-change sentinel leak into a field the
// installer means to enforce fails here.
func TestServiceConfigForUpdatePath(t *testing.T) {
	exePath := `C:\Program Files\Muse Bridge\muse-bridge-service.exe`
	cfg := serviceConfigFor(exePath)

	if cfg.ServiceType == 0 {
		t.Errorf("ServiceType is 0 — ChangeServiceConfig rejects it with ERROR_INVALID_PARAMETER (the 1.0.0 re-run bug)")
	}
	if cfg.ServiceType != winServiceTypeOwnProcess {
		t.Errorf("ServiceType = %#x, want SERVICE_WIN32_OWN_PROCESS (%#x)", cfg.ServiceType, winServiceTypeOwnProcess)
	}
	if cfg.ServiceType == 0xFFFFFFFF {
		t.Errorf("ServiceType is SERVICE_NO_CHANGE — the update path must enforce the type, not inherit whatever a previous install left")
	}
	if cfg.StartType != winServiceStartAutomatic {
		t.Errorf("StartType = %#x, want SERVICE_AUTO_START (%#x)", cfg.StartType, winServiceStartAutomatic)
	}
	if cfg.ErrorControl != winServiceErrorNormal {
		t.Errorf("ErrorControl = %#x, want SERVICE_ERROR_NORMAL (%#x)", cfg.ErrorControl, winServiceErrorNormal)
	}
	// The binary path must be stored quoted: the install dir
	// contains spaces, UpdateConfig passes BinaryPathName to
	// ChangeServiceConfig verbatim (unlike CreateService, which
	// quotes what it is handed), and an unquoted spaced path is
	// ambiguous to the SCM when the service starts.
	wantPath := `"` + exePath + `"`
	if cfg.BinaryPathName != wantPath {
		t.Errorf("BinaryPathName = %q, want %q", cfg.BinaryPathName, wantPath)
	}
	if cfg.DisplayName != serviceDisplayName {
		t.Errorf("DisplayName = %q, want %q", cfg.DisplayName, serviceDisplayName)
	}
	if cfg.Description != serviceDescription || cfg.Description == "" {
		t.Errorf("Description = %q, want the service description", cfg.Description)
	}
	if !strings.Contains(cfg.BinaryPathName, "Program Files") {
		t.Errorf("test premise broken: the fixture path should contain a space")
	}
}

func TestQuoteServiceBinaryPath(t *testing.T) {
	plain := `C:\Program Files\Muse Bridge\muse-bridge-service.exe`
	quoted := `"` + plain + `"`
	if got := quoteServiceBinaryPath(plain); got != quoted {
		t.Errorf("quote(%q) = %q, want %q", plain, got, quoted)
	}
	if got := quoteServiceBinaryPath(quoted); got != quoted {
		t.Errorf("quote is not idempotent: quote(%q) = %q", quoted, got)
	}
	noSpace := `C:\MuseBridge\muse-bridge-service.exe`
	if got := quoteServiceBinaryPath(noSpace); got != `"`+noSpace+`"` {
		t.Errorf("quote(%q) = %q, want it quoted too (uniform stored form)", noSpace, got)
	}
}
