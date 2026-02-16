package service

import (
	"context"
	"fmt"
	"io"

	"github.com/rs/zerolog"
	"github.com/whoAngeel/senda/internal/storage"
)

// orquesta la logica de negocio de documentos
type DocumentService struct {
	hasher    *Hasher
	fileStore storage.FileStore
	logger    *zerolog.Logger
}

func NewDocumentService(fileStore storage.FileStore, logger *zerolog.Logger) *DocumentService {
	loggerService := logger.With().
		Str("service", "document").
		Logger()

	return &DocumentService{
		hasher:    NewHasher(),
		fileStore: fileStore,
		logger:    &loggerService,
	}
}

// calcula el hash de un archivo mientras lo sube a storage
// retorna: hash (hex) y size en bytes
func (s *DocumentService) HashAndUpload(ctx context.Context, filename string, file io.Reader) (string, int64, error) {
	// crea un pipe para conectar el reader con minio
	pr, pw := io.Pipe()

	var hash string
	var size int64
	var hashErr error

	// con goroutine, hashear mientras se sube al pipe
	go func() {
		defer pw.Close()
		hash, size, hashErr = s.hasher.HasherAndTee(file, pw)
	}()

	// minio lee del pipe (que esta siendo escrito en la goroutine)
	// esto permite streaming sin buffers grandes
	key := ""
	tempKey := "tmp/" + filename

	err := s.fileStore.Upload(ctx, tempKey, pr, -1)
	if err != nil {
		s.logger.Error().Err(err).Msg("failed to upload file")
		return "", 0, fmt.Errorf("upload: %w", err)
	}

	// esperar a que el hashing termine
	if hashErr != nil {
		// limpiar el archivo temporal
		_ = s.fileStore.Delete(ctx, tempKey)
		return "", 0, fmt.Errorf("hash: %w", hashErr)
	}

	// obtener el hash y renaming
	key = hash + ".pdf"
	// copia y borra (minio no tiene rename)
	err = s.copyAndDelete(ctx, tempKey, key)
	if err != nil {
		return "", 0, fmt.Errorf("rename to final hey: %w", err)
	}

	return hash, size, nil
}

// simula un rename en minio
func (s *DocumentService) copyAndDelete(ctx context.Context, srcKey, dstKey string) error {
	// download
	reader, err := s.fileStore.Download(ctx, srcKey)
	if err != nil {
		return fmt.Errorf("download temp: %w", err)
	}
	defer reader.Close()

	// upload
	err = s.fileStore.Upload(ctx, dstKey, reader, -1)
	if err != nil {
		return fmt.Errorf("upload final: %w", err)
	}

	// delete temp
	err = s.fileStore.Delete(ctx, srcKey)
	if err != nil {
		s.logger.Error().Err(err).Msg("failed to delete temp file")
		// No es crítico si falla el delete del temporal
	}

	return nil
}
