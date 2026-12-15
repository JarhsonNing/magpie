package gui

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/btauth"
)

func walletRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/bittunnel/subscription/plans", func(w http.ResponseWriter, r *http.Request) {
		catalog, err := btauth.ListSubscriptionPlans(r.Context())
		walletResult(w, catalog, err)
	})
	mux.HandleFunc("POST /api/bittunnel/wallet/redeem", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			UserID int    `json:"user_id"`
			Key    string `json:"key"`
		}
		if !walletInput(w, r, &in) {
			return
		}
		amount, err := btauth.RedeemBalance(r.Context(), in.UserID, in.Key)
		walletResult(w, map[string]string{"amount_raw": amount}, err)
	})
	mux.HandleFunc("POST /api/bittunnel/subscription/purchase", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			UserID   int    `json:"user_id"`
			PlanID   int    `json:"plan_id"`
			Snapshot string `json:"snapshot"`
		}
		if !walletInput(w, r, &in) {
			return
		}
		err := btauth.PurchaseSubscription(r.Context(), in.UserID, in.PlanID, in.Snapshot)
		if err == nil {
			btauth.RefreshModelsAsync()
			agent.SyncCatalogSoon()
		}
		walletResult(w, nil, err)
	})
}

func walletInput(w http.ResponseWriter, r *http.Request, input any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10))
	decoder.DisallowUnknownFields()
	if decoder.Decode(input) != nil || decoder.Decode(new(any)) != io.EOF {
		walletResult(w, nil, &btauth.WalletError{Status: 400, Code: "PAYMENT_REJECTED"})
		return false
	}
	return true
}

func walletResult(w http.ResponseWriter, value any, err error) {
	w.Header().Set("Cache-Control", "no-store")
	if err != nil {
		var problem *btauth.WalletError
		if errors.Is(err, btauth.ErrAuthRequired) {
			problem = &btauth.WalletError{Status: 401, Code: "AUTH_REQUIRED"}
		} else if !errors.As(err, &problem) {
			problem = &btauth.WalletError{Status: 502, Code: "SITE_UNAVAILABLE"}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(problem.Status)
		_ = json.NewEncoder(w).Encode(map[string]string{"code": problem.Code})
		return
	}
	if value == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, value)
}
