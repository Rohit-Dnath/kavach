package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// The update check tells a person running an old release that a newer one
// exists. It asks GitHub for the latest release at most once a day, caches
// the answer, and never blocks a command on the network: the MCP server reads
// the cache at startup and refreshes it in the background. It sends nothing
// but a generic User-Agent, and it is off for dev builds, in CI, and when
// KAVACH_NO_UPDATE_CHECK or DO_NOT_TRACK is set.

const (
	updateRepo     = "kavachlabs/kavach"
	updateTTL      = 24 * time.Hour
	updateTimeout  = 2 * time.Second
	installCommand = "curl -fsSL https://www.thekavachlabs.com/install.sh | sh"
)

// Overridden in tests.
var (
	updateAPIURL    = "https://api.github.com/repos/" + updateRepo + "/releases/latest"
	updateHTMLURL   = "https://github.com/" + updateRepo + "/releases/latest"
	updateCachePath = defaultUpdateCachePath
	updateNow       = time.Now
)

// updateInfo describes a release newer than the running one.
type updateInfo struct {
	Current string `json:"current"`
	Latest  string `json:"latest"`
	URL     string `json:"url"`
	Upgrade string `json:"upgrade"`
}

func (u *updateInfo) text() string {
	return fmt.Sprintf("kavach %s is available (this is %s). Upgrade: %s. Release notes: %s",
		u.Latest, displayVersion(u.Current), u.Upgrade, u.URL)
}

type updateCache struct {
	CheckedAt time.Time `json:"checked_at"`
	Latest    string    `json:"latest,omitempty"`
	URL       string    `json:"url,omitempty"`
}

func defaultUpdateCachePath() (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "kavach", "update-check.json"), nil
}

func envOn(name string) bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(name)))
	return v != "" && v != "0" && v != "false" && v != "no"
}

// updateCheckDisabled reports whether the running build should never check.
func updateCheckDisabled() bool {
	if _, _, ok := parseSemver(version); !ok || strings.Contains(version, "-dev") {
		return true
	}
	return envOn("KAVACH_NO_UPDATE_CHECK") || envOn("CI") || envOn("DO_NOT_TRACK")
}

func readUpdateCache() (updateCache, bool) {
	var c updateCache
	path, err := updateCachePath()
	if err != nil {
		return c, false
	}
	b, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(b, &c) != nil {
		return c, false
	}
	return c, true
}

func writeUpdateCache(c updateCache) error {
	path, err := updateCachePath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".update-check-*.json")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(b)
	cerr := tmp.Close()
	if werr != nil || cerr != nil {
		os.Remove(tmp.Name())
		return errors.Join(werr, cerr)
	}
	return os.Rename(tmp.Name(), path)
}

// updateNotice returns the newer release recorded in the cache, or nil. It
// never touches the network.
func updateNotice() *updateInfo {
	if updateCheckDisabled() {
		return nil
	}
	c, ok := readUpdateCache()
	if !ok {
		return nil
	}
	return noticeFor(c)
}

func noticeFor(c updateCache) *updateInfo {
	if c.Latest == "" || !newerVersion(c.Latest, version) {
		return nil
	}
	url := c.URL
	if url == "" {
		url = "https://github.com/" + updateRepo + "/releases/tag/" + c.Latest
	}
	return &updateInfo{Current: version, Latest: c.Latest, URL: url, Upgrade: upgradeCommand()}
}

// refreshUpdateCache asks GitHub for the latest release when the cache is
// older than a day, and returns the newer release if there is one. It returns
// nil without a request when checks are off or the cache is fresh. A failed
// request keeps the last known release and still counts as a check, so an
// offline machine asks at most once a day.
func refreshUpdateCache(ctx context.Context) *updateInfo {
	if updateCheckDisabled() {
		return nil
	}
	prev, _ := readUpdateCache()
	if !prev.CheckedAt.IsZero() && updateNow().Sub(prev.CheckedAt) < updateTTL {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, updateTimeout)
	defer cancel()
	next := updateCache{CheckedAt: updateNow().UTC(), Latest: prev.Latest, URL: prev.URL}
	tag, url, err := latestRelease(ctx)
	if err == nil {
		next.Latest, next.URL = tag, url
	} else if ctx.Err() != nil && errors.Is(ctx.Err(), context.Canceled) {
		// The caller went away (the MCP client closed stdin): not a real
		// check, so leave the cache for the next run.
		return nil
	}
	_ = writeUpdateCache(next)
	return noticeFor(next)
}

