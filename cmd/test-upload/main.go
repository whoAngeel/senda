package main

import (
	"context"
	"fmt"
	"log"
	"os"

	"github.com/rs/zerolog"
	"github.com/whoAngeel/senda/internal/service"
	"github.com/whoAngeel/senda/internal/storage"
)

func main() {
	if len(os.Args) < 2 {
		log.Fatal("usage: go run cmd/test-upload/main.go <file.pdf>")
	}

	logger := zerolog.New(os.Stdout)

	filename := os.Args[1]

	minioStore, err := storage.NewMinioStore(
		"localhost:9000",
		"minioadmin",
		"minioadmin",
		"senda-bucket",
		false, // useSSL
	)
	if err != nil {
		log.Fatalf("Error creating MinIO store: %v", err)
	}

	// Crear document service
	hasher := service.NewHasher()
	docService := service.NewDocumentService(hasher, minioStore, &logger, nil, nil)

	// Abrir archivo
	file, err := os.Open(filename)
	if err != nil {
		log.Fatalf("Error opening file: %v", err)
	}
	defer file.Close()
	// hash y upload
	fmt.Printf("Uploading %s to MinIO...\n", filename)
	hash, size, err := docService.HashAndUpload(context.Background(), filename, file)

	fmt.Printf("✅ Upload successful!\n")
	fmt.Printf("   Hash: %s\n", hash)
	fmt.Printf("   Size: %d bytes (%.2f MB)\n", size, float64(size)/(1024*1024))
	fmt.Printf("   Key in MinIO: %s.pdf\n", hash)

	// Verificar que existe en MinIO
	exists, err := minioStore.Exists(context.Background(), hash+".pdf")
	if err != nil {
		log.Fatalf("Error checking existence: %v", err)
	}

	if exists {
		fmt.Println("✨ File verified in MinIO!")
	} else {
		fmt.Println("❌ File not found in MinIO!")
	}
}
