package updater

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

//go:embed testdata/pkcs7.der
var fixturePKCS7 []byte

//go:embed testdata/cert.der
var fixtureCertDER []byte

func TestVersionComparison(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.0.0", "0.8.3", 1},
		{"0.8.3", "1.0.0", -1},
		{"1.0.0", "1.0.0", 0},
		{"v1.2.3", "1.2.3", 0},
		{"1.0.1", "1.0.0", 1},
		{"1.0.0-alpha", "1.0.0", -1},
		{"1.0.0", "1.0.0-alpha", 1},
		{"1.0.0-alpha", "1.0.0-alpha.1", -1},
		{"1.0.0-alpha.1", "1.0.0-alpha.beta", -1},
		{"1.0.0-alpha.beta", "1.0.0-beta", -1},
		{"1.0.0-beta", "1.0.0-beta.2", -1},
		{"1.0.0-beta.2", "1.0.0-beta.11", -1},
		{"1.0.0-beta.11", "1.0.0-beta.2", 1},
		{"1.0.0-rc.1", "1.0.0", -1},
	}
	for _, tc := range cases {
		got, ok := CompareVersions(tc.a, tc.b)
		if !ok || got != tc.want {
			t.Errorf("CompareVersions(%q, %q) = %d, %v; want %d, true", tc.a, tc.b, got, ok, tc.want)
		}
	}
	if _, ok := CompareVersions("banana", "1.0.0"); ok {
		t.Errorf("CompareVersions with garbage should not be ok")
	}
	if IsNewerVersion("1.0.0", "1.0.0") || !IsNewerVersion("1.0.1", "1.0.0") {
		t.Errorf("IsNewerVersion semantics wrong")
	}
}

func releasePayload(t *testing.T, mutate func(*releaseJSON)) []byte {
	t.Helper()
	var rel releaseJSON
	rel.TagName = "v1.1.0"
	rel.Assets = []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
	}{
		{Name: SetupAssetName("1.1.0"), BrowserDownloadURL: "https://example.invalid/setup.exe"},
		{Name: SumsAssetName, BrowserDownloadURL: "https://example.invalid/SHA256SUMS.txt"},
	}
	if mutate != nil {
		mutate(&rel)
	}
	b, err := json.Marshal(rel)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParseLatestRelease(t *testing.T) {
	offer, reason := ParseLatestRelease(releasePayload(t, nil), "1.0.0")
	if offer == nil {
		t.Fatalf("expected an offer, got reason %q", reason)
	}
	if offer.Version != "1.1.0" || offer.ExeName != "Muse-Bridge-Setup-1.1.0.exe" || offer.Tag != "v1.1.0" {
		t.Errorf("offer = %+v", offer)
	}

	cases := []struct {
		name    string
		payload []byte
		current string
		reason  string
	}{
		{"not newer", releasePayload(t, nil), "1.1.0", "not-newer"},
		{"older current only", releasePayload(t, nil), "2.0.0", "not-newer"},
		{"draft refused", releasePayload(t, func(r *releaseJSON) { r.Draft = true }), "1.0.0", "draft"},
		{"prerelease refused", releasePayload(t, func(r *releaseJSON) { r.Prerelease = true }), "1.0.0", "prerelease"},
		{"bad tag", releasePayload(t, func(r *releaseJSON) { r.TagName = "release-one" }), "1.0.0", "bad-tag"},
		{"missing exe", releasePayload(t, func(r *releaseJSON) { r.Assets = r.Assets[1:] }), "1.0.0", "missing-exe-asset"},
		{"missing sums", releasePayload(t, func(r *releaseJSON) { r.Assets = r.Assets[:1] }), "1.0.0", "missing-sums-asset"},
		{"electron-era asset does not count", releasePayload(t, func(r *releaseJSON) {
			r.Assets[0].Name = "Muse-Setup-1.1.0.exe"
		}), "1.0.0", "missing-exe-asset"},
		{"garbage json", []byte("{nope"), "1.0.0", "no-tag"},
	}
	for _, tc := range cases {
		offer, reason := ParseLatestRelease(tc.payload, tc.current)
		if offer != nil || reason != tc.reason {
			t.Errorf("%s: got offer=%v reason=%q, want reason %q", tc.name, offer != nil, reason, tc.reason)
		}
	}
}

