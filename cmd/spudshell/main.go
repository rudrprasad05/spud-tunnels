package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/spud/spudshell/internal/config"
	"github.com/spud/spudshell/internal/database"
	"github.com/spud/spudshell/internal/network"
)

var version = "dev"

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "version":
		fmt.Printf("Spudshell\nVersion: %s\n", version)
		return
	case "doctor":
		err = doctor()
	case "db-check":
		err = dbCheck()
	case "network":
		err = networkCommand(os.Args[2:])
	case "invite":
		err = inviteCommand(os.Args[2:])
	case "join":
		err = joinCommand(os.Args[2:])
	case "status":
		err = statusCommand()
	case "peers":
		err = peersCommand()
	case "device":
		err = deviceCommand(os.Args[2:])
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func networkCommand(args []string) error {
	if len(args) == 0 || args[0] != "init" {
		return errors.New("usage: spudshell network init --name spud --device-name fedora --control https://...")
	}
	f := flag.NewFlagSet("network init", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	name, device, control := f.String("name", "", "network name"), f.String("device-name", "", "device name"), f.String("control", "", "TLS control URL")
	if err := f.Parse(args[1:]); err != nil {
		return err
	}
	if *name == "" || *device == "" || *control == "" {
		return errors.New("--name, --device-name, and --control are required")
	}
	dir := network.StateDir()
	if _, err := os.Stat(dir + "/identity.json"); err == nil {
		return errors.New("identity already exists; refusing to replace it")
	}
	id, err := network.NewIdentity(*device, *name, *control)
	if err != nil {
		return err
	}
	if err := postJSON(*control+"/v1/networks/register", id.Membership, nil); err != nil {
		return fmt.Errorf("coordination registration failed; local identity was not written: %w", err)
	}
	if err := network.Save(dir, id); err != nil {
		return err
	}
	fmt.Printf("network=%s device=%s device_id=%s overlay=%s\n", *name, *device, id.DeviceID, id.Membership.Devices[0].OverlayIP)
	return nil
}

func inviteCommand(args []string) error {
	if len(args) == 0 || args[0] != "create" {
		return errors.New("usage: spudshell invite create --expires 10m")
	}
	f := flag.NewFlagSet("invite create", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	expiry := f.Duration("expires", 10*time.Minute, "invitation lifetime")
	if err := f.Parse(args[1:]); err != nil {
		return err
	}
	id, err := network.Load(network.StateDir())
	if err != nil {
		return err
	}
	token, err := network.CreateInvitation(id, *expiry)
	if err != nil {
		return err
	}
	fmt.Println(token)
	return nil
}

func joinCommand(args []string) error {
	f := flag.NewFlagSet("join", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	name, control := f.String("device-name", "", "device name"), f.String("control", "", "TLS control URL")
	if err := f.Parse(args); err != nil {
		return err
	}
	if *name == "" || *control == "" {
		return errors.New("--device-name and --control are required")
	}
	token, err := readSecret("Invitation: ")
	if err != nil {
		return err
	}
	inv, err := network.ParseInvitation(token, time.Now())
	if err != nil {
		return err
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	tunnelPrivate, tunnelPublic, err := network.GenerateTunnelKey()
	if err != nil {
		return err
	}
	req := struct {
		Invitation string         `json:"invitation"`
		Device     network.Device `json:"device"`
	}{token, network.Device{Name: *name, PublicKey: base64.RawURLEncoding.EncodeToString(pub), TunnelPublicKey: tunnelPublic, Enrollment: token}}
	var m network.Membership
	if err := postJSON(*control+"/v1/enroll", req, &m); err != nil {
		return err
	}
	if err := network.VerifyMembership(m); err != nil {
		return err
	}
	id := &network.Identity{Version: network.StateVersion, DeviceName: *name, NetworkID: inv.NetworkID, OwnerKey: inv.OwnerKey, DeviceKey: base64.RawURLEncoding.EncodeToString(priv), TunnelKey: tunnelPrivate, ControlURL: strings.TrimRight(*control, "/"), Membership: m}
	for _, d := range m.Devices {
		if d.Name == *name {
			id.DeviceID = d.ID
			break
		}
	}
	if id.DeviceID == "" {
		return errors.New("coordinator did not return the enrolled device")
	}
	if err := network.Save(network.StateDir(), id); err != nil {
		return err
	}
	fmt.Printf("joined network=%s device=%s overlay=%s\n", m.NetworkName, *name, overlayFor(id))
	return nil
}

func readSecret(prompt string) (string, error) {
	fmt.Fprint(os.Stderr, prompt)
	var b []byte
	var err error
	if fi, statErr := os.Stdin.Stat(); statErr == nil && fi.Mode()&os.ModeCharDevice != 0 {
		_ = exec.Command("stty", "-echo").Run()
		defer exec.Command("stty", "echo").Run()
		b, err = bufio.NewReader(os.Stdin).ReadBytes('\n')
		fmt.Fprintln(os.Stderr)
	} else {
		b, err = io.ReadAll(bufio.NewReader(os.Stdin))
	}
	return strings.TrimSpace(string(b)), err
}
func statusCommand() error {
	id, err := network.Load(network.StateDir())
	if err != nil {
		return err
	}
	fmt.Printf("network=%s\ndevice=%s\ndevice_id=%s\noverlay=%s\ncontrol=%s\nrevision=%d\n", id.Membership.NetworkName, id.DeviceName, id.DeviceID, overlayFor(id), id.ControlURL, id.Membership.Revision)
	return nil
}
func peersCommand() error {
	id, err := network.Load(network.StateDir())
	if err != nil {
		return err
	}
	for _, d := range id.Membership.Devices {
		if d.ID != id.DeviceID && !d.Revoked {
			fmt.Printf("%s\t%s\tpath=unknown\tstate=unknown\n", d.Name, d.OverlayIP)
		}
	}
	return nil
}
func deviceCommand(args []string) error {
	if len(args) < 1 {
		return errors.New("usage: spudshell device rename|revoke ...")
	}
	id, err := network.Load(network.StateDir())
	if err != nil {
		return err
	}
	switch args[0] {
	case "rename":
		if len(args) != 3 {
			return errors.New("usage: spudshell device rename old new")
		}
		if err := network.Rename(id, args[1], args[2]); err != nil {
			return err
		}
		return network.Save(network.StateDir(), id)
	case "revoke":
		if len(args) != 2 {
			return errors.New("usage: spudshell device revoke <device-id>")
		}
		if err := network.Revoke(id, args[1]); err != nil {
			return err
		}
		return network.Save(network.StateDir(), id)
	default:
		return errors.New("unknown device command")
	}
}
func postJSON(url string, body any, result any) error {
	b, _ := json.Marshal(body)
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := (&http.Client{Timeout: 8 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(res.Body).Decode(&e)
		if e.Error == "" {
			e.Error = res.Status
		}
		return errors.New(e.Error)
	}
	if result != nil {
		return json.NewDecoder(res.Body).Decode(result)
	}
	return nil
}
func loadConfig() *config.Config {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "configuration error: %v\n", err)
		os.Exit(1)
	}
	return cfg
}
func doctor() error {
	cfg := loadConfig()
	fmt.Printf("environment=%s\napi=%s:%d\ndatabase_enabled=%t\n", cfg.AppEnv, cfg.APIHost, cfg.APIPort, cfg.DatabaseEnabled)
	res, err := (&http.Client{Timeout: 3 * time.Second}).Get(fmt.Sprintf("http://%s:%d/health/ready", cfg.APIHost, cfg.APIPort))
	if err != nil {
		fmt.Println("api_reachability=unavailable")
		return err
	}
	defer res.Body.Close()
	fmt.Printf("api_reachability=%s\n", res.Status)
	if res.StatusCode != http.StatusOK {
		return errors.New("API is not ready")
	}
	return nil
}
func dbCheck() error {
	cfg := loadConfig()
	if !cfg.DatabaseEnabled {
		return errors.New("database is disabled")
	}
	ctx, cancel := context.WithTimeout(context.Background(), cfg.DatabaseTimeout)
	defer cancel()
	db, err := database.Open(ctx, cfg)
	if err != nil {
		return errors.New("database check failed: PostgreSQL is unavailable")
	}
	defer db.Close()
	if err := db.Check(ctx); err != nil {
		return errors.New("database check failed: PostgreSQL query was unsuccessful")
	}
	fmt.Println("database ok")
	return nil
}
func usage() {
	fmt.Println("usage: spudshell <network|invite|join|status|peers|device|doctor|db-check|version>")
}

func overlayFor(id *network.Identity) string {
	for _, device := range id.Membership.Devices {
		if device.ID == id.DeviceID {
			return device.OverlayIP
		}
	}
	return "unknown"
}
