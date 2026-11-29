package btauth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/provider"
)

func newHTTPClient(timeout time.Duration) *http.Client {
	jar, _ := cookiejar.New(nil)
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = netproxy.Func
	netproxy.TrustEnvRoots(tr)
	return &http.Client{
		Timeout:   timeout,
		Jar:       jar,
		Transport: netproxy.Dispatch(tr),
	}
}

type newAPIEnvelope struct {
	Success bool            `json:"success"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

type loginUserData struct {
	ID          int    `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Email       string `json:"email"`
	Group       string `json:"group"`
	AccessToken string `json:"access_token"`
	Require2FA  bool   `json:"require_2fa"`
}

type newAPIToken struct {
	ID             int    `json:"id"`
	Name           string `json:"name"`
	Key            string `json:"key"`
	Status         int    `json:"status"`
	RemainQuota    int64  `json:"remain_quota"`
	UnlimitedQuota bool   `json:"unlimited_quota"`
	ExpiredTime    int64  `json:"expired_time"`
	CreatedTime    int64  `json:"created_time"`
}

// SignIn authenticates against New API (/api/user/login), reuses or creates
// an unlimited token named "magpie", persists the session, and synchronizes
// the built-in BitTunnel provider.
func SignIn(ctx context.Context, username, password string) (Session, error) {
	username = strings.TrimSpace(username)
	if username == "" || password == "" {
		return Session{}, errors.New("请输入账号和密码")
	}
	base := BaseURL()
	client := newHTTPClient(25 * time.Second)

	loginBody, _ := json.Marshal(map[string]string{
		"username": username,
		"password": password,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/user/login", bytes.NewReader(loginBody))
	if err != nil {
		return Session{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	res, err := client.Do(req)
	if err != nil {
		return Session{}, fmt.Errorf("无法连接服务 (%s): %w", base, err)
	}
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 2<<20))
	res.Body.Close()

	var env newAPIEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		if res.StatusCode >= 400 {
			return Session{}, fmt.Errorf("登录失败 (HTTP %d)", res.StatusCode)
		}
		return Session{}, errors.New("服务端返回了非预期的响应格式，请确认服务地址是否正确")
	}
	if !env.Success || res.StatusCode >= 400 {
		msg := strings.TrimSpace(env.Message)
		if msg == "" {
			msg = fmt.Sprintf("登录被拒绝 (HTTP %d)", res.StatusCode)
		}
		return Session{}, errors.New(msg)
	}

	var user loginUserData
	if len(env.Data) > 0 && string(env.Data) != "null" {
		if err := json.Unmarshal(env.Data, &user); err != nil {
			return Session{}, fmt.Errorf("解析用户信息失败: %w", err)
		}
	}
	if user.Require2FA {
		return Session{}, errors.New("该账号开启了两步验证 (2FA)，请先关闭两步验证后登录")
	}
	if user.Username == "" {
		user.Username = username
	}

	cookieHeader := cookiesForBase(client.Jar, base)

	// If the account has never generated a system access_token, initialize one
	// once so subsequent dashboard queries (/api/user/self, /api/log/self) work
	// reliably across restarts without depending solely on cookie expiry.
	accessToken := strings.TrimSpace(user.AccessToken)
	if accessToken == "" && cookieHeader != "" {
		if tok, err := fetchOrInitAccessToken(ctx, client, base, user.ID, cookieHeader); err == nil && tok != "" {
			accessToken = tok
		}
	}

	// If user ID wasn't in login data, read /api/user/self once.
	if user.ID <= 0 {
		if self, err := fetchUserSelfRaw(ctx, client, base, user.ID, accessToken, cookieHeader); err == nil && self.ID > 0 {
			user.ID = self.ID
			if user.DisplayName == "" {
				user.DisplayName = self.DisplayName
			}
			if user.Group == "" {
				user.Group = self.Group
			}
		}
	}

	apiKey, tokenID, err := findOrCreateMagpieKey(ctx, client, base, user.ID, accessToken, cookieHeader)
	if err != nil {
		return Session{}, err
	}

	sess := Session{
		BaseURL:     base,
		UserID:      user.ID,
		Username:    user.Username,
		DisplayName: strings.TrimSpace(user.DisplayName),
		Email:       strings.TrimSpace(user.Email),
		Group:       strings.TrimSpace(user.Group),
		AccessToken: accessToken,
		Cookie:      cookieHeader,
		APIKey:      apiKey,
		TokenID:     tokenID,
		SignedInAt:  time.Now().UTC(),
	}
	if err := SaveSession(sess); err != nil {
		return Session{}, fmt.Errorf("保存登录会话失败: %w", err)
	}
	if err := SyncProvider(sess); err != nil {
		return Session{}, fmt.Errorf("配置内置供应商失败: %w", err)
	}
	forgetSiteCache()
	return sess, nil
}

func cookiesForBase(jar http.CookieJar, base string) string {
	if jar == nil {
		return ""
	}
	u, err := url.Parse(base)
	if err != nil {
		return ""
	}
	cs := jar.Cookies(u)
	if len(cs) == 0 {
		return ""
	}
	parts := make([]string, 0, len(cs))
	for _, c := range cs {
		if c.Name != "" && c.Value != "" {
			parts = append(parts, c.Name+"="+c.Value)
		}
	}
	return strings.Join(parts, "; ")
}

func setPanelAuthHeaders(req *http.Request, userID int, accessToken, cookieHeader string) {
	req.Header.Set("Accept", "application/json")
	if userID > 0 {
		req.Header.Set(provider.NewAPIUserHeader, strconv.Itoa(userID))
	}
	if strings.TrimSpace(accessToken) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(accessToken))
	}
	if strings.TrimSpace(cookieHeader) != "" && req.Header.Get("Cookie") == "" {
		req.Header.Set("Cookie", cookieHeader)
	}
}

