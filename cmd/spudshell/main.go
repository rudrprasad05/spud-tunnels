// spudshell is the command-line companion of the agent: setup, pairing,
// recovery and local troubleshooting. It uses the same state directory
// resolution as the agent.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"
	"rsc.io/qr"

	"github.com/spud/spudshell/internal/fleet"
	"github.com/spud/spudshell/internal/helper"
	"github.com/spud/spudshell/internal/identity"
	"github.com/spud/spudshell/internal/node"
	"github.com/spud/spudshell/internal/platform"
	"github.com/spud/spudshell/internal/release"
	"github.com/spud/spudshell/internal/settings"
	"github.com/spud/spudshell/internal/statedir"
	"github.com/spud/spudshell/internal/transport"
	tsport "github.com/spud/spudshell/internal/transport/tailscale"
	"github.com/spud/spudshell/internal/wol"
)

var version = "dev"

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	args := os.Args[2:]
	switch os.Args[1] {
	case "version", "--version":
		fmt.Printf("spudshell %s\n", version)
		return
	case "init":
		err = cmdInit(args)
	case "pair":
		err = cmdPair(args)
	case "join":
		err = cmdJoin(args)
	case "device":
		err = cmdDevice(args)
	case "auth":
		err = cmdAuth(args)
	case "actions":
		err = cmdActions(args)
	case "status":
		err = cmdStatus(args)
	case "doctor":
		err = cmdDoctor(args)
	case "logs":
		err = cmdLogs(args)
	case "update":
		err = cmdUpdate(args)
	case "uninstall":
		err = cmdUninstall(args)
	case "wake":
		err = cmdWake(args)
	case "help", "-h", "--help":
		usage()
		return
	default:
		usage()
		os.Exit(2)
	}
	afterRoot(os.Args[1], err)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

// afterRoot runs after a command executed as root on an installed device: it
// gives the system state directory back to the service account (files the
// command created are root-owned otherwise) and, after init or join, starts
// the agent.
func afterRoot(cmd string, cmdErr error) {
	if os.Geteuid() != 0 || (runtime.GOOS != "linux" && !platform.Darwin) || os.Getenv(statedir.EnvVar) != "" {
		return
	}
	dir := statedir.Resolve()
	u, err := user.Lookup("spudshell")
	if err != nil {
		return
	}
	st, err := os.Stat(dir)
	if err != nil {
		return
	}
	sys, ok := st.Sys().(*syscall.Stat_t)
	if !ok || strconv.Itoa(int(sys.Uid)) != u.Uid {
		return // not the installed layout (the installer creates it owned by spudshell)
	}
	uid, _ := strconv.Atoi(u.Uid)
	gid, _ := strconv.Atoi(u.Gid)
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil {
			_ = os.Lchown(p, uid, gid)
		}
		return nil
	})
	if cmdErr != nil || (cmd != "init" && cmd != "join") {
		return
	}
	if _, err := os.Stat(filepath.Join(platform.UnitDir, platform.AgentUnit)); err != nil {
		return
	}
	if err := startAgent(); err != nil {
		fmt.Fprintf(os.Stderr, "could not start the agent: %s\n", err)
		return
	}
	fmt.Println("The Spudshell agent is running. Open https://<this-device>.<your-tailnet>.ts.net:7443 from any device on your tailnet.")
}

// startAgent enables the agent service and starts it.
func startAgent() error {
	if platform.Darwin {
		return platform.Launchctl(context.Background(), "restart", platform.AgentUnit)
	}
	if out, err := exec.Command("systemctl", "enable", "--now", platform.AgentUnit).CombinedOutput(); err != nil {
		return fmt.Errorf("%s\nStart it with: sudo systemctl enable --now spudshell-agent", strings.TrimSpace(string(out)))
	}
	return nil
}

