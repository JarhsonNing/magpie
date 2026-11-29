package gui

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/btauth"
)

func btBootState(boot map[string]any) {
	if !btauth.Required() {
		return
	}
	boot["btAuth"] = btauth.CurrentState()
}

func btBootPrelude(boot map[string]any) []byte {
	st, ok := boot["btAuth"].(btauth.State)
	if !ok || !st.Required || st.SignedIn {
		return nil
	}
	return []byte("document.documentElement.dataset.btLocked=\"1\";\n")
}

// wrapBitTunnelAuth enforces mandatory sign-in on /api/* routes when
// btauth.Required() is active, while keeping static assets, boot.js, window
// chrome controls, and /api/bittunnel/* accessible for the login screen.
func wrapBitTunnelAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") || btauth.GateOpen() || btPublicAPIRoute(r.URL.Path) {
			next.ServeHTTP(rw, r)
			return
		}
		rw.Header().Set("Content-Type", "application/json")
		rw.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(rw).Encode(map[string]string{
			"error": "请先登录 BitTunnel 账号后再使用",
			"code":  "bt_auth_required",
		})
	})
}

func btPublicAPIRoute(path string) bool {
	if strings.HasPrefix(path, "/api/bittunnel/") ||
		strings.HasPrefix(path, "/api/window/") ||
		strings.HasPrefix(path, "/api/appearance/") ||
		strings.HasPrefix(path, "/api/fonts") {
		return true
	}
	switch path {
	case "/api/page-away", "/api/omarchy", "/api/quit", "/api/quit/disconnect", "/api/open", "/api/notices":
		return true
	}
	return false
}

func bittunnelRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/bittunnel/auth", func(rw http.ResponseWriter, r *http.Request) {
		writeJSON(rw, btauth.CurrentState())
	})

	mux.HandleFunc("POST /api/bittunnel/login", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Username string `json:"username"`
			Password string `json:"password"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		if _, err := btauth.SignIn(ctx, in.Username, in.Password); err != nil {
			fail(rw, err)
			return
		}
		btauth.RefreshModelsAsync()
		agent.SyncCatalogSoon()
		writeJSON(rw, btauth.CurrentState())
	})

	mux.HandleFunc("POST /api/bittunnel/logout", func(rw http.ResponseWriter, r *http.Request) {
		if err := btauth.SignOut(); err != nil {
			fail(rw, err)
			return
		}
		agent.SyncCatalogSoon()
		writeJSON(rw, btauth.CurrentState())
	})

	mux.HandleFunc("GET /api/bittunnel/overview", func(rw http.ResponseWriter, r *http.Request) {
		period := r.URL.Query().Get("period")
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		ov, err := btauth.FetchOverview(ctx, period)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, ov)
	})

	mux.HandleFunc("GET /api/bittunnel/logs", func(rw http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		page, _ := strconv.Atoi(q.Get("page"))
		size, _ := strconv.Atoi(q.Get("size"))
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		out, err := btauth.FetchLogs(ctx, btauth.LogsQuery{
			Period: q.Get("period"),
			Model:  q.Get("model"),
			Page:   page,
			Size:   size,
		})
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, out)
	})
}
