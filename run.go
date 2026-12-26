package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"worldbuilder/engine"
)

// Proc is one running server.
type Proc struct {
	mu      sync.Mutex
	id      string
	state   string // starting, running, stopping, stopped, crashed
	in      io.WriteCloser
	cmd     *exec.Cmd
	log     []string
	seq     int
	players []Friend
	rules   map[string]string
	started time.Time
	props   string // settings the server was started with
	problem string
	watch   func(line string) // sees output during a backup
	done    chan struct{}
	saving  sync.Mutex
}

type ProcState struct {
	State   string            `json:"state"`
	Players []Friend          `json:"players"`
	Rules   map[string]string `json:"rules"`
	Since   int64             `json:"since"`
	Problem string            `json:"problem"`
	Restart bool              `json:"restart"` // settings changed since it started
}

func (a *App) proc(id string) *Proc {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.procs[id]
}

func (p *Proc) active() bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.state == "starting" || p.state == "running" || p.state == "stopping"
}

func (p *Proc) add(line string) {
	p.log = append(p.log, line)
	p.seq++
	if len(p.log) > 2000 {
		p.log = p.log[len(p.log)-1500:]
	}
}

func (p *Proc) send(cmd string) error {
	cmd = strings.TrimSpace(strings.NewReplacer("\r", " ", "\n", " ").Replace(cmd))
	if cmd == "" {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.state != "running" && p.state != "stopping" {
		return errors.New("start the server first")
	}
	_, err := io.WriteString(p.in, cmd+"\n")
	return err
}

var (
	stamp      = regexp.MustCompile(`^(?:NO LOG FILE! - )?\[[^\]]*\]\s*`)
	connected  = regexp.MustCompile(`Player connected: (.+?), xuid: (\d*)`)
	left       = regexp.MustCompile(`Player disconnected: (.+?), xuid: (\d*)`)
	ruleLine   = regexp.MustCompile(`\b([A-Za-z]{3,40}) = (true|false|-?\d+)\b`)
	identityOK = "Saved server identity key"
)

// portBusy checks by connecting. Listening instead would make Windows show a firewall question.
func portBusy(port int) bool {
	c, err := net.DialTimeout("tcp4", "127.0.0.1:"+strconv.Itoa(port), 400*time.Millisecond)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

func (a *App) start(s Server) error {
	a.startMu.Lock()
	defer a.startMu.Unlock()
	if a.proc(s.ID).active() {
		return errors.New("this server is already on")
	}
	if s.Broken {
		return errors.New("the last update didn't finish. Choose Update first")
	}
	exe := filepath.Join(s.Dir, serverExe)
	if !isFile(exe) {
		return errors.New("the Minecraft server files are missing. Choose Update to get them again")
	}
	pr, err := s.props()
	if err != nil {
		return err
	}
	port, _ := strconv.Atoi(pr.Value("server-port"))
	for _, id := range a.running() {
		if o, err := a.server(id); err == nil {
			if op, err := o.props(); err == nil && op.Value("server-port") == strconv.Itoa(port) {
				return fmt.Errorf("%s is on and uses the same port. Stop it first, or change the port in Settings", o.Name)
			}
		}
	}
	if portBusy(port) {
		return fmt.Errorf("port %d is already used by another program or server. Stop that one, or change the port in Settings", port)
	}
	c := exec.Command(exe)
	c.Dir = s.Dir
	a.pf.Prepare(c)
	in, err := c.StdinPipe()
	if err != nil {
		return err
	}
	r, w := io.Pipe()
	c.Stdout, c.Stderr = w, w
	p := &Proc{id: s.ID, state: "starting", in: in, cmd: c, rules: map[string]string{}, started: time.Now(), props: pr.text(), done: make(chan struct{}), players: []Friend{}, log: []string{}}
	if err := c.Start(); err != nil {
		return fmt.Errorf("Windows couldn't start the server: %w", err)
	}
	a.pf.Adopt(c)
	a.mu.Lock()
	a.procs[s.ID] = p
	a.mu.Unlock()
	go func() {
		err := c.Wait()
		w.Close()
		p.finish(err)
	}()
	go a.read(p, r)
	return nil
}

func (p *Proc) finish(err error) {
	time.Sleep(100 * time.Millisecond) // let the last lines arrive
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.state == "stopping" {
		p.state = "stopped"
	} else {
		p.state = "crashed"
		if p.problem == "" {
			p.problem = "The server stopped by itself."
			if err != nil && strings.Contains(err.Error(), "0xc0000135") {
				p.problem = "Windows is missing a part the server needs. Install the Microsoft Visual C++ Redistributable (x64), then try again."
			}
		}
	}
	p.players = []Friend{}
	close(p.done)
}

func (a *App) read(p *Proc, r io.Reader) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 16<<20) // "save query" can print one very long line
	for sc.Scan() {
		a.line(p, strings.TrimRight(sc.Text(), "\r"))
	}
	io.Copy(io.Discard, r)
}

