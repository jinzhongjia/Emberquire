package ai

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAsk(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer k" {
			w.WriteHeader(401)
			return
		}
		if !strings.HasSuffix(r.URL.Path, "/chat/completions") {
			w.WriteHeader(404)
			return
		}
		w.Write([]byte(`{"choices":[{"message":{"content":"答案"}}]}`))
	}))
	defer server.Close()
	cfg := Config{BaseURL: server.URL, APIKey: "k", Model: "m"}
	got, err := cfg.Ask(context.Background(), "问", "上下文")
	if err != nil || got != "答案" {
		t.Fatalf("%q %v", got, err)
	}
	if _, err := (Config{}).Ask(context.Background(), "问", ""); err == nil {
		t.Fatal("empty config accepted")
	}
}
