package coordination

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/spud/spudshell/phase2/internal/network"
)

func TestHeartbeatReturnsAuthenticatedPresence(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), "control.json")
	server := New(statePath)
	id, err := network.NewIdentity("fedora", "spud", "https://control.example")
	if err != nil {
		t.Fatal(err)
	}
	request(t, server.Handler(), http.MethodPost, "/v1/networks/register", id.Membership, http.StatusNoContent, nil)
	public, err := network.TunnelPublicKey(id.TunnelKey)
	if err != nil {
		t.Fatal(err)
	}
	heartbeat, err := network.NewHeartbeat(id, public, 51820, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	var response network.HeartbeatResponse
	request(t, server.Handler(), http.MethodPost, "/v1/heartbeat", heartbeat, http.StatusOK, &response)
	if len(response.Peers) != 1 || response.Peers[0].DeviceID != id.DeviceID {
		t.Fatalf("unexpected presence response: %+v", response.Peers)
	}
	if response.Peers[0].Endpoint != "198.51.100.8:51820" {
		t.Fatalf("unexpected derived endpoint: %s", response.Peers[0].Endpoint)
	}

	heartbeat.ListenPort++
	request(t, server.Handler(), http.MethodPost, "/v1/heartbeat", heartbeat, http.StatusUnauthorized, nil)

	// State registered before restart must be loaded by the next process.
	restarted := New(statePath)
	request(t, restarted.Handler(), http.MethodGet, "/v1/networks/"+id.NetworkID, nil, http.StatusOK, nil)
}

func request(t *testing.T, handler http.Handler, method, path string, value any, wantStatus int, result any) {
	t.Helper()
	var body bytes.Buffer
	if value != nil {
		if err := json.NewEncoder(&body).Encode(value); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, &body)
	req.RemoteAddr = "198.51.100.8:40231"
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	if recorder.Code != wantStatus {
		t.Fatalf("%s %s status = %d (%s), want %d", method, path, recorder.Code, recorder.Body.String(), wantStatus)
	}
	if result != nil {
		if err := json.NewDecoder(recorder.Body).Decode(result); err != nil {
			t.Fatal(err)
		}
	}
}
