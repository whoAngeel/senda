package domain

import "time"

type Status string

const (
	StatusPending    Status = "pending"
	StatusProcessing Status = "processing"
	StatusCompleted  Status = "completed"
	StatusFailed     Status = "failed"
)

// Document principal entity
type Document struct {
	ID           string
	Hash         string
	Filename     string
	FileSize     int64
	MimeType     string
	MinioKey     string
	Status       Status
	RetryCount   int
	ErrorMessage string
	LLMResult    *LLMResult
	CreatedAt    time.Time
	UpdatedAt    time.Time
	ProcessedAt  *time.Time // nullable
}

type LLMResult struct {
	Model      string
	PromptHash string
	Output     string
	TokensUsed int
	DurationMs int64
}

// determina si un documento fallido puede reintentarse procesamiento
func (d *Document) CanRetry(maxRetries int) bool {
	return d.Status == StatusFailed && d.RetryCount < maxRetries
}

// actualiza el documento a processing
func (d *Document) MarkProcessing() {
	d.Status = StatusProcessing
	d.ErrorMessage = ""
	d.LLMResult = nil
	d.ProcessedAt = nil
	d.UpdatedAt = time.Now()
}

// actualiza el documento a completed
func (d *Document) MarkCompleted(result *LLMResult) {
	d.Status = StatusCompleted
	d.LLMResult = result
	now := time.Now()
	d.UpdatedAt = now
	d.ProcessedAt = &now
}

// actualiza el documento a failed
func (d *Document) MarkFailed(errorMessage string) {
	d.Status = StatusFailed
	d.ErrorMessage = errorMessage
	d.RetryCount++
	d.UpdatedAt = time.Now()
}
