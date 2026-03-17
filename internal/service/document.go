package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/rs/zerolog"
	"github.com/whoAngeel/senda/internal/domain"
	"github.com/whoAngeel/senda/internal/queue"
	"github.com/whoAngeel/senda/internal/storage"
)

// DocumentService orquesta la lógica de negocio de documentos.
// Responsabilidades: recibir uploads, deduplicar, persistir y encolar.
// El procesamiento real (LLM) ocurre en el Worker Pool, no aquí.
type DocumentService struct {
	hasher    *Hasher
	fileStore storage.FileStore
	logger    *zerolog.Logger
	docStore  storage.DocumentStore
	queue     queue.JobQueue
}

func NewDocumentService(
	hasher *Hasher,
	fileStore storage.FileStore,
	logger *zerolog.Logger,
	docStore storage.DocumentStore,
	queue queue.JobQueue,
) *DocumentService {
	loggerService := logger.With().
		Str("service", "document").
		Logger()

	return &DocumentService{
		hasher:    hasher,
		fileStore: fileStore,
		logger:    &loggerService,
		docStore:  docStore,
		queue:     queue,
	}
}

type UploadResult struct {
	DocumentId string
	Hash       string
	Status     domain.Status
	LLMResult  *domain.LLMResult
	Cached     bool
}

// ProcessUpload ejecuta el pipeline de ingesta:
// hash → dedup check → upload a MinIO → persistir en MongoDB → encolar en Redis.
func (s *DocumentService) ProcessUpload(ctx context.Context, filename string, file io.Reader) (*UploadResult, error) {
	// hash + upload a MinIO en un solo pass de stream
	hash, size, err := s.HashAndUpload(ctx, filename, file)
	if err != nil {
		return nil, fmt.Errorf("process upload %q: %w", filename, err)
	}

	// distributed lock
	// dos request con el mismo pdf pueden llegar a tiempo
	acquired, err := s.queue.AcquireLock(ctx, hash)
	if err != nil {
		return nil, fmt.Errorf("acquire lock %q: %w", hash, err)
	}

	if !acquired {
		// otro request esta procesando este mismo hash
		s.logger.Debug().Str("hash", hash).Msg("lock not acquired, waiting for concurren upload")
		time.Sleep(500 * time.Millisecond)

		doc, err := s.docStore.GetByHash(ctx, hash)
		if err != nil {
			return nil, fmt.Errorf("get after lock wait: %q: %w", hash, err)
		}
		return &UploadResult{
			DocumentId: doc.ID,
			Hash:       doc.Hash,
			Status:     doc.Status,
			LLMResult:  doc.LLMResult,
			Cached:     true,
		}, nil
	}

	// liberar cuando se termine de crear el documento
	defer s.queue.ReleaseLock(ctx, hash)
	// distribuited lock END

	// deduplicación
	existing, err := s.docStore.GetByHash(ctx, hash)
	if err != nil && !errors.Is(err, domain.ErrDocumentNotFound) {
		return nil, fmt.Errorf("dedup check for %q: %w", hash, err)
	}

	if existing != nil {
		// contenido ya conocido → devolver estado actual sin reencolar
		return &UploadResult{
			DocumentId: existing.ID,
			Hash:       existing.Hash,
			Status:     existing.Status,
			LLMResult:  existing.LLMResult,
			Cached:     true,
		}, nil
	}

	// documento nuevo → persistir con status pending
	doc := &domain.Document{
		Hash:      hash,
		Filename:  filename,
		FileSize:  size,
		MimeType:  "application/pdf",
		MinioKey:  hash + ".pdf",
		Status:    domain.StatusPending,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}

	if err := s.docStore.Create(ctx, doc); err != nil {
		return nil, fmt.Errorf("create document: %w", err)
	}

	// encolar en Redis para que el Worker Pool lo procese
	job := domain.Job{
		DocumentID: doc.ID,
		Hash:       doc.Hash,
		MinioKey:   doc.MinioKey,
		FileName:   doc.Filename,
		EnqueuedAt: time.Now(),
	}

	if err := s.queue.Enqueue(ctx, job); err != nil {
		// el documento quedó "pending" en MongoDB
		// un proceso de recovery puede detectar estos huérfanos vía /health
		return nil, fmt.Errorf("enqueue job for document %s: %w", doc.ID, err)
	}

	return &UploadResult{
		DocumentId: doc.ID,
		Hash:       doc.Hash,
		Status:     doc.Status,
		Cached:     false,
	}, nil
}

// GetByID retorna un documento por su ID.
func (s *DocumentService) GetByID(ctx context.Context, id string) (*domain.Document, error) {
	doc, err := s.docStore.GetByID(ctx, id)
	if err != nil {
		if errors.Is(err, domain.ErrDocumentNotFound) {
			return nil, domain.ErrDocumentNotFound
		}
		s.logger.Error().Err(err).Str("id", id).Msg("failed to get document")
		return nil, fmt.Errorf("get by id %q: %w", id, err)
	}
	return doc, nil
}

// HashAndUpload calcula el SHA-256 del archivo mientras lo sube a MinIO.
// Usa io.Pipe para conectar el hashing con el upload en un solo pass,
// sin cargar el archivo completo en RAM.
func (s *DocumentService) HashAndUpload(ctx context.Context, filename string, file io.Reader) (string, int64, error) {
	pr, pw := io.Pipe()

	var hash string
	var size int64
	var hashErr error

	// goroutine escribe al pipe mientras hashea
	go func() {
		defer pw.Close()
		hash, size, hashErr = s.hasher.HasherAndTee(file, pw)
	}()

	// MinIO lee del pipe (streaming, sin buffer completo en RAM)
	tempKey := "tmp/" + filename
	if err := s.fileStore.Upload(ctx, tempKey, pr, -1); err != nil {
		s.logger.Error().Err(err).Msg("failed to upload file")
		return "", 0, fmt.Errorf("upload: %w", err)
	}

	if hashErr != nil {
		_ = s.fileStore.Delete(ctx, tempKey)
		return "", 0, fmt.Errorf("hash: %w", hashErr)
	}

	// renombrar tmp/{filename} → {hash}.pdf
	finalKey := hash + ".pdf"
	if err := s.copyAndDelete(ctx, tempKey, finalKey); err != nil {
		return "", 0, fmt.Errorf("rename to final key: %w", err)
	}

	return hash, size, nil
}

// copyAndDelete simula un rename en MinIO (que no tiene operación rename nativa).
func (s *DocumentService) copyAndDelete(ctx context.Context, srcKey, dstKey string) error {
	reader, err := s.fileStore.Download(ctx, srcKey)
	if err != nil {
		return fmt.Errorf("download temp: %w", err)
	}
	defer reader.Close()

	if err := s.fileStore.Upload(ctx, dstKey, reader, -1); err != nil {
		return fmt.Errorf("upload final: %w", err)
	}

	if err := s.fileStore.Delete(ctx, srcKey); err != nil {
		// no es crítico — el archivo temporal eventualmente expira
		s.logger.Warn().Err(err).Str("key", srcKey).Msg("failed to delete temp file")
	}

	return nil
}
