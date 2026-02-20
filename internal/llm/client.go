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

// al ser una interface puede ser agnostico al agente
type Client interface {
	Generate(ctx context.Context, req GenerateRequest) (*GenerateResponse, error)
}

// representa el payload a ollama
type GenerateRequest struct {
	Model   string        `json:"model"`
	Prompt  string        `json:"prompt"`
	Stream  bool          `json:"stream"`
	Options *ModelOptions `json:"options,omitempty"`
}

// controla el comportamiento del modelo
type ModelOptions struct {
	Temperature float64 `json:"temperature"`
}

// respuesta de ollama cuando stream = false
type GenerateResponse struct {
	Model           string `json:"model"`
	Response        string `json:"response"`
	Done            bool   `json:"done"`
	TotalDuration   int64  `json:"total_duration"`    // nanosec
	EvalCount       int    `json:"eval_count"`        // tokens generados
	PromptEvalCount int    `json:"prompt_eval_count"` // tokens prompt
}

// convierte la duracion total de nanosec a milisec
func (r *GenerateResponse) DurationMs() int64 {
	return r.TotalDuration / int64(time.Millisecond)
}

// suma tokens prompt + tokens generados
func (r *GenerateResponse) TotalTokens() int {
	return r.PromptEvalCount + r.EvalCount
}

// ==== IMPLEMENTACION

// OllamaClient impleementa client usando net/http
type OllamaClient struct {
	baseURL     string
	model       string
	temperature float64
	httpClient  *http.Client
}

// OllamaConfig agrupa la configuración necesaria para crear el cliente.
type OllamaConfig struct {
	BaseURL     string
	Model       string
	Temperature float64
	Timeout     time.Duration
}

// crea un cliente ollama
func NewOllamaClient(cfg OllamaConfig) *OllamaClient {
	return &OllamaClient{
		baseURL:     cfg.BaseURL,
		model:       cfg.Model,
		temperature: cfg.Temperature,
		httpClient: &http.Client{
			// Timeout cubre toda la request (connect + write + read)
			// callback si no se pasa ctx
			Timeout: cfg.Timeout,
		},
	}
}

// envia un prompt a ollama y espera la respuesta completa
// stream: false, significa que esperamos la respuesta completa en un solo JSON
func (c *OllamaClient) Generate(ctx context.Context, req GenerateRequest) (*GenerateResponse, error) {
	req.Model = c.model
	req.Stream = false
	if req.Options == nil {
		req.Options = &ModelOptions{Temperature: c.temperature}
	}

	body, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("ollama generate: marshal request: %w", err)
	}

	// construir el request, se interrumpe a nivel de tcp
	httpReq, err := http.NewRequestWithContext(
		ctx, http.MethodPost, c.baseURL+"/api/generate", bytes.NewReader(body),
	)
	if err != nil {
		return nil, fmt.Errorf("ollama generate: create request: %w", err)
	}

	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		// propagar err con %w
		return nil, fmt.Errorf("ollama generate: do request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return nil, fmt.Errorf("ollama generate: unexpected status %d: %s", resp.StatusCode, errBody)
	}

	var result GenerateResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("ollama generate: decode response: %w", err)
	}

	if !result.Done {
		// sanidad, con stream=false, Done siempre debe ser true
		return nil, fmt.Errorf("ollama generate: response not done (unexpected streaming?)")
	}

	return &result, nil
}
