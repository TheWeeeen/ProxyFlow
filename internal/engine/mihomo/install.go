package mihomo

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const release = "v1.19.34"
const downloadLimit = 48 << 20
const executableLimit = 128 << 20

// Digests published with the upstream GitHub release.
var releaseDigests = map[string]string{
	"darwin-amd64":  "84af3a9ffd4699e02f14b89859c58b4fc380f6a2135037c6e88e6822347ae657",
	"darwin-arm64":  "1a7a20eca63fbbaec90137717465bfde488d0db2a3a79b8fadebf9b2545b6e4c",
	"linux-amd64":   "0c07340a01408d033dda4088ea2a4c1e4d82aeed7b2f84f7c046e93b6ff3290c",
	"linux-arm64":   "daaf78a6240a282cdfd75bcbf98fe321f6bd52765cc29e79f344191198f0b50f",
	"windows-amd64": "703e325bfeee582f874b06d054eaae55ab7c194645d1835411685aafa85da5ea",
	"windows-arm64": "076cb04a21377675bcf009b8d1dd83006ce2464aa537e37bce1faf6d3504f554",
}

func installedPath(dir string) string {
	name := "mihomo"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(dir, "bin", release, name)
}

func Resolve(explicit, dir string) (string, error) {
	if explicit == "" && os.Getenv("PROXYFLOW_MIHOMO") == "" {
		if path := installedPath(dir); filepath.IsAbs(path) {
			if _, err := os.Stat(path); err == nil {
				return Find(path)
			}
		}
	}
	return Find(explicit)
}

func Install(ctx context.Context, dir string) (string, error) {
	target := installedPath(dir)
	if _, err := os.Lstat(target); err == nil {
		return target, CheckVersion(ctx, target)
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}

	platform := runtime.GOOS + "-" + runtime.GOARCH
	digest := releaseDigests[platform]
	if digest == "" {
		return "", errors.New("для платформы нет проверенного дистрибутива Mihomo")
	}
	name := "mihomo-" + platform
	if runtime.GOARCH == "amd64" {
		name += "-v1"
	}
	ext := ".gz"
	if runtime.GOOS == "windows" {
		ext = ".zip"
	}
	location := "https://github.com/MetaCubeX/mihomo/releases/download/" + release + "/" + name + "-" + release + ext
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, location, nil)
	if err != nil {
		return "", err
	}
	client := http.Client{Timeout: 2 * time.Minute, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		host := req.URL.Hostname()
		if len(via) >= 5 || req.URL.Scheme != "https" || (host != "github.com" && host != "release-assets.githubusercontent.com" && host != "objects.githubusercontent.com") {
			return errors.New("редирект загрузки отклонён")
		}
		return nil
	}}
	res, err := client.Do(req)
	if err != nil {
		return "", errors.New("не удалось скачать официальный релиз Mihomo")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("GitHub вернул HTTP %d", res.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, downloadLimit+1))
	if err != nil || len(body) > downloadLimit {
		return "", errors.New("ошибка чтения релиза Mihomo")
	}
	if fmt.Sprintf("%x", sha256.Sum256(body)) != digest {
		return "", errors.New("контрольная сумма релиза Mihomo не совпадает")
	}
	reader, err := unpack(body, ext)
	if err != nil {
		return "", err
	}
	defer reader.Close()
	if err = os.MkdirAll(filepath.Dir(target), 0700); err != nil {
		return "", err
	}
	pattern := "download-*"
	if runtime.GOOS == "windows" {
		pattern += ".exe"
	}
	f, err := os.CreateTemp(filepath.Dir(target), pattern)
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	n, copyErr := io.Copy(f, io.LimitReader(reader, executableLimit+1))
	chmodErr := f.Chmod(0700)
	closeErr := f.Close()
	if copyErr != nil || n > executableLimit || chmodErr != nil || closeErr != nil {
		return "", errors.New("не удалось извлечь исполняемый файл Mihomo")
	}
	if err = CheckVersion(ctx, f.Name()); err != nil {
		return "", err
	}
	if err = os.Rename(f.Name(), target); err != nil {
		return "", err
	}
	return target, nil
}

func unpack(body []byte, ext string) (io.ReadCloser, error) {
	if ext == ".gz" {
		return gzip.NewReader(bytes.NewReader(body))
	}
	archive, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return nil, err
	}
	for _, entry := range archive.File {
		base := filepath.Base(entry.Name)
		if !entry.FileInfo().IsDir() && strings.HasPrefix(base, "mihomo-") && strings.HasSuffix(base, ".exe") {
			return entry.Open()
		}
	}
	return nil, errors.New("в архиве отсутствует исполняемый файл Mihomo")
}
