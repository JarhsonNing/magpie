package btauth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

// RegisterConfig describes the registration capabilities advertised by
// New API's public /api/status endpoint.
type RegisterConfig struct {
	BaseURL                 string `json:"baseURL"`
	SystemName              string `json:"systemName,omitempty"`
	RegisterEnabled         bool   `json:"registerEnabled"`
	PasswordRegisterEnabled bool   `json:"passwordRegisterEnabled"`
	EmailVerification       bool   `json:"emailVerification"`
	TurnstileCheck          bool   `json:"turnstileCheck"`
}

// RegisterInput carries the user-supplied fields for POST /api/user/register.
type RegisterInput struct {
	Username         string `json:"username"`
	Password         string `json:"password"`
	Email            string `json:"email,omitempty"`
	VerificationCode string `json:"verificationCode,omitempty"`
	AffCode          string `json:"affCode,omitempty"`
}

// FetchRegisterConfig reads New API's /api/status to determine whether
// registration, email verification, and Turnstile are enabled.
func FetchRegisterConfig(ctx context.Context) (RegisterConfig, error) {
	base := BaseURL()
	client := newHTTPClient(12 * time.Second)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/status", nil)
	if err != nil {
		return RegisterConfig{}, err
	}
	req.Header.Set("Accept", "application/json")
	res, err := client.Do(req)
	if err != nil {
		return RegisterConfig{}, fmt.Errorf("无法连接服务 (%s): %w", base, err)
	}
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 2<<20))
	res.Body.Close()

	var env newAPIEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return RegisterConfig{}, fmt.Errorf("读取服务配置失败 (HTTP %d)", res.StatusCode)
	}
	if !env.Success || res.StatusCode >= 400 {
		msg := strings.TrimSpace(env.Message)
		if msg == "" {
			msg = fmt.Sprintf("读取服务配置失败 (HTTP %d)", res.StatusCode)
		}
		return RegisterConfig{}, errors.New(msg)
	}

	var data struct {
		SystemName              string `json:"system_name"`
		RegisterEnabled         *bool  `json:"register_enabled"`
		PasswordRegisterEnabled *bool  `json:"password_register_enabled"`
		EmailVerification       bool   `json:"email_verification"`
		TurnstileCheck          bool   `json:"turnstile_check"`
	}
	if len(env.Data) > 0 && string(env.Data) != "null" {
		if err := json.Unmarshal(env.Data, &data); err != nil {
			return RegisterConfig{}, fmt.Errorf("解析服务配置失败: %w", err)
		}
	}
	regEnabled := data.RegisterEnabled != nil && *data.RegisterEnabled
	pwRegEnabled := regEnabled
	if data.PasswordRegisterEnabled != nil {
		pwRegEnabled = *data.PasswordRegisterEnabled
	}
	return RegisterConfig{
		BaseURL:                 base,
		SystemName:              strings.TrimSpace(data.SystemName),
		RegisterEnabled:         regEnabled,
		PasswordRegisterEnabled: pwRegEnabled,
		EmailVerification:       data.EmailVerification,
		TurnstileCheck:          data.TurnstileCheck,
	}, nil
}

// SendVerificationCode asks New API (/api/verification) to send a registration
// verification code to email.
func SendVerificationCode(ctx context.Context, email, lang string) error {
	email = strings.TrimSpace(email)
	if email == "" || !strings.Contains(email, "@") {
		return errors.New("请输入有效的邮箱地址")
	}
	base := BaseURL()
	client := newHTTPClient(20 * time.Second)
	endpoint := base + "/api/verification?email=" + url.QueryEscape(email)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if lang = strings.TrimSpace(lang); lang != "" {
		req.Header.Set("Accept-Language", lang)
	}

	res, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("无法连接服务 (%s): %w", base, err)
	}
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	res.Body.Close()

	var env newAPIEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return fmt.Errorf("发送验证码失败 (HTTP %d)", res.StatusCode)
	}
	if !env.Success || res.StatusCode >= 400 {
		msg := strings.TrimSpace(env.Message)
		if msg == "" {
			msg = fmt.Sprintf("发送验证码失败 (HTTP %d)", res.StatusCode)
		}
		return errors.New(msg)
	}
	return nil
}

// Register creates a new user account via New API's POST /api/user/register.
// It does not sign the user in; callers typically follow up with SignIn.
func Register(ctx context.Context, in RegisterInput, lang string) error {
	in.Username = strings.TrimSpace(in.Username)
	in.Email = strings.TrimSpace(in.Email)
	in.VerificationCode = strings.TrimSpace(in.VerificationCode)
	in.AffCode = strings.TrimSpace(in.AffCode)

	if in.Username == "" {
		return errors.New("请输入用户名")
	}
	if utf8.RuneCountInString(in.Username) > 20 {
		return errors.New("用户名不能超过 20 个字符")
	}
	if len(in.Password) < 8 || len(in.Password) > 128 {
		return errors.New("密码长度需为 8 至 128 位")
	}

	payload := map[string]string{
		"username": in.Username,
		"password": in.Password,
	}
	if in.Email != "" {
		payload["email"] = in.Email
	}
	if in.VerificationCode != "" {
		payload["verification_code"] = in.VerificationCode
	}
	if in.AffCode != "" {
		payload["aff_code"] = in.AffCode
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	base := BaseURL()
	client := newHTTPClient(25 * time.Second)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/user/register", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if lang = strings.TrimSpace(lang); lang != "" {
		req.Header.Set("Accept-Language", lang)
	}

	res, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("无法连接服务 (%s): %w", base, err)
	}
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 2<<20))
	res.Body.Close()

	var env newAPIEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		if res.StatusCode >= 400 {
			return fmt.Errorf("注册失败 (HTTP %d)", res.StatusCode)
		}
		return errors.New("服务端返回了非预期的响应格式，请确认服务地址是否正确")
	}
	if !env.Success || res.StatusCode >= 400 {
		msg := strings.TrimSpace(env.Message)
		if msg == "" {
			msg = fmt.Sprintf("注册被拒绝 (HTTP %d)", res.StatusCode)
		}
		return errors.New(msg)
	}
	return nil
}
