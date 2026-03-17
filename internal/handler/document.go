package handler

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"
	"github.com/whoAngeel/senda/internal/domain"
	"github.com/whoAngeel/senda/internal/service"
)

type DocumentHandler struct {
	docService *service.DocumentService
	logger     *zerolog.Logger
	maxBytes   int64
}

func NewDocumentHandler(docService *service.DocumentService, logger *zerolog.Logger, maxBytes int64) *DocumentHandler {
	loggerHandler := logger.With().Str("handler", "document").Logger()
	return &DocumentHandler{
		docService: docService,
		logger:     &loggerHandler,
		maxBytes:   maxBytes,
	}
}

// Upload maneja POST /api/v1/documents
func (h *DocumentHandler) Upload(c *gin.Context) {
	// limitar tamano del request antes de leer nada
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, h.maxBytes)

	// parse multipart
	file, Header, err := c.Request.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "field 'file' is required (multipart/form-data)",
		})
		return
	}

	// valid MIMEtype
	contentType := Header.Header.Get("Content-Type")
	if contentType != "application/pdf" && contentType != "application/octet-stream" {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "only PDF files are allowed",
		})
		return
	}

	// hash + dedup + persist
	result, err := h.docService.ProcessUpload(c.Request.Context(), Header.Filename, file)
	if err != nil {
		h.logger.Error().Err(err).Str("filename", Header.Filename).Msg("failed to process upload")
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "could not process upload",
		})
		return
	}

	if result.Cached {
		// ya esta compleado -> 200
		if result.Status == domain.StatusCompleted {
			resp := gin.H{
				"id":     result.DocumentId,
				"hash":   result.Hash,
				"status": result.Status,
			}
			if result.LLMResult != nil {
				resp["llm_result"] = gin.H{
					"model":       result.LLMResult.Model,
					"output":      result.LLMResult.Output,
					"tokens_used": result.LLMResult.TokensUsed,
					"duration_ms": result.LLMResult.DurationMs,
				}
			}
			c.JSON(http.StatusOK, resp)
			return
		}

		// en otro estado -> 202
		c.JSON(http.StatusAccepted, gin.H{
			"id":      result.DocumentId,
			"hash":    result.Hash,
			"status":  result.Status,
			"message": "document already queued or processing",
		})
		return
	}

	// documento nuevo -> 202 accepted
	c.JSON(http.StatusAccepted, gin.H{
		"id":       result.DocumentId,
		"hash":     result.Hash,
		"filename": Header.Filename,
		"status":   result.Status,
		"message":  "document queued for processing",
	})
}

// GetByID /api/v1/documents/:id
func (h *DocumentHandler) GetByID(c *gin.Context) {
	id := c.Param("id")
	if id == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "id is required",
		})
		return
	}

	doc, err := h.docService.GetByID(c.Request.Context(), id)
	if err != nil {
		if errors.Is(err, domain.ErrDocumentNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "document not found"})
			return
		}
		h.logger.Error().Err(err).Str("id", id).Msg("failed to get document")
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return
	}
	resp := gin.H{
		"id":         doc.ID,
		"hash":       doc.Hash,
		"filename":   doc.Filename,
		"file_size":  doc.FileSize,
		"status":     doc.Status,
		"created_at": doc.CreatedAt,
		"updated_at": doc.UpdatedAt,
	}

	if doc.Status == domain.StatusCompleted && doc.LLMResult != nil {
		resp["llm_result"] = gin.H{
			"output":      doc.LLMResult.Output,
			"tokens_used": doc.LLMResult.TokensUsed,
			"duration_ms": doc.LLMResult.DurationMs,
		}
		resp["processed_at"] = doc.ProcessedAt
	}

	if doc.Status == domain.StatusFailed {
		resp["error_message"] = doc.ErrorMessage
		resp["failed_at"] = doc.UpdatedAt
	}

	c.JSON(http.StatusOK, resp)
}

// --- Response builders ---
// Estas funciones traducen el dominio a JSON.
// Separarlas del handler mantiene el código limpio.

func toUploadResponse(result *service.UploadResult) gin.H {
	return gin.H{
		"id":     result.DocumentId,
		"hash":   result.Hash,
		"status": string(result.Status),
	}
}
func toDetailResponse(doc *domain.Document) gin.H {
	resp := gin.H{
		"id":         doc.ID,
		"hash":       doc.Hash,
		"filename":   doc.Filename,
		"file_size":  doc.FileSize,
		"status":     string(doc.Status),
		"created_at": doc.CreatedAt,
		"updated_at": doc.UpdatedAt,
	}

	if doc.ProcessedAt != nil {
		resp["processed_at"] = doc.ProcessedAt
	}

	if doc.LLMResult != nil {
		resp["llm_result"] = gin.H{
			"model":       doc.LLMResult.Model,
			"output":      doc.LLMResult.Output,
			"tokens_used": doc.LLMResult.TokensUsed,
			"duration_ms": doc.LLMResult.DurationMs,
		}
	}

	return resp
}
