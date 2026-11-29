package btauth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

func freshTestHome(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	testenv.SetHome(t, dir)
	t.Setenv("XDG_CONFIG_HOME", dir+"/.config")
	t.Setenv("XDG_CACHE_HOME", dir+"/.cache")
	t.Setenv("BITTUNNEL_AUTH_REQUIRED", "1")
	forgetSiteCache()
}

type fakeNewAPI struct {
	mu      sync.Mutex
	tokens  []newAPIToken
	created int
	masked  bool
}

func (f *fakeNewAPI) handler(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/status":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data": map[string]any{
					"system_name":         "BitTunnel Hub",
					"quota_per_unit":      500000,
					"display_in_currency": true,
					"usd_exchange_rate":   7.25,
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/user/login":
			var body struct {
				Username string `json:"username"`
				Password string `json:"password"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.Username != "alice" || body.Password != "secret123" {
				w.WriteHeader(http.StatusOK)
				_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "message": "用户名或密码错误"})
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "session", Value: "sess-alice", Path: "/"})
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data": map[string]any{
					"id":           42,
					"username":     "alice",
					"display_name": "Alice Chen",
					"email":        "alice@example.com",
					"group":        "vip",
					"access_token": "sys-tok-42",
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/token/":
			if r.Header.Get("New-Api-User") != "42" {
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "message": "missing New-Api-User"})
				return
			}
			f.mu.Lock()
			items := make([]newAPIToken, len(f.tokens))
			copy(items, f.tokens)
			if f.masked {
				for i := range items {
					items[i].Key = "abcd************wxyz"
				}
			}
			f.mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data":    map[string]any{"items": items, "total": len(items)},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/token/":
			var in map[string]any
			_ = json.NewDecoder(r.Body).Decode(&in)
			f.mu.Lock()
			f.created++
			tok := newAPIToken{
				ID:             100 + f.created,
				Name:           in["name"].(string),
				Key:            "bt_generated_key_999",
				Status:         1,
				UnlimitedQuota: true,
				ExpiredTime:    -1,
			}
			f.tokens = append(f.tokens, tok)
			f.mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "message": ""})
		case strings.HasPrefix(r.URL.Path, "/api/token/") && strings.HasSuffix(r.URL.Path, "/key"):
			f.mu.Lock()
			key := ""
			if len(f.tokens) > 0 {
				key = f.tokens[len(f.tokens)-1].Key
			}
			f.mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{"key": key}})
		case r.Method == http.MethodGet && r.URL.Path == "/api/user/self":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data": map[string]any{
					"id":            42,
					"username":      "alice",
					"display_name":  "Alice Chen",
					"group":         "vip",
					"quota":         12500000, // $25.00
					"used_quota":    3750000,  // $7.50
					"request_count": 128,
					"aff_quota":     1000000, // $2.00
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/subscription/self":
			now := time.Now().Unix()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data": []map[string]any{
					{
						"id":           7,
						"title":        "Pro 编程月卡",
						"status":       "active",
						"amount_total": 25000000, // $50.00
						"amount_used":  5000000,  // $10.00
						"end_time":     now + 86400*20,
						"reset_period": "monthly",
					},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/data/self":
			now := time.Now().Unix()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data": []map[string]any{
					{"model_name": "claude-sonnet-4-5", "quota": 2000000, "count": 40, "token_used": 180000, "created_at": now},
					{"model_name": "gpt-5.4", "quota": 500000, "count": 15, "token_used": 45000, "created_at": now},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/log/self/stat":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data":    map[string]any{"quota": 2500000, "rpm": 4, "tpm": 9200},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/log/self":
			now := time.Now().Unix()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data": map[string]any{
					"total": 1,
					"items": []map[string]any{
						{
							"id":                901,
							"created_at":        now,
							"type":              2,
							"model_name":        "claude-sonnet-4-5",
							"token_name":        "magpie",
							"quota":             25000, // $0.05
							"prompt_tokens":     1200,
							"completion_tokens": 350,
							"use_time":          3,
							"is_stream":         true,
							"ip":                "127.0.0.1",
							"other":             `{"cache_tokens":800,"frt":420,"model_ratio":1.5,"completion_ratio":5,"group_ratio":0.8,"group":"vip","billing_source":"subscription"}`,
						},
					},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestSignInCreatesAndReusesMagpieKeyAndSyncsProvider(t *testing.T) {
	freshTestHome(t)
	api := &fakeNewAPI{masked: true}
	srv := api.handler(t)
	t.Setenv("BITTUNNEL_API_BASE", srv.URL)

	if GateOpen() {
		t.Fatal("gate should be closed before sign-in")
	}

	if _, err := SignIn(context.Background(), "alice", "wrong"); err == nil || !strings.Contains(err.Error(), "用户名或密码错误") {
		t.Fatalf("expected bad credentials error, got %v", err)
	}

	// First sign-in creates a new "magpie" token and unmasks its key.
	sess, err := SignIn(context.Background(), "alice", "secret123")
	if err != nil {
		t.Fatalf("SignIn failed: %v", err)
	}
	if sess.APIKey != "sk-bt_generated_key_999" || api.created != 1 {
		t.Fatalf("unexpected key %q or created count %d", sess.APIKey, api.created)
	}
	if !GateOpen() {
		t.Fatal("gate should be open after sign-in")
	}

	// Built-in BitTunnel provider is configured and protected from deletion.
	p, err := provider.Find(ProviderID)
	if err != nil {
		t.Fatalf("provider.Find(bittunnel): %v", err)
	}
	if p.Key != "sk-bt_generated_key_999" || p.Chat != srv.URL+"/v1" || p.Anthropic != srv.URL {
		t.Fatalf("unexpected provider config: %+v", p)
	}
	if err := provider.Delete(ProviderID); err == nil {
		t.Fatal("expected built-in bittunnel provider to refuse deletion while signed in")
	}

	// Second sign-in reuses the existing "magpie" token rather than creating another.
	sess2, err := SignIn(context.Background(), "alice", "secret123")
	if err != nil {
		t.Fatalf("second SignIn failed: %v", err)
	}
	if sess2.APIKey != sess.APIKey || api.created != 1 {
		t.Fatalf("expected key reuse (created=1), got created=%d key=%q", api.created, sess2.APIKey)
	}

	// Overview & Logs parsing.
	ov, err := FetchOverview(context.Background(), "7d")
	if err != nil {
		t.Fatalf("FetchOverview: %v", err)
	}
	if ov.Wallet.BalanceUSD != 25 || ov.Wallet.UsedUSD != 7.5 || len(ov.Plans) != 1 || ov.Plans[0].RemainingUSD != 40 {
		t.Fatalf("unexpected overview wallet/plans: %+v", ov)
	}
	if len(ov.Usage.Models) != 2 || ov.Usage.Models[0].Model != "claude-sonnet-4-5" || ov.Usage.TotalUSD != 5 {
		t.Fatalf("unexpected overview usage: %+v", ov.Usage)
	}

	logs, err := FetchLogs(context.Background(), LogsQuery{Period: "7d", Page: 1, Size: 20})
	if err != nil {
		t.Fatalf("FetchLogs: %v", err)
	}
	if logs.Total != 1 || len(logs.Items) != 1 {
		t.Fatalf("unexpected logs page: %+v", logs)
	}
	item := logs.Items[0]
	if item.CacheTokens != 800 || item.FirstTokenMs != 420 || item.BillingSource != "plan" || item.CostUSD != 0.05 {
		t.Fatalf("unexpected parsed log item: %+v", item)
	}

	// SignOut clears session and removes credentials.
	if err := SignOut(); err != nil {
		t.Fatalf("SignOut: %v", err)
	}
	if GateOpen() {
		t.Fatal("gate should be closed after SignOut")
	}
	if _, err := provider.Find(ProviderID); err == nil {
		t.Fatal("bittunnel provider should be removed after SignOut")
	}
}

func TestCorruptedAuthFileFailsClosedAndBacksUpOnReLogin(t *testing.T) {
	freshTestHome(t)
	api := &fakeNewAPI{}
	srv := api.handler(t)
	t.Setenv("BITTUNNEL_API_BASE", srv.URL)

	if err := os.MkdirAll(Path()[:strings.LastIndex(Path(), "/")], 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(), []byte("{not-valid-json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if GateOpen() {
		t.Fatal("corrupted auth file must fail closed")
	}
	st := CurrentState()
	if st.SignedIn || st.FileError == "" {
		t.Fatalf("expected FileError on corrupted auth file, got %+v", st)
	}

	if _, err := SignIn(context.Background(), "alice", "secret123"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(Path() + ".corrupt"); err != nil {
		t.Fatalf("expected corrupted file to be backed up aside: %v", err)
	}
}
