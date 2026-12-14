package update

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// #942: the site's Windows download is bittunnel-windows-amd64.exe, and Add
// to PATH put its folder on PATH, where a terminal finds no `bittunnel`. Add
// writes a bittunnel.cmd beside a program not named bittunnel.exe that runs it by
// its folder and name, which an update keeps, and the Command line reads
// that bittunnel.cmd as this app; one written for another program isn't.
func TestCLIShim(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "bittunnel-windows-amd64.exe")
	if err := os.WriteFile(exe, []byte("MZ"), 0o755); err != nil {
		t.Fatal(err)
	}
	p, err := writeShim(exe)
	if err != nil {
		t.Fatal(err)
	}
	if p != filepath.Join(dir, "bittunnel.cmd") {
		t.Fatalf("shim at %q", p)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "\"%~dp0bittunnel-windows-amd64.exe\" %*\r\n") || !strings.HasPrefix(string(b), "@echo off\r\n") {
		t.Fatalf("bittunnel.cmd:\n%q", b)
	}
	if !shimRuns(p, exe) {
		t.Fatal("the bittunnel.cmd written isn't read as running this app")
	}
	if shimRuns(p, filepath.Join(dir, "bittunnel-old.exe")) {
		t.Fatal("bittunnel.cmd read as running another program")
	}
	// renamed, as a second download is: written again for the new name
	exe2 := filepath.Join(dir, "bittunnel-windows-amd64 (1).exe")
	if _, err := writeShim(exe2); err != nil {
		t.Fatal(err)
	}
	if !shimRuns(p, exe2) || shimRuns(p, exe) {
		t.Fatal("bittunnel.cmd not written again for the renamed program")
	}

	// bittunnel.exe is found by its own name: nothing written
	dir2 := t.TempDir()
	if p, err := writeShim(filepath.Join(dir2, "BitTunnel.exe")); err != nil || p != "" {
		t.Fatalf("bittunnel.exe given a shim: %q, %v", p, err)
	}
	if _, err := os.Stat(filepath.Join(dir2, "bittunnel.cmd")); !os.IsNotExist(err) {
		t.Fatal("bittunnel.cmd written beside bittunnel.exe")
	}
}
