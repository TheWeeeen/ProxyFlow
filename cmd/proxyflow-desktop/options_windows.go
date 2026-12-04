package main

import (
	"errors"
	"flag"
	"io"
	"os"
	"os/exec"
	"path/filepath"

	"golang.org/x/sys/windows"
)

type desktopOptions struct {
	Dir        string
	Background bool
}

func parseDesktopOptions(args []string) (desktopOptions, error) {
	var options desktopOptions
	fs := flag.NewFlagSet("ProxyFlow", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&options.Dir, "dir", os.Getenv("PROXYFLOW_DIR"), "каталог данных")
	fs.BoolVar(&options.Background, "background", false, "запустить прокси без окна")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
		return options, errors.New("неверные параметры запуска ProxyFlow")
	}
	return options, nil
}

func startBackground(dir string) error {
	exe, err := os.Executable()
	if err != nil {
		return errors.New("не удалось найти приложение")
	}
	cli := filepath.Join(filepath.Dir(exe), "proxyflow-cli.exe")
	command := exec.Command(cli, "--dir", dir, "start")
	command.SysProcAttr = &windows.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	if err := command.Run(); err != nil {
		return errors.New("не удалось запустить прокси в фоне")
	}
	return nil
}
