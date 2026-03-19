package config

import (
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/joho/godotenv"
)

type Config struct {
	// Server
	Host string
	Port string

	// worker pool
	Workers    int
	JobTimeout time.Duration
	MaxRetries int

	// openrouter
	OpenRouterURL         string
	OpenRouterAPIKey      string
	OpenRouterModel       string
	OpenRouterTimeout     time.Duration
	OpenRouterTemperature float64
	// Redis
	RedisURL string

	// MinIO
	MinioEndpoint  string
	MinioAccessKey string
	MinioSecretKey string
	MinioBucket    string
	MinioUseSSL    bool

	// MongoDB
	MongoURI        string
	MongoDatabase   string
	MongoCollection string

	MaxUploadSize int64

	Env string
}

// load cargar la configuracion desde variables de entorno
func Load() (*Config, error) {
	_ = godotenv.Load() // carga .env si existe, ignora error si no

	cfg :=
		&Config{
			Host:              getEnv("SENDA_HOST", "0.0.0.0"),
			Port:              getEnv("SENDA_PORT", "5050"),
			Workers:           getEnvAsInt("SENDA_WORKERS", 3),
			JobTimeout:        getEnvAsDuration("SENDA_JOB_TIMEOUT", "5m"),
			MaxRetries:        getEnvAsInt("SENDA_MAX_RETRIES", 3),
			OpenRouterURL:         getEnv("OPENROUTER_URL", "https://openrouter.ai/api/v1/chat/completions"),
			OpenRouterAPIKey:      getEnv("OPENROUTER_API_KEY", ""),
			OpenRouterModel:       getEnv("OPENROUTER_MODEL", "openai/gpt-3.5-turbo"),
			OpenRouterTimeout:     getEnvAsDuration("OPENROUTER_TIMEOUT", "5m"),
			OpenRouterTemperature: getFloat64("OPENROUTER_TEMPERATURE", 0.7),
			RedisURL:          getEnv("REDIS_URL", "redis://localhost:6379/0"),
			MinioEndpoint:     getEnv("MINIO_ENDPOINT", "localhost:9000"),
			MinioAccessKey:    getEnv("MINIO_ACCESS_KEY", "minioadmin"),
			MinioSecretKey:    getEnv("MINIO_SECRET_KEY", "minioadmin"),
			MinioBucket:       getEnv("MINIO_BUCKET", "senda-bucket"),
			MinioUseSSL:       getEnvAsBool("MINIO_USE_SSL", false),
			MongoURI:          getEnv("MONGO_URI", "mongodb://localhost:27017"),
			MongoDatabase:     getEnv("MONGO_DATABASE", "senda"),
			MongoCollection:   getEnv("MONGO_COLLECTION", "documents"),
			MaxUploadSize:     getEnvAsInt64("SENDA_MAX_UPLOAD_SIZE", 52428800), // 50 MB
			Env:               getEnv("ENV", "development"),
		}
	if cfg.OpenRouterAPIKey == "" {
		return nil, fmt.Errorf("OPENROUTER_API_KEY is required")
	}

	if cfg.MongoURI == "" {
		return nil, fmt.Errorf("MONGO_URI is required")
	}
	return cfg, nil

}

// Helpers para parsear env vars
func getEnv(key, defaultVal string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return defaultVal
}

func getEnvAsInt(key string, defaultVal int) int {
	valStr := os.Getenv(key)
	if val, err := strconv.Atoi(valStr); err == nil {
		return val
	}
	return defaultVal
}

func getEnvAsInt64(key string, defaultVal int64) int64 {
	valStr := os.Getenv(key)
	if val, err := strconv.ParseInt(valStr, 10, 64); err == nil {
		return val
	}
	return defaultVal
}

func getEnvAsBool(key string, defaultVal bool) bool {
	valStr := os.Getenv(key)
	if val, err := strconv.ParseBool(valStr); err == nil {
		return val
	}
	return defaultVal
}

func getEnvAsDuration(key string, defaultVal string) time.Duration {
	valStr := getEnv(key, defaultVal)
	if duration, err := time.ParseDuration(valStr); err == nil {
		return duration
	}
	// Si falla el parse, retorna el default parseado
	duration, _ := time.ParseDuration(defaultVal)
	return duration
}
func getFloat64(key string, fallback float64) float64 {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return fallback
	}
	return f
}
