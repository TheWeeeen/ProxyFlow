package domain

import (
	"context"
	"time"
)

type Policy struct {
	Groups       []string           `json:"groups,omitempty"`
	Mode         string             `json:"mode,omitempty"`
	Candidates   []string           `json:"candidates,omitempty"`
	Protocol     string             `json:"protocol,omitempty"`
	Country      string             `json:"country,omitempty"`
	Source       string             `json:"source,omitempty"`
	Service      string             `json:"service,omitempty"`
	AllowPublic  bool               `json:"allow_public,omitempty"`
	MinMbps      float64            `json:"min_mbps,omitempty"`
	MaxLatencyMS float64            `json:"max_latency_ms,omitempty"`
	MinSuccess   float64            `json:"min_success,omitempty"`
	Weights      map[string]float64 `json:"weights,omitempty"`
}

func (p Policy) Automatic() bool { return p.Mode != "" && p.Mode != "manual" }

type Observation struct {
	HTTPS     bool           `json:"https,omitempty"`
	ServerID  string         `json:"server_id"`
	At        time.Time      `json:"at"`
	OK        bool           `json:"ok"`
	LatencyMS float64        `json:"latency_ms,omitempty"`
	ConnectMS float64        `json:"connect_ms,omitempty"`
	DownMbps  float64        `json:"down_mbps,omitempty"`
	UpMbps    float64        `json:"up_mbps,omitempty"`
	IP        string         `json:"ip,omitempty"`
	Country   string         `json:"country,omitempty"`
	Services  map[string]int `json:"services,omitempty"`
}

type ProbeEngine interface {
	Probe(context.Context, string, bool) Observation
}

type Decision struct {
	Profile  string    `json:"profile"`
	Mode     string    `json:"mode"`
	Selected string    `json:"selected,omitempty"`
	Reserves []string  `json:"reserves,omitempty"`
	Since    time.Time `json:"since"`
}
