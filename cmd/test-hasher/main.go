package main

import (
	"bytes"
	"fmt"
	"log"
	"os"

	"github.com/whoAngeel/senda/internal/service"
)

func main() {
	if len(os.Args) < 2 {
		log.Fatal("usage: go run cmd/test-hasher/main.go <file.pdf>")

	}

	filename := os.Args[1]

	file, err := os.Open(filename)
	if err != nil {
		log.Fatal("Error opening file: %w", err)
	}
	defer file.Close()

	hasher := service.NewHasher()

	fmt.Println("Computing hash...")
	hash, size, err := hasher.ComputeHash(file)
	if err != nil {
		log.Fatalf("Error computing hash: %v", err)
	}

	fmt.Printf("Filename: %s\n", filename)
	fmt.Printf("Hash: %s\n", hash)
	fmt.Printf("Size: %d bytes\n", size)

	// Rebobinar el archivo al inicio para leerlo de nuevo
	if _, err := file.Seek(0, 0); err != nil {
		log.Fatalf("Error seeking file: %v", err)
	}

	var buf bytes.Buffer
	hash2, size2, err := hasher.HasherAndTee(file, &buf)

	if err != nil {
		log.Fatalf("Error in HashAndTee: %v", err)
	}

	fmt.Printf("✅ Hash (via Tee): %s\n", hash2)
	fmt.Printf("📦 Size: %d bytes\n", size2)
	fmt.Printf("📝 Buffer captured: %d bytes\n", buf.Len())

	// Verificar que ambos hashes son idénticos
	if hash != hash2 {
		log.Fatal("❌ Hashes don't match!")
	}
	fmt.Println("\n✨ Both methods produce identical hashes!")

}