func doPanelJSON(ctx context.Context, client *http.Client, method, fullURL string, userID int, accessToken, cookieHeader string, body any) (newAPIEnvelope, int, error) {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return newAPIEnvelope{}, 0, err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, fullURL, rdr)
	if err != nil {
		return newAPIEnvelope{}, 0, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	setPanelAuthHeaders(req, userID, accessToken, cookieHeader)
	res, err := client.Do(req)
	if err != nil {
		return newAPIEnvelope{}, 0, err
	}
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	res.Body.Close()

	var env newAPIEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return newAPIEnvelope{}, res.StatusCode, fmt.Errorf("HTTP %d: 响应无法解析", res.StatusCode)
	}
	return env, res.StatusCode, nil
}

func fetchOrInitAccessToken(ctx context.Context, client *http.Client, base string, userID int, cookieHeader string) (string, error) {
	env, code, err := doPanelJSON(ctx, client, http.MethodGet, base+"/api/user/token", userID, "", cookieHeader, nil)
	if err != nil || code >= 400 || !env.Success {
		return "", fmt.Errorf("init token failed")
	}
	var tok string
	if json.Unmarshal(env.Data, &tok) == nil && strings.TrimSpace(tok) != "" {
		return strings.TrimSpace(tok), nil
	}
	var obj struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
	}
	if json.Unmarshal(env.Data, &obj) == nil {
		if obj.AccessToken != "" {
			return strings.TrimSpace(obj.AccessToken), nil
		}
		return strings.TrimSpace(obj.Token), nil
	}
	return "", nil
}

func findOrCreateMagpieKey(ctx context.Context, client *http.Client, base string, userID int, accessToken, cookieHeader string) (string, int, error) {
	tokens, err := listNewAPITokens(ctx, client, base, userID, accessToken, cookieHeader)
	if err == nil {
		if key, id, ok := pickUsableMagpieToken(ctx, client, base, userID, accessToken, cookieHeader, tokens); ok {
			return key, id, nil
		}
	}

	// Create a new unlimited token named "magpie".
	createReq := map[string]any{
		"name":                 TokenName,
		"remain_quota":         500000,
		"expired_time":         -1,
		"unlimited_quota":      true,
		"model_limits_enabled": false,
		"model_limits":         "",
		"allow_ips":            "",
		"group":                "",
	}
	env, code, cerr := doPanelJSON(ctx, client, http.MethodPost, base+"/api/token/", userID, accessToken, cookieHeader, createReq)
	if cerr != nil {
		return "", 0, fmt.Errorf("创建 API Key 失败: %w", cerr)
	}
	if !env.Success || code >= 400 {
		msg := strings.TrimSpace(env.Message)
		if msg == "" {
			msg = fmt.Sprintf("HTTP %d", code)
		}
		return "", 0, fmt.Errorf("创建 API Key 被拒绝: %s", msg)
	}

	// Some New API versions return the created token object directly in data.
	if len(env.Data) > 0 && string(env.Data) != "null" {
		var created newAPIToken
		if json.Unmarshal(env.Data, &created) == nil {
			if k := normalizeSecretKey(created.Key); k != "" {
				return k, created.ID, nil
			}
			if created.ID > 0 {
				if k, ok := revealTokenKey(ctx, client, base, userID, accessToken, cookieHeader, created.ID); ok {
					return k, created.ID, nil
				}
			}
		}
	}

	// Re-fetch token list to retrieve the newly created "magpie" key.
	tokens, err = listNewAPITokens(ctx, client, base, userID, accessToken, cookieHeader)
	if err != nil {
		return "", 0, fmt.Errorf("创建后读取 API Key 列表失败: %w", err)
	}
	if key, id, ok := pickUsableMagpieToken(ctx, client, base, userID, accessToken, cookieHeader, tokens); ok {
		return key, id, nil
	}
	return "", 0, errors.New("已在服务端创建令牌，但未能获取到明文 API Key")
}

