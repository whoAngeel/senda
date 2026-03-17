package worker

import (
	"context"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/whoAngeel/senda/internal/domain"
	"github.com/whoAngeel/senda/internal/llm"
	"github.com/whoAngeel/senda/internal/queue"
	"github.com/whoAngeel/senda/internal/storage"
	"github.com/whoAngeel/senda/internal/ws"
	"github.com/whoAngeel/senda/pkg/pdfutil"
)

// agrupa todo lo que necesita el pool para funcionar.
type PoolConfig struct {
	Workers    int           // cuantas go routines paralelas
	JobTimeout time.Duration // 5 min
	MaxRetries int           // reintentos antes de marcar como failed
}

type Pool struct {
	cfg         PoolConfig
	queue       queue.JobQueue
	fileStorage storage.FileStore
	docStore    storage.DocumentStore
	llmClient   llm.Client
	wg          sync.WaitGroup // para esperar a que terminen todos los workers
	hub         *ws.Hub
}

// Construye el pool con sus dependencias
func NewPool(
	cfg PoolConfig,
	q queue.JobQueue,
	fs storage.FileStore,
	ds storage.DocumentStore,
	llmClient llm.Client,
	hub *ws.Hub,
) *Pool {
	return &Pool{
		cfg:         cfg,
		queue:       q,
		fileStorage: fs,
		docStore:    ds,
		llmClient:   llmClient,
		hub:         hub,
	}
}

// start lanza cfg.workers goroutines. Cada una corre su loop de forma independiente.
// no bloquea, retorna inmediatamente mientras los workers corren en background
func (p *Pool) Start(ctx context.Context) {
	for i := range p.cfg.Workers {
		p.wg.Add(1)
		// capturar 1 en closure: cada goroutine tiene su propio ID para logs
		go func(workerID int) {
			defer p.wg.Done()
			p.runWorker(ctx, workerID)
		}(i)
	}
	log.Info().Int("workers", p.cfg.Workers).Msg("workers pool started")
}

// Shutdown espera a que todos los workers terminen su job actual.
// Se llama DESPUÉS de cancelar el ctx, por eso los workers ya están saliendo.
// La garantía: ningún job queda a medias cuando el servidor se apaga.
func (p *Pool) Shutdown() {
	log.Info().Msg("worker pool shutting down, waiting for active jobs...")
	p.wg.Wait()
	log.Info().Msg("worker pool stopped cleanly")
}

func (p *Pool) runWorker(ctx context.Context, id int) {
	logger := log.With().Int("worker_id", id).Logger()
	logger.Debug().Msg("worker started")

	for {
		// primero chequeamos si debemos salir
		// case: ctx se cancele mientras no haya jobs
		select {
		case <-ctx.Done():
			logger.Debug().Msg("worker stopping (context cancelled)")
			return
		default:
			// no cancelado -> intentar tomar un job
		}

		job, err := p.queue.Dequeue(ctx)
		if err != nil {
			// Error real (no timeout): logger y continuar
			logger.Error().Err(err).Msg("failed to dequeue job: retrying in 1s")
			time.Sleep(time.Second)
			continue
		}
		if job == nil {
			// timeout de BRPOP -> no haybia jobs.
			continue
		}
		logger.Info().Str("document_id", job.DocumentID).Str("filename", job.FileName).Msg("processing job")
		p.processJob(ctx, job, logger.With().Str("document_id", job.DocumentID).Logger())
	}
}

// ejecuta el pipeline completo para un job
// tiene su propio timeout para que un pdf que tarda mucho no bloquee al worker
func (p *Pool) processJob(parentCtx context.Context, job *domain.Job, logger zerolog.Logger) {
	// timeout independiente del context padre
	ctx, cancel := context.WithTimeout(parentCtx, p.cfg.JobTimeout)
	defer cancel()

	// marcar como processing
	if err := p.docStore.UpdateStatus(ctx, job.DocumentID, domain.StatusProcessing, nil, ""); err != nil {
		logger.Error().Err(err).Msg("failed to update status to processing")
		return
	}

	p.hub.Broadcast(job.DocumentID, ws.NewStatusEvent(job.DocumentID, "processing", "Extracting text..."))

	// ejecutar pipeline y manejar errores
	result, err := p.runPipeline(ctx, job)
	if err != nil {
		logger.Error().Err(err).Msg("pipeline failed")
		p.handleFailure(ctx, job, err)
		return
	}

	// guardar resultado y marcar como completado
	if err := p.docStore.UpdateStatus(ctx, job.DocumentID, domain.StatusCompleted, result, ""); err != nil {
		logger.Error().Err(err).Msg("failed to update status to completed")
		return
	}

	preview := result.Output
	if len(preview) > 500 {
		preview = preview[:500] + "..."
	}
	p.hub.Broadcast(job.DocumentID, ws.NewCompletedEvent(job.DocumentID, preview, result.DurationMs))

	logger.Info().Int64("duration_ms", result.DurationMs).Msg("job completed successfully")
}

