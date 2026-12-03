package subscriptions

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"time"

	"proxyflow/internal/domain"
)

var blocked = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"),
}

func validURL(u *url.URL) bool {
	return u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.Fragment == "" && (u.Port() == "" || u.Port() == "443")
}

func public(addr netip.Addr) bool {
	addr = addr.Unmap()
	if !addr.IsGlobalUnicast() || addr.IsPrivate() {
		return false
	}
	if addr.Is6() && !netip.MustParsePrefix("2000::/3").Contains(addr) {
		return false
	}
	for _, prefix := range blocked {
		if prefix.Contains(addr) {
			return false
		}
	}
	return true
}

func dialPublic(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, errors.New("некорректный адрес подписки")
	}
	ips, err := PublicIPs(ctx, host)
	if err != nil {
		return nil, err
	}
	dialer := net.Dialer{Timeout: 5 * time.Second}
	for _, ip := range ips {
		if conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port)); err == nil {
			return conn, nil
		}
	}
	return nil, errors.New("не удалось подключиться к источнику")
}

func PublicIPs(ctx context.Context, host string) ([]netip.Addr, error) {
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil || len(ips) == 0 {
		return nil, errors.New("не удалось разрешить адрес")
	}
	for _, ip := range ips {
		if !public(ip) {
			return nil, errors.New("адрес должен быть публичным")
		}
	}
	return ips, nil
}

func Fetch(ctx context.Context, raw string, published bool) ([]domain.Server, error) {
	body, err := Download(ctx, raw, published)
	if err != nil {
		return nil, err
	}
	return Parse(body)
}

func Download(ctx context.Context, raw string, published bool) ([]byte, error) {
	u, err := url.Parse(raw)
	if err != nil || !validURL(u) {
		return nil, errors.New("ожидается публичный HTTPS URL подписки")
	}
	transport := &http.Transport{DialContext: dialPublic, TLSHandshakeTimeout: 5 * time.Second}
	defer transport.CloseIdleConnections()
	client := http.Client{Transport: transport, Timeout: 20 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 || !validURL(req.URL) || (published && (req.URL.RawQuery != "" || req.URL.ForceQuery)) {
			return errors.New("перенаправление отклонено")
		}
		req.Header.Del("Referer")
		return nil
	}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, errors.New("некорректный URL подписки")
	}
	response, err := client.Do(req)
	if err != nil {
		return nil, errors.New("не удалось загрузить HTTPS подписку")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, errors.New("источник вернул ошибку HTTP")
	}
	return Read(response.Body)
}
