// Package btauth manages BitTunnel's mandatory New API sign-in, automatic
// "bittunnel" API key provisioning, built-in provider synchronization, and
// dashboard overview/log queries against model.bittunnel.cc.
package btauth

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/edit"
)

const (
	// DefaultBaseURL is the BitTunnel New API service root.
	DefaultBaseURL = "https://model.bittunnel.cc"
	// ProviderID is the stable id of the managed BitTunnel provider in providers.json.
	ProviderID = "bittunnel"
	// ProviderName is the display name of the managed BitTunnel provider.
	ProviderName = "BitTunnel"
	// TokenName is the single API key name reused or created in New API.
	TokenName = "bittunnel"

	authFile    = "bittunnel-auth.json"
	sandboxEnv  = "BITTUNNEL_TEST_SANDBOX"
	requiredEnv = "BITTUNNEL_AUTH_REQUIRED"
	baseURLEnv  = "BITTUNNEL_API_BASE"
)

// ErrAuthRequired is returned when an operation requires a signed-in BitTunnel session.
var ErrAuthRequired = errors.New("请先登录 BitTunnel 账号后再使用")

// Session holds the persisted credentials for the signed-in New API account.
type Session struct {
	BaseURL            string            `json:"baseURL"`
	UserID             int               `json:"userID"`
	Username           string            `json:"username"`
	DisplayName        string            `json:"displayName,omitempty"`
	Email              string            `json:"email,omitempty"`
	Group              string            `json:"group,omitempty"`
	AccessToken        string            `json:"accessToken,omitempty"`
	SessionID          string            `json:"sessionID,omitempty"`
	AccessExpiresAt    int64             `json:"accessExpiresAt,omitempty"`
	RefreshToken       string            `json:"refreshToken,omitempty"`
	Cookie             string            `json:"cookie,omitempty"`
	APIKey             string            `json:"apiKey"`
	TokenID            int               `json:"tokenId,omitempty"`
	SignedInAt         time.Time         `json:"signedInAt"`
	LocalSubscriptions map[string]string `json:"localSubscriptions,omitempty"`
}

// State describes the current authentication status exposed to the UI and CLI.
type State struct {
	Required    bool   `json:"required"`
	SignedIn    bool   `json:"signedIn"`
	BaseURL     string `json:"baseURL"`
	UserID      int    `json:"userID,omitempty"`
	Username    string `json:"username,omitempty"`
	DisplayName string `json:"displayName,omitempty"`
	Group       string `json:"group,omitempty"`
	FileError   string `json:"fileError,omitempty"`
}

// BaseURL returns the configured New API root URL without a trailing slash.
func BaseURL() string {
	if raw := strings.TrimSpace(os.Getenv(baseURLEnv)); raw != "" {
		return strings.TrimRight(raw, "/")
	}
	return DefaultBaseURL
}

// Required reports whether BitTunnel login gating is active.
// Real runs always require sign-in; existing upstream unit tests under
// BITTUNNEL_TEST_SANDBOX bypass it unless BITTUNNEL_AUTH_REQUIRED=1 is set.
func Required() bool {
	if v := strings.TrimSpace(os.Getenv(requiredEnv)); v != "" {
		return v != "0" && !strings.EqualFold(v, "false")
	}
	if os.Getenv(sandboxEnv) != "" {
		return false
	}
	return true
}

// Path returns the path to bittunnel-auth.json inside BitTunnel's config folder.
func Path() string {
	return appdir.Join(appdir.Config(), authFile)
}

// Load reads and validates the saved BitTunnel session.
// Following magpie's fail-closed standard, an unreadable or malformed file
// returns ok=false and a non-nil error, never open access.
func Load() (Session, bool, error) {
	p := Path()
	b, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return Session{}, false, nil
		}
		return Session{}, false, fmt.Errorf("无法读取登录凭证文件 %s: %w", p, err)
	}
	var s Session
	if err := json.Unmarshal(b, &s); err != nil {
		return Session{}, false, fmt.Errorf("登录凭证文件已损坏 (%s): %w", p, err)
	}
	s.BaseURL = strings.TrimRight(strings.TrimSpace(s.BaseURL), "/")
	if s.BaseURL == "" {
		s.BaseURL = BaseURL()
	}
	s.Username = strings.TrimSpace(s.Username)
	s.APIKey = strings.TrimSpace(s.APIKey)
	if s.APIKey == "" || (s.Username == "" && s.UserID <= 0) {
		return Session{}, false, nil
	}
	return s, true, nil
}

// CurrentState returns the UI/CLI-friendly authentication state.
func CurrentState() State {
	req := Required()
	sess, ok, err := Load()
	st := State{
		Required: req,
		SignedIn: ok && err == nil,
		BaseURL:  BaseURL(),
	}
	if err != nil {
		st.FileError = err.Error()
		return st
	}
	if ok {
		st.BaseURL = sess.BaseURL
		st.UserID = sess.UserID
		st.Username = sess.Username
		st.DisplayName = sess.DisplayName
		st.Group = sess.Group
	}
	return st
}

// GateOpen reports whether the caller may use the application and local gateway.
func GateOpen() bool {
	if !Required() {
		return true
	}
	_, ok, err := Load()
	return err == nil && ok
}

// SaveSession atomically writes s to bittunnel-auth.json with mode 0600.
// If an existing file cannot be parsed as JSON, it is backed up aside first.
func SaveSession(s Session) error {
	p := Path()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	if old, err := os.ReadFile(p); err == nil && len(old) > 0 {
		var check map[string]any
		if json.Unmarshal(old, &check) != nil {
			_ = edit.WriteAtomic(p+".corrupt", old)
			_ = os.Chmod(p+".corrupt", 0o600)
		}
	}
	if s.BaseURL == "" {
		s.BaseURL = BaseURL()
	}
	if s.SignedInAt.IsZero() {
		s.SignedInAt = time.Now().UTC()
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	if _, err := os.Lstat(p); os.IsNotExist(err) {
		if err := os.WriteFile(p, nil, 0o600); err != nil {
			return err
		}
	}
	if err := edit.WriteAtomic(p, b); err != nil {
		return err
	}
	return os.Chmod(p, 0o600)
}