func (a *App) line(p *Proc, raw string) {
	text := stamp.ReplaceAllString(raw, "")
	p.mu.Lock()
	watch := p.watch
	shown := raw
	if len(shown) > 1000 {
		shown = shown[:1000] + "…"
	}
	p.add(shown)
	var after []string
	var joined *Friend
	switch {
	case strings.HasPrefix(text, "Server started"):
		if p.state == "starting" {
			p.state = "running"
		}
		after = append(after, "gamerule")
	case connected.MatchString(text):
		m := connected.FindStringSubmatch(text)
		joined = &Friend{m[1], m[2], time.Now().UnixMilli()}
		p.drop(m[1])
		p.players = append(p.players, *joined)
	case left.MatchString(text):
		p.drop(left.FindStringSubmatch(text)[1])
	case strings.Contains(strings.ToLower(text), "port occupied") || strings.Contains(strings.ToLower(text), "address already in use"):
		p.problem = "Another program is using this server's port. Change the port in Settings and try again."
	case strings.Contains(raw, " ERROR]") && p.state == "starting" && p.problem == "":
		p.problem = "The server said: " + text
	default:
		for _, m := range ruleLine.FindAllStringSubmatch(text, -1) {
			p.rules[strings.ToLower(m[1])] = m[2]
		}
	}
	if p.state == "running" {
		p.problem = ""
	}
	id := p.id
	p.mu.Unlock()
	if watch != nil {
		watch(text)
	}
	if strings.HasPrefix(text, "Server started") {
		if s, err := a.server(id); err == nil && !s.Identity {
			after = append(after, "serveridentity save") // or players must trust the server again after each restart
		}
	}
	for _, c := range after {
		p.send(c)
	}
	if strings.Contains(text, identityOK) {
		a.change(id, func(m *Meta) { m.Identity = true })
	}
	if joined != nil && joined.XUID != "" {
		a.change(id, func(m *Meta) {
			l := []Friend{*joined}
			for _, f := range m.Friends {
				if f.XUID != joined.XUID && len(l) < 200 {
					l = append(l, f)
				}
			}
			m.Friends = l
		})
	}
}

func (p *Proc) drop(name string) {
	l := []Friend{}
	for _, x := range p.players {
		if x.Name != name {
			l = append(l, x)
		}
	}
	p.players = l
}

func (a *App) stop(id string, wait time.Duration) error {
	p := a.proc(id)
	if !p.active() {
		return nil
	}
	p.mu.Lock()
	if p.state == "starting" { // it only listens once the world is loaded, but reads the line then
		p.state = "stopping"
		io.WriteString(p.in, "stop\n")
	} else if p.state == "running" {
		p.state = "stopping"
		io.WriteString(p.in, "stop\n")
	}
	p.mu.Unlock()
	select {
	case <-p.done:
		return nil
	case <-time.After(wait):
		p.cmd.Process.Kill()
		select {
		case <-p.done:
			return nil
		case <-time.After(5 * time.Second):
			return errors.New("the server didn't stop")
		}
	}
}

func (a *App) running() []string {
	out := []string{}
	a.mu.Lock()
	l := make([]*Proc, 0, len(a.procs))
	for _, p := range a.procs {
		l = append(l, p)
	}
	a.mu.Unlock()
	for _, p := range l {
		if p.active() {
			out = append(out, p.id)
		}
	}
	sort.Strings(out)
	return out
}

