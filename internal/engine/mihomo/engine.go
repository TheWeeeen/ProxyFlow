package mihomo

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"proxyflow/internal/domain"
)

type Engine struct {
	binary, dir, address, secret string
	cmd                          *exec.Cmd
	done                         chan struct{}
	current                      string
	profiles                     []domain.Profile
	traffic                      bool
	probes                       chan probeSlot
	probePorts                   []int
	probeTarget                  string
	probeBytes                   int
	probeService                 string
	probeMu                      sync.RWMutex
}

func Find(path string) (string, error) {
	if path == "" {
		path = os.Getenv("PROXYFLOW_MIHOMO")
	}
	if path == "" {
		path = "mihomo"
	}
	binary, err := exec.LookPath(path)
	if err != nil {
		return "", errors.New("Mihomo не найден. Укажите PROXYFLOW_MIHOMO или добавьте mihomo в PATH")
	}
	return filepath.Abs(binary)
}

func CheckVersion(ctx context.Context, binary string) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, "-v")
	hideCommand(cmd)
	body, err := cmd.Output()
	if err != nil || !bytes.Contains(body, []byte("Mihomo")) {
		return errors.New("движок не ответил на запрос версии Mihomo")
	}
	return nil
}

func New(binary, dataDir string) (*Engine, error) {
	dir, err := os.MkdirTemp(dataDir, "mihomo-")
	if err != nil {
		return nil, err
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		os.RemoveAll(dir)
		return nil, err
	}
	address := l.Addr().String()
	l.Close()
	var secret [32]byte
	rand.Read(secret[:])
	return &Engine{binary: binary, dir: dir, address: address, secret: hex.EncodeToString(secret[:])}, nil
}

type listener struct {
	Name   string              `json:"name"`
	Type   string              `json:"type"`
	Listen string              `json:"listen"`
	Port   int                 `json:"port"`
	Proxy  string              `json:"proxy"`
	Users  []map[string]string `json:"users,omitempty"`
}

func runtimeConfig(snapshot domain.Inventory, address, secret, probeTarget string, probePorts []int, credentials map[string][]map[string]string) ([]byte, error) {
	outbounds := make([]map[string]any, 0, len(snapshot.Servers))
	names := make(map[string]string, len(snapshot.Servers))
	for _, node := range snapshot.Servers {
		var outbound map[string]any
		if err := json.Unmarshal(node.Config, &outbound); err != nil || outbound == nil {
			return nil, errors.New("повреждена конфигурация сервера")
		}
		name := "pf-" + node.ID
		outbound["name"] = name
		names[node.ID] = name
		outbounds = append(outbounds, outbound)
	}
	inbounds := make([]listener, 0, len(snapshot.Profiles))
	groups := make([]map[string]any, 0)
	targets := make(map[string]string)
	for _, p := range snapshot.Profiles {
		if !p.Enabled {
			continue
		}
		ip := net.ParseIP(p.Address)
		if ip == nil || !ip.IsLoopback() || p.Port < 1 || p.Port > 65535 {
			return nil, errors.New("допустимы только локальные адреса прокси и порты 1–65535")
		}
		for _, port := range probePorts {
			if p.Port == port {
				return nil, errors.New("порт профиля занят внутренней проверкой")
			}
		}
		kind := p.Type
		switch kind {
		case "http", "mixed":
		case "socks5":
			kind = "socks"
		default:
			return nil, errors.New("неизвестный тип локального прокси")
		}
		target := names[p.ServerID]
		if p.Policy.Automatic() || snapshot.Routes != nil {
			target = "REJECT"
			var routes []string
			for _, id := range snapshot.Routes[p.Name] {
				if name := names[id]; name != "" {
					routes = append(routes, name)
				}
			}
			if len(routes) > 0 {
				target = routes[0]
				if p.Policy.Mode == "load-balance" && len(routes) > 1 {
					target = "balance-" + p.Name
					groups = append(groups, map[string]any{"name": target, "type": "load-balance", "strategy": "round-robin", "proxies": routes, "url": probeTarget, "interval": 0})
				}
			}
		}
		if target == "" {
			return nil, errors.New("сервер профиля отсутствует")
		}
		inbounds = append(inbounds, listener{Name: "profile-" + p.Name, Type: kind, Listen: p.Address, Port: p.Port, Proxy: target, Users: credentials[p.Name]})
		targets[p.Name] = target
	}
	probeNames := []string{"REJECT"}
	for _, node := range snapshot.Servers {
		probeNames = append(probeNames, names[node.ID])
	}
	for i, port := range probePorts {
		name := fmt.Sprint("probe-", i)
		groups = append(groups, map[string]any{"name": name, "type": "select", "proxies": probeNames})
		inbounds = append(inbounds, listener{Name: name, Type: "http", Listen: "127.0.0.1", Port: port, Proxy: name, Users: []map[string]string{{"username": "probe", "password": secret}}})
	}
	// JSON is a subset of YAML and preserves secret characters without interpolation.
	config := map[string]any{
		"mode": "rule", "log-level": "silent", "allow-lan": false, "ipv6": true,
		"external-controller": address, "secret": secret,
		"dns":     map[string]bool{"enable": false},
		"profile": map[string]bool{"store-selected": false, "store-fake-ip": false},
		"proxies": outbounds, "listeners": inbounds, "proxy-groups": groups, "rules": []string{"MATCH,REJECT"},
	}
	if err := configureTraffic(config, snapshot.Traffic, targets); err != nil {
		return nil, err
	}
	return json.Marshal(config)
}

