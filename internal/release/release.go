// Package release fetches and verifies Spudshell releases.
//
// A release is a GitHub Release whose assets are:
//
//	manifest.json      version, expiry and one entry per platform artifact
//	manifest.json.sig  base64 of the raw Ed25519 signature over manifest.json
//	spudshell-<version>-<os>-<arch>.tar.gz
//	install.sh
//
// The signature is plain Ed25519 so it can be produced with
// `openssl pkeyutl -sign -rawin` in CI and checked by the installer with
// `openssl pkeyutl -verify -rawin`. Agents and the helper embed the public
// key(s) in keys/*.pub (PEM, SubjectPublicKeyInfo).
package release

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

// DefaultRepo is the GitHub repository releases come from. SPUDSHELL_REPO
// overrides it ("owner/name").
const DefaultRepo = "rudrprasad05/spud-tunnels"

// TokenFile optionally holds a read-only GitHub token, for a private
// repository. It is root:spudshell 0640 so the agent and helper can read it.
const TokenFile = "/etc/spudshell/github-token"

//go:embed keys/*.pub
var keyFS embed.FS

// Manifest describes one release.
type Manifest struct {
	Version   string              `json:"version"`
	Channel   string              `json:"channel"` // stable | prerelease
	Published string              `json:"published"`
	Expires   string              `json:"expires"`
	Commit    string              `json:"commit,omitempty"`
	Artifacts map[string]Artifact `json:"artifacts"` // key: "<os>-<arch>"
}

