package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"candle/market/v3feed"
)

func parseV3NativeLaunch(args []string) (*v3feed.LocalOwnerConfig, error) {
	if len(args) == 0 {
		return nil, nil
	}
	if args[0] != "--v3-native-hub" {
		for _, arg := range args {
			if strings.HasPrefix(arg, "--v3-native-hub") {
				return nil, errors.New("misplaced V3 Native Hub mode")
			}
		}
		return nil, nil
	}
	fs := flag.NewFlagSet("v3-native-hub", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	c := &v3feed.LocalOwnerConfig{}
	fs.StringVar(&c.DataDir, "data-dir", "", "absolute V3 data directory")
	fs.StringVar(&c.ClientID, "client-id", "", "existing V3 OAuth client ID")
	fs.StringVar(&c.Scope, "scope", "", "explicit history scope")
	fs.StringVar(&c.FactorSource, "factor-source", "", "registered factor source")
	fs.BoolVar(&c.RetentionAllowed, "allow-retention", false, "authorize local retention")
	stopped := fs.Bool("confirm-owner-stopped", false, "all competing owners stopped")
	if err := fs.Parse(args[1:]); err != nil || fs.NArg() != 0 || !*stopped || !c.RetentionAllowed || !filepath.IsAbs(c.DataDir) || c.Scope == "" {
		return nil, errors.New("usage: OpenBar --v3-native-hub -data-dir ABS_PATH -scope SCOPE [-client-id ID] [-factor-source SOURCE] -allow-retention -confirm-owner-stopped")
	}
	return c, nil
}
func closeV3NativeOwner(owner *v3feed.LocalOwner) {
	if owner == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := owner.Close(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "Native V3 owner drain incomplete")
	}
}
