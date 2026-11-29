package gateway

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/btauth"
)

func TestBitTunnelGatewayGuardBlocksUntilSignedIn(t *testing.T) {
	fresh(t)
	t.Setenv("BITTUNNEL_AUTH_REQUIRED", "1")

	s := New()
	h := s.Handler()

	// Liveness probe still answers while locked.
	hello := httptest.NewRecorder()
	h.ServeHTTP(hello, httptest.NewRequest(http.MethodGet, "/api/hello", nil))
	if hello.Code != http.StatusOK {
		t.Fatalf("GET /api/hello while locked: %d %s", hello.Code, hello.Body)
	}

	// Model list and chat forwarding are blocked with 401 while signed out.
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/v1/models"},
		{http.MethodPost, "/v1/chat/completions"},
		{http.MethodPost, "/v1/messages"},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, strings.NewReader(`{"model":"m","messages":[{"role":"user","content":"hi"}]}`)))
		if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), "BitTunnel") {
			t.Fatalf("%s %s while signed out: got %d %s, want 401 BitTunnel error", tc.method, tc.path, rec.Code, rec.Body)
		}
	}

	// Once signed in, /v1/models is unlocked and answers 200.
	if err := btauth.SaveSession(btauth.Session{
		BaseURL:  "https://model.bittunnel.cc",
		UserID:   1,
		Username: "tester",
		APIKey:   "sk-valid-key",
	}); err != nil {
		t.Fatal(err)
	}
	modelsRec := httptest.NewRecorder()
	h.ServeHTTP(modelsRec, httptest.NewRequest(http.MethodGet, "/v1/models", nil))
	if modelsRec.Code != http.StatusOK {
		t.Fatalf("GET /v1/models after sign-in: %d %s", modelsRec.Code, modelsRec.Body)
	}
}