func (a *App) stopAll(wait time.Duration) {
	var g sync.WaitGroup
	for _, id := range a.running() {
		g.Add(1)
		go func() { defer g.Done(); a.stop(id, wait) }()
	}
	g.Wait()
}

// ------------------------------------------------------------ backups

// backupDir is shared with World Saver, so either app can use the other's backups.
func (a *App) backupDir() string {
	var ws struct{ BackupDir string }
	readJSON(filepath.Join(a.pf.Paths().Local, "World Saver", "settings.json"), &ws)
	if ws.BackupDir != "" && filepath.IsAbs(ws.BackupDir) {
		return ws.BackupDir
	}
	return filepath.Join(a.pf.Paths().Documents, "World Saver Backups")
}

func (a *App) world(s Server) (engine.World, error) {
	d, err := s.levelDir()
	if err != nil {
		return engine.World{}, err
	}
	if !isFile(filepath.Join(d, "level.dat")) {
		return engine.World{}, errors.New("this world hasn't been made yet. Start the server once first")
	}
	return engine.ReadWorld(a.pf.Paths(), s.place(), d), nil
}

func (a *App) backup(ctx context.Context, s Server, trigger string, prog engine.Progress) error {
	w, err := a.world(s)
	if err != nil {
		return err
	}
	if p := a.proc(s.ID); p.active() {
		snap := filepath.Join(a.pf.DataDir(), "snapshot-"+s.ID)
		os.RemoveAll(snap)
		defer os.RemoveAll(snap)
		if err := p.snapshot(ctx, s, snap); err != nil {
			return err
		}
		w.Dir = filepath.Join(snap, w.Folder)
	}
	_, err = engine.BackupWorld(ctx, w, a.backupDir(), trigger, prog)
	if err == nil && trigger == "scheduled" {
		engine.Prune(a.backupDir(), w.Key, a.settings().Keep)
	}
	return err
}

// snapshot uses the server's own "save hold" so players can keep playing.
// The server lists each file with the length that is safe to copy.
func (p *Proc) snapshot(ctx context.Context, s Server, dst string) error {
	p.saving.Lock()
	defer p.saving.Unlock()
	list := make(chan string, 1)
	ready := false
	p.mu.Lock()
	p.watch = func(l string) {
		if strings.Contains(l, "Files are now ready to be copied") {
			ready = true
			return
		}
		if ready && strings.Contains(l, ":") && strings.Contains(l, "level.dat") {
			select {
			case list <- l:
			default:
			}
		}
	}
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		p.watch = nil
		p.mu.Unlock()
	}()
	if err := p.send("save hold"); err != nil {
		return err
	}
	defer p.send("save resume")
	deadline := time.After(90 * time.Second)
	for {
		if err := p.send("save query"); err != nil {
			return err
		}
		select {
		case l := <-list:
			return copyListed(ctx, l, s.worldsDir(), dst)
		case <-time.After(time.Second):
		case <-p.done:
			return errors.New("the server stopped during the backup")
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline:
			return errors.New("the server didn't get ready for a backup. Stop it and try again")
		}
	}
}

func copyListed(ctx context.Context, list, from, to string) error {
	for _, e := range strings.Split(list, ", ") {
		i := strings.LastIndex(e, ":")
		if i < 1 {
			continue
		}
		n, err := strconv.ParseInt(strings.TrimSpace(e[i+1:]), 10, 64)
		name := filepath.FromSlash(strings.TrimSpace(e[:i]))
		if err != nil || !filepath.IsLocal(name) {
			return errors.New("the server's list of files couldn't be read")
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		out := filepath.Join(to, name)
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return err
		}
		in, err := os.Open(filepath.Join(from, name))
		if err != nil {
			return err
		}
		f, err := os.Create(out)
		if err != nil {
			in.Close()
			return err
		}
		_, err = io.CopyN(f, in, n)
		in.Close()
		if e := f.Close(); err == nil {
			err = e
		}
		if err != nil {
			return err
		}
	}
	return nil
}
