// Package records implements fleet-shared state: records signed by the
// originating device key and versioned with a Lamport counter (SRS OI-3,
// resolved). The envelope carries an OwnerSig field that is empty in Phase 1;
// Phase 2's owner-signed membership fills it in without a data migration.
package records

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/spud/spudshell/internal/audit"
	"github.com/spud/spudshell/internal/identity"
	"github.com/spud/spudshell/internal/store"
)

// SchemaVersion of the record envelope. Peers reject envelopes they do not know.
const SchemaVersion = 1

const (
	KindPeer             = "peer"
	KindOwnerCredentials = "owner_credentials"
	KindFleetSettings    = "fleet_settings"
	KindAlertEmail       = "alert_email"
	// KindClient is a paired phone: a client that calls agents with its own
	// key but holds no fleet state and serves nothing.
	KindClient = "client"
)

// sealedKinds are encrypted at rest.
var sealedKinds = map[string]bool{KindOwnerCredentials: true, KindAlertEmail: true}

// Record is the wire and storage envelope.
type Record struct {
	Schema    int             `json:"schema"`
	Kind      string          `json:"kind"`
	Key       string          `json:"key"`
	Version   uint64          `json:"version"`
	Origin    string          `json:"origin"`
	Value     json.RawMessage `json:"value"`
	Signature string          `json:"signature"`
	OwnerSig  string          `json:"ownerSig,omitempty"`
}

func (r Record) signBytes() []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, "spudshell-record-v%d\x00%s\x00%s\x00%d\x00%s\x00", r.Schema, r.Kind, r.Key, r.Version, r.Origin)
	b.Write(r.Value)
	return b.Bytes()
}

// KeyResolver maps an origin device ID to its pinned public key. It returns
// false for unknown or removed devices.
type KeyResolver func(deviceID string) (publicKey string, ok bool)

type Store struct {
	db     *store.DB
	self   *identity.Device
	sealer *Sealer
	audit  *audit.Log
	// Resolve is set by the fleet layer once peers are known.
	Resolve KeyResolver
}

func New(db *store.DB, self *identity.Device, sealer *Sealer, a *audit.Log) *Store {
	s := &Store{db: db, self: self, sealer: sealer, audit: a}
	s.Resolve = func(id string) (string, bool) {
		if id == self.ID {
			return self.PublicKey, true
		}
		return s.peerKey(id)
	}
	return s
}

// peerKey reads the public key from the stored peer record without recursion
// through signature checks.
func (s *Store) peerKey(id string) (string, bool) {
	r, err := s.Get(context.Background(), KindPeer, id)
	if err != nil {
		return "", false
	}
	var p struct {
		PublicKey string `json:"publicKey"`
		Removed   bool   `json:"removed"`
	}
	if json.Unmarshal(r.Value, &p) != nil || p.Removed {
		return "", false
	}
	return p.PublicKey, true
}

var ErrNotFound = errors.New("record not found")

func (s *Store) clock(ctx context.Context) uint64 {
	var max sql.NullInt64
	_ = s.db.QueryRowContext(ctx, `SELECT MAX(version) FROM records`).Scan(&max)
	v, _ := s.db.KVGet(ctx, "lamport")
	n, _ := strconv.ParseUint(v, 10, 64)
	if uint64(max.Int64) > n {
		n = uint64(max.Int64)
	}
	return n
}

// Put creates a new version of a record originated by this device.
func (s *Store) Put(ctx context.Context, kind, key string, value any) (Record, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return Record{}, err
	}
	next := s.clock(ctx) + 1
	r := Record{Schema: SchemaVersion, Kind: kind, Key: key, Version: next, Origin: s.self.ID, Value: raw}
	sig, err := s.self.Sign(r.signBytes())
	if err != nil {
		return Record{}, err
	}
	r.Signature = sig
	if err := s.write(ctx, r); err != nil {
		return Record{}, err
	}
	_ = s.db.KVSet(ctx, "lamport", strconv.FormatUint(next, 10))
	return r, nil
}

