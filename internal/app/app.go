// Package app wires the agent together: listener, collectors, fleet and API.
package app

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/spud/spudshell/internal/alerts"
	"github.com/spud/spudshell/internal/api"
	"github.com/spud/spudshell/internal/collectors"
	"github.com/spud/spudshell/internal/fleet"
	"github.com/spud/spudshell/internal/helper"
	"github.com/spud/spudshell/internal/logx"
	"github.com/spud/spudshell/internal/node"
	"github.com/spud/spudshell/internal/notify"
	"github.com/spud/spudshell/internal/statedir"
	"github.com/spud/spudshell/internal/tlsutil"
	"github.com/spud/spudshell/internal/transport"
	tsport "github.com/spud/spudshell/internal/transport/tailscale"
	"github.com/spud/spudshell/internal/updates"
	"github.com/spud/spudshell/internal/webui"
)

// Port is where the agent serves the UI and /peer/v1.
const Port = 7443

type Options struct {
	Version, Commit, BuildTime string
	Stdout                     io.Writer
	// Transports overrides the default (tailscale), for tests.
	Transports []transport.PeerTransport
	// ReadyAddr receives the listening address(es) once serving (tests).
	ReadyAddr chan<- string
}

// DevInsecure reports whether the loopback development listener is requested.
func DevInsecure() bool { return os.Getenv("SPUDSHELL_DEV_INSECURE_LISTEN") == "1" }

