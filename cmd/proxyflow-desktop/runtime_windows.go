package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var errSetupCancelled = errors.New("установка WebView2 отменена")

const runtimeHash = "32b9a5803be0d338b20f3faf9bd0932bead82320158c03d3807eddca081494b4"
const runtimeKey = `SOFTWARE\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`

func hasWebView() bool {
	for _, root := range []registry.Key{registry.LOCAL_MACHINE, registry.CURRENT_USER} {
		for _, view := range []uint32{registry.WOW64_32KEY, registry.WOW64_64KEY} {
			key, err := registry.OpenKey(root, runtimeKey, registry.QUERY_VALUE|view)
			if err != nil {
				continue
			}
			version, _, err := key.GetStringValue("pv")
			key.Close()
			if err == nil && version != "" && version != "0.0.0.0" {
				return true
			}
		}
	}
	return false
}

func prepareWebView() error {
	if hasWebView() {
		return nil
	}
	self, err := os.Executable()
	if err != nil {
		return errors.New("не удалось найти установщик WebView2")
	}
	setup := filepath.Join(filepath.Dir(self), "WebView2Setup.exe")
	file, err := os.Open(setup)
	if err != nil {
		return errors.New("требуется Microsoft Edge WebView2. Распакуйте все файлы архива ProxyFlow")
	}
	hash := sha256.New()
	n, err := io.Copy(hash, io.LimitReader(file, 8<<20))
	file.Close()
	if err != nil || n == 8<<20 || hex.EncodeToString(hash.Sum(nil)) != runtimeHash {
		return errors.New("контрольная сумма установщика WebView2 не совпадает")
	}
	for {
		message := "Для открытия ProxyFlow требуется Microsoft Edge WebView2. Запустить установку Microsoft?"
		text, _ := windows.UTF16PtrFromString(message)
		answer, _, _ := user32.NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(windowTitle)), 0x24)
		if answer != 6 {
			return errSetupCancelled
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		_ = exec.CommandContext(ctx, setup, "/install").Run()
		cancel()
		if hasWebView() {
			return nil
		}
		text, _ = windows.UTF16PtrFromString("Установка Microsoft Edge WebView2 не завершилась. Проверьте подключение к интернету и повторите попытку.")
		answer, _, _ = user32.NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(windowTitle)), 0x15)
		if answer != 4 {
			return errors.New("установка WebView2 не завершилась")
		}
	}
}
