package updates

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/spud/spudshell/internal/helper"
	"github.com/spud/spudshell/internal/release"
	"github.com/spud/spudshell/internal/settings"
	"github.com/spud/spudshell/internal/store"
)

type fakeHelper struct {
	state   helper.UpdateState
	applied []string
}

func (f *fakeHelper) Available() bool { return true }
func (f *fakeHelper) Call(ctx context.Context, op string, params, result any) error {
	switch op {
	case helper.OpUpdateStatus:
		*(result.(*helper.UpdateState)) = f.state
	case helper.OpUpdateApply:
		f.applied = append(f.applied, params.(helper.UpdateApplyParams).Version)
	}
	return nil
}

func setup(t *testing.T, body string) (*Checker, *fakeHelper, *http.Header) {
	var hdr http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hdr = r.Header.Clone()
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	db, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	fh := &fakeHelper{state: helper.UpdateState{State: "idle", Supported: true}}
	c := New(db, "v1.1.0")
	c.Source = &release.Source{BaseURL: srv.URL, Client: srv.Client()}
	c.Helper, c.Settings = fh, settings.NewStore(db)
	return c, fh, &hdr
}

const rels = `[{"tag_name":"v1.3.0-rc.1","prerelease":true,"html_url":"u1","published_at":"2026-01-01T00:00:00Z"},{"tag_name":"v1.2.0","html_url":"u2","published_at":"2026-01-01T00:00:00Z"},{"tag_name":"v9.9.9","draft":true},{"tag_name":"weird"}]`

func TestCheckPicksChannelAndNeverSendsIdentity(t *testing.T) {
	c, _, hdr := setup(t, rels)
	st, err := c.Check(context.Background(), "stable")
	if err != nil || st.Latest != "v1.2.0" || !st.UpdateAvailable || st.CheckedAt == 0 || !st.InstallAvailable || !st.AutoUpdate {
		t.Fatalf("%+v %v", st, err)
	}
	if hdr.Get("User-Agent") != "spudshell-updater" || hdr.Get("Authorization") != "" {
		t.Fatalf("identifying data sent: %v", hdr)
	}
	st, _ = c.Check(context.Background(), "prerelease")
	if st.Latest != "v1.3.0-rc.1" {
		t.Fatalf("%+v", st)
	}
	if s := c.Status(context.Background(), "stable"); s.Latest != "" {
		t.Fatalf("stale channel data shown: %+v", s)
	}
}

func TestAutoInstallHonoursDelayBadAndSetting(t *testing.T) {
	c, fh, _ := setup(t, rels)
	ctx := context.Background()
	c.Now = func() time.Time { return time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC) }
	_, _ = c.Check(ctx, "stable")
	cfg := c.Settings.Get(ctx)
	cfg.UpdateDelayHours = 2
	_ = c.Settings.Save(ctx, cfg)
	c.autoInstall(ctx, "stable")
	if len(fh.applied) != 0 {
		t.Fatal("installed before the delay passed")
	}
	cfg.UpdateDelayHours = 0
	_ = c.Settings.Save(ctx, cfg)
	fh.state.Bad = []string{"v1.2.0"}
	c.autoInstall(ctx, "stable")
	if len(fh.applied) != 0 {
		t.Fatal("re-installed a version that failed its health check")
	}
	fh.state.Bad = nil
	cfg.AutoUpdate = false
	_ = c.Settings.Save(ctx, cfg)
	c.autoInstall(ctx, "stable")
	if len(fh.applied) != 0 {
		t.Fatal("installed with automatic updates off")
	}
	cfg.AutoUpdate = true
	_ = c.Settings.Save(ctx, cfg)
	c.autoInstall(ctx, "stable")
	if len(fh.applied) != 1 || fh.applied[0] != "v1.2.0" {
		t.Fatalf("applied %v", fh.applied)
	}
}

func TestCheckFailureIsReported(t *testing.T) {
	c, _, _ := setup(t, "")
	c.Source = &release.Source{BaseURL: "http://127.0.0.1:1", Client: http.DefaultClient}
	st, err := c.Check(context.Background(), "stable")
	if err == nil || st.LastError == "" || st.CheckedAt == 0 {
		t.Fatalf("%+v %v", st, err)
	}
}
