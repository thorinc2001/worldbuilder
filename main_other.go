//go:build !windows

package main

// Development build: serves the same app in a browser so it can be tried without Windows.

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"worldbuilder/engine"
)

type dev struct{ home string }

func (d dev) Paths() engine.Paths {
	return engine.Paths{Home: d.home, AppData: filepath.Join(d.home, "AppData/Roaming"), Local: filepath.Join(d.home, "AppData/Local"), Documents: filepath.Join(d.home, "Documents")}
}
func (d dev) DataDir() string                        { return filepath.Join(d.Paths().Local, "World Builder") }
func (d dev) PickFolder(_, _ string) (string, error) { return os.Getenv("WB_PICK"), nil }
func (d dev) Open(string) error                      { return nil }
func (d dev) Installed() bool                        { return false }
func (d dev) Install() error                         { return nil }
func (d dev) Shortcut(_, _, _ string) error          { return errors.New("only on Windows") }
func (d dev) FolderIcon(string)                      {}
func (d dev) Prepare(c *exec.Cmd)                    { os.Chmod(c.Path, 0o755) }
func (d dev) Adopt(*exec.Cmd)                        {}
func (d dev) Allow(string) error                     { return nil }

func main() {
	a := newApp(dev{os.Args[1]})
	u, err := a.serve("127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	fmt.Println(u)
	select {}
}