func usage() {
	fmt.Println(`usage: spudshell <command>

  init                         create this fleet: device name, password, TOTP, recovery codes
  pair                         print a single-use pairing code for another device
  join <address>               pair this device with a hub (asks for the code)
  device list|rename|remove    manage devices in the fleet
  wake <device|target|MAC>     send a Wake-on-LAN packet from this device to its LAN
  auth reset                   reset the owner's credentials (root)
  actions allow-restart <unit> | deny-restart <unit> | list   edit the restart allowlist (root)
  actions allow-delete <folder> | deny-delete <folder>        edit the delete allowlist (root)
  status                       show this device's state
  doctor                       check this device and suggest fixes
  logs [-n N]                  show recent agent logs
  update status|check|apply|rollback   show, check, install (root) or roll back (root) Spudshell updates
  uninstall [--purge] [--yes]  remove Spudshell from this device (root); --purge also deletes its data
  version`)
}

func hostName() string {
	h, err := os.Hostname()
	if err != nil || h == "" {
		return "device"
	}
	return h
}

func tsMux() *transport.Mux { return transport.NewMux(tsport.New()) }

func openNode(create bool, name string) (*node.Node, error) {
	return node.Open("", name, create, tsMux())
}

// ---- prompts ----------------------------------------------------------------------------

var stdin = bufio.NewReader(os.Stdin)

func ask(prompt, def string) string {
	if def != "" {
		fmt.Printf("%s [%s]: ", prompt, def)
	} else {
		fmt.Printf("%s: ", prompt)
	}
	s, _ := stdin.ReadString('\n')
	s = strings.TrimSpace(s)
	if s == "" {
		return def
	}
	return s
}

func askYes(prompt string) bool {
	return strings.HasPrefix(strings.ToLower(ask(prompt+" (y/N)", "n")), "y")
}

// secret reads without echo from a terminal, or one line from a pipe.
func secret(prompt string) (string, error) {
	fmt.Fprint(os.Stderr, prompt+": ")
	if term.IsTerminal(int(syscall.Stdin)) {
		b, err := term.ReadPassword(int(syscall.Stdin))
		fmt.Fprintln(os.Stderr)
		return string(b), err
	}
	s, err := stdin.ReadString('\n')
	fmt.Fprintln(os.Stderr)
	return strings.TrimRight(s, "\r\n"), err
}

func newPassword() (string, error) {
	for {
		p1, err := secret("New password (at least 12 characters)")
		if err != nil {
			return "", err
		}
		if len(p1) < 12 {
			fmt.Println("That password is too short.")
			if !term.IsTerminal(int(syscall.Stdin)) {
				return "", errors.New("password must be at least 12 characters")
			}
			continue
		}
		p2, err := secret("Repeat the password")
		if err != nil {
			return "", err
		}
		if p1 != p2 {
			fmt.Println("The passwords do not match.")
			if !term.IsTerminal(int(syscall.Stdin)) {
				return "", errors.New("passwords do not match")
			}
			continue
		}
		return p1, nil
	}
}

func printQR(text string) {
	c, err := qr.Encode(text, qr.M)
	if err != nil {
		return
	}
	const border = 2
	get := func(x, y int) bool { return x >= 0 && y >= 0 && x < c.Size && y < c.Size && c.Black(x, y) }
	for y := -border; y < c.Size+border; y += 2 {
		var sb strings.Builder
		for x := -border; x < c.Size+border; x++ {
			top, bot := get(x, y), get(x, y+1)
			switch {
			case top && bot:
				sb.WriteString("█")
			case top:
				sb.WriteString("▀")
			case bot:
				sb.WriteString("▄")
			default:
				sb.WriteString(" ")
			}
		}
		fmt.Println(sb.String())
	}
}

// ---- init ---------------------------------------------------------------------------------