func Run(ctx context.Context, o Options) error {
	if o.Stdout == nil {
		o.Stdout = os.Stderr
	}
	dev := DevInsecure()
	if dev && ReleaseBuild {
		return errors.New("SPUDSHELL_DEV_INSECURE_LISTEN is refused in release builds")
	}
	dir, err := statedir.Ensure()
	if err != nil {
		return err
	}
	var keep atomic.Bool
	sink := collectors.NewAgentLogSink(o.Stdout, keep.Load)
	log := logx.New(sink, slog.LevelInfo)

	ts := o.Transports
	if len(ts) == 0 {
		ts = []transport.PeerTransport{tsport.New()}
	}
	mux := transport.NewMux(ts...)
	n, err := node.Open(dir, "", false, mux)
	if err != nil {
		return err
	}
	defer n.Close()
	cfg := n.Settings.Get(ctx)
	keep.Store(cfg.On("logs"))

	port := Port
	listen := ""
	if dev {
		listen = os.Getenv("SPUDSHELL_LISTEN")
		if listen == "" {
			listen = "127.0.0.1:" + strconv.Itoa(Port)
		}
		if h, p, err := net.SplitHostPort(listen); err == nil {
			if ip := net.ParseIP(h); ip == nil || !ip.IsLoopback() {
				return errors.New("the development listener must be a loopback address")
			}
			port, _ = strconv.Atoi(p)
		}
	}

	helperClient := helper.NewClient("")
	env := &collectors.Env{DB: n.DB, Settings: n.Settings, Helper: helperClient, Transport: mux, Log: log, Now: time.Now, Version: o.Version, StateDir: dir}
	mgr := collectors.NewManager(env,
		collectors.Host{}, collectors.TransportStatus{}, collectors.SystemMetrics{}, &collectors.Throughput{}, collectors.Battery{},
		&collectors.Processes{}, collectors.Docker{}, collectors.Services{}, collectors.Checks{}, collectors.OSUpdates{},
		collectors.DiskHealth{}, collectors.Ports{OwnPorts: []int{port}}, collectors.Security{}, collectors.LogsCollector{Sink: sink})
	eval := &alerts.Evaluator{Env: env}
	disp := &notify.Dispatcher{Recs: n.Records, DB: n.DB, Log: log}
	eval.OnTransition = func(ctx context.Context, t alerts.Transition) {
		disp.Notify(ctx, notify.Event{Device: n.Self.DisplayName, Rule: t.Incident.Rule, Subject: t.Incident.Subject,
			Severity: string(t.Incident.Severity), Kind: t.Kind, Message: t.Incident.Message, Since: t.Incident.Since})
	}
	eval.Fleet = func(ctx context.Context) (string, []alerts.PeerView) {
		var out []alerts.PeerView
		for _, p := range n.Fleet.Others(ctx) {
			r := n.Fleet.Reach(ctx, p.ID)
			out = append(out, alerts.PeerView{ID: p.ID, Name: p.Name, Online: r == fleet.Online || r == fleet.Unreachable,
				Offline: r == fleet.Offline, LastSeen: n.Fleet.State(ctx, p.ID).LastSeen})
		}
		return n.Self.ID, out
	}
	upd := updates.New(n.DB, o.Version)
	upd.Helper, upd.Settings, upd.Log = helperClient, n.Settings, log
	allow := os.Getenv("SPUDSHELL_ALLOWLIST_FILE")
	if allow == "" {
		allow = "/etc/spudshell/restart-allowlist"
	}

	srv := &api.Server{
		Self: n.Self, Build: api.BuildInfo{Version: o.Version, Commit: o.Commit, BuildTime: o.BuildTime, GoVersion: runtime.Version(), OS: runtime.GOOS, Arch: runtime.GOARCH},
		DevMode: dev, DB: n.DB, Settings: n.Settings, Records: n.Records, Audit: n.Audit, Fleet: n.Fleet, Creds: n.Creds,
		Collectors: mgr, Env: env, Helper: helperClient, Eval: eval, Notify: disp, Updates: upd, Tr: mux, UI: webui.FS(), Log: log, StartedAt: time.Now(), AllowlistFile: allow,
	}
	srv.Sessions = newSessions(n)
	srv.Limiter = newLimiter(n)
	hb := &fleet.Heartbeater{F: n.Fleet, Version: o.Version, Summary: srv.HeartbeatSummary}
	srv.Heartbeat = hb

	// Listener and certificates.
	devCert, err := tlsutil.DeviceCertificate(n.Self)
	if err != nil {
		return err
	}
	var browser atomic.Pointer[tls.Certificate]
	var certInfo atomic.Pointer[tlsutil.CertInfo]
	loadBrowserCert := func() {
		for _, t := range ts {
			crt, key, _, err := t.BrowserCertificate(ctx, dir)
			if err != nil {
				continue
			}
			if c, err := tls.LoadX509KeyPair(crt, key); err == nil {
				browser.Store(&c)
				ci := tlsutil.Describe(c, t.Kind())
				if t.Kind() == "tailscale" {
					ci.Trusted = true
				}
				certInfo.Store(&ci)
				return
			}
		}
		names := []string{"localhost", "127.0.0.1"}
		c, err := tlsutil.SelfSigned(dir, names)
		if err != nil {
			log.Error("could not create a self-signed certificate", "error", err)
			return
		}
		browser.Store(&c)
		ci := tlsutil.Describe(c, "self-signed")
		certInfo.Store(&ci)
	}
	if dev {
		c, err := tlsutil.SelfSigned(dir, []string{"localhost", "127.0.0.1", "::1"})
		if err != nil {
			return err
		}
		browser.Store(&c)
		ci := tlsutil.Describe(c, "self-signed")
		certInfo.Store(&ci)
	} else {
		loadBrowserCert()
	}
	srv.Cert = func() tlsutil.CertInfo {
		if c := certInfo.Load(); c != nil {
			return *c
		}
		return tlsutil.CertInfo{Source: "none"}
	}
	tlsCfg := srv.TLSConfig(devCert, func() (*tls.Certificate, error) {
		if c := browser.Load(); c != nil {
			return c, nil
		}
		return nil, errors.New("no certificate available")
	})

	// The agent is healthy once its state opened and migrated; the helper's
	// post-update health gate waits for this. It is reported before waiting
	// for Tailscale so an update during a Tailscale outage is not rolled back.
	go upd.ReportReady(ctx)
	// Updates run even while Tailscale is down, so a fix can still arrive.
	updCtx, updCancel := context.WithCancel(ctx)
	updDone := make(chan struct{})
	go func() {
		defer close(updDone)
		upd.Run(updCtx, func() string { return n.Settings.Get(updCtx).UpdateChannel })
	}()
	defer func() { updCancel(); <-updDone }()

	addrs, err := bindAddresses(ctx, ts, dev, listen, port, log)
	if err != nil {
		return err
	}
	if len(addrs) == 0 {
		return ctx.Err()
	}

	// Our own peer record, with typed endpoints.
	var eps []transport.Endpoint
	for _, a := range addrs {
		eps = append(eps, transport.Endpoint{Kind: tsport.Kind, Address: a})
	}
	if len(eps) > 1 {
		eps = eps[:1]
	}
	if err := n.Fleet.EnsureSelf(ctx, eps); err != nil {
		return err
	}

	srv.ReconcileReboot(ctx)
	httpSrv := &http.Server{Handler: srv.Handler(), TLSConfig: tlsCfg, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 60 * time.Second, WriteTimeout: 90 * time.Second, IdleTimeout: 2 * time.Minute,
		ErrorLog: slog.NewLogLogger(log.Handler(), slog.LevelWarn)}

	var wg sync.WaitGroup
	bg := func(f func(context.Context)) {
		wg.Add(1)
		go func() { defer wg.Done(); f(ctx) }()
	}
	bg(mgr.Run)
	bg(collectors.Maintenance{Env: env}.Run)
	bg(eval.Run)
	bg(hb.Run)
	bg(func(c context.Context) { // keep the LAN details others wake this device with current
		t := time.NewTicker(time.Hour)
		defer t.Stop()
		for {
			select {
			case <-c.Done():
				return
			case <-t.C:
				if err := n.Fleet.RefreshLAN(c); err != nil {
					log.Warn("could not refresh LAN interfaces", "err", err)
				}
			}
		}
	})
	bg(func(c context.Context) { // opt-in changes made by the CLI or UI reach the log sink
		t := time.NewTicker(5 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-c.Done():
				return
			case <-t.C:
				n.Settings.Invalidate()
				keep.Store(n.Settings.Get(c).On("logs"))
			}
		}
	})
	if !dev {
		bg(func(c context.Context) { // renew the browser certificate well before expiry
			t := time.NewTicker(12 * time.Hour)
			defer t.Stop()
			for {
				select {
				case <-c.Done():
					return
				case <-t.C:
					if ci := certInfo.Load(); ci == nil || ci.DaysLeft < 30 || ci.Source != "tailscale" {
						loadBrowserCert()
					}
				}
			}
		})
	}

	errc := make(chan error, len(addrs))
	for _, a := range addrs {
		ln, err := net.Listen("tcp", a)
		if err != nil {
			return fmt.Errorf("cannot listen on %s: %w", a, err)
		}
		log.Info("spudshell agent listening", "address", a, "device", n.Self.DisplayName, "version", o.Version, "dev", dev)
		go func() { errc <- httpSrv.Serve(tls.NewListener(ln, tlsCfg)) }()
		if o.ReadyAddr != nil {
			select {
			case o.ReadyAddr <- ln.Addr().String():
			default:
			}
		}
	}
	select {
	case <-ctx.Done():
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			log.Error("server stopped", "error", err)
		}
	}
	sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(sctx)
	wg.Wait()
	return nil
}

// bindAddresses decides where to listen. Production: only the transport's
// addresses (Tailscale). It waits for Tailscale instead of falling back to a
// wider listener. Development: the one loopback address.
func bindAddresses(ctx context.Context, ts []transport.PeerTransport, dev bool, listen string, port int, log *slog.Logger) ([]string, error) {
	if dev {
		return []string{listen}, nil
	}
	for {
		var out []string
		for _, t := range ts {
			as, err := t.ListenAddresses(ctx)
			if err != nil {
				log.Warn("waiting for the transport", "transport", t.Kind(), "error", err)
				continue
			}
			for _, a := range as {
				out = append(out, net.JoinHostPort(a, strconv.Itoa(port)))
			}
		}
		if len(out) > 0 {
			return out, nil
		}
		select {
		case <-ctx.Done():
			return nil, nil
		case <-time.After(10 * time.Second):
		}
	}
}
