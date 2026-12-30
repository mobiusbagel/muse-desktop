//go:build !windows

package main

// ensureAutostart is a no-op off Windows (development builds
// only; logon registration is a Windows concept here).
func ensureAutostart(string) {}
