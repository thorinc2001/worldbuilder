package main

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"worldbuilder/engine"
)

const (
	exeName = "World Builder.exe"
	unKey   = `Software\Microsoft\Windows\CurrentVersion\Uninstall\WorldBuilder`
)

type win struct {
	p    engine.Paths
	hwnd uintptr
	once sync.Once
	job  windows.Handle
}

func newWin() *win {
	folder := func(id *windows.KNOWNFOLDERID, fallback string) string {
		if s, err := windows.KnownFolderPath(id, 0); err == nil && s != "" {
			return s
		}
		return fallback
	}
	home := folder(windows.FOLDERID_Profile, os.Getenv("USERPROFILE"))
	return &win{p: engine.Paths{
		Home:      home,
		AppData:   folder(windows.FOLDERID_RoamingAppData, os.Getenv("APPDATA")),
		Local:     folder(windows.FOLDERID_LocalAppData, os.Getenv("LOCALAPPDATA")),
		Documents: folder(windows.FOLDERID_Documents, filepath.Join(home, "Documents")),
	}}
}

func (w *win) Paths() engine.Paths { return w.p }
func (w *win) DataDir() string     { return filepath.Join(w.p.Local, "World Builder") }
func (w *win) installDir() string  { return filepath.Join(w.p.Local, "Programs", "World Builder") }
func (w *win) installedExe() string {
	return filepath.Join(w.installDir(), exeName)
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

func (w *win) Installed() bool { return exists(w.installedExe()) }

// hidden runs a console tool without flashing a black window.
func hidden(name string, args ...string) *exec.Cmd {
	c := exec.Command(name, args...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	return c
}

func system32(name string) string {
	d, err := windows.GetSystemDirectory()
	if err != nil {
		return name
	}
	return filepath.Join(d, name)
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".new"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if e := out.Close(); err == nil {
		err = e
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	// A running .exe can't be overwritten but can be moved aside.
	os.Remove(dst + ".old")
	if exists(dst) {
		if err := os.Rename(dst, dst+".old"); err != nil {
			os.Remove(tmp)
			return err
		}
	}
	return os.Rename(tmp, dst)
}

// Install copies the app to the user's own Programs folder. No administrator rights needed.
func (w *win) Install() error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	exe := w.installedExe()
	if err := os.MkdirAll(w.installDir(), 0o755); err != nil {
		return err
	}
	if !strings.EqualFold(self, exe) {
		if err := copyFile(self, exe); err != nil {
			return err
		}
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, unKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	k.SetStringValue("DisplayName", title)
	k.SetStringValue("DisplayVersion", version)
	k.SetStringValue("DisplayIcon", exe)
	k.SetStringValue("InstallLocation", w.installDir())
	k.SetStringValue("UninstallString", `"`+exe+`" --uninstall`)
	k.SetDWordValue("NoModify", 1)
	k.SetDWordValue("NoRepair", 1)
	for _, id := range []*windows.KNOWNFOLDERID{windows.FOLDERID_Programs, windows.FOLDERID_Desktop} {
		d, err := windows.KnownFolderPath(id, 0)
		if err != nil {
			continue
		}
		if err := makeShortcut(filepath.Join(d, "World Builder.lnk"), exe, "", ""); err != nil {
			return fmt.Errorf("the shortcut couldn't be made: %w", err)
		}
	}
	return nil
}

func (w *win) uninstall(quiet bool) {
	if !quiet && message("Remove World Builder from this PC?\n\nYour servers, worlds and backups stay where they are.",
		windows.MB_YESNO|windows.MB_ICONQUESTION) != 6 {
		return
	}
	for _, id := range []*windows.KNOWNFOLDERID{windows.FOLDERID_Programs, windows.FOLDERID_Desktop} {
		if d, err := windows.KnownFolderPath(id, 0); err == nil {
			os.Remove(filepath.Join(d, "World Builder.lnk"))
		}
	}
	registry.DeleteKey(registry.CURRENT_USER, unKey)
	for _, d := range []string{"WebView", "downloads"} {
		os.RemoveAll(filepath.Join(w.DataDir(), d))
	}
	// Windows can't delete a running program, so a helper removes these exact files a moment later.
	dir := w.installDir()
	c := hidden(system32("cmd.exe"))
	c.SysProcAttr.CmdLine = fmt.Sprintf(`cmd /d /c "ping -n 4 127.0.0.1 >nul & del /q "%s" "%s.old" & rmdir "%s""`, w.installedExe(), w.installedExe(), dir)
	c.Dir = os.TempDir()
	c.Start()
	if !quiet {
		message("World Builder was removed.", windows.MB_ICONINFORMATION)
	}
}

// ---------------------------------------------------------------- shell

func shellOpen(target string) error {
	t, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	v, _ := windows.UTF16PtrFromString("open")
	return windows.ShellExecute(0, v, t, nil, nil, windows.SW_SHOWNORMAL)
}

func (w *win) Open(p string) error { return shellOpen(p) }

type comObj struct{ vtbl *[64]uintptr }

// The directive keeps pointers passed as numbers alive and in place during the call.
//
//go:uintptrescapes
func (o *comObj) call(i int, args ...uintptr) error {
	r, _, _ := syscall.SyscallN(o.vtbl[i], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	if int32(r) < 0 {
		return windows.Errno(uint32(r))
	}
	return nil
}

func comCreate(clsid, iid string) (*comObj, error) {
	c, err := windows.GUIDFromString(clsid)
	if err != nil {
		return nil, err
	}
	i, err := windows.GUIDFromString(iid)
	if err != nil {
		return nil, err
	}
	var o *comObj
	r, _, _ := ole32.NewProc("CoCreateInstance").Call(uintptr(unsafe.Pointer(&c)), 0, 1, uintptr(unsafe.Pointer(&i)), uintptr(unsafe.Pointer(&o)))
	if int32(r) < 0 || o == nil {
		return nil, windows.Errno(uint32(r))
	}
	return o, nil
}

// withCOM runs f on its own thread, as Windows dialogs and shortcuts require.
func withCOM(f func() error) error {
	done := make(chan error, 1)
	go func() {
		runtime.LockOSThread() // the thread ends with this goroutine
		if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil && err != syscall.Errno(1) {
			done <- err
			return
		}
		err := f()
		windows.CoUninitialize()
		done <- err
	}()
	return <-done
}

func makeShortcut(lnk, exe, args, icon string) error {
	return withCOM(func() error {
		l, err := comCreate("{00021401-0000-0000-C000-000000000046}", "{000214F9-0000-0000-C000-000000000046}") // IShellLinkW
		if err != nil {
			return err
		}
		defer l.call(2)
		pExe, _ := windows.UTF16PtrFromString(exe)
		pDir, _ := windows.UTF16PtrFromString(filepath.Dir(exe))
		pDesc, _ := windows.UTF16PtrFromString("Make and run Minecraft servers")
		pLnk, _ := windows.UTF16PtrFromString(lnk)
		if err := l.call(20, uintptr(unsafe.Pointer(pExe))); err != nil { // SetPath
			return err
		}
		l.call(7, uintptr(unsafe.Pointer(pDesc)))                                  // SetDescription
		l.call(9, uintptr(unsafe.Pointer(pDir)))                                   // SetWorkingDirectory
		iid, _ := windows.GUIDFromString("{0000010B-0000-0000-C000-000000000046}") // IPersistFile
		var f *comObj
		if err := l.call(0, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&f))); err != nil {
			return err
		}
		defer f.call(2)
		err = f.call(6, uintptr(unsafe.Pointer(pLnk)), 1) // Save
		runtime.KeepAlive([]*uint16{pExe, pDir, pDesc, pLnk})
		return err
	})
}

// PickFolder shows the normal Windows folder chooser. An empty result means Cancel.
func (w *win) PickFolder(caption, start string) (string, error) {
	var path string
	err := withCOM(func() error {
		d, err := comCreate("{DC1C5A9C-E88A-4DDE-A5A1-60F82A20AEF7}", "{D57C7288-D4AD-4768-BE02-9D969532D960}") // IFileOpenDialog
		if err != nil {
			return err
		}
		defer d.call(2)
		var opt uint32
		d.call(10, uintptr(unsafe.Pointer(&opt)))
		if err := d.call(9, uintptr(opt|0x20|0x40)); err != nil { // pick folders, real folders only
			return err
		}
		pt, _ := windows.UTF16PtrFromString(caption)
		d.call(17, uintptr(unsafe.Pointer(pt)))
		if start != "" && exists(start) {
			iid, _ := windows.GUIDFromString("{43826D1E-E718-42EE-BC55-A1E261C37BFE}") // IShellItem
			ps, _ := windows.UTF16PtrFromString(start)
			var it *comObj
			r, _, _ := shell32.NewProc("SHCreateItemFromParsingName").Call(uintptr(unsafe.Pointer(ps)), 0, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&it)))
			if int32(r) >= 0 && it != nil {
				d.call(12, uintptr(unsafe.Pointer(it)))
				it.call(2)
			}
		}
		if err := d.call(3, w.hwnd); err != nil {
			if err == windows.Errno(0x800704C7) { // cancelled
				return nil
			}
			return err
		}
		var it *comObj
		if err := d.call(20, uintptr(unsafe.Pointer(&it))); err != nil {
			return err
		}
		defer it.call(2)
		var s *uint16
		if err := it.call(5, 0x80058000, uintptr(unsafe.Pointer(&s))); err != nil {
			return err
		}
		path = windows.UTF16PtrToString(s)
		windows.CoTaskMemFree(unsafe.Pointer(s))
		return nil
	})
	if err != nil {
		return "", errors.New("the folder window couldn't open. Type the folder path instead")
	}
	return path, nil
}

