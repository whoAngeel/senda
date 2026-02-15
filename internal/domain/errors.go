package domain

import "errors"

// errores de dominio (sentinel errors)
var (
	ErrDocumentNotFound  = errors.New("document not found")
	ErrDuplicateDocument = errors.New("document already exists")
	ErrInvalidDocument   = errors.New("invalid document")
	ErrHashMismatch      = errors.New("hash verification failed")
	ErrQueueFull         = errors.New("processing queue is full")
	ErrOllamaUnavailable = errors.New("ollama is unavailable")
	ErrOllamaTimeout     = errors.New("ollama request timed out")
	ErrInvalidStatus     = errors.New("invalid document status")
)
