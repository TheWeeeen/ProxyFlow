package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"proxyflow/internal/application"
	"proxyflow/internal/autostart"
	"proxyflow/internal/discovery"
	"proxyflow/internal/domain"
	"proxyflow/internal/engine/mihomo"
	"proxyflow/internal/storage"
	"proxyflow/internal/subscriptions"
	"proxyflow/internal/supervisor"
)

var version = "0.1.0-dev"

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := run(ctx, os.Args[1:]); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func flags(name, usage string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.Usage = func() { fmt.Fprintln(os.Stderr, usage); fs.PrintDefaults() }
	return fs
}

func parse(fs *flag.FlagSet, args []string) error {
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("лишние аргументы. Используйте --help")
	}
	return nil
}

func run(ctx context.Context, args []string) error {
	root := flags("proxyflow", "proxyflow [--dir PATH] [--mihomo PATH] [--json] COMMAND\n"+
		"Команды: init, install-engine, start, stop, restart, status, doctor, import, servers, subscriptions, proxy, discovery, routing, traffic, dashboard, logs, config, run, version\n"+
		"Справка: proxyflow COMMAND --help")
	dir := root.String("dir", os.Getenv("PROXYFLOW_DIR"), "каталог данных")
	binary := root.String("mihomo", "", "путь к Mihomo")
	machine := root.Bool("json", false, "структурированный вывод")
	if err := root.Parse(args); err != nil {
		return err
	}
	args = root.Args()
	if len(args) == 0 || args[0] == "help" {
		root.Usage()
		return nil
	}
	command, args := args[0], args[1:]
	if command == "version" {
		if err := parse(flags(command, "proxyflow version"), args); err != nil {
			return err
		}
		return output(*machine, map[string]string{"version": version}, version)
	}
	if *dir == "" {
		userDir, err := os.UserConfigDir()
		if err != nil {
			return err
		}
		*dir = filepath.Join(userDir, "ProxyFlow")
	}
	dataDir, err := filepath.Abs(*dir)
	if err != nil {
		return err
	}
	if command == "install-engine" {
		if err := parse(flags(command, "proxyflow install-engine"), args); err != nil {
			return err
		}
		path, err := mihomo.Install(ctx, dataDir)
		if err != nil {
			return err
		}
		return output(*machine, map[string]string{"mihomo": path}, path)
	}
	if command == "restart" || command == "stop" || command == "start" || command == "status" {
		if err := parse(flags(command, "proxyflow "+command), args); err != nil {
			return err
		}
		var status supervisor.Status
		if command == "restart" || command == "stop" {
			status, err = lifecycle(ctx, dataDir, *binary, false)
			if err != nil {
				return err
			}
		}
		if command == "restart" || command == "start" {
			status, err = lifecycle(ctx, dataDir, *binary, true)
			if err != nil {
				return err
			}
		}
		if command == "status" {
			status, err = supervisor.Contact(ctx, dataDir, false)
		}
		if err != nil {
			return err
		}
		return output(*machine, status, fmt.Sprintf("ProxyFlow запущен: %t; Mihomo готов: %t %s", status.Running, status.Healthy, status.Error))
	}
	if command == "doctor" {
		if err := parse(flags(command, "proxyflow doctor"), args); err != nil {
			return err
		}
		found, err := mihomo.Resolve(*binary, dataDir)
		if err != nil {
			return err
		}
		if err = mihomo.CheckVersion(ctx, found); err != nil {
			return err
		}
		return output(*machine, map[string]string{"mihomo": found, "data_dir": dataDir}, "Mihomo: "+found+"\nДанные: "+dataDir)
	}
	switch command {
	case "init", "run", "import", "servers", "subscriptions", "proxy", "discovery", "routing", "traffic", "dashboard", "logs", "config":
	default:
		return errors.New("неизвестная команда. Используйте --help")
	}
	if command == "init" || command == "run" {
		if err := parse(flags(command, "proxyflow "+command), args); err != nil {
			return err
		}
	}
	store, err := storage.Open(ctx, dataDir)
	if err != nil {
		return err
	}
	defer store.Close()
	app := application.Service{Store: store, Autostart: autostart.Current(dataDir), CheckTrafficPermission: application.CheckTrafficPermission, DeferRefresh: func(ctx context.Context) bool {
		status, err := supervisor.Contact(ctx, dataDir, false)
		return err == nil && status.Running
	}, CheckCredentials: func(name string) error {
		return mihomo.CheckCredentials(dataDir, name)
	}, Validate: func(ctx context.Context, nodes []domain.Server) error {
		found, err := mihomo.Resolve(*binary, dataDir)
		if err != nil {
			return err
		}
		return mihomo.Validate(ctx, found, dataDir, nodes)
	}}
	switch command {
	case "traffic":
		return trafficCommand(ctx, app, args, *machine)
	case "dashboard":
		if err := parse(flags(command, "proxyflow dashboard"), args); err != nil {
			return err
		}
		location, err := supervisor.Dashboard(dataDir)
		if err != nil {
			return err
		}
		return output(*machine, map[string]string{"url": location, "session_file": filepath.Join(dataDir, "supervisor.json")}, location+"\n"+filepath.Join(dataDir, "supervisor.json"))
	case "routing", "logs", "config":
		sub, opts := subcommand(args)
		if command == "routing" && sub != "status" && sub != "" {
			return errors.New("ожидается routing status")
		}
		if err := parse(flags(command, "proxyflow "+command), opts); err != nil {
			return err
		}
		body, err := supervisor.Call(ctx, dataDir, "GET", "/api/"+command, nil)
		if err != nil {
			return err
		}
		return output(*machine, json.RawMessage(body), strings.TrimSpace(string(body)))
	case "discovery":
		return discoveryCommand(ctx, app, args, *machine)
	case "init":
		return output(*machine, map[string]string{"data_dir": dataDir}, "Данные: "+dataDir)
	case "run":
		found, err := mihomo.Resolve(*binary, dataDir)
		if err != nil {
			return err
		}
		engine, err := mihomo.New(found, dataDir)
		if err != nil {
			return err
		}
		if err := engine.EnableProbes(os.Getenv("PROXYFLOW_PROBE_URL")); err != nil {
			engine.Close()
			return err
		}
		return supervisor.Run(ctx, dataDir, app, engine)
	case "import":
		fs := flags(command, "proxyflow import [--file PATH] (по умолчанию stdin)")
		path := fs.String("file", "", "файл с ключами или конфигурацией")
		strict := fs.Bool("strict", false, "отклонить весь импорт при любой неподдерживаемой записи")
		if err := parse(fs, args); err != nil {
			return err
		}
		data, err := readInput(*path)
		if err != nil {
			return err
		}
		var result application.ImportResult
		if *strict {
			result.Accepted, err = app.Import(ctx, data)
		} else {
			result, err = app.ImportPartial(ctx, data, "")
		}
		if err != nil {
			return err
		}
		return output(*machine, map[string]int{"parsed": result.Accepted, "rejected": result.Rejected, "duplicates": result.Duplicates}, fmt.Sprintf("Принято: %d; пропущено: %d; дубли: %d", result.Accepted, result.Rejected, result.Duplicates))
	case "servers":
		sub, opts := subcommand(args)
		fs := flags(command, "proxyflow servers list | info --id ID | test [--id ID] [--full]")
		id := fs.String("id", "", "идентификатор узла")
		full := fs.Bool("full", false, "измерить скорость, IP и доступность сервисов")
		if err := parse(fs, opts); err != nil {
			return err
		}
		snapshot, err := store.Snapshot(ctx)
		if err != nil {
			return err
		}
		switch sub {
		case "test":
			var ids []string
			if *id != "" {
				ids = []string{*id}
			}
			body, _ := json.Marshal(map[string]any{"ids": ids, "full": *full})
			_, err := supervisor.Call(ctx, dataDir, "POST", "/api/probes", body)
			if err != nil {
				return err
			}
			return output(*machine, map[string]bool{"queued": true}, "Проверка поставлена в очередь")
		case "list":
			return records(*machine, snapshot.Servers, func(n domain.Server) string { return n.ID + "  " + n.Type + "  " + n.Name })
		case "info":
			for _, n := range snapshot.Servers {
				if n.ID == *id {
					return output(*machine, n, n.ID+"  "+n.Type+"  "+n.Name)
				}
			}
			return errors.New("сервер не найден")
		default:
			return errors.New("ожидается servers list или servers info")
		}
	case "subscriptions":
		return subscriptionCommand(ctx, app, args, *machine)
	case "proxy":
		return proxyCommand(ctx, app, args, *machine)
	}
	return nil
}

