package btauth

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Overview holds the aggregated wallet, active plans, and usage breakdown for
// the BitTunnel Home dashboard.
type Overview struct {
	Preference string       `json:"billing_preference,omitempty"`
	PlansStale bool         `json:"plans_stale,omitempty"`
	Account    AccountInfo  `json:"account"`
	Site       SiteInfo     `json:"site"`
	Wallet     WalletInfo   `json:"wallet"`
	Plans      []PlanCard   `json:"plans"`
	Usage      UsageSummary `json:"usage"`
}

type AccountInfo struct {
	UserID      int    `json:"userID"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName,omitempty"`
	Email       string `json:"email,omitempty"`
	Group       string `json:"group,omitempty"`
	BaseURL     string `json:"baseURL"`
}

type SiteInfo struct {
	Display           *QuotaDisplay `json:"quota_display,omitempty"`
	SystemName        string        `json:"systemName,omitempty"`
	QuotaPerUnit      float64       `json:"quotaPerUnit"`
	DisplayInCurrency bool          `json:"displayInCurrency"`
	USDExchangeRate   float64       `json:"usdExchangeRate"`
}

type WalletInfo struct {
	QuotaRaw      string  `json:"quota_raw"`
	BalanceUSD    float64 `json:"balanceUSD"`
	UsedUSD       float64 `json:"usedUSD"`
	AffBalanceUSD float64 `json:"affBalanceUSD"`
	RawQuota      int64   `json:"rawQuota"`
	RawUsedQuota  int64   `json:"rawUsedQuota"`
	RequestCount  int64   `json:"requestCount"`
}

type PlanCard struct {
	ID             int     `json:"id"`
	Name           string  `json:"name"`
	Status         string  `json:"status"` // "active" | "expired" | "exhausted" | "pending"
	TotalUSD       float64 `json:"totalUSD"`
	UsedUSD        float64 `json:"usedUSD"`
	RemainingUSD   float64 `json:"remainingUSD"`
	PercentLeft    float64 `json:"percentLeft"`
	Unlimited      bool    `json:"unlimited,omitempty"`
	WindowLabel    string  `json:"windowLabel,omitempty"`
	WindowTotalUSD float64 `json:"windowTotalUSD,omitempty"`
	WindowUsedUSD  float64 `json:"windowUsedUSD,omitempty"`
	ResetAt        int64   `json:"resetAt,omitempty"`
	ExpiresAt      int64   `json:"expiresAt,omitempty"`
}

type UsageSummary struct {
	Period      string        `json:"period"` // "today" | "7d" | "30d"
	TotalUSD    float64       `json:"totalUSD"`
	TotalTokens int64         `json:"totalTokens"`
	TotalCalls  int64         `json:"totalCalls"`
	RPM         int64         `json:"rpm,omitempty"`
	TPM         int64         `json:"tpm,omitempty"`
	Series      []TrendBucket `json:"series"`
	Models      []ModelStat   `json:"models"`
}

type TrendBucket struct {
	Label     string  `json:"label"`
	Timestamp int64   `json:"timestamp"`
	CostUSD   float64 `json:"costUSD"`
	Tokens    int64   `json:"tokens"`
	Calls     int64   `json:"calls"`
}

type ModelStat struct {
	Model   string  `json:"model"`
	Calls   int64   `json:"calls"`
	Tokens  int64   `json:"tokens"`
	CostUSD float64 `json:"costUSD"`
	Share   float64 `json:"share"` // 0..100
}

// LogsQuery filters paginated New API consumption logs (/api/log/self).
type LogsQuery struct {
	Period string
	Model  string
	Page   int
	Size   int
}

// LogsPage is one page of detailed request records returned to the Home page.
type LogsPage struct {
	Items    []LogItem `json:"items"`
	Total    int64     `json:"total"`
	Page     int       `json:"page"`
	PageSize int       `json:"pageSize"`
}

