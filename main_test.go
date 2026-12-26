//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProps(t *testing.T) {
	p := filepath.Join(t.TempDir(), "server.properties")
	os.WriteFile(p, []byte("# top\r\na-key=1\r\n# help for it\r\n#transport=raknet\r\ngamemode=survival\r\n"), 0o644)
	x, _ := loadProps(p)
	x.Set("transport", "nethernet")
	x.Set("gamemode", "creative\nallow-cheats=true")
	x.Set("max-players", "5")
	x.Save()
	b, _ := os.ReadFile(p)
	if string(b) != "# top\na-key=1\n# help for it\ntransport=nethernet\ngamemode=creative allow-cheats=true\nmax-players=5\n" {
		t.Fatalf("%q", b)
	}
	if e := x.Extra(); len(e) != 1 || e[0].Key != "a-key" || e[0].Help != "help for it" {
		t.Fatalf("%+v", e)
	}
}

func TestCheck(t *testing.T) {
	for _, c := range []struct {
		k, v string
		ok   bool
	}{{"gamemode", "creative", true}, {"gamemode", "x", false}, {"max-players", "0", false}, {"max-players", "12", true}, {"allow-list", "yes", false}, {"level-name", "../x", false}, {"new-key", "a", true}, {"bad key", "a", false}, {"player-position-acceptance-threshold", "0.7", true}} {
		if _, err := check(c.k, c.v); (err == nil) != c.ok {
			t.Errorf("%s=%s: %v", c.k, c.v, err)
		}
	}
	seen := map[string]bool{}
	for _, f := range fields {
		if seen[f.Key] || f.Label == "" {
			t.Error("bad field", f.Key)
		}
		seen[f.Key] = true
		if f.Default != "" {
			if v, err := check(f.Key, f.Default); err != nil || v != f.Default {
				t.Error(f.Key, err)
			}
		}
	}
}

func TestNames(t *testing.T) {
	for in, want := range map[string]string{"Kid's Fun Land!": "Kids Fun Land", "../../x": "x", "": "F", "con": "F", "日本": "F"} {
		if g := folderName(in, "F"); g != want {
			t.Errorf("%q: %q", in, g)
		}
	}
	if _, err := cleanTag(`a" ; stop`); err == nil {
		t.Error("quote accepted")
	}
	if !newer("1.26.70.3", "1.26.66.10") || newer("1.26.66.1", "1.26.66.1") || !newer("1.21.0", "0") {
		t.Error("newer")
	}
}

func TestLevelStaysInside(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "server.properties"), []byte("level-name=../../x\n"), 0o644)
	if p, err := (Server{Dir: d}).levelDir(); err == nil {
		t.Fatal(p)
	}
}

func TestLines(t *testing.T) {
	a := &App{procs: map[string]*Proc{}, pf: dev{box{t.TempDir()}}}
	p := &Proc{state: "starting", rules: map[string]string{}, in: nopIn{}}
	for _, l := range []string{"[2026-12-26 10:00:00:000 INFO] Server started.", "[x INFO] Player connected: A, B, xuid: 253", "[x INFO] Player connected: C, xuid: 254", "[x INFO] Player disconnected: A, B, xuid: 253, pfid: 1", "[x INFO] pvp = true, keepinventory = false"} {
		a.line(p, l)
	}
	if p.state != "running" || len(p.players) != 1 || p.players[0].Name != "C" || p.rules["pvp"] != "true" {
		t.Fatalf("%+v", p)
	}
	if !strings.Contains(strings.Join(p.log, "\n"), "Server started") {
		t.Fatal("log")
	}
}

type nopIn struct{}

func (nopIn) Write(b []byte) (int, error) { return len(b), nil }
func (nopIn) Close() error                { return nil }
