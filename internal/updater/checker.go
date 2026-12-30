package updater

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// maxDownloadBytes caps an installer download (the real payload is
// ~22 MB; the cap exists so a hostile or broken response cannot
// fill the disk — verification would reject it anyway, later and
// at greater cost).
const maxDownloadBytes = 256 << 20

// AuditFunc records an updater event. The service wires it to the
// bridge audit log; tests capture the events.
type AuditFunc func(decision, outcome string, params map[string]any)

// Checker runs one update cycle: check → offer → download →
// verify → launch. Every step is fail-closed and audited; a failed
// verification deletes the download and launches nothing (the
// 0.8.x discipline).
type Checker struct {
	// HTTPClient performs the GitHub requests (injectable).
	HTTPClient *http.Client
	// LatestURL is the release endpoint (injectable for tests).
	LatestURL string
	// CurrentVersion is the running bridge version.
	CurrentVersion string
	// DataDir is the bridge data directory; downloads land in its
	// updates/ subfolder, as in 0.8.x.
	DataDir string
	// LaunchInstaller starts a verified installer so it survives
	// this process exiting (WMI on Windows). Injectable.
	LaunchInstaller func(path string) error
	// Audit receives one event per outcome.
	Audit AuditFunc
}

func (c *Checker) client() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return &http.Client{Timeout: 120 * time.Second}
}

func (c *Checker) audit(decision, outcome string, params map[string]any) {
	if c.Audit != nil {
		c.Audit(decision, outcome, params)
	}
}

func (c *Checker) get(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := c.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: HTTP %d", url, resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxDownloadBytes))
}

// CheckOnce runs a single update cycle. launched is true only when
// a verified installer was handed to the launcher — the caller
// (the service) must then stop itself so the installer can swap
// the exes. A nil error with launched=false means "no update"
// (up to date, or no valid offer); verification failures are
// reported in the Result, not as errors, and are audited.
type Result struct {
	Offer    *Offer
	Launched bool
	// VerifyReason is set when a download failed verification:
	// checksum-mismatch / no-valid-signature / signer-mismatch.
	VerifyReason string
}

func (c *Checker) CheckOnce(ctx context.Context) (Result, error) {
	var res Result
	payload, err := c.get(ctx, c.latestURL())
	if err != nil {
		c.audit("update-check", "error", map[string]any{"error": err.Error()})
		return res, err
	}
	offer, reason := ParseLatestRelease(payload, c.CurrentVersion)
	if offer == nil {
		c.audit("update-check", "ok", map[string]any{"result": "no-offer", "reason": reason})
		return res, nil
	}
	res.Offer = offer
	c.audit("update-available", "ok", map[string]any{"version": offer.Version, "tag": offer.Tag})

	updatesDir := filepath.Join(c.DataDir, "updates")
	if err := os.MkdirAll(updatesDir, 0o755); err != nil {
		return res, err
	}
	exePath := filepath.Join(updatesDir, offer.ExeName)

	sumsText, err := c.get(ctx, offer.SumsURL)
	if err != nil {
		c.audit("update-download", "error", map[string]any{"version": offer.Version, "error": err.Error()})
		return res, err
	}
	if err := c.download(ctx, offer.ExeURL, exePath); err != nil {
		c.audit("update-download", "error", map[string]any{"version": offer.Version, "error": err.Error()})
		return res, err
	}

	if ok, vreason := VerifyDownloadedUpdate(exePath, string(sumsText), offer.ExeName); !ok {
		// Fail-closed: a rejected download is deleted and never
		// launched (0.8.x discipline).
		_ = os.Remove(exePath)
		res.VerifyReason = vreason
		c.audit("update-verify-failed", "refused", map[string]any{"version": offer.Version, "reason": vreason})
		return res, nil
	}
	c.audit("update-verified", "ok", map[string]any{"version": offer.Version})

	if c.LaunchInstaller == nil {
		return res, fmt.Errorf("no installer launcher configured")
	}
	if err := c.LaunchInstaller(exePath); err != nil {
		c.audit("update-launch-failed", "error", map[string]any{"version": offer.Version, "error": err.Error()})
		return res, err
	}
	res.Launched = true
	c.audit("update-launched", "ok", map[string]any{"version": offer.Version})
	return res, nil
}

func (c *Checker) latestURL() string {
	if c.LatestURL != "" {
		return c.LatestURL
	}
	return LatestReleaseURL
}

func (c *Checker) download(ctx context.Context, url, dest string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", UserAgent)
	resp, err := c.client().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: HTTP %d", url, resp.StatusCode)
	}
	tmp := dest + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(f, io.LimitReader(resp.Body, maxDownloadBytes+1))
	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(tmp)
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(tmp)
		return closeErr
	}
	fi, err := os.Stat(tmp)
	if err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if fi.Size() > maxDownloadBytes {
		_ = os.Remove(tmp)
		return fmt.Errorf("download exceeds %d bytes", maxDownloadBytes)
	}
	return os.Rename(tmp, dest)
}

// RunLoop checks once after initialDelay, then every interval,
// until ctx is done. After a successful launch it calls
// onLaunched and returns — the process is expected to stop.
func (c *Checker) RunLoop(ctx context.Context, initialDelay, interval time.Duration, onLaunched func()) {
	timer := time.NewTimer(initialDelay)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		res, _ := c.CheckOnce(ctx)
		if res.Launched {
			if onLaunched != nil {
				onLaunched()
			}
			return
		}
		timer.Reset(interval)
	}
}
