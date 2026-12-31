package selfupdate

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// releaseBase is a raw release repository injected at build time by
// .goreleaser.yaml (-X …/selfupdate.releaseBase, from the CODASTRE_RELEASE_BASE
// env var); see rawrepo.go for its layout. Empty in a build without it (`go build`,
// `go install`, the public releases), which updates from the GitHub releases of
// DefaultRepo instead (github.go).
var releaseBase string

const (
	maxArchiveBytes  = 200 << 20
	maxChecksumBytes = 1 << 20
	checksumsAsset   = "checksums.txt"
)

// Release is one published version and where its files live.
type Release struct {
	version string
	// Raw repository: the version's directory, and its checksums.txt, read
	// when the release was resolved.
	dir       string
	checksums []byte
	// GitHub: asset name → download URL.
	assets map[string]string
}

// Version is the release version without a "v" prefix — the form buildinfo
// reports and the archive names embed.
func (r Release) Version() string { return r.version }

func (r Release) assetURL(name string) (string, bool) {
	if r.dir != "" {
		return r.dir + "/" + name, true
	}
	url, ok := r.assets[name]
	return url, ok
}

// ArchiveName is the goreleaser archive name_template for one platform.
func ArchiveName(version, goos, goarch string) string {
	ext := "tar.gz"
	if goos == "windows" {
		ext = "zip"
	}
	return fmt.Sprintf("codastre_%s_%s_%s.%s", version, goos, goarch, ext)
}

// Client resolves releases from Base when set, else from GitHub (APIBase, Repo).
type Client struct {
	Base    string
	APIBase string
	Repo    string
	HTTP    *http.Client
}

// NewClient returns a Client for this build's release channel.
func NewClient() *Client {
	return &Client{
		Base:    releaseBase,
		APIBase: DefaultAPIBase,
		Repo:    DefaultRepo,
		HTTP:    &http.Client{Timeout: 2 * time.Minute},
	}
}

// Latest returns the newest release.
func (c *Client) Latest(ctx context.Context) (Release, error) {
	if c.Base != "" {
		return c.rawLatest(ctx)
	}
	return c.githubRelease(ctx, "/releases/latest")
}

// ByVersion returns release <version> ("v" optional in input).
func (c *Client) ByVersion(ctx context.Context, version string) (Release, error) {
	version = strings.TrimPrefix(version, "v")
	if c.Base != "" {
		return c.rawByVersion(ctx, version)
	}
	return c.githubRelease(ctx, "/releases/tags/v"+version)
}

// DownloadArchive fetches the platform archive and verifies its SHA-256
// against the release's checksums.txt. It never returns unverified bytes.
func (c *Client) DownloadArchive(ctx context.Context, rel Release, goos, goarch string) (name string, data []byte, err error) {
	name = ArchiveName(rel.version, goos, goarch)
	sums := rel.checksums
	if sums == nil {
		url, ok := rel.assetURL(checksumsAsset)
		if !ok {
			return "", nil, fmt.Errorf("release %s has no %s; refusing an unverifiable download", rel.version, checksumsAsset)
		}
		if sums, err = c.download(ctx, url, maxChecksumBytes); err != nil {
			return "", nil, err
		}
	}
	want, err := checksumFor(sums, name)
	if err != nil {
		return "", nil, fmt.Errorf("release %s has no build for %s/%s: %w", rel.version, goos, goarch, err)
	}
	url, ok := rel.assetURL(name)
	if !ok {
		return "", nil, fmt.Errorf("release %s has no asset %s for %s/%s", rel.version, name, goos, goarch)
	}
	if data, err = c.download(ctx, url, maxArchiveBytes); err != nil {
		return "", nil, err
	}
	got := sha256.Sum256(data)
	if hex.EncodeToString(got[:]) != want {
		return "", nil, fmt.Errorf("checksum mismatch for %s", name)
	}
	return name, data, nil
}

var errNotFound = errors.New("release not found")

func (c *Client) download(ctx context.Context, url string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", url, err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, fmt.Errorf("%w (%s: HTTP 404)", errNotFound, url)
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("download %s: HTTP %d", url, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", url, err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("download %s: exceeds %d bytes", url, limit)
	}
	return data, nil
}

// checksumFor finds name's hex digest in a `sha256sum`-format file.
func checksumFor(sums []byte, name string) (string, error) {
	sc := bufio.NewScanner(strings.NewReader(string(sums)))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == name {
			return strings.ToLower(fields[0]), nil
		}
	}
	return "", fmt.Errorf("%s lists no checksum for %s", checksumsAsset, name)
}