func cmdInit(args []string) error {
	fs := flag.NewFlagSet("init", flag.ExitOnError)
	name := fs.String("name", "", "display name for this device")
	enable := fs.String("enable", "", "comma-separated data sources to turn on without asking")
	retention := fs.Int("retention-days", 0, "retention in days (default 7)")
	_ = fs.Parse(args)
	dir := statedir.Resolve()
	if _, err := identity.Load(dir); err == nil {
		n, err := node.Open(dir, "", false, tsMux())
		if err == nil {
			defer n.Close()
			if n.Creds.Initialised(context.Background()) {
				return errors.New("this device is already part of a fleet; to change credentials use `spudshell auth reset`")
			}
		}
	}
	dn := *name
	if dn == "" {
		dn = ask("Name for this device", hostName())
	}
	n, err := openNode(true, dn)
	if err != nil {
		return err
	}
	defer n.Close()
	ctx := context.Background()
	fmt.Printf("\nDevice %q created.\nID: %s\nKey fingerprint: %s\n\n", n.Self.DisplayName, n.Self.ID, identity.Fingerprint(n.Self.PublicKey))
	pw, err := newPassword()
	if err != nil {
		return err
	}
	setup, err := n.Creds.Create(ctx, pw, n.Self.DisplayName)
	if err != nil {
		return err
	}
	fmt.Println("\nScan this with your authenticator app:")
	printQR(setup.OtpauthURL)
	fmt.Printf("\nOr enter this secret by hand: %s\n\nRecovery codes. Each works once. They are shown only now; store them somewhere safe:\n", setup.TOTPSecret)
	for _, c := range setup.RecoveryCodes {
		fmt.Println("  ", c)
	}
	if err := n.Fleet.EnsureSelf(ctx, nil); err != nil {
		return err
	}
	cfg := n.Settings.Get(ctx)
	if *retention > 0 {
		cfg.RetentionDays = *retention
	}
	if *enable != "" {
		for _, k := range strings.Split(*enable, ",") {
			if !validSource(strings.TrimSpace(k)) {
				return fmt.Errorf("unknown data source %q", k)
			}
			cfg.Optins[strings.TrimSpace(k)] = true
		}
	} else if term.IsTerminal(int(syscall.Stdin)) {
		fmt.Println("\nSpudshell collects nothing about this device until you say so. Each source below is explained; answer y to turn it on.")
		for _, i := range settings.Catalog {
			fmt.Printf("\n%s: %s\n  Privacy: %s\n", i.Title, i.Description, i.Privacy)
			if askYes("Turn it on?") {
				cfg.Optins[i.Key] = true
			}
		}
	}
	cfg.Confirmed = true
	if err := n.Settings.Save(ctx, cfg); err != nil {
		return err
	}
	fmt.Printf("\nEstimated storage for the chosen sources over %d days: about %s (an estimate; actual use is shown in the UI).\n", cfg.RetentionDays, human(settings.EstimateBytes(cfg)))
	n.Audit.Write(ctx, "owner", "", "init", n.Self.ID, "ok", "fleet created")
	fmt.Println("\nDone. Start the agent, then open https://<this device>.ts.net:7443 over Tailscale.")
	return nil
}

func validSource(k string) bool {
	for _, x := range settings.Keys {
		if x == k {
			return true
		}
	}
	return false
}

func human(b int64) string {
	switch {
	case b >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(b)/(1<<30))
	case b >= 1<<20:
		return fmt.Sprintf("%.0f MB", float64(b)/(1<<20))
	default:
		return fmt.Sprintf("%d KB", b>>10)
	}
}

// ---- pair / join ---------------------------------------------------------------------------------

func localAddrs() []string {
	st := tsport.New().Status(context.Background())
	var out []string
	if st.DNSName != "" {
		out = append(out, net.JoinHostPort(st.DNSName, "7443"))
	}
	for _, a := range st.Addresses {
		out = append(out, net.JoinHostPort(a, "7443"))
	}
	return out
}

