package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"unsafe"
)

var (
	kernel32   = syscall.NewLazyDLL("kernel32.dll")
	moveFileEx = kernel32.NewProc("MoveFileExW")
	getDrives  = kernel32.NewProc("GetLogicalDrives")
)

func long(p string) string {
	if len(p) < 240 || strings.HasPrefix(p, `\\?\`) {
		return p
	}
	if strings.HasPrefix(p, `\\`) {
		return `\\?\UNC\` + p[2:]
	}
	return `\\?\` + p
}

// renameNoReplace uses no flags on purpose: Go's own os.Rename replaces files on Windows.
// renameDir is the same call: Windows renames a folder like a file.
func renameDir(from, to string) error { return renameNoReplace(from, to) }

func renameNoReplace(from, to string) error {
	a, err := syscall.UTF16PtrFromString(long(from))
	if err != nil {
		return err
	}
	b, err := syscall.UTF16PtrFromString(long(to))
	if err != nil {
		return err
	}
	if ok, _, e := moveFileEx.Call(uintptr(unsafe.Pointer(a)), uintptr(unsafe.Pointer(b)), 0); ok == 0 {
		switch e.(syscall.Errno) {
		case 80, 183:
			return errExists
		case 17:
			return errDevice
		case 32:
			return &os.PathError{Op: "rename", Path: from, Err: errStr("in use by another program, so it can't be renamed right now")}
		}
		return e
	}
	return nil
}

type errStr string

func (e errStr) Error() string { return string(e) }

func drives() []string {
	mask, _, _ := getDrives.Call()
	var out []string
	for i := 0; i < 26; i++ {
		if mask&(1<<i) != 0 {
			out = append(out, string(rune('A'+i))+`:\`)
		}
	}
	return out
}

func quiet(c *exec.Cmd) *exec.Cmd {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	return c
}

// stop ends a tool this app started, with its helper processes.
func stop(c *exec.Cmd) {
	quiet(exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(c.Process.Pid))).Run()
}

func openWindow(u string) error {
	for _, base := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles")} {
		for _, p := range []string{`Microsoft\Edge\Application\msedge.exe`, `Google\Chrome\Application\chrome.exe`} {
			if exe := filepath.Join(base, p); base != "" {
				if _, err := os.Stat(exe); err == nil {
					return exec.Command(exe, "--app="+u, "--window-size=1240,860").Start()
				}
			}
		}
	}
	return quiet(exec.Command("rundll32", "url.dll,FileProtocolHandler", u)).Start()
}

func showFolder(p string) { exec.Command("explorer", p).Start() }

// readAttr reads a named NTFS stream, which is where Windows programs keep hidden attributes.
func readAttr(p, name string) ([]byte, error) { return os.ReadFile(p + ":" + name) }