// latestRelease returns the latest release's tag and page. It reads the
// GitHub API and falls back to the redirect of the releases/latest page, as
// scripts/install.sh does, when the API is rate limited.
func latestRelease(ctx context.Context) (tag, url string, err error) {
	client := &http.Client{
		// Never follow redirects: the fallback reads the Location header.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	ua := "kavach-cli/" + version

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, updateAPIURL, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", ua)
	if resp, err := client.Do(req); err == nil {
		var body struct {
			TagName string `json:"tag_name"`
			HTMLURL string `json:"html_url"`
		}
		ok := resp.StatusCode == http.StatusOK && json.NewDecoder(resp.Body).Decode(&body) == nil
		resp.Body.Close()
		if _, _, valid := parseSemver(body.TagName); ok && valid {
			return body.TagName, body.HTMLURL, nil
		}
	} else if ctx.Err() != nil {
		return "", "", ctx.Err()
	}

	req, err = http.NewRequestWithContext(ctx, http.MethodGet, updateHTMLURL, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("User-Agent", ua)
	resp, err := client.Do(req)
	if err != nil {
		return "", "", err
	}
	resp.Body.Close()
	loc := resp.Header.Get("Location")
	i := strings.LastIndex(loc, "/releases/tag/")
	if i < 0 {
		return "", "", fmt.Errorf("no release found (HTTP %d)", resp.StatusCode)
	}
	tag = loc[i+len("/releases/tag/"):]
	if _, _, ok := parseSemver(tag); !ok {
		return "", "", fmt.Errorf("unexpected release tag %q", tag)
	}
	return tag, loc, nil
}

// upgradeCommand guesses how the running binary was installed.
func upgradeCommand() string {
	exe, err := os.Executable()
	if err != nil {
		return installCommand
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	slash := filepath.ToSlash(exe)
	for _, brew := range []string{"/Cellar/", "/homebrew/", "/linuxbrew/"} {
		if strings.Contains(slash, brew) {
			return "brew upgrade kavach"
		}
	}
	dir := filepath.Dir(exe)
	var goBins []string
	if b := os.Getenv("GOBIN"); b != "" {
		goBins = append(goBins, b)
	}
	if p := os.Getenv("GOPATH"); p != "" {
		for _, root := range filepath.SplitList(p) {
			goBins = append(goBins, filepath.Join(root, "bin"))
		}
	} else if home, err := os.UserHomeDir(); err == nil {
		goBins = append(goBins, filepath.Join(home, "go", "bin"))
	}
	for _, b := range goBins {
		if filepath.Clean(b) == dir {
			return "go install github.com/" + updateRepo + "/cmd/kavach@latest"
		}
	}
	return installCommand
}

func displayVersion(v string) string {
	if strings.HasPrefix(v, "v") {
		return v
	}
	return "v" + v
}

// parseSemver parses vMAJOR.MINOR.PATCH[-PRERELEASE][+BUILD].
func parseSemver(s string) (nums [3]int, pre string, ok bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "v")
	if i := strings.IndexByte(s, '+'); i >= 0 {
		s = s[:i]
	}
	if i := strings.IndexByte(s, '-'); i >= 0 {
		s, pre = s[:i], s[i+1:]
	}
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return nums, "", false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return nums, "", false
		}
		nums[i] = n
	}
	return nums, pre, true
}

// newerVersion reports whether a is a later release than b. A prerelease is
// older than its release. Unparseable versions are never newer.
func newerVersion(a, b string) bool {
	an, ap, aok := parseSemver(a)
	bn, bp, bok := parseSemver(b)
	if !aok || !bok {
		return false
	}
	for i := range an {
		if an[i] != bn[i] {
			return an[i] > bn[i]
		}
	}
	switch {
	case ap == bp:
		return false
	case ap == "":
		return true
	case bp == "":
		return false
	}
	return ap > bp
}
