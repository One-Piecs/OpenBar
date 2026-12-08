//go:build windows

package v3feed

import(
	"errors"
	"os"
	"golang.org/x/sys/windows"
)

func tryOwnerLock(f *os.File)error{
	e:=windows.LockFileEx(windows.Handle(f.Fd()),windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY,0,1,0,new(windows.Overlapped))
	if errors.Is(e,windows.ERROR_LOCK_VIOLATION){return ErrOwnerHeld}
	return e
}
func unlockOwner(f *os.File){_ = windows.UnlockFileEx(windows.Handle(f.Fd()),0,1,0,new(windows.Overlapped))}
