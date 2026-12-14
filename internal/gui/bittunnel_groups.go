package gui

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/btauth"
	"github.com/yetone/magpie/internal/provider"
)

type btGroup struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Note      string   `json:"note,omitempty"`
	Off       []string `json:"off,omitempty"`
	Members   []string `json:"members"`
	Routing   string   `json:"routing"`
	Pick      string   `json:"pick"`
	Disabled  bool     `json:"disabled"`
	AllowPaid bool     `json:"allowPaid"`
}

func btGroupModels() []string {
	refs := []string{}
	for _, entry := range provider.Served() {
		if entry.Group != "" || entry.Provider == nil || provider.MakesOnly(*entry.Provider, entry.Model, entry.Outputs) != "" {
			continue
		}
		switch entry.Provider.ID {
		case btauth.ProviderID, "claude", "codex":
			refs = append(refs, entry.ID)
		}
	}
	return refs
}

func btGroups(rw http.ResponseWriter, req *http.Request) {
	rw.Header().Set("Cache-Control", "no-store")
	action := req.PathValue("action")
	var input btGroup
	if action != "" {
		decoder := json.NewDecoder(http.MaxBytesReader(rw, req.Body, 32768))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&input) != nil {
			http.Error(rw, "Invalid group", 400)
			return
		}
		btProviderMu.Lock()
		defer btProviderMu.Unlock()
	}
	owner := btauth.GroupOwner()
	if owner == "" {
		http.Error(rw, "Authentication required", 401)
		return
	}
	if action == "" {
		state := groupsState()
		available := btGroupModels()
		state.Models = slices.DeleteFunc(state.Models, func(model modelRef) bool { return !slices.Contains(available, model.ID) })
		state.Groups = slices.DeleteFunc(state.Groups, func(group groupJSON) bool { return group.ManagedOwner != owner })
		for index := range state.Groups {
			state.Groups[index].ManagedOwner = ""
		}
		writeJSON(rw, map[string]any{"groups": state.Groups, "models": state.Models, "found": false, "clock": state.Clock})
		return
	}
	groups := provider.Groups()
	if input.ID != "" || action != "save" {
		if !slices.ContainsFunc(groups, func(group provider.Group) bool { return group.ID == input.ID && group.ManagedOwner == owner }) {
			http.Error(rw, "Group not found", 404)
			return
		}
	}
	var err error
	switch action {
	case "save":
		input.Name = strings.TrimSpace(input.Name)
		if input.Name == "" || len(input.Name) > 180 || len(input.Members) < 1 || len(input.Members) > 32 || !slices.Contains([]string{provider.Ordered, provider.Rotate, provider.Fastest, provider.Manual}, input.Routing) {
			http.Error(rw, "Invalid group", 400)
			return
		}
		refs := btGroupModels()
		for index, ref := range input.Members {
			if !slices.Contains(refs, ref) || slices.Contains(input.Members[:index], ref) {
				http.Error(rw, "Unavailable or duplicate model", 400)
				return
			}
		}
		for index, ref := range input.Off {
			if !slices.Contains(input.Members, ref) || slices.Contains(input.Off[:index], ref) {
				http.Error(rw, "Invalid group", 400)
				return
			}
		}
		if input.Routing == provider.Manual {
			if !slices.Contains(input.Members, input.Pick) || slices.Contains(input.Off, input.Pick) {
				http.Error(rw, "Choose a model", 400)
				return
			}
		} else {
			input.Pick = ""
		}
		if input.ID == "" {
			var nonce [10]byte
			rand.Read(nonce[:])
			input.ID = "bt-" + hex.EncodeToString(nonce[:])
		}
		group := provider.Group{ID: input.ID, Name: input.Name, Note: input.Note, Off: input.Off, Members: input.Members, Routing: input.Routing, Pick: input.Pick, ManagedOwner: owner, NoSink: true}
		group.AllowPaid = group.Uses(btauth.ProviderID)
		if group.AllowPaid && !input.AllowPaid {
			http.Error(rw, "Confirm BitTunnel usage", 403)
			return
		}
		_, err = agent.SaveGroup(group)
	case "toggle":
		err = provider.SwitchGroup(input.ID, !input.Disabled)
	case "delete":
		err = provider.DeleteGroup(input.ID)
	default:
		http.NotFound(rw, req)
		return
	}
	if err != nil {
		fail(rw, err)
		return
	}
	agent.SyncCatalogSoon()
	writeJSON(rw, map[string]string{"id": input.ID})
}
