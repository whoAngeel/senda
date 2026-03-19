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
	"github.com/whoAngeel/senda/internal/llm"
	"github.com/whoAngeel/senda/internal/platform"
	"github.com/whoAngeel/senda/internal/queue"
	"github.com/whoAngeel/senda/internal/server"
	"github.com/whoAngeel/senda/internal/service"
	"github.com/whoAngeel/senda/internal/storage"
	"github.com/whoAngeel/senda/internal/worker"
	"github.com/whoAngeel/senda/internal/ws"
)

func main() {
	// ctx se cancela al recibir SIGINT o SIGTERM.
	// Todos los componentes reciben este ctx como raíz → shutdown coordinado.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, _ := config.Load()
	logger := platform.InitLogger(cfg.Env)

	// --- Infraestructura ---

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
	// --- WebSocket ---
	hub := ws.NewHub()
	go hub.Run(ctx)
	logger.Info().Msg("websocket hub initialized")

	// --- Worker Pool ---
	// El cliente Ollama vive aquí: solo el pool lo necesita.
	// DocumentService no lo usa más (solo encola, no procesa).
	openRouterClient := llm.NewOpenRouterClient(llm.OpenRouterConfig{
		BaseURL:     cfg.OpenRouterURL,
		APIKey:      cfg.OpenRouterAPIKey,
		Model:       cfg.OpenRouterModel,
		Temperature: cfg.OpenRouterTemperature,
		Timeout:     cfg.OpenRouterTimeout,
	})

	pool := worker.NewPool(
		worker.PoolConfig{
			Workers:    cfg.Workers,
			JobTimeout: cfg.JobTimeout,
			MaxRetries: cfg.MaxRetries,
		},
		redisQueue,
		minioStore,
		mongoStore,
		openRouterClient,
		hub,
	)

	// Los workers empiezan ANTES que el HTTP server.
	// Garantía: cuando el primer request llegue, ya hay workers escuchando Redis.
	pool.Start(ctx)

	// --- Servicios y Handlers ---

	hasher := service.NewHasher()
	docService := service.NewDocumentService(hasher, minioStore, &logger, mongoStore, redisQueue)
	docHandler := handler.NewDocumentHandler(docService, &logger, cfg.MaxUploadSize)

	// --- HTTP Server ---
	wsHandler := handler.NewWebSocketHandler(hub, &logger, mongoStore)
	router := server.NewRouter(docHandler, wsHandler, logger)
	srv := server.New(cfg.Host, cfg.Port, router, &logger)

	serverErr := make(chan error, 1)
	go func() {
		if err := srv.Start(); !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
	}()

	logger.Info().Str("addr", cfg.Host+":"+cfg.Port).Msg("server started")

	// Esperar señal de shutdown o error del servidor
	select {
	case err := <-serverErr:
		logger.Fatal().Err(err).Msg("server error")
	case <-ctx.Done():
		logger.Info().Msg("shutdown signal received")
	}

	// --- Graceful Shutdown ---
	// Orden importante:
	// 1. Dejar de aceptar requests HTTP nuevos
	// 2. Esperar que los workers terminen su job actual
	// 3. Cerrar conexiones

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error().Err(err).Msg("failed to shutdown http server")
	}

	// pool.Shutdown() bloquea hasta que todos los workers terminan
	// el job que están procesando actualmente. Ningún job queda a medias.
	pool.Shutdown()

	logger.Info().Msg("bye!")
}
