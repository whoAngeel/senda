# Senda — Product Requirements Document

> **Version:** 1.0.0
> **Fecha:** 2026-02-14
> **Estado:** Draft
> **Autor:** Architecture Team

---

## 1. Visión General

**Senda** es un orquestador escrito en Go que procesa documentos PDF localmente usando LLMs a través de Ollama. Su diseño prioriza la eficiencia computacional: cada documento se identifica mediante un hash SHA-256 de su contenido, garantizando que un PDF ya procesado nunca consuma GPU nuevamente.

### 1.1 Restricciones de Hardware

| Rol | Máquina | Detalle |
|-----|---------|---------|
| Inference Server | PC + RTX 4070 | Ollama con CUDA, 12 GB VRAM |
| Dev Environment | MacBook Air M4 | Compilación cruzada, tests |

### 1.2 Principio de Diseño

```
Un mismo PDF → Un mismo hash → Un único procesamiento → Resultado cacheado para siempre.
```

---

## 2. System Architecture

### 2.1 Diagrama de Componentes

```
┌──────────────────────────────────────────────────────────────────────┐
│                          SENDA ORCHESTRATOR                         │
│                                                                      │
│  ┌─────────┐    ┌──────────┐    ┌───────┐    ┌───────────────────┐  │
│  │   API    │───▶│  Hash    │───▶│ Dedup │───▶│   Redis Queue     │  │
│  │ Gateway  │    │ Service  │    │ Check │    │   (pending jobs)  │  │
│  │ (HTTP)   │    │ (SHA256) │    │  (DB) │    └────────┬──────────┘  │
│  └────┬─────┘    └──────────┘    └───┬───┘             │             │
│       │                              │                 ▼             │
│       │                              │         ┌───────────────┐     │
│       │                         Already        │  Worker Pool  │     │
│       │                         exists?        │  (Goroutines) │     │
│       │                              │         └───────┬───────┘     │
│       │                              ▼                 │             │
│       │                        Return cached           ▼             │
│       │                         result            ┌─────────┐       │
│       │                                           │ Ollama   │       │
│       │                                           │ API Call │       │
│  ┌────▼──────────────────┐                        └────┬─────┘       │
│  │  WebSocket Hub        │◀────── status updates ──────┘             │
│  │  (real-time notify)   │                                           │
│  └───────────────────────┘                                           │
│                                                                      │
│  ┌──────────┐    ┌──────────┐                                       │
│  │  MinIO   │    │  MongoDB  │                                       │
│  │ (files)  │    │  (metadata│                                       │
│  └──────────┘    │  + results│                                       │
│                  └──────────┘                                        │
└──────────────────────────────────────────────────────────────────────┘
```

### 2.2 Flujo Principal (Happy Path)

```
1. Cliente envía PDF ──▶ POST /api/v1/documents (multipart/form-data)

2. API Gateway:
   ├── Valida tipo MIME (application/pdf)
   ├── Valida tamaño (configurable, default 50 MB max)
   └── Pasa el io.Reader al Hash Service

3. Hash Service:
   ├── Lee el stream del PDF
   ├── Calcula SHA-256 mientras lee (io.TeeReader)
   ├── Sube el archivo a MinIO con key = {hash}.pdf
   └── Retorna hash string

4. Dedup Check:
   ├── Busca documento por hash en DB
   ├── SI existe Y status == "completed":
   │   └── Retorna resultado cacheado (HTTP 200, campo llm_result)
   ├── SI existe Y status == "processing":
   │   └── Retorna HTTP 202 con job_id para tracking via WebSocket
   └── SI no existe:
       ├── Crea registro en DB con status = "pending"
       └── Continúa al paso 5

5. Redis Enqueue:
   ├── Publica job en cola "senda:jobs:pending"
   ├── Payload: { document_id, hash, minio_key, created_at }
   └── Retorna HTTP 202 Accepted con job_id

6. Worker Pool:
   ├── Worker disponible toma job de la cola (BRPOP)
   ├── Actualiza status en DB → "processing"
   ├── Descarga PDF de MinIO
   ├── Extrae texto del PDF (go library)
   ├── Envía texto a Ollama API (POST /api/generate)
   ├── Recibe respuesta streamed de Ollama
   ├── Guarda resultado en DB, status → "completed"
   └── Notifica via WebSocket Hub

7. WebSocket Hub:
   └── Broadcast a clientes suscritos al document_id
       Payload: { document_id, status: "completed", result_preview }
```

### 2.3 Flujo de Error

```
Worker detecta error:
├── Actualiza status en DB → "failed" con error_message
├── Incrementa retry_count
├── SI retry_count < max_retries (default 3):
│   ├── Re-encola en Redis con backoff exponencial
│   └── Notifica WebSocket: status = "retrying"
└── SI retry_count >= max_retries:
    └── Notifica WebSocket: status = "failed"
```

---

## 3. Go Specific Patterns

### 3.1 Project Layout

