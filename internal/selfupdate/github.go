package selfupdate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

const (
	// DefaultAPIBase is the GitHub REST API root; the release repo is public, so
	// no token is needed (unauthenticated callers get 60 requests/hour).
	DefaultAPIBase = "https://api.github.com"
	// DefaultRepo publishes the public CLI releases, used by builds with no
	// releaseBase.
	DefaultRepo = "codastre/cli"

	maxReleaseBytes = 4 << 20
)

// githubRelease is the subset of a GitHub release this package uses.
type githubRelease struct {
	Tag    string `json:"tag_name"`
	Assets []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	} `json:"assets"`
}

func (c *Client) githubRelease(ctx context.Context, path string) (Release, error) {
	url := strings.TrimRight(c.APIBase, "/") + "/repos/" + c.Repo + path
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return Release{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return Release{}, fmt.Errorf("fetch release: %w", err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return Release{}, errNotFound
	case resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests:
		return Release{}, fmt.Errorf("GitHub API rate limit hit (HTTP %d) — retry later", resp.StatusCode)
	case resp.StatusCode != http.StatusOK:
		return Release{}, fmt.Errorf("fetch release: HTTP %d", resp.StatusCode)
	}
	var gh githubRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxReleaseBytes)).Decode(&gh); err != nil {
		return Release{}, fmt.Errorf("decode release: %w", err)
	}
	if gh.Tag == "" {
		return Release{}, errors.New("release has no tag")
	}
	rel := Release{version: strings.TrimPrefix(gh.Tag, "v"), assets: map[string]string{}}
	for _, a := range gh.Assets {
		rel.assets[a.Name] = a.URL
	}
	return rel, nil
}
