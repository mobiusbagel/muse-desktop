//go:build !windows

package main

// startUpdater is a no-op off Windows: the self-updater's
// launcher is WMI and the shipped target is Windows; dev builds
// do not check for updates.
func startUpdater(_ *app) {}