func subscriptionCommand(ctx context.Context, app application.Service, args []string, machine bool) error {
	sub, opts := subcommand(args)
	fs := flags("subscriptions", "proxyflow subscriptions add|edit|list|update|remove [options]")
	name := fs.String("name", "", "имя подписки")
	file := fs.String("file", "", "файл с одним HTTPS URL (по умолчанию stdin)")
	interval := fs.Duration("interval", 24*time.Hour, "период обновления")
	bulk := fs.Bool("bulk", false, "прочитать строки вида ИМЯ HTTPS_URL и добавить до 32 подписок")
	if err := parse(fs, opts); err != nil {
		return err
	}
	switch sub {
	case "edit":
		return app.Store.UpdateSubscriptionInterval(ctx, *name, *interval)
	case "add":
		data, err := readInput(*file)
		if err != nil {
			return err
		}
		if *bulk {
			items := make([]domain.Subscription, 0)
			for _, line := range strings.Split(string(data), "\n") {
				fields := strings.Fields(line)
				if len(fields) == 0 {
					continue
				}
				if len(fields) != 2 || len(items) >= 32 {
					return errors.New("ожидается до 32 строк вида ИМЯ HTTPS_URL")
				}
				items = append(items, domain.Subscription{Name: fields[0], URL: fields[1], Interval: *interval})
			}
			return addBatch(ctx, app, items, machine)
		}
		id, err := app.Subscription(ctx, domain.Subscription{Name: *name, URL: strings.TrimSpace(string(data)), Interval: *interval})
		if err != nil {
			return err
		}
		return output(machine, map[string]int64{"id": id}, fmt.Sprintf("Подписка добавлена: %d", id))
	case "remove":
		return app.Store.Remove(ctx, "subscription", *name)
	case "update", "list":
		items, err := app.Store.Subscriptions(ctx)
		if err != nil {
			return err
		}
		if sub == "list" {
			private := make([]domain.Subscription, 0)
			for _, item := range items {
				if !item.Public {
					private = append(private, item)
				}
			}
			return records(machine, private, func(s domain.Subscription) string { return fmt.Sprintf("%d  %s  %s", s.ID, s.Name, s.Interval) })
		}
		var found bool
		var failed int
		for _, s := range items {
			if s.Public || (*name != "" && s.Name != *name) {
				continue
			}
			found = true
			if _, err := app.Subscription(ctx, s); err != nil {
				failed++
				fmt.Fprintf(os.Stderr, "%s: %s\n", s.Name, err)
			}
		}
		if !found {
			return errors.New("подписки не найдены")
		}
		if failed > 0 {
			return fmt.Errorf("не обновлено подписок: %d", failed)
		}
		return nil
	default:
		return errors.New("используйте subscriptions --help")
	}
}

