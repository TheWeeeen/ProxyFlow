package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"time"
	"unsafe"

	webview "github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"

	"proxyflow/internal/application"
	"proxyflow/internal/autostart"
	"proxyflow/internal/domain"
	"proxyflow/internal/engine/mihomo"
	"proxyflow/internal/storage"
	"proxyflow/internal/supervisor"
)

var user32 = windows.NewLazySystemDLL("user32.dll")
var windowTitle, _ = windows.UTF16PtrFromString("ProxyFlow")

func main() {
	runtime.LockOSThread()
	if err := run(); err != nil && !errors.Is(err, errSetupCancelled) {
		if slices.Contains(os.Args[1:], "--background") {
			os.Exit(1)
		}
		message, _ := windows.UTF16PtrFromString(err.Error())
		user32.NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(message)), uintptr(unsafe.Pointer(windowTitle)), 0x10)
	}
}

func run() error {
	options, err := parseDesktopOptions(os.Args[1:])
	if err != nil {
		return err
	}
	dir := options.Dir
	if dir == "" {
		config, err := os.UserConfigDir()
		if err != nil {
			return errors.New("не удалось открыть каталог настроек Windows")
		}
		dir = filepath.Join(config, "ProxyFlow")
	}
	dir, err = filepath.Abs(dir)
	if err != nil || os.MkdirAll(dir, 0700) != nil {
		return errors.New("не удалось подготовить каталог данных ProxyFlow")
	}
	if options.Background {
		return startBackground(dir)
	}
	lock, err := os.OpenFile(filepath.Join(dir, "desktop.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return errors.New("не удалось открыть каталог данных ProxyFlow")
	}
	defer lock.Close()
	if err = windows.LockFileEx(windows.Handle(lock.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &windows.Overlapped{}); err != nil {
		if errors.Is(err, windows.ERROR_LOCK_VIOLATION) && activateWindow() {
			return nil
		}
		return errors.New("не удалось открыть работающий экземпляр ProxyFlow")
	}
	if err := prepareWebView(); err != nil {
		return err
	}
	view := webview.NewWithOptions(webview.WebViewOptions{
		DataPath:      filepath.Join(dir, "webview"),
		AutoFocus:     true,
		WindowOptions: webview.WindowOptions{Title: "ProxyFlow", Width: 1180, Height: 780, Center: true, IconId: 1},
	})
	if view == nil {
		return errors.New("Windows не смогла открыть окно ProxyFlow. Требуется Microsoft Edge WebView2 Runtime.")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	start := make(chan struct{}, 1)
	if err := view.Bind("retrySetup", func() {
		select {
		case start <- struct{}{}:
		default:
		}
	}); err != nil {
		return err
	}
	view.SetHtml(setupPage)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-ctx.Done():
				return
			case <-start:
			}
			stage := func(message string) {
				showSetup(view, message, false)
			}
			stage("Проверяем наличие Mihomo")
			if err := startDesktop(ctx, dir, view, stage); err != nil && ctx.Err() == nil {
				showSetup(view, err.Error(), true)
			}
		}
	}()
	if err := view.Bind("exitDesktop", func() {
		view.Dispatch(view.Destroy)
	}); err != nil {
		cancel()
		<-done
		return err
	}
	view.Run()
	cancel()
	<-done
	return nil
}

func activateWindow() bool {
	class, _ := windows.UTF16PtrFromString("webview")
	for range 30 {
		handle, _, _ := user32.NewProc("FindWindowW").Call(uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(windowTitle)))
		if handle != 0 {
			if minimized, _, _ := user32.NewProc("IsIconic").Call(handle); minimized != 0 {
				user32.NewProc("ShowWindow").Call(handle, 9)
			}
			user32.NewProc("SetForegroundWindow").Call(handle)
			return true
		}
		time.Sleep(100 * time.Millisecond)
	}
	return false
}

func showSetup(view webview.WebView, message string, retry bool) {
	text, _ := json.Marshal(message)
	state, _ := json.Marshal(retry)
	view.Dispatch(func() { view.Eval("showSetup(" + string(text) + ", " + string(state) + ")") })
}