```
senda/
├── cmd/
│   └── senda/
│       └── main.go                 # Entrypoint
├── internal/
│   ├── config/
│   │   └── config.go               # Env vars, defaults
│   ├── server/
│   │   ├── server.go               # HTTP server setup
│   │   ├── routes.go               # Route registration
│   │   └── middleware.go            # Logging, CORS, rate limit
│   ├── handler/
│   │   ├── document.go             # Upload, status, result handlers
│   │   └── websocket.go            # WS upgrade + hub
│   ├── domain/
│   │   └── document.go             # Document entity + value objects
│   ├── service/
│   │   ├── hasher.go               # SHA-256 hashing
│   │   ├── document.go             # Business logic orchestration
│   │   └── processor.go            # LLM processing coordination
│   ├── worker/
│   │   ├── pool.go                 # Worker pool manager
│   │   └── job.go                  # Job definition + execution
│   ├── queue/
│   │   └── redis.go                # Redis queue implementation
│   ├── storage/
│   │   ├── storage.go              # Interface definitions
│   │   ├── minio.go                # MinIO implementation
│   │   └── mongo.go                # MongoDB implementation
│   ├── llm/
│   │   ├── client.go               # Ollama client interface + impl
│   │   └── prompt.go               # Prompt templates
│   └── ws/
│       ├── hub.go                  # WebSocket connection hub
│       └── client.go               # Individual WS connection
├── pkg/
│   └── pdfutil/
│       └── extract.go              # PDF text extraction
├── docs/
│   └── PRD.md
├── go.mod
├── go.sum
├── Makefile
└── .env.example
```

### 3.2 Interfaces de Almacenamiento

```go
// internal/storage/storage.go

// FileStore abstrae operaciones sobre archivos binarios (MinIO, filesystem, S3).
type FileStore interface {
    Upload(ctx context.Context, key string, reader io.Reader, size int64) error
    Download(ctx context.Context, key string) (io.ReadCloser, error)
    Delete(ctx context.Context, key string) error
    Exists(ctx context.Context, key string) (bool, error)
}

// DocumentStore abstrae operaciones CRUD sobre metadatos de documentos (MongoDB, etc).
type DocumentStore interface {
    Create(ctx context.Context, doc *domain.Document) error
    GetByID(ctx context.Context, id string) (*domain.Document, error)
    GetByHash(ctx context.Context, hash string) (*domain.Document, error)
    UpdateStatus(ctx context.Context, id string, status domain.Status, result *domain.LLMResult) error
    IncrementRetry(ctx context.Context, id string) error
}
```

**Justificación:** Las interfaces permiten:
- Swap de MongoDB por otra DB sin tocar lógica de negocio.
- Mock completo en tests unitarios.
- Implementación de filesystem local para desarrollo sin MinIO.

### 3.3 Worker Pool Pattern

```go
// internal/worker/pool.go

type Pool struct {
    workers    int
    queue      queue.JobQueue
    fileStore  storage.FileStore
    docStore   storage.DocumentStore
    llmClient  llm.Client
    wsHub      *ws.Hub
    wg         sync.WaitGroup
}

func NewPool(cfg PoolConfig) *Pool { ... }

// Start lanza N goroutines que consumen de la cola.
// Cada worker respeta el context para graceful shutdown.
func (p *Pool) Start(ctx context.Context) {
    for i := 0; i < p.workers; i++ {
        p.wg.Add(1)
        go p.runWorker(ctx, i)
    }
}

func (p *Pool) runWorker(ctx context.Context, id int) {
    defer p.wg.Done()
    for {
        select {
        case <-ctx.Done():
            return
        default:
            job, err := p.queue.Dequeue(ctx) // BRPOP con timeout
            if err != nil {
                continue
            }
            p.processJob(ctx, job)
        }
    }
}

// Shutdown espera a que todos los workers terminen su job actual.
func (p *Pool) Shutdown() {
    p.wg.Wait()
}
```

### 3.4 Context para Timeouts y Cancelaciones

```go
// Timeout por request HTTP (upload)
func (h *DocumentHandler) Upload(c *gin.Context) {
    ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
    defer cancel()
    // ... hash, dedup, enqueue usan este ctx
}

// Timeout por job de procesamiento LLM (más largo)
func (p *Pool) processJob(parentCtx context.Context, job Job) {
    ctx, cancel := context.WithTimeout(parentCtx, 5*time.Minute)
    defer cancel()

    // Si el context del pool se cancela (shutdown),
    // este ctx hijo también se cancela automáticamente.
    result, err := p.llmClient.Generate(ctx, prompt)
    // ...
}

// Graceful shutdown del servidor completo
func main() {
    ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
    defer stop()

    // ctx se cancela con SIGINT/SIGTERM
    // → cancela todos los contexts hijos
    // → workers terminan su job actual y salen
    // → server drains connections
}
```

### 3.5 Dependencias Go Seleccionadas

| Propósito | Librería | Justificación |
|-----------|----------|---------------|
| HTTP Router | `github.com/gin-gonic/gin` | Router performante, middleware ecosystem, binding/validation integrado |
| WebSocket | `github.com/coder/websocket` | Mantenida, API limpia, soporte context nativo |
| Redis | `github.com/redis/go-redis/v9` | Cliente oficial, soporte context, streams |
| MinIO | `github.com/minio/minio-go/v7` | SDK oficial |
| MongoDB | `go.mongodb.org/mongo-driver/v2` | Driver oficial, soporte context nativo, bson tags |
| PDF extract | `github.com/dslipak/pdf` o `pdfcpu` | Pure Go, sin CGO |
| Logging | `github.com/rs/zerolog` | Structured logging de alto rendimiento, zero-allocation |
| Config | `github.com/caarlos0/env/v11` | Parse de env vars a structs |

