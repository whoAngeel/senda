package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/joho/godotenv"
	"github.com/whoAngeel/senda/internal/llm"
)

func main() {
	// Intentar cargar .env, pero no fallar si no existe (puede ser config via env vars)
	_ = godotenv.Load()

	if len(os.Args) < 2 {
		log.Fatal("uso: go run cmd/test-ollama/main.go <texto_a_analizar>")
	}

	text := os.Args[1]

	ollamaURL := os.Getenv("OLLAMA_URL")
	if ollamaURL == "" {
		ollamaURL = "http://localhost:11434"
	}

	client := llm.NewOllamaClient(llm.OllamaConfig{
		BaseURL:     ollamaURL,
		Model:       "qwen2.5:14b",
		Temperature: 0.1,
		Timeout:     5 * time.Minute,
	})

	prompt, err := llm.BuildAnalysisPrompt(llm.PromptData{
		Filename: "test-documento.txt",
		Text:     text,
	})
	if err != nil {
		log.Fatalf("error construyendo prompt: %v", err)
	}

	fmt.Println("=== PROMPT ENVIADO ===")
	fmt.Println(prompt[:min(300, len(prompt))] + "...")
	fmt.Println("\n=== ESPERANDO RESPUESTA DE OLLAMA ===")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	start := time.Now()
	resp, err := client.Generate(ctx, llm.GenerateRequest{
		Prompt: prompt,
	})
	if err != nil {
		log.Fatalf("error generando respuesta: %v", err)
	}

	fmt.Printf("\n=== RESPUESTA ===\n%s\n", resp.Response)
	fmt.Printf("\n=== MÉTRICAS ===\n")
	fmt.Printf("Duración total: %dms\n", resp.DurationMs())
	fmt.Printf("Tokens del prompt: %d\n", resp.PromptEvalCount)
	fmt.Printf("Tokens generados: %d\n", resp.EvalCount)
	fmt.Printf("Total tokens: %d\n", resp.TotalTokens())
	fmt.Printf("Tiempo real (cliente): %s\n", time.Since(start).Round(time.Millisecond))
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
