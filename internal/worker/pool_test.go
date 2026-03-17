package worker

import (
	"bytes"
	"context"
	"errors"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/whoAngeel/senda/internal/domain"
	"github.com/whoAngeel/senda/internal/llm"
	"github.com/whoAngeel/senda/internal/ws"
)

// === Mocks ===

type mockQueue struct {
	mu       sync.Mutex
	jobs     []domain.Job
	enqueued []domain.Job
	closed   bool
}

func (m *mockQueue) Enqueue(ctx context.Context, job domain.Job) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.enqueued = append(m.enqueued, job)
	return nil
}

func (m *mockQueue) Dequeue(ctx context.Context) (*domain.Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.jobs) == 0 {
		return nil, nil // simulate timeout/no jobs
	}
	job := m.jobs[0]
	m.jobs = m.jobs[1:]
	return &job, nil
}

func (m *mockQueue) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = true
	return nil
}

func (m *mockQueue) AcquireLock(ctx context.Context, hash string) (bool, error) {
	return true, nil
}

func (m *mockQueue) ReleaseLock(ctx context.Context, hash string) error {
	return nil
}

type mockFileStore struct {
	downloadData []byte
	downloadErr  error
}

func (m *mockFileStore) Upload(ctx context.Context, key string, reader io.Reader, size int64) error {
	return nil
}

func (m *mockFileStore) Download(ctx context.Context, key string) (io.ReadCloser, error) {
	if m.downloadErr != nil {
		return nil, m.downloadErr
	}
	return io.NopCloser(bytes.NewReader(m.downloadData)), nil
}

func (m *mockFileStore) Delete(ctx context.Context, key string) error         { return nil }
func (m *mockFileStore) Exists(ctx context.Context, key string) (bool, error) { return true, nil }

type mockDocStore struct {
	mu            sync.Mutex
	statusUpdates []statusUpdate
	retries       []string
}

type statusUpdate struct {
	id     string
	status domain.Status
	result *domain.LLMResult
	errMsg string
}

func (m *mockDocStore) Create(ctx context.Context, doc *domain.Document) error { return nil }

func (m *mockDocStore) GetByID(ctx context.Context, id string) (*domain.Document, error) {
	return nil, nil
}

func (m *mockDocStore) GetByHash(ctx context.Context, hash string) (*domain.Document, error) {
	return nil, nil
}

func (m *mockDocStore) UpdateStatus(ctx context.Context, id string, status domain.Status, result *domain.LLMResult, errorMessage string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.statusUpdates = append(m.statusUpdates, statusUpdate{id, status, result, errorMessage})
	return nil
}

func (m *mockDocStore) IncrementRetry(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.retries = append(m.retries, id)
	return nil
}

type mockLLM struct{}

func (m *mockLLM) Generate(ctx context.Context, req llm.GenerateRequest) (*llm.GenerateResponse, error) {
	return &llm.GenerateResponse{
		Model:           req.Model,
		Response:        "mocked llm response",
		Done:            true,
		TotalDuration:   1000,
		EvalCount:       10,
		PromptEvalCount: 5,
	}, nil
}

// === Tests ===

func TestWorkerPool_FailingJob(t *testing.T) {
	q := &mockQueue{
		jobs: []domain.Job{
			{
				DocumentID: "doc-1",
				FileName:   "test.pdf",
				MinioKey:   "minio/test.pdf",
			},
		},
	}

	fs := &mockFileStore{
		downloadErr: errors.New("simulated minio error"),
	}
	ds := &mockDocStore{}
	llmClient := &mockLLM{}

	cfg := PoolConfig{
		Workers:    1,
		JobTimeout: 5 * time.Second,
		MaxRetries: 0, // No retries so it fails immediately
	}

	pool := NewPool(cfg, q, fs, ds, llmClient, ws.NewHub())

	// Context for graceful shutdown
	ctx, cancel := context.WithCancel(context.Background())
	pool.Start(ctx)

	// Wait briefly to allow worker to process the single job
	time.Sleep(100 * time.Millisecond)

	// Initiate shutdown
	cancel()
	pool.Shutdown()

	/*
	 * Assertions
	 */

	ds.mu.Lock()
	defer ds.mu.Unlock()

	// It should update to StatusProcessing initially, then StatusFailed because of 0 maxRetries.
	if len(ds.statusUpdates) < 2 {
		t.Fatalf("expected at least 2 status updates (processing, failed), got %d: %+v", len(ds.statusUpdates), ds.statusUpdates)
	}

	if ds.statusUpdates[0].status != domain.StatusProcessing {
		t.Errorf("expected first status to be %v, got %v", domain.StatusProcessing, ds.statusUpdates[0].status)
	}
	lastUpdate := ds.statusUpdates[len(ds.statusUpdates)-1]
	if lastUpdate.status != domain.StatusFailed {
		t.Errorf("expected final status to be %v, got %v", domain.StatusFailed, lastUpdate.status)
	}

	if len(ds.retries) != 1 {
		t.Errorf("expected IncrementRetry to be called exactly 1 time, got %d", len(ds.retries))
	} else if ds.retries[0] != "doc-1" {
		t.Errorf("expected retry for doc-1, got %s", ds.retries[0])
	}

	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.enqueued) != 0 {
		t.Errorf("expected 0 jobs re-enqueued, got %d", len(q.enqueued))
	}
}

func TestWorkerPool_RetryJob(t *testing.T) {
	q := &mockQueue{
		jobs: []domain.Job{
			{
				DocumentID: "doc-retry",
				FileName:   "retry.pdf",
				MinioKey:   "minio/retry.pdf",
				RetryCount: 0,
			},
		},
	}

	// Simulated error so it retries
	fs := &mockFileStore{
		downloadErr: errors.New("temporary error"),
	}
	ds := &mockDocStore{}
	llmClient := &mockLLM{}

	cfg := PoolConfig{
		Workers:    1,
		JobTimeout: 5 * time.Second,
		MaxRetries: 1, // Will retry once
	}

	pool := NewPool(cfg, q, fs, ds, llmClient, ws.NewHub())

	ctx, cancel := context.WithCancel(context.Background())
	pool.Start(ctx)

	// Wait enough time to cover the sleep for Retry 1 (which is 1<<(0+1) = 2 seconds) + a small margin.
	time.Sleep(2500 * time.Millisecond)

	cancel()
	pool.Shutdown()

	ds.mu.Lock()
	defer ds.mu.Unlock()
	q.mu.Lock()
	defer q.mu.Unlock()

	// Since there was a retry remaining, it shouldn't be marked as Failed, it should be re-enqueued.
	hasFailedStatus := false
	for _, st := range ds.statusUpdates {
		if st.status == domain.StatusFailed {
			hasFailedStatus = true
		}
	}

	if hasFailedStatus {
		t.Errorf("job should not have been marked as permanently failed: %+v", ds.statusUpdates)
	}

	if len(q.enqueued) != 1 {
		t.Fatalf("expected 1 job to be re-enqueued, got %d", len(q.enqueued))
	}

	renqueuedJob := q.enqueued[0]
	if renqueuedJob.DocumentID != "doc-retry" {
		t.Errorf("unexpected re-enqueued job doc ID: %s", renqueuedJob.DocumentID)
	}
	if renqueuedJob.RetryCount != 1 {
		t.Errorf("expected RetryCount=1, got %d", renqueuedJob.RetryCount)
	}
}
