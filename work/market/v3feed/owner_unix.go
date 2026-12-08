//go:build linux || darwin || freebsd || openbsd || netbsd || dragonfly

package v3feed

import(
	"errors"
	"os"
	"golang.org/x/sys/unix"
)

func tryOwnerLock(f *os.File)error{
	e:=unix.Flock(int(f.Fd()),unix.LOCK_EX|unix.LOCK_NB)
	if errors.Is(e,unix.EWOULDBLOCK)||errors.Is(e,unix.EAGAIN){return ErrOwnerHeld}
	return e
}
func unlockOwner(f *os.File){_ = unix.Flock(int(f.Fd()),unix.LOCK_UN)}
