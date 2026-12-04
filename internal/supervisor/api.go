package supervisor

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"proxyflow/internal/application"
	"proxyflow/internal/discovery"
	"proxyflow/internal/domain"
)

type event struct {
	At   time.Time `json:"at"`
	Kind string    `json:"kind"`
}

type eventLog struct {
	mu     sync.Mutex
	values []event
}

func (l *eventLog) add(kind string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.values) >= 200 {
		copy(l.values, l.values[1:])
		l.values = l.values[:199]
	}
	l.values = append(l.values, event{time.Now().UTC(), kind})
}

func (l *eventLog) list() []event {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append(make([]event, 0, len(l.values)), l.values...)
}

func registerAPI(mux *http.ServeMux, app application.Service, events *eventLog) {
	registerTrafficAPI(mux, app, events)
	registerAutostartAPI(mux, app, events)
	mutationSlots := make(chan struct{}, 4)
	mutate := func(kind string, action func(http.ResponseWriter, *http.Request) error) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			select {
			case mutationSlots <- struct{}{}:
				defer func() { <-mutationSlots }()
			default:
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			if err := action(w, r); err != nil {
				events.add(kind + "-failed")
				if !errors.Is(err, errBadInput) {
					if kind == "profile-created" || kind == "profile-updated" || kind == "profile-removed" {
						writeError(w, err.Error())
					} else {
						w.WriteHeader(http.StatusUnprocessableEntity)
					}
				}
				return
			}
			events.add(kind)
			w.WriteHeader(http.StatusNoContent)
		}
	}
	mux.HandleFunc("GET /api/logs", func(w http.ResponseWriter, r *http.Request) { jsonReply(w, events.list()) })
	mux.HandleFunc("GET /api/config", func(w http.ResponseWriter, r *http.Request) {
		jsonReply(w, map[string]any{"local_only": true, "probe_workers": 4, "light_period_seconds": 8, "full_period_seconds": 300, "retention_days": 7})
	})
	mux.HandleFunc("GET /api/inventory", func(w http.ResponseWriter, r *http.Request) {
		data, err := app.Store.Snapshot(r.Context())
		if err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		jsonReply(w, data)
	})
	mux.HandleFunc("GET /api/history", func(w http.ResponseWriter, r *http.Request) {
		history, err := app.Store.History(r.Context(), time.Now().Add(-7*24*time.Hour), 1000)
		if err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		jsonReply(w, history)
	})
	mux.HandleFunc("GET /api/sources", func(w http.ResponseWriter, r *http.Request) {
		stats, err := app.SourceStats(r.Context())
		if err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		sort.Slice(stats, func(i, j int) bool { return stats[i].Name < stats[j].Name })
		jsonReply(w, stats)
	})
	mux.HandleFunc("POST /api/import", mutate("import", func(w http.ResponseWriter, r *http.Request) error {
		var input struct {
			Data string `json:"data"`
		}
		if err := readMutation(w, r, &input); err != nil {
			return err
		}
		_, err := app.Import(r.Context(), []byte(input.Data))
		return err
	}))
	mux.HandleFunc("POST /api/profiles", mutate("profile-created", func(w http.ResponseWriter, r *http.Request) error {
		var p domain.Profile
		if err := readMutation(w, r, &p); err != nil {
			return err
		}
		return app.SaveProfile(r.Context(), p, false)
	}))
	mux.HandleFunc("PUT /api/profiles/{name}", mutate("profile-updated", func(w http.ResponseWriter, r *http.Request) error {
		var p domain.Profile
		if err := readMutation(w, r, &p); err != nil {
			return err
		}
		if p.Name != r.PathValue("name") {
			return errors.New("имя профиля не совпадает")
		}
		return app.SaveProfile(r.Context(), p, true)
	}))
	mux.HandleFunc("DELETE /api/profiles/{name}", mutate("profile-removed", func(w http.ResponseWriter, r *http.Request) error {
		return app.Store.Remove(r.Context(), "profile", r.PathValue("name"))
	}))
	mux.HandleFunc("POST /api/sources", mutate("source-added", func(w http.ResponseWriter, r *http.Request) error {
		var input struct {
			Name            string `json:"name"`
			URL             string `json:"url"`
			Public          bool   `json:"public"`
			IntervalMinutes int    `json:"interval_minutes"`
			Repository      string `json:"repository"`
			Ref             string `json:"ref"`
			Path            string `json:"path"`
		}
		if err := readMutation(w, r, &input); err != nil {
			return err
		}
		if input.IntervalMinutes < 1 || input.IntervalMinutes > 30*24*60 {
			return errors.New("некорректный интервал")
		}
		if input.Public && input.Repository != "" {
			remote, err := discovery.GitHubFile(input.Repository, input.Ref, input.Path)
			if err != nil {
				return err
			}
			input.URL = remote
		}
		_, err := app.Subscription(r.Context(), domain.Subscription{Name: input.Name, URL: strings.TrimSpace(input.URL), Public: input.Public, Interval: time.Duration(input.IntervalMinutes) * time.Minute})
		return err
	}))
	mux.HandleFunc("POST /api/sources/{name}/refresh", mutate("source-refreshed", func(w http.ResponseWriter, r *http.Request) error {
		source, err := findSource(r.Context(), app, r.PathValue("name"))
		if err != nil {
			return err
		}
		_, err = app.Subscription(r.Context(), source)
		return err
	}))
	mux.HandleFunc("PUT /api/sources/{name}", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			IntervalMinutes int `json:"interval_minutes"`
		}
		if err := readMutation(w, r, &input); err != nil {
			return
		}
		if input.IntervalMinutes < 1 || input.IntervalMinutes > 30*24*60 {
			writeError(w, "интервал обновления должен быть от минуты до 30 дней")
			return
		}
		if err := app.Store.UpdateSubscriptionInterval(r.Context(), r.PathValue("name"), time.Duration(input.IntervalMinutes)*time.Minute); err != nil {
			writeError(w, "не удалось изменить интервал подписки")
			return
		}
		events.add("source-interval-updated")
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("DELETE /api/sources/{name}", mutate("source-removed", func(w http.ResponseWriter, r *http.Request) error {
		source, err := findSource(r.Context(), app, r.PathValue("name"))
		if err != nil {
			return err
		}
		kind := "subscription"
		if source.Public {
			kind = "discovery"
		}
		return app.Store.Remove(r.Context(), kind, source.Name)
	}))
}

func readMutation(w http.ResponseWriter, r *http.Request, out any) error {
	if !decode(w, r, out) {
		return errBadInput
	}
	return nil
}

var errBadInput = errors.New("некорректный JSON")

func findSource(ctx context.Context, app application.Service, name string) (domain.Subscription, error) {
	all, err := app.Store.Subscriptions(ctx)
	if err != nil {
		return domain.Subscription{}, err
	}
	for _, item := range all {
		if item.Name == name {
			return item, nil
		}
	}
	return domain.Subscription{}, errors.New("источник не найден")
}