func cmdPair(args []string) error {
	n, err := openNode(false, "")
	if err != nil {
		return err
	}
	defer n.Close()
	if !n.Creds.Initialised(context.Background()) {
		return errors.New("this device has no fleet yet; run `spudshell init` first")
	}
	code, err := n.Fleet.CreateCode(context.Background(), "owner")
	if err != nil {
		return err
	}
	fmt.Printf("Pairing code (single use, valid 15 minutes):\n\n    %s\n\n", code.Code)
	fmt.Printf("On the new device, run:  spudshell join <address>\n")
	if as := localAddrs(); len(as) > 0 {
		fmt.Println("Addresses for this device:")
		for _, a := range as {
			fmt.Println("   ", a)
		}
	}
	fmt.Printf("This device's key fingerprint (compare it with the one the new device shows): %s\n", identity.Fingerprint(n.Self.PublicKey))
	return nil
}

func cmdJoin(args []string) error {
	fs := flag.NewFlagSet("join", flag.ExitOnError)
	name := fs.String("name", "", "display name for this device")
	endpoint := fs.String("endpoint", "", "this device's own address (host:port) for peers to reach; default: Tailscale")
	_ = fs.Parse(args)
	if fs.NArg() != 1 {
		return errors.New("usage: spudshell join [--name N] <hub-address>   (the code is asked for; never put it on the command line)")
	}
	hub := strings.TrimSpace(fs.Arg(0))
	// Accept a pasted URL such as https://host:7443/ as well as host[:port].
	if i := strings.Index(hub, "://"); i >= 0 {
		hub = hub[i+3:]
	}
	if i := strings.IndexAny(hub, "/?#"); i >= 0 {
		hub = hub[:i]
	}
	if hub == "" {
		return errors.New("the hub address is empty")
	}
	if _, _, err := net.SplitHostPort(hub); err != nil {
		hub = net.JoinHostPort(hub, "7443")
	}
	dn := *name
	if dn == "" {
		dn = ask("Name for this device", hostName())
	}
	n, err := openNode(true, dn)
	if err != nil {
		return err
	}
	defer n.Close()
	ctx := context.Background()
	if n.Creds.Initialised(ctx) {
		return errors.New("this device already belongs to a fleet")
	}
	code, err := secret("Pairing code")
	if err != nil {
		return err
	}
	var own []transport.Endpoint
	if *endpoint != "" {
		own = []transport.Endpoint{{Kind: tsport.Kind, Address: *endpoint}}
	} else if as := localAddrs(); len(as) > 0 {
		own = []transport.Endpoint{{Kind: tsport.Kind, Address: as[len(as)-1]}}
		if len(as) > 1 {
			own[0].Address = as[1]
		}
	}
	res, err := n.Fleet.Join(ctx, hub, code, own, &net.Dialer{Timeout: 10 * time.Second})
	if err != nil {
		return err
	}
	if err := n.Fleet.EnsureSelf(ctx, own); err != nil {
		return err
	}
	fmt.Printf("\nPaired with %q.\nCompare these fingerprints with the ones shown by the hub (`spudshell pair`):\n  hub:  %s\n  this: %s\n", res.HubName, res.HubFingerprint, res.OwnFingerprint)
	fmt.Println("\nStart the agent on this device. Optional data collection stays off until you enable it in the UI.")
	return nil
}

// ---- wake -------------------------------------------------------------------------------------------

