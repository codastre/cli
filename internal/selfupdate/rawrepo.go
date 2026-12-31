package selfupdate

import (
	"context"
	"fmt"
	"strings"
)

// A raw release repository (releaseBase) holds:
//
//	<base>/latest/VERSION                   the newest version, X.Y.Z
//	<base>/<X.Y.Z>/checksums.txt            goreleaser's checksums
//	<base>/<X.Y.Z>/codastre_<X.Y.Z>_…       goreleaser's archives
//
// Latest reads VERSION, then that version's immutable directory, so a release
// published mid-update can't mix two versions.

const maxVersionBytes = 256

func (c *Client) rawLatest(ctx context.Context) (Release, error) {
	data, err := c.download(ctx, c.rawURL("latest/VERSION"), maxVersionBytes)
	if err != nil {
		return Release{}, err
	}
	version := strings.TrimPrefix(strings.TrimSpace(string(data)), "v")
	if _, ok := parseSemver(version); !ok {
		return Release{}, fmt.Errorf("latest/VERSION holds %q, not a release version", version)
	}
	return c.rawByVersion(ctx, version)
}

func (c *Client) rawByVersion(ctx context.Context, version string) (Release, error) {
	dir := c.rawURL(version)
	sums, err := c.download(ctx, dir+"/"+checksumsAsset, maxChecksumBytes)
	if err != nil {
		return Release{}, err
	}
	return Release{version: version, dir: dir, checksums: sums}, nil
}

func (c *Client) rawURL(path string) string {
	return strings.TrimRight(c.Base, "/") + "/" + path
}
