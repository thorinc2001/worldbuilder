package main

import (
	"context"
	"crypto/rand"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"worldbuilder/engine"
)

const version = "1.2.0"

//go:embed ui
var uiFiles embed.FS

// platform holds everything that depends on Windows.
type platform interface {
	Paths() engine.Paths
	DataDir() string
	PickFolder(title, start string) (string, error)
	Open(target string) error
	Installed() bool
	Install() error
	Shortcut(name, args, icon string) error
	FolderIcon(dir string)
	Prepare(c *exec.Cmd)
	Adopt(c *exec.Cmd)
	ServersDir() string
	BackupsDir() string // empty: share World Saver's folder
	PortFree(port int) bool
	LanFree() bool
	Protect(b []byte) ([]byte, error) // for saved sign-ins
	Unprotect(b []byte) ([]byte, error)
	Allow(dir string) error // asks for a grown-up's OK, then opens the firewall
}

type Job struct {
	ID      int     `json:"id"`
	State   string  `json:"state"`
	Text    string  `json:"text"`
	Percent float64 `json:"percent"`
	Error   string  `json:"error"`
	Result  string  `json:"result"`
	Stopped bool    `json:"stopped"`
}

type App struct {
	pf      platform
	mu      sync.Mutex
	metaMu  sync.Mutex
	startMu sync.Mutex
	procs   map[string]*Proc
	job     Job
	cancel  context.CancelFunc
	newest  Release
	lastHit time.Time
	token   string
	host    string
	hosts   Hosts
}

func newApp(pf platform) *App {
	a := &App{pf: pf, procs: map[string]*Proc{}, lastHit: time.Now()}
	go func() {
		for {
			if r, err := latest(context.Background()); err == nil {
				a.mu.Lock()
				a.newest = r
				a.mu.Unlock()
				time.Sleep(3 * time.Hour)
			} else {
				time.Sleep(10 * time.Minute)
			}
		}
	}()
	return a
}

func (a *App) serve(addr string) (string, error) {
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return "", err
	}
	b := make([]byte, 24)
	rand.Read(b)
	a.token, a.host = hex.EncodeToString(b), l.Addr().String()
	go http.Serve(l, a.handler())
	return "http://" + a.host + "/?t=" + a.token, nil
}

func (a *App) busy() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.job.State == "running"
}

func (a *App) say(text string, percent float64) {
	a.mu.Lock()
	a.job.Text, a.job.Percent = text, percent
	a.mu.Unlock()
}

func (a *App) startJob(text string, f func(ctx context.Context) (string, error)) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.job.State == "running" {
		return errors.New("World Builder is still busy. Wait a moment")
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.cancel = cancel
	a.job = Job{ID: a.job.ID + 1, State: "running", Text: text}
	go func() {
		defer cancel()
		res, err := f(ctx)
		a.mu.Lock()
		defer a.mu.Unlock()
		a.job.State, a.job.Result = "done", res
		if err != nil {
			a.job.Error, a.job.Stopped = friendly(err), ctx.Err() != nil
		}
	}()
	return nil
}

func friendly(err error) string {
	if errors.Is(err, context.Canceled) {
		return "Stopped."
	}
	s := engine.ErrInUseOr(err).Error()
	if strings.Contains(s, "not enough space") || strings.Contains(s, "no space left") {
		return "This drive is full. Make some space and try again."
	}
	if s != "" {
		s = strings.ToUpper(s[:1]) + s[1:]
	}
	if !strings.HasSuffix(s, ".") {
		s += "."
	}
	return s
}

// ------------------------------------------------------------ jobs

func (a *App) getServerZip(ctx context.Context) (string, string, error) {
	a.say("Looking for the newest Minecraft server", 1)
	r, err := latest(ctx)
	if err != nil {
		// Offline: use the copy from last time, if there is one.
		old, _ := filepath.Glob(filepath.Join(a.cacheDir(), "bedrock-server-*.zip"))
		for _, o := range old {
			if m := zipName.FindStringSubmatch(o); m != nil && checkServerZip(o) == nil {
				return o, m[1], nil
			}
		}
		return "", "", err
	}
	a.mu.Lock()
	a.newest = r
	a.mu.Unlock()
	p, err := a.download(ctx, r, func(f float64) { a.say("Downloading Minecraft server "+r.Version, 2+f*58) })
	return p, r.Version, err
}

type newServer struct {
	Name, Icon, PNG, Mode, Difficulty, Seed string
	InviteOnly                              bool
	Invites                                 []string
	From, World                             string // new, pc, backup
}

