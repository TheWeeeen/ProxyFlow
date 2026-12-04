package application

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net"
	"regexp"
	"time"

	"proxyflow/internal/discovery"
	"proxyflow/internal/domain"
	"proxyflow/internal/subscriptions"
)

type Repository interface {
	SaveTraffic(context.Context, domain.TrafficConfig) error
	UpdateSubscriptionInterval(context.Context, string, time.Duration) error
	ResolveRefreshes(context.Context, map[int64]int64, bool) error
	SaveGroup(context.Context, domain.Group) error
	RemoveGroup(context.Context, string) error
	RecordRefreshFailure(context.Context, domain.Subscription) error
	Catalog(context.Context) ([]domain.CatalogEntry, error)
	SaveCatalog(context.Context, domain.CatalogEntry) error
	Import(context.Context, domain.Subscription, []domain.Server) (int64, error)
	Snapshot(context.Context) (domain.Inventory, error)
	Subscriptions(context.Context) ([]domain.Subscription, error)
	SaveProfile(context.Context, domain.Profile, bool) error
	Remove(context.Context, string, string) error
	Record(context.Context, domain.Observation) error
	History(context.Context, time.Time, int) ([]domain.Observation, error)
	PruneHistory(context.Context, time.Time) error
}

type Service struct {
	Autostart interface {
		State() (domain.AutostartState, error)
		Set(bool) error
	}
	CheckTrafficPermission func() error
	Store                  Repository
	DeferRefresh           func(context.Context) bool
	Validate               func(context.Context, []domain.Server) error
	CheckCredentials       func(string) error
}

