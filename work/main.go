//go:build !signalbot

// Command candle is a candlestick chart of Binance's spot markets.
package main

import (
	"candle/market/v3child"
	"candle/market/v3feed"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
	_ "time/tzdata" // the zones the settings offer, on machines without Go

	"github.com/egoist/mygo"
	_ "github.com/egoist/mygo/locales/zh-Hans" // MyGo's own controls and menus in Chinese
	_ "github.com/egoist/mygo/locales/zh-Hant"
	"github.com/egoist/mygo/ui"

	"candle/lang"
	"candle/market"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--v3-bundle-info" {
		if len(os.Args) != 2 {
			os.Exit(2)
		}
		digest, ok := v3child.BundleDigest()
		if json.NewEncoder(os.Stdout).Encode(map[string]any{"available": ok, "hub_commit": v3ChildHubCommit, "hub_sha256": digest}) != nil {
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--v3-sync" {
		if err := runV3Sync(context.Background(), os.Args[2:], os.Getenv("LB_HUB_TOKEN"), os.Stdout, os.Stderr); err != nil && !errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--v3-doctor" {
		if err := runV3Doctor(context.Background(), os.Args[2:], os.Getenv("LB_HUB_TOKEN"), os.Stdout, os.Stderr); err != nil && !errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--v3-replay-workspace" {
		if err := runV3ReplayWindow(os.Args[2:]); err != nil && !errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--v3-journal" {
		if err := runV3Journal(context.Background(), os.Args[2:], os.Getenv("LB_HUB_TOKEN"), os.Stdout, os.Stderr); err != nil && !errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--v3-research-replay" {
		if err := runV3ResearchReplay(context.Background(), os.Args[2:], os.Stdout, os.Stderr); err != nil && !errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--v3-research-workspace" {
		if err := runV3ResearchWindow(os.Args[2:]); err != nil && !errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--v3-research-preview" {
		if err := runV3ResearchPreview(context.Background(), os.Args[2:], os.Getenv("LB_HUB_TOKEN"), os.Stdout, os.Stderr); err != nil && !errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--research-preview" {
		if err := runResearchPreview(context.Background(), os.Args[2:], os.Stdout, os.Stderr); err != nil && !errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--research-workspace" {
		if err := runResearchWindow(os.Args[2:]); err != nil && !errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	nativeOpts, nativeErr := parseV3NativeLaunch(os.Args[1:])
	if nativeErr != nil {
		fmt.Fprintln(os.Stderr, nativeErr)
		os.Exit(2)
	}
	if nativeOpts != nil {
		os.Args = os.Args[:1]
	}
	childOpts, childErr := parseV3ChildLaunch(os.Args[1:])
	if childErr != nil {
		fmt.Fprintln(os.Stderr, childErr)
		os.Exit(2)
	}
	if childOpts != nil {
		os.Args = os.Args[:1]
	}
	if reservedResearchArgs(os.Args[1:]) {
		fmt.Fprintln(os.Stderr, "Unknown or misplaced research mode; use an exact research entry as the first argument. Normal startup not attempted.")
		os.Exit(2)
	}
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	hideAppFiles()
	file := settingsPath()
	// MyGo's updater asks GitHub with http.DefaultClient: the system proxy
	// for it too.
	http.DefaultTransport.(*http.Transport).Proxy = market.SystemProxy
	tr := http.DefaultTransport.(*http.Transport).Clone()
	bin := market.Binance{HTTP: &http.Client{Transport: tr, Timeout: 30 * time.Second}}
	var win *mygo.Window
	set := loadSettings(file)
	var nativeOwner *v3feed.LocalOwner
	if nativeOpts != nil {
		if set.HubV2 || set.HubOff || os.Getenv("OPENBAR_V3_HUB_URL") != "" || os.Getenv("OPENBAR_V3_LAN_CA_FILE") != "" || os.Getenv("OPENBAR_V3_LAN_TOKEN") != "" {
			fmt.Fprintln(os.Stderr, "Native V3 requires enabled V3 settings and no external Hub/LAN configuration")
			os.Exit(2)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		nativeOwner, nativeErr = v3feed.OpenLocalOwner(ctx, *nativeOpts)
		cancel()
		if nativeErr != nil {
			fmt.Fprintln(os.Stderr, nativeErr)
			os.Exit(1)
		}
		defer closeV3NativeOwner(nativeOwner)
	}
	var ownedChild *v3child.Child
	if childOpts != nil {
		base := strings.TrimSpace(os.Getenv("OPENBAR_V3_HUB_URL"))
		if set.HubV2 || set.HubOff || (base != "" && base != v3child.Base) {
			fmt.Fprintln(os.Stderr, "V3 child requires enabled V3 settings and default loopback address")
			os.Exit(2)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		ownedChild, childErr = v3child.Start(ctx, *childOpts)
		cancel()
		if childErr != nil {
			fmt.Fprintln(os.Stderr, childErr)
			os.Exit(1)
		}
		defer ownedChild.Stop()
		// The transient token is not saved in settings or passed on argv.
		if os.Setenv("LB_HUB_TOKEN", ownedChild.Token()) != nil || os.Setenv("OPENBAR_V3_HUB_URL", v3child.Base) != nil {
			_ = ownedChild.Stop()
			os.Exit(1)
		}
	}
	applyTheme(set.Chart.Theme)
	// Goroutines can post before WhenReady below has made win (seen on
	// Windows); WhenReady queues them until then and runs them after it.
	a := newApplication(set, file, bin, func(fn func()) {
		mygo.App.WhenReady(func() { win.Update(fn) })
	})
	a.v3LocalChild = ownedChild != nil
	a.v3NativeOwner = nativeOwner
	a.upd = myGoUpdates()
	a.icons.dir = iconDir()
	a.notifyDesktop = func(title, body string) {
		mygo.NewNotification(mygo.NotificationOptions{Title: title, Body: body}).Show()
	}
	a.copyImage = mygo.Clipboard.WriteImage
	a.saveImage = func(name string, png []byte) (string, error) {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent: win, Title: lang.T("保存图表图片"), DefaultPath: name,
			Filters: []mygo.FileFilter{{Name: "PNG", Extensions: []string{"png"}}},
		})
		if err != nil || path == "" {
			return "", err
		}
		return path, os.WriteFile(path, png, 0o644)
	}
	a.openExternal = mygo.Shell.OpenExternal
	mygo.App.OnQuit(func() { a.close() })
	a.saveCSV = func(name string, data []byte) (string, error) {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent: win, Title: lang.T("导出 CSV 数据"), DefaultPath: name,
			Filters: []mygo.FileFilter{{Name: "CSV", Extensions: []string{"csv"}}},
		})
		if err != nil || path == "" {
			return "", err
		}
		return path, os.WriteFile(path, data, 0o644)
	}
	jsonFiles := []mygo.FileFilter{{Name: "JSON", Extensions: []string{"json"}}}
	a.syncer.saveFile = func(name string, data []byte) (string, error) {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: win, Title: lang.T("导出配置"), DefaultPath: name, Filters: jsonFiles})
		if err != nil || path == "" {
			return "", err
		}
		return path, os.WriteFile(path, data, 0o644)
	}
	a.syncer.openFile = func() ([]byte, error) {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: win, Title: lang.T("导入配置"), Filters: jsonFiles})
		if err != nil || len(paths) == 0 {
			return nil, err
		}
		return os.ReadFile(paths[0])
	}
	a.syncer.pickDir = func() (string, error) {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: win, Title: lang.T("选择同步文件夹"), Directory: true, CreateDirectories: true})
		if err != nil || len(paths) == 0 {
			return "", err
		}
		return paths[0], nil
	}
	// English for those who read no Chinese; Traditional Chinese readers
	// get OpenBar's Simplified, and MyGo's own controls in Traditional.
	mygo.App.SetLanguages("en", "zh-Hans", "zh-Hant")
	a.lang = language{chosen: mygo.App.ChosenLocale, choose: mygo.App.SetLocale}
	mygo.App.OnLocaleChanged(func(tag string) {
		lang.Set(tag)
		a.setMenu()
	})
	mygo.App.OnSecondInstance(func([]string, string) {
		if win != nil {
			win.Show()
			win.Restore()
			win.Focus()
		}
	})
	mygo.App.WhenReady(func() {
		lang.Set(mygo.App.Locale())
		a.setMenu()
		win = mygo.NewWindow(mygo.WindowOptions{
			Title: "OpenBar", Width: 1320, Height: 820, MinWidth: 960, MinHeight: 560, StateKey: "main",
			TitleBarStyle: mygo.TitleBarHidden, TitleBarHeight: tabBarHeight,
			Content: ui.View(a.render),
		})
		win.OnClosed(a.shutdown)
		a.start()
	})
	if err := mygo.App.Run(); err != nil {
		if ownedChild != nil {
			_ = ownedChild.Stop()
		}
		closeV3NativeOwner(nativeOwner)
		os.Exit(1)
	}
}