type LogItem struct {
	ID               int64   `json:"id"`
	CreatedAt        int64   `json:"createdAt"`
	Model            string  `json:"model"`
	TokenName        string  `json:"tokenName,omitempty"`
	Stream           bool    `json:"stream"`
	PromptTokens     int64   `json:"promptTokens"`
	CompletionTokens int64   `json:"completionTokens"`
	CacheTokens      int64   `json:"cacheTokens,omitempty"`
	CacheWriteTokens int64   `json:"cacheWriteTokens,omitempty"`
	TotalTokens      int64   `json:"totalTokens"`
	QuotaRaw         int64   `json:"quotaRaw"`
	CostUSD          float64 `json:"costUSD"`
	UseTimeSec       int64   `json:"useTimeSec"`
	FirstTokenMs     int64   `json:"firstTokenMs,omitempty"`
	BillingSource    string  `json:"billingSource"` // "plan" | "wallet"
	Group            string  `json:"group,omitempty"`
	ModelRatio       float64 `json:"modelRatio,omitempty"`
	CompletionRatio  float64 `json:"completionRatio,omitempty"`
	GroupRatio       float64 `json:"groupRatio,omitempty"`
	IP               string  `json:"ip,omitempty"`
}

const defaultQuotaPerUnit = 500000.0

var siteMemo struct {
	mu    sync.Mutex
	base  string
	info  SiteInfo
	until time.Time
}

func forgetSiteCache() {
	siteMemo.mu.Lock()
	siteMemo.until = time.Time{}
	siteMemo.mu.Unlock()
}

func fetchSiteInfo(ctx context.Context, client *http.Client, base string) SiteInfo {
	siteMemo.mu.Lock()
	if siteMemo.base == base && time.Now().Before(siteMemo.until) && siteMemo.info.QuotaPerUnit > 0 {
		cached := siteMemo.info
		siteMemo.mu.Unlock()
		return cached
	}
	siteMemo.mu.Unlock()

	info := SiteInfo{
		QuotaPerUnit:      defaultQuotaPerUnit,
		DisplayInCurrency: true,
		USDExchangeRate:   7.2,
	}
	env, code, err := doPanelJSON(ctx, client, http.MethodGet, base+"/api/status", 0, "", "", nil)
	if err == nil && code < 400 && env.Success && len(env.Data) > 0 {
		var raw struct {
			SystemName        string  `json:"system_name"`
			QuotaPerUnit      float64 `json:"quota_per_unit"`
			DisplayInCurrency *bool   `json:"display_in_currency"`
			Price             float64 `json:"price"`
			USDExchangeRate   float64 `json:"usd_exchange_rate"`
		}
		if json.Unmarshal(env.Data, &raw) == nil {
			var display QuotaDisplay
			if json.Unmarshal(env.Data, &display) == nil && raw.QuotaPerUnit > 0 && display.Type != "" {
				info.Display = &display
			}
			info.SystemName = strings.TrimSpace(raw.SystemName)
			if raw.QuotaPerUnit > 0 {
				info.QuotaPerUnit = raw.QuotaPerUnit
			}
			if raw.DisplayInCurrency != nil {
				info.DisplayInCurrency = *raw.DisplayInCurrency
			}
			if raw.USDExchangeRate > 0 {
				info.USDExchangeRate = raw.USDExchangeRate
			} else if raw.Price > 0 {
				info.USDExchangeRate = raw.Price
			}
		}
	}

	siteMemo.mu.Lock()
	siteMemo.base = base
	siteMemo.info = info
	siteMemo.until = time.Now().Add(10 * time.Minute)
	siteMemo.mu.Unlock()
	return info
}

func quotaToUSD(raw float64, unit float64) float64 {
	if unit <= 0 {
		unit = defaultQuotaPerUnit
	}
	v := raw / unit
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*1e6) / 1e6
}

type userSelfData struct {
	ID           int    `json:"id"`
	Username     string `json:"username"`
	DisplayName  string `json:"display_name"`
	Email        string `json:"email"`
	Group        string `json:"group"`
	Quota        int64  `json:"quota"`
	UsedQuota    int64  `json:"used_quota"`
	RequestCount int64  `json:"request_count"`
	AffQuota     int64  `json:"aff_quota"`
}

func fetchUserSelfRaw(ctx context.Context, client *http.Client, base string, userID int, accessToken, cookieHeader string) (userSelfData, error) {
	env, code, err := doPanelJSON(ctx, client, http.MethodGet, base+"/api/user/self", userID, accessToken, cookieHeader, nil)
	if err != nil {
		return userSelfData{}, err
	}
	if code == http.StatusUnauthorized {
		msg := strings.TrimSpace(env.Message)
		if msg == "" {
			msg = "登录凭证已失效，请重新登录"
		}
		return userSelfData{}, fmt.Errorf("%w: %s", ErrAuthRequired, msg)
	}
	if !env.Success || code >= 400 {
		return userSelfData{}, fmt.Errorf("获取账户信息失败: %s", strings.TrimSpace(env.Message))
	}
	var out userSelfData
	if err := json.Unmarshal(env.Data, &out); err != nil {
		return userSelfData{}, err
	}
	return out, nil
}

