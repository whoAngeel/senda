package service

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
)

// hasher proporciona funcionalidad de hashing de archivos
type Hasher struct{}

func NewHasher() *Hasher {
	return &Hasher{}
}

// ConputeHash calcula el SHA-256 de un stream sin cargarlo en memoria
// return: el hash en formato hex, numero de bytes leidos, error si ocurre
func (h *Hasher) ComputeHash(r io.Reader) (string, int64, error) {
	hasher := sha256.New()

	// copiar del reader el hasher mientras contamos bytes
	n, err := io.Copy(hasher, r)
	if err != nil {
		return "", 0, fmt.Errorf("compute hash: %w", err)
	}

	hashBytes := hasher.Sum(nil)
	hashHex := hex.EncodeToString(hashBytes)

	return hashHex, n, nil
}

// byteCounter es un io.Reader que cuenta cuantos bytes se han leido
type byteCounter struct {
	Reader io.Reader
	Count  int64
}

func (bc *byteCounter) Read(p []byte) (int, error) {
	n, err := bc.Reader.Read(p)
	bc.Count += int64(n)
	return n, err
}

// Calcula el hash mientras permite que los datos fluyan a otro destino
func (h *Hasher) HasherAndTee(r io.Reader, w io.Writer) (string, int64, error) {
	hasher := sha256.New()
	counter := &byteCounter{Reader: r}

	// TeeReader: cada byte leido va al hasher y al writer
	tee := io.TeeReader(counter, hasher)

	// copiar a traves del teeReader
	if _, err := io.Copy(w, tee); err != nil {
		return "", 0, fmt.Errorf("hash and tee: %w", err)
	}

	hashBytes := hasher.Sum(nil)
	hashHex := hex.EncodeToString(hashBytes)

	return hashHex, counter.Count, nil
}
