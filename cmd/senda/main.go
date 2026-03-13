package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/whoAngeel/senda/internal/config"
	"github.com/whoAngeel/senda/internal/handler"
	"github.com/whoAngeel/senda/internal/platform"
	"github.com/whoAngeel/senda/internal/queue"
	"github.com/whoAngeel/senda/internal/server"
	"github.com/whoAngeel/senda/internal/service"
	"github.com/whoAngeel/senda/internal/storage"
)

func main() {

	// cancelacion por senal
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, _ := config.Load()
	logger := platform.InitLogger(cfg.Env)

	// --infraestructura --
	// MINIO
	minioStore, err := storage.NewMinioStore(
		cfg.MinioEndpoint,
		cfg.MinioAccessKey,
		cfg.MinioSecretKey,
		cfg.MinioBucket,
		cfg.MinioUseSSL,
	)
	if err != nil {
		logger.Fatal().Err(err).Msg("failed to initialize minio store")
	}

	logger.Info().Str("endpoint", cfg.MinioEndpoint).Str("bucket", cfg.MinioBucket).Msg("minio store initialized")

	// MONGO
	mongoStore, err := storage.NewMongoStore(ctx, cfg.MongoURI, cfg.MongoDatabase, "documents")
	if err != nil {
		logger.Fatal().Err(err).Msg("failed to connect to mongodb")
	}
	logger.Info().Str("db", cfg.MongoDatabase).Msg("mongodb connected")

	redisQueue, err := queue.NewRedisQueue(cfg.RedisURL)
	if err != nil {
		logger.Fatal().Err(err).Msg("failed to connect to redis")
	}
	defer redisQueue.Close()
	logger.Info().Msg("redis queue initialized")

	// SERVICES
	hasher := service.NewHasher()
	docService := service.NewDocumentService(hasher, minioStore, &logger, mongoStore, redisQueue)

	// HANDLERS
	docHandler := handler.NewDocumentHandler(docService, &logger, cfg.MaxUploadSize)

	// HTTP SERVER
	router := server.NewRouter(docHandler, logger)
	srv := server.New(cfg.Host, cfg.Port, router, &logger)

	// server en goroutine
	serverErr := make(chan error, 1)
	go func() {
		if err := srv.Start(); !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
	}()

	select {
	case err := <-serverErr:
		logger.Fatal().Err(err).Msg("server error")
	case <-ctx.Done():
		logger.Info().Msg("shutdown signal received")
	}

	// Graceful shutdown
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error().Err(err).Msg("failed to shutdown server")
	}

	logger.Info().Msg("Bye!")

}
