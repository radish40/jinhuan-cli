//go:build !windows

package main

import (
	"golang.org/x/sys/unix"
	"os"
)

func lockSession(f *os.File) bool { return unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB) == nil }
