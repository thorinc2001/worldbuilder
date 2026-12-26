package main

import (
	"archive/zip"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Mojang's own list of server downloads; the page on minecraft.net reads the same one.
var linkURLs = []string{
	"https://net-secondary.web.minecraft-services.net/api/v1.0/download/links",
	"https://net.web.minecraft-services.net/api/v1.0/download/links",
}

var trusted = func(u *url.URL) bool {
	return u.Scheme == "https" && (u.Host == "www.minecraft.net" || strings.HasSuffix(u.Host, ".minecraft.net"))
}

const agent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) WorldBuilder/" + version

// minecraft.net can stall on HTTP/2 from programs, so stay on HTTP/1.1.
var client = &http.Client{Transport: &http.Transport{
	Proxy: http.ProxyFromEnvironment, TLSNextProto: map[string]func(string, *tls.Conn) http.RoundTripper{},
	ResponseHeaderTimeout: 60 * time.Second, TLSHandshakeTimeout: 20 * time.Second,
}}

type Release struct {
	Version string `json:"version"`
	URL     string `json:"url"`
}

var zipName = regexp.MustCompile(`bedrock-server-(\d+(?:\.\d+){2,4})\.zip$`)

func fetch(ctx context.Context, u string) (*http.Response, error) {
	q, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, err
	}
	q.Header.Set("User-Agent", agent)
	q.Header.Set("Accept-Language", "en")
	r, err := client.Do(q)
	if err != nil {
		return nil, err
	}
	if r.StatusCode != 200 {
		r.Body.Close()
		return nil, fmt.Errorf("the download site answered %s", r.Status)
	}
	return r, nil
}

func latest(ctx context.Context) (Release, error) {
	var last error
	for _, l := range linkURLs {
		c, cancel := context.WithTimeout(ctx, 20*time.Second)
		r, err := fetch(c, l)
		if err != nil {
			cancel()
			last = err
			continue
		}
		var v struct {
			Result struct {
				Links []struct{ DownloadType, DownloadURL string }
			}
		}
		err = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&v)
		r.Body.Close()
		cancel()
		if err != nil {
			last = err
			continue
		}
		for _, x := range v.Result.Links {
			u, err := url.Parse(x.DownloadURL)
			if m := zipName.FindStringSubmatch(x.DownloadURL); x.DownloadType == linkType && err == nil && m != nil && trusted(u) {
				return Release{m[1], x.DownloadURL}, nil
			}
		}
		last = errors.New("Mojang's list has no server for this computer")
	}
	return Release{}, fmt.Errorf("the newest Minecraft server couldn't be found. Check the internet connection (%w)", last)
}

func newer(a, b string) bool {
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(x) || i < len(y); i++ {
		var m, n int
		if i < len(x) {
			m, _ = strconv.Atoi(x[i])
		}
		if i < len(y) {
			n, _ = strconv.Atoi(y[i])
		}
		if m != n {
			return m > n
		}
	}
	return false
}

func (a *App) cacheDir() string { return filepath.Join(a.pf.DataDir(), "downloads") }

// download gets a server release once and keeps it for the next server.
func (a *App) download(ctx context.Context, r Release, prog func(float64)) (string, error) {
	dir := a.cacheDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	dst := filepath.Join(dir, "bedrock-server-"+r.Version+".zip")
	if checkServerZip(dst) == nil {
		return dst, nil
	}
	res, err := fetch(ctx, r.URL)
	if err != nil {
		return "", fmt.Errorf("the Minecraft server couldn't be downloaded: %w", err)
	}
	defer res.Body.Close()
	tmp := dst + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp)
	var n int64
	buf := make([]byte, 256<<10)
	for {
		k, e := res.Body.Read(buf)
		if k > 0 {
			if _, err := f.Write(buf[:k]); err != nil {
				f.Close()
				return "", err
			}
			n += int64(k)
			if res.ContentLength > 0 {
				prog(float64(n) / float64(res.ContentLength))
			}
		}
		if e == io.EOF {
			break
		}
		if e != nil {
			f.Close()
			return "", fmt.Errorf("the download stopped early. Try again (%w)", e)
		}
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	if err := checkServerZip(tmp); err != nil {
		return "", errors.New("the download was damaged. Try again")
	}
	old, _ := filepath.Glob(filepath.Join(dir, "bedrock-server-*.zip"))
	if err := os.Rename(tmp, dst); err != nil {
		return "", err
	}
	for _, o := range old {
		if o != dst {
			os.Remove(o)
		}
	}
	return dst, nil
}

func checkServerZip(p string) error {
	z, err := zip.OpenReader(p)
	if err != nil {
		return err
	}
	defer z.Close()
	for _, f := range z.File {
		if f.Name == serverExe {
			return nil
		}
	}
	return errors.New("that isn't the right Bedrock server for this computer")
}

// kept belongs to the player and survives an update.
func kept(name string) bool {
	switch strings.SplitN(name, "/", 2)[0] {
	case "worlds", "keys", "server.properties", "allowlist.json", "permissions.json", "packetlimitconfig.json", "config", metaName, "icon.png", "icon.ico", "desktop.ini":
		return true
	}
	return false
}

// unzip writes an archive into dir and never outside it. skip leaves files alone.
func unzip(ctx context.Context, src, dir string, skip func(name string) bool, prog func(float64)) error {
	z, err := zip.OpenReader(src)
	if err != nil {
		return errors.New("that file is damaged or isn't a zip")
	}
	defer z.Close()
	if len(z.File) > 200000 {
		return errors.New("that file has too many things inside")
	}
	for i, f := range z.File {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := strings.TrimSuffix(strings.ReplaceAll(f.Name, `\`, "/"), "/")
		if name == "" {
			continue
		}
		p := filepath.FromSlash(name)
		if !filepath.IsLocal(p) {
			return errors.New("that file has an unsafe path inside")
		}
		if skip != nil && skip(name) {
			continue
		}
		out := filepath.Join(dir, p)
		if f.FileInfo().IsDir() || strings.HasSuffix(f.Name, "/") {
			if err := os.MkdirAll(out, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return err
		}
		if err := unzipOne(f, out); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if prog != nil {
			prog(float64(i+1) / float64(len(z.File)))
		}
	}
	return nil
}

func unzipOne(f *zip.File, out string) error {
	r, err := f.Open()
	if err != nil {
		return err
	}
	defer r.Close()
	w, err := os.Create(out)
	if err != nil {
		return err
	}
	if _, err := io.Copy(w, r); err != nil {
		w.Close()
		return err
	}
	return w.Close()
}

// install puts a server release into a folder, keeping anything that belongs to the player.
func install(ctx context.Context, zipPath, dir string, prog func(float64)) error {
	return unzip(ctx, zipPath, dir, func(n string) bool {
		if !kept(n) {
			return false
		}
		_, err := os.Stat(filepath.Join(dir, filepath.FromSlash(n)))
		return err == nil
	}, prog)
}