func periodBounds(period string, now time.Time) (norm string, startUnix, endUnix int64, days int) {
	local := now.In(time.Local)
	endUnix = local.Unix()
	todayStart := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.Local)
	switch strings.ToLower(strings.TrimSpace(period)) {
	case "today", "1d":
		return "today", todayStart.Unix(), endUnix, 1
	case "30d":
		return "30d", todayStart.AddDate(0, 0, -29).Unix(), endUnix, 30
	default:
		return "7d", todayStart.AddDate(0, 0, -6).Unix(), endUnix, 7
	}
}

// FetchOverview concurrently gathers wallet balance, active subscription plans,
// and usage statistics from New API for the Home page.
func FetchOverview(ctx context.Context, period string) (Overview, error) {
	return dashboardRead(ctx, func(sess Session) (Overview, error) { return readOverview(ctx, sess, period) })
}

func readOverview(ctx context.Context, sess Session, period string) (Overview, error) {

	base := sess.BaseURL
	client := newHTTPClient(15 * time.Second)
	site := fetchSiteInfo(ctx, client, base)
	normPeriod, startTS, endTS, days := periodBounds(period, time.Now())

	var (
		wg         sync.WaitGroup
		selfData   userSelfData
		selfErr    error
		plans      []PlanCard
		preference string
		stale      bool
		dataRows   []newAPIDataRow
		statData   newAPILogStat
	)

	wg.Add(4)
	go func() {
		defer wg.Done()
		selfData, selfErr = fetchUserSelfRaw(ctx, client, base, sess.UserID, sess.AccessToken, sess.Cookie)
	}()
	go func() {
		defer wg.Done()
		plans, preference, stale = fetchPlans(ctx, client, base, sess.UserID, sess.AccessToken, sess.Cookie, site.QuotaPerUnit)
	}()
	go func() {
		defer wg.Done()
		q := url.Values{}
		q.Set("start_timestamp", strconv.FormatInt(startTS, 10))
		q.Set("end_timestamp", strconv.FormatInt(endTS, 10))
		env, code, derr := doPanelJSON(ctx, client, http.MethodGet, base+"/api/data/self?"+q.Encode(), sess.UserID, sess.AccessToken, sess.Cookie, nil)
		if derr == nil && code < 400 && env.Success {
			dataRows = decodeDataRows(env.Data)
		}
	}()
	go func() {
		defer wg.Done()
		q := url.Values{}
		q.Set("type", "2")
		q.Set("start_timestamp", strconv.FormatInt(startTS, 10))
		q.Set("end_timestamp", strconv.FormatInt(endTS, 10))
		env, code, serr := doPanelJSON(ctx, client, http.MethodGet, base+"/api/log/self/stat?"+q.Encode(), sess.UserID, sess.AccessToken, sess.Cookie, nil)
		if serr == nil && code < 400 && env.Success {
			_ = json.Unmarshal(env.Data, &statData)
		}
	}()
	wg.Wait()

	if selfErr != nil {
		return Overview{}, selfErr
	}

	acct := AccountInfo{
		UserID:      cmp.Or(selfData.ID, sess.UserID),
		Username:    cmp.Or(strings.TrimSpace(selfData.Username), sess.Username),
		DisplayName: cmp.Or(strings.TrimSpace(selfData.DisplayName), sess.DisplayName),
		Email:       cmp.Or(strings.TrimSpace(selfData.Email), sess.Email),
		Group:       cmp.Or(strings.TrimSpace(selfData.Group), sess.Group),
		BaseURL:     base,
	}

	wallet := WalletInfo{
		QuotaRaw:      strconv.FormatInt(selfData.Quota, 10),
		BalanceUSD:    quotaToUSD(float64(selfData.Quota), site.QuotaPerUnit),
		UsedUSD:       quotaToUSD(float64(selfData.UsedQuota), site.QuotaPerUnit),
		AffBalanceUSD: quotaToUSD(float64(selfData.AffQuota), site.QuotaPerUnit),
		RawQuota:      selfData.Quota,
		RawUsedQuota:  selfData.UsedQuota,
		RequestCount:  selfData.RequestCount,
	}

	usage := buildUsageSummary(normPeriod, startTS, days, dataRows, statData, site.QuotaPerUnit)

	return Overview{
		Account:    acct,
		Preference: preference,
		PlansStale: stale,
		Site:       site,
		Wallet:     wallet,
		Plans:      plans,
		Usage:      usage,
	}, nil
}

