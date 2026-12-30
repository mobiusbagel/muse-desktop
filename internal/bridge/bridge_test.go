package bridge

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"musebridge/internal/audit"
	"musebridge/internal/rpc"
)

func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	dataDir := t.TempDir()
	rpcHandler := &rpc.Handler{DataDir: dataDir, AssistantFolder: t.TempDir()}
	h := New(Deps{
		Token: func() string { return "test-token-that-is-long-enough" },
		HandleRPC: func(method string, params map[string]any) (any, error) {
			return rpcHandler.Handle(method, params)
		},
		StorageInfo: func() (map[string]any, error) {
			return map[string]any{"folder": "/x/Muse", "usedBytes": 42}, nil
		},
		DataDir: dataDir,
		Status:  &audit.Status{},
	})
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv
}

func get(t *testing.T, url, token string) (int, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	if token != "" {
		req.Header.Set("X-Bridge-Token", token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	var parsed map[string]any
	_ = json.Unmarshal(body, &parsed)
	return resp.StatusCode, parsed
}

func TestHealthIsOpen(t *testing.T) {
	srv := newTestServer(t)
	status, body := get(t, srv.URL+"/health", "")
	if status != 200 {
		t.Fatalf("status = %d", status)
	}
	if body["app"] != "Muse Bridge" || body["version"] != Version || body["bridge"] != "live" || body["storage"] != "ok" {
		t.Errorf("health body = %v", body)
	}
}

func TestStorageRequiresToken(t *testing.T) {
	srv := newTestServer(t)
	status, _ := get(t, srv.URL+"/storage", "")
	if status != 401 {
		t.Fatalf("no-token status = %d, want 401", status)
	}
	status, body := get(t, srv.URL+"/storage", "test-token-that-is-long-enough")
	if status != 200 || body["usedBytes"] != 42.0 {
		t.Fatalf("status = %d body = %v", status, body)
	}
}

func TestRPCAuthAndBadJSON(t *testing.T) {
	srv := newTestServer(t)
	post := func(body, token string) (int, map[string]any) {
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/rpc", strings.NewReader(body))
		if token != "" {
			req.Header.Set("X-Bridge-Token", token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		var parsed map[string]any
		_ = json.Unmarshal(raw, &parsed)
		return resp.StatusCode, parsed
	}

	status, _ := post(`{"method":"fs.list","params":{}}`, "")
	if status != 401 {
		t.Errorf("no-token rpc status = %d, want 401", status)
	}
	status, body := post(`not json`, "test-token-that-is-long-enough")
	if status != 400 {
		t.Errorf("bad json status = %d, want 400", status)
	}
	if body["error"].(map[string]any)["code"] != "bad_json" {
		t.Errorf("bad json body = %v", body)
	}
	status, body = post(`{"params":{}}`, "test-token-that-is-long-enough")
	if status != 400 || body["error"].(map[string]any)["code"] != "bad_request" {
		t.Errorf("missing method: status = %d body = %v", status, body)
	}
	// Tool-level outcomes ride HTTP 200.
	status, body = post(`{"method":"bogus","params":{}}`, "test-token-that-is-long-enough")
	if status != 200 {
		t.Fatalf("unknown method status = %d, want 200", status)
	}
	if body["ok"] != false || body["error"].(map[string]any)["code"] != "unknown_method" {
		t.Errorf("unknown method body = %v", body)
	}
	status, body = post(`{"method":"fs.list","params":{}}`, "test-token-that-is-long-enough")
	if status != 200 || body["ok"] != true {
		t.Errorf("fs.list: status = %d body = %v", status, body)
	}
}

func TestUnknownRoute404(t *testing.T) {
	srv := newTestServer(t)
	status, body := get(t, srv.URL+"/nope", "")
	if status != 404 || body["error"].(map[string]any)["code"] != "not_found" {
		t.Errorf("status = %d body = %v", status, body)
	}
}

func TestIsTailscaleIPv4(t *testing.T) {
	for ip, want := range map[string]bool{
		"100.64.0.1": true, "100.125.62.85": true, "100.127.255.255": true,
		"100.63.0.1": false, "100.128.0.1": false, "192.168.1.1": false,
		"127.0.0.1": false, "not-an-ip": false, "": false,
	} {
		if got := IsTailscaleIPv4(ip); got != want {
			t.Errorf("IsTailscaleIPv4(%q) = %v, want %v", ip, got, want)
		}
	}
}
