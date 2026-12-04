package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

type mockBMC struct {
	mu        sync.Mutex
	inserted  bool
	image     string
	power     string
	boot      map[string]any
	lastReset string
}

func newMockBMC() *mockBMC {
	return &mockBMC{
		power: "Off",
		boot: map[string]any{
			"BootSourceOverrideEnabled": "Disabled",
			"BootSourceOverrideTarget":  "None",
			"BootSourceOverrideMode":    "UEFI",
		},
	}
}

func (m *mockBMC) handler() http.Handler {
	mux := http.NewServeMux()
	write := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	writeStatus := func(w http.ResponseWriter, code int) { w.WriteHeader(code) }

	mux.HandleFunc("/redfish/v1/", func(w http.ResponseWriter, r *http.Request) {
		write(w, map[string]any{
			"@odata.id": "/redfish/v1/",
			"Id":        "RootService",
			"Systems":   map[string]string{"@odata.id": "/redfish/v1/Systems"},
			"Managers":  map[string]string{"@odata.id": "/redfish/v1/Managers"},
			"Links": map[string]any{
				"Sessions": map[string]string{"@odata.id": "/redfish/v1/SessionService/Sessions"},
			},
		})
	})
	mux.HandleFunc("/redfish/v1/SessionService/Sessions", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeStatus(w, http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("X-Auth-Token", "test-token")
		w.Header().Set("Location", "/redfish/v1/SessionService/Sessions/1")
		w.WriteHeader(http.StatusCreated)
		write(w, map[string]any{"@odata.id": "/redfish/v1/SessionService/Sessions/1", "Id": "1", "UserName": "u"})
	})
	mux.HandleFunc("/redfish/v1/SessionService/Sessions/1", func(w http.ResponseWriter, r *http.Request) {
		writeStatus(w, http.StatusNoContent)
	})
	mux.HandleFunc("/redfish/v1/Systems", func(w http.ResponseWriter, r *http.Request) {
		write(w, map[string]any{
			"@odata.id":           "/redfish/v1/Systems",
			"Members":             []map[string]string{{"@odata.id": "/redfish/v1/Systems/1"}},
			"Members@odata.count": 1,
		})
	})
	mux.HandleFunc("/redfish/v1/Systems/1", func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if r.Method == http.MethodPatch {
			var body struct {
				Boot map[string]any `json:"Boot"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			for k, v := range body.Boot {
				m.boot[k] = v
			}
			writeStatus(w, http.StatusNoContent)
			return
		}
		write(w, map[string]any{
			"@odata.id":    "/redfish/v1/Systems/1",
			"Id":           "1",
			"SerialNumber": "ABC123",
			"Model":        "PowerEdge R670",
			"Manufacturer": "Dell Inc.",
			"PowerState":   m.power,
			"Boot":         m.boot,
			"Actions": map[string]any{
				"#ComputerSystem.Reset": map[string]any{
					"target":                            "/redfish/v1/Systems/1/Actions/ComputerSystem.Reset",
					"ResetType@Redfish.AllowableValues": []string{"On", "ForceRestart", "ForceOff", "GracefulShutdown"},
				},
			},
		})
	})
	mux.HandleFunc("/redfish/v1/Systems/1/Actions/ComputerSystem.Reset", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ResetType string `json:"ResetType"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		m.mu.Lock()
		m.lastReset = body.ResetType
		m.power = "On"
		m.mu.Unlock()
		writeStatus(w, http.StatusNoContent)
	})
	mux.HandleFunc("/redfish/v1/Managers", func(w http.ResponseWriter, r *http.Request) {
		write(w, map[string]any{
			"@odata.id":           "/redfish/v1/Managers",
			"Members":             []map[string]string{{"@odata.id": "/redfish/v1/Managers/1"}},
			"Members@odata.count": 1,
		})
	})
	mux.HandleFunc("/redfish/v1/Managers/1", func(w http.ResponseWriter, r *http.Request) {
		write(w, map[string]any{
			"@odata.id":    "/redfish/v1/Managers/1",
			"Id":           "1",
			"VirtualMedia": map[string]string{"@odata.id": "/redfish/v1/Managers/1/VirtualMedia"},
		})
	})
	mux.HandleFunc("/redfish/v1/Managers/1/VirtualMedia", func(w http.ResponseWriter, r *http.Request) {
		write(w, map[string]any{
			"@odata.id":           "/redfish/v1/Managers/1/VirtualMedia",
			"Members":             []map[string]string{{"@odata.id": "/redfish/v1/Managers/1/VirtualMedia/Cd"}},
			"Members@odata.count": 1,
		})
	})
	mux.HandleFunc("/redfish/v1/Managers/1/VirtualMedia/Cd", func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		defer m.mu.Unlock()
		write(w, map[string]any{
			"@odata.id":      "/redfish/v1/Managers/1/VirtualMedia/Cd",
			"Id":             "Cd",
			"MediaTypes":     []string{"CD", "DVD"},
			"Inserted":       m.inserted,
			"Image":          m.image,
			"WriteProtected": true,
			"ConnectedVia": func() string {
				if m.inserted {
					return "URI"
				}
				return "NotConnected"
			}(),
			"Actions": map[string]any{
				"#VirtualMedia.InsertMedia": map[string]string{
					"target": "/redfish/v1/Managers/1/VirtualMedia/Cd/Actions/VirtualMedia.InsertMedia",
				},
				"#VirtualMedia.EjectMedia": map[string]string{
					"target": "/redfish/v1/Managers/1/VirtualMedia/Cd/Actions/VirtualMedia.EjectMedia",
				},
			},
		})
	})
	mux.HandleFunc("/redfish/v1/Managers/1/VirtualMedia/Cd/Actions/VirtualMedia.InsertMedia", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Image string `json:"Image"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		m.mu.Lock()
		m.inserted = true
		m.image = body.Image
		m.mu.Unlock()
		writeStatus(w, http.StatusNoContent)
	})
	mux.HandleFunc("/redfish/v1/Managers/1/VirtualMedia/Cd/Actions/VirtualMedia.EjectMedia", func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		m.inserted = false
		m.image = ""
		m.mu.Unlock()
		writeStatus(w, http.StatusNoContent)
	})
	return mux
}

func TestConnectRedfishAndActions(t *testing.T) {
	mock := newMockBMC()
	srv := httptest.NewTLSServer(mock.handler())
	defer srv.Close()

	host := &Host{
		Hostname: "r670-01", Serial: "ABC123", Model: "PowerEdge R670",
		BMCAddress: srv.URL, BMCPort: 443, endpoint: srv.URL,
		IPMIPort: 623, SOLEnabled: false, Timeout: time.Minute,
	}
	sec := &Secret{Ref: "test", Username: "u", Password: "p"}
	cfg := &Config{Insecure: true}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	redactor := NewRedactor()

	ctx := context.Background()
	rc, err := ConnectRedfish(ctx, host, sec, cfg, logger, redactor)
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Logout()

	pre, err := rc.Preflight(host)
	if err != nil {
		t.Fatal(err)
	}
	if pre.Serial != "ABC123" || pre.Model != "PowerEdge R670" {
		t.Fatalf("unexpected preflight: %#v", pre)
	}
	if pre.VirtualMediaID != "Cd" {
		t.Fatalf("vm id = %q", pre.VirtualMediaID)
	}

	if err := rc.InsertMedia(ctx, "https://repo/edge.iso"); err != nil {
		t.Fatal(err)
	}
	mock.mu.Lock()
	inserted, image := mock.inserted, mock.image
	mock.mu.Unlock()
	if !inserted || image != "https://repo/edge.iso" {
		t.Fatalf("media state inserted=%v image=%q", inserted, image)
	}

	if err := rc.SetOneTimeCDBoot("uefi"); err != nil {
		t.Fatal(err)
	}
	mock.mu.Lock()
	boot := mock.boot
	mock.mu.Unlock()
	if boot["BootSourceOverrideEnabled"] != "Once" || boot["BootSourceOverrideTarget"] != "Cd" {
		t.Fatalf("boot = %#v", boot)
	}

	if err := rc.ForceRestart(ctx); err != nil {
		t.Fatal(err)
	}
	mock.mu.Lock()
	lastReset := mock.lastReset
	mock.mu.Unlock()
	if lastReset != "ForceRestart" {
		t.Fatalf("reset = %q", lastReset)
	}

	if err := rc.EjectMedia(ctx); err != nil {
		t.Fatal(err)
	}
	mock.mu.Lock()
	inserted = mock.inserted
	mock.mu.Unlock()
	if inserted {
		t.Fatal("media still inserted")
	}

	if err := rc.RestoreBoot(); err != nil {
		t.Fatal(err)
	}
	mock.mu.Lock()
	boot = mock.boot
	mock.mu.Unlock()
	if boot["BootSourceOverrideEnabled"] != "Disabled" || boot["BootSourceOverrideTarget"] != "None" {
		t.Fatalf("restored boot = %#v", boot)
	}
}
