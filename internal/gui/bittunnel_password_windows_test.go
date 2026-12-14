package gui

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestBitTunnelRememberPassword(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("BITTUNNEL_API_BASE", "https://one.example")
	if err := os.MkdirAll(filepath.Dir(passwordPath()), 0700); err != nil {
		t.Fatal(err)
	}
	const password = "example-password-not-plaintext"
	if err := rememberLogin("user", password); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(passwordPath())
	if err != nil || bytes.Contains(raw, []byte(password)) {
		t.Fatal("password not protected")
	}
	if name, secret := savedLogin(); name != "user" || secret != password {
		t.Fatal("DPAPI round trip")
	}
	t.Setenv("BITTUNNEL_API_BASE", "https://two.example")
	if _, secret := savedLogin(); secret != "" {
		t.Fatal("different origin received saved login")
	}
}
