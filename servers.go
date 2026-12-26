package main

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"worldbuilder/engine"
)

const (
	metaName   = "worldbuilder.json"
	deletedDir = "Deleted Servers"
)

// The container uses the Linux server instead.
var serverExe, linkType = "bedrock_server.exe", "serverBedrockWindows"

// Meta is what World Builder remembers about a server, kept inside the server's own folder.
type Meta struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Icon     string   `json:"icon"` // built-in icon name, or "picture"
	Version  string   `json:"version"`
	Created  int64    `json:"created"`
	Identity bool     `json:"identity"` // identity key saved
	Allowed  bool     `json:"allowed"`  // Windows Firewall set up
	Broken   bool     `json:"broken"`   // an update was interrupted
	Wanted   bool     `json:"wanted"`   // was on; a container starts it again after a restart
	Friends  []Friend `json:"friends"`  // everyone who has joined
}

type Friend struct {
	Name string `json:"name"`
	XUID string `json:"xuid"`
	Last int64  `json:"last"`
}

type Server struct {
	Meta
	Dir   string `json:"dir"`
	Added bool   `json:"added"` // a folder the user already had
}

type Settings struct {
	Agreed     bool     `json:"agreed"` // Minecraft EULA and privacy policy
	Folder     string   `json:"folder"`
	AutoUpdate bool     `json:"autoUpdate"`
	AutoBackup bool     `json:"autoBackup"`
	Keep       int      `json:"keep"`
	Added      []string `json:"added"`
	Loopback   bool     `json:"loopback"`
}

func writeFile(p string, b []byte) error {
	t := p + ".tmp"
	if err := os.WriteFile(t, b, 0o644); err != nil {
		return err
	}
	if err := os.Rename(t, p); err != nil {
		os.Remove(t)
		return err
	}
	return nil
}

func writeJSON(p string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return writeFile(p, b)
}

func readJSON(p string, v any) error {
	b, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func (a *App) settings() Settings {
	s := Settings{AutoUpdate: true, AutoBackup: true, Keep: 10}
	readJSON(filepath.Join(a.pf.DataDir(), "settings.json"), &s)
	if s.Folder == "" {
		s.Folder = a.pf.ServersDir()
	}
	if s.Added == nil {
		s.Added = []string{}
	}
	return s
}

func (a *App) saveSettings(s Settings) error {
	if err := os.MkdirAll(a.pf.DataDir(), 0o755); err != nil {
		return err
	}
	return writeJSON(filepath.Join(a.pf.DataDir(), "settings.json"), s)
}

func newID() string {
	b := make([]byte, 5)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func mkdir(p string) error { return os.MkdirAll(p, 0o755) }

func isDir(p string) bool  { s, err := os.Stat(p); return err == nil && s.IsDir() }
func isFile(p string) bool { s, err := os.Stat(p); return err == nil && s.Mode().IsRegular() }

func (a *App) servers() []Server {
	st := a.settings()
	out := []Server{}
	es, _ := os.ReadDir(st.Folder)
	add := func(dir string, added bool) {
		var m Meta
		if readJSON(filepath.Join(dir, metaName), &m) == nil && m.ID != "" {
			for _, x := range out {
				if x.ID == m.ID {
					return
				}
			}
			if m.Friends == nil {
				m.Friends = []Friend{}
			}
			out = append(out, Server{m, dir, added})
		}
	}
	for _, e := range es {
		if e.IsDir() && e.Name() != deletedDir {
			add(filepath.Join(st.Folder, e.Name()), false)
		}
	}
	for _, d := range st.Added {
		add(d, true)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Created < out[j].Created })
	return out
}

func (a *App) server(id string) (Server, error) {
	for _, s := range a.servers() {
		if s.ID == id {
			return s, nil
		}
	}
	return Server{}, errors.New("that server is no longer there")
}

// change updates a server's saved details; the lock stops two changes from overwriting each other.
func (a *App) change(id string, f func(m *Meta)) error {
	a.metaMu.Lock()
	defer a.metaMu.Unlock()
	s, err := a.server(id)
	if err != nil {
		return err
	}
	f(&s.Meta)
	return writeJSON(filepath.Join(s.Dir, metaName), s.Meta)
}

func (s Server) props() (*Props, error) { return loadProps(filepath.Join(s.Dir, "server.properties")) }
func (s Server) worldsDir() string      { return filepath.Join(s.Dir, "worlds") }
func (s Server) place() engine.Place {
	return engine.Place{ID: s.ID, Edition: engine.Bedrock, Label: "World Builder – " + s.Name, Dir: s.worldsDir(), Root: s.Dir, Exists: true, Target: true}
}
func (s Server) level() string {
	p, err := s.props()
	if err == nil {
		if v, _ := p.Get("level-name"); v != "" {
			return v
		}
	}
	return "Bedrock level"
}

// levelDir is the current world's folder. The name comes from a text file, so check it stays inside.
func (s Server) levelDir() (string, error) {
	l := s.level()
	if l != filepath.Base(l) || !filepath.IsLocal(l) {
		return "", errors.New("the world name in server.properties can't be used as a folder name")
	}
	return filepath.Join(s.worldsDir(), l), nil
}

var plain = regexp.MustCompile(`[^A-Za-z0-9 _-]+`)

// folderName makes a simple name; Bedrock servers dislike special characters in world folders.
func folderName(s, fallback string) string {
	s = strings.NewReplacer("'", "", "’", "").Replace(s)
	s = strings.Join(strings.Fields(plain.ReplaceAllString(s, " ")), " ")
	if len(s) > 40 {
		s = strings.TrimSpace(s[:40])
	}
	switch strings.ToUpper(s) {
	case "", "CON", "PRN", "AUX", "NUL", "COM1", "COM2", "COM3", "COM4", "LPT1", "LPT2", "LPT3":
		return fallback
	}
	return s
}

func freeName(dir, name string) string {
	n := name
	for i := 2; ; i++ {
		if _, err := os.Lstat(filepath.Join(dir, n)); err != nil {
			return n
		}
		n = fmt.Sprintf("%s %d", name, i)
	}
}

func cleanTitle(s string) (string, error) {
	s = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if r < 32 || r == ';' || r == '|' || r == '§' || r == '"' {
			return ' '
		}
		return r
	}, s)), " ")
	if s == "" {
		return "", errors.New("give your server a name")
	}
	if len([]rune(s)) > 40 {
		return "", errors.New("that name is too long. Use 40 letters or fewer")
	}
	return s, nil
}