type addResult struct {
	Name  string `json:"name"`
	ID    int64  `json:"id,omitempty"`
	Error string `json:"error,omitempty"`
}

func addBatch(ctx context.Context, app application.Service, items []domain.Subscription, machine bool) error {
	if len(items) == 0 {
		return errors.New("список подписок пуст")
	}
	results := make([]addResult, len(items))
	jobs := make(chan int)
	var wg sync.WaitGroup
	for range min(4, len(items)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				id, err := app.Subscription(ctx, items[i])
				results[i] = addResult{Name: items[i].Name, ID: id}
				if err != nil {
					results[i].Error = "подписку не удалось обработать"
				}
			}
		}()
	}
	for i := range items {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	if err := records(machine, results, func(r addResult) string { return fmt.Sprintf("%s %d %s", r.Name, r.ID, r.Error) }); err != nil {
		return err
	}
	for _, r := range results {
		if r.Error != "" {
			return errors.New("некоторые подписки не обработаны")
		}
	}
	return nil
}

func discoveryCommand(ctx context.Context, app application.Service, args []string, machine bool) error {
	sub, opts := subcommand(args)
	fs := flags("discovery", "proxyflow discovery sources|add|scan|run|remove [options]")
	name := fs.String("name", "", "имя публичного источника")
	file := fs.String("file", "", "файл с опубликованным HTTPS URL (по умолчанию stdin)")
	repo := fs.String("github", "", "публичный репозиторий owner/repo")
	ref := fs.String("ref", "", "ветка или commit")
	path := fs.String("path", "", "путь к опубликованной подписке в GitHub")
	interval := fs.Duration("interval", 24*time.Hour, "период обновления")
	if err := parse(fs, opts); err != nil {
		return err
	}
	switch sub {
	case "scan":
		items, err := discovery.GitHubDirectory(ctx, *name, *repo, *ref, *path, *interval)
		if err != nil {
			return err
		}
		saved, err := app.Store.Subscriptions(ctx)
		if err != nil {
			return err
		}
		existing := make(map[string]bool)
		for _, s := range saved {
			existing[s.URL] = true
		}
		var pending []domain.Subscription
		for _, item := range items {
			if !existing[item.URL] {
				pending = append(pending, item)
			}
		}
		if len(pending) == 0 {
			return output(machine, map[string]int{"new": 0}, "Новых источников нет")
		}
		return addBatch(ctx, app, pending, machine)
	case "sources":
		stats, err := app.SourceStats(ctx)
		if err != nil {
			return err
		}
		out := make([]application.SourceStat, 0)
		for _, s := range stats {
			if s.Public {
				out = append(out, s)
			}
		}
		return records(machine, out, func(s application.SourceStat) string { return fmt.Sprintf("%s  %d/%d", s.Name, s.Working, s.Nodes) })
	case "add":
		var remote string
		var err error
		if *repo != "" {
			remote, err = discovery.GitHubFile(*repo, *ref, *path)
		} else {
			var data []byte
			data, err = readInput(*file)
			remote = strings.TrimSpace(string(data))
		}
		if err != nil {
			return err
		}
		return addBatch(ctx, app, []domain.Subscription{{Name: *name, URL: remote, Public: true, Interval: *interval}}, machine)
	case "run", "remove":
		all, err := app.Store.Subscriptions(ctx)
		if err != nil {
			return err
		}
		out := make([]domain.Subscription, 0)
		for _, s := range all {
			if s.Public && (*name == "" || *name == s.Name) {
				out = append(out, s)
			}
		}
		if sub == "remove" {
			if *name == "" || len(out) != 1 {
				return errors.New("укажите публичный источник")
			}
			return app.Store.Remove(ctx, "discovery", *name)
		}
		return addBatch(ctx, app, out, machine)
	default:
		return errors.New("используйте discovery --help")
	}
}

