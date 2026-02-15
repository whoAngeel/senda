package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/whoAngeel/senda/internal/config"
	"github.com/whoAngeel/senda/internal/platform"
)

func main() {
	// cancelacion por senal
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load()
	if err != nil {
		panic("Error loading config: " + err.Error())
	}

	logger := platform.InitLogger(cfg.Env)

	logger.Info().
		Str("host", cfg.Host).
		Str("port", cfg.Port).
		Int("workers", cfg.Workers).
		Str("ollama_url", cfg.OllamaURL).
		Str("ollama_model", cfg.OllamaModel).
		Str("minio_endpoint", cfg.MinioEndpoint).
		Str("minio_bucket", cfg.MinioBucket).
		Str("mongo_uri", cfg.MongoURI).
		Str("mongo_db", cfg.MongoDatabase).
		Msg("Senda starting")

	// TODO : iniciar servicios

	logger.Info().Msg("Senda ready")
	<-ctx.Done()
	logger.Info().Msg("Shutting down gracefully...")

	// TODO: Cleanup
	logger.Info().Msg("Bye!")

}
