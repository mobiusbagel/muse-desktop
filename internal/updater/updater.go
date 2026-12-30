// Package updater is the Muse Bridge 1.0 self-updater: the
// service-side half of the install/update contract decided in
// REDESIGN.md axis 6. It is a Go port of the verification core of
// legacy-electron/src/updater.js (0.5.0–0.8.3), keeping that
// contract's shape:
//
//   - Source of truth: GitHub Releases of mobiusbagel/muse-desktop.
//     An offer exists only for a non-draft, non-prerelease release
//     whose tag is v<semver> strictly newer than the running
//     version, carrying both the installer asset and SHA256SUMS.txt.
//   - A download is applied only when BOTH checks pass
//     (fail-closed): the installer's SHA-256 matches its line in
//     SHA256SUMS.txt, and its Authenticode signer certificate
//     SHA-256 fingerprint equals PinnedSignerFingerprint256.
//   - The verified installer is launched through WMI
//     (Win32_Process.Create) so it is parented outside the
//     service's process tree — the 0.5.0/0.5.2/0.8.3 lesson.
//
// What changed from 0.8.x: the payload is the 1.0 installer (asset
// Muse-Bridge-Setup-<version>.exe), not the portable/NSIS pair;
// there is no prompt and no rollback backup — applying is the
// service launching the installer and stopping itself, and the
// installer (idempotent by design) does the rest.
package updater

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// PinnedSignerFingerprint256 is the SHA-256 fingerprint (DER) of
// signing/muse-signing-cert.cer — the project code-signing
// certificate every release build is signed with. Copied verbatim
// from legacy-electron/src/updater.js, where it was the one and
// only place the trusted signer was pinned.
const PinnedSignerFingerprint256 = "0E:C7:DE:56:5D:F4:D6:70:32:07:47:5F:84:09:26:12:3D:03:BE:1B:8F:3D:38:C5:88:5F:22:D6:22:14:3B:DF"

// GitHubRepo is the release source of truth (hosting only; the
// app is personal-only, per the 0.8.x ruling).
const GitHubRepo = "mobiusbagel/muse-desktop"

// LatestReleaseURL is the GitHub API endpoint for the newest
// non-draft, non-prerelease release.
const LatestReleaseURL = "https://api.github.com/repos/" + GitHubRepo + "/releases/latest"

// SumsAssetName is the checksums asset, as in 0.8.x.
const SumsAssetName = "SHA256SUMS.txt"

// UserAgent identifies the updater to the GitHub API.
const UserAgent = "Muse-Bridge-Updater"

// SetupAssetName is the 1.0 installer asset for a version: the
// versioned single-file installer carrying both exes. Deliberately
// distinct from 0.8.x's Muse-Setup-<version>.exe so a 1.0 updater
// can never pick up an Electron-era installer (and vice versa).
func SetupAssetName(version string) string {
	return "Muse-Bridge-Setup-" + version + ".exe"
}

// ---------------------------------------------------------------------------
// Versions (tiny semver: numeric core + optional prerelease) — a
// line-for-line port of updater.js's parser/comparator.
// ---------------------------------------------------------------------------

type version struct {
	core [3]int
	pre  []string
}

var versionRe = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)(?:-([0-9A-Za-z.-]+))?(?:\+[0-9A-Za-z.-]+)?$`)

func parseVersion(input string) (version, bool) {
	m := versionRe.FindStringSubmatch(strings.TrimSpace(input))
	if m == nil {
		return version{}, false
	}
	var v version
	for i := 0; i < 3; i++ {
		n, err := strconv.Atoi(m[i+1])
		if err != nil {
			return version{}, false
		}
		v.core[i] = n
	}
	if m[4] != "" {
		v.pre = strings.Split(m[4], ".")
	}
	return v, true
}

func isNumericIdent(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func comparePrerelease(a, b []string) int {
	switch {
	case len(a) == 0 && len(b) == 0:
		return 0
	case len(a) == 0:
		return 1 // a release outranks any prerelease
	case len(b) == 0:
		return -1
	}
	for i := 0; i < len(a) || i < len(b); i++ {
		switch {
		case i >= len(a):
			return -1 // prefix-equal: the shorter list is smaller
		case i >= len(b):
			return 1
		}
		x, y := a[i], b[i]
		if x == y {
			continue
		}
		xNum, yNum := isNumericIdent(x), isNumericIdent(y)
		switch {
		case xNum && yNum:
			xi, _ := strconv.Atoi(x)
			yi, _ := strconv.Atoi(y)
			if xi < yi {
				return -1
			}
			return 1
		case xNum:
			return -1 // numeric identifiers rank below alphanumeric
		case yNum:
			return 1
		case x < y:
			return -1
		default:
			return 1
		}
	}
	return 0
}

// CompareVersions returns -1/0/1, or ok=false when either side is
// unparseable.
func CompareVersions(a, b string) (cmp int, ok bool) {
	pa, okA := parseVersion(a)
	pb, okB := parseVersion(b)
	if !okA || !okB {
		return 0, false
	}
	for i := 0; i < 3; i++ {
		if pa.core[i] != pb.core[i] {
			if pa.core[i] < pb.core[i] {
				return -1, true
			}
			return 1, true
		}
	}
	return comparePrerelease(pa.pre, pb.pre), true
}

// IsNewerVersion reports whether candidate is strictly newer than
// current (unparseable input is never newer).
func IsNewerVersion(candidate, current string) bool {
	cmp, ok := CompareVersions(candidate, current)
	return ok && cmp > 0
}

// ---------------------------------------------------------------------------
// Release JSON
// ---------------------------------------------------------------------------

// Offer is a verified-shape update offer: where the installer and
// its checksums live.
type Offer struct {
	Version string
	Tag     string
	ExeName string
	ExeURL  string
	SumsURL string
}

type releaseJSON struct {
	TagName    string `json:"tag_name"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
	Assets     []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
	} `json:"assets"`
}

