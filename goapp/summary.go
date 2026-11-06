package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	codeFence = regexp.MustCompile("(?s)```.*?```")
	urlRE     = regexp.MustCompile(`https?://\S+`)
	spaceRE   = regexp.MustCompile(`\s+`)
	prefixRE  = regexp.MustCompile(`^(?:摘要|总结|简报)[：:\s]*`)
)

func cleanForSpeech(text string) string {
	text = codeFence.ReplaceAllString(text, " ")
	text = urlRE.ReplaceAllString(text, " ")
	text = strings.ReplaceAll(text, "`", "")
	text = strings.ReplaceAll(text, "**", "")
	text = strings.ReplaceAll(text, "__", "")
	text = strings.ReplaceAll(text, "#", "")
	text = strings.ReplaceAll(text, ">", "")
	text = strings.ReplaceAll(text, "|", " ")
	text = spaceRE.ReplaceAllString(text, " ")
	return strings.TrimSpace(text)
}

func cleanSummary(text string, maxChars int) string {
	text = cleanForSpeech(text)
	text = prefixRE.ReplaceAllString(text, "")
	text = strings.Trim(text, "\"'“”‘’")
	text = regexp.MustCompile(`\s+([，。！？；：,.!?;:])`).ReplaceAllString(text, "$1")
	if maxChars <= 0 {
		maxChars = 36
	}
	runes := []rune(text)
	if len(runes) > maxChars {
		cut := runes[:maxChars]
		boundary := -1
		for i := len(cut) - 1; i >= 0; i-- {
			if strings.ContainsRune("。；，", cut[i]) {
				boundary = i
				break
			}
		}
		if boundary >= maxChars*3/5 {
			cut = cut[:boundary+1]
		}
		text = strings.TrimRight(string(cut), "，,、；; ")
	}
	if text != "" && !strings.ContainsRune("。！？!?", []rune(text)[len([]rune(text))-1]) {
		text += "。"
	}
	return text
}

func summarize(event Event, cfg Config) (string, error) {
	summary := cfg.Summary
	if summary.Mode == "local" {
		return "", nil
	}
	apiKey := summary.APIKey
	if apiKey == "" {
		apiKey = env("DEEPSEEK_API_KEY")
	}
	if apiKey == "" {
		return "", nil
	}
	material := strings.TrimSpace(event.Message)
	if event.Excerpt != "" {
		if material != "" {
			material += "\n---\n"
		}
		material += event.Excerpt
	}
	if material == "" {
		return "", nil
	}
	if utf8.RuneCountInString(material) > 6000 {
		material = string([]rune(material)[:6000])
	}
	baseURL := strings.TrimRight(summary.BaseURL, "/")
	if baseURL == "" {
		baseURL = "https://api.deepseek.com"
	}
	model := summary.Model
	if model == "" {
		model = "deepseek-flash"
	}
	maxChars := summary.MaxChars
	if maxChars <= 0 {
		maxChars = 36
	}
	timeout := time.Duration(summary.TimeoutMs) * time.Millisecond
	if timeout <= 0 {
		timeout = 8 * time.Second
	}

	body := map[string]any{
		"model": model,
		"messages": []map[string]string{
			{
				"role": "system",
				"content": fmt.Sprintf(`你是 coding agent 的完成播报器。根据“用户这次的问题/要求”和“agent 的最后回复/工作记录”，用不超过 %d 个汉字说清楚这次交互的结果。
规则：
- 无论材料是什么语言，始终用简体中文。
- 如果是开发/修改：概括实际完成的结果（改了什么、验证了什么），不要复述用户请求。
- 如果是问答、解释、身份介绍或方案讨论：概括 agent 给出的答案、结论或能力，不要说“未执行开发任务”。
- 如果 agent 在等用户确认：概括它在等什么。
- 只有材料明确失败/拒绝时才说未完成或失败，并给出原因；不要猜测。
- 语气直接、中性、不防御；不要解释摘要器本身。
- 不要输出 markdown、代码、URL、文件路径列表、前缀，不要用问号结尾，只输出一句话。
示例：
用户问“who are you / what can you do”，agent 介绍自己是 Codex 和能做什么。
摘要：介绍了 Codex 的定位和可执行能力。
用户要求修复登录跳转，agent 修复并补了 3 个测试。
摘要：修复了登录跳转并补了三个回归测试。`, maxChars),
			},
			{
				"role":    "user",
				"content": fmt.Sprintf("agent: %s\n项目: %s\n用户这次的问题/要求（仅作上下文，不要复述）：\n%s\n\nagent 的最后回复/工作记录：\n%s", event.Agent, event.Project, event.UserMessage, material),
			},
		},
		"max_tokens":  120,
		"temperature": 0.2,
	}
	payload, _ := json.Marshal(body)
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(resp.Body)
		return "", fmt.Errorf("deepseek %d: %s", resp.StatusCode, truncate(buf.String(), 200))
	}
	var result struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", err
	}
	if len(result.Choices) == 0 {
		return "", nil
	}
	return cleanSummary(result.Choices[0].Message.Content, maxChars), nil
}

func env(key string) string {
	return strings.TrimSpace(os.Getenv(key))
}