var namePattern = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N} ._-]{0,63}$`)

func (s Service) Import(ctx context.Context, data []byte) (int, error) {
	nodes, err := subscriptions.Parse(data)
	if err != nil {
		return 0, err
	}
	if err = s.Validate(ctx, nodes); err != nil {
		return 0, err
	}
	_, err = s.Store.Import(ctx, domain.Subscription{}, nodes)
	return len(nodes), err
}

type ImportResult struct {
	subscriptions.ParseReport
	Accepted int `json:"accepted"`
	Filtered int `json:"filtered"`
}

func (s Service) ImportPartial(ctx context.Context, data []byte, name string) (ImportResult, error) {
	nodes, result, err := s.prepareImport(ctx, data, false)
	if err != nil {
		return result, err
	}
	_, err = s.Store.Import(ctx, domain.Subscription{Name: name}, nodes)
	return result, err
}

func (s Service) Subscription(ctx context.Context, source domain.Subscription) (int64, error) {
	id, _, err := s.ImportSubscription(ctx, source)
	return id, err
}

func (s Service) ImportSubscription(ctx context.Context, source domain.Subscription) (_ int64, _ ImportResult, resultErr error) {
	if source.Pending {
		return 0, ImportResult{}, errors.New("предыдущее обновление подписки применяется")
	}
	if source.ID != 0 {
		defer func() {
			if resultErr != nil && ctx.Err() == nil {
				_ = s.Store.RecordRefreshFailure(ctx, source)
			}
		}()
	}
	if !namePattern.MatchString(source.Name) || source.Interval < time.Minute || source.Interval > 30*24*time.Hour {
		return 0, ImportResult{}, errors.New("ожидаются короткое имя (буквы, цифры, пробел, точка, дефис, подчёркивание) и интервал от минуты до 30 дней")
	}
	if source.Public {
		if _, err := discovery.PublicURL(source.URL); err != nil {
			return 0, ImportResult{}, err
		}
	}
	data, err := subscriptions.Download(ctx, source.URL, source.Public)
	if err != nil {
		return 0, ImportResult{}, err
	}
	nodes, result, err := s.prepareImport(ctx, data, source.Public)
	if err != nil {
		return 0, result, err
	}
	source.StageRefresh = s.DeferRefresh != nil && s.DeferRefresh(ctx)
	id, err := s.Store.Import(ctx, source, nodes)
	return id, result, err
}

func (s Service) prepareImport(ctx context.Context, data []byte, public bool) ([]domain.Server, ImportResult, error) {
	nodes, report, err := subscriptions.ParsePartial(data)
	result := ImportResult{ParseReport: report}
	if err != nil {
		return nil, result, err
	}
	if public {
		original := len(nodes)
		nodes, err = discovery.PinNodes(ctx, nodes)
		result.Filtered = original - len(nodes)
		if err != nil {
			return nil, result, err
		}
	}
	// An unavailable engine must not turn every input entry into a rejection.
	budget := 0
	var accepted []domain.Server
	var validate func([]domain.Server) error
	validate = func(batch []domain.Server) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if budget == 0 {
			result.Rejected += len(batch)
			return nil
		}
		budget--
		if err := s.Validate(ctx, batch); err == nil {
			accepted = append(accepted, batch...)
		} else if len(batch) == 1 {
			result.Rejected++
		} else {
			mid := len(batch) / 2
			if err := validate(batch[:mid]); err != nil {
				return err
			}
			return validate(batch[mid:])
		}
		return nil
	}
	for start := 0; start < len(nodes); start += 128 {
		budget = 24
		if err := validate(nodes[start:min(start+128, len(nodes))]); err != nil {
			return nil, result, err
		}
	}
	if len(accepted) == 0 {
		return nil, result, errors.New("Mihomo не принял ни одного узла")
	}
	result.Accepted = len(accepted)
	return accepted, result, nil
}

func NextRefresh(source domain.Subscription) int64 {
	if source.URL == "" {
		return 0
	}
	return max(source.Updated+int64(source.Interval/time.Second), source.LastAttempt+60)
}

type SourceStat struct {
	domain.Subscription
	IntervalMinutes int    `json:"interval_minutes"`
	State           string `json:"state"`
	Next            int64  `json:"next_unix,omitempty"`
	Nodes           int    `json:"nodes"`
	Working         int    `json:"working"`
}

func (s Service) SourceStats(ctx context.Context) ([]SourceStat, error) {
	items, err := s.Store.Subscriptions(ctx)
	if err != nil {
		return nil, err
	}
	inventory, err := s.Store.Snapshot(ctx)
	if err != nil {
		return nil, err
	}
	history, err := s.Store.History(ctx, time.Now().Add(-3*time.Minute), 12000)
	if err != nil {
		return nil, err
	}
	latest := make(map[string]domain.Observation)
	for _, sample := range history {
		latest[sample.ServerID] = sample
	}
	counts := make(map[string][2]int)
	for _, node := range inventory.Servers {
		for _, name := range node.Sources {
			count := counts[name]
			count[0]++
			if sample := latest[node.ID]; sample.OK && (!node.PublicOnly || sample.HTTPS) {
				count[1]++
			}
			counts[name] = count
		}
	}
	out := make([]SourceStat, 0, len(items))
	for _, source := range items {
		count := counts[source.Name]
		stat := SourceStat{Subscription: source, IntervalMinutes: int(source.Interval / time.Minute), Nodes: count[0], Working: count[1], Next: NextRefresh(source), State: "ready"}
		if source.Pending {
			stat.State = "applying"
		} else if source.LastError {
			stat.State = "refresh-failed"
		}
		out = append(out, stat)
	}
	return out, nil
}

func (s Service) SaveProfile(ctx context.Context, p domain.Profile, edit bool) error {
	if err := validateFilters(&p.Policy); err != nil {
		return err
	}
	if len(p.Policy.Groups) > 100 {
		return errors.New("слишком много групп в профиле")
	}
	if len(p.Policy.Groups) > 0 {
		inventory, err := s.Store.Snapshot(ctx)
		if err != nil {
			return err
		}
		for _, name := range p.Policy.Groups {
			found := false
			for _, group := range inventory.Groups {
				if group.Name == name {
					found = true
					break
				}
			}
			if !found {
				return errors.New("выбранная группа отсутствует")
			}
		}
	}
	ip := net.ParseIP(p.Address)
	if !namePattern.MatchString(p.Name) || ip == nil || !ip.IsLoopback() || p.Port < 1 || p.Port > 65535 {
		return errors.New("ожидаются короткое имя, loopback-адрес и порт 1–65535")
	}
	switch p.Type {
	case "http", "socks5", "mixed":
	default:
		return errors.New("тип прокси должен быть http, socks5 или mixed")
	}
	p.Address = ip.String()
	switch p.Policy.Mode {
	case "", "manual":
		if p.ServerID == "" {
			return errors.New("укажите сервер для ручного маршрута")
		}
	case "smart", "fastest", "low-latency", "stable", "failover", "load-balance", "custom":
		p.ServerID = ""
	default:
		return errors.New("неизвестная стратегия маршрутизации")
	}
	if len(p.Policy.Candidates) > 1000 || p.Policy.MinSuccess < 0 || p.Policy.MinSuccess > 1 || p.Policy.MinMbps < 0 || p.Policy.MaxLatencyMS < 0 {
		return errors.New("некорректные фильтры маршрута")
	}
	for key, weight := range p.Policy.Weights {
		switch key {
		case "speed", "latency", "stability", "availability", "trust", "service":
		default:
			return errors.New("неизвестный вес маршрута")
		}
		if weight < 0 || math.IsNaN(weight) || math.IsInf(weight, 0) || weight > 1e6 {
			return errors.New("некорректный вес маршрута")
		}
	}
	if p.Enabled && p.Auth && s.CheckCredentials != nil {
		if err := s.CheckCredentials(p.Name); err != nil {
			return err
		}
	}
	if err := s.Store.SaveProfile(ctx, p, edit); err != nil {
		return fmt.Errorf("не удалось сохранить профиль: проверьте имя, порт и идентификатор сервера")
	}
	return nil
}
