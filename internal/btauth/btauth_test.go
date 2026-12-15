package btauth

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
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
	modern  bool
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
			if f.modern {
				http.SetCookie(w, &http.Cookie{Name: "new_api_refresh", Value: "first", Path: "/api/user/auth", HttpOnly: true})
				io.WriteString(w, `{"success":true,"data":{"user":{"id":42,"username":"alice"},"session":{"sid":"sid1"},"access_token":"old","access_expires_at":1}}`)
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
			if _, explicit := in["auto_groups"]; in["group"] != "auto" || explicit {
				t.Error("new token must inherit the server's Auto groups")
			}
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
							"token_name":        "bittunnel",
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

func TestBitTunnelSessionRotation(t *testing.T) {
	freshTestHome(t)
	upstream := (&fakeNewAPI{modern: true}).handler(t)
	defer upstream.Close()
	var refresh, logout atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if !strings.HasPrefix(req.URL.Path, "/api/user/auth/") {
			if _, err := req.Cookie("new_api_refresh"); err == nil {
				t.Error("refresh cookie outside auth path")
			}
			upstream.Config.Handler.ServeHTTP(w, req)
			return
		}
		cookie, err := req.Cookie("new_api_refresh")
		if err != nil || req.Method != "POST" || req.Header.Get("X-Auth-Session") != "sid1" || req.Header.Get("Origin") != "http://"+req.Host {
			t.Error("missing session headers")
			return
		}
		if req.URL.Path == "/api/user/auth/logout" {
			logout.Add(1)
			if cookie.Value != "second" || req.Header.Get("Authorization") != "Bearer new" {
				t.Error("logout used old credentials")
			}
			io.WriteString(w, `{"success":true}`)
			return
		}
		if req.URL.Path != "/api/user/auth/refresh" || cookie.Value != "first" {
			t.Error("incorrect refresh")
		}
		refresh.Add(1)
		http.SetCookie(w, &http.Cookie{Name: "new_api_refresh", Value: "second", Path: "/api/user/auth", HttpOnly: true})
		io.WriteString(w, `{"success":true,"data":{"user":{"id":42},"session":{"sid":"sid1"},"access_token":"new","access_expires_at":4102444800}}`)
	}))
	defer srv.Close()
	t.Setenv("BITTUNNEL_API_BASE", srv.URL)
	initial, err := SignIn(t.Context(), "alice", "secret123")
	if err != nil {
		t.Fatal(err)
	}
	if initial.UserID != 42 || initial.RefreshToken != "first" || initial.SessionID != "sid1" {
		t.Fatal("incomplete login")
	}
	var group sync.WaitGroup
	for range 5 {
		group.Go(func() {
			token, err := dashboardRead(t.Context(), func(sess Session) (string, error) { return sess.AccessToken, nil })
			if err != nil || token != "new" {
				t.Errorf("read after rotation: %v", err)
			}
		})
	}
	group.Wait()
	initial.LocalSubscriptions = map[string]string{"codex": "account"}
	if err := SaveSubscriptions(initial); err != nil {
		t.Fatal(err)
	}
	saved, ok, err := Load()
	if !ok || err != nil || saved.RefreshToken != "second" || refresh.Load() != 1 {
		t.Fatal("rotation not persisted exactly once")
	}
	if err := SignOut(); err != nil || logout.Load() != 1 || GateOpen() {
		t.Fatal("logout failed")
	}
}