// Shortcut puts an icon on the desktop that opens World Builder and starts one server.
func (w *win) Shortcut(name, args, icon string) error {
	d, err := windows.KnownFolderPath(windows.FOLDERID_Desktop, 0)
	if err != nil {
		return err
	}
	if !exists(icon) {
		icon = ""
	}
	return makeShortcut(filepath.Join(d, name+".lnk"), w.installedExe(), args, icon)
}

// FolderIcon makes File Explorer show the server's icon on its folder.
func (w *win) FolderIcon(dir string) {
	if !exists(filepath.Join(dir, "icon.ico")) {
		return
	}
	ini := filepath.Join(dir, "desktop.ini")
	set := func(p string, add uint32, clear uint32) {
		if n, err := windows.UTF16PtrFromString(p); err == nil {
			if a, err := windows.GetFileAttributes(n); err == nil {
				windows.SetFileAttributes(n, a&^clear|add)
			}
		}
	}
	set(ini, 0, windows.FILE_ATTRIBUTE_HIDDEN|windows.FILE_ATTRIBUTE_SYSTEM)
	if os.WriteFile(ini, []byte("[.ShellClassInfo]\r\nIconResource=icon.ico,0\r\n"), 0o644) != nil {
		return
	}
	set(ini, windows.FILE_ATTRIBUTE_HIDDEN|windows.FILE_ATTRIBUTE_SYSTEM, 0)
	set(dir, windows.FILE_ATTRIBUTE_READONLY, 0) // only tells Explorer to read desktop.ini
	n, _ := windows.UTF16PtrFromString(dir)
	shell32.NewProc("SHChangeNotify").Call(0x00001000, 5, uintptr(unsafe.Pointer(n)), 0) // SHCNE_UPDATEDIR
}

