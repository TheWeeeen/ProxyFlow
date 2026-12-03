package supervisor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

func readEndpoint(dir string) (endpoint, error) {
	data, err := os.ReadFile(filepath.Join(dir, "supervisor.json"))
	if err != nil {
		return endpoint{}, err
	}
	var e endpoint
	if json.Unmarshal(data, &e) != nil {
		return endpoint{}, errors.New("повреждены данные фонового процесса")
	}
	host, _, err := net.SplitHostPort(e.Address)
	if err != nil || host != "127.0.0.1" || len(e.Token) != 64 {
		return endpoint{}, errors.New("некорректный адрес фонового процесса")
	}
	return e, nil
}

func Dashboard(dir string) (string, error) {
	e, err := readEndpoint(dir)
	if err != nil {
		return "", err
	}
	return "http://" + e.Address + "/", nil
}

func Call(ctx context.Context, dir, method, path string, body []byte) ([]byte, error) {
	e, err := readEndpoint(dir)
	if err != nil {
		return nil, errors.New("запустите фоновый процесс ProxyFlow")
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://"+e.Address+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+e.Token)
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Timeout: 25 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return nil, errors.New("фоновый процесс недоступен")
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, fmt.Errorf("фоновый процесс вернул HTTP %d", res.StatusCode)
	}
	return io.ReadAll(io.LimitReader(res.Body, 8<<20))
}

func DesktopSession(dir string) (url, token string, err error) {
	e, err := readEndpoint(dir)
	if err != nil {
		return "", "", err
	}
	return "http://" + e.Address + "/", e.Token, nil
}
