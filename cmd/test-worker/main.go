package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/whoAngeel/senda/internal/config"
	"github.com/whoAngeel/senda/internal/domain"
	"github.com/whoAngeel/senda/internal/llm"
	"github.com/whoAngeel/senda/internal/queue"
	"github.com/whoAngeel/senda/internal/storage"
	"github.com/whoAngeel/senda/internal/worker"
	"github.com/whoAngeel/senda/internal/ws"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config: %v", err)
	}

	// Wiring de dependencias (igual que main.go)
	redisQueue, err := queue.NewRedisQueue(cfg.RedisURL)
	if err != nil {
		log.Fatalf("redis: %v", err)
	}
	defer redisQueue.Close()

	minioStore, err := storage.NewMinioStore(
		cfg.MinioEndpoint,
		cfg.MinioAccessKey,
		cfg.MinioSecretKey,
		cfg.MinioBucket,
		cfg.MinioUseSSL,
	)
	if err != nil {
		log.Fatalf("minio: %v", err)
	}

	mongoStore, err := storage.NewMongoStore(
		context.Background(),
		cfg.MongoURI,
		cfg.MongoDatabase,
		cfg.MongoCollection,
	)
	if err != nil {
		log.Fatalf("mongo: %v", err)
	}

	openRouterClient := llm.NewOpenRouterClient(llm.OpenRouterConfig{
		BaseURL:     cfg.OpenRouterURL,
		APIKey:      cfg.OpenRouterAPIKey,
		Model:       cfg.OpenRouterModel,
		Temperature: cfg.OpenRouterTemperature,
		Timeout:     cfg.OpenRouterTimeout,
	})

	hub := ws.NewHub()
	go hub.Run(context.Background())

	// Pool con 1 worker para facilitar el debug
	pool := worker.NewPool(
		worker.PoolConfig{
			Workers:    1,
			JobTimeout: 5 * time.Minute,
			MaxRetries: 1,
		},
		redisQueue, minioStore, mongoStore, openRouterClient, hub,
	)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	pool.Start(ctx)

	if len(os.Args) < 2 {
		log.Fatalf("Uso: go run cmd/test-worker/main.go <archivo.pdf>")
	}

	// Subir un PDF real a MinIO y encolar el job manualmente
	pdfPath := os.Args[1] // go run cmd/test-worker/main.go archivo.pdf
	docID, err := uploadAndEnqueue(ctx, pdfPath, minioStore, mongoStore, redisQueue)
	if err != nil {
		log.Fatalf("setup: %v", err)
	}

	fmt.Printf("⏳ Job encolado (Doc ID: %s), esperando procesamiento...\n", docID)

	// Polling hasta que el documento cambie de estado
	for {
		select {
		case <-ctx.Done():
			log.Fatal("❌ Timeout esperando resultado")
		case <-time.After(5 * time.Second):
			doc, err := mongoStore.GetByID(ctx, docID)
			if err != nil {
				continue
			}
			fmt.Printf("  Status: %s\n", doc.Status)
			if doc.Status == "completed" {
				if doc.LLMResult != nil {
					fmt.Printf("✅ Pipeline OK — Output preview: %.100s...\n", doc.LLMResult.Output)
				} else {
					fmt.Printf("✅ Pipeline OK — (No LLM Result)\n")
				}
				pool.Shutdown()
				return
			}
			if doc.Status == "failed" {
				log.Fatalf("❌ Job failed: %s", doc.ErrorMessage)
			}
		}
	}
}

func uploadAndEnqueue(ctx context.Context, path string, minioStore *storage.MinioStore, mongoStore *storage.MongoStore, q *queue.RedisQueue) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("open file: %w", err)
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return "", fmt.Errorf("stat file: %w", err)
	}

	hash := fmt.Sprintf("test-hash-%d", time.Now().UnixNano())
	key := fmt.Sprintf("docs/%s.pdf", hash)

	if err := minioStore.Upload(ctx, key, f, info.Size()); err != nil {
		return "", fmt.Errorf("minio upload: %w", err)
	}

	doc := &domain.Document{
		Hash:     hash,
		Filename: path,
		FileSize: info.Size(),
		MimeType: "application/pdf",
		MinioKey: key,
		Status:   domain.StatusPending,
	}

	if err := mongoStore.Create(ctx, doc); err != nil {
		return "", fmt.Errorf("mongo create: %w", err)
	}

	job := domain.Job{
		DocumentID: doc.ID,
		MinioKey:   key,
	}

	if err := q.Enqueue(ctx, job); err != nil {
		return "", fmt.Errorf("queue enqueue: %w", err)
	}

	return doc.ID, nil
}