func (a *App) create(ctx context.Context, n newServer) (string, error) {
	st := a.settings()
	name, err := cleanTitle(n.Name)
	if err != nil {
		return "", err
	}
	mode, err := check("gamemode", n.Mode)
	if err != nil {
		return "", err
	}
	diff, err := check("difficulty", n.Difficulty)
	if err != nil {
		return "", err
	}
	zipPath, ver, err := a.getServerZip(ctx)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(st.Folder, 0o755); err != nil {
		return "", err
	}
	tmp := filepath.Join(st.Folder, ".making-"+newID())
	defer os.RemoveAll(tmp)
	if err := install(ctx, zipPath, tmp, func(f float64) { a.say("Building your server", 60+f*25) }); err != nil {
		return "", err
	}
	port, lan := strconv.Itoa(a.freePort()), !a.lanTaken("") && a.pf.LanFree()
	s := Server{Meta: Meta{ID: newID(), Name: name, Icon: n.Icon, Version: ver, Created: time.Now().UnixMilli(), Friends: []Friend{}}, Dir: tmp}
	p, err := s.props()
	if err != nil {
		return "", err
	}
	world := folderName(name, "My World")
	for _, kv := range [][2]string{{"server-name", name}, {"level-name", world}, {"level-seed", seed(n.Seed)}, {"gamemode", mode}, {"difficulty", diff},
		{"transport", "nethernet"}, {"server-port", port}, {"server-udp-ports", port}, {"enable-lan-visibility", strconv.FormatBool(lan)},
		{"allow-list", strconv.FormatBool(n.InviteOnly)}, {"online-mode", "true"}} {
		p.Set(kv[0], kv[1])
	}
	if err := p.Save(); err != nil {
		return "", err
	}
	for _, i := range n.Invites {
		if strings.TrimSpace(i) != "" {
			if err := s.invite(i); err != nil {
				return "", err
			}
		}
	}
	if png, err := base64.StdEncoding.DecodeString(n.PNG); err == nil && len(png) > 0 {
		if err := s.setIcon(png); err != nil {
			return "", err
		}
	}
	if err := writeJSON(filepath.Join(tmp, metaName), s.Meta); err != nil {
		return "", err
	}
	if n.From == "pc" || n.From == "backup" {
		if err := a.importWorld(ctx, s, n.From, n.World); err != nil {
			return "", err
		}
	}
	dst := filepath.Join(st.Folder, freeName(st.Folder, folderName(name, "Server")))
	if err := os.Rename(tmp, dst); err != nil {
		return "", err
	}
	a.pf.FolderIcon(dst)
	return s.ID, nil
}

func seed(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 60 {
		s = s[:60]
	}
	return s
}

// importWorld copies a world in and makes it the current one.
func (a *App) importWorld(ctx context.Context, s Server, from, id string) error {
	var b *engine.Backup
	if from == "pc" {
		_, ws := engine.Scan(a.pf.Paths(), nil)
		for _, w := range ws {
			if w.ID == id && w.Edition == engine.Bedrock {
				tmp := filepath.Join(a.pf.DataDir(), "import-"+newID())
				defer os.RemoveAll(tmp)
				var err error
				// Going through a backup brings the world's add-ons along too.
				if b, err = engine.BackupWorld(ctx, w, tmp, "manual", func(d, t int64) { a.say("Copying "+w.Name, 85+7*float64(d)/float64(t+1)) }); err != nil {
					return err
				}
			}
		}
	} else {
		for _, x := range engine.ListBackups(a.backupDir()) {
			if x.ID == id && x.Edition == engine.Bedrock {
				x := x
				b = &x
			}
		}
	}
	if b == nil {
		return errors.New("that world is no longer there")
	}
	c := *b
	c.Folder = freeName(s.worldsDir(), folderName(b.Name, "My World"))
	if _, err := engine.Restore(ctx, a.pf.Paths(), c, s.place(), "copy", a.backupDir(), func(d, t int64) { a.say("Copying "+b.Name, 92+7*float64(d)/float64(t+1)) }); err != nil {
		return err
	}
	return s.useWorld(c.Folder, "")
}

func (s Server) useWorld(folder, sd string) error {
	p, err := s.props()
	if err != nil {
		return err
	}
	p.Set("level-name", folder)
	p.Set("level-seed", sd)
	return p.Save()
}

func (a *App) update(ctx context.Context, s Server) error {
	zipPath, ver, err := a.getServerZip(ctx)
	if err != nil {
		return err
	}
	if a.settings().AutoBackup {
		if _, err := a.world(s); err == nil {
			a.say("Backing up the world first", 60)
			if err := a.backup(ctx, s, "scheduled", func(d, t int64) { a.say("Backing up the world first", 60+15*float64(d)/float64(t+1)) }); err != nil {
				return err
			}
		}
	}
	if a.proc(s.ID).active() {
		return errors.New("stop the server before updating it")
	}
	if err := a.change(s.ID, func(m *Meta) { m.Broken = true }); err != nil {
		return err
	}
	// Not cancellable from here: half an update can't run.
	if err := install(context.WithoutCancel(ctx), zipPath, s.Dir, func(f float64) { a.say("Updating to "+ver, 75+f*24) }); err != nil {
		return err
	}
	if p, err := s.props(); err == nil {
		if v, ok := p.Get("transport"); newer(ver, "1.26.59") && (!ok || v != "nethernet") {
			p.Set("transport", "nethernet")
			p.Save()
		}
	}
	return a.change(s.ID, func(m *Meta) { m.Broken, m.Version = false, ver })
}

