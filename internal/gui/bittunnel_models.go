package gui

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/btauth"
	"github.com/yetone/magpie/internal/provider"
)

var btProviderMu sync.Mutex

func btManagedRoute(route string) bool {
	if route == "/api/plugins/agents" {
		return false
	}
	area, _, _ := strings.Cut(strings.TrimPrefix(route, "/api/"), "/")
	switch area {
	case "groups", "group", "provider", "providers", "provider-keys", "keys", "login", "signin", "plugins", "plugin", "import", "importapps", "backup", "autobackup", "davsync", "upstream", "stepfun", "qianfan", "mistral", "qianwen", "opencode":
		return true
	}
	return route == "/api/dev/import" || route == "/api/settings/disabled-models"
}

type btModel struct {
	ID        string `json:"id"`
	Source    string `json:"source"`
	Enabled   bool   `json:"enabled"`
	Context   int    `json:"context"`
	Vision    bool   `json:"vision"`
	Reasoning bool   `json:"reasoning"`
}

func btModelRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/bittunnel/groups", btGroups)
	mux.HandleFunc("POST /api/bittunnel/groups/{action}", btGroups)
	mux.HandleFunc("GET /api/bittunnel/sources", btSources)
	mux.HandleFunc("POST /api/bittunnel/sources", btSources)
	mux.HandleFunc("GET /api/bittunnel/models", btModels)
	mux.HandleFunc("POST /api/bittunnel/models/{action}", btModels)
}

type btSource struct {
	User      string                 `json:"user,omitempty"`
	Plan      string                 `json:"plan,omitempty"`
	Windows   []provider.QuotaWindow `json:"windows,omitempty"`
	ID        string                 `json:"id"`
	Enabled   bool                   `json:"enabled"`
	Available bool                   `json:"available"`
	Models    []string               `json:"models,omitempty"`
}

func btSources(rw http.ResponseWriter, req *http.Request) {
	rw.Header().Set("Cache-Control", "no-store")
	var input struct {
		ID      string `json:"id"`
		Enabled *bool  `json:"enabled"`
	}
	if req.Method == http.MethodPost {
		decoder := json.NewDecoder(http.MaxBytesReader(rw, req.Body, 1024))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&input) != nil || input.Enabled == nil || (input.ID != "codex" && input.ID != "claude") {
			http.Error(rw, "Invalid source", http.StatusBadRequest)
			return
		}
		btProviderMu.Lock()
		defer btProviderMu.Unlock()
	}
	sess, ok, err := btauth.Load()
	if err != nil || !ok {
		http.Error(rw, "Authentication required", http.StatusUnauthorized)
		return
	}
	if input.Enabled != nil {
		if *input.Enabled {
			account, found := provider.LocalSubscription(input.ID)
			if !found {
				http.Error(rw, "No active local subscription", http.StatusConflict)
				return
			}
			if sess.LocalSubscriptions == nil {
				sess.LocalSubscriptions = make(map[string]string)
			}
			sess.LocalSubscriptions[input.ID] = account.Account.User
		} else {
			delete(sess.LocalSubscriptions, input.ID)
		}
		if err := btauth.SaveSubscriptions(sess); err != nil {
			fail(rw, err)
			return
		}
		provider.Changed()
		agent.SyncCatalogSoon()
	}
	var sources []btSource
	ctx, cancel := context.WithTimeout(req.Context(), 12*time.Second)
	defer cancel()
	scan := req.Method == http.MethodGet && req.URL.Query().Get("scan") == "1"
	for _, id := range []string{"codex", "claude"} {
		source := btSource{ID: id, Enabled: sess.LocalSubscriptions[id] != ""}
		if scan && !source.Enabled {
			_, source.Available = provider.LocalSubscription(id)
		} else if source.Enabled {
			if account, err := provider.Find(id); err == nil && account.Account != nil && account.Account.User == sess.LocalSubscriptions[id] {
				source.Available = true
				source.User, source.Plan = account.Account.User, account.Account.Plan
				if req.URL.Query().Get("usage") == "1" {
					source.Windows = provider.LocalSubscriptionUsage(ctx, *account)
				}
				for _, model := range account.Exposed() {
					source.Models = append(source.Models, model.ID)
				}
			}
		}
		sources = append(sources, source)
	}
	writeJSON(rw, sources)
}

