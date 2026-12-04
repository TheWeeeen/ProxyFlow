package main

import (
	"context"
	"encoding/json"
	"errors"
	"proxyflow/internal/application"
	"proxyflow/internal/domain"
)

func trafficCommand(ctx context.Context, app application.Service, args []string, machine bool) error {
	sub, opts := subcommand(args)
	fs := flags("traffic", "proxyflow traffic show|presets|set --file PATH|enable|disable")
	path := fs.String("file", "", "JSON с enabled и rules (для set)")
	if err := parse(fs, opts); err != nil {
		return err
	}
	if sub == "presets" {
		return output(true, domain.TrafficPresets(), "")
	}
	snapshot, err := app.Store.Snapshot(ctx)
	if err != nil {
		return err
	}
	config := snapshot.Traffic
	switch sub {
	case "", "show":
		return output(true, config, "")
	case "set":
		if *path == "" {
			return errors.New("укажите --file с JSON-настройками")
		}
		data, err := readInput(*path)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(data, &config); err != nil {
			return errors.New("некорректный JSON настроек трафика")
		}
	case "enable":
		config.Enabled = true
	case "disable":
		config.Enabled = false
	default:
		return errors.New("ожидается traffic show, presets, set, enable или disable")
	}
	if err := app.SaveTraffic(ctx, config); err != nil {
		return err
	}
	return output(machine, map[string]bool{"enabled": config.Enabled}, "Правила сохранены. Запущенный ProxyFlow применит их автоматически.")
}
