//go:build !windows

package main

import "errors"

// The installer ships for Windows only. Off Windows it still
// builds (so the orchestration and its tests run in CI on Linux),
// but every effect is refused and main() exits before running.
var errNotWindows = errors.New("the Muse Bridge installer only runs on Windows")

type stubOps struct{}

func realOps() Ops { return stubOps{} }

func (stubOps) IsElevated() (bool, error)                       { return false, errNotWindows }
func (stubOps) SelfProfile() (string, bool, error)              { return "", false, errNotWindows }
func (stubOps) Profiles() ([]ProfileInfo, error)                { return nil, errNotWindows }
func (stubOps) Processes() ([]ProcInfo, error)                  { return nil, errNotWindows }
func (stubOps) KillProcess(int) error                           { return errNotWindows }
func (stubOps) RunAndWait(string, ...string) error              { return errNotWindows }
func (stubOps) LaunchViaWMI(string) error                       { return errNotWindows }
func (stubOps) ServiceState() (bool, bool, error)               { return false, false, errNotWindows }
func (stubOps) StopService() error                              { return errNotWindows }
func (stubOps) InstallOrUpdateService(string) error             { return errNotWindows }
func (stubOps) StartService() error                             { return errNotWindows }
func (stubOps) WritePointers(string, string, string) error      { return errNotWindows }
func (stubOps) TargetUserSID(string) (string, error)            { return "", errNotWindows }
func (stubOps) UserRunValues(string) (map[string]string, error) { return nil, errNotWindows }
func (stubOps) SetUserRunValue(string, string, string) error    { return errNotWindows }
func (stubOps) DeleteUserRunValue(string, string) error         { return errNotWindows }
func (stubOps) DeleteOldUninstallKey(string) (bool, error)      { return false, errNotWindows }
func (stubOps) OwnSessionID() (uint32, error)                   { return 0, errNotWindows }
func (stubOps) UserSessionID() (uint32, bool, error)            { return 0, false, errNotWindows }
