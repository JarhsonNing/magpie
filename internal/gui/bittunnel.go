package gui

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"path"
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
		route := path.Clean(r.URL.Path)
		if !strings.HasPrefix(route, "/api/") || btPublicAPIRoute(route) || !btauth.Required() {
			next.ServeHTTP(rw, r)
			return
		}
		if btauth.GateOpen() {
			if btManagedRoute(route) {
				http.Error(rw, "BitTunnel manages this service", http.StatusForbidden)
				return
			}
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

func dashboardFailure(rw http.ResponseWriter, err error) {
	if errors.Is(err, btauth.ErrAuthRequired) {
		http.Error(rw, "Authentication required", http.StatusUnauthorized)
		return
	}
	fail(rw, err)
}

func bittunnelRoutes(mux *http.ServeMux, desktop bool) {
	if desktop {
		walletRoutes(mux)
	}
	if desktop && canRemember {
		mux.HandleFunc("GET /api/bittunnel/remember", func(rw http.ResponseWriter, r *http.Request) {
			rw.Header().Set("Cache-Control", "no-store")
			username, _ := savedLogin()
			writeJSON(rw, map[string]string{"username": username})
		})
		mux.HandleFunc("POST /api/bittunnel/forget", func(rw http.ResponseWriter, r *http.Request) {
			btProviderMu.Lock()
			defer btProviderMu.Unlock()
			if err := rememberLogin("", ""); err != nil {
				fail(rw, err)
				return
			}
			rw.WriteHeader(http.StatusNoContent)
		})
	}
	btModelRoutes(mux)
	embeddedPage := func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Cache-Control", "no-store")
		rw.Header().Set("Content-Security-Policy", "frame-ancestors 'self'")
		if !btauth.GateOpen() {
			http.Error(rw, btauth.ErrAuthRequired.Error(), http.StatusUnauthorized)
			return
		}
		page, err := fs.ReadFile(staticFS(), "index.html")
		if err != nil {
			http.NotFound(rw, r)
			return
		}
		rw.Header().Set("Content-Type", "text/html; charset=utf-8")
		rw.Write(versionedPage(page))
	}
	mux.HandleFunc("GET /agents.html", embeddedPage)
	mux.HandleFunc("GET /usage.html", embeddedPage)
	mux.HandleFunc("GET /groups.html", embeddedPage)

	mux.HandleFunc("GET /api/bittunnel/auth", func(rw http.ResponseWriter, r *http.Request) {
		writeJSON(rw, btauth.CurrentState())
	})

	mux.HandleFunc("GET /api/bittunnel/register/config", func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Cache-Control", "no-store")
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		cfg, err := btauth.FetchRegisterConfig(ctx)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, cfg)
	})

	mux.HandleFunc("POST /api/bittunnel/register/code", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Email string `json:"email"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		defer cancel()
		if err := btauth.SendVerificationCode(ctx, in.Email, r.Header.Get("Accept-Language")); err != nil {
			fail(rw, err)
			return
		}
		rw.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("POST /api/bittunnel/register", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Username         string `json:"username"`
			Password         string `json:"password"`
			Email            string `json:"email"`
			VerificationCode string `json:"verificationCode"`
			AffCode          string `json:"affCode"`
			Remember         bool   `json:"remember"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
		defer cancel()
		btProviderMu.Lock()
		defer btProviderMu.Unlock()
		in.Username = strings.TrimSpace(in.Username)
		if err := btauth.Register(ctx, btauth.RegisterInput{
			Username:         in.Username,
			Password:         in.Password,
			Email:            in.Email,
			VerificationCode: in.VerificationCode,
			AffCode:          in.AffCode,
		}, r.Header.Get("Accept-Language")); err != nil {
			fail(rw, err)
			return
		}
		if _, err := btauth.SignIn(ctx, in.Username, in.Password); err != nil {
			type registerFallback struct {
				btauth.State
				Registered  bool   `json:"registered"`
				SignInError string `json:"signInError,omitempty"`
			}
			writeJSON(rw, registerFallback{
				State:       btauth.CurrentState(),
				Registered:  true,
				SignInError: err.Error(),
			})
			return
		}
		if desktop && canRemember && in.Remember {
			if err := rememberLogin(in.Username, in.Password); err != nil {
				state := btauth.CurrentState()
				state.FileError = "无法更新本机保存的密码"
				writeJSON(rw, state)
				return
			}
		}
		btauth.RefreshModelsAsync()
		agent.SyncCatalogSoon()
		writeJSON(rw, btauth.CurrentState())
	})

	mux.HandleFunc("POST /api/bittunnel/login", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Username string `json:"username"`
			Password string `json:"password"`
			Remember bool   `json:"remember"`
			UseSaved bool   `json:"useSaved"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		btProviderMu.Lock()
		defer btProviderMu.Unlock()
		in.Username = strings.TrimSpace(in.Username)
		if desktop && canRemember && in.Remember && in.UseSaved && in.Password == "" {
			username, password := savedLogin()
			if username == in.Username {
				in.Password = password
			}
		}
		if _, err := btauth.SignIn(ctx, in.Username, in.Password); err != nil {
			fail(rw, err)
			return
		}
		if desktop && canRemember {
			if !in.Remember {
				in.Password = ""
			}
			if err := rememberLogin(in.Username, in.Password); err != nil {
				state := btauth.CurrentState()
				state.FileError = "无法更新本机保存的密码"
				writeJSON(rw, state)
				return
			}
		}
		btauth.RefreshModelsAsync()
		agent.SyncCatalogSoon()
		writeJSON(rw, btauth.CurrentState())
	})

	mux.HandleFunc("POST /api/bittunnel/logout", func(rw http.ResponseWriter, r *http.Request) {
		btProviderMu.Lock()
		defer btProviderMu.Unlock()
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
			dashboardFailure(rw, err)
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
			dashboardFailure(rw, err)
			return
		}
		writeJSON(rw, out)
	})
}
