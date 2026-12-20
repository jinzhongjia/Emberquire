package sync

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// Client talks to the sync worker over HTTPS JSON.
type Client struct {
	BaseURL string // e.g. https://sync.emberquire.app/v1
	Token   string // bearer access token
	HTTP    *http.Client

	// RefreshToken enables transparent access-token renewal: a 401 response
	// triggers one refresh + retry. OnTokens persists rotated tokens.
	RefreshToken string
	OnTokens     func(access, refresh string)
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 30 * time.Second}
}

// checkBaseURL requires HTTPS for remote servers; plaintext HTTP is only
// allowed on loopback for local development and tests.
func (c *Client) checkBaseURL() error {
	u, err := url.Parse(c.BaseURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return errors.New("无效的同步服务器地址")
	}
	if u.Scheme == "https" {
		return nil
	}
	if u.Scheme == "http" {
		switch u.Hostname() {
		case "localhost", "127.0.0.1", "::1":
			return nil
		}
	}
	return errors.New("同步服务器必须使用 HTTPS（本地 localhost 除外）")
}

type HTTPError struct {
	Status int
	Body   string
}

func (e *HTTPError) Error() string { return fmt.Sprintf("sync http %d: %s", e.Status, e.Body) }

func (c *Client) do(ctx context.Context, method, path string, body any, out any) error {
	err := c.doOnce(ctx, method, path, body, out)
	var herr *HTTPError
	if err == nil || !errors.As(err, &herr) || herr.Status != http.StatusUnauthorized || c.RefreshToken == "" {
		return err
	}
	if rerr := c.renew(ctx); rerr != nil {
		return err
	}
	return c.doOnce(ctx, method, path, body, out)
}

// renew exchanges the refresh token for a fresh access token and persists
// the rotated pair through OnTokens.
func (c *Client) renew(ctx context.Context) error {
	resp, err := c.Refresh(ctx, c.RefreshToken)
	if err != nil {
		return err
	}
	c.Token, c.RefreshToken = resp.AccessToken, resp.RefreshToken
	if c.OnTokens != nil {
		c.OnTokens(resp.AccessToken, resp.RefreshToken)
	}
	return nil
}

func (c *Client) doOnce(ctx context.Context, method, path string, body any, out any) error {
	if err := c.checkBaseURL(); err != nil {
		return err
	}
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, reader)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &HTTPError{Status: resp.StatusCode, Body: string(data)}
	}
	if out != nil {
		return json.Unmarshal(data, out)
	}
	return nil
}

type WireOp struct {
	OpID     string   `json:"op_id"`
	DeviceID string   `json:"device_id"`
	Entity   string   `json:"entity"`
	EntityID string   `json:"entity_id"`
	HLC      string   `json:"hlc"`
	Kind     string   `json:"kind"`
	Payload  Envelope `json:"payload"`
}

type SeqWireOp struct {
	WireOp
	Seq int64 `json:"seq"`
}

type PushResponse struct {
	Cursor    int64    `json:"cursor"`
	NextSeq   int64    `json:"next_seq"`
	Accepted  int      `json:"accepted"`
	Conflicts []WireOp `json:"conflicts"`
}

type PullResponse struct {
	Ops     []SeqWireOp `json:"ops"`
	NextSeq int64       `json:"next_seq"`
	HasMore bool        `json:"has_more"`
}

func (c *Client) Push(ctx context.Context, deviceID string, ops []WireOp) (PushResponse, error) {
	var out PushResponse
	err := c.do(ctx, http.MethodPost, "/sync/push", map[string]any{"device_id": deviceID, "ops": ops}, &out)
	return out, err
}

func (c *Client) Pull(ctx context.Context, since int64, limit int) (PullResponse, error) {
	var out PullResponse
	err := c.do(ctx, http.MethodGet, fmt.Sprintf("/sync/pull?since=%d&limit=%d", since, limit), nil, &out)
	return out, err
}

type AuthCodeResponse struct {
	OK      bool   `json:"ok"`
	DevCode string `json:"dev_code,omitempty"`
}

func (c *Client) AuthCode(ctx context.Context, email string) (AuthCodeResponse, error) {
	var out AuthCodeResponse
	err := c.do(ctx, http.MethodPost, "/auth/code", map[string]string{"email": email}, &out)
	return out, err
}