// contiene la logica pura para el procesamiento
// descarga - extraer texto - generar prompt - llamar a llm
func (p *Pool) runPipeline(ctx context.Context, job *domain.Job) (*domain.LLMResult, error) {
	// 1 descargar PDF de MINIO
	reader, err := p.fileStorage.Download(ctx, job.MinioKey)
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", job.MinioKey, err)
	}
	defer reader.Close()

	// leer bytes
	// TODO: issue: minio retorna readcloser sin seek
	pdfBytes, err := io.ReadAll(reader)
	if err != nil {
		return nil, fmt.Errorf("read pdf bytes: %w", err)
	}

	// extraer texto
	text, err := pdfutil.ExtractTextFromBytes(pdfBytes)
	if err != nil {
		return nil, fmt.Errorf("extract text: %w", err)
	}

	if text == "" {
		return nil, fmt.Errorf("pdf has no extractable text (might be scanned image)")
	}

	prompt, err := llm.BuildAnalysisPrompt(llm.PromptData{
		Filename: job.FileName,
		Text:     text,
	})
	if err != nil {
		return nil, fmt.Errorf("build prompt: %w", err)
	}

	start := time.Now()

	response, err := p.llmClient.Generate(ctx, llm.GenerateRequest{
		Prompt: prompt,
	})
	if err != nil {
		return nil, fmt.Errorf("llm generate: %w", err)
	}

	return &domain.LLMResult{
		Model:      response.Model,
		Output:     response.Response,
		TokensUsed: response.TotalTokens(),
		DurationMs: time.Since(start).Milliseconds(),
	}, nil
}

func (p *Pool) handleFailure(ctx context.Context, job *domain.Job, jobErr error) {
	// increntar retry counter
	if err := p.docStore.IncrementRetry(ctx, job.DocumentID); err != nil {
		log.Error().Err(err).Str("document_id", job.DocumentID).Msg("failed to increment retry counter")
		return
	}

	// Re encolar si quedan intentos
	// retry 1 > espera 2s, retry 2 > 4s, retry 3 > 8s
	if job.RetryCount < p.cfg.MaxRetries {
		backoff := time.Duration(1<<(job.RetryCount+1)) * time.Second
		log.Warn().
			Str("document_id", job.DocumentID).
			Int("retry", job.RetryCount+1).
			Dur("backoff", backoff).
			Err(jobErr).
			Msg("job failed, scheduling retry")

		time.Sleep(backoff)

		retryJob := *job
		retryJob.RetryCount++
		retryJob.EnqueuedAt = time.Now()

		if err := p.queue.Enqueue(ctx, retryJob); err != nil {
			log.Error().Err(err).Str("document_id", job.DocumentID).Msg("failed to re-enqueue")
		}
		return
	}

	// Sin más reintentos → marcar como failed definitivamente.
	if err := p.docStore.UpdateStatus(ctx, job.DocumentID, domain.StatusFailed, nil, jobErr.Error()); err != nil {
		log.Error().Err(err).Str("document_id", job.DocumentID).Msg("failed to mark as failed")
	}

	p.hub.Broadcast(job.DocumentID, ws.NewErrorEvent(job.DocumentID, jobErr.Error(), job.RetryCount, p.cfg.MaxRetries))

	log.Error().
		Str("document_id", job.DocumentID).
		Int("max_retries", p.cfg.MaxRetries).
		Err(jobErr).
		Msg("job permanently failed after max retries")
}
