//go:build !windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

func renameNoReplace(from, to string) error {
	err := os.Link(from, to)
	switch {
	case errors.Is(err, os.ErrExist):
		return errExists
	case errors.Is(err, syscall.EXDEV):
		return errDevice
	case err != nil:
		var le *os.LinkError
		if errors.As(err, &le) {
			return le.Err
		}
		return err
	}
	return os.Remove(from)
}

func renameDir(from, to string) error {
	if _, err := os.Lstat(to); err == nil {
		return errExists
	}
	err := os.Rename(from, to)
	if errors.Is(err, syscall.EXDEV) {
		return errDevice
	}
	return err
}

func drives() []string            { return []string{"/"} }
func quiet(c *exec.Cmd) *exec.Cmd { return c }
func stop(c *exec.Cmd)            { c.Process.Kill() }
func openWindow(u string) error   { return nil }
func pickFolders(title, start string, several bool) ([]string, error) {
	return nil, errors.New("no folder window here")
}
func showFolder(p string) {}

func readAttr(p, name string) ([]byte, error) {
	b := make([]byte, 64<<10)
	n, err := syscall.Getxattr(p, "user."+name, b)
	if err != nil {
		return nil, err
	}
	return b[:n], nil
}
