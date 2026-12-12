package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/nickhirras/loot/internal/config"
)

// askModel only transmits text to an operator-chosen endpoint. No tool calls,
// hidden conversation state, server credentials or executable responses.
func askModel(ctx context.Context, c config.AI, prompt string) (string, error) {
	secret, err := config.Secret(c.APIKey, c.APIKeyPath)
	if err != nil {
		return "", err
	}
	payload := map[string]any{
		"model": c.Model, "stream": false,
		"messages": []map[string]string{
			{"role": "system", "content": aiInstructions},
			{"role": "user", "content": prompt},
		},
	}
	var path string
	switch c.Provider {
	case "ollama":
		path = "/api/chat"
		payload["options"] = map[string]int{"num_predict": 900}
	case "openai-compatible":
		path = "/chat/completions"
		payload["max_tokens"] = 900
	default:
		return "", errors.New("unknown provider")
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+path, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if secret != "" {
		req.Header.Set("Authorization", "Bearer "+secret)
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", errors.New("provider request failed")
	}
	type message struct {
		Content string `json:"content"`
	}
	var result struct {
		Message message `json:"message"`
		Choices []struct {
			Message message `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 256<<10)).Decode(&result); err != nil {
		return "", err
	}
	answer := result.Message.Content
	if len(result.Choices) > 0 {
		answer = result.Choices[0].Message.Content
	}
	if strings.TrimSpace(answer) == "" {
		return "", errors.New("empty provider response")
	}
	return strings.TrimSpace(answer), nil
}
