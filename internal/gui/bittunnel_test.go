package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/btauth"
	"github.com/yetone/magpie/internal/provider"
)

func TestBitTunnelLocalSources(t *testing.T) {
	ids := codexSignedInSandbox(t)
	t.Setenv("BITTUNNEL_AUTH_REQUIRED", "1")
	t.Setenv("BITTUNNEL_NO_ACCOUNTS", "")
	t.Setenv("BITTUNNEL_NO_KEYCHAIN", "1")
	if err := btauth.SaveSession(btauth.Session{Username: "test", APIKey: "private-key"}); err != nil {
		t.Fatal(err)
	}
	handler := Handler(nil, nil)
	call := func(body string, want int) string {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(method, "/api/bittunnel/sources", strings.NewReader(body)))
		got := rec.Body.String()
		if rec.Code != want || strings.Contains(got, "private-key") || strings.Contains(got, "access_token") {
			t.Fatalf("%d: %s", rec.Code, got)
		}
		return got
	}
	if strings.Contains(call("", 200), `"enabled":true`) || len(provider.All()) != 0 {
		t.Fatal("subscription enabled by default")
	}
	call(`{"id":"other","enabled":true}`, 400)
	claudeDir := filepath.Join(os.Getenv("HOME"), ".claude")
	t.Setenv("CLAUDE_CONFIG_DIR", claudeDir)
	if err := os.MkdirAll(claudeDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(claudeDir, ".credentials.json"), []byte(`{"claudeAiOauth":{"accessToken":"sk-ant-oat01-test","refreshToken":"sk-ant-ort01-test","expiresAt":4102444800000,"subscriptionType":"max","scopes":["user:inference","user:profile"]}}`), 0600); err != nil {
		t.Fatal(err)
	}
	scan := httptest.NewRecorder()
	handler.ServeHTTP(scan, httptest.NewRequest("GET", "/api/bittunnel/sources?scan=1", nil))
	if strings.Count(scan.Body.String(), `"available":true`) != 2 || len(provider.All()) != 0 {
		t.Fatal(scan.Body.String())
	}
	call(`{"id":"claude","enabled":true}`, 200)
	if account, err := provider.Find("claude"); err != nil || !account.On() {
		t.Fatal("missing Claude subscription", err)
	}
	call(`{"id":"claude","enabled":false}`, 200)
	const enable = `{"id":"codex","enabled":true}`
	if got := call(enable, 200); !strings.Contains(got, ids[0]) {
		t.Fatal(got)
	}
	if account, err := provider.Find("codex"); err != nil || !account.On() {
		t.Fatal("missing subscription", err)
	}
	testBitTunnelGroups(t, handler, ids[0])
	call(`{"id":"codex","enabled":false}`, 200)
	if _, err := provider.Find("codex"); err == nil {
		t.Fatal("still enabled")
	}
	call(enable, 200)
	if err := os.Remove(filepath.Join(os.Getenv("CODEX_HOME"), "auth.json")); err != nil {
		t.Fatal(err)
	}
	provider.ForgetAccounts()
	if _, err := provider.Find("codex"); err == nil {
		t.Fatal("used saved login after local logout")
	}
	call(enable, 409)
	if err := btauth.SignOut(); err != nil {
		t.Fatal(err)
	}
	call("", 401)
}