// ParseLatestRelease turns a GitHub release payload into an offer,
// or explains why there is none. Mirrors updater.js's
// parseLatestRelease, plus the explicit draft/prerelease refusal
// the 1.0 contract states (the /releases/latest endpoint already
// excludes both, but the check belongs to the contract, not the
// endpoint).
func ParseLatestRelease(payload []byte, currentVersion string) (*Offer, string) {
	var rel releaseJSON
	if err := json.Unmarshal(payload, &rel); err != nil || rel.TagName == "" {
		return nil, "no-tag"
	}
	if rel.Draft {
		return nil, "draft"
	}
	if rel.Prerelease {
		return nil, "prerelease"
	}
	version := strings.TrimPrefix(rel.TagName, "v")
	if _, ok := parseVersion(version); !ok {
		return nil, "bad-tag"
	}
	if !IsNewerVersion(version, currentVersion) {
		return nil, "not-newer"
	}
	exeName := SetupAssetName(version)
	var exeURL, sumsURL string
	for _, a := range rel.Assets {
		switch a.Name {
		case exeName:
			exeURL = a.BrowserDownloadURL
		case SumsAssetName:
			sumsURL = a.BrowserDownloadURL
		}
	}
	if exeURL == "" {
		return nil, "missing-exe-asset"
	}
	if sumsURL == "" {
		return nil, "missing-sums-asset"
	}
	return &Offer{Version: version, Tag: rel.TagName, ExeName: exeName, ExeURL: exeURL, SumsURL: sumsURL}, ""
}

// ---------------------------------------------------------------------------
// SHA-256 checksums
// ---------------------------------------------------------------------------

var sumsLineRe = regexp.MustCompile(`^([0-9a-fA-F]{64})[ \t]+\*?(.+?)\s*$`)

// ParseSHA256Sums parses "<hex>  <name>" / "<hex> *<name>" lines
// into a name → lowercase-hex map (updater.js semantics).
func ParseSHA256Sums(text string) map[string]string {
	out := make(map[string]string)
	for _, line := range strings.Split(text, "\n") {
		m := sumsLineRe.FindStringSubmatch(strings.TrimSpace(line))
		if m != nil {
			out[m[2]] = strings.ToLower(m[1])
		}
	}
	return out
}

// SHA256File streams a file's SHA-256 as lowercase hex.
func SHA256File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// VerifyChecksum reports whether file's SHA-256 matches its line
// for exeName in the sums document.
func VerifyChecksum(filePath, sumsText, exeName string) bool {
	expected, ok := ParseSHA256Sums(sumsText)[exeName]
	if !ok {
		return false
	}
	actual, err := SHA256File(filePath)
	if err != nil {
		return false
	}
	return actual == expected
}

// VerifyDownloadedUpdate runs BOTH fail-closed checks on a
// downloaded installer, naming the first failure exactly as
// updater.js did: checksum-mismatch, exe-unreadable,
// no-valid-signature, signer-mismatch.
func VerifyDownloadedUpdate(exePath, sumsText, exeName string) (bool, string) {
	if !VerifyChecksum(exePath, sumsText, exeName) {
		return false, "checksum-mismatch"
	}
	exeBytes, err := os.ReadFile(exePath)
	if err != nil {
		return false, "exe-unreadable"
	}
	fingerprint := SignerFingerprint256FromExe(exeBytes)
	if fingerprint == "" {
		return false, "no-valid-signature"
	}
	if fingerprint != PinnedSignerFingerprint256 {
		return false, "signer-mismatch"
	}
	return true, ""
}

// FormatFingerprint256 renders raw hash bytes as the colon-joined
// uppercase hex form the pin uses.
func FormatFingerprint256(sum []byte) string {
	parts := make([]string, len(sum))
	for i, b := range sum {
		parts[i] = fmt.Sprintf("%02X", b)
	}
	return strings.Join(parts, ":")
}

// Fingerprint256OfCertDER is the SHA-256 fingerprint of a DER
// certificate, in pinned format.
func Fingerprint256OfCertDER(der []byte) string {
	sum := sha256.Sum256(der)
	return FormatFingerprint256(sum[:])
}
