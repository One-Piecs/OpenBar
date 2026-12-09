//go:build !openbar_v3_native || !hub_native_sdk

package v3feed

import "context"

// A stock SDK build fails closed rather than using HTTP or V2.
func OpenLocalOwner(context.Context, LocalOwnerConfig) (*LocalOwner, error) {
	return nil, ErrNativeBuild
}

func NativeDesktopBuild() bool { return false }

func AuthorizeLocalDesktop(context.Context, func(string)) (string, error) {
	return "", ErrNativeBuild
}

func ResolveLocalMember(context.Context, string) (string, error) {
	return "", ErrNativeBuild
}