func testBitTunnelGroups(t *testing.T, handler http.Handler, model string) {
	t.Helper()
	session, _, _ := btauth.Load()
	if err := btauth.SyncProvider(session); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModels(btauth.ProviderID, []string{model}); err != nil {
		t.Fatal(err)
	}
	if provider.AutoGroupsOn() || len(provider.Groups()) != 0 {
		t.Fatal("unexpected automatic group")
	}
	call := func(action string, payload btGroup, want int) string {
		t.Helper()
		body, _ := json.Marshal(payload)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("POST", "/api/bittunnel/groups/"+action, strings.NewReader(string(body))))
		if rec.Code != want {
			t.Fatalf("%s: %d %s, models: %v", action, rec.Code, rec.Body, btGroupModels())
		}
		var result btGroup
		_ = json.Unmarshal(rec.Body.Bytes(), &result)
		return result.ID
	}
	group := btGroup{Name: "订阅优先", Members: []string{"codex/" + model, "bittunnel/" + model}, Routing: provider.Ordered}
	invalid := group
	invalid.Members = []string{"codex/unknown"}
	call("save", invalid, 400)
	invalid.Members = []string{group.Members[0], group.Members[0]}
	call("save", invalid, 400)
	local := btGroup{Name: "Local", Members: group.Members[:1], Routing: provider.Ordered}
	local.ID = call("save", local, 200)
	if _, members, found := provider.FindGroup(provider.GroupPrefix + local.ID); !found || len(members) != 1 || members[0].Provider.ID != "codex" {
		t.Fatal("local group resolved outside its selected subscription")
	}
	call("delete", local, 200)
	call("save", group, 403)
	group.AllowPaid = true
	group.ID = call("save", group, 200)
	checkList := func(want int) {
		t.Helper()
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("GET", "/api/bittunnel/groups", nil))
		var result groupsJSON
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &result) != nil || len(result.Groups) != want || strings.Contains(rec.Body.String(), "managedOwner") || len(result.GatewayKeys) != 0 {
			t.Fatal("unexpected routing group catalog")
		}
		if want != 0 && (!slices.ContainsFunc(result.Models, func(ref modelRef) bool { return ref.ID == group.Members[0] }) || len(result.Groups[0].Info) == 0) {
			t.Fatal("missing model or member metadata")
		}
	}
	checkList(1)
	ref := provider.GroupPrefix + group.ID
	if !slices.ContainsFunc(provider.Served(), func(entry provider.Entry) bool { return entry.ID == ref }) {
		t.Fatal("group missing from agent catalog", ref)
	}
	for _, strategy := range []string{provider.Ordered, provider.Rotate, provider.Fastest, provider.Manual} {
		group.Routing = strategy
		group.Pick = group.Members[0]
		call("save", group, 200)
		saved, members, found := provider.FindGroup(ref)
		if !found || saved.Routing != strategy || len(members) == 0 || members[0].Provider.ID != "codex" || (strategy == provider.Manual) != (len(members) == 1) {
			t.Fatalf("%s: got %d members, found %t", strategy, len(members), found)
		}
	}
	group.Disabled = true
	call("toggle", group, 200)
	if _, _, found := provider.FindGroup(ref); found {
		t.Fatal("disabled group routed")
	}
	group.Disabled = false
	call("toggle", group, 200)
	other := session
	other.Username = "another"
	if err := btauth.SaveSession(other); err != nil {
		t.Fatal(err)
	}
	provider.Changed()
	checkList(0)
	call("delete", group, 404)
	if err := btauth.SaveSession(session); err != nil {
		t.Fatal(err)
	}
	provider.Changed()
	call("delete", group, 200)
	if _, _, found := provider.FindGroup(ref); found {
		t.Fatal("deleted group routed")
	}
}

