package uninstall

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

const schemeKey = `Software\Classes\bittunnel`

// unregisterScheme takes out the magpie:// and ccswitch:// handlers the app
// registered while they open exe, or an exe that is gone.
func unregisterScheme(exe string) error {
	return removeSchemeKey(schemeKey, exe)
}

func removeSchemeKey(key, exe string) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, key+`\shell\open\command`, registry.QUERY_VALUE)
	if err != nil {
		return nil
	}
	v, _, _ := k.GetStringValue("")
	k.Close()
	if run, _, ok := strings.Cut(strings.TrimPrefix(v, `"`), `"`); ok && !strings.EqualFold(filepath.Clean(run), filepath.Clean(exe)) {
		if _, err := os.Stat(run); err == nil {
			return nil // another bittunnel's
		}
	}
	for _, sub := range []string{`\shell\open\command`, `\shell\open`, `\shell`, `\DefaultIcon`, ``} {
		if err := registry.DeleteKey(registry.CURRENT_USER, key+sub); err != nil && err != registry.ErrNotExist {
			return err
		}
	}
	return nil
}

func webData() []string { return nil }

// profiles is webData's folders in appData: the exe's own and the noted
// one, each only where WebView2 made it (its EBWebView inside). A note
// naming a folder anywhere else is not followed.
func profiles(appData, exeName, noted string) []string {
	if appData == "" {
		return nil
	}
	var out []string
	for _, p := range []string{filepath.Join(appData, exeName), noted} {
		if p == "" || !strings.EqualFold(filepath.Clean(filepath.Dir(p)), filepath.Clean(appData)) {
			continue
		}
		if len(out) > 0 && strings.EqualFold(filepath.Clean(out[0]), filepath.Clean(p)) {
			continue
		}
		if _, err := os.Stat(filepath.Join(p, "EBWebView")); err != nil {
			continue
		}
		out = append(out, p)
	}
	return out
}