func proxyCommand(ctx context.Context, app application.Service, args []string, machine bool) error {
	sub, opts := subcommand(args)
	fs := flags("proxy", "proxyflow proxy create|list|edit|start|stop|remove [options]")
	name := fs.String("name", "", "имя профиля")
	address := fs.String("address", "", "loopback-адрес (при создании по умолчанию 127.0.0.1)")
	port := fs.Int("port", 0, "порт")
	kind := fs.String("type", "", "http, socks5 или mixed (при создании по умолчанию mixed)")
	node := fs.String("server", "", "идентификатор сервера")
	mode := fs.String("mode", "", "manual, smart, fastest, low-latency, stable, failover, load-balance или custom")
	policyFile := fs.String("policy", "", "JSON-файл с фильтрами и весами маршрута")
	auth := fs.Bool("auth", false, "требовать учётные данные из auth/ИМЯ.json в каталоге данных")
	if err := parse(fs, opts); err != nil {
		return err
	}
	var policy domain.Policy
	var changeAuth bool
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "auth" {
			changeAuth = true
		}
	})
	if *policyFile != "" {
		data, err := readInput(*policyFile)
		if err != nil {
			return err
		}
		if err = json.Unmarshal(data, &policy); err != nil {
			return errors.New("некорректная политика маршрута")
		}
	}
	if *mode != "" {
		policy.Mode = *mode
	}
	snapshot, err := app.Store.Snapshot(ctx)
	if err != nil {
		return err
	}
	switch sub {
	case "list":
		return records(machine, snapshot.Profiles, func(p domain.Profile) string {
			return fmt.Sprintf("%s  %s  %s  %s  enabled=%t", p.Name, p.Type, fmt.Sprintf("%s:%d", p.Address, p.Port), p.ServerID, p.Enabled)
		})
	case "remove":
		return app.Store.Remove(ctx, "profile", *name)
	case "create":
		if *address == "" {
			*address = "127.0.0.1"
		}
		if *kind == "" {
			*kind = "mixed"
		}
		return app.SaveProfile(ctx, domain.Profile{Name: *name, Address: *address, Port: *port, Type: *kind, ServerID: *node, Enabled: true, Policy: policy, Auth: *auth}, false)
	case "edit", "start", "stop":
		for _, p := range snapshot.Profiles {
			if p.Name != *name {
				continue
			}
			switch sub {
			case "edit":
				if changeAuth {
					p.Auth = *auth
				}
				if *policyFile != "" {
					p.Policy = policy
				}
				if *mode != "" {
					p.Policy.Mode = *mode
				}
				if *address != "" {
					p.Address = *address
				}
				if *port != 0 {
					p.Port = *port
				}
				if *kind != "" {
					p.Type = *kind
				}
				if *node != "" {
					p.ServerID = *node
				}
			case "start":
				p.Enabled = true
			case "stop":
				p.Enabled = false
			}
			return app.SaveProfile(ctx, p, true)
		}
		return errors.New("профиль не найден")
	default:
		return errors.New("используйте proxy --help")
	}
}