// cmdWake sends a magic packet from this device. A magic packet only reaches
// this device's own LANs; waking across networks goes through the dashboard,
// which picks an awake relay on the target's LAN.
func cmdWake(args []string) error {
	if len(args) != 1 {
		return errors.New("usage: spudshell wake <device name|id> | <wake target name|id> | <MAC address>")
	}
	q := args[0]
	if mac, err := wol.ParseMAC(q); err == nil {
		return sendWake(fleet.Wake{Name: mac, MAC: mac}, nil)
	}
	n, err := openNode(false, "")
	if err != nil {
		return err
	}
	defer n.Close()
	ctx := context.Background()
	id := ""
	peers, _ := n.Fleet.Peers(ctx)
	for _, p := range peers {
		if !p.Removed && (p.ID == q || strings.EqualFold(p.Name, q)) {
			id = p.ID
		}
	}
	if id == "" {
		ts, _ := n.Fleet.WakeTargets(ctx)
		for _, t := range ts {
			if t.ID == q || strings.EqualFold(t.Name, q) {
				id = t.ID
			}
		}
	}
	if id == "" {
		return fmt.Errorf("no device or wake target %q in this fleet", q)
	}
	if id == n.Self.ID {
		return errors.New("this device is awake: it is the one running this command")
	}
	wk, err := n.Fleet.ResolveWake(ctx, id)
	if err != nil {
		return err
	}
	err = sendWake(wk, func(other []string) error {
		msg := fmt.Sprintf("%s sleeps on %s and this device is not on that network; a magic packet can't cross Tailscale", wk.Name, wk.Subnet)
		if len(other) > 0 {
			msg += ". Wake it from the dashboard, or run this on: " + strings.Join(other, ", ")
		}
		return errors.New(msg)
	}(relayNames(ctx, n, wk)))
	outcome := "ok"
	if err != nil {
		outcome = "failed"
	}
	n.Audit.Write(ctx, "cli", "", "wol.send", wk.Name, outcome, wk.MAC)
	return err
}

func relayNames(ctx context.Context, n *node.Node, wk fleet.Wake) []string {
	var out []string
	for _, p := range n.Fleet.Relays(ctx, wk) {
		if p.ID != n.Self.ID {
			out = append(out, p.Name)
		}
	}
	return out
}

// sendWake broadcasts on this device's LAN that matches wk.Subnet, or on all
// of them when the subnet is unknown. offSubnet is returned when wk.Subnet is
// known and this device is not on it.
func sendWake(wk fleet.Wake, offSubnet error) error {
	var dests []string
	for _, ifc := range wol.Interfaces() {
		if wk.Subnet == "" || wol.SameSubnet(ifc.Subnet, wk.Subnet) {
			dests = append(dests, ifc.Broadcast)
		}
	}
	if len(dests) == 0 {
		if wk.Subnet != "" && offSubnet != nil {
			return offSubnet
		}
		dests = []string{"255.255.255.255"}
	}
	for _, d := range dests {
		if err := wol.Send(wk.MAC, d); err != nil {
			return err
		}
	}
	fmt.Printf("Sent a Wake-on-LAN packet for %s (%s) to %s.\n", wk.Name, wk.MAC, strings.Join(dests, ", "))
	return nil
}

// ---- device -----------------------------------------------------------------------------------------

func cmdDevice(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: spudshell device list | rename <id|name> <new name> | remove <id|name>")
	}
	n, err := openNode(false, "")
	if err != nil {
		return err
	}
	defer n.Close()
	ctx := context.Background()
	peers, _ := n.Fleet.Peers(ctx)
	find := func(q string) (fleet.PeerRecord, error) {
		for _, p := range peers {
			if p.ID == q || strings.EqualFold(p.Name, q) {
				return p, nil
			}
		}
		return fleet.PeerRecord{}, fmt.Errorf("no device %q in this fleet", q)
	}
	switch args[0] {
	case "list":
		for _, p := range peers {
			mark := " "
			if p.ID == n.Self.ID {
				mark = "*"
			}
			ep := ""
			if len(p.Endpoints) > 0 {
				ep = p.Endpoints[0].Kind + ":" + p.Endpoints[0].Address
			}
			fmt.Printf("%s %-20s %s  %-28s %s\n", mark, p.Name, p.ID, ep, string(n.Fleet.Reach(ctx, p.ID)))
		}
		return nil
	case "rename":
		if len(args) != 3 {
			return errors.New("usage: spudshell device rename <id|name> <new name>")
		}
		p, err := find(args[1])
		if err != nil {
			return err
		}
		return n.Fleet.Rename(ctx, p.ID, args[2], "cli")
	case "remove":
		if len(args) != 2 {
			return errors.New("usage: spudshell device remove <id|name>")
		}
		p, err := find(args[1])
		if err != nil {
			return err
		}
		if !askYes(fmt.Sprintf("Remove %q from the fleet? Its key will be rejected by every device", p.Name)) {
			return errors.New("cancelled")
		}
		return n.Fleet.Remove(ctx, p.ID, "cli")
	}
	return errors.New("unknown device command")
}

