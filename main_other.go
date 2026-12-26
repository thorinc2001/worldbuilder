//go:build !windows

package main

import (
	"bufio"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"worldbuilder/engine"
)

// box is World Builder inside a container. Everything lives in one folder.
type box struct{ dir string }

func (d box) Paths() engine.Paths {
	return engine.Paths{Home: d.dir, AppData: filepath.Join(d.dir, "none"), Local: filepath.Join(d.dir, "none"), Documents: filepath.Join(d.dir, "none")}
}
func (d box) DataDir() string    { return filepath.Join(d.dir, "config") }
func (d box) ServersDir() string { return filepath.Join(d.dir, "servers") }
func (d box) BackupsDir() string { return filepath.Join(d.dir, "backups") }

var onlyPC = errors.New("that only works on the PC itself")

func (d box) PickFolder(_, _ string) (string, error) { return "", onlyPC }
func (d box) Open(string) error                      { return onlyPC }
func (d box) Installed() bool                        { return true }
func (d box) Install() error                         { return onlyPC }
func (d box) Shortcut(_, _, _ string) error          { return onlyPC }
func (d box) Allow(string) error                     { return onlyPC }
func (d box) FolderIcon(string)                      {}
func (d box) Adopt(*exec.Cmd)                        {}
func (d box) Protect(b []byte) ([]byte, error)       { return b, nil }
func (d box) Unprotect(b []byte) ([]byte, error)     { return b, nil }
func (d box) Prepare(c *exec.Cmd) {
	os.Chmod(c.Path, 0o755)
	c.Env = append(os.Environ(), "LD_LIBRARY_PATH=.")
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // Ctrl+C reaches us first, so worlds are saved
}

// PortFree tries the port itself; the container shares the host's network, so this sees other servers too.
func (d box) PortFree(port int) bool {
	l, err := net.Listen("tcp", ":"+strconv.Itoa(port))
	if err != nil {
		return false
	}
	l.Close()
	return udpFree(port)
}
func (d box) LanFree() bool { return udpFree(7551) }

func udpFree(port int) bool {
	u, err := net.ListenPacket("udp", ":"+strconv.Itoa(port))
	if err != nil {
		return false
	}
	u.Close()
	return true
}

// dev serves the desktop app in a browser so it can be tried without Windows.
type dev struct{ box }

func (d dev) Paths() engine.Paths {
	h := d.dir
	return engine.Paths{Home: h, AppData: filepath.Join(h, "AppData/Roaming"), Local: filepath.Join(h, "AppData/Local"), Documents: filepath.Join(h, "Documents")}
}
func (d dev) DataDir() string                        { return filepath.Join(d.Paths().Local, "World Builder") }
func (d dev) ServersDir() string                     { return filepath.Join(d.dir, "World Builder") }
func (d dev) BackupsDir() string                     { return "" }
func (d dev) PickFolder(_, _ string) (string, error) { return os.Getenv("WB_PICK"), nil }
func (d dev) Open(string) error                      { return nil }
func (d dev) Installed() bool                        { return false }
func (d dev) Install() error                         { return nil }
func (d dev) Allow(string) error                     { return nil }

func fail(err error) {
	fmt.Fprintln(os.Stderr, "World Builder:", err)
	os.Exit(1)
}

func main() {
	arg := func(i int) string {
		if i < len(os.Args) {
			return os.Args[i]
		}
		return ""
	}
	dir, port := os.Getenv("WB_DATA"), os.Getenv("WB_PORT")
	if dir == "" {
		dir = "/data"
	}
	if port == "" {
		port = remotePort
	}
	switch arg(1) {
	case "remote":
		serverExe, linkType = "bedrock_server", "serverBedrockLinux"
		stop := make(chan os.Signal, 1)
		signal.Notify(stop, syscall.SIGTERM, syscall.SIGINT)
		if err := runRemote(newApp(box{dir}), port, stop); err != nil {
			fail(err)
		}
	case "set-login": // set-login NAME [parent|builder|kid], password on standard input
		role := arg(3)
		if role == "" {
			role = "parent"
		}
		pw, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		if err := newLogins(box{dir}.DataDir()).set(arg(2), strings.TrimRight(pw, "\r\n"), role); err != nil {
			fail(err)
		}
		fmt.Println("Login saved.")
	case "health":
		c := &http.Client{Timeout: 4 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
		r, err := c.Get("https://127.0.0.1:" + port + "/hello")
		if err != nil || r.StatusCode != 200 {
			os.Exit(1)
		}
	case "":
		fail(errors.New("use: worldbuilder remote, or worldbuilder FOLDER to try the app in a browser"))
	default:
		a := newApp(dev{box{arg(1)}})
		u, err := a.serve("127.0.0.1:0")
		if err != nil {
			fail(err)
		}
		fmt.Println(u)
		select {}
	}
}
