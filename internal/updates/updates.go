// Package updates reports Spudshell's own update status: installed version,
// the newest release on the device's channel (from GitHub Releases) and the
// last check. Installing is milestone M8; until then the status says so
// honestly instead of faking success.
package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spud/spudshell/internal/store"
)

// DefaultAPI is the GitHub Releases API for the project. SPUDSHELL_RELEASES_API
// overrides it (tests and local release servers).
const DefaultAPI = "https://api.github.com/repos/spudshell/spudshell/releases"

type Status struct {
	Installed        string `json:"installedVersion"`
	Channel          string `json:"channel"`
	Latest           string `json:"latestVersion,omitempty"`
	LatestURL        string `json:"latestUrl,omitempty"`
	Published        string `json:"publishedAt,omitempty"`
	CheckedAt        int64  `json:"lastChecked,omitempty"`
	LastError        string `json:"lastError,omitempty"`
	UpdateAvailable  bool   `json:"updateAvailable"`
	InstallAvailable bool   `json:"installAvailable"`
	InstallNote      string `json:"installNote"`
	AutoUpdate       bool   `json:"autoUpdate"`
}

const installNote = "Installing updates from the UI is not available in this build yet. Install new versions with the installer or your package workflow; checking for new releases works."

type Checker struct {
	DB      *store.DB
	Version string
	API     string
	Client  *http.Client
	Now     func() time.Time
}

func New(db *store.DB, version string) *Checker {
	api := os.Getenv("SPUDSHELL_RELEASES_API")
	if api == "" {
		api = DefaultAPI
	}
	return &Checker{DB: db, Version: version, API: api, Client: &http.Client{Timeout: 15 * time.Second}, Now: time.Now}
}

// Status reads the stored result.
func (c *Checker) Status(ctx context.Context, channel string) Status {
	s := Status{Installed: c.Version, Channel: channel, InstallNote: installNote}
	var ch string
	_ = c.DB.QueryRowContext(ctx, `SELECT checked_at,channel,latest,url,published,error FROM update_status WHERE id=1`).Scan(&s.CheckedAt, &ch, &s.Latest, &s.LatestURL, &s.Published, &s.LastError)
	if ch != channel && s.CheckedAt > 0 {
		// The channel changed since the last check; the stored result is not for it.
		s.Latest, s.LatestURL, s.Published, s.CheckedAt = "", "", "", 0
	}
	s.UpdateAvailable = s.Latest != "" && Newer(s.Latest, c.Version)
	return s
}

type release struct {
	Tag         string `json:"tag_name"`
	Prerelease  bool   `json:"prerelease"`
	Draft       bool   `json:"draft"`
	HTMLURL     string `json:"html_url"`
	PublishedAt string `json:"published_at"`
}

// Check fetches the release list anonymously: no device identifiers are sent
// (UPD-001) and the User-Agent carries only the product name.
func (c *Checker) Check(ctx context.Context, channel string) (Status, error) {
	req, _ := http.NewRequestWithContext(ctx, "GET", c.API+"?per_page=30", nil)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "spudshell-update-check")
	resp, err := c.Client.Do(req)
	var rels []release
	if err == nil {
		defer resp.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		switch {
		case resp.StatusCode == 404:
			err = errors.New("no releases are published yet")
		case resp.StatusCode != 200:
			err = fmt.Errorf("the release server answered %d", resp.StatusCode)
		default:
			if e := json.Unmarshal(b, &rels); e != nil {
				err = errors.New("the release server sent an unreadable answer")
			}
		}
	} else {
		err = errors.New("could not reach the release server")
	}
	now := c.Now().Unix()
	if err != nil {
		_, _ = c.DB.ExecContext(ctx, `UPDATE update_status SET checked_at=?,channel=?,error=? WHERE id=1`, now, channel, err.Error())
		return c.Status(ctx, channel), err
	}
	best := release{}
	for _, r := range rels {
		if r.Draft || (channel != "prerelease" && r.Prerelease) {
			continue
		}
		if _, ok := parse(r.Tag); !ok {
			continue
		}
		if best.Tag == "" || Newer(r.Tag, best.Tag) {
			best = r
		}
	}
	_, err = c.DB.ExecContext(ctx, `UPDATE update_status SET checked_at=?,channel=?,latest=?,url=?,published=?,error='' WHERE id=1`, now, channel, best.Tag, best.HTMLURL, best.PublishedAt)
	return c.Status(ctx, channel), err
}

// Run checks every 6 hours with jitter.
func (c *Checker) Run(ctx context.Context, channel func() string) {
	for {
		_, _ = c.Check(ctx, channel())
		jitter := time.Duration(c.Now().UnixNano()%int64(30*time.Minute)) - 15*time.Minute
		select {
		case <-ctx.Done():
			return
		case <-time.After(6*time.Hour + jitter):
		}
	}
}

// ---- versions ------------------------------------------------------------------

type semver struct {
	major, minor, patch int
	pre                 string
}

func parse(v string) (semver, bool) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	core, pre, _ := strings.Cut(v, "-")
	core, _, _ = strings.Cut(core, "+")
	p := strings.Split(core, ".")
	if len(p) != 3 {
		return semver{}, false
	}
	var n [3]int
	for i := range p {
		x, err := strconv.Atoi(p[i])
		if err != nil || x < 0 {
			return semver{}, false
		}
		n[i] = x
	}
	return semver{n[0], n[1], n[2], pre}, true
}

// Newer reports whether a is a higher version than b. Unparseable versions
// (such as "dev") are never newer and never older.
func Newer(a, b string) bool {
	x, ok1 := parse(a)
	y, ok2 := parse(b)
	if !ok1 {
		return false
	}
	if !ok2 {
		return true
	}
	switch {
	case x.major != y.major:
		return x.major > y.major
	case x.minor != y.minor:
		return x.minor > y.minor
	case x.patch != y.patch:
		return x.patch > y.patch
	}
	if x.pre == y.pre {
		return false
	}
	if x.pre == "" {
		return true
	}
	if y.pre == "" {
		return false
	}
	return x.pre > y.pre
}