type Artifact struct {
	File   string `json:"file"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// PublicKeys returns the embedded release keys.
func PublicKeys() ([]ed25519.PublicKey, error) {
	ents, err := keyFS.ReadDir("keys")
	if err != nil {
		return nil, err
	}
	var out []ed25519.PublicKey
	for _, e := range ents {
		b, err := keyFS.ReadFile("keys/" + e.Name())
		if err != nil {
			return nil, err
		}
		k, err := ParsePublicKey(b)
		if err != nil {
			return nil, fmt.Errorf("embedded key %s: %w", e.Name(), err)
		}
		out = append(out, k)
	}
	if len(out) == 0 {
		return nil, errors.New("no release keys are embedded in this build")
	}
	return out, nil
}

// ParsePublicKey reads a PEM SubjectPublicKeyInfo Ed25519 key (openssl pkey -pubout).
func ParsePublicKey(b []byte) (ed25519.PublicKey, error) {
	blk, _ := pem.Decode(b)
	if blk == nil {
		return nil, errors.New("not a PEM public key")
	}
	k, err := x509.ParsePKIXPublicKey(blk.Bytes)
	if err != nil {
		return nil, err
	}
	ek, ok := k.(ed25519.PublicKey)
	if !ok {
		return nil, errors.New("not an Ed25519 key")
	}
	return ek, nil
}

var (
	ErrSignature = errors.New("the release signature is invalid")
	ErrExpired   = errors.New("the release manifest has expired")
)

// Verify checks the signature (against any of keys) and the expiry, then
// parses the manifest. now is used for the expiry check.
func Verify(manifest, sig []byte, keys []ed25519.PublicKey, now time.Time) (Manifest, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(sig)))
	if err != nil || len(raw) != ed25519.SignatureSize {
		return Manifest{}, ErrSignature
	}
	ok := false
	for _, k := range keys {
		if ed25519.Verify(k, manifest, raw) {
			ok = true
			break
		}
	}
	if !ok {
		return Manifest{}, ErrSignature
	}
	var m Manifest
	if err := json.Unmarshal(manifest, &m); err != nil {
		return Manifest{}, fmt.Errorf("the release manifest is unreadable: %w", err)
	}
	exp, err := time.Parse(time.RFC3339, m.Expires)
	if err != nil {
		return Manifest{}, errors.New("the release manifest has no valid expiry")
	}
	if now.After(exp) {
		return Manifest{}, ErrExpired
	}
	if _, ok := Parse(m.Version); !ok {
		return Manifest{}, errors.New("the release manifest has no valid version")
	}
	return m, nil
}

// CheckDigest compares data with the artifact's SHA-256.
func CheckDigest(data []byte, a Artifact) error {
	sum := sha256.Sum256(data)
	if !strings.EqualFold(hex.EncodeToString(sum[:]), a.SHA256) {
		return errors.New("the downloaded artifact does not match the signed checksum")
	}
	if a.Size > 0 && int64(len(data)) != a.Size {
		return errors.New("the downloaded artifact has the wrong size")
	}
	return nil
}

// ---- source ---------------------------------------------------------------------

// Source downloads release metadata and assets from GitHub, or from any
// server with the same layout (BaseURL, for tests and local release servers).
type Source struct {
	Repo   string
	Token  string
	API    string // https://api.github.com
	Client *http.Client
	// BaseURL, when set, replaces GitHub: assets are read from
	// BaseURL/<tag>/<name> and the release list from BaseURL/releases.json.
	BaseURL string
}

// NewSource builds a Source from the environment and TokenFile.
func NewSource() *Source {
	s := &Source{Repo: DefaultRepo, API: "https://api.github.com", Client: &http.Client{Timeout: 5 * time.Minute}}
	if v := os.Getenv("SPUDSHELL_REPO"); v != "" {
		s.Repo = v
	}
	if v := os.Getenv("SPUDSHELL_RELEASE_BASE"); v != "" {
		s.BaseURL = strings.TrimRight(v, "/")
	}
	if v := os.Getenv("SPUDSHELL_GITHUB_TOKEN"); v != "" {
		s.Token = v
	} else if b, err := os.ReadFile(TokenFile); err == nil {
		s.Token = strings.TrimSpace(string(b))
	}
	return s
}

// Info is one published release.
type Info struct {
	Tag         string `json:"tag_name"`
	Prerelease  bool   `json:"prerelease"`
	Draft       bool   `json:"draft"`
	HTMLURL     string `json:"html_url"`
	PublishedAt string `json:"published_at"`
	Assets      []struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	} `json:"assets"`
}

const maxMeta = 4 << 20

func (s *Source) get(ctx context.Context, url, accept string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	// No device identifiers are sent (UPD-001).
	req.Header.Set("User-Agent", "spudshell-updater")
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	if s.Token != "" && s.BaseURL == "" {
		req.Header.Set("Authorization", "Bearer "+s.Token)
	}
	resp, err := s.Client.Do(req)
	if err != nil {
		return nil, errors.New("could not reach the release server")
	}
	defer resp.Body.Close()
	if resp.StatusCode == 404 {
		return nil, errNotFound
	}
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("the release server answered %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, errors.New("the download was interrupted")
	}
	if int64(len(b)) > limit {
		return nil, errors.New("the download is larger than allowed")
	}
	return b, nil
}

var errNotFound = errors.New("not found")

// List returns recent releases, newest first as the server orders them.
func (s *Source) List(ctx context.Context) ([]Info, error) {
	url := s.API + "/repos/" + s.Repo + "/releases?per_page=30"
	if s.BaseURL != "" {
		url = s.BaseURL + "/releases.json"
	}
	b, err := s.get(ctx, url, "application/vnd.github+json", maxMeta)
	if errors.Is(err, errNotFound) {
		if s.Token == "" {
			return nil, errors.New("no releases found (if the repository is private, put a read-only token in " + TokenFile + ")")
		}
		return nil, errors.New("no releases are published yet")
	}
	if err != nil {
		return nil, err
	}
	var out []Info
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, errors.New("the release server sent an unreadable answer")
	}
	return out, nil
}

// Latest picks the newest usable release for a channel.
func Latest(rels []Info, channel string) (Info, bool) {
	best := Info{}
	for _, r := range rels {
		if r.Draft || (channel != "prerelease" && r.Prerelease) {
			continue
		}
		if _, ok := Parse(r.Tag); !ok {
			continue
		}
		if best.Tag == "" || Newer(r.Tag, best.Tag) {
			best = r
		}
	}
	return best, best.Tag != ""
}

// Asset downloads one named asset of a tagged release.
func (s *Source) Asset(ctx context.Context, tag, name string, limit int64) ([]byte, error) {
	if s.BaseURL != "" {
		return s.get(ctx, s.BaseURL+"/"+tag+"/"+name, "", limit)
	}
	if s.Token == "" {
		b, err := s.get(ctx, "https://github.com/"+s.Repo+"/releases/download/"+tag+"/"+name, "", limit)
		if errors.Is(err, errNotFound) {
			return nil, fmt.Errorf("release %s has no %s", tag, name)
		}
		return b, err
	}
	// Private repository: resolve the asset ID through the API.
	b, err := s.get(ctx, s.API+"/repos/"+s.Repo+"/releases/tags/"+tag, "application/vnd.github+json", maxMeta)
	if err != nil {
		return nil, err
	}
	var r Info
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, errors.New("the release server sent an unreadable answer")
	}
	for _, a := range r.Assets {
		if a.Name == name {
			return s.get(ctx, s.API+"/repos/"+s.Repo+"/releases/assets/"+strconv.FormatInt(a.ID, 10), "application/octet-stream", limit)
		}
	}
	return nil, fmt.Errorf("release %s has no %s", tag, name)
}

// FetchManifest downloads and verifies a release's manifest.
func (s *Source) FetchManifest(ctx context.Context, tag string, keys []ed25519.PublicKey, now time.Time) (Manifest, error) {
	m, err := s.Asset(ctx, tag, "manifest.json", maxMeta)
	if err != nil {
		return Manifest{}, err
	}
	sig, err := s.Asset(ctx, tag, "manifest.json.sig", 4096)
	if err != nil {
		return Manifest{}, err
	}
	man, err := Verify(m, sig, keys, now)
	if err != nil {
		return Manifest{}, err
	}
	if strings.TrimPrefix(man.Version, "v") != strings.TrimPrefix(tag, "v") {
		return Manifest{}, errors.New("the signed manifest is for a different version than the release tag")
	}
	return man, nil
}

// ---- versions -------------------------------------------------------------------

type Semver struct {
	Major, Minor, Patch int
	Pre                 string
}

func Parse(v string) (Semver, bool) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	core, pre, _ := strings.Cut(v, "-")
	core, _, _ = strings.Cut(core, "+")
	p := strings.Split(core, ".")
	if len(p) != 3 {
		return Semver{}, false
	}
	var n [3]int
	for i := range p {
		x, err := strconv.Atoi(p[i])
		if err != nil || x < 0 {
			return Semver{}, false
		}
		n[i] = x
	}
	return Semver{n[0], n[1], n[2], pre}, true
}

// Newer reports whether a is a higher version than b. Unparseable a is never
// newer; any valid a is newer than an unparseable b (such as "dev").
func Newer(a, b string) bool {
	x, ok1 := Parse(a)
	y, ok2 := Parse(b)
	if !ok1 {
		return false
	}
	if !ok2 {
		return true
	}
	switch {
	case x.Major != y.Major:
		return x.Major > y.Major
	case x.Minor != y.Minor:
		return x.Minor > y.Minor
	case x.Patch != y.Patch:
		return x.Patch > y.Patch
	}
	if x.Pre == y.Pre {
		return false
	}
	if x.Pre == "" {
		return true
	}
	if y.Pre == "" {
		return false
	}
	return x.Pre > y.Pre
}