func (s *Store) write(ctx context.Context, r Record) error {
	val := []byte(r.Value)
	sealed := 0
	if sealedKinds[r.Kind] {
		val = s.sealer.Seal(val)
		sealed = 1
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO records(kind,key,version,origin,value,sealed,signature,owner_sig,updated_at) VALUES(?,?,?,?,?,?,?,?,?)
		ON CONFLICT(kind,key) DO UPDATE SET version=excluded.version, origin=excluded.origin, value=excluded.value, sealed=excluded.sealed, signature=excluded.signature, owner_sig=excluded.owner_sig, updated_at=excluded.updated_at`,
		r.Kind, r.Key, r.Version, r.Origin, val, sealed, r.Signature, r.OwnerSig, time.Now().Unix())
	return err
}

func (s *Store) scan(row interface{ Scan(...any) error }) (Record, error) {
	var r Record
	var val []byte
	var sealed int
	if err := row.Scan(&r.Kind, &r.Key, &r.Version, &r.Origin, &val, &sealed, &r.Signature, &r.OwnerSig); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Record{}, ErrNotFound
		}
		return Record{}, err
	}
	if sealed == 1 {
		p, err := s.sealer.Open(val)
		if err != nil {
			return Record{}, fmt.Errorf("record %s/%s cannot be decrypted: %w", r.Kind, r.Key, err)
		}
		val = p
	}
	r.Schema = SchemaVersion
	r.Value = json.RawMessage(val)
	return r, nil
}

const cols = `kind,key,version,origin,value,sealed,signature,owner_sig`

func (s *Store) Get(ctx context.Context, kind, key string) (Record, error) {
	return s.scan(s.db.QueryRowContext(ctx, `SELECT `+cols+` FROM records WHERE kind=? AND key=?`, kind, key))
}

func (s *Store) List(ctx context.Context, kind string) ([]Record, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+cols+` FROM records WHERE kind=? ORDER BY key`, kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Record
	for rows.Next() {
		r, err := s.scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// All returns every record, for full replication to a newly paired device.
func (s *Store) All(ctx context.Context) ([]Record, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+cols+` FROM records ORDER BY kind,key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Record
	for rows.Next() {
		r, err := s.scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// Digest maps "kind/key" to its version, exchanged in heartbeats.
func (s *Store) Digest(ctx context.Context) map[string]uint64 {
	out := map[string]uint64{}
	rows, err := s.db.QueryContext(ctx, `SELECT kind,key,version FROM records`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var k, key string
		var v uint64
		if rows.Scan(&k, &key, &v) == nil {
			out[k+"/"+key] = v
		}
	}
	return out
}

var (
	ErrBadSignature = errors.New("record signature is invalid")
	ErrUnknownKey   = errors.New("record origin is not a paired device")
	ErrSchema       = errors.New("unsupported record schema")
)

// Verify checks the envelope signature against the origin's pinned key.
func (s *Store) Verify(r Record) error {
	if r.Schema != SchemaVersion {
		return ErrSchema
	}
	pub, ok := s.Resolve(r.Origin)
	if !ok {
		return ErrUnknownKey
	}
	if !identity.Verify(pub, r.signBytes(), r.Signature) {
		return ErrBadSignature
	}
	return nil
}

// Apply merges a received record. It returns true when the record replaced
// local state. The higher version wins; equal versions break on the higher
// origin device ID; the losing value goes to the audit log.
func (s *Store) Apply(ctx context.Context, r Record, trusted bool) (bool, error) {
	if !trusted {
		if err := s.Verify(r); err != nil {
			return false, err
		}
	} else if r.Schema != SchemaVersion {
		return false, ErrSchema
	}
	cur, err := s.Get(ctx, r.Kind, r.Key)
	if errors.Is(err, ErrNotFound) {
		if err := s.write(ctx, r); err != nil {
			return false, err
		}
		s.bump(ctx, r.Version)
		return true, nil
	}
	if err != nil {
		return false, err
	}
	incomingWins := r.Version > cur.Version || (r.Version == cur.Version && r.Origin > cur.Origin)
	if r.Version == cur.Version && r.Origin == cur.Origin {
		return false, nil
	}
	if incomingWins {
		if cur.Origin != r.Origin && r.Version == cur.Version {
			s.audit.Write(ctx, "system", "", "fleet.conflict", r.Kind+"/"+r.Key, "overridden", fmt.Sprintf("version %d from %s lost to %s", cur.Version, cur.Origin, r.Origin))
		}
		if err := s.write(ctx, r); err != nil {
			return false, err
		}
		s.bump(ctx, r.Version)
		return true, nil
	}
	if r.Version == cur.Version {
		s.audit.Write(ctx, "system", "", "fleet.conflict", r.Kind+"/"+r.Key, "kept-local", fmt.Sprintf("version %d from %s lost to %s", r.Version, r.Origin, cur.Origin))
	}
	return false, nil
}

func (s *Store) bump(ctx context.Context, v uint64) {
	if v > s.clock(ctx) {
		_ = s.db.KVSet(ctx, "lamport", strconv.FormatUint(v, 10))
	}
}
