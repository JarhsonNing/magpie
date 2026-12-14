package btauth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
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
	provider.ManagedID = func() string {
		if Required() {
			return ProviderID
		}
		return ""
	}
	provider.ValidateManaged = validateService
	provider.ManagedGroupOwner = GroupOwner
	provider.ManagedSubscriptions = func() map[string]string {
		sess, ok, err := Load()
		if err != nil || !ok {
			return nil
		}
		return sess.LocalSubscriptions
	}
}

func GroupOwner() string {
	sess, ok, err := Load()
	if err != nil || !ok {
		return ""
	}
	identity := sess.Username
	if sess.UserID > 0 {
		identity = strconv.Itoa(sess.UserID)
	}
	digest := sha256.Sum256([]byte(sess.BaseURL + "\x00" + identity))
	return hex.EncodeToString(digest[:])
}

func validateService(service *provider.Provider) error {
	if !Required() {
		return nil
	}
	sess, ok, err := Load()
	if err != nil || !ok {
		return ErrAuthRequired
	}
	base := sess.BaseURL
	if service.ID != ProviderID || service.Off || service.Key != sess.APIKey || len(service.Keys) != 0 ||
		service.Chat != base+"/v1" || service.Responses != base+"/v1" || service.Anthropic != base || service.Gemini != base+"/v1beta" ||
		service.ModelsURL != "" || service.Proxy != "" || service.InsecureTLS {
		return errors.New("BitTunnel manages the provider, endpoints and credentials")
	}
	return nil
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
// preserving model selections but not custom endpoints or credentials.
func SyncProvider(sess Session) error {
	base := strings.TrimRight(strings.TrimSpace(sess.BaseURL), "/")
	if base == "" {
		base = BaseURL()
	}

	var p provider.Provider
	isNew := true
	if existing, err := provider.Find(ProviderID); err == nil && existing != nil && existing.Account == nil {
		if existing.Key == sess.APIKey && existing.Chat == base+"/v1" {
			p.Models, p.NoModels, p.PickedFrom = existing.Models, existing.NoModels, existing.PickedFrom
		}
		isNew = false
	}

	p.ID = ProviderID
	p.Name = ProviderName
	p.Icon = "bittunnel-color"
	p.Chat = base + "/v1"
	p.Responses = base + "/v1"
	p.Anthropic = base
	p.Gemini = base + "/v1beta"
	p.Key = sess.APIKey
	p.KeyName = TokenName
	p.Website = base
	p.Off = false

	if sess.AccessToken != "" && sess.UserID > 0 {
		p.BalanceURL = base + "/api/user/self"
		p.BalancePath = ""
		p.BalanceToken = sess.AccessToken
		p.Headers = map[string]string{provider.NewAPIUserHeader: strconv.Itoa(sess.UserID)}
	} else {
		p.BalanceURL = base + "/api/usage/token"
		p.BalancePath = ""
		p.BalanceToken = ""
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
	if existing, ferr := provider.Find(ProviderID); ferr != nil || existing == nil || existing.Key != sess.APIKey || existing.Off || validateService(existing) != nil {
		_ = SyncProvider(sess)
	}
}

// SignOut removes the saved BitTunnel session and clears the API key and
// balance token from the built-in BitTunnel provider so no secret remains on disk.
func SignOut() error {
	sessionMu.Lock()
	defer sessionMu.Unlock()
	if sess, ok, _ := Load(); ok && sess.SessionID != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		_, _ = sessionRequest(ctx, sess, "logout")
	}
	return clearSession()
}

func clearSession() error {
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
