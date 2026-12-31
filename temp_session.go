package main

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"
)

// The lock is held for the lifetime of the viewer or browser profile.
// A second client (including an update successor) may only reclaim unlocked
// directories carrying our marker. Never scan the system temp directory.
const sessionMarker = "jinhuan-session-v1.lock"

var sessionName = regexp.MustCompile("^session-[0-9]+$")

func sessionBase() string {
	base, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(base, "jinhuan-cli-sessions")
}

type sessionDir struct {
	path string
	lock *os.File
	once sync.Once
}

func newSessionDir(base string) (*sessionDir, error) {
	if base == "" {
		return nil, os.ErrInvalid
	}
	if err := privateDir(base); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp(base, "session-")
	if err != nil {
		return nil, err
	}
	marker := filepath.Join(dir, sessionMarker)
	f, err := os.OpenFile(marker, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		_ = os.Remove(dir)
		return nil, err
	}
	if !lockSession(f) {
		f.Close()
		return nil, os.ErrPermission
	}
	// A concurrent scavenger may have won the lock just after creation.
	if _, err = os.Lstat(marker); err != nil {
		f.Close()
		return nil, err
	}
	d := &sessionDir{path: filepath.Join(dir, "data"), lock: f}
	if err = os.Mkdir(d.path, 0700); err != nil {
		d.close()
		return nil, err
	}
	return d, nil
}
func (d *sessionDir) close() {
	if d == nil {
		return
	}
	d.once.Do(func() {
		// Keep the marker for a later retry if a viewer still holds a file.
		dir := filepath.Dir(d.path)
		root, err := os.OpenRoot(dir)
		if err != nil {
			d.lock.Close()
			return
		}
		st, e := root.Lstat(sessionMarker)
		opened, err := d.lock.Stat()
		if err != nil || e != nil || !os.SameFile(st, opened) {
			root.Close()
			d.lock.Close()
			return
		}
		err = root.RemoveAll("data")
		d.lock.Close()
		if err == nil {
			err = root.Remove(sessionMarker)
		}
		root.Close()
		if err == nil {
			_ = os.Remove(dir)
		}
	})
}
func cleanSessions(base string) {
	if base == "" || realDir(base) != nil {
		return
	}
	dirs, _ := os.ReadDir(base)
	for _, entry := range dirs {
		if !entry.IsDir() || !sessionName.MatchString(entry.Name()) {
			continue
		}
		dir := filepath.Join(base, entry.Name())
		marker := filepath.Join(dir, sessionMarker)
		st, e := os.Lstat(marker)
		if e != nil || !st.Mode().IsRegular() || st.Size() != 0 {
			continue
		}
		f, e := os.OpenFile(marker, os.O_RDWR, 0)
		if e != nil {
			continue
		}
		opened, e := f.Stat()
		if e != nil || !os.SameFile(st, opened) || !lockSession(f) {
			f.Close()
			continue
		}
		d := &sessionDir{path: filepath.Join(dir, "data"), lock: f}
		d.close()
	}
}

// Browser login and video decoders also run in background commands. Wait
// briefly for them on exit, even when login has not returned a session yet.
type browserTracker struct {
	mu     sync.Mutex
	active int
	idle   chan struct{}
}
type trackerKey struct{}

func (t *browserTracker) start() func() {
	t.mu.Lock()
	if t.active == 0 {
		t.idle = make(chan struct{})
	}
	t.active++
	t.mu.Unlock()
	return sync.OnceFunc(func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		t.active--
		if t.active == 0 {
			close(t.idle)
		}
	})
}
func (t *browserTracker) wait() {
	t.mu.Lock()
	idle := t.idle
	t.mu.Unlock()
	if idle != nil {
		select {
		case <-idle:
		case <-time.After(2 * time.Second):
		}
	}
}
func trackBrowser(ctx context.Context, stop context.CancelFunc, dir *sessionDir) context.CancelFunc {
	done := func() {}
	if tracker, _ := ctx.Value(trackerKey{}).(*browserTracker); tracker != nil {
		done = tracker.start()
	}
	return sync.OnceFunc(func() { defer done(); stop(); dir.close() })
}