func (a *App) needsUpdate(s Server, newest string) bool {
	return s.Broken || !isFile(filepath.Join(s.Dir, serverExe)) || (newest != "" && newer(newest, s.Version))
}

// renew updates a server. If it is on, it is stopped safely first and started again afterwards.
func (a *App) renew(ctx context.Context, s Server) error {
	wasOn := a.proc(s.ID).active()
	if wasOn {
		// Download while people can still play, so they are away for as short as possible.
		if _, _, err := a.getServerZip(ctx); err != nil {
			return err
		}
		a.say("Saving the world and stopping "+s.Name, 60)
		if err := a.stop(s.ID, 60*time.Second); err != nil {
			return err
		}
	}
	err := a.update(ctx, s)
	if !wasOn {
		return err
	}
	t, e := a.server(s.ID)
	if e != nil || t.Broken {
		return err
	}
	a.say("Starting "+s.Name+" again", 97)
	if e := a.play(context.WithoutCancel(ctx), t); err == nil {
		err = e
	}
	return err
}

func (a *App) startServerJob(s Server) error {
	return a.startJob("Getting ready", func(ctx context.Context) (string, error) { return s.ID, a.play(ctx, s) })
}

// play is the big green button: back up, update if needed, then start.
func (a *App) play(ctx context.Context, s Server) error {
	st := a.settings()
	if a.proc(s.ID).active() {
		return errors.New("this server is already on")
	}
	a.mu.Lock()
	n := a.newest
	a.mu.Unlock()
	if s.Broken || !isFile(filepath.Join(s.Dir, serverExe)) || (st.AutoUpdate && n.Version != "" && s.Version != "" && newer(n.Version, s.Version)) {
		if err := a.update(ctx, s); err != nil {
			if t, e := a.server(s.ID); e != nil || t.Broken || ctx.Err() != nil {
				return err // otherwise the old version still works, so carry on with it
			}
		}
	} else if st.AutoBackup {
		if w, err := a.world(s); err == nil && a.changed(w) {
			a.say("Backing up the world first", 30)
			if err := a.backup(ctx, s, "scheduled", func(d, t int64) { a.say("Backing up the world first", 90*float64(d)/float64(t+1)) }); err != nil {
				return fmt.Errorf("the world couldn't be backed up, so the server wasn't started: %w", err)
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	s, err := a.server(s.ID)
	if err != nil {
		return err
	}
	a.say("Starting", 97)
	if err := a.start(s); err != nil {
		return err
	}
	a.setWanted(s.ID, true)
	p := a.proc(s.ID)
	for i := 0; i < 1200; i++ { // big worlds can take a while; after 2 minutes the page keeps watching instead
		p.mu.Lock()
		state, why := p.state, p.problem
		p.mu.Unlock()
		switch state {
		case "running", "stopping", "stopped":
			return nil
		case "crashed":
			return errors.New(why)
		}
		time.Sleep(100 * time.Millisecond)
	}
	return nil
}

func (a *App) changed(w engine.World) bool {
	fp, err := engine.Fingerprint(w)
	if err != nil {
		return true
	}
	for _, b := range engine.ListBackups(a.backupDir()) { // newest first
		if b.Key == w.Key {
			return b.Fingerprint != fp
		}
	}
	return true
}

// ------------------------------------------------------------ pages

type view struct {
	Server
	ProcState
	Mode       string `json:"mode"`
	Difficulty string `json:"difficulty"`
	Max        string `json:"max"`
	Port       string `json:"port"`
	Lan        bool   `json:"lan"`
	InviteOnly bool   `json:"inviteOnly"`
	Invited    int    `json:"invited"`
	Cheats     bool   `json:"cheats"`
	World      string `json:"world"`
	Update     string `json:"update"`
	Picture    int64  `json:"picture"`
}

func (a *App) view(s Server) view {
	v := view{Server: s, ProcState: ProcState{State: "stopped", Players: []Friend{}, Rules: map[string]string{}}, Invited: len(s.invites()), World: s.level()}
	if pr, err := s.props(); err == nil {
		v.Mode, v.Difficulty, v.Max, v.Port = pr.Value("gamemode"), pr.Value("difficulty"), pr.Value("max-players"), pr.Value("server-port")
		v.Lan, v.InviteOnly, v.Cheats = pr.Value("enable-lan-visibility") == "true", pr.Value("allow-list") == "true", pr.Value("allow-cheats") == "true"
		if p := a.proc(s.ID); p != nil {
			p.mu.Lock()
			v.State, v.Problem, v.Since = p.state, p.problem, p.started.UnixMilli()
			v.Players = append(v.Players, p.players...)
			for k, x := range p.rules {
				v.Rules[k] = x
			}
			v.Restart = p.state == "running" && p.props != pr.text()
			p.mu.Unlock()
		}
	}
	if i, err := os.Stat(filepath.Join(s.Dir, "icon.png")); err == nil {
		v.Picture = i.ModTime().UnixMilli()
	}
	a.mu.Lock()
	if n := a.newest.Version; n != "" && newer(n, s.Version) {
		v.Update = n
	}
	a.mu.Unlock()
	return v
}

// addresses lists this PC's home network address first, then a Tailscale one if there is one.
func addresses() (home []string, tail string) {
	home = []string{}
	if c, err := net.Dial("udp4", "8.8.8.8:53"); err == nil { // picks the route only; sends nothing
		if ip := c.LocalAddr().(*net.UDPAddr).IP; ip.IsPrivate() {
			home = append(home, ip.String())
		}
		c.Close()
	}
	cg := netip.MustParsePrefix("100.64.0.0/10")
	l, _ := net.InterfaceAddrs()
	for _, x := range l {
		n, ok := x.(*net.IPNet)
		if !ok || n.IP.To4() == nil {
			continue
		}
		ip, _ := netip.AddrFromSlice(n.IP.To4())
		if cg.Contains(ip) {
			tail = ip.String()
		} else if ip.IsPrivate() && len(home) == 0 {
			home = append(home, ip.String())
		}
	}
	return
}

func reply(w http.ResponseWriter, v any, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if err != nil {
		w.WriteHeader(400)
		json.NewEncoder(w).Encode(map[string]string{"error": friendly(err)})
		return
	}
	if v == nil {
		v = map[string]bool{"ok": true}
	}
	json.NewEncoder(w).Encode(v)
}

type body struct {
	Password                                                                          string
	ID, Name, XUID, Level, Do, Value, Text, From, World, Seed, Icon, PNG, Path, Title string
	On                                                                                bool
	New                                                                               newServer
	Values                                                                            map[string]string
	Settings                                                                          Settings
}

// api has every action. The app's window and the remote server each put their own guard in front of it.
func (a *App) api() *http.ServeMux {
	m := http.NewServeMux()
	get := func(path string, f func(r *http.Request) (any, error)) {
		m.HandleFunc("GET /api/"+path, func(w http.ResponseWriter, r *http.Request) { v, err := f(r); reply(w, v, err) })
	}
	post := func(path string, f func(b body) (any, error)) {
		m.HandleFunc("POST /api/"+path, func(w http.ResponseWriter, r *http.Request) {
			var b body
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20)).Decode(&b); err != nil {
				reply(w, nil, errors.New("bad request"))
				return
			}
			v, err := f(b)
			reply(w, v, err)
		})
	}
	// on adds the server lookup that most actions need.
	on := func(path string, f func(s Server, b body) (any, error)) {
		post(path, func(b body) (any, error) {
			s, err := a.server(b.ID)
			if err != nil {
				return nil, err
			}
			return f(s, b)
		})
	}
	stopped := func(s Server) error {
		if a.proc(s.ID).active() {
			return errors.New("stop the server first")
		}
		if a.busy() {
			return errors.New("World Builder is still busy. Wait a moment")
		}
		return nil
	}
	tell := func(s Server, cmds ...string) {
		if p := a.proc(s.ID); p.active() {
			for _, c := range cmds {
				p.send(c)
			}
		}
	}

	get("state", func(*http.Request) (any, error) {
		l := []view{}
		for _, s := range a.servers() {
			l = append(l, a.view(s))
		}
		home, tail := addresses()
		a.mu.Lock()
		job, n := a.job, a.newest.Version
		a.mu.Unlock()
		return map[string]any{"version": version, "servers": l, "settings": a.settings(), "home": home, "tailscale": tail, "job": job, "newest": n, "installed": a.pf.Installed(), "backupDir": a.backupDir()}, nil
	})
	get("job", func(*http.Request) (any, error) {
		a.mu.Lock()
		defer a.mu.Unlock()
		return a.job, nil
	})
	get("fields", func(*http.Request) (any, error) { return fields, nil })
	get("server/{id}", func(r *http.Request) (any, error) {
		s, err := a.server(r.PathValue("id"))
		if err != nil {
			return nil, err
		}
		p, err := s.props()
		if err != nil {
			return nil, err
		}
		vals := map[string]string{}
		extra := p.Extra()
		show := []Field{}
		for _, f := range extra {
			switch f.Key {
			case "server-name", "level-name", "level-seed":
			default:
				show = append(show, f)
				vals[f.Key] = f.Default
			}
		}
		for _, f := range fields {
			vals[f.Key] = p.Value(f.Key)
		}
		return map[string]any{"values": vals, "extra": show, "invites": s.invites(), "permissions": s.permissions(), "packs": s.packs()}, nil
	})
	get("log/{id}", func(r *http.Request) (any, error) {
		after, _ := strconv.Atoi(r.URL.Query().Get("after"))
		p := a.proc(r.PathValue("id"))
		if p == nil {
			return map[string]any{"seq": 0, "lines": []string{}}, nil
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		n := p.seq - after
		if n < 0 || n > len(p.log) {
			n = len(p.log)
		}
		return map[string]any{"seq": p.seq, "lines": append([]string{}, p.log[len(p.log)-n:]...)}, nil
	})
	get("worlds/{id}", func(r *http.Request) (any, error) {
		s, err := a.server(r.PathValue("id"))
		if err != nil {
			return nil, err
		}
		ws := []engine.World{}
		es, _ := os.ReadDir(s.worldsDir())
		for _, e := range es {
			d := filepath.Join(s.worldsDir(), e.Name())
			if e.IsDir() && isFile(filepath.Join(d, "level.dat")) {
				ws = append(ws, engine.ReadWorld(a.pf.Paths(), s.place(), d))
			}
		}
		bs := []engine.Backup{}
		if w, err := a.world(s); err == nil {
			for _, b := range engine.ListBackups(a.backupDir()) {
				if b.Key == w.Key {
					bs = append(bs, b)
				}
			}
		}
		return map[string]any{"current": s.level(), "worlds": ws, "backups": bs}, nil
	})
	get("sources", func(*http.Request) (any, error) {
		_, all := engine.Scan(a.pf.Paths(), nil)
		ws := []engine.World{}
		for _, w := range all {
			if w.Edition == engine.Bedrock {
				ws = append(ws, w)
			}
		}
		bs, seen := []engine.Backup{}, map[string]bool{}
		for _, b := range engine.ListBackups(a.backupDir()) {
			if b.Edition == engine.Bedrock && !seen[b.Key] {
				seen[b.Key] = true
				bs = append(bs, b)
			}
		}
		return map[string]any{"worlds": ws, "backups": bs}, nil
	})
	m.HandleFunc("GET /api/icon/{id}", func(w http.ResponseWriter, r *http.Request) {
		s, err := a.server(r.PathValue("id"))
		b, e := os.ReadFile(filepath.Join(s.Dir, "icon.png"))
		if err != nil || e != nil {
			w.WriteHeader(404)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Write(b)
	})

	post("agree", func(b body) (any, error) {
		st := a.settings()
		st.Agreed = true
		return nil, a.saveSettings(st)
	})
	post("create", func(b body) (any, error) {
		if !a.settings().Agreed {
			return nil, errors.New("a grown-up has to agree to Minecraft's rules first")
		}
		if _, err := cleanTitle(b.New.Name); err != nil {
			return nil, err
		}
		for _, i := range b.New.Invites {
			if _, err := cleanTag(i); strings.TrimSpace(i) != "" && err != nil {
				return nil, err
			}
		}
		return nil, a.startJob("Getting ready", func(ctx context.Context) (string, error) { return a.create(ctx, b.New) })
	})
	post("add-existing", func(b body) (any, error) {
		d := filepath.Clean(b.Path)
		if !filepath.IsAbs(d) || !isFile(filepath.Join(d, serverExe)) {
			return nil, errors.New("that folder has no " + serverExe + " in it")
		}
		for _, s := range a.servers() {
			if strings.EqualFold(s.Dir, d) {
				return nil, errors.New("that server is already here")
			}
		}
		if !a.settings().Agreed {
			return nil, errors.New("a grown-up has to agree to Minecraft's rules first")
		}
		p, err := loadProps(filepath.Join(d, "server.properties"))
		if err != nil {
			return nil, err
		}
		var mt Meta
		if readJSON(filepath.Join(d, metaName), &mt) != nil || mt.ID == "" {
			name, err := cleanTitle(p.Value("server-name"))
			if err != nil || name == "Dedicated Server" {
				if name, err = cleanTitle(filepath.Base(d)); err != nil {
					name = "My Server"
				}
			}
			// Unknown version: 0 makes the first Play bring it up to date.
			mt = Meta{ID: newID(), Name: name, Icon: "castle", Version: "0", Created: time.Now().UnixMilli(), Friends: []Friend{}, Identity: isFile(filepath.Join(d, "keys", "server_identity_key.pem"))}
			if err := writeJSON(filepath.Join(d, metaName), mt); err != nil {
				return nil, err
			}
		}
		st := a.settings()
		st.Added = append(st.Added, d)
		return map[string]string{"id": mt.ID}, a.saveSettings(st)
	})
	on("play", func(s Server, b body) (any, error) {
		return nil, a.startServerJob(s)
	})
	on("stop", func(s Server, b body) (any, error) {
		a.setWanted(s.ID, false)
		return nil, a.stop(s.ID, 60*time.Second)
	})
	post("check-updates", func(body) (any, error) {
		r, err := latest(context.Background())
		if err != nil {
			return nil, err
		}
		a.mu.Lock()
		a.newest = r
		a.mu.Unlock()
		n := 0
		for _, s := range a.servers() {
			if a.needsUpdate(s, r.Version) {
				n++
			}
		}
		return map[string]any{"version": r.Version, "count": n}, nil
	})
	on("update", func(s Server, b body) (any, error) {
		return nil, a.startJob("Getting ready", func(ctx context.Context) (string, error) { return s.ID, a.renew(ctx, s) })
	})
	post("update-all", func(body) (any, error) {
		return nil, a.startJob("Getting ready", func(ctx context.Context) (string, error) {
			a.mu.Lock()
			n := a.newest.Version
			a.mu.Unlock()
			var bad []string
			for _, s := range a.servers() {
				if err := ctx.Err(); err != nil {
					return "", err
				}
				if a.needsUpdate(s, n) {
					if err := a.renew(ctx, s); err != nil {
						if ctx.Err() != nil {
							return "", ctx.Err()
						}
						bad = append(bad, s.Name+": "+friendly(err))
					}
				}
			}
			if len(bad) > 0 {
				return "", errors.New(strings.Join(bad, " "))
			}
			return "", nil
		})
	})
	on("backup", func(s Server, b body) (any, error) {
		return nil, a.startJob("Saving a backup", func(ctx context.Context) (string, error) {
			return s.ID, a.backup(ctx, s, "manual", func(d, t int64) { a.say("Saving a backup", 100*float64(d)/float64(t+1)) })
		})
	})
	on("rewind", func(s Server, b body) (any, error) {
		if err := stopped(s); err != nil {
			return nil, err
		}
		w, err := a.world(s)
		if err != nil {
			return nil, err
		}
		for _, x := range engine.ListBackups(a.backupDir()) {
			if x.ID == b.World && x.Key == w.Key {
				x.Folder = w.Folder
				return nil, a.startJob("Going back in time", func(ctx context.Context) (string, error) {
					_, err := engine.Restore(ctx, a.pf.Paths(), x, s.place(), "replace", a.backupDir(), func(d, t int64) { a.say("Going back in time", 100*float64(d)/float64(t+1)) })
					return s.ID, err
				})
			}
		}
		return nil, errors.New("that backup is no longer there")
	})
	on("world", func(s Server, b body) (any, error) {
		if err := stopped(s); err != nil {
			return nil, err
		}
		switch b.Do {
		case "use":
			if b.World != filepath.Base(b.World) || !isDir(filepath.Join(s.worldsDir(), b.World)) {
				return nil, errors.New("that world is no longer there")
			}
			return nil, s.useWorld(b.World, "")
		case "new":
			name, err := cleanTitle(b.Name)
			if err != nil {
				return nil, errors.New("give the world a name")
			}
			return nil, s.useWorld(freeName(s.worldsDir(), folderName(name, "My World")), seed(b.Seed))
		case "import":
			return nil, a.startJob("Copying the world", func(ctx context.Context) (string, error) { return s.ID, a.importWorld(ctx, s, b.From, b.World) })
		}
		return nil, errors.New("bad request")
	})
	on("settings", func(s Server, b body) (any, error) {
		p, err := s.props()
		if err != nil {
			return nil, err
		}
		clean := map[string]string{}
		for k, v := range b.Values {
			c, err := check(k, v)
			if err != nil {
				return nil, err
			}
			clean[k] = c
		}
		if port, ok := clean["server-port"]; ok && port != p.Value("server-port") {
			for _, o := range a.servers() {
				if op, err := o.props(); err == nil && o.ID != s.ID && op.Value("server-port") == port {
					return nil, fmt.Errorf("%s already uses port %s", o.Name, port)
				}
			}
			if u, ok := clean["server-udp-ports"]; !ok || u == p.Value("server-udp-ports") {
				if p.Value("server-udp-ports") == p.Value("server-port") {
					clean["server-udp-ports"] = port
				}
			}
		}
		for k, v := range clean {
			if old, ok := p.Get(k); ok && old == v || !ok && v == p.Value(k) {
				continue
			}
			p.Set(k, v)
		}
		if err := p.Save(); err != nil {
			return nil, err
		}
		if v, ok := clean["allow-list"]; ok {
			tell(s, map[string]string{"true": "allowlist on", "false": "allowlist off"}[v])
		}
		return nil, nil
	})
	on("look", func(s Server, b body) (any, error) {
		name, err := cleanTitle(b.Name)
		if err != nil {
			return nil, err
		}
		if b.PNG != "" {
			png, err := base64.StdEncoding.DecodeString(b.PNG)
			if err != nil {
				return nil, errors.New("that picture can't be used")
			}
			if err := s.setIcon(png); err != nil {
				return nil, err
			}
			a.pf.FolderIcon(s.Dir)
		}
		if name != s.Name {
			p, err := s.props()
			if err != nil {
				return nil, err
			}
			p.Set("server-name", name)
			if err := p.Save(); err != nil {
				return nil, err
			}
		}
		return nil, a.change(s.ID, func(m *Meta) {
			m.Name = name
			if b.Icon != "" {
				m.Icon = b.Icon
			}
		})
	})
	on("invite", func(s Server, b body) (any, error) {
		if b.On {
			if err := s.invite(b.Name); err != nil {
				return nil, err
			}
			tell(s, "allowlist reload")
			return nil, nil
		}
		if err := s.uninvite(b.Name); err != nil {
			return nil, err
		}
		tell(s, "allowlist reload")
		return nil, nil
	})
	on("permission", func(s Server, b body) (any, error) {
		if err := s.setPermission(b.XUID, b.Level); err != nil {
			return nil, err
		}
		tell(s, "permission reload")
		return nil, nil
	})
	on("player", func(s Server, b body) (any, error) {
		n, err := cleanTag(b.Name)
		if err != nil {
			return nil, err
		}
		q := `"` + n + `"`
		p := a.proc(s.ID)
		if !p.active() {
			return nil, errors.New("start the server first")
		}
		switch b.Do {
		case "kick":
			return nil, p.send("kick " + q)
		case "survival", "creative", "adventure", "spectator":
			return nil, p.send("gamemode " + b.Do + " " + q)
		case "heal":
			if err := p.send("effect " + q + " instant_health 1 10 true"); err != nil {
				return nil, err
			}
			return nil, p.send("effect " + q + " saturation 1 10 true")
		}
		return nil, errors.New("bad request")
	})
	on("command", func(s Server, b body) (any, error) {
		p := a.proc(s.ID)
		if p == nil {
			return nil, errors.New("start the server first")
		}
		t := strings.TrimPrefix(strings.TrimSpace(b.Text), "/")
		if t == "stop" {
			a.setWanted(s.ID, false)
			return nil, a.stop(s.ID, 60*time.Second)
		}
		if err := p.send(t); err != nil {
			return nil, err
		}
		if strings.HasPrefix(t, "gamerule ") {
			f := strings.Fields(t)
			if len(f) == 3 {
				p.mu.Lock()
				p.rules[strings.ToLower(f[1])] = f[2]
				p.mu.Unlock()
			}
		}
		return nil, nil
	})
	on("pack", func(s Server, b body) (any, error) {
		if err := stopped(s); err != nil {
			return nil, err
		}
		if b.Do == "remove" {
			return nil, s.removePack(b.World)
		}
		return nil, s.switchPack(b.World, b.On)
	})
	on("delete", func(s Server, b body) (any, error) {
		if err := stopped(s); err != nil {
			return nil, err
		}
		return nil, a.remove(s)
	})
	on("allow", func(s Server, b body) (any, error) {
		if err := a.pf.Allow(s.Dir); err != nil {
			return nil, err
		}
		st := a.settings()
		st.Loopback = true
		a.saveSettings(st)
		return nil, a.change(s.ID, func(m *Meta) { m.Allowed = true })
	})
	on("shortcut", func(s Server, b body) (any, error) {
		if !a.pf.Installed() {
			if err := a.pf.Install(); err != nil {
				return nil, err
			}
		}
		return nil, a.pf.Shortcut(folderName(s.Name, "Minecraft Server"), "--start "+s.ID, filepath.Join(s.Dir, "icon.ico"))
	})
	on("open", func(s Server, b body) (any, error) { return nil, a.pf.Open(s.Dir) })
	on("add-to-game", func(s Server, b body) (any, error) {
		return nil, a.pf.Open("minecraft:?addExternalServer=" + strings.ReplaceAll(folderName(s.Name, "My Server"), " ", "%20") + "%7C127.0.0.1:" + a.view(s).Port)
	})
	// The same for a remote server, whose address the page already knows.
	post("add-remote-to-game", func(b body) (any, error) {
		h, _, err := net.SplitHostPort(b.Path)
		if ad, e := cleanAddress(b.Path); err != nil || e != nil || ad != b.Path {
			return nil, errors.New("bad request")
		}
		_, port, _ := net.SplitHostPort(b.Path)
		return nil, a.pf.Open("minecraft:?addExternalServer=" + strings.ReplaceAll(folderName(b.Name, "My Server"), " ", "%20") + "%7C" + h + ":" + port)
	})
	post("link", func(b body) (any, error) {
		l := map[string]string{"eula": "https://www.minecraft.net/eula", "privacy": "https://go.microsoft.com/fwlink/?LinkId=521839", "download": "https://www.minecraft.net/download/server/bedrock"}[b.Name]
		if l == "" {
			return nil, errors.New("bad request")
		}
		return nil, a.pf.Open(l)
	})
	post("open-backups", func(body) (any, error) {
		if err := os.MkdirAll(a.backupDir(), 0o755); err != nil {
			return nil, err
		}
		return nil, a.pf.Open(a.backupDir())
	})
	post("pick-folder", func(b body) (any, error) {
		p, err := a.pf.PickFolder(b.Title, b.Path)
		return map[string]string{"path": p}, err
	})
	post("app-settings", func(b body) (any, error) {
		st, n := a.settings(), b.Settings
		if n.Keep < 1 || n.Keep > 999 {
			return nil, errors.New("keep between 1 and 999 backups")
		}
		if n.Folder != st.Folder {
			if !filepath.IsAbs(n.Folder) {
				return nil, errors.New("choose a full folder path")
			}
			// Servers already made stay where they are and stay in the list.
			for _, s := range a.servers() {
				if !s.Added {
					st.Added = append(st.Added, s.Dir)
				}
			}
			if err := os.MkdirAll(n.Folder, 0o755); err != nil {
				return nil, err
			}
			st.Folder = n.Folder
		}
		st.AutoUpdate, st.AutoBackup, st.Keep = n.AutoUpdate, n.AutoBackup, n.Keep
		return nil, a.saveSettings(st)
	})
	post("install", func(body) (any, error) { return nil, a.pf.Install() })
	post("cancel", func(body) (any, error) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.cancel != nil {
			a.cancel()
		}
		return nil, nil
	})

	// Files chosen in the window are sent straight to a temporary file.
	m.HandleFunc("POST /api/upload/{kind}/{id}", func(w http.ResponseWriter, r *http.Request) {
		v, err := func() (any, error) {
			tmp := filepath.Join(a.pf.DataDir(), "upload-"+newID())
			defer os.RemoveAll(tmp)
			if err := os.MkdirAll(tmp, 0o755); err != nil {
				return nil, err
			}
			name := r.URL.Query().Get("name")
			file := filepath.Join(tmp, "file.zip")
			f, err := os.Create(file)
			if err != nil {
				return nil, err
			}
			_, err = io.Copy(f, http.MaxBytesReader(w, r.Body, 16<<30))
			if e := f.Close(); err == nil {
				err = e
			}
			if err != nil {
				return nil, err
			}
			if r.PathValue("kind") == "server" {
				ver := zipName.FindStringSubmatch(name)
				if ver == nil || checkServerZip(file) != nil {
					return nil, errors.New("choose the right server zip from minecraft.net, named like bedrock-server-1.26.70.3.zip")
				}
				if err := os.MkdirAll(a.cacheDir(), 0o755); err != nil {
					return nil, err
				}
				return nil, os.Rename(file, filepath.Join(a.cacheDir(), "bedrock-server-"+ver[1]+".zip"))
			}
			s, err := a.server(r.PathValue("id"))
			if err != nil {
				return nil, err
			}
			if err := stopped(s); err != nil {
				return nil, err
			}
			switch r.PathValue("kind") {
			case "pack":
				n, err := s.addPacks(r.Context(), file, filepath.Join(tmp, "x"))
				return map[string]any{"names": n}, err
			case "world":
				return nil, s.addWorldFile(r.Context(), file, filepath.Join(tmp, "x"))
			}
			return nil, errors.New("bad request")
		}()
		reply(w, v, err)
	})

	a.hostRoutes(m, get, post)
	return m
}

func (a *App) handler() http.Handler {
	m := a.api()
	ui, _ := fs.Sub(uiFiles, "ui")
	m.Handle("GET /", http.FileServer(http.FS(ui)))

	// Only the app's own window may talk to it: loopback host, secret cookie, same origin.
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != a.host {
			http.Error(w, "forbidden", 403)
			return
		}
		if t := r.URL.Query().Get("t"); t != "" && t == a.token {
			http.SetCookie(w, &http.Cookie{Name: "wb", Value: a.token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
			http.Redirect(w, r, "/", 302)
			return
		}
		c, err := r.Cookie("wb")
		if err != nil || c.Value != a.token || (r.Method != "GET" && r.Header.Get("Origin") != "http://"+a.host) {
			http.Error(w, "forbidden", 403)
			return
		}
		a.mu.Lock()
		a.lastHit = time.Now()
		a.mu.Unlock()
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'")
		m.ServeHTTP(w, r)
	})
}

// addWorldFile imports a .mcworld or a zipped world folder.
func (s Server) addWorldFile(ctx context.Context, file, tmp string) error {
	if err := unzip(ctx, file, tmp, nil, nil); err != nil {
		return err
	}
	src := tmp
	if !isFile(filepath.Join(src, "level.dat")) {
		es, _ := os.ReadDir(tmp)
		for _, e := range es {
			if d := filepath.Join(tmp, e.Name()); e.IsDir() && isFile(filepath.Join(d, "level.dat")) {
				src = d
			}
		}
	}
	if !isFile(filepath.Join(src, "level.dat")) || !isDir(filepath.Join(src, "db")) {
		return errors.New("that isn't a Bedrock world. Choose a .mcworld file")
	}
	os.Remove(filepath.Join(src, "worldsaver.json"))
	title, _ := os.ReadFile(filepath.Join(src, "levelname.txt"))
	if err := os.MkdirAll(s.worldsDir(), 0o755); err != nil {
		return err
	}
	f := freeName(s.worldsDir(), folderName(string(title), "My World"))
	if err := os.Rename(src, filepath.Join(s.worldsDir(), f)); err != nil {
		if err := os.CopyFS(filepath.Join(s.worldsDir(), f), os.DirFS(src)); err != nil {
			return err
		}
	}
	return s.useWorld(f, "")
}