func subcommand(args []string) (string, []string) {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return "", args
	}
	return args[0], args[1:]
}

func readInput(path string) ([]byte, error) {
	if path == "" || path == "-" {
		return subscriptions.Read(os.Stdin)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.New("не удалось открыть входной файл")
	}
	defer f.Close()
	return subscriptions.Read(f)
}

func output(machine bool, data any, human string) error {
	if machine {
		return json.NewEncoder(os.Stdout).Encode(data)
	}
	_, err := fmt.Fprintln(os.Stdout, human)
	return err
}

func records[T any](machine bool, items []T, format func(T) string) error {
	if machine {
		return output(true, items, "")
	}
	for _, item := range items {
		if _, err := fmt.Fprintln(os.Stdout, format(item)); err != nil {
			return err
		}
	}
	return nil
}

func lifecycle(ctx context.Context, dir, binary string, start bool) (supervisor.Status, error) {
	status, err := supervisor.Contact(ctx, dir, !start)
	if err != nil {
		return status, err
	}
	if start && status.Running {
		return status, nil
	}
	if !start && !status.Running {
		return status, nil
	}
	if start {
		found, err := mihomo.Resolve(binary, dir)
		if err != nil {
			return status, err
		}
		executable, err := os.Executable()
		if err != nil {
			return status, err
		}
		if err = supervisor.Launch(executable, dir, found); err != nil {
			return status, err
		}
	}
	wait, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		status, err = supervisor.Contact(wait, dir, false)
		if err != nil {
			return status, err
		}
		if start && status.Healthy && status.Error == "" || !start && !status.Running {
			return status, nil
		}
		select {
		case <-wait.Done():
			return status, errors.New("фоновый процесс или Mihomo не подтвердил переход. Проверьте status или запустите run")
		case <-tick.C:
		}
	}
}