---

## 4. Error Strategy (Error Wrapping)

En Go, los errores son valores y la trazabilidad es responsabilidad del desarrollador. Cada capa que propaga un error **debe agregar contexto** usando `fmt.Errorf` con el verbo `%w`.

### 4.1 Convención de Wrapping

```go
// CORRECTO — cada capa agrega contexto, el error original se preserva
func (s *DocumentService) ProcessUpload(ctx context.Context, file io.Reader, filename string) (*domain.Document, error) {
    hash, size, err := s.hasher.HashAndUpload(ctx, file, s.fileStore)
    if err != nil {
        return nil, fmt.Errorf("process upload %q: %w", filename, err)
    }
    // ...
}

func (h *Hasher) HashAndUpload(ctx context.Context, r io.Reader, store storage.FileStore) (string, int64, error) {
    if err := store.Upload(ctx, key, reader, size); err != nil {
        return "", 0, fmt.Errorf("hash and upload to %q: %w", key, err)
    }
    // ...
}

// Stack trace resultante al imprimir:
// "process upload \"report.pdf\": hash and upload to \"tmp/01J...\": connection refused"
```

### 4.2 Errores de Dominio (Sentinel Errors)

```go
// internal/domain/errors.go

var (
    ErrDocumentNotFound  = errors.New("document not found")
    ErrDuplicateDocument = errors.New("document already exists")
    ErrHashMismatch      = errors.New("hash verification failed")
    ErrQueueFull         = errors.New("processing queue is full")
    ErrOllamaUnavailable = errors.New("ollama service unavailable")
)
```

Estos errores permiten decisiones en capas superiores con `errors.Is`:

```go
// En el handler HTTP (Gin)
doc, err := h.docService.ProcessUpload(ctx, file, filename)
if err != nil {
    if errors.Is(err, domain.ErrDuplicateDocument) {
        // 200 con resultado cacheado
        c.JSON(http.StatusOK, doc)
        return
    }
    if errors.Is(err, domain.ErrQueueFull) {
        // 503 Service Unavailable
        c.JSON(http.StatusServiceUnavailable, gin.H{"error": "server busy, try again later"})
        return
    }
    // 500 para errores inesperados
    log.Error().Err(err).Str("filename", filename).Msg("upload failed")
    c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
    return
}
```

### 4.3 Reglas del Proyecto

| Regla | Descripción |
|-------|-------------|
| Siempre `%w` | Usar `fmt.Errorf("contexto: %w", err)` para preservar la cadena de errores |
| Contexto útil | Incluir el "qué se intentaba hacer" + datos relevantes (filename, ID, key) |
| No duplicar | Si una capa ya loggeó el error, las superiores no lo loggean de nuevo |
| Log en el borde | Solo el handler HTTP (o el worker top-level) loggea con `log.Error()` (zerolog) |
| Sentinel para flujo | Usar `errors.Is` solo para errores que cambian el flujo de control |
| No panic | Reservar `panic` exclusivamente para invariantes rotas en inicialización |

---

## 5. Testing Strategy (Table-Driven Tests)

### 5.1 Convención

Cada paquete en `internal/` y `pkg/` debe tener tests en formato **table-driven**. Este es el estándar idiomático de Go y será obligatorio para todo servicio nuevo.

### 5.2 Estructura Estándar

```go
// internal/service/hasher_test.go

func TestHasher_ComputeHash(t *testing.T) {
    tests := []struct {
        name     string
        input    []byte
        wantHash string
        wantErr  bool
    }{
        {
            name:     "valid pdf content",
            input:    []byte("%PDF-1.4 sample content"),
            wantHash: "a1b2c3d4e5f6...",
            wantErr:  false,
        },
        {
            name:     "empty input",
            input:    []byte{},
            wantHash: "e3b0c44298fc...", // SHA-256 of empty string
            wantErr:  false,
        },
        {
            name:     "deterministic for same content",
            input:    []byte("identical content"),
            wantHash: "7f83b1657ff1...",
            wantErr:  false,
        },
    }

    for _, tt := range tests {
        t.Run(tt.name, func(t *testing.T) {
            h := service.NewHasher()
            got, err := h.ComputeHash(bytes.NewReader(tt.input))

            if (err != nil) != tt.wantErr {
                t.Fatalf("ComputeHash() error = %v, wantErr %v", err, tt.wantErr)
            }
            if got != tt.wantHash {
                t.Errorf("ComputeHash() = %q, want %q", got, tt.wantHash)
            }
        })
    }
}
```

### 5.3 Tests con Interfaces (Mocks)

Las interfaces `FileStore` y `DocumentStore` permiten mocks sin frameworks externos:

