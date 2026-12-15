package btauth

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

type WalletError struct {
	Status int
	Code   string
}

func (e *WalletError) Error() string { return e.Code }

var checkout sync.Mutex
var invalidOffer = &WalletError{502, "INVALID_OFFER"}

type QuotaDisplay struct {
	Type       string      `json:"quota_display_type"`
	PerUnit    json.Number `json:"quota_per_unit"`
	USDRate    json.Number `json:"usd_exchange_rate"`
	CustomMark string      `json:"custom_currency_symbol"`
	CustomRate json.Number `json:"custom_currency_exchange_rate"`
}

type planRow struct {
	Plan SubscriptionPlan `json:"plan"`
}

type SubscriptionPlan struct {
	ID           int         `json:"id"`
	Title        string      `json:"title"`
	Subtitle     string      `json:"subtitle"`
	Price        json.Number `json:"price_amount"`
	Enabled      bool        `json:"enabled"`
	Balance      *bool       `json:"allow_balance_pay"`
	Overflow     *bool       `json:"allow_wallet_overflow"`
	Unit         string      `json:"duration_unit"`
	Duration     int         `json:"duration_value"`
	Seconds      int64       `json:"custom_seconds"`
	Reset        string      `json:"quota_reset_period"`
	ResetSeconds int64       `json:"quota_reset_custom_seconds"`
	Total        json.Number `json:"total_amount"`
	Limit        int         `json:"max_purchase_per_user"`
	Upgrade      string      `json:"upgrade_group"`
	Downgrade    string      `json:"downgrade_group"`
}

type Offer struct {
	SubscriptionPlan
	Amount    string `json:"amount_raw"`
	Cost      string `json:"cost_raw"`
	Purchased int    `json:"purchased"`
	Snapshot  string `json:"snapshot"`
}

type Catalog struct {
	UserID  int          `json:"user_id"`
	Balance string       `json:"balance_raw"`
	Display QuotaDisplay `json:"quota_display"`
	Plans   []Offer      `json:"plans"`
}

type walletAccount struct {
	Session
	Balance int64
}

func readWallet(ctx context.Context, sess Session) (walletAccount, error) {
	self, err := fetchUserSelfRaw(ctx, newHTTPClient(12*time.Second), sess.BaseURL, sess.UserID, sess.AccessToken, sess.Cookie)
	if err != nil {
		return walletAccount{}, err
	}
	if self.ID <= 0 || self.ID != sess.UserID {
		return walletAccount{}, &WalletError{409, "ACCOUNT_CHANGED"}
	}
	return walletAccount{sess, self.Quota}, nil
}

func ListSubscriptionPlans(ctx context.Context) (Catalog, error) {
	return dashboardRead(ctx, func(sess Session) (Catalog, error) {
		account, err := readWallet(ctx, sess)
		if err != nil {
			return Catalog{}, err
		}
		return account.catalog(ctx)
	})
}

