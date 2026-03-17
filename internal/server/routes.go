package server

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"
	"github.com/whoAngeel/senda/internal/handler"
)

func NewRouter(docHandler *handler.DocumentHandler, wsHandler *handler.WebSocketHandler, logger zerolog.Logger) http.Handler {
	gin.SetMode(gin.ReleaseMode)

	r := gin.New()

	r.Use(gin.Recovery()) // middleware para recuperar panics

	r.Use(requestLogger(logger)) // middleware para logging

	r.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	r.GET("/ws", wsHandler.ServeWS)

	v1 := r.Group("/api/v1")
	{
		docs := v1.Group("/documents")
		{
			docs.POST("", docHandler.Upload)
			docs.GET("/:id", docHandler.GetByID)
		}
	}
	return r

}

func requestLogger(logger zerolog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.IsWebsocket() {
			c.Next()
			return
		}

		start := time.Now()
		path := c.Request.URL.Path

		c.Next()

		logger.Info().
			Str("method", c.Request.Method).
			Str("path", path).
			Int("status", c.Writer.Status()).
			Str("ip", c.ClientIP()).
			Dur("latency", time.Since(start)).
			Msg("request")
	}
}
