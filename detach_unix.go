//go:build !windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

func detachIfNeeded() {
	if os.Getenv("FASTVIEW_DETACHED") == "1" {
		return
	}
	for _, arg := range os.Args[1:] {
		if arg == "-f" || arg == "--foreground" {
			return
		}
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	args := make([]string, 0, len(os.Args)-1)
	for _, arg := range os.Args[1:] {
		if !strings.HasPrefix(arg, "-") {
			if abs, err := filepath.Abs(arg); err == nil {
				arg = abs
			}
		}
		args = append(args, arg)
	}
	cmd := exec.Command(exe, args...)
	cmd.Env = append(os.Environ(), "FASTVIEW_DETACHED=1")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if devNull, err := os.OpenFile(os.DevNull, os.O_RDWR, 0); err == nil {
		cmd.Stdin = devNull
		cmd.Stdout = devNull
		cmd.Stderr = devNull
		defer devNull.Close()
	}
	if err := cmd.Start(); err != nil {
		return
	}
	os.Exit(0)
}