// fetchPlans queries New API's /api/subscription/self endpoint and normalizes
// active user subscription plans. Servers without subscriptions return an empty slice.
func fetchPlans(ctx context.Context, client *http.Client, base string, userID int, accessToken, cookieHeader string, unit float64) ([]PlanCard, string, bool) {
	env, code, err := doPanelJSON(ctx, client, http.MethodGet, base+"/api/subscription/self", userID, accessToken, cookieHeader, nil)
	if err != nil || code >= 400 || !env.Success || len(env.Data) == 0 || string(env.Data) == "null" {
		return []PlanCard{}, "", true
	}

	var settings struct {
		Preference string `json:"billing_preference"`
	}
	_ = json.Unmarshal(env.Data, &settings)
	rawItems := extractObjectSlice(env.Data, "subscriptions", "items", "plans", "data")
	now := time.Now().Unix()
	out := make([]PlanCard, 0, len(rawItems))
	for _, m := range rawItems {
		card, ok := parsePlanMap(m, unit, now)
		if ok {
			out = append(out, card)
		}
	}
	slices.SortStableFunc(out, func(a, b PlanCard) int {
		if (a.Status == "active") != (b.Status == "active") {
			if a.Status == "active" {
				return -1
			}
			return 1
		}
		return cmp.Compare(b.ID, a.ID)
	})
	return out, settings.Preference, false
}

func extractObjectSlice(raw json.RawMessage, keys ...string) []map[string]any {
	var arr []map[string]any
	if json.Unmarshal(raw, &arr) == nil {
		return arr
	}
	var wrapper map[string]json.RawMessage
	if json.Unmarshal(raw, &wrapper) != nil {
		return nil
	}
	for _, k := range keys {
		if sub, ok := wrapper[k]; ok {
			if json.Unmarshal(sub, &arr) == nil {
				return arr
			}
		}
	}
	// Single subscription object fallback (e.g. data: {"subscription": {...}})
	if sub, ok := wrapper["subscription"]; ok {
		var single map[string]any
		if json.Unmarshal(sub, &single) == nil && len(single) > 0 {
			return []map[string]any{single}
		}
	}
	return nil
}

