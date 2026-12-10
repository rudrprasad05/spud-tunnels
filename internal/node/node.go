// Package node opens a device's local state. The agent, the CLI and tests all
// use it, so every binary resolves the state directory and opens the same
// database the same way.
package node

import (
	"errors"
	"os"

	"github.com/spud/spudshell/internal/audit"
	"github.com/spud/spudshell/internal/auth"
	"github.com/spud/spudshell/internal/fleet"
	"github.com/spud/spudshell/internal/identity"
	"github.com/spud/spudshell/internal/records"
	"github.com/spud/spudshell/internal/settings"
	"github.com/spud/spudshell/internal/statedir"
	"github.com/spud/spudshell/internal/store"
	"github.com/spud/spudshell/internal/transport"
)

type Node struct {
	Dir      string
	DB       *store.DB
	Self     *identity.Device
	Audit    *audit.Log
	Records  *records.Store
	Fleet    *fleet.Fleet
	Creds    *auth.Manager
	Settings *settings.Store
}

var ErrNoIdentity = errors.New("this device has no identity yet: run `spudshell init` (first device) or `spudshell join` (additional device)")

// Open opens the state directory. When create is true a missing identity is
// created with the given name; otherwise a missing identity is an error.
func Open(dir, name string, create bool, mux *transport.Mux) (*Node, error) {
	if dir == "" {
		dir = statedir.Resolve()
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	var self *identity.Device
	var err error
	if create {
		self, _, err = identity.LoadOrCreate(dir, name)
	} else {
		self, err = identity.Load(dir)
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrNoIdentity
		}
	}
	if err != nil {
		return nil, err
	}
	db, err := store.Open(dir)
	if err != nil {
		return nil, err
	}
	sealer, err := records.LoadSealer(dir)
	if err != nil {
		db.Close()
		return nil, err
	}
	a := audit.New(db)
	recs := records.New(db, self, sealer, a)
	if mux == nil {
		mux = transport.NewMux()
	}
	f := fleet.New(self, db, recs, a, mux)
	f.StateDir = dir
	return &Node{Dir: dir, DB: db, Self: self, Audit: a, Records: recs, Fleet: f, Creds: auth.NewManager(db, recs), Settings: settings.NewStore(db)}, nil
}

func (n *Node) Close() { n.DB.Close() }