// ---- auth reset -------------------------------------------------------------------------------------------

func requireRoot() error {
	if os.Geteuid() == 0 || os.Getenv("SPUDSHELL_ALLOW_NONROOT") == "1" {
		return nil
	}
	return errors.New("this needs root: run it with sudo")
}

func cmdAuth(args []string) error {
	if len(args) != 1 || args[0] != "reset" {
		return errors.New("usage: spudshell auth reset")
	}
	if err := requireRoot(); err != nil {
		return err
	}
	n, err := openNode(false, "")
	if err != nil {
		return err
	}
	defer n.Close()
	ctx := context.Background()
	pw, err := newPassword()
	if err != nil {
		return err
	}
	setup, err := n.Creds.Create(ctx, pw, n.Self.DisplayName)
	if err != nil {
		return err
	}
	_, _ = n.DB.ExecContext(ctx, `DELETE FROM sessions`)
	_, _ = n.DB.ExecContext(ctx, `DELETE FROM login_attempts`)
	n.Audit.Write(ctx, "root", "", "auth.reset", n.Self.ID, "ok", "credentials reset from the local CLI; all sessions invalidated")
	fmt.Println("\nScan the new authenticator entry:")
	printQR(setup.OtpauthURL)
	fmt.Printf("\nSecret: %s\n\nNew recovery codes (shown once):\n", setup.TOTPSecret)
	for _, c := range setup.RecoveryCodes {
		fmt.Println("  ", c)
	}
	fmt.Println("\nEvery session on every device is now signed out. The change spreads to the other devices when they next connect.")
	return nil
}

// ---- actions allowlist (ACT-005) ---------------------------------------------------------------------------

func allowlistPath() string {
	if p := os.Getenv("SPUDSHELL_ALLOWLIST_FILE"); p != "" {
		return p
	}
	return "/etc/spudshell/restart-allowlist"
}

func cmdActions(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: spudshell actions allow-restart <unit> | deny-restart <unit> | allow-delete <folder> | deny-delete <folder> | list")
	}
	path := allowlistPath()
	list, err := helper.ReadAllowlist(path)
	if err != nil {
		return err
	}
	switch args[0] {
	case "list":
		for _, u := range list {
			fmt.Println("restart", u)
		}
		dirs, err := helper.ReadDeleteAllowlist(deleteAllowlistPath())
		if err != nil {
			return err
		}
		for _, d := range dirs {
			fmt.Println("delete ", d)
		}
		return nil
	case "allow-delete", "deny-delete":
		return cmdDeleteAllowlist(args)
	case "allow-restart", "deny-restart":
		if len(args) != 2 {
			return fmt.Errorf("usage: spudshell actions %s <unit>", args[0])
		}
		if err := requireRoot(); err != nil {
			return err
		}
		u := args[1]
		if !helper.ValidUnitName(u) {
			return fmt.Errorf("%q is not an exact unit name such as nginx.service (no globs or templates)", u)
		}
		if helper.ProtectedUnit(u) {
			return fmt.Errorf("%s belongs to Spudshell or Tailscale and can never be restarted this way", u)
		}
		set := map[string]bool{}
		for _, x := range list {
			set[x] = true
		}
		if args[0] == "allow-restart" {
			set[u] = true
		} else {
			delete(set, u)
		}
		var out []string
		for k := range set {
			out = append(out, k)
		}
		sort.Strings(out)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		body := "# Units the Spudshell UI may restart. Edit with `spudshell actions`.\n" + strings.Join(out, "\n") + "\n"
		tmp := path + ".tmp"
		if err := os.WriteFile(tmp, []byte(body), 0o644); err != nil {
			return err
		}
		if err := os.Rename(tmp, path); err != nil {
			return err
		}
		fmt.Printf("%s: %d unit(s) on the allowlist\n", path, len(out))
		if n, err := openNode(false, ""); err == nil {
			n.Audit.Write(context.Background(), "root", "", "actions."+args[0], u, "ok", "")
			n.Close()
		}
		return nil
	}
	return errors.New("unknown actions command")
}

