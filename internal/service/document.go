package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/rs/zerolog"
	"github.com/whoAngeel/senda/internal/domain"
	"github.com/whoAngeel/senda/internal/llm"
	"github.com/whoAngeel/senda/internal/queue"
	"github.com/whoAngeel/senda/internal/storage"
	"github.com/whoAngeel/senda/pkg/pdfutil"
)

// orquesta la logica de negocio de documentos
type DocumentService struct {
	hasher       *Hasher
	fileStore    storage.FileStore
	logger       *zerolog.Logger
	docStore     storage.DocumentStore
	ollamaClient *llm.OllamaClient
	queue        queue.JobQueue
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

// processUpload: hash -> dedup check -> upload -> persist
func (s *DocumentService) ProcessUpload(ctx context.Context, filename string, file io.Reader) (*UploadResult, error) {
	// hash + upload a Minio en un solo pass de stream
	hash, size, err := s.HashAndUpload(ctx, filename, file)
	if err != nil {
		return nil, fmt.Errorf("process upload %q: %w", filename, err)
	}

	// deduplicacion check
	existing, err := s.docStore.GetByHash(ctx, hash)
	if err != nil && !errors.Is(err, domain.ErrDocumentNotFound) {
		return nil, fmt.Errorf("dedup check for %q: %w", hash, err)
	}

	if existing != nil {
		// el contenido ya fue procesado o esta siendo procesado
		return &UploadResult{
			DocumentId: existing.ID,
			Hash:       existing.Hash,
			Status:     existing.Status,
			LLMResult:  existing.LLMResult,
			Cached:     true,
		}, nil
	}

	// documento nuevo - persistir con status pending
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

	// Encolar en redis en lugar de goroutine directa
	job := domain.Job{
		DocumentID: doc.ID,
		Hash:       doc.Hash,
		MinioKey:   doc.MinioKey,
		FileName:   doc.Filename,
		EnqueuedAt: time.Now(),
	}

	if err := s.queue.Enqueue(ctx, job); err != nil {
		// si falla el enqueue, el documento queda "pending"
		// el health endpoint puede detectar documentos huerfanos
		return nil, fmt.Errorf("enqueue job for document %s: %w", doc.ID, err)
	}

	return &UploadResult{
		DocumentId: doc.ID,
		Hash:       doc.Hash,
		Status:     doc.Status,
		Cached:     false,
	}, nil
}

// getbyid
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

func (s *DocumentService) ExtractPDFText(ctx context.Context, minioKey string) (string, error) {
	reader, err := s.fileStore.Download(ctx, minioKey)
	if err != nil {
		return "", fmt.Errorf("download pdf %q: %w", minioKey, err)
	}
	defer reader.Close()

	// TODO: implementar seeker ()
	data, err := io.ReadAll(reader)
	if err != nil {
		return "", fmt.Errorf("read pdf content: %w", err)
	}

	// extract text
	text, err := pdfutil.ExtractTextFromBytes(data)
	if err != nil {
		return "", fmt.Errorf("extract text: %w", err)
	}
	return text, nil
}

func (s *DocumentService) processDocumentAsync(doc *domain.Document) {
	// context propio para el proceramiento
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	logger := s.logger.With().Str("document_id", doc.ID).Str("filename", doc.Filename).Logger()
	logger.Info().Msg("starting async processing")

	// update status to processing
	doc.MarkProcessing()
	if err := s.docStore.UpdateStatus(ctx, doc.ID, domain.StatusProcessing, nil, ""); err != nil {
		logger.Error().Err(err).Msg("failed to update status to processing")
		// no return pending to finish analyze
	}

	// download pdf from minio
	pdfReader, err := s.fileStore.Download(ctx, doc.MinioKey)
	if err != nil {
		s.handleProcessingError(ctx, doc, &logger, fmt.Errorf("download pdf: %w", err))
		return
	}
	defer pdfReader.Close()

	logger.Info().Msg("pdf downloaded from minio")

	// extract text
	pdfBytes, err := io.ReadAll(pdfReader)
	if err != nil {
		s.handleProcessingError(ctx, doc, &logger, fmt.Errorf("read pdf bytes: %w", err))
		return
	}

	text, err := pdfutil.ExtractTextFromBytes(pdfBytes)
	if err != nil {
		s.handleProcessingError(ctx, doc, &logger, fmt.Errorf("extract text: %w", err))
		return
	}

	// validacion: si el texto esta vacio, el pdf puede ser escaneado
	if len(text) < 50 {
		s.handleProcessingError(ctx, doc, &logger, fmt.Errorf("pdf is empty or contains no text"))
		return
	}

	// contruir prompt
	prompt, err := llm.BuildAnalysisPrompt(llm.PromptData{
		Filename: doc.Filename,
		Text:     text,
	})
	if err != nil {
		s.handleProcessingError(ctx, doc, &logger, fmt.Errorf("build prompt: %w", err))
		return
	}

	logger.Info().Msg("sending to ollama, waiting for response")

	start := time.Now()
	resp, err := s.ollamaClient.Generate(ctx, llm.GenerateRequest{
		Prompt: prompt,
	})
	if err != nil {
		s.handleProcessingError(ctx, doc, &logger, fmt.Errorf("ollama generate: %w", err))
		return
	}

	elapsed := time.Since(start)
	logger.Info().Dur("elapsed", elapsed).
		Int("tokens_generated", resp.EvalCount).
		Int("tokens_prompt", resp.PromptEvalCount).
		Msg("ollama response received")

	// Guardar resultado
	result := &domain.LLMResult{
		Output:     resp.Response,
		TokensUsed: resp.TotalTokens(),
		DurationMs: resp.DurationMs(),
	}

	doc.MarkCompleted(result)

	if err := s.docStore.UpdateStatus(ctx, doc.ID, domain.StatusCompleted, result, ""); err != nil {
		// el resultado ya esta caldulado pero no se pudo guardar
		logger.Error().Err(err).Str("result_preview", resp.Response[:min(100, len(resp.Response))]).Msg("failed to update status to completed")
		return
	}
	logger.Info().Dur("total_duration", time.Duration(elapsed.Milliseconds())).Msg("document processed successfully")
}

// helper que centraliza el manejo de errores
func (s *DocumentService) handleProcessingError(ctx context.Context, doc *domain.Document, logger *zerolog.Logger, err error) {
	logger.Error().Err(err).Msg("processing failed")

	doc.MarkFailed(err.Error())

	if dbErr := s.docStore.UpdateStatus(ctx, doc.ID, domain.StatusFailed, nil, err.Error()); dbErr != nil {
		logger.Error().Err(dbErr).Str("original_error", err.Error()).Str("db_error", dbErr.Error()).Msg("failed to update status to failed")
	}
}
