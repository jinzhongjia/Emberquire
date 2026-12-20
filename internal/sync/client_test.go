package sync

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestClientRefreshesTokenAndDevices(t *testing.T) {
	refreshed := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/auth/refresh" {
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["refresh_token"] != "r0" {
				http.Error(w, `{"error":"invalid_refresh"}`, 401)
				return
			}
			refreshed = true
			json.NewEncoder(w).Encode(map[string]any{"access_token": "a1", "refresh_token": "r1", "expires_in": 60})
			return
		}
		if r.Header.Get("Authorization") != "Bearer a1" {
			w.WriteHeader(401)
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/devices":
			json.NewEncoder(w).Encode(map[string]any{"devices": []map[string]any{{"id": "d1", "name": "桌面", "platform": "macos", "last_seen_at": 123, "current": true}}})
		case r.Method == http.MethodPost && r.URL.Path == "/devices/d2/revoke":
			json.NewEncoder(w).Encode(map[string]any{"ok": true})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := &Client{BaseURL: server.URL, Token: "old", RefreshToken: "r0"}
	var savedAccess, savedRefresh string
	client.OnTokens = func(access, refresh string) { savedAccess, savedRefresh = access, refresh }
	devices, err := client.Devices(context.Background())
	if err != nil || len(devices) != 1 || devices[0].ID != "d1" || !devices[0].Current {
		t.Fatalf("devices: %+v %v", devices, err)
	}
	if !refreshed || savedAccess != "a1" || savedRefresh != "r1" || client.Token != "a1" {
		t.Fatalf("refresh: %v %q %q %q", refreshed, savedAccess, savedRefresh, client.Token)
	}
	if err := client.RevokeDevice(context.Background(), "d2"); err != nil {
		t.Fatalf("revoke: %v", err)
	}
}

func TestBookUploadDownloadRefresh(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/auth/refresh" {
			json.NewEncoder(w).Encode(map[string]any{"access_token": "a1", "refresh_token": "r1", "expires_in": 60})
			return
		}
		if r.Header.Get("Authorization") != "Bearer a1" {
			w.WriteHeader(401)
			return
		}
		if r.Method == http.MethodPut {
			data, _ := io.ReadAll(r.Body)
			if string(data) != "upload-body" {
				http.Error(w, "bad body", 400)
				return
			}
			w.WriteHeader(201)
			return
		}
		w.Write([]byte("book-bytes"))
	}))
	defer server.Close()
	client := &Client{BaseURL: server.URL, Token: "old", RefreshToken: "r0"}
	if err := client.UploadBook(context.Background(), "abc", "epub", 11, bytes.NewReader([]byte("upload-body"))); err != nil {
		t.Fatalf("upload: %v", err)
	}
	body, err := client.DownloadBook(context.Background(), "abc")
	if err != nil {
		t.Fatalf("download: %v", err)
	}
	defer body.Close()
	data, _ := io.ReadAll(body)
	if string(data) != "book-bytes" {
		t.Fatalf("download body: %q", data)
	}
}

func TestClientRefreshDoesNotLoop(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		http.Error(w, "unauthorized", 401)
	}))
	defer server.Close()
	client := &Client{BaseURL: server.URL, Token: "old", RefreshToken: "bad"}
	if _, err := client.Devices(context.Background()); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("err: %v", err)
	}
	if calls > 2 {
		t.Fatalf("refresh looped: %d calls", calls)
	}
}

func TestClientRequiresHTTPSForRemoteServers(t *testing.T) {
	cases := []struct {
		url     string
		wantErr bool
	}{
		{"https://sync.example.com/v1", false},
		{"http://localhost:8787/v1", false},
		{"http://127.0.0.1:8787/v1", false},
		{"http://example.com/v1", true},
		{"ftp://example.com/v1", true},
		{"", true},
	}
	for _, tc := range cases {
		err := (&Client{BaseURL: tc.url}).checkBaseURL()
		if (err != nil) != tc.wantErr {
			t.Fatalf("%q: err=%v wantErr=%v", tc.url, err, tc.wantErr)
		}
	}
}
