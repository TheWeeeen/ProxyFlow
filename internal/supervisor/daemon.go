package supervisor

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"proxyflow/internal/application"
	"proxyflow/internal/domain"
	"proxyflow/internal/routing"
	"proxyflow/web"
)

type Status struct {
	TrafficActive bool              `json:"traffic_active"`
	TrafficError  string            `json:"traffic_error,omitempty"`
	Running       bool              `json:"running"`
	Healthy       bool              `json:"healthy"`
	Error         string            `json:"error,omitempty"`
	Ports         map[string]string `json:"ports,omitempty"`
}

type endpoint struct {
	Address string
	Token   string
}

func Run(ctx context.Context, dir string, app application.Service, engine domain.Engine) error {
	app.DeferRefresh = func(context.Context) bool { return true }
	var serving bool
	defer func() {
		if !serving {
			engine.Close()
		}
	}()
	file, err := os.OpenFile(filepath.Join(dir, "supervisor.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer file.Close()
	if err = lock(file); err != nil {
		return errors.New("ProxyFlow уже запущен")
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer l.Close()
	var token [32]byte
	rand.Read(token[:])
	info := endpoint{l.Addr().String(), hex.EncodeToString(token[:])}
	body, _ := json.Marshal(info)
	f, err := os.CreateTemp(dir, "supervisor-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(body)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	path := filepath.Join(dir, "supervisor.json")
	if err = os.Rename(f.Name(), path); err != nil {
		return err
	}
	defer os.Remove(path)

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var mu sync.Mutex
	status := Status{Running: true}
	decisions := make(map[string]domain.Decision)
	jobs := make(chan probeJob, 1)
	probeProgress := &probeState{}
	events := &eventLog{}
	events.add("supervisor-started")
	mux := http.NewServeMux()
	showStatus := func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		jsonReply(w, status)
	}
	mux.HandleFunc("GET /status", showStatus)
	mux.HandleFunc("GET /api/status", showStatus)
	mux.HandleFunc("POST /stop", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
		cancel()
	})
	mux.HandleFunc("GET /api/routing", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		jsonReply(w, decisions)
	})
	mux.HandleFunc("POST /api/probes", func(w http.ResponseWriter, r *http.Request) {
		var job probeJob
		if !decode(w, r, &job) {
			return
		}
		inventory, err := app.Store.Snapshot(r.Context())
		if err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		known := make(map[string]bool)
		for _, node := range inventory.Servers {
			known[node.ID] = true
		}
		if len(job.IDs) == 0 {
			for _, node := range inventory.Servers {
				if !node.PublicOnly && len(job.IDs) < 16 {
					job.IDs = append(job.IDs, node.ID)
				}
			}
		}
		if len(job.IDs) == 0 || len(job.IDs) > 16 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		seen := make(map[string]bool)
		for _, id := range job.IDs {
			if !known[id] || seen[id] {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			seen[id] = true
		}
		select {
		case jobs <- job:
			events.add("probes-queued")
			w.WriteHeader(http.StatusAccepted)
		default:
			w.WriteHeader(http.StatusTooManyRequests)
		}
	})
	registerAPI(mux, app, events)
	registerDesktopAPI(ctx, mux, app, events, probeProgress)
	mux.Handle("GET /", web.Handler())
	server := http.Server{Handler: mux, ReadHeaderTimeout: 2 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 20 * time.Second, MaxHeaderBytes: 16 << 10}
	server.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
		if r.Host != info.Address {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+info.Address {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if r.Method == "GET" && (r.URL.Path == "/" || strings.HasPrefix(r.URL.Path, "/assets/")) {
			mux.ServeHTTP(w, r)
			return
		}
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+info.Token)) != 1 {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		mux.ServeHTTP(w, r)
	})
	go server.Serve(l)
	defer func() {
		closing, stop := context.WithTimeout(context.Background(), 2*time.Second)
		defer stop()
		server.Shutdown(closing)
	}()
	serving = true
	defer engine.Close()
	go refresh(ctx, app, events)
	if prober, ok := engine.(domain.ProbeEngine); ok {
		go probeLoop(ctx, app, prober, jobs, probeProgress, func() []string {
			mu.Lock()
			defer mu.Unlock()
			ids := make([]string, 0, len(decisions))
			for _, decision := range decisions {
				if decision.Selected != "" {
					ids = append(ids, decision.Selected)
				}
			}
			sort.Strings(ids)
			return ids
		})
	}

	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	var applied domain.Inventory
	var previousDesired domain.Inventory
	var nextRetry time.Time
	var quality map[string]routing.Quality
	var qualityRefresh time.Time
	for ctx.Err() == nil {
		inventory, err := app.Store.Snapshot(ctx)
		revisions := inventory.SourceRevisions
		inventory.SourceRevisions = nil
		var attempted bool
		var desired map[string]domain.Decision
		var ports map[string]string
		trafficError := ""
		if inventory.Traffic.Enabled {
			if permission := app.TrafficPermission(); permission != nil {
				trafficError = permission.Error()
				inventory.Traffic.Enabled = false
			}
		}
		healthy := runtimeHealthy(ctx, engine, applied.Traffic.Enabled)
		if err == nil {
			now := time.Now()
			for _, p := range inventory.Profiles {
				if p.Enabled && !now.Before(qualityRefresh) {
					var history []domain.Observation
					if history, err = app.Store.History(ctx, now.Add(-20*time.Minute), 12000); err == nil {
						quality = routing.Aggregate(history)
						qualityRefresh = now.Add(2 * time.Second)
					}
					break
				}
			}
			if err == nil {
				// An absent TUN must not make ports owned by the live engine
				// look like foreign listeners while recovering its adapter.
				ports = isolateBusyPorts(&inventory, applied, healthy || engine.Healthy(ctx))
				mu.Lock()
				status.Ports = ports
				mu.Unlock()
				desired = buildRoutes(now, &inventory, quality, decisions)
				inventory.Groups = nil
			}
		}
		message := ""
		if err != nil {
			message = "не удалось прочитать настройки"
		} else if !healthy || !reflect.DeepEqual(applied, inventory) {
			if !reflect.DeepEqual(previousDesired, inventory) || time.Now().After(nextRetry) {
				attempted = true
				previousDesired = inventory
				if err = engine.Apply(ctx, inventory); err == nil {
					applied = inventory
					nextRetry = time.Time{}
				} else {
					nextRetry = time.Now().Add(3 * time.Second)
				}
				healthy = runtimeHealthy(ctx, engine, applied.Traffic.Enabled)
			}
			if !reflect.DeepEqual(applied, inventory) {
				message = "изменения не применены или Mihomo недоступен"
			}
		}
		if len(revisions) != 0 && ctx.Err() == nil {
			confirmed := err == nil && healthy && reflect.DeepEqual(applied, inventory)
			if confirmed || (attempted && err != nil) {
				if finishErr := app.Store.ResolveRefreshes(ctx, revisions, confirmed); finishErr != nil {
					events.add("source-apply-resolution-failed")
				} else if !confirmed {
					events.add("source-refresh-rolled-back")
					nextRetry = time.Time{}
				}
			}
		}
		mu.Lock()
		if err == nil && reflect.DeepEqual(applied, inventory) {
			for name, d := range desired {
				if d.Selected != decisions[name].Selected {
					events.add("route-changed")
				}
			}
			decisions = desired
		}
		if trafficError == "" && inventory.Traffic.Enabled && (!healthy || !reflect.DeepEqual(applied, inventory)) {
			trafficError = "TUN не применён: проверьте права администратора, драйвер и другие VPN"
		}
		status = Status{Running: true, Healthy: healthy, Error: message, Ports: ports, TrafficActive: healthy && applied.Traffic.Enabled, TrafficError: trafficError}
		mu.Unlock()
		select {
		case <-ctx.Done():
		case <-tick.C:
		}
	}
	return nil
}

func runtimeHealthy(ctx context.Context, engine domain.Engine, traffic bool) bool {
	if !engine.Healthy(ctx) {
		return false
	}
	if traffic {
		if checker, ok := engine.(interface{ TrafficReady() bool }); ok {
			return checker.TrafficReady()
		}
	}
	return true
}

func isolateBusyPorts(desired *domain.Inventory, applied domain.Inventory, healthy bool) map[string]string {
	active := make(map[int]string)
	if healthy {
		for _, profile := range applied.Profiles {
			if profile.Enabled {
				active[profile.Port] = profile.Address
			}
		}
	}
	blocked := make(map[string]string)
	profiles := desired.Profiles[:0]
	for _, profile := range desired.Profiles {
		if !profile.Enabled {
			continue
		}
		if active[profile.Port] != profile.Address {
			listener, err := net.Listen("tcp", net.JoinHostPort(profile.Address, strconv.Itoa(profile.Port)))
			if err != nil {
				blocked[profile.Name] = "Порт занят. Выберите другой порт в настройках профиля."
				continue
			}
			listener.Close()
		}
		profiles = append(profiles, profile)
	}
	desired.Profiles = profiles
	return blocked
}

func jsonReply(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(data)
}

func decode(w http.ResponseWriter, r *http.Request, target any) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20))
	d.DisallowUnknownFields()
	if d.Decode(target) != nil || d.Decode(new(any)) != io.EOF {
		w.WriteHeader(http.StatusBadRequest)
		return false
	}
	return true
}