func (a walletAccount) catalog(ctx context.Context) (Catalog, error) {
	result := Catalog{UserID: a.UserID, Balance: strconv.FormatInt(a.Balance, 10), Plans: []Offer{}}
	client := newHTTPClient(12 * time.Second)
	var history struct {
		All []struct {
			Sub *struct {
				Plan int `json:"plan_id"`
			} `json:"subscription"`
		} `json:"all_subscriptions"`
	}
	var rows []planRow
	d := &result.Display
	for _, query := range []struct {
		path string
		out  any
	}{{"/api/status", d}, {"/api/subscription/self", &history}, {"/api/subscription/plans", &rows}} {
		env, status, err := doPanelJSON(ctx, client, http.MethodGet, a.BaseURL+query.path, a.UserID, a.AccessToken, a.Cookie, nil)
		if status == http.StatusUnauthorized {
			return result, ErrAuthRequired
		}
		if err != nil || status != 200 || !env.Success || json.Unmarshal(env.Data, query.out) != nil {
			return result, invalidOffer
		}
	}
	if rows == nil || history.All == nil {
		return result, invalidOffer
	}
	rate := json.Number("1")
	switch d.Type {
	case "USD", "TOKENS":
	case "CNY":
		rate = d.USDRate
	case "CUSTOM":
		rate = d.CustomRate
	default:
		return result, &WalletError{409, "DISPLAY_UNAVAILABLE"}
	}
	r, rateErr := rate.Float64()
	unit, e := d.PerUnit.Float64()
	if rateErr != nil || r <= 0 || e != nil || unit <= 0 || (d.Type == "CUSTOM" && strings.TrimSpace(d.CustomMark) == "") {
		return result, &WalletError{409, "DISPLAY_UNAVAILABLE"}
	}
	units, ok := new(big.Rat).SetString(d.PerUnit.String())
	if !ok {
		return result, invalidOffer
	}
	counts := map[int]int{}
	for _, item := range history.All {
		if item.Sub == nil {
			return result, invalidOffer
		}
		counts[item.Sub.Plan]++
	}
	for _, row := range rows {
		p := row.Plan
		if !p.Enabled || (p.Balance != nil && !*p.Balance) {
			continue
		}
		total, err := p.Total.Int64()
		if err != nil || total < 0 || p.ID <= 0 || p.Title == "" || p.Limit < 0 {
			return result, invalidOffer
		}
		switch p.Unit {
		case "year", "month", "day", "hour":
			if p.Duration <= 0 {
				return result, invalidOffer
			}
		case "custom":
			if p.Seconds <= 0 {
				return result, invalidOffer
			}
		default:
			return result, invalidOffer
		}
		if p.Reset == "custom" && p.ResetSeconds <= 0 {
			return result, invalidOffer
		}
		if _, err = p.Price.Float64(); err != nil {
			return result, invalidOffer
		}
		price, ok := new(big.Rat).SetString(p.Price.String())
		if !ok || price.Sign() < 0 {
			return result, invalidOffer
		}
		price.Mul(price, units)
		cost := new(big.Int).Quo(price.Num(), price.Denom())
		if !price.IsInt() {
			cost.Add(cost, big.NewInt(1))
		}
		if cost.BitLen() > 53 {
			return result, invalidOffer
		}
		offer := Offer{SubscriptionPlan: p, Amount: p.Total.String(), Cost: cost.String(), Purchased: counts[p.ID]}
		// Bind the confirmation to the displayed terms, including previous purchases.
		raw, err := json.Marshal([]any{a.UserID, a.BaseURL, a.SignedInAt, d, offer})
		if err != nil {
			return result, invalidOffer
		}
		offer.Snapshot = fmt.Sprintf("%x", sha256.Sum256(raw))
		result.Plans = append(result.Plans, offer)
	}
	return result, nil
}

func RedeemBalance(ctx context.Context, id int, key string) (string, error) {
	key = strings.TrimSpace(key)
	if id <= 0 || key == "" {
		return "", &WalletError{400, "PAYMENT_REJECTED"}
	}
	if !checkout.TryLock() {
		return "", &WalletError{409, "PAYMENT_BUSY"}
	}
	defer checkout.Unlock()
	a, err := dashboardRead(ctx, func(sess Session) (walletAccount, error) { return readWallet(ctx, sess) })
	if err != nil {
		return "", err
	}
	if a.UserID != id {
		return "", &WalletError{409, "ACCOUNT_CHANGED"}
	}
	var amount json.Number
	if err = a.pay(ctx, "/api/user/topup", map[string]string{"key": key}, &amount); err != nil {
		return "", err
	}
	if n, err := amount.Int64(); err != nil || n <= 0 {
		return "", &WalletError{502, "PAYMENT_UNKNOWN"}
	}
	return amount.String(), nil
}

