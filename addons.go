package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"worldbuilder/engine"
)

type Pack struct {
	UUID    string          `json:"uuid"`
	Version json.RawMessage `json:"-"`
	Name    string          `json:"name"`
	About   string          `json:"about"`
	Kind    string          `json:"kind"` // behavior, resource
	On      bool            `json:"on"`
	Mine    bool            `json:"mine"` // added by the player, not part of the game
	dir     string
}

type packRef struct {
	ID      string          `json:"pack_id"`
	Version json.RawMessage `json:"version"`
}

var colour = regexp.MustCompile(`§.`)

func readPack(dir string) (Pack, error) {
	b, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return Pack{}, err
	}
	var m struct {
		Header struct {
			Name, Description, UUID string
			Version                 json.RawMessage
		}
		Modules []struct{ Type string }
	}
	if err := json.Unmarshal(engine.StripComments(b), &m); err != nil || m.Header.UUID == "" {
		return Pack{}, errors.New("the add-on's manifest.json can't be read")
	}
	p := Pack{UUID: strings.ToLower(m.Header.UUID), Version: m.Header.Version, Name: m.Header.Name, About: m.Header.Description, dir: dir}
	for _, x := range m.Modules {
		switch x.Type {
		case "resources":
			p.Kind = "resource"
		case "data", "script", "javascript":
			p.Kind = "behavior"
		}
	}
	// Names like "pack.name" are looked up in the pack's own text file.
	lang, _ := os.ReadFile(filepath.Join(dir, "texts", "en_US.lang"))
	look := func(s string) string {
		for _, l := range strings.Split(string(lang), "\n") {
			if k, v, ok := strings.Cut(strings.TrimSpace(l), "="); ok && k == s {
				return strings.TrimSpace(strings.SplitN(v, "\t", 2)[0])
			}
		}
		return s
	}
	p.Name, p.About = colour.ReplaceAllString(look(p.Name), ""), colour.ReplaceAllString(look(p.About), "")
	if p.Name == "" {
		p.Name = filepath.Base(dir)
	}
	return p, nil
}

func refsPath(level, kind string) string {
	return filepath.Join(level, "world_"+kind+"_packs.json")
}

func readRefs(level, kind string) []packRef {
	l := []packRef{}
	b, err := os.ReadFile(refsPath(level, kind))
	if err == nil {
		json.Unmarshal(engine.StripComments(b), &l)
	}
	return l
}

const mark = ".worldbuilder" // tells the player's packs from the ones that come with the game

func (s Server) packs() []Pack {
	out := []Pack{}
	level, err := s.levelDir()
	if err != nil {
		return out
	}
	for _, kind := range []string{"behavior", "resource"} {
		on := map[string]bool{}
		for _, r := range readRefs(level, kind) {
			on[strings.ToLower(r.ID)] = true
		}
		seen := map[string]bool{}
		for i, root := range []string{level, s.Dir} {
			es, _ := os.ReadDir(filepath.Join(root, kind+"_packs"))
			for _, e := range es {
				d := filepath.Join(root, kind+"_packs", e.Name())
				p, err := readPack(d)
				if err != nil || seen[p.UUID] {
					continue
				}
				p.Kind, p.On = kind, on[p.UUID]
				p.Mine = i == 0 || isFile(filepath.Join(d, mark))
				if p.Mine || p.On {
					seen[p.UUID] = true
					out = append(out, p)
				}
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}

func (s Server) switchPack(uuid string, on bool) error {
	level, err := s.levelDir()
	if err != nil {
		return err
	}
	for _, p := range s.packs() {
		if p.UUID != uuid {
			continue
		}
		l := []packRef{}
		for _, r := range readRefs(level, p.Kind) {
			if strings.ToLower(r.ID) != uuid {
				l = append(l, r)
			}
		}
		if on {
			l = append(l, packRef{p.UUID, p.Version})
		}
		if err := os.MkdirAll(level, 0o755); err != nil {
			return err
		}
		return writeJSON(refsPath(level, p.Kind), l)
	}
	return errors.New("that add-on is no longer there")
}

func (s Server) removePack(uuid string) error {
	for _, p := range s.packs() {
		if p.UUID == uuid && p.Mine {
			if err := s.switchPack(uuid, false); err != nil {
				return err
			}
			return os.RemoveAll(p.dir)
		}
	}
	return errors.New("that add-on is no longer there")
}

// addPacks installs a .mcpack or .mcaddon and turns it on for the current world.
func (s Server) addPacks(ctx context.Context, file, tmp string) ([]string, error) {
	if err := unzip(ctx, file, filepath.Join(tmp, "a"), nil, nil); err != nil {
		return nil, err
	}
	// A .mcaddon can hold more pack files.
	n := 0
	filepath.WalkDir(filepath.Join(tmp, "a"), func(p string, e os.DirEntry, err error) error {
		x := strings.ToLower(filepath.Ext(p))
		if err == nil && e.Type().IsRegular() && (x == ".mcpack" || x == ".zip") && n < 50 {
			n++
			unzip(ctx, p, p+".open", nil, nil)
			os.Remove(p)
		}
		return nil
	})
	var found []Pack
	filepath.WalkDir(tmp, func(p string, e os.DirEntry, err error) error {
		if err == nil && e.IsDir() && isFile(filepath.Join(p, "manifest.json")) {
			if k, err := readPack(p); err == nil && k.Kind != "" {
				found = append(found, k)
			}
			return filepath.SkipDir
		}
		return nil
	})
	if len(found) == 0 {
		return nil, errors.New("no add-on was found in that file. Choose a .mcpack or .mcaddon")
	}
	var names []string
	for _, p := range found {
		for _, old := range s.packs() { // a newer copy replaces the old one
			if old.UUID == p.UUID && old.Mine {
				if err := s.removePack(p.UUID); err != nil {
					return nil, err
				}
			}
		}
		root := filepath.Join(s.Dir, p.Kind+"_packs")
		if err := os.MkdirAll(root, 0o755); err != nil {
			return nil, err
		}
		dst := filepath.Join(root, freeName(root, folderName(p.Name, "Add-on")))
		if err := os.Rename(p.dir, dst); err != nil {
			if err := os.CopyFS(dst, os.DirFS(p.dir)); err != nil { // another drive
				return nil, err
			}
		}
		if err := os.WriteFile(filepath.Join(dst, mark), nil, 0o644); err != nil {
			return nil, err
		}
		if err := s.switchPack(p.UUID, true); err != nil {
			return nil, err
		}
		names = append(names, p.Name)
	}
	return names, nil
}
