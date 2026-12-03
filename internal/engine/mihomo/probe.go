package mihomo

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"proxyflow/internal/domain"
)

type probeSlot struct {
	name string
	port int
}

func (e *Engine) EnableProbes(target string) error {
	e.probes = make(chan probeSlot, 4)
	e.probeTarget = target
	if target == "" {
		e.probeTarget = "https://www.gstatic.com/generate_204"
	}
	e.probeBytes = 64 << 10
	if value := os.Getenv("PROXYFLOW_PROBE_BYTES"); value != "" {
		n, err := strconv.Atoi(value)
		if err != nil || n < 0 || n > 256<<10 {
			return fmt.Errorf("PROXYFLOW_PROBE_BYTES ожидает целое от 0 до 262144")
		}
		e.probeBytes = n
	}
	e.probeService = os.Getenv("PROXYFLOW_SERVICE_URL")
	if e.probeService != "" {
		u, err := url.Parse(e.probeService)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
			return fmt.Errorf("PROXYFLOW_SERVICE_URL ожидает HTTPS URL без учётных данных")
		}
	}
	var reserved []net.Listener
	defer func() {
		for _, l := range reserved {
			l.Close()
		}
	}()
	for i := 0; i < cap(e.probes); i++ {
		l, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			return err
		}
		reserved = append(reserved, l)
		port := l.Addr().(*net.TCPAddr).Port
		e.probePorts = append(e.probePorts, port)
		e.probes <- probeSlot{fmt.Sprint("probe-", i), port}
	}
	return nil
}

func (e *Engine) Probe(ctx context.Context, id string, full bool) domain.Observation {
	sample := domain.Observation{ServerID: id, At: time.Now().UTC()}
	if e.probes == nil {
		return sample
	}
	var slot probeSlot
	select {
	case <-ctx.Done():
		return sample
	case slot = <-e.probes:
	}
	defer func() { e.probes <- slot }()
	e.probeMu.RLock()
	defer e.probeMu.RUnlock()
	body, _ := json.Marshal(map[string]string{"name": "pf-" + id})
	if !e.running() || !e.request(ctx, http.MethodPut, "/proxies/"+slot.name, body, http.StatusNoContent) {
		return sample
	}
	proxy := &url.URL{Scheme: "http", Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(slot.port)), User: url.UserPassword("probe", e.secret)}
	transport := &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true, DisableCompression: true, MaxResponseHeaderBytes: 16 << 10}
	defer transport.CloseIdleConnections()
	client := http.Client{Transport: transport, Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	started := time.Now()
	trace := &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) { sample.ConnectMS = milliseconds(time.Since(started)) }}
	status, _, _ := probeRequest(httptrace.WithClientTrace(ctx, trace), &client, http.MethodGet, e.probeTarget, nil, 1024)
	sample.LatencyMS = milliseconds(time.Since(started))
	sample.OK = status >= 200 && status < 400
	sample.HTTPS = sample.OK && strings.HasPrefix(e.probeTarget, "https://")
	if !sample.OK || !full {
		return sample
	}

	sample.Services = make(map[string]int)
	for _, service := range []struct{ name, target string }{
		{"github", "https://github.com/"},
		{"google", "https://www.google.com/generate_204"},
		{"youtube", "https://www.youtube.com/generate_204"},
		{"chatgpt", "https://chatgpt.com/"},
	} {
		status, _, _ := probeRequest(ctx, &client, http.MethodGet, service.target, nil, 0)
		sample.Services[service.name] = status
	}
	if e.probeService != "" {
		status, _, _ := probeRequest(ctx, &client, http.MethodGet, e.probeService, nil, 0)
		sample.Services["custom"] = status
	}
	status, data, _ := probeRequest(ctx, &client, http.MethodGet, "https://www.cloudflare.com/cdn-cgi/trace", nil, 4096)
	if status == 200 {
		for _, line := range strings.Split(string(data), "\n") {
			name, value, _ := strings.Cut(line, "=")
			if name == "ip" && net.ParseIP(value) != nil {
				sample.IP = value
			}
			if name == "loc" && len(value) == 2 && value[0] >= 'A' && value[0] <= 'Z' && value[1] >= 'A' && value[1] <= 'Z' {
				sample.Country = value
			}
		}
	}
	size := e.probeBytes
	if size == 0 {
		return sample
	}
	started = time.Now()
	status, data, err := probeRequest(ctx, &client, http.MethodGet, "https://speed.cloudflare.com/__down?bytes="+strconv.Itoa(size), nil, int64(size)+1)
	if status == 200 && err == nil && len(data) == size {
		sample.DownMbps = float64(size) * 8 / time.Since(started).Seconds() / 1e6
	}
	started = time.Now()
	status, _, err = probeRequest(ctx, &client, http.MethodPost, "https://speed.cloudflare.com/__up", make([]byte, size), 1024)
	if status >= 200 && status < 300 && err == nil {
		sample.UpMbps = float64(size) * 8 / time.Since(started).Seconds() / 1e6
	}
	return sample
}

func milliseconds(duration time.Duration) float64 {
	return float64(duration) / float64(time.Millisecond)
}

func probeRequest(ctx context.Context, client *http.Client, method, target string, data []byte, limit int64) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(data))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Cache-Control", "no-store")
	res, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	response, err := io.ReadAll(io.LimitReader(res.Body, limit))
	return res.StatusCode, response, err
}
