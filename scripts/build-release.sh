#!/usr/bin/env bash
# Muse Bridge 1.0 release build (milestone 3+).
#
# Builds the service and companion (windows/amd64), Authenticode-
# signs them with the project certificate (signing/), verifies
# each signature against the fingerprint the self-updater pins,
# stages them as the installer's embedded payload, builds the
# single-file installer (Muse-Bridge-Setup-<version>.exe), signs
# and verifies it too, and writes out/SHA256SUMS.txt.
#
# Signing uses osslsigncode with signing/muse-signing.pfx; the
# password is read from signing/pfx-password.txt and never
# printed. An RFC 3161 timestamp (DigiCert) is attempted; if the
# TSA is unreachable the build signs without one and says so.
#
# Nothing here publishes anything: GitHub release publishing is
# the final milestone. Outputs land in out/.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

if ! command -v go >/dev/null 2>&1; then
  export PATH="$HOME/workspace/tools/go/bin:$PATH"
fi
command -v go >/dev/null 2>&1 || { echo "go toolchain not found" >&2; exit 1; }
command -v osslsigncode >/dev/null 2>&1 || { echo "osslsigncode not found" >&2; exit 1; }

VERSION="$(sed -n 's/.*const Version = "\([^"]*\)".*/\1/p' internal/bridge/bridge.go | head -1)"
[ -n "$VERSION" ] || { echo "could not read bridge.Version" >&2; exit 1; }
SETUP_NAME="Muse-Bridge-Setup-${VERSION}.exe"
echo "== Muse Bridge release build: ${VERSION}"

export GOOS=windows GOARCH=amd64 CGO_ENABLED=0
GOFLAGS="-trimpath"

mkdir -p out
echo "-- building service + companion"
go build $GOFLAGS -ldflags "-s -w" -o out/muse-bridge-service.exe ./cmd/service
# The companion is tray-only and must never allocate a console:
# link it with the Windows GUI subsystem (-H windowsgui). The
# service (SCM session 0) and the installer (a console tool whose
# output the user reads) keep the default console subsystem.
go build $GOFLAGS -ldflags "-s -w -H windowsgui" -o out/muse-bridge-companion.exe ./cmd/companion

PFX="signing/muse-signing.pfx"
PASS="$(cat signing/pfx-password.txt)"
TSA="http://timestamp.digicert.com"
TIMESTAMPED=1

sign_one() {
  local file="$1"
  local tmp="${file}.signed"
  if [ "$TIMESTAMPED" = "1" ]; then
    if osslsigncode sign -pkcs12 "$PFX" -pass "$PASS" -ts "$TSA" \
        -n "Muse Bridge" -in "$file" -out "$tmp" >/dev/null 2>&1; then
      mv "$tmp" "$file"
      return 0
    fi
    echo "   (timestamp attempt failed for $file — retrying without)"
    TIMESTAMPED=0
  fi
  osslsigncode sign -pkcs12 "$PFX" -pass "$PASS" \
    -n "Muse Bridge" -in "$file" -out "$tmp" >/dev/null
  mv "$tmp" "$file"
}

echo "-- signing service + companion"
sign_one out/muse-bridge-service.exe
sign_one out/muse-bridge-companion.exe
echo "-- verifying signatures against the updater's pin"
GOOS= GOARCH= go run ./tools/fpcheck out/muse-bridge-service.exe out/muse-bridge-companion.exe

echo "-- staging payload + building installer"
cp out/muse-bridge-service.exe cmd/installer/payload/muse-bridge-service.exe
cp out/muse-bridge-companion.exe cmd/installer/payload/muse-bridge-companion.exe
go build $GOFLAGS -ldflags "-s -w" -o "out/${SETUP_NAME}" ./cmd/installer

echo "-- signing installer"
sign_one "out/${SETUP_NAME}"
GOOS= GOARCH= go run ./tools/fpcheck "out/${SETUP_NAME}"

echo "-- writing out/SHA256SUMS.txt"
(
  cd out
  sha256sum "muse-bridge-service.exe" "muse-bridge-companion.exe" "${SETUP_NAME}" > SHA256SUMS.txt
)

echo
if [ "$TIMESTAMPED" = "1" ]; then
  echo "signatures: project cert + DigiCert RFC 3161 timestamp"
else
  echo "signatures: project cert, NO timestamp (TSA unreachable during this build)"
fi
ls -l out/
echo "== done: out/${SETUP_NAME}"