```go
// internal/service/document_test.go

type mockDocStore struct {
    docs map[string]*domain.Document
}

func (m *mockDocStore) GetByHash(_ context.Context, hash string) (*domain.Document, error) {
    doc, ok := m.docs[hash]
    if !ok {
        return nil, domain.ErrDocumentNotFound
    }
    return doc, nil
}

func (m *mockDocStore) Create(_ context.Context, doc *domain.Document) error {
    m.docs[doc.Hash] = doc
    return nil
}

// ... implementar solo los métodos necesarios para cada test

func TestDocumentService_Deduplication(t *testing.T) {
    tests := []struct {
        name       string
        existingDB map[string]*domain.Document
        inputHash  string
        wantNew    bool
    }{
        {
            name:       "new document gets created",
            existingDB: map[string]*domain.Document{},
            inputHash:  "abc123",
            wantNew:    true,
        },
        {
            name: "existing completed document returns cached",
            existingDB: map[string]*domain.Document{
                "abc123": {Hash: "abc123", Status: domain.StatusCompleted},
            },
            inputHash: "abc123",
            wantNew:   false,
        },
    }

    for _, tt := range tests {
        t.Run(tt.name, func(t *testing.T) {
            store := &mockDocStore{docs: tt.existingDB}
            svc := service.NewDocumentService(store, /* ... */)

            doc, err := svc.GetOrCreate(context.Background(), tt.inputHash)
            if err != nil {
                t.Fatalf("unexpected error: %v", err)
            }

            if tt.wantNew && doc.Status != domain.StatusPending {
                t.Errorf("expected new pending doc, got status %q", doc.Status)
            }
        })
    }
}
```

### 5.4 Reglas de Testing

| Regla | Descripción |
|-------|-------------|
| Table-driven obligatorio | Cada función pública exportada debe testearse con table-driven |
| Nombre descriptivo | `tt.name` describe el escenario, no la mecánica (`"empty input returns zero hash"`, no `"test case 3"`) |
| Subtests con `t.Run` | Siempre usar `t.Run(tt.name, ...)` para output legible y ejecución selectiva |
| Mocks manuales | Implementar interfaces directamente, sin frameworks de mocking |
| `t.Fatalf` vs `t.Errorf` | Fatal si el error impide continuar el test, Error si se puede seguir verificando |
| `t.Helper()` | Marcar funciones auxiliares de test con `t.Helper()` para stack traces correctos |
| `testdata/` | Archivos PDF de prueba van en `testdata/` dentro de cada paquete |
| `_test.go` suffix | Nunca lógica de negocio en archivos `_test.go`, solo tests |

---

## 6. Domain-Driven Design (Lite)

### 6.1 Principio Fundamental

Los modelos de dominio en `internal/domain/` son **estructuras puras de Go**. No importan ni dependen de MongoDB, MinIO, Redis, ni ninguna infraestructura. La dirección de dependencia es siempre **infraestructura → dominio**, nunca al revés.

### 6.2 Capas y Dependencias

```
┌─────────────────────────────────────────────────┐
│                  handler/                        │
│        (HTTP, WebSocket — adapters)              │
│     Depende de: service/, domain/                │
└──────────────────────┬──────────────────────────┘
                       │
                       ▼
┌─────────────────────────────────────────────────┐
│                  service/                        │
│        (Business logic, orchestration)           │
│     Depende de: domain/, storage interfaces      │
└──────────────────────┬──────────────────────────┘
                       │
                       ▼
┌─────────────────────────────────────────────────┐
│                  domain/                         │
│        (Entities, value objects, errors)          │
│     Depende de: NADA (solo stdlib)               │
└─────────────────────────────────────────────────┘
                       ▲
                       │ implementa interfaces
┌─────────────────────────────────────────────────┐
│             storage/, queue/, llm/               │
│        (Infrastructure implementations)          │
│     Depende de: domain/, SDKs externos           │
└─────────────────────────────────────────────────┘
```

### 6.3 Modelo de Dominio Puro

```go
// internal/domain/document.go
// CERO imports de mongo-driver, minio, redis.

package domain

import "time"

type Status string

const (
    StatusPending    Status = "pending"
    StatusProcessing Status = "processing"
    StatusCompleted  Status = "completed"
    StatusFailed     Status = "failed"
)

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
    ProcessedAt  *time.Time
}

type LLMResult struct {
    Model      string
    PromptHash string
    Output     string
    TokensUsed int
    DurationMs int64
}

// Métodos de dominio: lógica que pertenece a la entidad.
func (d *Document) CanRetry(maxRetries int) bool {
    return d.Status == StatusFailed && d.RetryCount < maxRetries
}

func (d *Document) MarkProcessing() {
    d.Status = StatusProcessing
    d.UpdatedAt = time.Now()
}

func (d *Document) MarkCompleted(result *LLMResult) {
    d.Status = StatusCompleted
    d.LLMResult = result
    now := time.Now()
    d.ProcessedAt = &now
    d.UpdatedAt = now
}

func (d *Document) MarkFailed(errMsg string) {
    d.Status = StatusFailed
    d.ErrorMessage = errMsg
    d.RetryCount++
    d.UpdatedAt = time.Now()
}
```

### 6.4 Traducción en la Capa de Infraestructura

La conversión entre modelos de dominio y modelos de persistencia ocurre **exclusivamente** en la implementación del storage:

