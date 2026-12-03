package supervisor

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"proxyflow/internal/application"
	"proxyflow/internal/domain"
	"proxyflow/internal/routing"
)

type importInput struct {
	IntervalMinutes int    `json:"interval_minutes,omitempty"`
	Name            string `json:"name"`
	URL             string `json:"url"`
	Data            string `json:"data"`
	Refresh         string `json:"refresh"`
	Public          bool   `json:"-"`
}

type importOutcome struct {
	Name  string `json:"name"`
	State string `json:"state"`
	Error string `json:"error,omitempty"`
	application.ImportResult
}

type imports struct {
	mu      sync.Mutex
	running bool
	items   []importOutcome
}

func (j *imports) start(ctx context.Context, app application.Service, inputs []importInput, events *eventLog) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.running {
		return false
	}
	j.running = true
	j.items = make([]importOutcome, len(inputs))
	for i, item := range inputs {
		if item.Name == "" {
			if item.URL != "" {
				digest := sha256.Sum256([]byte(item.URL))
				item.Name = fmt.Sprintf("Подписка %x", digest[:5])
			} else {
				item.Name = fmt.Sprintf("Импорт %s-%d", time.Now().Format("20060102-150405"), i+1)
			}
			inputs[i].Name = item.Name
		}
		j.items[i] = importOutcome{Name: item.Name, State: "queued"}
	}
	go j.run(ctx, app, inputs, events)
	return true
}

func (j *imports) run(ctx context.Context, app application.Service, inputs []importInput, events *eventLog) {
	defer func() {
		j.mu.Lock()
		j.running = false
		j.mu.Unlock()
	}()
	for i, item := range inputs {
		j.mu.Lock()
		j.items[i].State = "running"
		j.mu.Unlock()
		task, cancel := context.WithTimeout(ctx, 3*time.Minute)
		var accepted application.ImportResult
		var err error
		if item.Refresh != "" {
			var source domain.Subscription
			source, err = findSource(task, app, item.Refresh)
			if err == nil && source.URL != "" {
				_, accepted, err = app.ImportSubscription(task, source)
			} else if err == nil {
				err = fmt.Errorf("у источника нет HTTPS-адреса")
			}
		} else if item.URL == "" {
			accepted, err = app.ImportPartial(task, []byte(item.Data), item.Name)
		} else {
			interval := 24 * time.Hour
			if item.IntervalMinutes > 0 {
				interval = time.Duration(item.IntervalMinutes) * time.Minute
			}
			source := domain.Subscription{Name: item.Name, URL: item.URL, Public: item.Public, Interval: interval}
			var existing []domain.Subscription
			existing, err = app.Store.Subscriptions(task)
			if err == nil {
				for _, sub := range existing {
					if sub.URL == item.URL && sub.Public == item.Public {
						source = sub
						break
					}
				}
				_, accepted, err = app.ImportSubscription(task, source)
			}
		}
		cancel()
		out := importOutcome{Name: item.Name, State: "done", ImportResult: accepted}
		if err != nil {
			out.State = "failed"
			out.Error = importError(err)
			events.add("import-failed")
		} else {
			events.add("import-complete")
		}
		j.mu.Lock()
		j.items[i] = out
		j.mu.Unlock()
	}
}

func importError(err error) string {
	message := err.Error()
	for _, prefix := range []string{"WireGuard ", "OpenVPN ", "ключ WireGuard ", "неподдерживаемые параметры WireGuard", "неподдерживаемая директива OpenVPN", "неподдерживаемый блок OpenVPN", "сертификаты и ключи OpenVPN", "поддерживается OpenVPN", "не удалось загрузить HTTPS", "источник вернул ошибку HTTP", "ожидается публичный HTTPS", "неподдерживаемый или некорректный формат", "в источнике нет узлов", "Mihomo не принял", "проверка публичных узлов", "не удалось добавить подписку", "подписка изменилась", "предыдущее обновление подписки"} {
		if strings.HasPrefix(message, prefix) {
			return message
		}
	}
	return "Импорт не завершён. Проверьте источник и повторите попытку."
}

