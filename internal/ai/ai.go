// Package ai is a minimal OpenAI-compatible chat client used by the
// reading assistant. The endpoint, key and model are user-configured;
// nothing is sent until the user asks a question.
package ai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"
)

type Config struct {
	BaseURL string // e.g. https://api.openai.com/v1
	APIKey  string
	Model   string
	// SummaryModel optionally overrides Model for section summaries.
	SummaryModel string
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
	return c.chat(ctx, contextText, history, nil)
}

// ChatStream is Chat with a callback receiving each streamed token.
func (c Config) ChatStream(ctx context.Context, contextText string, history []Turn, onDelta func(string)) (string, error) {
	return c.chat(ctx, contextText, history, onDelta)
}

func (c Config) chat(ctx context.Context, contextText string, history []Turn, onDelta func(string)) (string, error) {
	if c.BaseURL == "" || c.APIKey == "" || c.Model == "" {
		return "", fmt.Errorf("请先在账号页配置 AI 接口")
	}
	if len(history) == 0 {
		return "", fmt.Errorf("空会话")
	}
	messages := []map[string]string{
		{"role": "system", "content": "你是阅读助手 Emberquire AI。用中文简洁回答，引用用户提供的书籍内容作答；若上下文带节选编号，请用 [1] 这样的标记注明出处。"},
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
		"model": c.Model, "messages": messages, "max_tokens": 1024, "stream": onDelta != nil,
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
	if onDelta != nil && strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		return readSSE(resp.Body, onDelta)
	}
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

// readSSE consumes an OpenAI-style event stream, invoking onDelta per
// content token and returning the assembled reply.
func readSSE(body io.Reader, onDelta func(string)) (string, error) {
	var reply strings.Builder
	reader := bufio.NewReaderSize(body, 1<<20)
	for {
		line, err := reader.ReadString('\n')
		if err != nil && err != io.EOF {
			return "", err
		}
		line = strings.TrimSpace(line)
		if payload, ok := strings.CutPrefix(line, "data:"); ok {
			payload = strings.TrimSpace(payload)
			if payload == "[DONE]" {
				break
			}
			var chunk struct {
				Choices []struct {
					Delta struct {
						Content string `json:"content"`
					} `json:"delta"`
				} `json:"choices"`
			}
			if json.Unmarshal([]byte(payload), &chunk) == nil && len(chunk.Choices) > 0 {
				if token := chunk.Choices[0].Delta.Content; token != "" {
					reply.WriteString(token)
					onDelta(token)
				}
			}
		}
		if err == io.EOF {
			break
		}
	}
	if reply.Len() == 0 {
		return "", fmt.Errorf("AI 流式接口返回空内容")
	}
	return reply.String(), nil
}

// SummaryTerm is one key term and its definition in a section summary.
type SummaryTerm struct {
	Term string `json:"term"`
	Def  string `json:"def"`
}

// SectionSummary is the structured summary requested for a section.
type SectionSummary struct {
	Summary   string        `json:"summary"`
	KeyPoints []string      `json:"key_points"`
	Terms     []SummaryTerm `json:"terms"`
	Questions []string      `json:"questions"`
}

// Empty reports whether the summary has no usable content.
func (s SectionSummary) Empty() bool {
	if strings.TrimSpace(s.Summary) != "" {
		return false
	}
	for _, p := range s.KeyPoints {
		if strings.TrimSpace(p) != "" {
			return false
		}
	}
	for _, t := range s.Terms {
		if strings.TrimSpace(t.Term) != "" || strings.TrimSpace(t.Def) != "" {
			return false
		}
	}
	for _, q := range s.Questions {
		if strings.TrimSpace(q) != "" {
			return false
		}
	}
	return true
}

// Markdown renders the summary as a compact Markdown note.
func (s SectionSummary) Markdown() string {
	var b strings.Builder
	section := func(title string) {
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString("**" + title + "**\n")
	}
	if summary := strings.TrimSpace(s.Summary); summary != "" {
		b.WriteString("**摘要**：" + summary + "\n")
	}
	points := make([]string, 0, len(s.KeyPoints))
	for _, p := range s.KeyPoints {
		if p = strings.TrimSpace(p); p != "" {
			points = append(points, p)
		}
	}
	if len(points) > 0 {
		section("要点")
		for _, p := range points {
			b.WriteString("- " + p + "\n")
		}
	}
	terms := make([]SummaryTerm, 0, len(s.Terms))
	for _, t := range s.Terms {
		t.Term, t.Def = strings.TrimSpace(t.Term), strings.TrimSpace(t.Def)
		if t.Term != "" || t.Def != "" {
			terms = append(terms, t)
		}
	}
	if len(terms) > 0 {
		section("术语")
		for _, t := range terms {
			if t.Term == "" {
				b.WriteString("- " + t.Def + "\n")
			} else {
				b.WriteString("- **" + t.Term + "**：" + t.Def + "\n")
			}
		}
	}
	questions := make([]string, 0, len(s.Questions))
	for _, q := range s.Questions {
		if q = strings.TrimSpace(q); q != "" {
			questions = append(questions, q)
		}
	}
	if len(questions) > 0 {
		section("思考题")
		for _, q := range questions {
			b.WriteString("- " + q + "\n")
		}
	}
	return strings.TrimSpace(b.String())
}

// ParseSectionSummary decodes a model reply that should be a JSON object,
// tolerating Markdown code fences and surrounding prose.
func ParseSectionSummary(reply string) (SectionSummary, error) {
	text := strings.TrimSpace(reply)
	text = strings.TrimPrefix(text, "```json")
	text = strings.TrimPrefix(text, "```")
	text = strings.TrimSuffix(text, "```")
	text = strings.TrimSpace(text)
	if start := strings.Index(text, "{"); start >= 0 {
		if end := strings.LastIndex(text, "}"); end > start {
			text = text[start : end+1]
		}
	}
	var out SectionSummary
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		return SectionSummary{}, fmt.Errorf("解析摘要 JSON 失败：%w", err)
	}
	if out.Empty() {
		return SectionSummary{}, fmt.Errorf("摘要内容为空")
	}
	return out, nil
}

// Summarize asks the model for a structured summary of the given section
// text and returns it parsed.
func (c Config) Summarize(ctx context.Context, contextText string) (SectionSummary, error) {
	prompt := "请总结上述书籍内容，只输出一个合法的 JSON 对象，不要输出代码块或额外文字。字段：summary（2-3 句摘要字符串）、key_points（3-5 条要点字符串数组）、terms（术语数组，每项含 term 与 def 字符串）、questions（2-3 个思考问题字符串数组）。"
	if model := strings.TrimSpace(c.SummaryModel); model != "" {
		c.Model = model
	}
	reply, err := c.Chat(ctx, contextText, []Turn{{Role: "user", Content: prompt}})
	if err != nil {
		return SectionSummary{}, err
	}
	return ParseSectionSummary(reply)
}