type VerifyResponse struct {
	UserID       string `json:"user_id"`
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"`
}

func (c *Client) AuthVerify(ctx context.Context, email, code, deviceID, deviceName, platform string) (VerifyResponse, error) {
	var out VerifyResponse
	err := c.do(ctx, http.MethodPost, "/auth/verify", map[string]any{
		"email":  email,
		"code":   code,
		"device": map[string]string{"id": deviceID, "name": deviceName, "platform": platform},
	}, &out)
	return out, err
}

func (c *Client) Logout(ctx context.Context) error {
	return c.do(ctx, http.MethodPost, "/auth/logout", nil, nil)
}

func (c *Client) Refresh(ctx context.Context, refreshToken string) (VerifyResponse, error) {
	var out VerifyResponse
	err := c.doOnce(ctx, http.MethodPost, "/auth/refresh", map[string]string{"refresh_token": refreshToken}, &out)
	return out, err
}

// Device is one active client device signed in to the account.
type Device struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Platform   string `json:"platform"`
	LastSeenAt int64  `json:"last_seen_at"`
	Current    bool   `json:"current"`
}

// Devices lists active devices for the signed-in account.
func (c *Client) Devices(ctx context.Context) ([]Device, error) {
	var out struct {
		Devices []Device `json:"devices"`
	}
	if err := c.do(ctx, http.MethodGet, "/devices", nil, &out); err != nil {
		return nil, err
	}
	if out.Devices == nil {
		out.Devices = []Device{}
	}
	return out.Devices, nil
}

// RevokeDevice signs out another device and invalidates its sessions.
func (c *Client) RevokeDevice(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodPost, "/devices/"+url.PathEscape(id)+"/revoke", nil, nil)
}

// KeyInfo is the opaque wrapped-master-key record stored server-side.
type KeyInfo struct {
	E2EE       int    `json:"e2ee"`
	KDFSalt    string `json:"kdf_salt"`
	WrappedKey string `json:"wrapped_key"`
	KeyCheck   string `json:"key_check"`
}

func (c *Client) GetKey(ctx context.Context) (KeyInfo, error) {
	var out KeyInfo
	err := c.do(ctx, http.MethodGet, "/account/key", nil, &out)
	return out, err
}

func (c *Client) PutKey(ctx context.Context, info KeyInfo) error {
	return c.do(ctx, http.MethodPut, "/account/key", map[string]string{
		"kdf_salt": info.KDFSalt, "wrapped_key": info.WrappedKey, "key_check": info.KeyCheck,
	}, nil)
}

// UploadBook stores the raw book file in R2 under its content hash. The
// body must be seekable so a 401 can refresh the token and retry once.
func (c *Client) UploadBook(ctx context.Context, hash, format string, size int64, body io.ReadSeeker) error {
	if err := c.checkBaseURL(); err != nil {
		return err
	}
	for attempt := 0; attempt < 2; attempt++ {
		if attempt > 0 {
			if _, err := body.Seek(0, io.SeekStart); err != nil {
				return err
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPut, fmt.Sprintf("%s/books/%s?format=%s", c.BaseURL, hash, format), body)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+c.Token)
		req.ContentLength = size
		resp, err := c.httpClient().Do(req)
		if err != nil {
			return err
		}
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return nil
		}
		httpErr := &HTTPError{Status: resp.StatusCode, Body: string(data)}
		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 && c.RefreshToken != "" && c.renew(ctx) == nil {
			continue
		}
		return httpErr
	}
	return errors.New("book upload failed")
}

// DownloadBook fetches the stored bytes for a content hash, refreshing the
// access token once on a 401.
func (c *Client) DownloadBook(ctx context.Context, hash string) (io.ReadCloser, error) {
	if err := c.checkBaseURL(); err != nil {
		return nil, err
	}
	for attempt := 0; attempt < 2; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/books/"+hash, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+c.Token)
		resp, err := c.httpClient().Do(req)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode == http.StatusOK {
			return resp.Body, nil
		}
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		httpErr := &HTTPError{Status: resp.StatusCode, Body: string(data)}
		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 && c.RefreshToken != "" && c.renew(ctx) == nil {
			continue
		}
		return nil, httpErr
	}
	return nil, errors.New("book download failed")
}