```go
// internal/storage/mongo.go

// mongoDocument es el modelo de persistencia en MongoDB. NO se exporta.
type mongoDocument struct {
    ID           primitive.ObjectID `bson:"_id,omitempty"`
    Hash         string             `bson:"hash"`
    Filename     string             `bson:"filename"`
    FileSize     int64              `bson:"file_size"`
    Status       string             `bson:"status"`
    RetryCount   int                `bson:"retry_count"`
    ErrorMessage string             `bson:"error_message,omitempty"`
    LLMResult    *mongoLLMResult    `bson:"llm_result,omitempty"`
    CreatedAt    time.Time          `bson:"created_at"`
    UpdatedAt    time.Time          `bson:"updated_at"`
    ProcessedAt  *time.Time         `bson:"processed_at,omitempty"`
}

// toDomain convierte modelo de persistencia → dominio
func (m *mongoDocument) toDomain() *domain.Document {
    return &domain.Document{
        ID:       m.ID.Hex(),
        Hash:     m.Hash,
        Filename: m.Filename,
        FileSize: m.FileSize,
        Status:   domain.Status(m.Status),
    }
}

// fromDomain convierte dominio → modelo de persistencia
func fromDomain(doc *domain.Document) *mongoDocument {
    return &mongoDocument{
        Hash:     doc.Hash,
        Filename: doc.Filename,
        FileSize: doc.FileSize,
        Status:   string(doc.Status),
    }
}

func (s *MongoStore) GetByHash(ctx context.Context, hash string) (*domain.Document, error) {
    var m mongoDocument
    err := s.collection.FindOne(ctx, bson.M{"hash": hash}).Decode(&m)
    if err != nil {
        if errors.Is(err, mongo.ErrNoDocuments) {
            return nil, domain.ErrDocumentNotFound
        }
        return nil, fmt.Errorf("mongo get by hash %q: %w", hash, err)
    }
    return m.toDomain(), nil
}
```

### 6.5 Reglas DDD-Lite

| Regla | Descripción |
|-------|-------------|
| `domain/` es puro | Solo importa `stdlib`. Si necesitas importar un SDK externo, está en la capa equivocada |
| Interfaces en `storage/` | Las interfaces `FileStore` y `DocumentStore` se definen donde se **usan** (`service/` o `storage/storage.go`), no donde se implementan |
| Traducción en infra | `toDomain()` / `fromDomain()` viven en los archivos de implementación, no en domain |
| Lógica en entidades | Métodos como `CanRetry()`, `MarkCompleted()` viven en el modelo de dominio |
| Sin ORM leaking | Nunca exponer tags de MongoDB (`bson`) en las estructuras de dominio |
| Tests de dominio sin infra | Los tests de `domain/` no necesitan Redis, MinIO ni MongoDB |

---

## 7. Data Schema

### 7.1 Colección: `documents`

```json
{
  "id":            "string  — PK, autogenerado (MongoDB ObjectID)",
  "hash":          "string  — SHA-256 hex del contenido del PDF (64 chars), UNIQUE INDEX",
  "filename":      "string  — Nombre original del archivo subido",
  "file_size":     "int64   — Tamaño en bytes",
  "mime_type":     "string  — Siempre 'application/pdf'",
  "minio_key":     "string  — Key en MinIO: '{hash}.pdf'",

  "status":        "string  — enum: pending | processing | completed | failed",
  "retry_count":   "int     — Número de reintentos realizados (default 0)",
  "error_message": "string  — Último mensaje de error (nullable)",

  "llm_result": {
    "model":       "string  — Modelo usado (e.g. 'llama3.1:8b')",
    "prompt_hash": "string  — Hash del prompt template usado",
    "output":      "string  — Resultado completo del LLM",
    "tokens_used": "int     — Total tokens consumidos",
    "duration_ms": "int64   — Tiempo de inferencia en ms"
  },

  "created_at":    "datetime — Timestamp de creación",
  "updated_at":    "datetime — Timestamp de última actualización",
  "processed_at":  "datetime — Timestamp de finalización del procesamiento (nullable)"
}
```

### 7.2 Índices

| Índice | Campos | Tipo | Propósito |
|--------|--------|------|-----------|
| `idx_hash` | `hash` | UNIQUE | Lookup O(1) para deduplicación |
| `idx_status` | `status` | B-Tree | Queries de monitoreo y retry |
| `idx_created` | `created_at` | B-Tree | Paginación y listado cronológico |

### 7.3 Colección: `processing_logs` (auditoría)

```json
{
  "id":          "string",
  "document_id": "string  — FK a documents.id",
  "event":       "string  — enum: uploaded | hash_computed | deduplicated | enqueued | processing_started | completed | failed | retried",
  "metadata":    "json    — Datos adicionales del evento",
  "created_at":  "datetime"
}
```

### 7.4 Redis Structures

```
# Cola de trabajos pendientes
Key:    senda:jobs:pending
Type:   List (LPUSH / BRPOP)
Value:  JSON { "document_id": "...", "hash": "...", "minio_key": "...", "enqueued_at": "..." }

# Tracking de jobs activos (para evitar duplicados en cola)
Key:    senda:jobs:active:{hash}
Type:   String (SET NX EX)
Value:  document_id
TTL:    600s (10 min, safety net)

# Rate limiting por IP (opcional)
Key:    senda:ratelimit:{ip}
Type:   String (INCR + EXPIRE)
TTL:    60s
```

---

## 8. Deduplication Logic

### 8.1 Diagrama de Flujo

