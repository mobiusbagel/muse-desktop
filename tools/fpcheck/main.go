// fpcheck prints the Authenticode signer SHA-256 fingerprint of
// each PE file named on the command line, using the same
// extraction the self-updater verifies downloads with
// (internal/updater). It is the build-side gate that a signed
// artifact would pass the updater's pinned-fingerprint check.
//
// Usage: go run ./tools/fpcheck <exe> [exe...]
// Exit 1 when any file is unsigned/unparseable or mismatches the
// pinned fingerprint.
package main

import (
	"fmt"
	"os"

	"musebridge/internal/updater"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: fpcheck <exe> [exe...]")
		os.Exit(2)
	}
	failed := false
	for _, path := range os.Args[1:] {
		data, err := os.ReadFile(path)
		if err != nil {
			fmt.Printf("%s: unreadable: %v\n", path, err)
			failed = true
			continue
		}
		fp := updater.SignerFingerprint256FromExe(data)
		switch {
		case fp == "":
			fmt.Printf("%s: UNSIGNED\n", path)
			failed = true
		case fp != updater.PinnedSignerFingerprint256:
			fmt.Printf("%s: signer MISMATCH %s\n", path, fp)
			failed = true
		default:
			fmt.Printf("%s: %s (matches the pin)\n", path, fp)
		}
	}
	if failed {
		os.Exit(1)
	}
}