func parsePlanMap(m map[string]any, unit float64, now int64) (PlanCard, bool) {
	if len(m) == 0 {
		return PlanCard{}, false
	}
	// New API often nests user_subscription and plan metadata, or flattens them.
	subMap := nestedMap(m, "subscription")
	planMeta := nestedMap(m, "plan")
	pickStr := func(keys ...string) string {
		for _, src := range []map[string]any{m, subMap, planMeta} {
			for _, k := range keys {
				if s := asString(src[k]); s != "" {
					return s
				}
			}
		}
		return ""
	}
	pickNum := func(keys ...string) (float64, bool) {
		for _, src := range []map[string]any{m, subMap, planMeta} {
			for _, k := range keys {
				if n, ok := asFloat(src[k]); ok {
					return n, true
				}
			}
		}
		return 0, false
	}

	idF, _ := pickNum("id", "subscription_id")
	name := pickStr("title", "plan_name", "name")
	if name == "" {
		name = "订阅套餐"
	}

	statusRaw := strings.ToLower(pickStr("status"))
	endAtF, _ := pickNum("end_time", "expired_time", "expires_at")
	endAt := int64(endAtF)
	resetAtF, _ := pickNum("next_reset_time", "reset_time", "window_reset_at", "period_end")
	resetAt := int64(resetAtF)

	// Quota amounts in New API subscription records are stored in quota units
	// (500,000 per $1) unless explicitly returned in USD (*_usd).
	var totalUSD, usedUSD float64
	if v, ok := pickNum("total_usd", "amount_total_usd"); ok {
		totalUSD = v
		usedUSD, _ = pickNum("used_usd", "amount_used_usd")
	} else {
		totalRaw, _ := pickNum("amount_total", "total_amount", "quota_limit", "total_quota", "quota")
		usedRaw, hasUsed := pickNum("amount_used", "used_amount", "used_quota")
		if !hasUsed {
			if remRaw, ok := pickNum("remain_quota", "amount_remaining"); ok && totalRaw >= remRaw {
				usedRaw = totalRaw - remRaw
			}
		}
		totalUSD = quotaToUSD(totalRaw, unit)
		usedUSD = quotaToUSD(usedRaw, unit)
	}

	limit, hasLimit := pickNum("amount_total", "total_amount")
	unlimited := (hasLimit && limit == 0) || asBool(m["unlimited"]) || asBool(planMeta["unlimited"]) || asBool(m["unlimited_quota"])
	remUSD := math.Max(0, totalUSD-usedUSD)
	pctLeft := 100.0
	if !unlimited && totalUSD > 0 {
		pctLeft = math.Max(0, math.Min(100, (remUSD/totalUSD)*100))
	}

	status := "active"
	switch {
	case statusRaw == "expired" || statusRaw == "cancelled" || statusRaw == "canceled" || statusRaw == "2" || statusRaw == "3" || (endAt > 0 && endAt <= now):
		status = "expired"
	case statusRaw == "pending" || statusRaw == "0":
		status = "pending"
	case !unlimited && totalUSD > 0 && remUSD <= 0:
		status = "exhausted"
	}

	winLabel := pickStr("quota_reset_period", "reset_period", "period", "cycle")
	var winTotalUSD, winUsedUSD float64
	if wt, ok := pickNum("period_quota_limit", "window_total", "daily_quota"); ok && wt > 0 {
		wu, _ := pickNum("period_used_quota", "window_used", "daily_used_quota")
		winTotalUSD = quotaToUSD(wt, unit)
		winUsedUSD = quotaToUSD(wu, unit)
	}

	return PlanCard{
		ID:             int(idF),
		Name:           name,
		Status:         status,
		TotalUSD:       totalUSD,
		UsedUSD:        usedUSD,
		RemainingUSD:   math.Round(remUSD*1e6) / 1e6,
		PercentLeft:    math.Round(pctLeft*10) / 10,
		Unlimited:      unlimited,
		WindowLabel:    winLabel,
		WindowTotalUSD: winTotalUSD,
		WindowUsedUSD:  winUsedUSD,
		ResetAt:        resetAt,
		ExpiresAt:      endAt,
	}, true
}

type newAPIDataRow struct {
	ModelName string `json:"model_name"`
	Quota     int64  `json:"quota"`
	Count     int64  `json:"count"`
	TokenUsed int64  `json:"token_used"`
	CreatedAt int64  `json:"created_at"`
}

type newAPILogStat struct {
	Quota int64 `json:"quota"`
	RPM   int64 `json:"rpm"`
	TPM   int64 `json:"tpm"`
}

func decodeDataRows(raw json.RawMessage) []newAPIDataRow {
	var rows []newAPIDataRow
	if json.Unmarshal(raw, &rows) == nil {
		return rows
	}
	var wrapped struct {
		Items []newAPIDataRow `json:"items"`
		Data  []newAPIDataRow `json:"data"`
	}
	if json.Unmarshal(raw, &wrapped) == nil {
		if len(wrapped.Items) > 0 {
			return wrapped.Items
		}
		return wrapped.Data
	}
	return nil
}

