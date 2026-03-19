package llm

import (
	"context"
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

// ==== IMPLEMENTACION ====
// Ver openrouter.go para la implementación de OpenRouter