func refresh(ctx context.Context, app application.Service, events *eventLog) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			items, err := app.Store.Subscriptions(ctx)
			if err != nil {
				continue
			}
			catalog, err := app.Store.Catalog(ctx)
			if err != nil {
				continue
			}
			disabled := make(map[string]bool)
			for _, entry := range catalog {
				disabled[entry.URL] = !entry.Enabled
			}
			for _, s := range items {
				if s.URL != "" && !s.Pending && !(s.Public && disabled[s.URL]) && time.Now().Unix() >= application.NextRefresh(s) {
					if _, err := app.Subscription(ctx, s); err != nil {
						events.add("scheduled-refresh-failed")
					} else {
						events.add("scheduled-refresh")
					}
				}
			}
		}
	}
}

func Launch(executable, dir, binary string) error {
	cmd := exec.Command(executable, "--dir", dir, "--mihomo", binary, "run")
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

func Contact(ctx context.Context, dir string, stop bool) (Status, error) {
	data, err := os.ReadFile(filepath.Join(dir, "supervisor.json"))
	if errors.Is(err, os.ErrNotExist) {
		return Status{}, nil
	}
	if err != nil {
		return Status{}, err
	}
	var e endpoint
	if json.Unmarshal(data, &e) != nil {
		return Status{}, errors.New("повреждены данные фонового процесса")
	}
	host, _, err := net.SplitHostPort(e.Address)
	if err != nil || host != "127.0.0.1" || len(e.Token) != 64 {
		return Status{}, errors.New("некорректный адрес фонового процесса")
	}
	method, path := http.MethodGet, "/status"
	if stop {
		method, path = http.MethodPost, "/stop"
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://"+e.Address+path, bytes.NewReader(nil))
	if err != nil {
		return Status{}, err
	}
	req.Header.Set("Authorization", "Bearer "+e.Token)
	client := http.Client{Timeout: time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	res, err := client.Do(req)
	if err != nil {
		return Status{}, nil
	}
	defer res.Body.Close()
	if stop && res.StatusCode == http.StatusNoContent {
		return Status{Running: true}, nil
	}
	if res.StatusCode != http.StatusOK {
		return Status{}, errors.New("фоновый процесс отклонил запрос")
	}
	var result Status
	err = json.NewDecoder(res.Body).Decode(&result)
	return result, err
}
