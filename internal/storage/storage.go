package storage

import (
	"context"
	"io"

	"github.com/whoAngeel/senda/internal/domain"
)

// FileStore abstrae operaciones sobre archivos binario
// Implementaciones MinIO, S3, filesystem local
type FileStore interface {
	// sube un archivo, si el size es -1, se determina automaticamente
	Upload(ctx context.Context, key string, reader io.Reader, size int64) error

	// Download descarga un archivo, el caller debe cerrar el readercloser
	Download(ctx context.Context, key string) (io.ReadCloser, error)

	// Delete elimina un archivo
	Delete(ctx context.Context, key string) error

	// verifica si un archivo existe
	Exists(ctx context.Context, key string) (bool, error)
}

// Implementaciones Mongo, Postgres, etc
type DocumentStore interface {
	// crea un nuevo documento
	Create(ctx context.Context, doc *domain.Document) error

	// obtiene un documento por id
	GetByID(ctx context.Context, id string) (*domain.Document, error)

	// obtiene un documento por hash
	GetByHash(ctx context.Context, hash string) (*domain.Document, error)

	// actualiza un documento
	UpdateStatus(ctx context.Context, id string, status domain.Status, result *domain.LLMResult, errorMessage string) error

	// Incrementa reintentos
	IncrementRetry(ctx context.Context, id string) error
}
