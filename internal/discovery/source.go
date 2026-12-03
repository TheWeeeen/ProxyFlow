package discovery

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"

	"proxyflow/internal/domain"
	"proxyflow/internal/subscriptions"
)

var component = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)

// PublicURL accepts a known published subscription. Explicit registration is the provenance boundary.
func PublicURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery || (u.Port() != "" && u.Port() != "443") {
		return "", errors.New("Discovery ожидает опубликованный HTTPS-адрес без учётных данных и параметров")
	}
	return u.String(), nil
}

func GitHubDirectory(ctx context.Context, prefix, repo, ref, folder string, interval time.Duration) ([]domain.Subscription, error) {
	if !component.MatchString(prefix) || len(prefix) > 55 {
		return nil, errors.New("укажите префикс длиной до 55 символов")
	}
	if ref == "" {
		ref = "HEAD"
	}
	if _, err := GitHubFile(repo, ref, strings.Trim(folder+"/fixture", "/")); err != nil {
		return nil, err
	}
	location := "https://api.github.com/repos/" + repo + "/contents/" + strings.Trim(folder, "/")
	if ref != "HEAD" {
		location += "?ref=" + url.QueryEscape(ref)
	}
	data, err := subscriptions.Download(ctx, location, false)
	if err != nil {
		return nil, err
	}
	return directorySources(data, prefix, repo, ref, interval)
}

func directorySources(data []byte, prefix, repo, ref string, interval time.Duration) ([]domain.Subscription, error) {
	var entries []struct {
		Type string
		Path string
	}
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, errors.New("GitHub не вернул список файлов")
	}
	out := make([]domain.Subscription, 0, min(len(entries), 32))
	for _, item := range entries {
		if item.Type != "file" {
			continue
		}
		switch strings.ToLower(path.Ext(item.Path)) {
		case ".txt", ".list", ".yaml", ".yml", ".json", ".b64":
		default:
			continue
		}
		remote, err := GitHubFile(repo, ref, item.Path)
		if err != nil {
			continue
		}
		hash := sha256.Sum256([]byte(remote))
		out = append(out, domain.Subscription{Name: fmt.Sprintf("%s-%x", prefix, hash[:4]), URL: remote, Interval: interval, Public: true})
		if len(out) == 32 {
			break
		}
	}
	if len(out) == 0 {
		return nil, errors.New("в каталоге нет поддерживаемых файлов")
	}
	return out, nil
}

// GitHubFile resolves a repository file served through GitHub's public raw-content endpoint.
func GitHubFile(repo, ref, path string) (string, error) {
	parts := strings.Split(repo, "/")
	if len(parts) != 2 || path == "" {
		return "", errors.New("ожидаются owner/repo и путь к файлу")
	}
	if ref == "" {
		ref = "HEAD"
	}
	parts = append(parts, ref)
	parts = append(parts, strings.Split(path, "/")...)
	for _, part := range parts {
		if !component.MatchString(part) || part == "." || part == ".." {
			return "", errors.New("некорректный путь GitHub")
		}
	}
	return "https://raw.githubusercontent.com/" + strings.Join(parts, "/"), nil
}