```
                    PDF Upload
                        │
                        ▼
              ┌─────────────────┐
              │ Calcular SHA-256│
              │ del contenido   │
              │ (stream, no RAM)│
              └────────┬────────┘
                       │
                       ▼
              ┌─────────────────┐     ┌─────────────────┐
              │ SELECT * FROM   │────▶│ Documento existe │
              │ documents       │ sí  │ en la DB         │
              │ WHERE hash = ?  │     └────────┬─────────┘
              └────────┬────────┘              │
                       │ no                    ▼
                       ▼              ┌─────────────────┐
              ┌─────────────────┐     │ ¿status?        │
              │ Subir a MinIO   │     ├─────────────────┤
              │ Crear doc en DB │     │ "completed"     │──▶ Return cached result
              │ status: pending │     │                 │    HTTP 200
              │ Encolar en Redis│     │ "processing"    │──▶ Return job_id
              └────────┬────────┘     │                 │    HTTP 202
                       │              │ "failed"        │──▶ Re-encolar
                       ▼              │                 │    HTTP 202
                  HTTP 202            │ "pending"       │──▶ Return job_id
                  Accepted            │ (ya en cola)    │    HTTP 202
                                      └─────────────────┘
```

### 8.2 Hashing Strategy

```go
// internal/service/hasher.go

func HashAndUpload(ctx context.Context, file io.Reader, store storage.FileStore) (string, int64, error) {
    hasher := sha256.New()

    // Buffer temporal: se escribe a MinIO y se hashea en un solo pass.
    // Se usa un key temporal hasta saber el hash final.
    tmpKey := "tmp/" + ulid.Make().String()
    tee := io.TeeReader(file, hasher)

    // Contar bytes mientras se lee
    counter := &byteCounter{Reader: tee}

    // Upload con stream (no carga todo en RAM)
    if err := store.Upload(ctx, tmpKey, counter, -1); err != nil {
        return "", 0, fmt.Errorf("upload tmp: %w", err)
    }

    hash := hex.EncodeToString(hasher.Sum(nil))
    finalKey := hash + ".pdf"

    // Renombrar (copy + delete en MinIO)
    if err := store.Rename(ctx, tmpKey, finalKey); err != nil {
        return "", 0, fmt.Errorf("rename to final: %w", err)
    }

    return hash, counter.N, nil
}
```

**Optimización clave:** El hashing se realiza durante el upload, no como paso separado. Un solo pass por el stream del archivo. Sin buffer completo en RAM.

### 8.3 Race Condition Prevention

Dos uploads del mismo PDF simultáneos podrían pasar el dedup check antes de que ninguno escriba en DB.

**Solución: Redis distributed lock.**

```go
func (s *DocumentService) ProcessUpload(ctx context.Context, file io.Reader, filename string) (*domain.Document, error) {
    hash, size, err := s.hasher.HashAndUpload(ctx, file, s.fileStore)
    if err != nil {
        return nil, err
    }

    // Intentar lock distribuido con el hash como key
    lockKey := "senda:lock:" + hash
    acquired, err := s.redis.SetNX(ctx, lockKey, "1", 30*time.Second).Result()
    if err != nil {
        return nil, fmt.Errorf("lock: %w", err)
    }

    if !acquired {
        // Otro request está procesando este mismo hash justo ahora.
        // Esperar brevemente y luego buscar en DB.
        time.Sleep(500 * time.Millisecond)
        return s.docStore.GetByHash(ctx, hash)
    }
    defer s.redis.Del(ctx, lockKey)

    // Double-check después del lock
    existing, err := s.docStore.GetByHash(ctx, hash)
    if err == nil && existing != nil {
        return existing, nil
    }

    // Crear documento nuevo
    doc := &domain.Document{
        Hash:     hash,
        Filename: filename,
        FileSize: size,
        MinioKey: hash + ".pdf",
        Status:   domain.StatusPending,
    }

    if err := s.docStore.Create(ctx, doc); err != nil {
        return nil, err
    }

    // Encolar
    if err := s.queue.Enqueue(ctx, worker.Job{DocumentID: doc.ID, Hash: hash}); err != nil {
        return nil, err
    }

    return doc, nil
}
```

---

## 9. Real-time Strategy (WebSockets)

### 9.1 Arquitectura del Hub

```
┌─────────────┐         ┌──────────────────────────┐
│   Client A   │◀──ws──▶│                          │
│  (browser)   │        │       WebSocket Hub       │
├─────────────┤        │                          │
│   Client B   │◀──ws──▶│  subscriptions:          │
│  (browser)   │        │    doc_abc → [A, C]      │
├─────────────┤        │    doc_xyz → [B]         │
│   Client C   │◀──ws──▶│                          │
│  (CLI tool)  │        └────────────▲─────────────┘
└─────────────┘                      │
                                     │ notify(doc_id, event)
                              ┌──────┴───────┐
                              │  Worker Pool  │
                              └──────────────┘
```

### 9.2 Protocolo de Mensajes

**Client → Server:**

```json
// Suscribirse a actualizaciones de un documento
{ "type": "subscribe", "document_id": "abc123" }

// Desuscribirse
{ "type": "unsubscribe", "document_id": "abc123" }

// Ping (keepalive)
{ "type": "ping" }
```

**Server → Client:**

