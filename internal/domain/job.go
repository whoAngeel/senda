package domain

import "time"

// Job representa la unidad de trabajo en la cola de redis
type Job struct {
	DocumentID string    `json:"document_id"`
	Hash       string    `json:"hash"`
	MinioKey   string    `json:"minio_key"`
	FileName   string    `json:"file_name"`
	EnqueuedAt time.Time `json:"enqueued_at"`
	RetryCount int       `json:"retry_count"`
}