func buildUsageSummary(period string, startTS int64, days int, rows []newAPIDataRow, stat newAPILogStat, unit float64) UsageSummary {
	type bucketAgg struct {
		ts     int64
		label  string
		quota  int64
		tokens int64
		calls  int64
	}

	startDay := time.Unix(startTS, 0).In(time.Local)
	buckets := make([]bucketAgg, days)
	byDayKey := make(map[string]int, days)
	for i := 0; i < days; i++ {
		d := startDay.AddDate(0, 0, i)
		key := d.Format("2006-01-02")
		byDayKey[key] = i
		buckets[i] = bucketAgg{
			ts:    d.Unix(),
			label: d.Format("01-02"),
		}
	}

	type modelAgg struct {
		calls  int64
		tokens int64
		quota  int64
	}
	byModel := map[string]*modelAgg{}
	var totalQuota, totalTokens, totalCalls int64

	for _, r := range rows {
		totalQuota += r.Quota
		totalTokens += r.TokenUsed
		totalCalls += r.Count

		if r.CreatedAt > 0 {
			dayKey := time.Unix(r.CreatedAt, 0).In(time.Local).Format("2006-01-02")
			if idx, ok := byDayKey[dayKey]; ok {
				buckets[idx].quota += r.Quota
				buckets[idx].tokens += r.TokenUsed
				buckets[idx].calls += r.Count
			}
		}

		mName := strings.TrimSpace(r.ModelName)
		if mName == "" {
			mName = "unknown"
		}
		ma := byModel[mName]
		if ma == nil {
			ma = &modelAgg{}
			byModel[mName] = ma
		}
		ma.calls += r.Count
		ma.tokens += r.TokenUsed
		ma.quota += r.Quota
	}

	if stat.Quota > totalQuota {
		totalQuota = stat.Quota
	}

	series := make([]TrendBucket, len(buckets))
	for i, b := range buckets {
		series[i] = TrendBucket{
			Label:     b.label,
			Timestamp: b.ts,
			CostUSD:   quotaToUSD(float64(b.quota), unit),
			Tokens:    b.tokens,
			Calls:     b.calls,
		}
	}

	models := make([]ModelStat, 0, len(byModel))
	for name, ma := range byModel {
		share := 0.0
		if totalQuota > 0 {
			share = math.Round((float64(ma.quota)/float64(totalQuota))*1000) / 10
		} else if totalTokens > 0 {
			share = math.Round((float64(ma.tokens)/float64(totalTokens))*1000) / 10
		}
		models = append(models, ModelStat{
			Model:   name,
			Calls:   ma.calls,
			Tokens:  ma.tokens,
			CostUSD: quotaToUSD(float64(ma.quota), unit),
			Share:   share,
		})
	}
	slices.SortFunc(models, func(a, b ModelStat) int {
		if c := cmp.Compare(b.CostUSD, a.CostUSD); c != 0 {
			return c
		}
		if c := cmp.Compare(b.Tokens, a.Tokens); c != 0 {
			return c
		}
		return cmp.Compare(a.Model, b.Model)
	})

	return UsageSummary{
		Period:      period,
		TotalUSD:    quotaToUSD(float64(totalQuota), unit),
		TotalTokens: totalTokens,
		TotalCalls:  totalCalls,
		RPM:         stat.RPM,
		TPM:         stat.TPM,
		Series:      series,
		Models:      models,
	}
}

type rawNewAPILog struct {
	ID               int64  `json:"id"`
	CreatedAt        int64  `json:"created_at"`
	Type             int    `json:"type"`
	ModelName        string `json:"model_name"`
	TokenName        string `json:"token_name"`
	Quota            int64  `json:"quota"`
	PromptTokens     int64  `json:"prompt_tokens"`
	CompletionTokens int64  `json:"completion_tokens"`
	UseTime          int64  `json:"use_time"`
	IsStream         bool   `json:"is_stream"`
	IP               string `json:"ip"`
	Other            string `json:"other"`
}

// FetchLogs fetches paginated request logs from New API (/api/log/self) and
// parses each record's `other` billing metadata JSON.
func FetchLogs(ctx context.Context, q LogsQuery) (LogsPage, error) {
	return dashboardRead(ctx, func(sess Session) (LogsPage, error) { return readLogs(ctx, sess, q) })
}

func readLogs(ctx context.Context, sess Session, q LogsQuery) (LogsPage, error) {

	page := max(1, q.Page)
	size := q.Size
	if size <= 0 || size > 100 {
		size = 20
	}

	base := sess.BaseURL
	client := newHTTPClient(15 * time.Second)
	site := fetchSiteInfo(ctx, client, base)
	_, startTS, endTS, _ := periodBounds(q.Period, time.Now())

	params := url.Values{}
	params.Set("type", "2") // 2 = consumption/API request log in New API
	params.Set("p", strconv.Itoa(page))
	params.Set("page_size", strconv.Itoa(size))
	params.Set("size", strconv.Itoa(size))
	params.Set("start_timestamp", strconv.FormatInt(startTS, 10))
	params.Set("end_timestamp", strconv.FormatInt(endTS, 10))
	if m := strings.TrimSpace(q.Model); m != "" {
		params.Set("model_name", m)
	}

	env, code, err := doPanelJSON(ctx, client, http.MethodGet, base+"/api/log/self?"+params.Encode(), sess.UserID, sess.AccessToken, sess.Cookie, nil)
	if err != nil {
		return LogsPage{}, err
	}
	if code == http.StatusUnauthorized {
		return LogsPage{}, fmt.Errorf("%w: %s", ErrAuthRequired, strings.TrimSpace(env.Message))
	}
	if !env.Success || code >= 400 {
		return LogsPage{}, fmt.Errorf("读取请求日志失败: %s", strings.TrimSpace(env.Message))
	}

	rawItems, total := decodeLogPage(env.Data)
	items := make([]LogItem, 0, len(rawItems))
	for _, r := range rawItems {
		items = append(items, parseLogItem(r, site.QuotaPerUnit))
	}
	return LogsPage{
		Items:    items,
		Total:    total,
		Page:     page,
		PageSize: size,
	}, nil
}