func TestBitTunnelEntry(t *testing.T) {
	handler := Handler(nil, nil)
	for _, path := range []string{"/", "/?mode=panel", "/?view=providers"} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		page := rec.Body.String()
		if rec.Code != http.StatusOK || !strings.Contains(page, `src="bittunnel/client.js?v=`) || strings.Contains(page, `src="app.js`) {
			t.Errorf("%s did not load the standalone BitTunnel client", path)
		}
	}
}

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
					{"id": 3, "name": "bittunnel", "key": "reused_bob_key", "status": 1, "unlimited_quota": true, "expired_time": -1},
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
						{"id": 11, "created_at": time.Now().Unix(), "model_name": "gpt-5.4", "token_name": "bittunnel", "quota": 5000, "prompt_tokens": 100, "completion_tokens": 50, "use_time": 1},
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
	checkPage := func(path string, want int) {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != want {
			t.Fatalf("GET %s: got %d, want %d", path, rec.Code, want)
		}
		if want != http.StatusOK {
			return
		}
		page := rec.Body.String()
		for _, marker := range []string{`id="view-agents"`, `src="plugins/routing/client.js?v=`, `src="plugins/usage/page.js?v=`, `src="app.js?v=`, `href="bittunnel/agents.css?v=`} {
			if !strings.Contains(page, marker) {
				t.Errorf("%s missing %q", path, marker)
			}
		}
		if rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("Content-Security-Policy") != "frame-ancestors 'self'" {
			t.Errorf("unexpected frame headers: %v", rec.Header())
		}
	}
	embeddedPages := func(want int) {
		t.Helper()
		checkPage("/agents.html", want)
		checkPage("/usage.html", want)
		checkPage("/groups.html", want)
	}
	embeddedPages(http.StatusUnauthorized)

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
	h.ServeHTTP(loginRec, httptest.NewRequest(http.MethodPost, "/api/bittunnel/login", strings.NewReader(`{"username":"bob","password":"test-bob-password","remember":true}`)))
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

	embeddedPages(http.StatusOK)
	call := func(method, route, body string, want int) string {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(method, "/api/"+route, strings.NewReader(body)))
		if rec.Code != want || strings.Contains(rec.Body.String(), "reused_bob_key") {
			t.Fatalf("%s: status %d: %s", route, rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	for _, route := range []string{"provider/save", "provider/key", "keys/add", "backup/import", "plugins/add", "provider-keys", "groups/save", "groups/template"} {
		call("POST", route, `{}`, 403)
	}
	const models = "bittunnel/models"
	call("POST", models+"/refresh", `{}`, 200)
	call("POST", models+"/toggle", `{"id":"unknown","enabled":true}`, 400)
	call("POST", models+"/toggle", `{"id":"gpt-5.4","enabled":false}`, 200)
	if got := call("GET", models, "", 200); !strings.Contains(got, `"enabled":false`) {
		t.Fatal(got)
	}
	call("POST", models+"/toggle", `{"id":"gpt-5.4","enabled":true}`, 200)
	call("POST", models+"/map", `{"id":"gpt-5.4","alias":"work-model"}`, 200)
	if got := call("GET", models, "", 200); !strings.Contains(got, `"id":"work-model"`) || !strings.Contains(got, `"source":"gpt-5.4"`) || !strings.Contains(got, `"enabled":true`) {
		t.Fatal(got)
	}
	call("POST", models+"/map", `{"id":"work-model","alias":""}`, 200)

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
	embeddedPages(http.StatusUnauthorized)
	call("GET", models, "", 401)
	if canRemember {
		if got := call("GET", "bittunnel/remember", "", 200); !strings.Contains(got, `"username":"bob"`) || strings.Contains(got, "test-bob-password") {
			t.Fatal("unexpected remembered login metadata")
		}
		call("POST", "bittunnel/login", `{"username":"other","useSaved":true,"remember":true}`, 400)
		call("POST", "bittunnel/login", `{"username":"bob","useSaved":true,"remember":true}`, 200)
		call("POST", "bittunnel/logout", `{}`, 200)
		call("POST", "bittunnel/forget", `{}`, 204)
		call("POST", "bittunnel/login", `{"username":"bob","useSaved":true,"remember":true}`, 400)
	}
}

func TestBitTunnelWalletIsDesktopOnly(t *testing.T) {
	for _, desktop := range []bool{false, true} {
		mux := http.NewServeMux()
		bittunnelRoutes(mux, desktop)
		for _, path := range []string{"/api/bittunnel/wallet/redeem", "/api/bittunnel/subscription/purchase"} {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"user_id":42,"key":"private-code","price":0}`))
			mux.ServeHTTP(rec, req)
			if !desktop && rec.Code != 404 {
				t.Errorf("%s exposed to web client", path)
			}
			if desktop && (rec.Code != 400 || rec.Header().Get("Cache-Control") != "no-store" || strings.Contains(rec.Body.String(), "private-code")) {
				t.Errorf("unexpected invalid payload handling for %s", path)
			}
		}
	}
}

func TestBitTunnelRegisterConfigCodeAndAutoSignIn(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(dir, ".cache"))
	t.Setenv("BITTUNNEL_AUTH_REQUIRED", "1")

	registered := false
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/status":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data": map[string]any{
					"system_name":               "BitTunnel",
					"register_enabled":          true,
					"password_register_enabled": true,
					"email_verification":        true,
					"turnstile_check":           false,
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/verification":
			if r.URL.Query().Get("email") != "carol@example.com" {
				_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "message": "bad email"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "message": ""})
		case r.Method == http.MethodPost && r.URL.Path == "/api/user/register":
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["verification_code"] != "654321" {
				_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "message": "验证码错误"})
				return
			}
			registered = true
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "message": ""})
		case r.Method == http.MethodPost && r.URL.Path == "/api/user/login":
			if !registered {
				_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "message": "not registered"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data": map[string]any{
					"id":           18,
					"username":     "carol",
					"display_name": "carol",
					"email":        "carol@example.com",
					"group":        "default",
					"access_token": "tok-carol",
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/token/":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data": []map[string]any{
					{"id": 7, "name": "bittunnel", "key": "carol_auto_key", "status": 1, "unlimited_quota": true, "expired_time": -1},
				},
			})
		case r.URL.Path == "/v1/models":
			_ = json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": []any{}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstream.Close()
	t.Setenv("BITTUNNEL_API_BASE", upstream.URL)

	h := Handler(nil, nil)

	// 1. Register config is public before login.
	cfgRec := httptest.NewRecorder()
	h.ServeHTTP(cfgRec, httptest.NewRequest(http.MethodGet, "/api/bittunnel/register/config", nil))
	if cfgRec.Code != http.StatusOK || !strings.Contains(cfgRec.Body.String(), `"emailVerification":true`) {
		t.Fatalf("GET /api/bittunnel/register/config: %d %s", cfgRec.Code, cfgRec.Body)
	}

	// 2. Send verification code.
	codeRec := httptest.NewRecorder()
	h.ServeHTTP(codeRec, httptest.NewRequest(http.MethodPost, "/api/bittunnel/register/code", strings.NewReader(`{"email":"carol@example.com"}`)))
	if codeRec.Code != http.StatusNoContent {
		t.Fatalf("POST /api/bittunnel/register/code: %d %s", codeRec.Code, codeRec.Body)
	}

	// 3. Wrong code is rejected.
	badRec := httptest.NewRecorder()
	h.ServeHTTP(badRec, httptest.NewRequest(http.MethodPost, "/api/bittunnel/register", strings.NewReader(`{"username":"carol","password":"password123","email":"carol@example.com","verificationCode":"000000"}`)))
	if badRec.Code == http.StatusOK || !strings.Contains(badRec.Body.String(), "验证码错误") {
		t.Fatalf("expected verification error, got %d %s", badRec.Code, badRec.Body)
	}

	// 4. Valid registration creates account and signs in automatically.
	okRec := httptest.NewRecorder()
	h.ServeHTTP(okRec, httptest.NewRequest(http.MethodPost, "/api/bittunnel/register", strings.NewReader(`{"username":"carol","password":"password123","email":"carol@example.com","verificationCode":"654321"}`)))
	if okRec.Code != http.StatusOK || !strings.Contains(okRec.Body.String(), `"signedIn":true`) {
		t.Fatalf("POST /api/bittunnel/register: %d %s", okRec.Code, okRec.Body)
	}
	if p, err := provider.Find("bittunnel"); err != nil || p.Key != "sk-carol_auto_key" {
		t.Fatalf("expected bittunnel provider after registration, got %+v (%v)", p, err)
	}
}
