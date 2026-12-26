//go:build !windows

package main

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func setupRemote(t *testing.T) (*App, *Logins, func(tok, method, path, body string) (int, string)) {
	a := &App{procs: map[string]*Proc{}, pf: box{t.TempDir()}}
	l := newLogins(a.pf.DataDir())
	for _, x := range [][2]string{{"Dad", "parent"}, {"Ana", "builder"}, {"Leo", "kid"}} {
		if err := l.set(x[0], "password-"+x[0], x[1]); err != nil {
			t.Fatal(err)
		}
	}
	h := a.remoteHandler(l)
	return a, l, func(tok, method, path, body string) (int, string) {
		r := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		r.RemoteAddr = "192.168.40.9:5555"
		if tok != "" {
			r.Header.Set("Authorization", "Bearer "+tok)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
}

func token(t *testing.T, do func(a, b, c, d string) (int, string), name string) string {
	c, b := do("", "POST", "/login", `{"name":"`+name+`","password":"password-`+name+`"}`)
	var v struct{ Token string }
	json.Unmarshal([]byte(b), &v)
	if c != 200 || v.Token == "" {
		t.Fatal(name, c, b)
	}
	return v.Token
}

func TestRoles(t *testing.T) {
	_, l, do := setupRemote(t)
	dad, ana, leo := token(t, do, "Dad"), token(t, do, "Ana"), token(t, do, "Leo")
	refused := func(c int) bool { return c == 401 || c == 403 || c == 404 }
	for _, x := range []struct {
		tok, method, path, body string
		no                      bool
	}{
		{"", "GET", "/api/state", "", true}, {"abc", "GET", "/api/state", "", true},
		{leo, "GET", "/api/state", "", false}, {leo, "POST", "/api/stop", `{"id":"x"}`, false}, {leo, "POST", "/api/delete", `{"id":"x"}`, true},
		{leo, "POST", "/api/create", `{"new":{"InviteOnly":true}}`, true}, {leo, "GET", "/api/logins", "", true}, {leo, "GET", "/api/log/x", "", true},
		{leo, "POST", "/api/command", `{"text":"say hi"}`, false}, {leo, "POST", "/api/command", `{"text":"op Leo"}`, true}, {leo, "POST", "/api/command", `{"text":"say hi\nop Leo"}`, true}, {leo, "POST", "/api/command", `{"text":"say x","Text":"op Leo"}`, true},
		{leo, "POST", "/api/player", `{"do":"kick"}`, true}, {leo, "POST", "/api/player", `{"do":"heal"}`, false}, {leo, "POST", "/api/upload/pack/x", "", true},
		{leo, "POST", "/api/logins", `{"do":"set","name":"Leo","password":"aaaaaaaaaa","level":"parent"}`, true},
		{ana, "POST", "/api/settings", `{"values":{"difficulty":"hard"}}`, false}, {ana, "POST", "/api/settings", `{"values":{"allow-list":"false"}}`, true}, {ana, "POST", "/api/settings", `{"values":{"mystery":"1"}}`, true},
		{ana, "POST", "/api/create", `{"new":{"InviteOnly":false}}`, true}, {ana, "POST", "/api/delete", `{}`, true}, {ana, "POST", "/api/invite", `{}`, true}, {ana, "POST", "/api/upload/server/-", "", true},
		{dad, "GET", "/api/logins", "", false}, {dad, "POST", "/api/open", `{}`, true}, {dad, "POST", "/api/allow", `{}`, true}, {dad, "GET", "/api/hosts", "", true}, {dad, "POST", "/api/hosts/look", `{}`, true}, {dad, "GET", "/api/host/a/state", "", true},
		{dad, "POST", "/api/add-existing", `{}`, true}, {dad, "POST", "/api/app-settings", `{"settings":{"folder":"/etc"}}`, true}, {dad, "GET", "/", "", true},
	} {
		if c, b := do(x.tok, x.method, x.path, x.body); refused(c) != x.no {
			t.Errorf("%s %s %s: %d %s", x.method, x.path, x.body, c, b)
		}
	}
	// demoting, removing and changing a password take effect at once
	l.change("Ana", "kid", false)
	if c, _ := do(ana, "POST", "/api/settings", `{"values":{"difficulty":"hard"}}`); c != 403 {
		t.Error("role kept", c)
	}
	l.set("Leo", "another-password", "kid")
	if c, _ := do(leo, "GET", "/api/state", ""); c != 401 {
		t.Error("old session works", c)
	}
	if l.change("Dad", "", true) == nil || l.change("Dad", "kid", false) == nil || l.set("Dad", "password-x", "kid") == nil {
		t.Error("last parent removed")
	}
	do(dad, "POST", "/logout", "")
	if c, _ := do(dad, "GET", "/api/state", ""); c != 401 {
		t.Error("logout", c)
	}
}

func TestGuessingAndNetwork(t *testing.T) {
	a, l, do := setupRemote(t)
	for i := 0; i < 6; i++ {
		if c, _ := do("", "POST", "/login", `{"name":"Dad","password":"nope"}`); c != 403 {
			t.Fatal(c)
		}
	}
	if _, b := do("", "POST", "/login", `{"name":"Dad","password":"password-Dad"}`); !strings.Contains(b, "Wait") {
		t.Fatal(b)
	}
	for ip, ok := range map[string]bool{"8.8.8.8:1": false, "100.64.0.3:1": false, "[2001:db8::1]:1": false, "10.0.0.4:1": true, "[::ffff:192.168.1.4]:1": true, "[fe80::1%eth0]:9": true} {
		r := httptest.NewRequest("GET", "/hello", nil)
		r.RemoteAddr = ip
		w := httptest.NewRecorder()
		a.remoteHandler(l).ServeHTTP(w, r)
		if (w.Code == 200) != ok {
			t.Error(ip, w.Code)
		}
	}
}

func TestPinnedConnection(t *testing.T) {
	box1, l, _ := setupRemote(t)
	start := func() *httptest.Server {
		c, err := certificate(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		s := httptest.NewUnstartedServer(box1.remoteHandler(l))
		s.TLS = &tls.Config{Certificates: []tls.Certificate{c}, MinVersion: tls.VersionTLS13}
		s.StartTLS()
		t.Cleanup(s.Close)
		return s
	}
	s1, s2 := start(), start()
	pcApp := &App{procs: map[string]*Proc{}, pf: dev{box{t.TempDir()}}}
	ad := strings.TrimPrefix(s1.URL, "https://")
	pin, _, err := look(ad)
	if err != nil {
		t.Fatal(err)
	}
	h, err := pcApp.hostSignIn("", "Box", ad, pin, "dad", "password-Dad")
	if err != nil {
		t.Fatal(err)
	}
	pcApp.token, pcApp.host = "tok", "127.0.0.1:1"
	ask := func() (int, string) {
		r := httptest.NewRequest("GET", "/api/host/"+h.ID+"/me", nil)
		r.Host = "127.0.0.1:1"
		r.AddCookie(&http.Cookie{Name: "wb", Value: "tok"})
		w := httptest.NewRecorder()
		pcApp.handler().ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	if c, b := ask(); c != 200 || !strings.Contains(b, `"parent"`) {
		t.Fatal(c, b)
	}
	// Another machine takes over the address: nothing is sent to it.
	x := pcApp.hostList()
	x[0].Address = strings.TrimPrefix(s2.URL, "https://")
	pcApp.saveHosts(x)
	if c, b := ask(); c != 502 || !strings.Contains(b, "same remote server") {
		t.Fatal(c, b)
	}
	if _, err := pcApp.hostSignIn(h.ID, "", "", "", "dad", "password-Dad"); err != errPin {
		t.Fatal(err)
	}
}