```json
// Actualización de estado
{
  "type": "status_update",
  "document_id": "abc123",
  "status": "processing",
  "progress": "Extracting text...",
  "timestamp": "2026-02-14T10:30:00Z"
}

// Procesamiento completado
{
  "type": "completed",
  "document_id": "abc123",
  "result_preview": "First 500 chars of LLM output...",
  "duration_ms": 12340,
  "timestamp": "2026-02-14T10:32:00Z"
}

// Error
{
  "type": "error",
  "document_id": "abc123",
  "error": "Ollama connection timeout",
  "retry_count": 1,
  "max_retries": 3,
  "timestamp": "2026-02-14T10:31:00Z"
}

// Pong
{ "type": "pong" }
```

### 9.3 Implementación del Hub

```go
// internal/ws/hub.go

type Hub struct {
    // document_id → set of connections
    subscriptions map[string]map[*Client]struct{}
    mu            sync.RWMutex

    register   chan Subscription
    unregister chan Subscription
    broadcast  chan Event
}

type Subscription struct {
    DocumentID string
    Client     *Client
}

type Event struct {
    DocumentID string
    Payload    []byte
}

func (h *Hub) Run(ctx context.Context) {
    for {
        select {
        case <-ctx.Done():
            return
        case sub := <-h.register:
            h.mu.Lock()
            if h.subscriptions[sub.DocumentID] == nil {
                h.subscriptions[sub.DocumentID] = make(map[*Client]struct{})
            }
            h.subscriptions[sub.DocumentID][sub.Client] = struct{}{}
            h.mu.Unlock()
        case sub := <-h.unregister:
            h.mu.Lock()
            delete(h.subscriptions[sub.DocumentID], sub.Client)
            h.mu.Unlock()
        case event := <-h.broadcast:
            h.mu.RLock()
            for client := range h.subscriptions[event.DocumentID] {
                client.Send(event.Payload)
            }
            h.mu.RUnlock()
        }
    }
}
```

### 9.4 Integración Worker → Hub

```go
// Dentro de worker/pool.go, al completar un job:

func (p *Pool) processJob(ctx context.Context, job Job) {
    // ... procesamiento ...

    // Notificar progreso durante el streaming de Ollama
    p.wsHub.Broadcast(job.DocumentID, ws.StatusUpdate{
        Status:   "processing",
        Progress: "Sending to LLM...",
    })

    result, err := p.llmClient.Generate(ctx, prompt)
    if err != nil {
        p.wsHub.Broadcast(job.DocumentID, ws.ErrorEvent{...})
        return
    }

    p.wsHub.Broadcast(job.DocumentID, ws.CompletedEvent{
        ResultPreview: result.Output[:min(500, len(result.Output))],
        DurationMs:    result.DurationMs,
    })
}
```

---

## 10. API Endpoints

### 10.1 REST API

```
POST   /api/v1/documents          Upload PDF, retorna document_id + status
GET    /api/v1/documents/:id      Get document metadata + result
GET    /api/v1/documents          List documents (paginated)
DELETE /api/v1/documents/:id      Soft delete (marca como deleted, no borra de MinIO)

GET    /api/v1/health             Healthcheck (redis, minio, ollama connectivity)
GET    /api/v1/stats              Queue depth, active workers, processed count

GET    /ws                        WebSocket upgrade endpoint
```

### 10.2 Response Formats

```json
// POST /api/v1/documents → 202 Accepted (nuevo documento)
{
  "id": "01JKXYZ...",
  "hash": "a1b2c3d4...",
  "status": "pending",
  "message": "Document queued for processing",
  "ws_url": "/ws?subscribe=01JKXYZ..."
}

// POST /api/v1/documents → 200 OK (duplicado ya procesado)
{
  "id": "01JKXYZ...",
  "hash": "a1b2c3d4...",
  "status": "completed",
  "message": "Document already processed (cached)",
  "llm_result": { ... }
}

// GET /api/v1/documents/:id → 200 OK
{
  "id": "01JKXYZ...",
  "hash": "a1b2c3d4...",
  "filename": "report.pdf",
  "file_size": 2048576,
  "status": "completed",
  "llm_result": { ... },
  "created_at": "2026-02-14T10:00:00Z",
  "processed_at": "2026-02-14T10:02:30Z"
}
```

---

## 11. Configuration

```env
# .env.example

# Server
SENDA_HOST=0.0.0.0
SENDA_PORT=8080

# Worker Pool
SENDA_WORKERS=3
SENDA_JOB_TIMEOUT=5m
SENDA_MAX_RETRIES=3

# Ollama
OLLAMA_URL=http://192.168.1.100:11434
OLLAMA_MODEL=llama3.1:8b

# Redis
REDIS_URL=redis://localhost:6379/0

# MinIO
MINIO_ENDPOINT=localhost:9000
MINIO_ACCESS_KEY=minioadmin
MINIO_SECRET_KEY=minioadmin
MINIO_BUCKET=senda-documents
MINIO_USE_SSL=false

# MongoDB
MONGO_URI=mongodb://localhost:27017
MONGO_DATABASE=senda

# Limits
SENDA_MAX_UPLOAD_SIZE=52428800  # 50 MB
```

---

## 12. Roadmap de Desarrollo

### Phase 1 — MVP (Semanas 1-2)

