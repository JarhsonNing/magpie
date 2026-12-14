//go:build !windows

package gui

const canRemember = false

func savedLogin() (string, string)                  { return "", "" }
func rememberLogin(username, password string) error { return nil }