func deleteAllowlistPath() string {
	if p := os.Getenv("SPUDSHELL_DELETE_ALLOWLIST_FILE"); p != "" {
		return p
	}
	return helper.DefaultDeleteAllowlist
}

// cmdDeleteAllowlist edits the folders whose contents may be deleted (STM-003).
func cmdDeleteAllowlist(args []string) error {
	if len(args) != 2 {
		return fmt.Errorf("usage: spudshell actions %s <folder>", args[0])
	}
	if err := requireRoot(); err != nil {
		return err
	}
	path, dir := deleteAllowlistPath(), args[1]
	list, err := helper.ReadDeleteAllowlist(path)
	if err != nil {
		return err
	}
	set := map[string]bool{}
	for _, x := range list {
		set[x] = true
	}
	if args[0] == "allow-delete" {
		if err := helper.ValidDeleteFolder(dir); err != nil {
			return err
		}
		if real, err := filepath.EvalSymlinks(dir); err != nil || real != dir {
			return fmt.Errorf("%s must be an existing folder with no symlinks in its path", dir)
		}
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			return fmt.Errorf("%s is not a folder", dir)
		}
		set[dir] = true
	} else {
		if !set[dir] {
			return fmt.Errorf("%s is not on the delete allowlist", dir)
		}
		delete(set, dir)
	}
	var out []string
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	body := "# Folders whose contents the Spudshell UI may delete. Edit with `spudshell actions`.\n" + strings.Join(out, "\n") + "\n"
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(body), 0o644); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	fmt.Printf("%s: %d folder(s) on the allowlist\n", path, len(out))
	if args[0] == "deny-delete" {
		fmt.Printf("Anything already trashed stays in %s\n", filepath.Join(dir, helper.TrashDirName))
	}
	if n, err := openNode(false, ""); err == nil {
		n.Audit.Write(context.Background(), "root", "", "actions."+args[0], dir, "ok", "")
		n.Close()
	}
	return nil
}

// ---- status / doctor / logs --------------------------------------------------------------------------------------

func cmdStatus(args []string) error {
	n, err := openNode(false, "")
	if err != nil {
		return err
	}
	defer n.Close()
	ctx := context.Background()
	cfg := n.Settings.Get(ctx)
	fmt.Printf("Device:       %s (%s)\nFingerprint:  %s\nState dir:    %s\nVersion:      %s\nOwner set up: %v\n", n.Self.DisplayName, n.Self.ID, identity.Fingerprint(n.Self.PublicKey), n.Dir, version, n.Creds.Initialised(ctx))
	fmt.Printf("Retention:    %d days, quota %d MB\nData sources: ", cfg.RetentionDays, cfg.QuotaMB)
	var on []string
	for _, k := range settings.Keys {
		if cfg.Optins[k] {
			on = append(on, k)
		}
	}
	if len(on) == 0 {
		fmt.Println("none enabled")
	} else {
		fmt.Println(strings.Join(on, ", "))
	}
	fmt.Println("Fleet:")
	peers, _ := n.Fleet.Peers(ctx)
	for _, p := range peers {
		fmt.Printf("  %-20s %s\n", p.Name, string(n.Fleet.Reach(ctx, p.ID)))
	}
	return nil
}

