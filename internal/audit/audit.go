// Package audit is the append-only, per-device audit log (DIAG-002). Entries
// are never expired by quota enforcement.
package audit

import (
	"context"
	"time"

	"github.com/spud/spudshell/internal/logx"
	"github.com/spud/spudshell/internal/store"
)

type Entry struct {
	ID        int64  `json:"id"`
	Time      string `json:"time"`
	Ts        int64  `json:"ts"`
	Actor     string `json:"actor"`
	OriginHub string `json:"originHub,omitempty"`
	Action    string `json:"action"`
	Subject   string `json:"subject,omitempty"`
	Outcome   string `json:"outcome"`
	Detail    string `json:"detail,omitempty"`
}

type Log struct{ db *store.DB }

func New(db *store.DB) *Log { return &Log{db: db} }

// Write records an event. Detail is redacted before it is stored.
func (l *Log) Write(ctx context.Context, actor, originHub, action, subject, outcome, detail string) {
	_, _ = l.db.ExecContext(ctx, `INSERT INTO audit_log(ts,actor,origin_hub,action,subject,outcome,detail) VALUES(?,?,?,?,?,?,?)`,
		time.Now().Unix(), actor, originHub, action, subject, outcome, logx.Redact(detail))
}

type Query struct {
	Action string
	Limit  int
	Before int64 // id cursor
}

// List returns newest first.
func (l *Log) List(ctx context.Context, q Query) ([]Entry, error) {
	if q.Limit <= 0 || q.Limit > 500 {
		q.Limit = 100
	}
	args := []any{}
	where := "1=1"
	if q.Action != "" {
		where += " AND action LIKE ?"
		args = append(args, q.Action+"%")
	}
	if q.Before > 0 {
		where += " AND id < ?"
		args = append(args, q.Before)
	}
	args = append(args, q.Limit)
	rows, err := l.db.QueryContext(ctx, `SELECT id,ts,actor,origin_hub,action,subject,outcome,detail FROM audit_log WHERE `+where+` ORDER BY id DESC LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Entry{}
	for rows.Next() {
		var e Entry
		if err := rows.Scan(&e.ID, &e.Ts, &e.Actor, &e.OriginHub, &e.Action, &e.Subject, &e.Outcome, &e.Detail); err != nil {
			return nil, err
		}
		e.Time = time.Unix(e.Ts, 0).UTC().Format(time.RFC3339)
		out = append(out, e)
	}
	return out, rows.Err()
}
