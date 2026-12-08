package sysproxy

import (
	"context"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// prefsDir holds preferences.plist, where System Settings and networksetup keep every service's
// proxies; a variable for the test.
var prefsDir = "/Library/Preferences/SystemConfiguration"

// Changes signals after the network settings change (another app's proxy among them), watched with
// kqueue rather than polled: it costs nothing while they stay put. A burst of writes may come as one
// signal. nil if they can't be watched.
func Changes(ctx context.Context) <-chan struct{} {
	kq, err := unix.Kqueue()
	if err != nil {
		return nil
	}
	dir, err := unix.Open(prefsDir, unix.O_EVTONLY, 0)
	if err != nil {
		unix.Close(kq)
		return nil
	}
	// the directory sees a file saved by replacing it; the file itself, one written in place
	watch := func(fd int) error {
		ev := unix.Kevent_t{}
		unix.SetKevent(&ev, fd, unix.EVFILT_VNODE, unix.EV_ADD|unix.EV_CLEAR)
		ev.Fflags = unix.NOTE_WRITE | unix.NOTE_EXTEND | unix.NOTE_DELETE | unix.NOTE_RENAME | unix.NOTE_ATTRIB
		_, err := unix.Kevent(kq, []unix.Kevent_t{ev}, nil, nil)
		return err
	}
	file := -1
	watchFile := func() { // again after each change: a replaced file is a new one
		if file >= 0 {
			unix.Close(file) // closing drops its registration
		}
		if file, _ = unix.Open(filepath.Join(prefsDir, "preferences.plist"), unix.O_EVTONLY, 0); file >= 0 {
			watch(file)
		}
	}
	if watch(dir) != nil {
		unix.Close(dir)
		unix.Close(kq)
		return nil
	}
	// Register a user event so ctx cancellation wakes Kevent without closing kq from another goroutine.
	stopEv := unix.Kevent_t{Ident: 1, Filter: unix.EVFILT_USER, Flags: unix.EV_ADD | unix.EV_CLEAR}
	if _, err := unix.Kevent(kq, []unix.Kevent_t{stopEv}, nil, nil); err != nil {
		unix.Close(dir)
		unix.Close(kq)
		return nil
	}
	watchFile()
	changed := make(chan struct{}, 1)
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			wake := unix.Kevent_t{Ident: 1, Filter: unix.EVFILT_USER, Fflags: unix.NOTE_TRIGGER}
			_, _ = unix.Kevent(kq, []unix.Kevent_t{wake}, nil, nil)
		case <-done:
		}
	}()
	go func() {
		defer close(done)
		defer unix.Close(kq)
		defer unix.Close(dir)
		defer func() {
			if file >= 0 {
				unix.Close(file)
			}
		}()
		events := make([]unix.Kevent_t, 4)
		for {
			n, err := unix.Kevent(kq, nil, events, nil)
			if err != nil {
				if err == unix.EINTR {
					continue
				}
				return
			}
			for i := 0; i < n; i++ {
				if events[i].Filter == unix.EVFILT_USER {
					return
				}
			}
			watchFile()
			select {
			case changed <- struct{}{}:
			default:
			}
		}
	}()
	return changed
}