func cmdDoctor(args []string) error {
	ok := true
	check := func(name string, good bool, ifBad string) {
		mark := "ok  "
		if !good {
			mark, ok = "FAIL", false
		}
		fmt.Printf("[%s] %s", mark, name)
		if !good {
			fmt.Printf("\n       → %s", ifBad)
		}
		fmt.Println()
	}
	dir := statedir.Resolve()
	st, err := os.Stat(dir)
	check("state directory exists ("+dir+")", err == nil, "run `spudshell init` or `spudshell join`")
	if err == nil {
		check("state directory is private (0700)", st.Mode().Perm()&0o077 == 0, "chmod 700 "+dir)
	}
	n, err := openNode(false, "")
	check("device identity and database open", err == nil, fmt.Sprint(err))
	if err == nil {
		defer n.Close()
		ctx := context.Background()
		check("owner credentials exist", n.Creds.Initialised(ctx), "run `spudshell init` (first device) or `spudshell join`")
		peers, _ := n.Fleet.Peers(ctx)
		check(fmt.Sprintf("fleet has %d device(s)", len(peers)), len(peers) > 0, "run `spudshell init`")
	}
	tst := tsport.New().Status(context.Background())
	check("Tailscale is running", tst.Running, "start Tailscale (`sudo tailscale up`); Spudshell only listens on Tailscale addresses")
	if tst.Running {
		check("Tailscale has a MagicDNS name", tst.DNSName != "", "enable MagicDNS and HTTPS certificates in the Tailscale admin console")
	}
	c := helper.NewClient("")
	check("privileged helper is running ("+c.Socket+")", c.Available(), "start spudshell-helper (Docker, disk health, reboot and security events need it)")
	rctx, rcancel := context.WithTimeout(context.Background(), 15*time.Second)
	_, err = release.NewSource().List(rctx)
	rcancel()
	check("release server reachable (automatic updates)", err == nil, fmt.Sprint(err))
	if c.Available() {
		var us helper.UpdateState
		if helperCall(helper.OpUpdateStatus, struct{}{}, &us) == nil {
			check("self-update is available", us.Supported, us.Reason)
			check("last update did not fail", us.State != "failed" && us.State != "rolled_back", "see `spudshell update status`: "+us.Error)
		}
	}
	_, err = exec.LookPath("smartctl")
	check("smartctl is installed (disk health)", err == nil, "install smartmontools to enable disk health")
	if !ok {
		return errors.New("some checks failed")
	}
	return nil
}

func cmdLogs(args []string) error {
	fs := flag.NewFlagSet("logs", flag.ExitOnError)
	num := fs.Int("n", 50, "number of lines")
	_ = fs.Parse(args)
	n, err := openNode(false, "")
	if err != nil {
		return err
	}
	defer n.Close()
	rows, err := n.DB.QueryContext(context.Background(), `SELECT ts,level,message FROM logs WHERE source='agent' ORDER BY ts DESC,id DESC LIMIT ?`, *num)
	if err != nil {
		return err
	}
	defer rows.Close()
	var lines []string
	for rows.Next() {
		var ts int64
		var lvl, msg string
		if rows.Scan(&ts, &lvl, &msg) == nil {
			lines = append(lines, fmt.Sprintf("%s %-7s %s", time.Unix(ts, 0).Format(time.RFC3339), lvl, msg))
		}
	}
	if len(lines) == 0 {
		fmt.Println("No agent logs are stored. Turn on the Logs source to keep them, or read the service log: journalctl -u spudshell-agent (Linux), /usr/local/var/log/spudshell/agent.log (macOS)")
		return nil
	}
	for i := len(lines) - 1; i >= 0; i-- {
		fmt.Println(lines[i])
	}
	return nil
}
