package application

import (
	"context"
	"errors"

	"proxyflow/internal/discovery"
	"proxyflow/internal/domain"
)

func (s Service) SaveGroup(ctx context.Context, g domain.Group) error {
	if err := validateFilters(&g.Filter); err != nil {
		return err
	}
	if !namePattern.MatchString(g.Name) || len(g.Nodes) > 10000 || g.Filter.MinSuccess < 0 ||
		g.Filter.MinSuccess > 1 || g.Filter.MinMbps < 0 || g.Filter.MaxLatencyMS < 0 {
		return errors.New("проверьте имя и фильтры группы")
	}
	return s.Store.SaveGroup(ctx, g)
}

func (s Service) SaveCatalog(ctx context.Context, entry domain.CatalogEntry) error {
	if !namePattern.MatchString(entry.Name) {
		return errors.New("проверьте имя источника")
	}
	url, err := discovery.PublicURL(entry.URL)
	if err != nil {
		return err
	}
	entry.URL = url
	return s.Store.SaveCatalog(ctx, entry)
}