func TestSumsAndChecksum(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "Muse-Bridge-Setup-1.1.0.exe")
	content := []byte("fake installer bytes")
	if err := os.WriteFile(file, content, 0o644); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(content)
	hexSum := hex.EncodeToString(sum[:])
	sums := fmt.Sprintf("%s  Muse-Portable.exe\n%s *Muse-Bridge-Setup-1.1.0.exe\n", strings.Repeat("0", 64), hexSum)
	if got := ParseSHA256Sums(sums)["Muse-Bridge-Setup-1.1.0.exe"]; got != hexSum {
		t.Errorf("parsed sum = %q, want %q", got, hexSum)
	}
	if !VerifyChecksum(file, sums, "Muse-Bridge-Setup-1.1.0.exe") {
		t.Errorf("VerifyChecksum should pass")
	}
	if VerifyChecksum(file, sums, "Muse-Portable.exe") {
		t.Errorf("VerifyChecksum should fail against the wrong line")
	}
	if VerifyChecksum(file, "garbage", "Muse-Bridge-Setup-1.1.0.exe") {
		t.Errorf("VerifyChecksum should fail with no matching line")
	}
}

func TestFixtureFingerprint(t *testing.T) {
	if got := Fingerprint256OfCertDER(fixtureCertDER); got != PinnedSignerFingerprint256 {
		t.Fatalf("fixture cert fingerprint = %s, want the pinned %s", got, PinnedSignerFingerprint256)
	}
	if got := SignerFingerprint256FromPKCS7(fixturePKCS7); got != PinnedSignerFingerprint256 {
		t.Fatalf("fixture PKCS#7 signer fingerprint = %q, want the pinned value", got)
	}
	if got := SignerFingerprint256FromPKCS7([]byte("not a pkcs7")); got != "" {
		t.Errorf("garbage PKCS#7 should yield no fingerprint, got %q", got)
	}
}

// minimalSignedPE builds the smallest PE32+ byte string whose
// security directory points at a WIN_CERTIFICATE wrapping blob —
// enough for readCertificateTable to find it.
func minimalSignedPE(t *testing.T, blob []byte) []byte {
	t.Helper()
	const peOffset = 0x80
	const optionalSize = 240 // PE32+ with 16 data directories
	headerLen := peOffset + 4 + 20 + optionalSize
	certLen := 8 + len(blob)
	padded := (certLen + 7) / 8 * 8
	buf := make([]byte, headerLen+padded)
	buf[0], buf[1] = 'M', 'Z'
	binary.LittleEndian.PutUint32(buf[0x3c:], peOffset)
	copy(buf[peOffset:], []byte{'P', 'E', 0, 0})
	coff := peOffset + 4
	binary.LittleEndian.PutUint16(buf[coff+16:], optionalSize)
	optional := coff + 20
	binary.LittleEndian.PutUint16(buf[optional:], 0x20b)
	securityEntry := optional + 112 + 4*8
	if blob != nil {
		binary.LittleEndian.PutUint32(buf[securityEntry:], uint32(headerLen))
		binary.LittleEndian.PutUint32(buf[securityEntry+4:], uint32(padded))
		binary.LittleEndian.PutUint32(buf[headerLen:], uint32(certLen))
		binary.LittleEndian.PutUint16(buf[headerLen+4:], 0x0200) // wRevision
		binary.LittleEndian.PutUint16(buf[headerLen+6:], 0x0002) // WIN_CERT_TYPE_PKCS_SIGNED_DATA
		copy(buf[headerLen+8:], blob)
	}
	return buf
}

func TestSignerFingerprintFromExe(t *testing.T) {
	signed := minimalSignedPE(t, fixturePKCS7)
	if got := SignerFingerprint256FromExe(signed); got != PinnedSignerFingerprint256 {
		t.Errorf("signed PE fingerprint = %q, want the pinned value", got)
	}
	unsigned := minimalSignedPE(t, nil)
	if got := SignerFingerprint256FromExe(unsigned); got != "" {
		t.Errorf("unsigned PE should yield no fingerprint, got %q", got)
	}
	if got := SignerFingerprint256FromExe([]byte("MZ but tiny")); got != "" {
		t.Errorf("garbage should yield no fingerprint, got %q", got)
	}
}

