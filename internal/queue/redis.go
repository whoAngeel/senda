package queue

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/whoAngeel/senda/internal/domain"
)

const (
	// lista de redis donde viven los jobs pendientes
	jobsKey = "senda:jobs:pending"

	// En cuanto tiempo espera BRPOP antes de retornar nil
	dequeueTimeout = 5 * time.Second

	// lock TTL
	lockTTL = 30 * time.Second
)

// Job queue define las operaciones de la cola
type JobQueue interface {
	Enqueue(ctx context.Context, job domain.Job) error
	Dequeue(ctx context.Context) (*domain.Job, error)
	Close() error
	AcquireLock(ctx context.Context, hash string) (bool, error)
	ReleaseLock(ctx context.Context, hash string) error
}
type RedisQueue struct {
	client *redis.Client
}

// crea cliente de redis y verifica la conexion
func NewRedisQueue(redisURL string) (*RedisQueue, error) {
	opts, err := redis.ParseURL(redisURL)
	if err != nil {
		return nil, fmt.Errorf("parse redis url: %w", err)
	}

	client := redis.NewClient(opts)

	// ping de verificacion
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := client.Ping(ctx).Err(); err != nil {
		return nil, fmt.Errorf("redis ping: %w", err)
	}
	return &RedisQueue{client: client}, nil
}

// Serializa el job a JSON y lo agrega al INICIO de la lista (LPUSH)
func (q *RedisQueue) Enqueue(ctx context.Context, job domain.Job) error {
	data, err := json.Marshal(job)
	if err != nil {
		return fmt.Errorf("json marshal %s: %w", job.DocumentID, err)
	}

	if err := q.client.LPush(ctx, jobsKey, data).Err(); err != nil {
		return fmt.Errorf("lpush job %s: %w", job.DocumentID, err)
	}

	return nil
}

// bloquea hasta que hay un job disponible o expira el timeout
func (q *RedisQueue) Dequeue(ctx context.Context) (*domain.Job, error) {
	// BRPOP retorna [key, value] o nil si hay timeout
	result, err := q.client.BRPop(ctx, dequeueTimeout, jobsKey).Result()
	if err != nil {
		// redis.Nil significa timeout
		if err == redis.Nil {
			return nil, nil
		}
		return nil, fmt.Errorf("brpop: %w", err)
	}

	// result[0] = key, result[1] = value
	var job domain.Job
	if err := json.Unmarshal([]byte(result[1]), &job); err != nil {
		return nil, fmt.Errorf("json unmarshal: %w", err)
	}
	return &job, nil
}

func (q *RedisQueue) Close() error {
	return q.client.Close()
}

// Intenta adquirir un lock para el hash dado
// retorna true si lo adquirio, false si ya existe
func (q *RedisQueue) AcquireLock(ctx context.Context, hash string) (bool, error) {
	key := "senda:lock:" + hash
	_, err := q.client.SetArgs(ctx, key, "1", redis.SetArgs{
		Mode: "NX",
		TTL:  lockTTL,
	}).Result()
	if err != nil {
		if err == redis.Nil {
			return false, nil // lock not acquired
		}
		return false, fmt.Errorf("acquire lock %s: %w", hash, err)
	}
	return true, nil
}

// libera el lock de un hash
func (q *RedisQueue) ReleaseLock(ctx context.Context, hash string) error {
	key := "senda:lock:" + hash
	if err := q.client.Del(ctx, key).Err(); err != nil {
		return fmt.Errorf("release lock %s: %w", key, err)
	}
	return nil
}
