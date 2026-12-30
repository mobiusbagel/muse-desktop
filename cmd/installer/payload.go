package main

import _ "embed"

// The installer is a single self-contained executable: the
// service and companion exes are embedded at build time.
// scripts/build-release.sh stages the freshly built (and signed)
// exes into payload/ before compiling the installer; the files
// committed under payload/ are placeholders, and the installer's
// payload validation refuses to install a placeholder build.

//go:embed payload/muse-bridge-service.exe
var servicePayload []byte

//go:embed payload/muse-bridge-companion.exe
var companionPayload []byte

func embeddedPayloads() PayloadSet {
	return PayloadSet{
		Service:   Payload{Name: serviceExeName, Bytes: servicePayload},
		Companion: Payload{Name: companionExeName, Bytes: companionPayload},
	}
}
