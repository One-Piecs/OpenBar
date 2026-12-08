//go:build !windows && !linux && !darwin && !freebsd && !openbsd && !netbsd && !dragonfly

package v3feed

import("errors";"os")
func tryOwnerLock(*os.File)error{return errors.New("V3 owner locking unsupported on this platform")}
func unlockOwner(*os.File){}
