package btauth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFetchRegisterConfig(t *testing.T) {
	freshTestHome(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/status" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": true,
			"data": map[string]any{
				"system_name":               "BitTunnel",
				"register_enabled":          true,
				"password_register_enabled": true,
				"email_verification":        true,
				"turnstile_check":           false,
			},
		})
	}))
	defer srv.Close()
	t.Setenv("BITTUNNEL_API_BASE", srv.URL)

	cfg, err := FetchRegisterConfig(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.RegisterEnabled || !cfg.PasswordRegisterEnabled || !cfg.EmailVerification || cfg.TurnstileCheck || cfg.BaseURL != srv.URL {
		t.Fatalf("unexpected register config: %+v", cfg)
	}
}

func TestSendVerificationCodeAndRegister(t *testing.T) {
	freshTestHome(t)
	var gotEmail, gotLang string
	var gotPayload map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/verification":
			gotEmail = r.URL.Query().Get("email")
			gotLang = r.Header.Get("Accept-Language")
			if gotEmail == "taken@example.com" {
				_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "message": "邮箱已被使用"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "message": ""})
		case r.Method == http.MethodPost && r.URL.Path == "/api/user/register":
			_ = json.NewDecoder(r.Body).Decode(&gotPayload)
			if gotPayload["username"] == "dup" {
				_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "message": "用户名已存在"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "message": ""})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	t.Setenv("BITTUNNEL_API_BASE", srv.URL)

	if err := SendVerificationCode(context.Background(), "bad-email", "zh-CN"); err == nil {
		t.Fatal("expected invalid email error")
	}
	if err := SendVerificationCode(context.Background(), "taken@example.com", "zh-CN"); err == nil || !strings.Contains(err.Error(), "邮箱已被使用") {
		t.Fatalf("expected server rejection, got %v", err)
	}
	if err := SendVerificationCode(context.Background(), "newuser@example.com", "zh-CN"); err != nil {
		t.Fatal(err)
	}
	if gotEmail != "newuser@example.com" || gotLang != "zh-CN" {
		t.Fatalf("unexpected verification request: email=%q lang=%q", gotEmail, gotLang)
	}

	if err := Register(context.Background(), RegisterInput{Username: "u", Password: "short"}, "zh-CN"); err == nil {
		t.Fatal("expected short password error")
	}
	if err := Register(context.Background(), RegisterInput{Username: "dup", Password: "password123"}, "zh-CN"); err == nil || !strings.Contains(err.Error(), "用户名已存在") {
		t.Fatalf("expected duplicate error, got %v", err)
	}
	if err := Register(context.Background(), RegisterInput{
		Username:         "newuser",
		Password:         "password123",
		Email:            "newuser@example.com",
		VerificationCode: "123456",
		AffCode:          "INVITE1",
	}, "zh-CN"); err != nil {
		t.Fatal(err)
	}
	if gotPayload["username"] != "newuser" || gotPayload["email"] != "newuser@example.com" || gotPayload["verification_code"] != "123456" || gotPayload["aff_code"] != "INVITE1" {
		t.Fatalf("unexpected register payload: %+v", gotPayload)
	}
}