func Validate(ctx context.Context, binary, dataDir string, nodes []domain.Server) error {
	e, err := New(binary, dataDir)
	if err != nil {
		return err
	}
	defer e.Close()
	path, err := e.prepare(ctx, domain.Inventory{Servers: nodes})
	if err == nil {
		os.Remove(path)
	}
	return err
}

func (e *Engine) prepare(ctx context.Context, inventory domain.Inventory) (string, error) {
	credentials := make(map[string][]map[string]string)
	for _, profile := range inventory.Profiles {
		if profile.Enabled && profile.Auth {
			users, err := readCredentials(filepath.Dir(e.dir), profile.Name)
			if err != nil {
				return "", err
			}
			credentials[profile.Name] = users
		}
	}
	body, err := runtimeConfig(inventory, e.address, e.secret, e.probeTarget, e.probePorts, credentials)
	if err != nil {
		return "", err
	}
	f, err := os.CreateTemp(e.dir, "config-*.yaml")
	if err != nil {
		return "", err
	}
	path := f.Name()
	_, err = f.Write(body)
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		os.Remove(path)
		return "", errors.New("не удалось сохранить конфигурацию Mihomo")
	}
	check, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(check, e.binary, "-d", e.dir, "-f", path, "-t")
	hideCommand(cmd)
	if err := cmd.Run(); err != nil {
		os.Remove(path)
		return "", errors.New("Mihomo отклонил конфигурацию или проверка завершилась по тайм-ауту")
	}
	return path, nil
}

func readCredentials(dir, name string) ([]map[string]string, error) {
	invalid := errors.New("в каталоге auth отсутствует корректный файл учётных данных профиля")
	base := name + ".json"
	if filepath.Base(base) != base {
		return nil, invalid
	}
	path := filepath.Join(dir, "auth", base)
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 8192 {
		return nil, invalid
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, invalid
	}
	defer f.Close()
	var account struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	dec := json.NewDecoder(io.LimitReader(f, 8193))
	dec.DisallowUnknownFields()
	if dec.Decode(&account) != nil || dec.Decode(new(any)) != io.EOF ||
		len(account.Username) == 0 || len(account.Username) > 255 || len(account.Password) == 0 || len(account.Password) > 255 {
		return nil, invalid
	}
	return []map[string]string{{"username": account.Username, "password": account.Password}}, nil
}

func CheckCredentials(dir, name string) error {
	_, err := readCredentials(dir, name)
	return err
}

