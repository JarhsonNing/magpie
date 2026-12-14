package btauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"
)

var sessionMu sync.Mutex

func refreshCookie(client *http.Client, base string) string {
	endpoint, err := url.Parse(base + "/api/user/auth/refresh")
	if err != nil {
		return ""
	}
	for _, cookie := range client.Jar.Cookies(endpoint) {
		if cookie.Name == "new_api_refresh" {
			return cookie.Value
		}
	}
	return ""
}

func sessionRequest(ctx context.Context, sess Session, action string) (Session, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sess.BaseURL+"/api/user/auth/"+action, nil)
	if err != nil {
		return Session{}, err
	}
	req.Header.Set("Origin", req.URL.Scheme+"://"+req.URL.Host)
	req.Header.Set("X-Auth-Session", sess.SessionID)
	req.AddCookie(&http.Cookie{Name: "new_api_refresh", Value: sess.RefreshToken})
	if action == "logout" {
		req.Header.Set("Authorization", "Bearer "+sess.AccessToken)
	}
	client := newHTTPClient(12 * time.Second)
	res, err := client.Do(req)
	if err != nil {
		return Session{}, err
	}
	defer res.Body.Close()
	var envelope newAPIEnvelope
	if err := json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(&envelope); err != nil {
		return Session{}, err
	}
	if res.StatusCode == http.StatusUnauthorized || envelope.Code == "AUTH_SESSION_MISMATCH" {
		return Session{}, ErrAuthRequired
	}
	if res.StatusCode != http.StatusOK || !envelope.Success {
		return Session{}, fmt.Errorf("New API %s: HTTP %d (%s)", action, res.StatusCode, envelope.Code)
	}
	if action == "logout" {
		return Session{}, nil
	}
	var bundle loginUserData
	if err := json.Unmarshal(envelope.Data, &bundle); err != nil {
		return Session{}, err
	}
	if bundle.Session.SID != sess.SessionID || bundle.User == nil || bundle.User.ID != sess.UserID {
		return Session{}, ErrAuthRequired
	}
	rotated := refreshCookie(client, sess.BaseURL)
	if rotated == "" || bundle.AccessToken == "" || bundle.AccessExpiresAt <= time.Now().Unix() {
		return Session{}, errors.New("New API returned an incomplete session")
	}
	sess.RefreshToken, sess.AccessToken, sess.AccessExpiresAt = rotated, bundle.AccessToken, bundle.AccessExpiresAt
	return sess, nil
}

func sameLogin(first, second Session) bool {
	return first.BaseURL == second.BaseURL && first.UserID == second.UserID && first.SessionID == second.SessionID && first.SignedInAt.Equal(second.SignedInAt)
}

func SaveSubscriptions(previous Session) error {
	sessionMu.Lock()
	defer sessionMu.Unlock()
	current, ok, err := Load()
	if err != nil {
		return err
	}
	if !ok || !sameLogin(previous, current) {
		return ErrAuthRequired
	}
	current.LocalSubscriptions = previous.LocalSubscriptions
	return SaveSession(current)
}

func renew(ctx context.Context, previous Session) (Session, error) {
	sessionMu.Lock()
	defer sessionMu.Unlock()
	current, ok, err := Load()
	if err != nil {
		return Session{}, err
	}
	if !ok || !sameLogin(previous, current) {
		return Session{}, ErrAuthRequired
	}
	if current.RefreshToken != previous.RefreshToken || current.AccessToken != previous.AccessToken {
		return current, nil
	}
	if current.RefreshToken == "" || current.SessionID == "" {
		err = ErrAuthRequired
	} else {
		current, err = sessionRequest(ctx, current, "refresh")
	}
	if errors.Is(err, ErrAuthRequired) {
		if clearErr := clearSession(); clearErr != nil {
			return Session{}, clearErr
		}
	}
	if err != nil {
		return Session{}, err
	}
	if err := SaveSession(current); err != nil {
		return Session{}, err
	}
	if err := SyncProvider(current); err != nil {
		return Session{}, err
	}
	return current, nil
}

func dashboardRead[Result any](ctx context.Context, read func(Session) (Result, error)) (Result, error) {
	var empty Result
	sess, ok, err := Load()
	if err != nil {
		return empty, err
	}
	if !ok {
		return empty, ErrAuthRequired
	}
	if sess.AccessExpiresAt == 0 || sess.AccessExpiresAt > time.Now().Add(30*time.Second).Unix() {
		result, err := read(sess)
		if !errors.Is(err, ErrAuthRequired) {
			return result, err
		}
	}
	sess, err = renew(ctx, sess)
	if err != nil {
		return empty, err
	}
	return read(sess)
}
