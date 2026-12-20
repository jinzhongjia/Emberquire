package ai

import (
	"context"
	"encoding/json"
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

func TestEmbedAndTopK(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/embeddings") {
			w.WriteHeader(404)
			return
		}
		w.Write([]byte(`{"data":[{"index":0,"embedding":[1,0]},{"index":1,"embedding":[0,1]}]}`))
	}))
	defer server.Close()
	cfg := Config{BaseURL: server.URL, APIKey: "k", EmbedModel: "e"}
	vecs, err := cfg.Embed(context.Background(), []string{"a", "b"})
	if err != nil || len(vecs) != 2 || vecs[0][0] != 1 {
		t.Fatalf("embed: %v %v", vecs, err)
	}
	ids := TopK(vecs[0], map[string][]float32{"x": vecs[0], "y": vecs[1]}, 1)
	if len(ids) != 1 || ids[0] != "x" {
		t.Fatalf("topk: %v", ids)
	}
}

func TestChatStream(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		for _, token := range []string{"你好", "，世界", "。"} {
			payload, _ := json.Marshal(map[string]any{"choices": []map[string]any{
				{"delta": map[string]string{"content": token}},
			}})
			_, _ = w.Write([]byte("data: " + string(payload) + "\n\n"))
			if flusher != nil {
				flusher.Flush()
			}
		}
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer server.Close()
	cfg := Config{BaseURL: server.URL, APIKey: "k", Model: "m"}
	var tokens []string
	reply, err := cfg.ChatStream(context.Background(), "", []Turn{{Role: "user", Content: "hi"}}, func(token string) {
		tokens = append(tokens, token)
	})
	if err != nil {
		t.Fatal(err)
	}
	if reply != "你好，世界。" || len(tokens) != 3 {
		t.Fatalf("stream: %q %v", reply, tokens)
	}
}

func TestSummarize(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Model != "s" {
			http.Error(w, "wrong model", 400)
			return
		}
		content := "```json\n" + `{"summary":"一段摘要","key_points":["要点一"," "],"terms":[{"term":"潮声","def":"海浪的声音"}],"questions":["为什么出发？"]}` + "\n```"
		payload, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": content}}}})
		w.Write(payload)
	}))
	defer server.Close()
	cfg := Config{BaseURL: server.URL, APIKey: "k", Model: "m", SummaryModel: "s"}
	summary, err := cfg.Summarize(context.Background(), "正文")
	if err != nil {
		t.Fatal(err)
	}
	if summary.Summary != "一段摘要" || len(summary.KeyPoints) != 2 || summary.Terms[0].Term != "潮声" {
		t.Fatalf("summary: %+v", summary)
	}
	md := summary.Markdown()
	for _, want := range []string{"**摘要**：一段摘要", "**要点**", "- 要点一", "- **潮声**：海浪的声音", "- 为什么出发？"} {
		if !strings.Contains(md, want) {
			t.Fatalf("missing %q in:\n%s", want, md)
		}
	}
	if _, err := ParseSectionSummary("不是 JSON"); err == nil {
		t.Fatal("bad JSON accepted")
	}
	if _, err := ParseSectionSummary(`{"summary":""}`); err == nil {
		t.Fatal("empty summary accepted")
	}
}