func TestBitTunnelRefreshFailure(t *testing.T) {
	freshTestHome(t)
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if attempts.Add(1) == 1 {
			w.WriteHeader(503)
		} else {
			w.WriteHeader(401)
		}
		io.WriteString(w, `{"success":false}`)
	}))
	defer srv.Close()
	if err := SaveSession(Session{BaseURL: srv.URL, UserID: 42, APIKey: "model", SessionID: "sid", RefreshToken: "refresh"}); err != nil {
		t.Fatal(err)
	}
	denied := func(Session) (string, error) { return "", ErrAuthRequired }
	if _, err := dashboardRead(t.Context(), denied); err == nil || !GateOpen() {
		t.Fatal("transient failure lost login")
	}
	if _, err := dashboardRead(t.Context(), denied); !errors.Is(err, ErrAuthRequired) || GateOpen() {
		t.Fatal("revoked session remained open")
	}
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

	// First sign-in creates a new "bittunnel" token and unmasks its key.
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

	other := *p
	other.ID = "other"
	if provider.Save(other) == nil {
		t.Fatal("accepted third-party provider")
	}
	other.ID = ProviderID
	other.Chat = "https://example.invalid/v1"
	if provider.Save(other) == nil {
		t.Fatal("accepted changed endpoint")
	}
	t.Setenv("BITTUNNEL_AUTH_REQUIRED", "0")
	other.ID = "other"
	other.Name = "Other"
	if err := provider.Save(other); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BITTUNNEL_AUTH_REQUIRED", "1")
	if all := provider.All(); len(all) != 1 || all[0].ID != ProviderID {
		t.Fatal("unmanaged provider visible")
	}

	// Second sign-in reuses the existing "bittunnel" token rather than creating another.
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

func TestBitTunnelIgnoresMagpieSandbox(t *testing.T) {
	t.Setenv("MAGPIE_TEST_SANDBOX", t.TempDir())
	t.Setenv("BITTUNNEL_TEST_SANDBOX", "")
	t.Setenv("BITTUNNEL_AUTH_REQUIRED", "")
	if !Required() {
		t.Fatal("an unrelated sandbox disabled sign-in")
	}
}

