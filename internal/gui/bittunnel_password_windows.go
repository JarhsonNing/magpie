package gui

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"unsafe"

	"github.com/yetone/magpie/internal/btauth"
	"github.com/yetone/magpie/internal/edit"
	"golang.org/x/sys/windows"
)

const canRemember = true

type rememberedLogin struct{ Base, Username, Password string }

func passwordPath() string {
	return filepath.Join(filepath.Dir(btauth.Path()), "bittunnel-login.dpapi")
}

func passwordBlob(data []byte, protect bool) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("empty credential")
	}
	input := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	var output windows.DataBlob
	var err error
	if protect {
		err = windows.CryptProtectData(&input, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &output)
	} else {
		err = windows.CryptUnprotectData(&input, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &output)
	}
	if err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(output.Data)))
	raw := unsafe.Slice(output.Data, output.Size)
	defer clear(raw)
	return append([]byte(nil), raw...), nil
}

func savedLogin() (string, string) {
	encrypted, err := os.ReadFile(passwordPath())
	if err != nil {
		return "", ""
	}
	raw, err := passwordBlob(encrypted, false)
	if err != nil {
		return "", ""
	}
	defer clear(raw)
	var login rememberedLogin
	if json.Unmarshal(raw, &login) != nil || login.Base != btauth.BaseURL() {
		return "", ""
	}
	return login.Username, login.Password
}

func rememberLogin(username, password string) error {
	if password == "" {
		if err := os.Remove(passwordPath()); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	raw, err := json.Marshal(rememberedLogin{btauth.BaseURL(), username, password})
	if err != nil {
		return err
	}
	defer clear(raw)
	encrypted, err := passwordBlob(raw, true)
	if err != nil {
		return err
	}
	return edit.WriteAtomic(passwordPath(), encrypted)
}
