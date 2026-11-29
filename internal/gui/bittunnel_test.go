package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

func TestBitTunnelGUILoginOverviewLogsAndLogout(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(dir, ".cache"))
	t.Setenv("BITTUNNEL_AUTH_REQUIRED", "1")

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/status":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data":    map[string]any{"quota_per_unit": 500000, "usd_exchange_rate": 7.2},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/user/login":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data": map[string]any{
					"id":           9,
					"username":     "bob",
					"display_name": "Bob",
					"group":        "pro",
					"access_token": "tok-bob",
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/token/":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data": []map[string]any{
					{"id": 3, "name": "magpie", "key": "reused_bob_key", "status": 1, "unlimited_quota": true, "expired_time": -1},
				},
			})
		case r.URL.Path == "/api/user/self":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data":    map[string]any{"id": 9, "username": "bob", "quota": 5000000, "used_quota": 1000000, "request_count": 20},
			})
		case r.URL.Path == "/api/subscription/self":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": []any{}})
		case r.URL.Path == "/api/data/self":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data":    []map[string]any{{"model_name": "gpt-5.4", "quota": 500000, "count": 5, "token_used": 12000, "created_at": time.Now().Unix()}},
			})
		case r.URL.Path == "/api/log/self/stat":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{"quota": 500000, "rpm": 1, "tpm": 500}})
		case r.URL.Path == "/api/log/self":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data": map[string]any{
					"total": 1,
					"items": []map[string]any{
						{"id": 11, "created_at": time.Now().Unix(), "model_name": "gpt-5.4", "token_name": "magpie", "quota": 5000, "prompt_tokens": 100, "completion_tokens": 50, "use_time": 1},
					},
				},
			})
		case r.URL.Path == "/v1/models":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"object": "list",
				"data":   []map[string]any{{"id": "gpt-5.4", "object": "model"}},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstream.Close()
	t.Setenv("BITTUNNEL_API_BASE", upstream.URL)

	h := Handler(nil, nil)

	// 1. Before sign-in, boot.js marks document locked and /api/state returns 401.
	bootRec := httptest.NewRecorder()
	h.ServeHTTP(bootRec, httptest.NewRequest(http.MethodGet, "/boot.js", nil))
	if !strings.Contains(bootRec.Body.String(), `dataset.btLocked="1"`) {
		t.Fatalf("boot.js should lock document before login: %s", bootRec.Body.String())
	}
	stateRec := httptest.NewRecorder()
	h.ServeHTTP(stateRec, httptest.NewRequest(http.MethodGet, "/api/state", nil))
	if stateRec.Code != http.StatusUnauthorized {
		t.Fatalf("GET /api/state before login: %d %s", stateRec.Code, stateRec.Body)
	}

	// 2. Login succeeds, provisions BitTunnel provider, unlocks /api/state & /api/bittunnel/overview.
	loginRec := httptest.NewRecorder()
	h.ServeHTTP(loginRec, httptest.NewRequest(http.MethodPost, "/api/bittunnel/login", strings.NewReader(`{"username":"bob","password":"pw"}`)))
	if loginRec.Code != http.StatusOK {
		t.Fatalf("POST /api/bittunnel/login: %d %s", loginRec.Code, loginRec.Body)
	}
	if p, err := provider.Find("bittunnel"); err != nil || p.Key != "sk-reused_bob_key" {
		t.Fatalf("expected bittunnel provider with reused key, got %+v (%v)", p, err)
	}

	ovRec := httptest.NewRecorder()
	h.ServeHTTP(ovRec, httptest.NewRequest(http.MethodGet, "/api/bittunnel/overview?period=7d", nil))
	if ovRec.Code != http.StatusOK || !strings.Contains(ovRec.Body.String(), `"balanceUSD":10`) {
		t.Fatalf("GET /api/bittunnel/overview: %d %s", ovRec.Code, ovRec.Body)
	}

	logsRec := httptest.NewRecorder()
	h.ServeHTTP(logsRec, httptest.NewRequest(http.MethodGet, "/api/bittunnel/logs?period=7d&page=1&size=20", nil))
	if logsRec.Code != http.StatusOK || !strings.Contains(logsRec.Body.String(), `"gpt-5.4"`) {
		t.Fatalf("GET /api/bittunnel/logs: %d %s", logsRec.Code, logsRec.Body)
	}

	// 3. Logout re-locks /api/state.
	outRec := httptest.NewRecorder()
	h.ServeHTTP(outRec, httptest.NewRequest(http.MethodPost, "/api/bittunnel/logout", strings.NewReader(`{}`)))
	if outRec.Code != http.StatusOK {
		t.Fatalf("POST /api/bittunnel/logout: %d %s", outRec.Code, outRec.Body)
	}
	stateAfter := httptest.NewRecorder()
	h.ServeHTTP(stateAfter, httptest.NewRequest(http.MethodGet, "/api/state", nil))
	if stateAfter.Code != http.StatusUnauthorized {
		t.Fatalf("GET /api/state after logout: %d", stateAfter.Code)
	}
}
