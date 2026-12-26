package main

// The PC half of remote servers: remembers them, checks they are the same machine as before,
// and passes the app's requests on.

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

type Host struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Address string `json:"address"` // host:port
	User    string `json:"user"`
	Pin     string `json:"pin"`   // fingerprint of the server's certificate
	Token   string `json:"token"` // encrypted by Windows for this user
}

var errPin = errors.New("this isn't the same remote server as before. If you set it up again on purpose, remove it from the list and connect again")

type Hosts struct {
	mu    sync.Mutex
	proxy map[string]*httputil.ReverseProxy
}

func (a *App) hostList() []Host {
	l := []Host{}
	readJSON(filepath.Join(a.pf.DataDir(), "hosts.json"), &l)
	return l
}

func (a *App) saveHosts(l []Host) error {
	a.hosts.mu.Lock()
	a.hosts.proxy = nil
	a.hosts.mu.Unlock()
	if err := mkdir(a.pf.DataDir()); err != nil {
		return err
	}
	return writeJSON(filepath.Join(a.pf.DataDir(), "hosts.json"), l)
}

var hostOK = regexp.MustCompile(`^[A-Za-z0-9.:_-]{1,200}$`)

func cleanAddress(s string) (string, error) {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(strings.TrimPrefix(s, "https://"), "http://")
	s = strings.TrimRight(s, "/")
	h, p, err := net.SplitHostPort(s)
	if err != nil {
		h, p = strings.Trim(s, "[]"), remotePort
	}
	if !hostOK.MatchString(h) || !regexp.MustCompile(`^\d{1,5}$`).MatchString(p) {
		return "", errors.New("type the address of your Docker server, like 192.168.1.50")
	}
	return net.JoinHostPort(h, p), nil
}

// pinned accepts exactly one certificate. The server signs its own, so there is no outside authority to ask.
func pinned(pin string, seen *string) *http.Transport {
	return &http.Transport{
		DialContext:         (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
		TLSHandshakeTimeout: 8 * time.Second, ResponseHeaderTimeout: 2 * time.Minute, IdleConnTimeout: time.Minute,
		TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS13, InsecureSkipVerify: true, SessionTicketsDisabled: true,
			VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
				if len(raw) == 0 {
					return errPin
				}
				got := pinOf(raw[0])
				if seen != nil {
					*seen = got
				}
				if pin != "" && got != pin {
					return errPin
				}
				return nil
			}},
	}
}

func reachError(err error) error {
	if errors.Is(err, errPin) || strings.Contains(err.Error(), errPin.Error()) {
		return errPin
	}
	return errors.New("that remote server can't be reached. Check the address, and that its container is running")
}

// look asks a server who it is, before any password is sent.
func look(address string) (pin, ver string, err error) {
	c := &http.Client{Transport: pinned("", &pin), Timeout: 12 * time.Second}
	defer c.CloseIdleConnections()
	r, err := c.Get("https://" + address + "/hello")
	if err != nil {
		return "", "", reachError(err)
	}
	defer r.Body.Close()
	var v struct{ App, Version string }
	if json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&v) != nil || v.App != "World Builder Remote" {
		return "", "", errors.New("something answered there, but it isn't World Builder Remote")
	}
	return pin, v.Version, nil
}

func (a *App) hostSignIn(id, name, address, pin, user, pw string) (Host, error) {
	l := a.hostList()
	h := Host{ID: newID(), Name: name, Address: address, Pin: pin}
	at := -1
	for i, x := range l {
		if x.ID == id || (id == "" && x.Address == address) {
			h, at = x, i
			if id == "" && x.Pin != pin {
				return h, errPin
			}
		}
	}
	if id != "" && at < 0 {
		return h, errors.New("that remote server is no longer in the list")
	}
	if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(h.Pin) {
		return h, errors.New("look for the server first")
	}
	b, _ := json.Marshal(map[string]string{"name": user, "password": pw})
	c := &http.Client{Transport: pinned(h.Pin, nil), Timeout: 30 * time.Second}
	defer c.CloseIdleConnections()
	r, err := c.Post("https://"+h.Address+"/login", "application/json", bytes.NewReader(b))
	if err != nil {
		return h, reachError(err)
	}
	defer r.Body.Close()
	var v struct{ Token, Name, Error string }
	if json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&v) != nil {
		return h, errors.New("the remote server gave an answer that can't be read")
	}
	if v.Token == "" {
		return h, errors.New(v.Error)
	}
	t, err := a.pf.Protect([]byte(v.Token))
	if err != nil {
		return h, fmt.Errorf("the sign-in couldn't be saved: %w", err)
	}
	h.User, h.Token = v.Name, base64.StdEncoding.EncodeToString(t)
	if h.Name == "" {
		h.Name, _, _ = net.SplitHostPort(h.Address)
	}
	if at >= 0 {
		l[at] = h
	} else {
		l = append(l, h)
	}
	return h, a.saveHosts(l)
}

