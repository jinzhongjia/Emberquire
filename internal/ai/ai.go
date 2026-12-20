// Package ai is a minimal OpenAI-compatible chat client used by the
// reading assistant. The endpoint, key and model are user-configured;
// nothing is sent until the user asks a question.
package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"sort"
	"time"
)

type Config struct {
	BaseURL string // e.g. https://api.openai.com/v1
	APIKey  string
	Model   string
	// EmbedModel enables RAG retrieval; empty means "current section only".
	EmbedModel string
}

// Embed embeds texts with the configured embedding model.
func (c Config) Embed(ctx context.Context, inputs []string) ([][]float32, error) {
	if c.BaseURL == "" || c.APIKey == "" || c.EmbedModel == "" {
		return nil, fmt.Errorf("未配置 embedding 模型")
	}
	body, err := json.Marshal(map[string]any{"model": c.EmbedModel, "input": inputs})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/embeddings", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 120 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("embedding 接口 %d: %.200s", resp.StatusCode, data)
	}
	var out struct {
		Data []struct {
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	vecs := make([][]float32, len(inputs))
	for _, item := range out.Data {
		if item.Index < len(vecs) {
			vecs[item.Index] = item.Embedding
		}
	}
	return vecs, nil
}

// TopK returns the chunk IDs most similar to the query vector, cosine
// order, best first.
func TopK(query []float32, vectors map[string][]float32, k int) []string {
	type scored struct {
		id    string
		score float64
	}
	var qn float64
	for _, v := range query {
		qn += float64(v) * float64(v)
	}
	if qn == 0 {
		return nil
	}
	qn = math.Sqrt(qn)
	scoredList := make([]scored, 0, len(vectors))
	for id, vec := range vectors {
		var dot, vn float64
		for i := 0; i < len(vec) && i < len(query); i++ {
			dot += float64(vec[i]) * float64(query[i])
			vn += float64(vec[i]) * float64(vec[i])
		}
		if vn > 0 {
			scoredList = append(scoredList, scored{id, dot / (qn * math.Sqrt(vn))})
		}
	}
	sort.Slice(scoredList, func(i, j int) bool { return scoredList[i].score > scoredList[j].score })
	if k > len(scoredList) {
		k = len(scoredList)
	}
	ids := make([]string, k)
	for i := range ids {
		ids[i] = scoredList[i].id
	}
	return ids
}

type Turn struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Ask sends a single-turn question with optional book text context and
// returns the assistant's reply.
func (c Config) Ask(ctx context.Context, question, contextText string) (string, error) {
	return c.Chat(ctx, contextText, []Turn{{Role: "user", Content: question}})
}

// Chat sends a multi-turn conversation. contextText is prepended as a
// book-context user turn on the first call; pass "" after that.
func (c Config) Chat(ctx context.Context, contextText string, history []Turn) (string, error) {
	if c.BaseURL == "" || c.APIKey == "" || c.Model == "" {
		return "", fmt.Errorf("请先在账号页配置 AI 接口")
	}
	if len(history) == 0 {
		return "", fmt.Errorf("空会话")
	}
	messages := []map[string]string{
		{"role": "system", "content": "你是阅读助手 Emberquire AI。用中文简洁回答，引用用户提供的书籍内容作答。"},
	}
	if contextText != "" {
		if len(contextText) > 12000 {
			contextText = contextText[:12000]
		}
		messages = append(messages, map[string]string{
			"role": "user", "content": "书籍内容：\n" + contextText,
		})
	}
	for _, turn := range history {
		role := turn.Role
		if role != "user" && role != "assistant" && role != "system" {
			role = "user"
		}
		messages = append(messages, map[string]string{"role": role, "content": turn.Content})
	}
	body, err := json.Marshal(map[string]any{
		"model": c.Model, "messages": messages, "max_tokens": 1024,
	})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 60 * time.Second}).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("AI 接口 %d: %.200s", resp.StatusCode, data)
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return "", err
	}
	if len(out.Choices) == 0 || out.Choices[0].Message.Content == "" {
		return "", fmt.Errorf("AI 接口返回空内容")
	}
	return out.Choices[0].Message.Content, nil
}