func decodeLogPage(raw json.RawMessage) ([]rawNewAPILog, int64) {
	var arr []rawNewAPILog
	if json.Unmarshal(raw, &arr) == nil {
		return arr, int64(len(arr))
	}
	var paged struct {
		Items []rawNewAPILog `json:"items"`
		Data  []rawNewAPILog `json:"data"`
		Total int64          `json:"total"`
	}
	if json.Unmarshal(raw, &paged) == nil {
		list := paged.Items
		if len(list) == 0 {
			list = paged.Data
		}
		tot := paged.Total
		if tot < int64(len(list)) {
			tot = int64(len(list))
		}
		return list, tot
	}
	return nil, 0
}

func parseLogItem(r rawNewAPILog, unit float64) LogItem {
	item := LogItem{
		ID:               r.ID,
		CreatedAt:        r.CreatedAt,
		Model:            strings.TrimSpace(r.ModelName),
		TokenName:        strings.TrimSpace(r.TokenName),
		Stream:           r.IsStream,
		PromptTokens:     r.PromptTokens,
		CompletionTokens: r.CompletionTokens,
		TotalTokens:      r.PromptTokens + r.CompletionTokens,
		QuotaRaw:         r.Quota,
		CostUSD:          quotaToUSD(float64(r.Quota), unit),
		UseTimeSec:       r.UseTime,
		BillingSource:    "wallet",
		IP:               strings.TrimSpace(r.IP),
	}
	if other := strings.TrimSpace(r.Other); other != "" && strings.HasPrefix(other, "{") {
		var m map[string]any
		if json.Unmarshal([]byte(other), &m) == nil {
			if v, ok := asFloat(m["cache_tokens"]); ok && v > 0 {
				item.CacheTokens = int64(v)
			}
			if v, ok := asFloat(m["cache_creation_tokens"]); ok && v > 0 {
				item.CacheWriteTokens = int64(v)
			}
			if v, ok := asFloat(m["frt"]); ok && v > 0 {
				// New API records frt in milliseconds (or seconds if small float < 50 with decimals, usually ms in New API >= 1).
				item.FirstTokenMs = int64(math.Round(v))
			}
			if v, ok := asFloat(m["model_ratio"]); ok {
				item.ModelRatio = v
			}
			if v, ok := asFloat(m["completion_ratio"]); ok {
				item.CompletionRatio = v
			}
			if v, ok := asFloat(m["group_ratio"]); ok {
				item.GroupRatio = v
			}
			item.Group = asString(m["group"])
			src := strings.ToLower(asString(m["billing_source"]))
			if src == "subscription" || src == "plan" || asBool(m["is_subscription"]) {
				item.BillingSource = "plan"
			} else if subID, ok := asFloat(m["subscription_id"]); ok && subID > 0 {
				item.BillingSource = "plan"
			}
		}
	}
	return item
}

func nestedMap(m map[string]any, key string) map[string]any {
	if m == nil {
		return nil
	}
	sub, _ := m[key].(map[string]any)
	return sub
}

func asString(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case json.Number:
		return x.String()
	}
	return ""
}

func asFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return 0, false
		}
		f, err := strconv.ParseFloat(s, 64)
		return f, err == nil
	}
	return 0, false
}

func asBool(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case float64:
		return x != 0
	case string:
		return strings.EqualFold(strings.TrimSpace(x), "true") || strings.TrimSpace(x) == "1"
	}
	return false
}