// TestCheckOnceEndToEnd drives the full cycle against a local
// server: release JSON → sums → a fixture-signed "installer" →
// both verifications pass → the launcher fires with the downloaded
// path.
func TestCheckOnceEndToEnd(t *testing.T) {
	exeBytes := minimalSignedPE(t, fixturePKCS7)
	sum := sha256.Sum256(exeBytes)
	sumsText := fmt.Sprintf("%s  %s\n", hex.EncodeToString(sum[:]), SetupAssetName("1.1.0"))

	var base string
	mux := http.NewServeMux()
	mux.HandleFunc("/latest", func(w http.ResponseWriter, r *http.Request) {
		var rel releaseJSON
		rel.TagName = "v1.1.0"
		rel.Assets = []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
		}{
			{Name: SetupAssetName("1.1.0"), BrowserDownloadURL: base + "/setup.exe"},
			{Name: SumsAssetName, BrowserDownloadURL: base + "/sums"},
		}
		_ = json.NewEncoder(w).Encode(rel)
	})
	mux.HandleFunc("/sums", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(sumsText))
	})
	mux.HandleFunc("/setup.exe", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(exeBytes)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	base = srv.URL

	var launched string
	var events []string
	checker := &Checker{
		HTTPClient:     srv.Client(),
		LatestURL:      srv.URL + "/latest",
		CurrentVersion: "1.0.0",
		DataDir:        t.TempDir(),
		LaunchInstaller: func(path string) error {
			launched = path
			return nil
		},
		Audit: func(decision, outcome string, _ map[string]any) {
			events = append(events, decision+"/"+outcome)
		},
	}
	res, err := checker.CheckOnce(context.Background())
	if err != nil {
		t.Fatalf("CheckOnce: %v", err)
	}
	if !res.Launched || launched == "" {
		t.Fatalf("expected a launch, got %+v", res)
	}
	if filepath.Base(launched) != SetupAssetName("1.1.0") {
		t.Errorf("launched %q, want the downloaded installer", launched)
	}
	if _, err := os.Stat(launched); err != nil {
		t.Errorf("downloaded installer missing: %v", err)
	}
	joined := strings.Join(events, ",")
	for _, want := range []string{"update-available/ok", "update-verified/ok", "update-launched/ok"} {
		if !strings.Contains(joined, want) {
			t.Errorf("audit events %q missing %q", joined, want)
		}
	}
}

// TestCheckOnceRejectsUnsigned: a well-formed download whose
// signature is absent must be deleted and never launched.
func TestCheckOnceRejectsUnsigned(t *testing.T) {
	exeBytes := minimalSignedPE(t, nil) // valid PE shape, no signature
	sum := sha256.Sum256(exeBytes)
	sumsText := fmt.Sprintf("%s  %s\n", hex.EncodeToString(sum[:]), SetupAssetName("1.1.0"))

	var base string
	mux := http.NewServeMux()
	mux.HandleFunc("/latest", func(w http.ResponseWriter, r *http.Request) {
		var rel releaseJSON
		rel.TagName = "v1.1.0"
		rel.Assets = []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
		}{
			{Name: SetupAssetName("1.1.0"), BrowserDownloadURL: base + "/setup.exe"},
			{Name: SumsAssetName, BrowserDownloadURL: base + "/sums"},
		}
		_ = json.NewEncoder(w).Encode(rel)
	})
	mux.HandleFunc("/sums", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(sumsText)) })
	mux.HandleFunc("/setup.exe", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(exeBytes) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	base = srv.URL

	launchCalled := false
	checker := &Checker{
		HTTPClient:      srv.Client(),
		LatestURL:       srv.URL + "/latest",
		CurrentVersion:  "1.0.0",
		DataDir:         t.TempDir(),
		LaunchInstaller: func(string) error { launchCalled = true; return nil },
	}
	res, err := checker.CheckOnce(context.Background())
	if err != nil {
		t.Fatalf("CheckOnce: %v", err)
	}
	if res.Launched || launchCalled {
		t.Fatalf("an unsigned download must never launch")
	}
	if res.VerifyReason != "no-valid-signature" {
		t.Errorf("VerifyReason = %q, want no-valid-signature", res.VerifyReason)
	}
	leftovers, _ := filepath.Glob(filepath.Join(checker.DataDir, "updates", "*"))
	if len(leftovers) != 0 {
		t.Errorf("rejected download was not deleted: %v", leftovers)
	}
}

func TestCheckOnceUpToDate(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/latest", func(w http.ResponseWriter, r *http.Request) {
		var rel releaseJSON
		rel.TagName = "v1.0.0"
		_ = json.NewEncoder(w).Encode(rel)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	checker := &Checker{
		HTTPClient:      srv.Client(),
		LatestURL:       srv.URL + "/latest",
		CurrentVersion:  "1.0.0",
		DataDir:         t.TempDir(),
		LaunchInstaller: func(string) error { t.Error("must not launch"); return nil },
	}
	res, err := checker.CheckOnce(context.Background())
	if err != nil {
		t.Fatalf("CheckOnce: %v", err)
	}
	if res.Launched || res.Offer != nil {
		t.Errorf("expected no offer, got %+v", res)
	}
}
