package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// OpenRouterConfig agrupa la configuracion de OpenRouter
type OpenRouterConfig struct {
	BaseURL     string
	APIKey      string
	Model       string
	Temperature float64
	Timeout     time.Duration
}

// OpenRouterClient implementa la interfaz Client
type OpenRouterClient struct {
	baseURL     string
	apiKey      string
	model       string
	temperature float64
	httpClient  *http.Client
}

func NewOpenRouterClient(cfg OpenRouterConfig) *OpenRouterClient {
	return &OpenRouterClient{
		baseURL:     cfg.BaseURL,
		apiKey:      cfg.APIKey,
		model:       cfg.Model,
		temperature: cfg.Temperature,
		httpClient: &http.Client{
			Timeout: cfg.Timeout,
		},
	}
}

// openRouterRequest estructura esperada por OpenRouter
type openRouterRequest struct {
	Model       string               `json:"model"`
	Messages    []openRouterMessage  `json:"messages"`
	Temperature float64              `json:"temperature,omitempty"`
	Stream      bool                 `json:"stream"`
}

type openRouterMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// openRouterResponse estructura de respuesta
type openRouterResponse struct {
	ID      string `json:"id"`
	Model   string `json:"model"`
	Choices []struct {
		Message struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage"`
}

func (c *OpenRouterClient) Generate(ctx context.Context, req GenerateRequest) (*GenerateResponse, error) {
	start := time.Now()

	temperature := c.temperature
	if req.Options != nil {
		temperature = req.Options.Temperature
	}
	model := c.model
	if req.Model != "" && req.Model != "qwen2.5:14b" { // Ignorar default de Ollama antiguo si viene
		model = req.Model
	}

	orReq := openRouterRequest{
		Model:       model,
		Messages:    []openRouterMessage{{Role: "user", Content: req.Prompt}},
		Temperature: temperature,
		Stream:      false,
	}

	body, err := json.Marshal(orReq)
	if err != nil {
		return nil, fmt.Errorf("openrouter generate: marshal: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("openrouter generate: new request: %w", err)
	}

	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+c.apiKey)
	httpReq.Header.Set("HTTP-Referer", "http://localhost:5050") // requerido por openrouter
	httpReq.Header.Set("X-Title", "Senda Backend")

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("openrouter generate: do: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return nil, fmt.Errorf("openrouter generate: status %d: %s", resp.StatusCode, errBody)
	}

	var orResp openRouterResponse
	if err := json.NewDecoder(resp.Body).Decode(&orResp); err != nil {
		return nil, fmt.Errorf("openrouter generate: decode json: %w", err)
	}

	if len(orResp.Choices) == 0 {
		return nil, fmt.Errorf("openrouter generate: no choices returned")
	}

	durationNs := time.Since(start).Nanoseconds()

	result := &GenerateResponse{
		Model:           orResp.Model,
		Response:        orResp.Choices[0].Message.Content,
		Done:            true,
		TotalDuration:   durationNs,
		EvalCount:       orResp.Usage.CompletionTokens,
		PromptEvalCount: orResp.Usage.PromptTokens,
	}

	return result, nil
}