func listNewAPITokens(ctx context.Context, client *http.Client, base string, userID int, accessToken, cookieHeader string) ([]newAPIToken, error) {
	env, code, err := doPanelJSON(ctx, client, http.MethodGet, base+"/api/token/?p=0&size=100", userID, accessToken, cookieHeader, nil)
	if err != nil {
		return nil, err
	}
	if !env.Success || code >= 400 {
		return nil, fmt.Errorf("读取令牌列表失败: %s", strings.TrimSpace(env.Message))
	}
	return decodeTokenSlice(env.Data)
}

func decodeTokenSlice(raw json.RawMessage) ([]newAPIToken, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var direct []newAPIToken
	if err := json.Unmarshal(raw, &direct); err == nil {
		return direct, nil
	}
	var paged struct {
		Items []newAPIToken `json:"items"`
		Data  []newAPIToken `json:"data"`
	}
	if err := json.Unmarshal(raw, &paged); err != nil {
		return nil, err
	}
	if len(paged.Items) > 0 {
		return paged.Items, nil
	}
	return paged.Data, nil
}

func pickUsableMagpieToken(ctx context.Context, client *http.Client, base string, userID int, accessToken, cookieHeader string, tokens []newAPIToken) (string, int, bool) {
	now := time.Now().Unix()
	var best *newAPIToken
	for i := range tokens {
		t := &tokens[i]
		if t.Name != TokenName || t.Status != 1 {
			continue
		}
		if t.ExpiredTime != -1 && t.ExpiredTime > 0 && t.ExpiredTime <= now {
			continue
		}
		if !t.UnlimitedQuota && t.RemainQuota <= 0 {
			continue
		}
		if best == nil || t.ID > best.ID {
			best = t
		}
	}
	if best == nil {
		return "", 0, false
	}
	if k := normalizeSecretKey(best.Key); k != "" {
		return k, best.ID, true
	}
	if best.ID > 0 {
		if k, ok := revealTokenKey(ctx, client, base, userID, accessToken, cookieHeader, best.ID); ok {
			return k, best.ID, true
		}
	}
	return "", 0, false
}

// revealTokenKey fetches the unmasked plaintext key for New API versions that
// mask keys in GET /api/token/ list responses.
func revealTokenKey(ctx context.Context, client *http.Client, base string, userID int, accessToken, cookieHeader string, id int) (string, bool) {
	u := fmt.Sprintf("%s/api/token/%d/key", base, id)
	for _, method := range []string{http.MethodPost, http.MethodGet} {
		env, code, err := doPanelJSON(ctx, client, method, u, userID, accessToken, cookieHeader, nil)
		if err == nil && code < 400 && env.Success {
			if k := extractKeyFromData(env.Data); k != "" {
				return k, true
			}
		}
	}
	// Fallback: GET /api/token/{id}
	env, code, err := doPanelJSON(ctx, client, http.MethodGet, fmt.Sprintf("%s/api/token/%d", base, id), userID, accessToken, cookieHeader, nil)
	if err == nil && code < 400 && env.Success {
		if k := extractKeyFromData(env.Data); k != "" {
			return k, true
		}
	}
	return "", false
}

func extractKeyFromData(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		if k := normalizeSecretKey(s); k != "" {
			return k
		}
	}
	var obj struct {
		Key string `json:"key"`
	}
	if json.Unmarshal(raw, &obj) == nil {
		return normalizeSecretKey(obj.Key)
	}
	return ""
}

// normalizeSecretKey ensures the key is unmasked and starts with "sk-".
func normalizeSecretKey(raw string) string {
	k := strings.TrimSpace(raw)
	if k == "" || strings.Contains(k, "*") {
		return ""
	}
	if !strings.HasPrefix(k, "sk-") {
		k = "sk-" + k
	}
	return k
}
