// cmd/test-pipeline/main.go
//
// Test manual del pipeline completo:
// PDF → MinIO → MongoDB (pending) → goroutine → Ollama → MongoDB (completed)
//
// Uso:
//
//	go run cmd/test-pipeline/main.go <archivo.pdf>
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/rs/zerolog"
	"github.com/whoAngeel/senda/internal/config"
	"github.com/whoAngeel/senda/internal/queue"
	"github.com/whoAngeel/senda/internal/service"
	"github.com/whoAngeel/senda/internal/storage"
)

func main() {
	if len(os.Args) < 2 {
		log.Fatal("uso: go run cmd/test-pipeline/main.go <archivo.pdf>")
	}

	pdfPath := os.Args[1]

	// --- Setup ---
	cfg, _ := config.Load()
	logger := zerolog.New(os.Stdout).With().Timestamp().Logger()

	// Inicializar stores
	minioStore, err := storage.NewMinioStore(cfg.MinioEndpoint, cfg.MinioAccessKey, cfg.MinioSecretKey, cfg.MinioBucket, cfg.MinioUseSSL)
	if err != nil {
		log.Fatalf("minio init: %v", err)
	}

	ctx1, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	mongoStore, err := storage.NewMongoStore(ctx1, cfg.MongoURI, cfg.MongoDatabase, cfg.MongoCollection)
	if err != nil {
		log.Fatalf("mongo init: %v", err)
	}
	// defer mongoStore.

	// Inicializar Queue
	redisQueue, err := queue.NewRedisQueue(cfg.RedisURL)
	if err != nil {
		log.Fatalf("redis init: %v", err)
	}
	defer redisQueue.Close()

	// Inicializar service
	hasher := service.NewHasher()
	docService := service.NewDocumentService(hasher, minioStore, &logger, mongoStore, redisQueue)

	// --- Test ---
	file, err := os.Open(pdfPath)
	if err != nil {
		log.Fatalf("open pdf: %v", err)
	}
	defer file.Close()

	info, _ := file.Stat()
	fmt.Printf("📄 Archivo: %s (%.2f MB)\n", info.Name(), float64(info.Size())/1024/1024)
	fmt.Println("⏳ Procesando...")

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	start := time.Now()
	result, err := docService.ProcessUpload(ctx, info.Name(), file)
	if err != nil {
		log.Fatalf("process upload: %v", err)
	}

	fmt.Printf("\n✅ Upload completado en %s\n", time.Since(start).Round(time.Millisecond))
	fmt.Printf("   ID:     %s\n", result.DocumentId)
	fmt.Printf("   Hash:   %s...\n", result.Hash[:16])
	fmt.Printf("   Status: %s\n", result.Status)
	fmt.Printf("   Cached: %v\n", result.Cached)

	if result.Cached {
		fmt.Println("\n⚡ Documento duplicado — resultado cacheado retornado")
		if result.LLMResult != nil {
			fmt.Printf("   Preview: %s...\n",
				result.LLMResult.Output[:min(200, len(result.LLMResult.Output))],
			)
		}
		return
	}

	// Polling hasta que el procesamiento termine
	fmt.Println("\n🔄 Esperando procesamiento (requiere un worker activo)...")

	docID := result.DocumentId
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()

	timeout := time.After(15 * time.Minute)

	for {
		select {
		case <-timeout:
			log.Fatal("timeout esperando resultado")

		case <-ticker.C:
			pollCtx, pollCancel := context.WithTimeout(context.Background(), 5*time.Second)
			doc, err := docService.GetByID(pollCtx, docID)
			pollCancel()

			if err != nil {
				fmt.Printf("   ⚠️  Error polling: %v\n", err)
				continue
			}

			fmt.Printf("   Status: %s (esperando...)\n", doc.Status)

			switch doc.Status {
			case "completed":
				fmt.Printf("\n🎉 ¡Procesamiento completado!\n")
				fmt.Printf("   Tokens usados: %d\n", doc.LLMResult.TokensUsed)
				fmt.Printf("   Duración LLM:  %dms\n", doc.LLMResult.DurationMs)
				fmt.Printf("\n--- RESULTADO ---\n%s\n", doc.LLMResult.Output)
				return

			case "failed":
				log.Fatalf("procesamiento fallido: %s", doc.ErrorMessage)
			}
		}
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