func runResearchWindow(args []string) error {
	ctx := context.Background()
	opts, err := parseResearchOptions(ctx, args, os.Stderr)
	if err != nil {
		return err
	}
	w, err := newResearchWorkspaceTimeline(ctx, opts)
	if err != nil {
		return err
	}
	mygo.App.SetLanguages("en", "zh-Hans", "zh-Hant")
	mygo.App.OnLocaleChanged(func(tag string) { lang.Set(tag) })
	mygo.App.WhenReady(func() {
		lang.Set(mygo.App.Locale())
		mygo.NewWindow(mygo.WindowOptions{
			Title: lang.T("离线研究工作区"), Width: 1120, Height: 760, MinWidth: 960, MinHeight: 560,
			Content: ui.View(w.render),
		})
	})
	return mygo.App.Run()
}

func runV3ResearchWindow(args []string) error {
	s, err := openV3Preview(context.Background(), args, os.Getenv("LB_HUB_TOKEN"), os.Stderr, true)
	if err != nil {
		return err
	}
	defer s.close()
	w := newV3Workspace(s.refresh, s.replace, s.autoInterval, s.autoBatches)
	defer func() { w.close(); w.wait() }()
	mygo.App.SetLanguages("en", "zh-Hans", "zh-Hant")
	mygo.App.OnLocaleChanged(func(tag string) { lang.Set(tag) })
	mygo.App.OnQuit(w.close)
	mygo.App.WhenReady(func() {
		lang.Set(mygo.App.Locale())
		win := mygo.NewWindow(mygo.WindowOptions{
			Title: "V3 Research Workspace", Width: 1120, Height: 800, MinWidth: 960, MinHeight: 560,
			Content: ui.View(w.render),
		})
		w.notify = func() { win.Update(func() {}) }
		win.OnClosed(w.close)
		w.start(1)
	})
	return mygo.App.Run()
}

func runV3ReplayWindow(args []string) error {
	w, seq, e := openV3ReplayWorkspace(context.Background(), args, os.Stderr)
	if e != nil {
		return e
	}
	defer w.close()
	mygo.App.SetLanguages("en", "zh-Hans", "zh-Hant")
	mygo.App.OnLocaleChanged(func(tag string) { lang.Set(tag) })
	mygo.App.OnQuit(w.close)
	mygo.App.WhenReady(func() {
		lang.Set(mygo.App.Locale())
		win := mygo.NewWindow(mygo.WindowOptions{Title: "V3 Replay Workspace", Width: 1120, Height: 800, MinWidth: 960, MinHeight: 650, Content: ui.View(w.render)})
		w.notify = func() { win.Update(func() {}) }
		win.OnClosed(w.close)
		w.start(seq)
	})
	return mygo.App.Run()
}
