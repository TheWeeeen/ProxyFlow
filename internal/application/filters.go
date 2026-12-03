package application

import (
	"errors"
	"math"
	"strings"

	"proxyflow/internal/domain"
)

func validateFilters(p *domain.Policy) error {
	p.Country = strings.ToUpper(strings.TrimSpace(p.Country))
	if p.Country != "" && (len(p.Country) != 2 || p.Country[0] < 'A' || p.Country[0] > 'Z' || p.Country[1] < 'A' || p.Country[1] > 'Z') {
		return errors.New("страна должна быть двухбуквенным кодом, например DE")
	}
	switch p.Service {
	case "", "github", "google", "youtube", "chatgpt", "custom":
	default:
		return errors.New("неизвестный сервис проверки")
	}
	switch p.Protocol {
	case "", "http", "socks5", "ss", "vless", "vmess", "trojan", "hysteria2", "tuic", "wireguard", "anytls", "openvpn":
	default:
		return errors.New("неподдерживаемый протокол фильтра")
	}
	for _, v := range []float64{p.MinSuccess, p.MinMbps, p.MaxLatencyMS} {
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
			return errors.New("фильтры должны содержать неотрицательные конечные числа")
		}
	}
	if p.MinSuccess > 1 {
		return errors.New("доля успешных проверок должна быть от 0 до 1")
	}
	return nil
}