func TestCorruptedAuthFileFailsClosedAndBacksUpOnReLogin(t *testing.T) {
	freshTestHome(t)
	api := &fakeNewAPI{}
	srv := api.handler(t)
	t.Setenv("BITTUNNEL_API_BASE", srv.URL)

	if err := os.MkdirAll(filepath.Dir(Path()), 0o700); err != nil {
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

func TestWalletCheckout(t *testing.T) {
	var mode atomic.Value
	mode.Store("normal")
	var posts atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		state := mode.Load().(string)
		if r.URL.Path != "/api/status" && r.Header.Get("Authorization") != "Bearer dashboard" {
			t.Error("missing account session")
		}
		var data any
		switch r.URL.Path {
		case "/api/user/self":
			balance := 1235
			if state == "low" {
				balance = 0
			}
			data = map[string]int{"id": 7, "quota": balance}
		case "/api/status":
			units := 1000
			if state == "bad units" {
				units = 0
			}
			data = map[string]any{"quota_display_type": "CNY", "quota_per_unit": units, "usd_exchange_rate": 7.3}
		case "/api/subscription/self":
			all := []any{}
			if state == "limited" {
				all = append(all, map[string]any{"subscription": map[string]any{"plan_id": 9, "status": "expired"}})
			}
			data = map[string]any{"all_subscriptions": all}
		case "/api/subscription/plans":
			plan := map[string]any{"id": 9, "title": "Pro", "price_amount": 1.234001, "enabled": true, "total_amount": 100, "duration_unit": "month", "duration_value": 1, "max_purchase_per_user": 1}
			switch state {
			case "price":
				plan["price_amount"] = 1.234002
			case "terms":
				plan["total_amount"] = 99
			case "removed":
				plan["allow_balance_pay"] = false
			}
			data = []any{map[string]any{"plan": plan}, map[string]any{"plan": map[string]any{"id": 10, "title": "Trial", "enabled": true, "total_amount": 0, "price_amount": 0, "duration_unit": "day", "duration_value": 1}}, map[string]any{"plan": map[string]any{"id": 11, "enabled": true, "allow_balance_pay": false}}}
		case "/api/subscription/balance/pay", "/api/user/topup":
			posts.Add(1)
			var body map[string]any
			if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&body) != nil || len(body) != 1 {
				t.Error("invalid checkout payload")
			}
			if r.URL.Path == "/api/user/topup" {
				if body["key"] != "FiXture" {
					t.Error("incorrect redemption code")
				}
				data = 2500
			} else if body["plan_id"] != float64(9) && body["plan_id"] != float64(10) {
				t.Error("incorrect plan")
			}
			switch state {
			case "blocked":
				close(started)
				<-release
			case "lost":
				return
			case "rejected":
				w.Write([]byte(`{"success":false,"message":"FiXture"}`))
				return
			case "timeout":
				w.WriteHeader(504)
				return
			case "expired":
				w.WriteHeader(401)
				return
			}
		default:
			t.Errorf("unexpected route: %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"success": true, "data": data})
	}))
	defer server.Close()
	freshTestHome(t)
	if err := SaveSession(Session{UserID: 7, Username: "fixture", BaseURL: server.URL, AccessToken: "dashboard", APIKey: "model-only"}); err != nil {
		t.Fatal(err)
	}
	errorCode := func(err error) string {
		var problem *WalletError
		if errors.As(err, &problem) {
			return problem.Code
		}
		if errors.Is(err, ErrAuthRequired) {
			return "AUTH_REQUIRED"
		}
		return ""
	}
	ctx := t.Context()
	catalog, err := ListSubscriptionPlans(ctx)
	if err != nil || len(catalog.Plans) != 2 || catalog.Plans[0].Cost != "1235" || catalog.Plans[1].Cost != "0" {
		t.Fatal(catalog, err)
	}
	p, free := catalog.Plans[0], catalog.Plans[1]
	for _, tc := range []struct {
		state string
		user  int
		want  string
	}{{"normal", 8, "ACCOUNT_CHANGED"}, {"price", 7, "PLAN_CHANGED"}, {"terms", 7, "PLAN_CHANGED"}, {"removed", 7, "PLAN_CHANGED"}, {"limited", 7, "PLAN_LIMIT"}, {"bad units", 7, "DISPLAY_UNAVAILABLE"}, {"low", 7, "BALANCE_LOW"}} {
		mode.Store(tc.state)
		if got := errorCode(PurchaseSubscription(ctx, tc.user, p.ID, p.Snapshot)); got != tc.want {
			t.Fatalf("%s: %s", tc.state, got)
		}
	}
	if posts.Load() != 0 {
		t.Fatal("failed checks sent a payment")
	}
	if err = PurchaseSubscription(ctx, 7, free.ID, free.Snapshot); err != nil {
		t.Fatal(err)
	}
	mode.Store("normal")
	amount, err := RedeemBalance(ctx, 7, " FiXture ")
	if err != nil || amount != "2500" {
		t.Fatal(amount, err)
	}
	mode.Store("rejected")
	if _, err = RedeemBalance(ctx, 7, "FiXture"); errorCode(err) != "PAYMENT_REJECTED" {
		t.Fatal(err)
	}
	mode.Store("blocked")
	result := make(chan error, 1)
	go func() { result <- PurchaseSubscription(ctx, 7, p.ID, p.Snapshot) }()
	select {
	case <-started:
	case err := <-result:
		t.Fatal(err)
	}
	duplicate := PurchaseSubscription(ctx, 7, p.ID, p.Snapshot)
	close(release)
	if err = <-result; err != nil || errorCode(duplicate) != "PAYMENT_BUSY" {
		t.Fatal(err, duplicate)
	}
	for _, state := range []string{"lost", "timeout", "expired"} {
		mode.Store(state)
		want := "PAYMENT_UNKNOWN"
		if state == "expired" {
			want = "AUTH_REQUIRED"
		}
		if got := errorCode(PurchaseSubscription(ctx, 7, p.ID, p.Snapshot)); got != want {
			t.Fatalf("%s: %s", state, got)
		}
	}
	if posts.Load() != 7 {
		t.Fatal("unexpected retry", posts.Load())
	}
}