func startDesktop(ctx context.Context, dir string, view webview.WebView, stage func(string)) error {
	status, err := supervisor.Contact(ctx, dir, false)
	if err == nil && status.Running {
		if err := openDashboard(dir, view); err != nil {
			return err
		}
		<-ctx.Done()
		stop, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		_, _ = supervisor.Contact(stop, dir, true)
		return nil
	}
	binary, err := mihomo.Resolve("", dir)
	if err == nil {
		err = mihomo.CheckVersion(ctx, binary)
	}
	if err != nil {
		stage("Загружаем официальный Mihomo и проверяем контрольную сумму")
		binary, err = mihomo.Install(ctx, dir)
		if err != nil {
			return err
		}
	}
	stage("Открываем настройки и запускаем локальное управление")
	store, err := storage.Open(ctx, dir)
	if err != nil {
		return errors.New("не удалось открыть настройки ProxyFlow")
	}
	defer store.Close()
	engine, err := mihomo.New(binary, dir)
	if err != nil {
		return errors.New("не удалось подготовить каталог Mihomo")
	}
	if err := engine.EnableProbes(os.Getenv("PROXYFLOW_PROBE_URL")); err != nil {
		engine.Close()
		return err
	}
	app := application.Service{Store: store,
		Autostart:              autostart.Current(dir),
		CheckTrafficPermission: application.CheckTrafficPermission,
		Validate: func(ctx context.Context, nodes []domain.Server) error {
			return mihomo.Validate(ctx, binary, dir, nodes)
		},
		CheckCredentials: func(name string) error { return mihomo.CheckCredentials(dir, name) },
	}
	engineCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- supervisor.Run(engineCtx, dir, app, engine) }()
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	timeout := time.NewTimer(8 * time.Second)
	defer timeout.Stop()
	for {
		select {
		case err := <-result:
			return err
		case <-ctx.Done():
			return <-result
		case <-timeout.C:
			cancel()
			<-result
			return errors.New("локальное управление не отвечает")
		case <-ticker.C:
			if status, err := supervisor.Contact(ctx, dir, false); err == nil && status.Running {
				if err := openDashboard(dir, view); err != nil {
					cancel()
					<-result
					return err
				}
				return <-result
			}
		}
	}
}

func openDashboard(dir string, view webview.WebView) error {
	url, token, err := supervisor.DesktopSession(dir)
	if err != nil {
		return errors.New("не удалось открыть локальный интерфейс")
	}
	target, _ := json.Marshal(url)
	key, _ := json.Marshal(token)
	view.Dispatch(func() {
		view.Init("if (window.top === window && location.href === " + string(target) + ") { window.proxyflowToken = " + string(key) + " }")
		view.Navigate(url)
	})
	return nil
}

const setupPage = `<!doctype html>
<html lang="ru"><meta charset="utf-8"><title>ProxyFlow</title>
<style>
:root{color-scheme:light dark}body{font:16px 'Segoe UI',sans-serif;margin:0;min-height:100vh;display:grid;place-items:center}
main{width:min(420px,85vw)}h1{font-size:32px;margin:0 0 16px}p{line-height:1.5}progress{width:100%;accent-color:#39897a}
button{font:inherit;padding:.6rem 1rem;margin-top:10px}
</style>
<main><h1>ProxyFlow</h1><p id="stage" role="status">Подготовка к запуску</p><progress id="progress" aria-label="Подготовка"></progress>
<button id="retry" hidden>Повторить</button></main>
<script>
const stage = document.getElementById('stage');
const progress = document.getElementById('progress');
const retry = document.getElementById('retry');
function showSetup(text, failed) {
  stage.textContent = text;
  progress.hidden = failed;
  retry.hidden = !failed;
}
function start() {
  showSetup('Подготовка к запуску', false);
  window.retrySetup();
}
retry.onclick = start;
window.addEventListener('DOMContentLoaded', start);
</script></html>`
