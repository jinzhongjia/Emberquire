package library

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ImportURL downloads a book over HTTP(S) and feeds it through the same
// validated Import path as local files. The URL must end in a supported
// extension or provide one via Content-Disposition.
func (l *Library) ImportURL(ctx context.Context, rawURL string) (bool, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
		return false, errors.New("只支持 http/https 链接")
	}
	ext := strings.ToLower(filepath.Ext(parsed.Path))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return false, err
	}
	resp, err := (&http.Client{Timeout: 5 * time.Minute}).Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("下载失败：HTTP %d", resp.StatusCode)
	}
	if ext == "" {
		if _, params, err := mime.ParseMediaType(resp.Header.Get("Content-Disposition")); err == nil {
			ext = strings.ToLower(filepath.Ext(params["filename"]))
		}
	}
	if ext == "" {
		return false, errors.New("无法从链接判断文件格式")
	}
	// Keep the URL basename so the imported title stays meaningful.
	name := strings.Map(func(r rune) rune {
		if r == os.PathSeparator || r == 0 {
			return -1
		}
		return r
	}, filepath.Base(parsed.Path))
	if filepath.Ext(name) == "" {
		name = "download" + ext
	}
	dir, err := os.MkdirTemp("", "emberquire-url-*")
	if err != nil {
		return false, err
	}
	defer os.RemoveAll(dir)
	source, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		return false, err
	}
	defer source.Close()
	size, err := io.Copy(source, io.LimitReader(resp.Body, MaxBookBytes+1))
	if err != nil {
		return false, err
	}
	if size == 0 || size > MaxBookBytes {
		return false, errors.New("book size outside supported range")
	}
	return l.Import(ctx, source.Name())
}