func (a *App) hostToken(h Host) string {
	b, err := base64.StdEncoding.DecodeString(h.Token)
	if err != nil {
		return ""
	}
	t, err := a.pf.Unprotect(b)
	if err != nil {
		return ""
	}
	return string(t)
}

func (a *App) hostProxy(id string) (*httputil.ReverseProxy, error) {
	a.hosts.mu.Lock()
	defer a.hosts.mu.Unlock()
	if p := a.hosts.proxy[id]; p != nil {
		return p, nil
	}
	for _, h := range a.hostList() {
		if h.ID != id {
			continue
		}
		token := a.hostToken(h)
		to := &url.URL{Scheme: "https", Host: h.Address}
		p := &httputil.ReverseProxy{
			Transport: pinned(h.Pin, nil),
			Rewrite: func(r *httputil.ProxyRequest) {
				r.SetURL(to)
				r.Out.URL.Path = "/api/" + r.In.PathValue("rest")
				r.Out.URL.RawPath = ""
				for _, k := range []string{"Cookie", "Origin", "Referer"} {
					r.Out.Header.Del(k)
				}
				r.Out.Header.Set("Authorization", "Bearer "+token)
			},
			ModifyResponse: func(r *http.Response) error { r.Header.Del("Set-Cookie"); return nil },
			ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
				deny(w, 502, friendly(reachError(err)))
			},
		}
		if a.hosts.proxy == nil {
			a.hosts.proxy = map[string]*httputil.ReverseProxy{}
		}
		a.hosts.proxy[id] = p
		return p, nil
	}
	return nil, errors.New("that remote server is no longer in the list")
}

func (a *App) hostRoutes(m *http.ServeMux, get func(string, func(*http.Request) (any, error)), post func(string, func(body) (any, error))) {
	get("hosts", func(*http.Request) (any, error) {
		out := []map[string]string{}
		for _, h := range a.hostList() {
			ip, _, _ := net.SplitHostPort(h.Address)
			out = append(out, map[string]string{"id": h.ID, "name": h.Name, "address": h.Address, "ip": ip, "user": h.User, "code": securityCode(h.Pin)})
		}
		return out, nil
	})
	post("hosts/look", func(b body) (any, error) {
		ad, err := cleanAddress(b.Path)
		if err != nil {
			return nil, err
		}
		pin, ver, err := look(ad)
		if err != nil {
			return nil, err
		}
		return map[string]string{"address": ad, "pin": pin, "code": securityCode(pin), "version": ver}, nil
	})
	post("hosts/login", func(b body) (any, error) {
		name := ""
		if strings.TrimSpace(b.Title) != "" {
			n, err := cleanTitle(b.Title)
			if err != nil {
				return nil, err
			}
			name = n
		}
		ad := ""
		if b.ID == "" {
			x, err := cleanAddress(b.Path)
			if err != nil {
				return nil, err
			}
			ad = x
		}
		h, err := a.hostSignIn(b.ID, name, ad, b.Value, b.Name, b.Password)
		if err != nil {
			return nil, err
		}
		return map[string]string{"id": h.ID}, nil
	})
	post("hosts/forget", func(b body) (any, error) {
		keep := []Host{}
		for _, h := range a.hostList() {
			if h.ID != b.ID {
				keep = append(keep, h)
				continue
			}
			if q, err := http.NewRequest("POST", "https://"+h.Address+"/logout", nil); err == nil { // best effort
				q.Header.Set("Authorization", "Bearer "+a.hostToken(h))
				c := &http.Client{Transport: pinned(h.Pin, nil), Timeout: 4 * time.Second}
				if r, err := c.Do(q); err == nil {
					r.Body.Close()
				}
			}
		}
		return nil, a.saveHosts(keep)
	})
	pass := func(w http.ResponseWriter, r *http.Request) {
		p, err := a.hostProxy(r.PathValue("id"))
		if err != nil {
			reply(w, nil, err)
			return
		}
		p.ServeHTTP(w, r)
	}
	m.HandleFunc("GET /api/host/{id}/{rest...}", pass)
	m.HandleFunc("POST /api/host/{id}/{rest...}", pass)
}