func (w *win) Prepare(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
}

// Adopt ties a server to this program, so it can't be left running unseen if World Builder is ended.
func (w *win) Adopt(c *exec.Cmd) {
	w.once.Do(func() {
		j, err := windows.CreateJobObject(nil, nil)
		if err != nil {
			return
		}
		var i windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
		i.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
		windows.SetInformationJobObject(j, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&i)), uint32(unsafe.Sizeof(i)))
		w.job = j
	})
	if h, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(c.Process.Pid)); err == nil {
		windows.AssignProcessToJobObject(w.job, h)
		windows.CloseHandle(h)
	}
}

type shellExecuteInfo struct {
	size     uint32
	mask     uint32
	hwnd     uintptr
	verb     *uint16
	file     *uint16
	params   *uint16
	dir      *uint16
	show     int32
	instApp  uintptr
	idList   uintptr
	class    *uint16
	keyClass uintptr
	hotKey   uint32
	icon     uintptr
	process  windows.Handle
}

// Allow runs this program once with administrator rights; Windows asks a grown-up first.
func (w *win) Allow(dir string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	i := shellExecuteInfo{mask: 0x40, hwnd: w.hwnd, show: 0} // SEE_MASK_NOCLOSEPROCESS
	i.size = uint32(unsafe.Sizeof(i))
	i.verb, _ = windows.UTF16PtrFromString("runas")
	i.file, _ = windows.UTF16PtrFromString(self)
	i.params, _ = windows.UTF16PtrFromString("--allow " + syscall.EscapeArg(dir))
	r, _, e := shell32.NewProc("ShellExecuteExW").Call(uintptr(unsafe.Pointer(&i)))
	if r == 0 {
		if e == windows.ERROR_CANCELLED {
			return errors.New("a grown-up needs to choose Yes when Windows asks")
		}
		return e
	}
	defer windows.CloseHandle(i.process)
	windows.WaitForSingleObject(i.process, 120000)
	var code uint32
	if windows.GetExitCodeProcess(i.process, &code) != nil || code != 0 {
		return errors.New("Windows didn't accept the change")
	}
	return nil
}