func btModels(rw http.ResponseWriter, req *http.Request) {
	rw.Header().Set("Cache-Control", "no-store")
	action := req.PathValue("action")
	var input struct {
		ID      string `json:"id"`
		Enabled *bool  `json:"enabled"`
		Alias   string `json:"alias"`
	}
	if action != "" {
		decoder := json.NewDecoder(http.MaxBytesReader(rw, req.Body, 4096))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&input) != nil {
			http.Error(rw, "Invalid model request", 400)
			return
		}
	}
	if action == "toggle" || action == "map" {
		btProviderMu.Lock()
		defer btProviderMu.Unlock()
	}
	sess, signedIn, err := btauth.Load()
	if err != nil || !signedIn {
		http.Error(rw, "Authentication required", 401)
		return
	}
	service, err := provider.Find(btauth.ProviderID)
	if err != nil || service.Key != sess.APIKey || service.Chat != sess.BaseURL+"/v1" {
		http.Error(rw, "BitTunnel service unavailable", 503)
		return
	}
	ctx, cancel := context.WithTimeout(req.Context(), 25*time.Second)
	defer cancel()
	_, listed := service.Listed()
	if action == "refresh" || action == "" && !listed {
		if _, err := service.Fetch(ctx); err != nil {
			http.Error(rw, "Could not refresh models", 502)
			return
		}
		agent.SyncCatalogSoon()
		action = ""
	}
	if _, listed := service.Listed(); !listed {
		http.Error(rw, "No model list", 409)
		return
	}
	available := service.Available()
	enabled := make(map[string]bool)
	for _, model := range service.ExposedOf(available) {
		enabled[model.ID] = true
	}
	models := make([]btModel, 0, len(available))
	own := provider.OwnModelIDs(service.ID)
	found := false
	for _, model := range available {
		found = found || model.ID == input.ID
		models = append(models, btModel{model.ID, own(model.ID), enabled[model.ID], model.Context, model.Images, len(model.Efforts) > 0})
	}
	if action != "" && !found {
		http.Error(rw, "Unknown model", 400)
		return
	}
	switch action {
	case "":
		writeJSON(rw, models)
		return
	case "test":
		result := service.TestModels(ctx, []string{input.ID})[0]
		writeJSON(rw, map[string]any{"ok": result.OK, "ms": result.Millis})
		return
	case "toggle":
		if input.Enabled == nil {
			http.Error(rw, "Missing selection", 400)
			return
		}
		enabled[input.ID] = *input.Enabled
		service.Models = nil
		for _, model := range models {
			if enabled[model.ID] {
				service.Models = append(service.Models, model.ID)
			}
		}
		service.NoModels = len(service.Models) == 0
		if len(service.Models) == len(models) {
			service.Models = nil
		}
		_, err = agent.Reseat(func() error { return provider.SavePicks(*service) })
	case "map":
		input.Alias = strings.TrimSpace(input.Alias)
		for _, model := range models {
			if model.ID != input.ID && (model.ID == input.Alias || model.Source == input.Alias) {
				http.Error(rw, "Model ID already in use", http.StatusConflict)
				return
			}
		}
		_, err = agent.Reseat(func() error {
			_, _, changeErr := provider.SetModelID(service.ID+"/"+input.ID, input.Alias)
			return changeErr
		})
	default:
		http.NotFound(rw, req)
		return
	}
	if err != nil {
		fail(rw, err)
		return
	}
	agent.SyncCatalogSoon()
	writeJSON(rw, true)
}