**Objetivo:** Upload → Hash → Process → Return result. Sin WebSockets, sin dedup, un solo worker.

| Task | Descripción |
|------|-------------|
| 1.1 | Scaffold del proyecto: `go mod init`, estructura de directorios, config loader |
| 1.2 | HTTP server con `net/http`, endpoint `POST /api/v1/documents` |
| 1.3 | SHA-256 hasher con `io.TeeReader` |
| 1.4 | MinIO client: upload/download de PDFs |
| 1.5 | MongoDB integration: CRUD de documentos |
| 1.6 | PDF text extraction (pure Go) |
| 1.7 | Ollama client: enviar texto, recibir resultado |
| 1.8 | Single goroutine processor (sin cola, inline) |
| 1.9 | `GET /api/v1/documents/:id` para consultar resultado |
| 1.10 | Tests unitarios para hasher, dedup logic |

**Entregable:** API funcional que procesa un PDF y retorna el análisis LLM.

### Phase 2 — Core Engine (Semanas 3-4)

**Objetivo:** Deduplication + Worker Pool + Redis queue. El sistema es eficiente y concurrente.

| Task | Descripción |
|------|-------------|
| 2.1 | Redis queue: Enqueue/Dequeue con LPUSH/BRPOP |
| 2.2 | Worker Pool con N goroutines configurables |
| 2.3 | Deduplication logic completa (hash lookup + distributed lock) |
| 2.4 | Retry mechanism con backoff exponencial |
| 2.5 | Graceful shutdown con `signal.NotifyContext` |
| 2.6 | Health endpoint (`/api/v1/health`) |
| 2.7 | Processing logs (auditoría) |
| 2.8 | Tests de integración con Redis y MinIO (testcontainers) |

**Entregable:** Orquestador concurrente con deduplicación y reintentos automáticos.

### Phase 3 — Integration (Semanas 5-6)

**Objetivo:** WebSockets + Observabilidad + Resiliencia.

| Task | Descripción |
|------|-------------|
| 3.1 | WebSocket Hub implementation |
| 3.2 | Protocolo de mensajes (subscribe, status_update, completed) |
| 3.3 | Worker → Hub notifications |
| 3.4 | Structured logging con `zerolog` |
| 3.5 | Stats endpoint (`/api/v1/stats`) |
| 3.6 | Rate limiting por IP |
| 3.7 | Multiple prompt templates (configurable por tipo de análisis) |
| 3.8 | Batch upload (múltiples PDFs en un request) |
| 3.9 | Tests E2E del flujo completo |

**Entregable:** Sistema completo con feedback en tiempo real.

### Phase 4 — UI + Polish (Semanas 7-8)

**Objetivo:** Interfaz web y experiencia final.

| Task | Descripción |
|------|-------------|
| 4.1 | Web UI: upload con drag & drop |
| 4.2 | Progress tracking en tiempo real (WebSocket consumer) |
| 4.3 | Dashboard: lista de documentos, estados, búsqueda |
| 4.4 | Visualización del resultado LLM |
| 4.5 | Docker Compose para despliegue completo |
| 4.6 | Makefile con targets: build, test, lint, docker |
| 4.7 | Documentación de API (OpenAPI/Swagger) |
| 4.8 | README del proyecto |

**Entregable:** Producto listo para uso con UI funcional y despliegue containerizado.

---

## 13. Decisiones Arquitectónicas (ADR Summary)

| # | Decisión | Justificación | Alternativa Descartada |
|---|----------|---------------|----------------------|
| 1 | MongoDB como DB principal | Flexible schema (BSON), soporte nativo de JSON-like docs, escalable. Ideal para documentos con estructura variable como `llm_result` | PocketBase más simple pero menos flexible para queries avanzadas |
| 2 | SHA-256 sobre MD5 | Colisión-resistente, estándar de la industria, performance suficiente | MD5 más rápido pero vulnerable a colisiones |
| 3 | Redis List sobre Redis Streams | Simplicidad para MVP. BRPOP es suficiente para single-consumer | Streams es over-engineering para un pool local |
| 4 | Gin sobre stdlib `net/http` | Middleware ecosystem maduro, binding/validation, menor boilerplate para REST APIs | stdlib viable pero requiere más código manual |
| 5 | `io.TeeReader` para hash-during-upload | Single pass, O(n) memoria constante | Leer archivo 2 veces (hash + upload) duplica I/O |
| 6 | `coder/websocket` sobre `gorilla/websocket` | Gorilla está archived. `coder/websocket` tiene context support | nhooyr/websocket renombrado a coder/websocket |

---

## 14. Riesgos y Mitigaciones

| Riesgo | Impacto | Mitigación |
|--------|---------|------------|
| Ollama no responde (GPU busy) | Jobs se acumulan | Timeout por job + circuit breaker + max queue depth |
| PDF corrupto o no parseable | Worker falla | Validación MIME + try/catch en extracción + status "failed" |
| Red entre Mac y PC cae | Procesamiento se detiene | Health checks periódicos + alertas + retry automático |
| Upload de archivo gigante | OOM en server | Streaming upload + `MaxBytesReader` + límite configurable |
| Race condition en dedup | Procesamiento duplicado | Redis distributed lock con TTL + double-check pattern |