func (a *App) freePort() int {
	used := map[int]bool{}
	for _, s := range a.servers() {
		if p, err := s.props(); err == nil {
			n, _ := strconv.Atoi(p.Value("server-port"))
			used[n] = true
		}
	}
	for n := 19132; n < 60000; n += 2 { // 19133 is left out: old servers use it
		if !used[n] && a.pf.PortFree(n) {
			return n
		}
	}
	return 19132
}

// lanTaken says whether another server already answers on the game's LAN list.
func (a *App) lanTaken(except string) bool {
	for _, s := range a.servers() {
		if s.ID == except {
			continue
		}
		if p, err := s.props(); err == nil && p.Value("enable-lan-visibility") == "true" {
			return true
		}
	}
	return false
}

// ------------------------------------------------------------ invites and helpers

type Invite struct {
	IgnoresPlayerLimit bool   `json:"ignoresPlayerLimit"`
	Name               string `json:"name"`
	XUID               string `json:"xuid,omitempty"`
}

type Permission struct {
	Permission string `json:"permission"`
	XUID       string `json:"xuid"`
}

func (s Server) invites() []Invite {
	l := []Invite{}
	readJSON(filepath.Join(s.Dir, "allowlist.json"), &l)
	return l
}

func (s Server) permissions() []Permission {
	l := []Permission{}
	readJSON(filepath.Join(s.Dir, "permissions.json"), &l)
	return l
}

var tagOK = regexp.MustCompile(`^[\p{L}\p{N}\p{M} _#'-]{1,32}$`)

func cleanTag(n string) (string, error) {
	n = strings.Join(strings.Fields(n), " ")
	if !tagOK.MatchString(n) {
		return "", errors.New("type the player's gamertag, using only letters, numbers and spaces")
	}
	return n, nil
}

func (s Server) invite(name string) error {
	name, err := cleanTag(name)
	if err != nil {
		return err
	}
	l := s.invites()
	for _, i := range l {
		if strings.EqualFold(i.Name, name) {
			return nil
		}
	}
	inv := Invite{Name: name}
	for _, f := range s.Friends {
		if strings.EqualFold(f.Name, name) {
			inv.XUID = f.XUID
		}
	}
	return writeJSON(filepath.Join(s.Dir, "allowlist.json"), append(l, inv))
}

func (s Server) uninvite(name string) error {
	l := []Invite{}
	for _, i := range s.invites() {
		if !strings.EqualFold(i.Name, name) {
			l = append(l, i)
		}
	}
	return writeJSON(filepath.Join(s.Dir, "allowlist.json"), l)
}

func (s Server) setPermission(xuid, level string) error {
	if !regexp.MustCompile(`^\d{5,25}$`).MatchString(xuid) {
		return errors.New("that player has to join once first")
	}
	l := []Permission{}
	for _, p := range s.permissions() {
		if p.XUID != xuid {
			l = append(l, p)
		}
	}
	switch level {
	case "operator", "member", "visitor":
		l = append(l, Permission{level, xuid})
	case "":
	default:
		return errors.New("pick what the player may do")
	}
	return writeJSON(filepath.Join(s.Dir, "permissions.json"), l)
}

// ------------------------------------------------------------ icon

// setIcon stores a square PNG and wraps it as a Windows icon for the folder and shortcut.
func (s Server) setIcon(png []byte) error {
	if len(png) < 33 || string(png[1:4]) != "PNG" || len(png) > 4<<20 {
		return errors.New("that picture can't be used")
	}
	w, h := binary.BigEndian.Uint32(png[16:20]), binary.BigEndian.Uint32(png[20:24])
	if w != 256 || h != 256 {
		return errors.New("that picture has the wrong size")
	}
	if err := writeFile(filepath.Join(s.Dir, "icon.png"), png); err != nil {
		return err
	}
	ico := []byte{0, 0, 1, 0, 1, 0, 0, 0, 0, 0, 1, 0, 32, 0}
	ico = binary.LittleEndian.AppendUint32(ico, uint32(len(png)))
	ico = binary.LittleEndian.AppendUint32(ico, 22)
	return writeFile(filepath.Join(s.Dir, "icon.ico"), append(ico, png...))
}

// remove moves a server to a "Deleted Servers" folder, so a mistake can be undone.
func (a *App) remove(s Server) error {
	if s.Added {
		st := a.settings()
		keep := []string{}
		for _, d := range st.Added {
			if d != s.Dir {
				keep = append(keep, d)
			}
		}
		st.Added = keep
		return a.saveSettings(st)
	}
	bin := filepath.Join(filepath.Dir(s.Dir), deletedDir)
	if err := os.MkdirAll(bin, 0o755); err != nil {
		return err
	}
	return os.Rename(s.Dir, filepath.Join(bin, freeName(bin, filepath.Base(s.Dir)+" "+time.Now().Format("2006-01-02"))))
}