func (e *Engine) Apply(ctx context.Context, inventory domain.Inventory) error {
	e.probeMu.Lock()
	defer e.probeMu.Unlock()
	path, err := e.prepare(ctx, inventory)
	if err != nil {
		return err
	}
	keep := false
	defer func() {
		if !keep {
			os.Remove(path)
		}
	}()
	if err = e.checkFreePorts(inventory.Profiles); err != nil {
		return err
	}
	if e.running() {
		if err = e.reload(ctx, path); err == nil {
			err = e.waitReady(ctx, inventory.Profiles, inventory.Traffic.Enabled)
		}
		if err != nil {
			rollback, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			if e.reload(rollback, e.current) != nil || e.waitReady(rollback, e.profiles, e.traffic) != nil {
				e.kill()
			}
			return err
		}
	} else {
		e.cmd = exec.Command(e.binary, "-d", e.dir, "-f", path)
		release, startErr := startProcess(e.cmd)
		if startErr != nil {
			return errors.New("не удалось запустить Mihomo")
		}
		done := make(chan struct{})
		e.done = done
		go func(cmd *exec.Cmd) {
			_ = cmd.Wait()
			release()
			close(done)
		}(e.cmd)
		if err = e.waitReady(ctx, inventory.Profiles, inventory.Traffic.Enabled); err != nil {
			e.kill()
			return err
		}
	}
	if e.current != "" {
		os.Remove(e.current)
	}
	e.current = path
	e.profiles = inventory.Profiles
	e.traffic = inventory.Traffic.Enabled
	keep = true
	return nil
}

func (e *Engine) checkFreePorts(profiles []domain.Profile) error {
	active := make(map[string]bool)
	if e.running() {
		for _, p := range e.profiles {
			if p.Enabled {
				active[endpoint(p)] = true
			}
		}
	}
	for _, p := range profiles {
		if !p.Enabled || active[endpoint(p)] {
			continue
		}
		l, err := net.Listen("tcp", endpoint(p))
		if err != nil {
			return fmt.Errorf("порт %d недоступен", p.Port)
		}
		l.Close()
	}
	return nil
}

func endpoint(p domain.Profile) string { return net.JoinHostPort(p.Address, strconv.Itoa(p.Port)) }

func (e *Engine) waitReady(ctx context.Context, profiles []domain.Profile, traffic bool) error {
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	tick := time.NewTicker(80 * time.Millisecond)
	defer tick.Stop()
	for {
		if !e.running() {
			return errors.New("процесс Mihomo завершился")
		}
		if e.Healthy(ctx) {
			var d net.Dialer
			ready := true
			for _, p := range profiles {
				if !p.Enabled {
					continue
				}
				conn, err := d.DialContext(ctx, "tcp", endpoint(p))
				if err != nil {
					ready = false
					break
				}
				conn.Close()
			}
			for _, port := range e.probePorts {
				conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
				if err != nil {
					ready = false
					break
				}
				conn.Close()
			}
			if ready && (!traffic || trafficInterfaceReady()) {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			if traffic {
				return errors.New("TUN не готов: проверьте права администратора, драйвер и другие VPN")
			}
			return errors.New("Mihomo или один из портов не готов")
		case <-tick.C:
		}
	}
}

var controller = &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}

func (e *Engine) request(ctx context.Context, method, path string, body []byte, want int) bool {
	req, err := http.NewRequestWithContext(ctx, method, "http://"+e.address+path, bytes.NewReader(body))
	if err != nil {
		return false
	}
	req.Header.Set("Authorization", "Bearer "+e.secret)
	req.Header.Set("Content-Type", "application/json")
	res, err := controller.Do(req)
	if err != nil {
		return false
	}
	res.Body.Close()
	return res.StatusCode == want
}

func (e *Engine) reload(ctx context.Context, path string) error {
	body, _ := json.Marshal(map[string]string{"path": path})
	if !e.request(ctx, http.MethodPut, "/configs?force=true", body, http.StatusNoContent) {
		return errors.New("Mihomo не подтвердил обновление")
	}
	return nil
}

func (e *Engine) running() bool {
	if e.done == nil {
		return false
	}
	select {
	case <-e.done:
		return false
	default:
		return true
	}
}

func (e *Engine) Healthy(ctx context.Context) bool {
	return e.running() && e.request(ctx, http.MethodGet, "/version", nil, http.StatusOK)
}

func (e *Engine) kill() {
	if e.running() {
		e.cmd.Process.Kill()
		<-e.done
	}
}

func (e *Engine) Close() {
	e.probeMu.Lock()
	defer e.probeMu.Unlock()
	e.kill()
	os.RemoveAll(e.dir)
}
