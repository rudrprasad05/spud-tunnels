package updates

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/spud/spudshell/internal/store"
)

func TestNewer(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{{"v1.2.0", "v1.1.9", true}, {"1.0.0", "1.0.0", false}, {"v1.0.0", "v1.0.0-rc.1", true}, {"v1.0.0-rc.2", "v1.0.0-rc.1", true}, {"v0.9.0", "v1.0.0", false}, {"v1.0.0", "dev", true}, {"dev", "v1.0.0", false}}
	for _, c := range cases {
		if Newer(c.a, c.b) != c.want {
			t.Errorf("Newer(%s,%s) != %v", c.a, c.b, c.want)
		}
	}
}

func TestCheckPicksChannelAndNeverSendsIdentity(t *testing.T) {
	var gotUA, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUA, gotAuth = r.UserAgent(), r.Header.Get("Authorization")
		w.Write([]byte(`[{"tag_name":"v1.3.0-rc.1","prerelease":true,"html_url":"u1"},{"tag_name":"v1.2.0","html_url":"u2"},{"tag_name":"v9.9.9","draft":true},{"tag_name":"weird"}]`))
	}))
	defer srv.Close()
	db, _ := store.Open(t.TempDir())
	defer db.Close()
	c := New(db, "v1.1.0")
	c.API = srv.URL
	st, err := c.Check(context.Background(), "stable")
	if err != nil || st.Latest != "v1.2.0" || !st.UpdateAvailable || st.CheckedAt == 0 || st.InstallAvailable {
		t.Fatalf("%+v %v", st, err)
	}
	if gotUA != "spudshell-update-check" || gotAuth != "" {
		t.Fatalf("identifying data sent: %q %q", gotUA, gotAuth)
	}
	st, _ = c.Check(context.Background(), "prerelease")
	if st.Latest != "v1.3.0-rc.1" {
		t.Fatalf("%+v", st)
	}
	// Changing channel invalidates the stored answer until the next check.
	if s := c.Status(context.Background(), "stable"); s.Latest != "" {
		t.Fatalf("stale channel data shown: %+v", s)
	}
}

func TestCheckFailureIsReported(t *testing.T) {
	db, _ := store.Open(t.TempDir())
	defer db.Close()
	c := New(db, "v1.0.0")
	c.API = "http://127.0.0.1:1"
	st, err := c.Check(context.Background(), "stable")
	if err == nil || st.LastError == "" || st.CheckedAt == 0 {
		t.Fatalf("%+v %v", st, err)
	}
}
