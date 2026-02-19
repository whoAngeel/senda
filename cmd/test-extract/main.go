package main

import (
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/whoAngeel/senda/pkg/pdfutil"
)

func main() {
	if len(os.Args) < 2 {
		log.Fatal("Usage: go run cmd/test-extract/main.go <archivo.pdf>")
	}

	filename := os.Args[1]

	file, err := os.Open(filename)
	if err != nil {
		log.Fatalf("Error abriendo archivo: %v", err)
	}
	defer file.Close()

	fmt.Printf("📄 Extrayendo texto de: %s\n\n", filename)

	text, err := pdfutil.ExtractText(file)
	if err != nil {
		log.Fatalf("❌ Error extrayendo texto: %v", err)
	}

	fmt.Println("✅ Texto extraído exitosamente")
	fmt.Printf("📊 Longitud: %d caracteres\n", len(text))
	fmt.Printf("📊 Palabras aprox: %d\n\n", len(strings.Fields(text)))

	// Mostrar primeros 500 chars
	preview := text
	if len(text) > 500 {
		preview = text[:500] + "\n\n[... contenido truncado para preview ...]"
	}

	fmt.Println("--- PREVIEW ---")
	fmt.Println(preview)
}
