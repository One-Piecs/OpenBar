//go:build openbar_v3_native && hub_native_sdk

package v3feed

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"testing"
	"time"
)

func TestLocalOwnerIndependentLifetime(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	ln, err := net.Listen("tcp4", "127.0.0.1:44131")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	o, err := OpenLocalOwner(ctx, LocalOwnerConfig{DataDir: filepath.Join(home, "market"), Scope: "fixture", RetentionAllowed: true})
	cancel()
	if err != nil {
		t.Fatal(err)
	}
	defer o.Close(context.Background())
	a, err := o.Client(1)
	if err != nil {
		t.Fatal(err)
	}
	a.Close()
	b, err := o.Client(1000)
	if err != nil {
		t.Fatal(err)
	}
	p, err := b.Permissions(context.Background())
	if err != nil || p.Status != "auth_required" {
		t.Fatal(p, err)
	}
	if err = o.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err = o.Client(1); !errors.Is(err, ErrNativeOwnerClosed) {
		t.Fatal(err)
	}
	if err = o.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
}