func psq(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// allowScript opens the firewall for one server, for this home network and Tailscale only,
// and lets Minecraft on this PC reach servers on the same PC (Microsoft's documented step).
func allowScript(exe, name string) string {
	return `$ErrorActionPreference='Stop'
$p=` + psq(exe) + `
Get-NetFirewallApplicationFilter -Program $p -ErrorAction SilentlyContinue | Get-NetFirewallRule | Where-Object { $_.Action -eq 'Block' -or $_.DisplayName -like 'World Builder: *' } | Remove-NetFirewallRule
New-NetFirewallRule -DisplayName ` + psq("World Builder: "+name) + ` -Direction Inbound -Program $p -Action Allow -Profile Any -RemoteAddress LocalSubnet,100.64.0.0/10 | Out-Null
CheckNetIsolation.exe LoopbackExempt -a -p=S-1-15-2-1958404141-86561845-1752920682-3514627264-368642714-62675701-733520436 | Out-Null
exit 0`
}

// allowElevated is the administrator half of Allow.
func allowElevated(dir string) int {
	exe := filepath.Join(filepath.Clean(dir), serverExe)
	if !filepath.IsAbs(exe) || !isFile(exe) {
		return 1
	}
	if hidden(system32(`WindowsPowerShell\v1.0\powershell.exe`), "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", allowScript(exe, filepath.Base(dir))).Run() != nil {
		return 1
	}
	return 0
}

// portBusy checks by connecting. Listening instead would make Windows show a firewall question.
func portBusy(port int) bool {
	c, err := net.DialTimeout("tcp4", "127.0.0.1:"+strconv.Itoa(port), 400*time.Millisecond)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

func (w *win) PortFree(port int) bool { return !portBusy(port) }
func (w *win) LanFree() bool          { return true }
func (w *win) ServersDir() string     { return filepath.Join(w.p.Home, "World Builder") }
func (w *win) BackupsDir() string     { return "" }

func blob(b []byte) *windows.DataBlob {
	if len(b) == 0 {
		return &windows.DataBlob{}
	}
	return &windows.DataBlob{Size: uint32(len(b)), Data: &b[0]}
}

// Protect encrypts a remote sign-in so only this Windows user can read it.
func (w *win) Protect(b []byte) ([]byte, error) {
	var out windows.DataBlob
	if err := windows.CryptProtectData(blob(b), nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return append([]byte{}, unsafe.Slice(out.Data, out.Size)...), nil
}

func (w *win) Unprotect(b []byte) ([]byte, error) {
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(blob(b), nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return append([]byte{}, unsafe.Slice(out.Data, out.Size)...), nil
}
