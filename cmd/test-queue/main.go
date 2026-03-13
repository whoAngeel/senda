// cmd/test-queue/main.go
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/whoAngeel/senda/internal/domain"
	"github.com/whoAngeel/senda/internal/queue"
)

func main() {
	q, err := queue.NewRedisQueue("redis://localhost:6379/0")
	if err != nil {
		log.Fatalf("connect: %v", err)
	}
	defer q.Close()

	ctx := context.Background()

	// --- Test 1: Enqueue + Dequeue básico ---
	job := domain.Job{
		DocumentID: "test-doc-001",
		Hash:       "abc123",
		MinioKey:   "abc123.pdf",
		FileName:   "test.pdf",
		EnqueuedAt: time.Now(),
	}

	if err := q.Enqueue(ctx, job); err != nil {
		log.Fatalf("enqueue: %v", err)
	}
	fmt.Println("✅ Enqueue OK")

	got, err := q.Dequeue(ctx)
	if err != nil {
		log.Fatalf("dequeue: %v", err)
	}
	if got == nil {
		log.Fatal("❌ Dequeue returned nil, expected a job")
	}
	if got.DocumentID != job.DocumentID {
		log.Fatalf("❌ DocumentID mismatch: got %q, want %q", got.DocumentID, job.DocumentID)
	}
	fmt.Printf("✅ Dequeue OK — DocumentID: %s\n", got.DocumentID)

	// --- Test 2: Cola vacía retorna nil sin error ---
	empty, err := q.Dequeue(ctx)
	if err != nil {
		log.Fatalf("❌ dequeue on empty queue returned error: %v", err)
	}
	if empty != nil {
		log.Fatalf("❌ expected nil on empty queue, got: %+v", empty)
	}
	fmt.Println("✅ Empty queue returns nil (no error) OK")

	fmt.Println("\n🎉 Queue smoke test passed")
}
