package btauth

import (
	"context"
	"errors"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

var signingOut atomic.Bool

func init() {
	provider.ProtectedChange = checkProtectedProvider
}

func checkProtectedProvider(id, op string) error {
	if signingOut.Load() || !Required() {
		return nil
	}
	if !strings.EqualFold(strings.TrimSpace(id), ProviderID) {
		return nil
	}
	switch op {
	case "delete":
		return errors.New("BitTunnel 是当前登录账号绑定的内置服务供应商，不可删除；如需解绑请在侧边栏或设置中退出登录")
	case "rename":
		return errors.New("BitTunnel 内置供应商的 ID 不可重命名")
	}
	return nil
}

// SyncProvider creates or updates the "bittunnel" provider in providers.json,
// preserving any model picks, routing, or fallback preferences the user set.
func SyncProvider(sess Session) error {
	base := strings.TrimRight(strings.TrimSpace(sess.BaseURL), "/")
	if base == "" {
		base = BaseURL()
	}

	var p provider.Provider
	isNew := true
	if existing, err := provider.Find(ProviderID); err == nil && existing != nil && existing.Account == nil {
		p = *existing
		isNew = false
	}

	p.ID = ProviderID
	if strings.TrimSpace(p.Name) == "" {
		p.Name = ProviderName
	}
	if strings.TrimSpace(p.Icon) == "" || p.Icon == "newapi-color" {
		p.Icon = "bittunnel-color"
	}
	p.Chat = base + "/v1"
	p.Responses = base + "/v1"
	p.Anthropic = base
	p.Gemini = base + "/v1beta"
	p.Key = sess.APIKey
	p.KeyName = TokenName
	p.Website = base
	p.KeysURL = base + "/console/token"
	p.Off = false

	h := maps.Clone(p.Headers)
	if h == nil {
		h = map[string]string{}
	}
	for k := range h {
		if strings.EqualFold(k, provider.NewAPIUserHeader) {
			delete(h, k)
		}
	}
	if sess.AccessToken != "" && sess.UserID > 0 {
		p.BalanceURL = base + "/api/user/self"
		p.BalancePath = ""
		p.BalanceToken = sess.AccessToken
		h[provider.NewAPIUserHeader] = strconv.Itoa(sess.UserID)
	} else {
		p.BalanceURL = base + "/api/usage/token"
		p.BalancePath = ""
		p.BalanceToken = ""
	}
	if len(h) == 0 {
		p.Headers = nil
	} else {
		p.Headers = h
	}

	if err := provider.Save(p); err != nil {
		return err
	}
	provider.ForgetBalances()

	if isNew {
		all := provider.All()
		order := make([]string, 0, len(all)+1)
		order = append(order, ProviderID)
		for _, item := range all {
			if item.ID != ProviderID && !slices.Contains(order, item.ID) {
				order = append(order, item.ID)
			}
		}
		_ = provider.SetOrder(order)
	}
	return nil
}

// RefreshModelsAsync fetches the BitTunnel provider's /v1/models list in the background.
func RefreshModelsAsync() {
	go func() {
		p, err := provider.Find(ProviderID)
		if err != nil || p == nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_, _ = p.Fetch(ctx)
	}()
}

// EnsureSynced verifies on startup that a signed-in session's BitTunnel
// provider is present and up to date in providers.json.
func EnsureSynced() {
	sess, ok, err := Load()
	if err != nil || !ok {
		return
	}
	if existing, ferr := provider.Find(ProviderID); ferr != nil || existing == nil || existing.Key != sess.APIKey || existing.Off {
		_ = SyncProvider(sess)
	}
}

// SignOut removes the saved BitTunnel session and clears the API key and
// balance token from the built-in BitTunnel provider so no secret remains on disk.
func SignOut() error {
	signingOut.Store(true)
	defer signingOut.Store(false)

	if err := os.Remove(Path()); err != nil && !os.IsNotExist(err) {
		return err
	}
	if existing, err := provider.Find(ProviderID); err == nil && existing != nil && existing.Account == nil {
		_ = provider.Delete(ProviderID)
	}
	provider.ForgetBalances()
	forgetSiteCache()
	return nil
}
