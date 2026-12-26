package main

// The remote half: World Builder without a window, run in a container.
// It answers the same requests as the app's own page, but over HTTPS and only to people who sign in.

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"worldbuilder/engine"
)

const (
	remotePort = "8765"
	hashRounds = 600000
	sessionAge = 90 * 24 * time.Hour
)

var roles = map[string]int{"kid": 1, "builder": 2, "parent": 3}

type Login struct {
	Name string `json:"name"`
	Role string `json:"role"`
	Salt []byte `json:"salt"`
	Hash []byte `json:"hash"`
}

type Session struct {
	Key     string `json:"key"` // hash of the token; the token itself is never stored
	Name    string `json:"name"`
	Expires int64  `json:"expires"`
}

type loginFile struct {
	Logins   []Login   `json:"logins"`
	Sessions []Session `json:"sessions"`
}

type Logins struct {
	mu    sync.Mutex
	hash  sync.Mutex // one password check at a time, so guessing can't use up the processor
	path  string
	fails map[string][]time.Time
}

func newLogins(dir string) *Logins {
	return &Logins{path: filepath.Join(dir, "logins.json"), fails: map[string][]time.Time{}}
}

// edit reads the file fresh each time, because "set-login" may have changed it from outside.
func (l *Logins) edit(f func(d *loginFile) (bool, error)) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	var d loginFile
	if err := readJSON(l.path, &d); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("the logins can't be read: %w", err)
	}
	save, err := f(&d)
	if err != nil || !save {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(l.path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(l.path+".tmp", b, 0o600); err != nil {
		return err
	}
	return os.Rename(l.path+".tmp", l.path)
}

func hashPassword(pw string, salt []byte) []byte {
	k, err := pbkdf2.Key(sha256.New, pw, salt, hashRounds, 32)
	if err != nil {
		panic(err)
	}
	return k
}

var loginOK = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N} ._-]{0,31}$`)

func (l *Logins) set(name, pw, role string) error {
	name = strings.Join(strings.Fields(name), " ")
	if !loginOK.MatchString(name) {
		return errors.New("use a username of up to 32 letters and numbers")
	}
	if roles[role] == 0 {
		return errors.New("pick what this person may do")
	}
	if n := len([]rune(pw)); n < 8 || n > 200 {
		return errors.New("use a password with at least 8 characters")
	}
	salt := make([]byte, 16)
	rand.Read(salt)
	h := hashPassword(pw, salt)
	return l.edit(func(d *loginFile) (bool, error) {
		for i := range d.Logins {
			if strings.EqualFold(d.Logins[i].Name, name) {
				if d.Logins[i].Role == "parent" && role != "parent" && d.parents() == 1 {
					return false, errors.New("there has to be at least one parent")
				}
				d.Logins[i] = Login{d.Logins[i].Name, role, salt, h}
				d.signOut(d.Logins[i].Name)
				return true, nil
			}
		}
		if len(d.Logins) >= 50 {
			return false, errors.New("that's too many logins")
		}
		d.Logins = append(d.Logins, Login{name, role, salt, h})
		return true, nil
	})
}

func (d *loginFile) parents() (n int) {
	for _, x := range d.Logins {
		if x.Role == "parent" {
			n++
		}
	}
	return
}

func (d *loginFile) signOut(name string) {
	keep := []Session{}
	for _, s := range d.Sessions {
		if s.Name != name {
			keep = append(keep, s)
		}
	}
	d.Sessions = keep
}

func (l *Logins) change(name, role string, remove bool) error {
	return l.edit(func(d *loginFile) (bool, error) {
		for i, x := range d.Logins {
			if x.Name != name {
				continue
			}
			if x.Role == "parent" && (remove || role != "parent") && d.parents() == 1 {
				return false, errors.New("there has to be at least one parent")
			}
			if remove {
				d.Logins = append(d.Logins[:i], d.Logins[i+1:]...)
				d.signOut(name)
				return true, nil
			}
			if roles[role] == 0 {
				return false, errors.New("pick what this person may do")
			}
			d.Logins[i].Role = role
			return true, nil
		}
		return false, errors.New("that login is no longer there")
	})
}

func (l *Logins) list() []map[string]string {
	out := []map[string]string{}
	l.edit(func(d *loginFile) (bool, error) {
		for _, x := range d.Logins {
			out = append(out, map[string]string{"name": x.Name, "role": x.Role})
		}
		return false, nil
	})
	return out
}

func tokenKey(t string) string { h := sha256.Sum256([]byte(t)); return hex.EncodeToString(h[:]) }

var errSlow = errors.New("too many wrong passwords. Wait 5 minutes and try again")

// signIn checks a password and returns a token for later requests.
func (l *Logins) signIn(name, pw, from string) (string, Login, error) {
	l.hash.Lock()
	defer l.hash.Unlock()
	l.mu.Lock()
	recent := []time.Time{}
	for _, t := range l.fails[from] {
		if time.Since(t) < 5*time.Minute {
			recent = append(recent, t)
		}
	}
	l.fails[from] = recent
	l.mu.Unlock()
	if len(recent) >= 6 {
		return "", Login{}, errSlow
	}
	var who Login
	if err := l.edit(func(d *loginFile) (bool, error) {
		for _, x := range d.Logins {
			if strings.EqualFold(x.Name, strings.TrimSpace(name)) {
				who = x
			}
		}
		return false, nil
	}); err != nil {
		return "", Login{}, err
	}
	salt := who.Salt
	if salt == nil {
		salt = make([]byte, 16) // same amount of work for a name that doesn't exist
	}
	if len(pw) > 800 || subtle.ConstantTimeCompare(hashPassword(pw, salt), who.Hash) != 1 {
		l.mu.Lock()
		l.fails[from] = append(l.fails[from], time.Now())
		l.mu.Unlock()
		return "", Login{}, errors.New("that username or password isn't right")
	}
	b := make([]byte, 32)
	rand.Read(b)
	t := hex.EncodeToString(b)
	err := l.edit(func(d *loginFile) (bool, error) {
		now, keep := time.Now(), []Session{}
		for _, s := range d.Sessions {
			if s.Expires > now.Unix() {
				keep = append(keep, s)
			}
		}
		if len(keep) > 300 {
			keep = keep[len(keep)-300:]
		}
		d.Sessions = append(keep, Session{tokenKey(t), who.Name, now.Add(sessionAge).Unix()})
		return true, nil
	})
	l.mu.Lock()
	delete(l.fails, from)
	l.mu.Unlock()
	return t, who, err
}

func (l *Logins) who(token string) (Login, bool) {
	var out Login
	found := false
	if token == "" {
		return out, false
	}
	k := tokenKey(token)
	l.edit(func(d *loginFile) (bool, error) {
		for _, s := range d.Sessions {
			if s.Key == k && s.Expires > time.Now().Unix() {
				for _, x := range d.Logins {
					if x.Name == s.Name {
						out, found = x, true
					}
				}
			}
		}
		return false, nil
	})
	return out, found
}

func (l *Logins) end(token string) {
	k := tokenKey(token)
	l.edit(func(d *loginFile) (bool, error) {
		keep := []Session{}
		for _, s := range d.Sessions {
			if s.Key != k {
				keep = append(keep, s)
			}
		}
		d.Sessions = keep
		return true, nil
	})
}

// ------------------------------------------------------------ who may do what

// Every request a signed-in person can make, and the least role it needs. Anything not listed is refused.
var remoteGet = map[string]string{"state": "kid", "job": "kid", "fields": "kid", "server": "kid", "worlds": "kid", "sources": "kid", "icon": "kid", "me": "kid", "log": "parent", "logins": "parent"}
var remotePost = map[string]string{
	"play": "kid", "stop": "kid", "backup": "kid", "player": "kid", "command": "kid", "update": "kid", "check-updates": "kid", "cancel": "kid",
	"create": "builder", "world": "builder", "rewind": "builder", "pack": "builder", "settings": "builder", "look": "builder", "update-all": "builder", "upload/pack": "builder", "upload/world": "builder",
	"invite": "parent", "permission": "parent", "agree": "parent", "delete": "parent", "app-settings": "parent", "logins": "parent", "upload/server": "parent",
}

var kidCommands = regexp.MustCompile(`^(say [^\r\n]{1,200}|time set (sunrise|day|sunset|night)|weather (clear|rain|thunder)|difficulty (peaceful|easy|normal|hard)|gamerule [a-z]{3,40} (true|false))$`)

// mayDo checks requests whose contents matter, not only their name.
func (a *App) mayDo(role, path string, b body) error {
	if role == "parent" {
		if path == "app-settings" && b.Settings.Folder != a.settings().Folder {
			return errors.New("the server folder can't be changed on a remote server")
		}
		return nil
	}
	parent := errors.New("only a parent can do that")
	switch path {
	case "command":
		if !kidCommands.MatchString(strings.TrimSpace(b.Text)) {
			return parent
		}
	case "player":
		if role == "kid" && b.Do == "kick" {
			return parent
		}
	case "create":
		if !b.New.InviteOnly {
			return errors.New("only a parent can open a server to everyone")
		}
	case "settings":
		for k := range b.Values {
			ok := false
			for _, f := range fields {
				ok = ok || f.Key == k && (f.Group == "game" || f.Group == "speed")
			}
			if !ok {
				return parent
			}
		}
	}
	return nil
}

func deny(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]any{"error": msg, "login": code == 401})
}

func homeAddress(remote string) (string, bool) {
	ap, err := netip.ParseAddrPort(remote)
	if err != nil {
		return "", false
	}
	ip := ap.Addr().Unmap().WithZone("")
	return ip.String(), ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast()
}

func (a *App) remoteHandler(l *Logins) http.Handler {
	api := a.api()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		from, ok := homeAddress(r.RemoteAddr)
		if !ok {
			deny(w, 403, "World Builder only answers on the home network.")
			return
		}
		if r.Header.Get("Origin") != "" { // the app never sends this; a web page would
			deny(w, 403, "Use the World Builder app.")
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		switch r.Method + " " + r.URL.Path {
		case "GET /hello":
			reply(w, map[string]string{"app": "World Builder Remote", "version": version}, nil)
			return
		case "POST /login":
			var b struct{ Name, Password string }
			if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&b) != nil {
				deny(w, 400, "Bad request.")
				return
			}
			t, u, err := l.signIn(b.Name, b.Password, from)
			if err != nil {
				fmt.Printf("Sign-in refused for %q from %s\n", b.Name, from)
				deny(w, 403, friendly(err))
				return
			}
			fmt.Printf("%s signed in from %s\n", u.Name, from)
			reply(w, map[string]string{"token": t, "name": u.Name, "role": u.Role}, nil)
			return
		}
		u, ok := l.who(token)
		if !ok {
			deny(w, 401, "Please sign in again.")
			return
		}
		if r.Method == "POST" && r.URL.Path == "/logout" {
			l.end(token)
			reply(w, nil, nil)
			return
		}
		path, ok := strings.CutPrefix(r.URL.Path, "/api/")
		if !ok {
			deny(w, 404, "Not found.")
			return
		}
		name := strings.SplitN(path, "/", 2)[0]
		if name == "upload" {
			name = strings.Join(strings.SplitN(path, "/", 3)[:min(2, strings.Count(path, "/")+1)], "/")
		}
		need := ""
		if r.Method == "GET" {
			need = remoteGet[name]
		} else if r.Method == "POST" {
			need = remotePost[name]
		}
		if need == "" {
			deny(w, 404, "That only works on the PC itself.")
			return
		}
		if roles[u.Role] < roles[need] {
			deny(w, 403, "Only a parent can do that.")
			return
		}
		if path == "me" {
			reply(w, map[string]string{"name": u.Name, "role": u.Role}, nil)
			return
		}
		if r.Method == "POST" && !strings.HasPrefix(name, "upload/") {
			var b body
			if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20)).Decode(&b) != nil {
				deny(w, 400, "Bad request.")
				return
			}
			if err := a.mayDo(u.Role, path, b); err != nil {
				deny(w, 403, friendly(err))
				return
			}
			if path == "logins" {
				var err error
				switch b.Do {
				case "set":
					err = l.set(b.Name, b.Password, b.Level)
				case "role":
					err = l.change(b.Name, b.Level, false)
				case "remove":
					if b.Name == u.Name {
						err = errors.New("you can't remove the login you're using")
					} else {
						err = l.change(b.Name, "", true)
					}
				default:
					err = errors.New("bad request")
				}
				reply(w, nil, err)
				return
			}
			b.Password = ""
			// Pass on exactly what was checked.
			x, _ := json.Marshal(b)
			r.Body, r.ContentLength = io.NopCloser(bytes.NewReader(x)), int64(len(x))
		}
		if path == "logins" {
			reply(w, l.list(), nil)
			return
		}
		api.ServeHTTP(w, r)
	})
}

// ------------------------------------------------------------ certificate

// certificate makes the server's own certificate once and keeps it, so the app can recognise the server.
func certificate(dir string) (tls.Certificate, error) {
	cf, kf := filepath.Join(dir, "tls.crt"), filepath.Join(dir, "tls.key")
	if c, err := tls.LoadX509KeyPair(cf, kf); err == nil {
		return c, nil
	} else if isFile(cf) || isFile(kf) {
		return c, fmt.Errorf("the certificate in %s can't be read: %w", dir, err)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	n, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	t := &x509.Certificate{SerialNumber: n, Subject: pkix.Name{CommonName: "World Builder Remote"}, DNSNames: []string{"worldbuilder"},
		NotBefore: time.Now().Add(-24 * time.Hour), NotAfter: time.Now().AddDate(30, 0, 0), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, t, t, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, err
	}
	kb, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return tls.Certificate{}, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return tls.Certificate{}, err
	}
	if err := os.WriteFile(kf, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: kb}), 0o600); err != nil {
		return tls.Certificate{}, err
	}
	if err := os.WriteFile(cf, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644); err != nil {
		return tls.Certificate{}, err
	}
	return tls.LoadX509KeyPair(cf, kf)
}

func pinOf(der []byte) string { h := sha256.Sum256(der); return hex.EncodeToString(h[:]) }

// securityCode is the short form people compare by eye.
func securityCode(pin string) string {
	p := strings.ToUpper(pin)
	return p[0:4] + "-" + p[4:8] + "-" + p[8:12] + "-" + p[12:16]
}

// ------------------------------------------------------------ running by itself

func (a *App) setWanted(id string, on bool) { a.change(id, func(m *Meta) { m.Wanted = on }) }

// caretaker looks after servers that stay on for weeks: it brings back the ones that were on before a
// restart, backs up worlds once a day, and updates servers while nobody is playing.
func (a *App) caretaker() {
	for _, s := range a.servers() {
		if !s.Wanted {
			continue
		}
		fmt.Println("Starting", s.Name)
		for a.startServerJob(s) != nil {
			time.Sleep(time.Second)
		}
		for a.busy() {
			time.Sleep(200 * time.Millisecond)
		}
	}
	for {
		time.Sleep(20 * time.Minute)
		st := a.settings()
		a.mu.Lock()
		newest := a.newest.Version
		a.mu.Unlock()
		for _, id := range a.running() {
			s, err := a.server(id)
			if err != nil || a.busy() {
				continue
			}
			v := a.view(s)
			if st.AutoUpdate && v.State == "running" && len(v.Players) == 0 && a.needsUpdate(s, newest) {
				a.startJob("Updating "+s.Name, func(ctx context.Context) (string, error) { return s.ID, a.renew(ctx, s) })
			} else if w, err := a.world(s); err == nil && st.AutoBackup && a.backupDue(w) {
				a.startJob("Daily backup of "+s.Name, func(ctx context.Context) (string, error) {
					return s.ID, a.backup(ctx, s, "scheduled", func(d, t int64) { a.say("Daily backup of "+s.Name, 100*float64(d)/float64(t+1)) })
				})
			}
			for a.busy() {
				time.Sleep(time.Second)
			}
		}
	}
}

func (a *App) backupDue(w engine.World) bool {
	for _, b := range engine.ListBackups(a.backupDir()) { // newest first
		if b.Key == w.Key {
			fp, err := engine.Fingerprint(w)
			return time.Since(time.UnixMilli(b.Created)) > 24*time.Hour && (err != nil || fp != b.Fingerprint)
		}
	}
	return true
}

func runRemote(a *App, port string, stop <-chan os.Signal) error {
	dir := a.pf.DataDir()
	l := newLogins(dir)
	if len(l.list()) == 0 {
		name, pw := os.Getenv("WB_USER"), os.Getenv("WB_PASSWORD")
		if name == "" {
			name = "parent"
		}
		made := pw == ""
		if made {
			b := make([]byte, 8)
			rand.Read(b)
			pw = hex.EncodeToString(b)
		}
		if err := l.set(name, pw, "parent"); err != nil {
			return fmt.Errorf("first login: %w", err)
		}
		if made {
			fmt.Printf("First login made. Username: %s  Password: %s\nChange it in World Builder under Logins.\n", name, pw)
		}
	}
	c, err := certificate(dir)
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", ":"+port)
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: a.remoteHandler(l), TLSConfig: &tls.Config{Certificates: []tls.Certificate{c}, MinVersion: tls.VersionTLS13},
		ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 32 << 10}
	home, _ := addresses()
	fmt.Printf("World Builder Remote %s is ready.\nAddress: %s  Port: %s\nSecurity code: %s\n", version, strings.Join(home, ", "), port, securityCode(pinOf(c.Certificate[0])))
	go a.caretaker()
	fail := make(chan error, 1)
	go func() { fail <- srv.ServeTLS(ln, "", "") }()
	select {
	case err := <-fail:
		return err
	case <-stop:
		fmt.Println("Saving worlds and stopping servers")
		srv.Close()
		a.stopAll(75 * time.Second)
		return nil
	}
}
