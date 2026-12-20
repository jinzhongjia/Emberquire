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
	"net/http"
	"time"
)

type Config struct {
	BaseURL string // e.g. https://api.openai.com/v1
	APIKey  string
	Model   string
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
