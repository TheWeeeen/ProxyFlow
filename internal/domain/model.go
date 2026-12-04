package domain

import (
	"context"
	"encoding/json"
	"time"
)

type Server struct {
	ID         string          `json:"id"`
	Name       string          `json:"name"`
	Type       string          `json:"type"`
	Config     json.RawMessage `json:"-"`
	Sources    []string        `json:"sources,omitempty"`
	PublicOnly bool            `json:"public_only"`
}

type Profile struct {
	Name     string `json:"name"`
	Address  string `json:"address"`
	Port     int    `json:"port"`
	Type     string `json:"type"`
	ServerID string `json:"server_id"`
	Enabled  bool   `json:"enabled"`
	Policy   Policy `json:"policy"`
	Auth     bool   `json:"auth"`
}

type Subscription struct {
	ID           int64         `json:"id"`
	Name         string        `json:"name"`
	URL          string        `json:"-"`
	Interval     time.Duration `json:"-"`
	Updated      int64         `json:"updated_unix"`
	Public       bool          `json:"public"`
	LastAttempt  int64         `json:"-"`
	LastError    bool          `json:"-"`
	Revision     int64         `json:"-"`
	Pending      bool          `json:"-"`
	StageRefresh bool          `json:"-"`
}

type Group struct {
	Name    string   `json:"name"`
	Parent  string   `json:"parent,omitempty"`
	Nodes   []string `json:"nodes,omitempty"`
	Dynamic bool     `json:"dynamic"`
	Working bool     `json:"working"`
	Filter  Policy   `json:"filter"`
}

type CatalogEntry struct {
	Name    string `json:"name"`
	URL     string `json:"url"`
	Enabled bool   `json:"enabled"`
}

type Inventory struct {
	Traffic         TrafficConfig       `json:"traffic"`
	SourceRevisions map[int64]int64     `json:"-"`
	Groups          []Group             `json:"groups"`
	Servers         []Server            `json:"servers"`
	Profiles        []Profile           `json:"profiles"`
	Routes          map[string][]string `json:"-"`
}

type AutostartState struct {
	Supported bool   `json:"supported"`
	Enabled   bool   `json:"enabled"`
	Reason    string `json:"reason,omitempty"`
}

type Engine interface {
	Apply(context.Context, Inventory) error
	Healthy(context.Context) bool
	Close()
}
