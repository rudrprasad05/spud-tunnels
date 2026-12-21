package fleet

import (
	"context"
	"crypto/hmac"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/spud/spudshell/internal/identity"
	"github.com/spud/spudshell/internal/records"
)

// Phones pair as clients, not peers. A client record is fleet-shared so every
// agent accepts the phone, but the phone receives no fleet state: it holds no
// credential material, runs no collectors and serves nothing. Losing it costs
// one revocation, not the fleet.

// ClientLifetime is how long a phone stays signed in before it must renew
// with the owner's password and TOTP code.
const ClientLifetime = 90 * 24 * time.Hour

// ClientRecord is the fleet-shared record of one paired phone.
type ClientRecord struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// KeyID is the base64url SHA-256 of the phone certificate's public key.
	KeyID     string `json:"keyId"`
	PairedAt  int64  `json:"pairedAt"`
	ExpiresAt int64  `json:"expiresAt"`
	// Epoch is the credential epoch the owner signed in under. A password
	// change raises the fleet's epoch and so signs the phone out.
	Epoch    uint64 `json:"epoch"`
	LastSeen int64  `json:"lastSeen,omitempty"`
	Removed  bool   `json:"removed,omitempty"`
}

var (
	ErrClientUnknown = errors.New("this phone is not paired")
	ErrClientRevoked = errors.New("this phone was removed from the fleet")
)

// Clients returns every non-removed phone, sorted by name.
func (f *Fleet) Clients(ctx context.Context) ([]ClientRecord, error) {
	rs, err := f.Recs.List(ctx, records.KindClient)
	if err != nil {
		return nil, err
	}
	out := []ClientRecord{}
	for _, r := range rs {
		var c ClientRecord
		if json.Unmarshal(r.Value, &c) == nil && !c.Removed {
			out = append(out, c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, nil
}

// Phone returns one phone record, removed or not.
func (f *Fleet) Phone(ctx context.Context, id string) (ClientRecord, error) {
	r, err := f.Recs.Get(ctx, records.KindClient, id)
	if err != nil {
		if errors.Is(err, records.ErrNotFound) {
			return ClientRecord{}, ErrClientUnknown
		}
		return ClientRecord{}, err
	}
	var c ClientRecord
	err = json.Unmarshal(r.Value, &c)
	return c, err
}

// ClientByKey finds the phone that owns a certificate key. Removed phones are
// reported as revoked so callers can say so.
func (f *Fleet) ClientByKey(ctx context.Context, keyID string) (ClientRecord, error) {
	rs, err := f.Recs.List(ctx, records.KindClient)
	if err != nil {
		return ClientRecord{}, err
	}
	for _, r := range rs {
		var c ClientRecord
		if json.Unmarshal(r.Value, &c) == nil && c.KeyID == keyID {
			if c.Removed {
				return c, ErrClientRevoked
			}
			return c, nil
		}
	}
	return ClientRecord{}, ErrClientUnknown
}

func (f *Fleet) PutClient(ctx context.Context, c ClientRecord) error {
	_, err := f.Recs.Put(ctx, records.KindClient, c.ID, c)
	return err
}

// ClientPairBegin starts pairing a phone with a pairing code from this
// device. The phone proves knowledge of the code in ClientPairFinish.
func (f *Fleet) ClientPairBegin(ctx context.Context, codeID, name, keyID, nonceB string) (nonceA string, err error) {
	codeID = strings.ToUpper(codeID)
	if _, _, ok := f.loadCode(ctx, codeID); !ok {
		f.Audit.Write(ctx, "unpaired", "", "client.pair.begin", codeID, "refused", "unknown, expired, used or burned code")
		return "", errors.New("pairing code is not valid")
	}
	if err := identity.ValidateName(name); err != nil {
		return "", err
	}
	nonceA = randNonce()
	pairMu.Lock()
	pairSessions[nonceA] = &pairSession{codeID: codeID, nonceA: nonceA, nonceB: nonceB, pubB: keyID, name: name, expires: f.Now().Add(2 * time.Minute)}
	pairMu.Unlock()
	return nonceA, nil
}

// ClientPairFinish checks the phone's code proof, then authorise (the owner's
// password and TOTP code), and only then burns the code and writes the
// client record. It returns the hub's counter-proof.
func (f *Fleet) ClientPairFinish(ctx context.Context, nonceA, keyID, phoneProof string, epoch uint64, authorise func() error) (ClientRecord, string, error) {
	pairMu.Lock()
	s := pairSessions[nonceA]
	delete(pairSessions, nonceA) // one proof attempt per begin
	pairMu.Unlock()
	if s == nil || s.expires.Before(f.Now()) || s.pubB != keyID {
		return ClientRecord{}, "", errors.New("pairing session expired; start again")
	}
	code, _, ok := f.loadCode(ctx, s.codeID)
	if !ok {
		return ClientRecord{}, "", errors.New("pairing code is not valid")
	}
	want := proof(code, "phone", s.nonceA, s.nonceB, f.Self.PublicKey, keyID)
	if !hmac.Equal([]byte(want), []byte(phoneProof)) {
		_, _ = f.DB.ExecContext(ctx, `UPDATE pair_codes SET failed=failed+1 WHERE id=?`, s.codeID)
		f.Audit.Write(ctx, "unpaired", "", "client.pair.finish", s.codeID, "refused", "wrong proof")
		return ClientRecord{}, "", errors.New("the pairing code is not right")
	}
	if err := authorise(); err != nil {
		return ClientRecord{}, "", err
	}
	res, err := f.DB.ExecContext(ctx, `UPDATE pair_codes SET used=1 WHERE id=? AND used=0`, s.codeID)
	if err != nil {
		return ClientRecord{}, "", err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ClientRecord{}, "", errors.New("pairing code was already used")
	}
	now := f.Now()
	c := ClientRecord{ID: identity.NewUUID(), Name: s.name, KeyID: keyID, PairedAt: now.Unix(), ExpiresAt: now.Add(ClientLifetime).Unix(), Epoch: epoch, LastSeen: now.Unix()}
	if err := f.PutClient(ctx, c); err != nil {
		return ClientRecord{}, "", err
	}
	f.Audit.Write(ctx, "owner", "", "client.pair", c.ID, "ok", c.Name)
	return c, proof(code, "hub", s.nonceB, s.nonceA, keyID, f.Self.PublicKey), nil
}
