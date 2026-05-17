package llm

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type Client struct {
	APIKey     string
	BaseURL    string
	Model      string
	HTTPClient *http.Client
}

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type ChatRequest struct {
	Model       string    `json:"model"`
	Messages    []Message `json:"messages"`
	Temperature float64   `json:"temperature,omitempty"`
	MaxTokens   int       `json:"max_tokens,omitempty"`
	Stream      bool      `json:"stream,omitempty"`
}

type ChatResponse struct {
	ID      string `json:"id"`
	Object  string `json:"object"`
	Created int64  `json:"created"`
	Model   string `json:"model"`
	Choices []struct {
		Index        int     `json:"index"`
		Message      Message `json:"message"`
		FinishReason string  `json:"finish_reason"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage"`
}

func NewClient(apiKey string) *Client {
	return &Client{
		APIKey:  apiKey,
		BaseURL: "https://api.openai.com/v1",
		Model:   "gpt-3.5-turbo",
		HTTPClient: &http.Client{
			Timeout: 60 * time.Second,
		},
	}
}

func (c *Client) WithBaseURL(url string) *Client {
	c.BaseURL = url
	return c
}

func (c *Client) WithModel(model string) *Client {
	c.Model = model
	return c
}

func (c *Client) buildPrompt(question string, context []string, history []Message) []Message {
	var messages []Message

	systemPrompt := `你是一个专业的AI助手，请基于提供的参考资料回答用户的问题。
如果参考资料中没有相关信息，请明确说明。
回答要准确、简洁、有帮助。`

	messages = append(messages, Message{
		Role:    "system",
		Content: systemPrompt,
	})

	for _, msg := range history {
		messages = append(messages, msg)
	}

	var userContent strings.Builder
	if len(context) > 0 {
		userContent.WriteString("参考资料：\n")
		for i, ctx := range context {
			userContent.WriteString(fmt.Sprintf("[%d] %s\n", i+1, ctx))
		}
		userContent.WriteString("\n")
	}
	userContent.WriteString("用户问题：")
	userContent.WriteString(question)

	messages = append(messages, Message{
		Role:    "user",
		Content: userContent.String(),
	})

	return messages
}

func (c *Client) Chat(question string, context []string, history []Message) (string, error) {
	messages := c.buildPrompt(question, context, history)

	reqBody := ChatRequest{
		Model:       c.Model,
		Messages:    messages,
		Temperature: 0.7,
		MaxTokens:   2000,
	}

	jsonData, err := json.Marshal(reqBody)
	if err != nil {
		return "", fmt.Errorf("failed to marshal request: %w", err)
	}

	url := strings.TrimRight(c.BaseURL, "/") + "/chat/completions"
	req, err := http.NewRequest("POST", url, bytes.NewBuffer(jsonData))
	if err != nil {
		return "", fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.APIKey)

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("API returned status %d: %s", resp.StatusCode, string(body))
	}

	var chatResp ChatResponse
	if err := json.NewDecoder(resp.Body).Decode(&chatResp); err != nil {
		return "", fmt.Errorf("failed to decode response: %w", err)
	}

	if len(chatResp.Choices) == 0 {
		return "", fmt.Errorf("no choices in response")
	}

	return chatResp.Choices[0].Message.Content, nil
}

func BuildContextParagraphs(results []interface{}) []string {
	var paragraphs []string
	for _, r := range results {
		if sr, ok := r.(struct {
			Content string `json:"content"`
		}); ok {
			paragraphs = append(paragraphs, sr.Content)
		}
	}
	return paragraphs
}
