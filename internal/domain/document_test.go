package domain

import (
	"testing"
	"time"
)

func TestDocument_CanRetry(t *testing.T) {
	tests := []struct {
		name       string
		doc        *Document
		maxRetries int
		want       bool
	}{
		{
			name: "failed document with retries remaining",
			doc: &Document{
				Status:     StatusFailed,
				RetryCount: 1,
			},
			maxRetries: 3,
			want:       true,
		},
		{
			name: "failed document at max retries",
			doc: &Document{
				Status:     StatusFailed,
				RetryCount: 3,
			},
			maxRetries: 3,
			want:       false,
		},
		{
			name: "completed document cannot retry",
			doc: &Document{
				Status:     StatusCompleted,
				RetryCount: 0,
			},
			maxRetries: 3,
			want:       false,
		},
		{
			name: "pending document cannot retry",
			doc: &Document{
				Status:     StatusPending,
				RetryCount: 0,
			},
			maxRetries: 3,
			want:       false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.doc.CanRetry(tt.maxRetries)
			if got != tt.want {
				t.Errorf("CanRetry() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestDocument_MarkCompleted(t *testing.T) {
	doc := &Document{
		ID:     "test-id",
		Status: StatusProcessing,
	}

	result := &LLMResult{
		Model:      "llama3.1:8b",
		Output:     "output",
		TokensUsed: 100,
		DurationMs: 1000,
	}

	doc.MarkCompleted(result)

	if doc.Status != StatusCompleted {
		t.Errorf("MarkCompleted() status = %v, want %v", doc.Status, StatusCompleted)
	}

	if doc.LLMResult == nil {
		t.Fatal("LLMResult should not be nil")
	}
	if doc.LLMResult.Model != result.Model {
		t.Errorf("LLMResult.Model = %v, want %v", doc.LLMResult.Model, result.Model)
	}

	if doc.ProcessedAt == nil {
		t.Error("ProcessedAt should not be nil")
	}

	if doc.UpdatedAt.IsZero() {
		t.Error("updatedAt should be set")
	}

}

func TestDocument_MarkFailed(t *testing.T) {
	doc := &Document{
		ID:         "test-id",
		Status:     StatusProcessing,
		RetryCount: 0,
	}

	errorMsg := "connection timeout"
	doc.MarkFailed(errorMsg)

	// Verificar estado
	if doc.Status != StatusFailed {
		t.Errorf("Status = %v, want %v", doc.Status, StatusFailed)
	}

	// Verificar mensaje de error
	if doc.ErrorMessage != errorMsg {
		t.Errorf("ErrorMessage = %v, want %v", doc.ErrorMessage, errorMsg)
	}

	// Verificar retry count incrementado
	if doc.RetryCount != 1 {
		t.Errorf("RetryCount = %v, want 1", doc.RetryCount)
	}

	// Segunda falla
	doc.MarkFailed("second error")
	if doc.RetryCount != 2 {
		t.Errorf("RetryCount = %v, want 2", doc.RetryCount)
	}
}

func TestDocument_MarkProcessing(t *testing.T) {
	doc := &Document{
		ID:     "test-id",
		Status: StatusPending,
	}

	beforeUpdate := time.Now()
	doc.MarkProcessing()
	afterUpdate := time.Now()

	// Verificar estado
	if doc.Status != StatusProcessing {
		t.Errorf("Status = %v, want %v", doc.Status, StatusProcessing)
	}

	// Verificar UpdatedAt está en el rango esperado
	if doc.UpdatedAt.Before(beforeUpdate) || doc.UpdatedAt.After(afterUpdate) {
		t.Errorf("UpdatedAt = %v, should be between %v and %v",
			doc.UpdatedAt, beforeUpdate, afterUpdate)
	}
}
