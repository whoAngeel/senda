package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/whoAngeel/senda/internal/domain"
	"github.com/whoAngeel/senda/internal/storage"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	mongoStore, err := storage.NewMongoStore(
		ctx, "mongodb://localhost:27017/?directConnection=true",
		"senda", "documents",
	)

	if err != nil {
		log.Fatal("error creating mongo store: ", err)
	}

	log.Println("mongo store created successfully")

	doc := &domain.Document{
		Hash:      "abc123def457",
		Filename:  "test.pdf",
		FileSize:  1024,
		MimeType:  "application/pdf",
		MinioKey:  "abc123def457.pdf",
		Status:    domain.StatusPending,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}

	if err := mongoStore.Create(ctx, doc); err != nil {
		log.Fatalf("error creating document: %v", err)
	}

	fmt.Printf("✅ Documento creado con ID: %s\n", doc.ID)

	// Test 2: Buscar por hash (deduplicación)
	fmt.Println("\n--- Test 2: Buscar por hash ---")
	found, err := mongoStore.GetByHash(ctx, "abc123def457")
	if err != nil {
		log.Fatalf("Error buscando por hash: %v", err)
	}
	fmt.Printf("✅ Documento encontrado: %s (status: %s)\n", found.Filename, found.Status)

	// Test 3: Actualizar estado a processing
	fmt.Println("\n--- Test 3: Actualizar a processing ---")
	if err := mongoStore.UpdateStatus(ctx, doc.ID, domain.StatusProcessing, nil, ""); err != nil {
		log.Fatalf("Error actualizando estado: %v", err)
	}
	fmt.Println("✅ Estado actualizado a 'processing'")

	// Test 4: Completar con resultado LLM
	fmt.Println("\n--- Test 4: Completar con resultado ---")
	llmResult := &domain.LLMResult{
		Model:      "llama3.1:8b",
		PromptHash: "prompt_v1",
		Output:     "Este es un documento de prueba sobre...",
		TokensUsed: 150,
		DurationMs: 2340,
	}
	if err := mongoStore.UpdateStatus(ctx, doc.ID, domain.StatusCompleted, llmResult, ""); err != nil {
		log.Fatalf("Error marcando como completado: %v", err)
	}
	fmt.Println("✅ Documento marcado como completado")

	// Test 5: Verificar resultado completo
	fmt.Println("\n--- Test 5: Verificar resultado final ---")
	final, err := mongoStore.GetByID(ctx, doc.ID)
	if err != nil {
		log.Fatalf("Error obteniendo documento final: %v", err)
	}
	fmt.Printf("✅ Documento final:\n")
	fmt.Printf("   ID: %s\n", final.ID)
	fmt.Printf("   Hash: %s\n", final.Hash)
	fmt.Printf("   Status: %s\n", final.Status)
	fmt.Printf("   LLM Output: %s\n", final.LLMResult.Output)
	fmt.Printf("   Processed At: %v\n", final.ProcessedAt)

	// Test 6: Intentar duplicado (debe fallar)
	fmt.Println("\n--- Test 6: Intentar crear duplicado ---")
	duplicate := &domain.Document{
		Hash:      "abc123def457", // Mismo hash
		Filename:  "otro.pdf",
		FileSize:  2048,
		MimeType:  "application/pdf",
		MinioKey:  "abc123def457.pdf",
		Status:    domain.StatusPending,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	if err := mongoStore.Create(ctx, duplicate); err != nil {
		if err == domain.ErrDuplicateDocument {
			fmt.Println("✅ Duplicado detectado correctamente (deduplicación funciona)")
		} else {
			log.Fatalf("Error inesperado: %v", err)
		}
	} else {
		log.Fatal("❌ ERROR: Debería haber detectado duplicado!")
	}

	fmt.Println("\n🎉 Todos los tests pasaron exitosamente")
}