func PurchaseSubscription(ctx context.Context, id, planID int, snapshot string) error {
	if id <= 0 || planID <= 0 || len(snapshot) != sha256.Size*2 {
		return &WalletError{400, "PLAN_CHANGED"}
	}
	if !checkout.TryLock() {
		return &WalletError{409, "PAYMENT_BUSY"}
	}
	defer checkout.Unlock()
	var account walletAccount
	catalog, err := dashboardRead(ctx, func(sess Session) (Catalog, error) {
		if sess.UserID != id {
			return Catalog{}, &WalletError{409, "ACCOUNT_CHANGED"}
		}
		var err error
		account, err = readWallet(ctx, sess)
		if err != nil {
			return Catalog{}, err
		}
		return account.catalog(ctx)
	})
	if err != nil {
		return err
	}
	for _, p := range catalog.Plans {
		if p.ID != planID {
			continue
		}
		if p.Limit > 0 && p.Purchased >= p.Limit {
			return &WalletError{409, "PLAN_LIMIT"}
		}
		if p.Snapshot != snapshot {
			break
		}
		cost, err := strconv.ParseInt(p.Cost, 10, 64)
		if err != nil {
			return invalidOffer
		}
		if cost > 0 && account.Balance < cost {
			return &WalletError{409, "BALANCE_LOW"}
		}
		return account.pay(ctx, "/api/subscription/balance/pay", map[string]int{"plan_id": planID}, nil)
	}
	return &WalletError{409, "PLAN_CHANGED"}
}

// dashboardRead may renew a session and repeat a read. Never put a write inside it.
func (a walletAccount) pay(ctx context.Context, path string, body, data any) error {
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.BaseURL+path, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	sessionMu.Lock()
	defer sessionMu.Unlock()
	current, ok, err := Load()
	if err != nil || !ok || !sameLogin(current, a.Session) {
		return &WalletError{409, "ACCOUNT_CHANGED"}
	}
	req.Header.Set("Content-Type", "application/json")
	setPanelAuthHeaders(req, current.UserID, current.AccessToken, current.Cookie)
	res, err := newHTTPClient(20 * time.Second).Do(req)
	if err != nil {
		return &WalletError{502, "PAYMENT_UNKNOWN"}
	}
	defer res.Body.Close()
	err = paymentResponse(res, data)
	if err == nil {
		forgetSiteCache()
	}
	return err
}

// Only an explicit rejection is safe to treat as a failed payment. Never forward
// platform error text, which may include user input, to the desktop.
func paymentResponse(res *http.Response, data any) error {
	switch res.StatusCode {
	case http.StatusUnauthorized:
		return ErrAuthRequired
	case http.StatusTooManyRequests:
		return &WalletError{429, "PAYMENT_BUSY"}
	}
	unknown := &WalletError{502, "PAYMENT_UNKNOWN"}
	var reply struct {
		Success *bool           `json:"success"`
		Key     string          `json:"message_key"`
		Data    json.RawMessage `json:"data"`
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	if err != nil || len(body) >= 64<<10 || res.StatusCode >= 500 || json.Unmarshal(body, &reply) != nil || reply.Success == nil {
		return unknown
	}
	if !*reply.Success {
		switch reply.Key {
		case "Insufficient balance":
			return &WalletError{409, "BALANCE_LOW"}
		case "Purchase limit for this plan has been reached":
			return &WalletError{409, "PLAN_LIMIT"}
		case "Subscription plan is not enabled", "This plan does not allow balance redemption":
			return &WalletError{409, "PLAN_CHANGED"}
		case "Payment, redemption, subscription, and invitation reward features are disabled. The administrator must confirm compliance terms before enabling them.":
			return &WalletError{409, "PAYMENT_DISABLED"}
		default:
			return &WalletError{409, "PAYMENT_REJECTED"}
		}
	}
	if res.StatusCode/100 != 2 || (data != nil && json.Unmarshal(reply.Data, data) != nil) {
		return unknown
	}
	return nil
}
