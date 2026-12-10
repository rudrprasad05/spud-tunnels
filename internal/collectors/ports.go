package collectors

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/hex"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/spud/spudshell/internal/helper"
)

// Listener is one listening socket (INS-006).
type Listener struct {
	Proto         string `json:"protocol"`
	Address       string `json:"address"`
	Port          int    `json:"port"`
	Process       string `json:"process,omitempty"`
	PID           int    `json:"pid,omitempty"`
	AllInterfaces bool   `json:"allInterfaces"`
	OwnerKnown    bool   `json:"ownerKnown"`
	Web           string `json:"web,omitempty"` // http | https when it answered a probe
}

// LinkSuggestion is a port that answers HTTP(S); the owner confirms it.
type LinkSuggestion struct {
	Port   int    `json:"port"`
	Scheme string `json:"scheme"`
	Title  string `json:"title,omitempty"`
}

type PortsSnapshot struct {
	Listeners   []Listener       `json:"listeners"`
	Suggestions []LinkSuggestion `json:"suggestions"`
}

type Ports struct{ OwnPorts []int }

func (Ports) Name() string             { return "ports" }
func (Ports) OptIn() string            { return "ports" }
func (Ports) Interval() time.Duration  { return time.Minute }
func (Ports) Platform() (bool, string) { return Linux() }
func (Ports) Storage() Storage         { return Storage{SnapshotKinds: []string{"ports"}} }

type sock struct {
	proto string
	ip    net.IP
	port  int
	inode uint64
}

func parseHexIP(h string) net.IP {
	b, err := hex.DecodeString(h)
	if err != nil {
		return nil
	}
	if len(b) == 4 {
		return net.IPv4(b[3], b[2], b[1], b[0])
	}
	if len(b) == 16 {
		ip := make(net.IP, 16)
		for i := 0; i < 4; i++ {
			for j := 0; j < 4; j++ {
				ip[i*4+j] = b[i*4+3-j]
			}
		}
		return ip
	}
	return nil
}

// readSockets parses a /proc/net table. TCP: state 0A (listen). UDP: bound
// sockets with no remote peer.
func readSockets(path, proto string) []sock {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []sock
	s := bufio.NewScanner(f)
	s.Scan() // header
	for s.Scan() {
		fl := strings.Fields(s.Text())
		if len(fl) < 10 {
			continue
		}
		if strings.HasPrefix(proto, "tcp") && fl[3] != "0A" {
			continue
		}
		if strings.HasPrefix(proto, "udp") && !strings.HasPrefix(fl[2], "00000000:0000") && !strings.HasPrefix(fl[2], "00000000000000000000000000000000:0000") {
			continue
		}
		ah, ph, ok := strings.Cut(fl[1], ":")
		if !ok {
			continue
		}
		port, _ := strconv.ParseUint(ph, 16, 32)
		ino, _ := strconv.ParseUint(fl[9], 10, 64)
		ip := parseHexIP(ah)
		if ip == nil || port == 0 {
			continue
		}
		out = append(out, sock{proto: proto, ip: ip, port: int(port), inode: ino})
	}
	return out
}

func ownSocketOwners() map[uint64]helper.SocketOwner {
	out := map[uint64]helper.SocketOwner{}
	dirs, _ := filepath.Glob("/proc/[0-9]*")
	for _, d := range dirs {
		fds, err := os.ReadDir(filepath.Join(d, "fd"))
		if err != nil {
			continue
		}
		pid, _ := strconv.Atoi(filepath.Base(d))
		comm, _ := os.ReadFile(filepath.Join(d, "comm"))
		for _, fd := range fds {
			l, err := os.Readlink(filepath.Join(d, "fd", fd.Name()))
			if err == nil && strings.HasPrefix(l, "socket:[") {
				n, _ := strconv.ParseUint(strings.TrimSuffix(strings.TrimPrefix(l, "socket:["), "]"), 10, 64)
				out[n] = helper.SocketOwner{Inode: n, PID: pid, Name: strings.TrimSpace(string(comm))}
			}
		}
	}
	return out
}

var titleRe = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)

// probeWeb asks a local port whether it speaks HTTP or HTTPS.
func probeWeb(ctx context.Context, port int) (scheme, title string) {
	cl := &http.Client{Timeout: 1500 * time.Millisecond, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for _, sc := range []string{"http", "https"} {
		req, _ := http.NewRequestWithContext(ctx, "GET", fmt.Sprintf("%s://127.0.0.1:%d/", sc, port), nil)
		resp, err := cl.Do(req)
		if err != nil {
			continue
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
		resp.Body.Close()
		if m := titleRe.FindSubmatch(b); m != nil {
			title = strings.TrimSpace(html.UnescapeString(string(m[1])))
			if len(title) > 60 {
				title = title[:60]
			}
		}
		return sc, title
	}
	return "", ""
}

func (p Ports) Collect(ctx context.Context, env *Env) error {
	var socks []sock
	for _, t := range []struct{ f, p string }{{"/proc/net/tcp", "tcp"}, {"/proc/net/tcp6", "tcp6"}, {"/proc/net/udp", "udp"}, {"/proc/net/udp6", "udp6"}} {
		socks = append(socks, readSockets(t.f, t.p)...)
	}
	owners := ownSocketOwners()
	var missing bool
	for _, s := range socks {
		if _, ok := owners[s.inode]; !ok {
			missing = true
		}
	}
	if missing && env.Helper != nil && env.Helper.Available() {
		var more []helper.SocketOwner
		if env.Helper.Call(ctx, helper.OpReadSockets, nil, &more) == nil {
			for _, o := range more {
				owners[o.Inode] = o
			}
		}
	}
	own := map[int]bool{}
	for _, o := range p.OwnPorts {
		own[o] = true
	}
	snap := PortsSnapshot{Listeners: []Listener{}, Suggestions: []LinkSuggestion{}}
	seen := map[string]bool{}
	probed := map[int]bool{}
	for _, s := range socks {
		key := fmt.Sprintf("%s/%s/%d", strings.TrimSuffix(s.proto, "6"), s.ip, s.port)
		if seen[key] {
			continue
		}
		seen[key] = true
		l := Listener{Proto: strings.TrimSuffix(s.proto, "6"), Address: s.ip.String(), Port: s.port, AllInterfaces: s.ip.IsUnspecified()}
		if o, ok := owners[s.inode]; ok {
			l.Process, l.PID, l.OwnerKnown = o.Name, o.PID, true
		}
		if l.Proto == "tcp" && !own[s.port] && !probed[s.port] && len(probed) < 40 && (s.ip.IsUnspecified() || s.ip.IsLoopback() || true) {
			probed[s.port] = true
			if sc, title := probeWeb(ctx, s.port); sc != "" {
				l.Web = sc
				snap.Suggestions = append(snap.Suggestions, LinkSuggestion{Port: s.port, Scheme: sc, Title: title})
			}
		}
		snap.Listeners = append(snap.Listeners, l)
	}
	sort.Slice(snap.Listeners, func(i, j int) bool {
		if snap.Listeners[i].Port != snap.Listeners[j].Port {
			return snap.Listeners[i].Port < snap.Listeners[j].Port
		}
		return snap.Listeners[i].Proto < snap.Listeners[j].Proto
	})
	sort.Slice(snap.Suggestions, func(i, j int) bool { return snap.Suggestions[i].Port < snap.Suggestions[j].Port })
	return SaveSnapshot(ctx, env.DB, env.Now().Unix(), "ports", snap)
}