func registerDesktopAPI(ctx context.Context, mux *http.ServeMux, app application.Service, events *eventLog, probes *probeState) {
	var job imports
	mux.HandleFunc("GET /api/import-jobs", func(w http.ResponseWriter, r *http.Request) {
		job.mu.Lock()
		items := slices.Clone(job.items)
		job.mu.Unlock()
		jsonReply(w, items)
	})
	mux.HandleFunc("POST /api/import-jobs", func(w http.ResponseWriter, r *http.Request) {
		var inputs []importInput
		if !decode(w, r, &inputs) {
			return
		}
		if len(inputs) == 0 || len(inputs) > 32 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		for _, input := range inputs {
			kinds := 0
			for _, value := range []string{input.Data, input.URL, input.Refresh} {
				if value != "" {
					kinds++
				}
			}
			if kinds != 1 || len(input.Name) > 192 || input.IntervalMinutes < 0 || input.IntervalMinutes > 30*24*60 {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
		}
		if !job.start(ctx, app, inputs, events) {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.WriteHeader(http.StatusAccepted)
	})
	mux.HandleFunc("GET /api/catalog", func(w http.ResponseWriter, r *http.Request) {
		items, err := app.Store.Catalog(r.Context())
		if err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		jsonReply(w, items)
	})
	mux.HandleFunc("PUT /api/catalog", func(w http.ResponseWriter, r *http.Request) {
		var item domain.CatalogEntry
		if !decode(w, r, &item) {
			return
		}
		if err := app.SaveCatalog(r.Context(), item); err != nil {
			writeError(w, err.Error())
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /api/discovery/run", func(w http.ResponseWriter, r *http.Request) {
		items, err := app.Store.Catalog(r.Context())
		if err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		var sources []importInput
		for _, item := range items {
			if item.Enabled {
				sources = append(sources, importInput{Name: item.Name, URL: item.URL, Public: true})
			}
		}
		if len(sources) == 0 {
			writeError(w, "Включите источник в каталоге")
			return
		}
		if !job.start(ctx, app, sources, events) {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.WriteHeader(http.StatusAccepted)
	})
	mux.HandleFunc("GET /api/free-port", func(w http.ResponseWriter, r *http.Request) {
		inventory, err := app.Store.Snapshot(r.Context())
		if err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		for range 10 {
			listener, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				break
			}
			port := listener.Addr().(*net.TCPAddr).Port
			listener.Close()
			if !slices.ContainsFunc(inventory.Profiles, func(p domain.Profile) bool { return p.Port == port }) {
				jsonReply(w, map[string]int{"port": port})
				return
			}
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	mux.HandleFunc("PUT /api/groups", func(w http.ResponseWriter, r *http.Request) {
		var group domain.Group
		if !decode(w, r, &group) {
			return
		}
		if err := app.SaveGroup(r.Context(), group); err != nil {
			writeError(w, err.Error())
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("DELETE /api/groups/{name}", func(w http.ResponseWriter, r *http.Request) {
		if err := app.Store.RemoveGroup(r.Context(), r.PathValue("name")); err != nil {
			writeError(w, err.Error())
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /api/node-state", func(w http.ResponseWriter, r *http.Request) {
		now := time.Now()
		inventory, err := app.Store.Snapshot(r.Context())
		if err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		history, err := app.Store.History(r.Context(), now.Add(-20*time.Minute), 12000)
		if err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		quality := routing.Aggregate(history)
		jsonReply(w, map[string]any{
			"quality": quality, "checking": probes.active(), "membership": routing.GroupMembership(now, inventory.Groups, inventory.Servers, quality),
		})
	})
}

func writeError(w http.ResponseWriter, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusUnprocessableEntity)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}
