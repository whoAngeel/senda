# Senda: Estado del Proyecto

## Última Actualización: 2026-03-13

**Fase Actual:** Phase 3 - Real-time Updates (Completado)

---

## Errores de Compilación Activos

> ✅ El proyecto **compila limpio**. No hay errores de compilación activos (`go build ./...` OK).

---

## Componentes Implementados

| Archivo | Estado | Descripción |
|---------|--------|-------------|
| `internal/config/config.go` | ✅ | Config loader con env vars (stdlib manual) |
| `internal/domain/document.go` | ✅ | Entidad Document, Status, LLMResult, métodos de dominio |
| `internal/domain/errors.go` | ✅ | Sentinel errors (7 errores de dominio) |
| `internal/storage/storage.go` | ✅ | Interfaces FileStore y DocumentStore |
| `internal/storage/minio.go` | ✅ | MinIO: Upload, Download, Delete, Exists |
| `internal/storage/mongo.go` | ✅ | MongoDB: Create, GetByID, GetByHash, UpdateStatus, IncrementRetry + índice único hash |
| `internal/service/hasher.go` | ✅ | SHA-256 streaming: ComputeHash, HasherAndTee |
| `internal/service/document.go` | ✅ | ProcessUpload, HashAndUpload, GetByID, processDocumentAsync (pipeline completo) |
| `internal/handler/document.go` | ✅ | Upload + GetByID corregidos, toUploadResponse + toDetailResponse |
| `internal/platform/logger.go` | ✅ | zerolog logger init |
| `internal/server/server.go` | ✅ | HTTP server con timeouts (Read/Write/Idle) |
| `internal/server/routes.go` | ✅ | Gin router: /health, POST /api/v1/documents, GET /api/v1/documents/:id, requestLogger middleware |
| `internal/llm/client.go` | ✅ | Client interface + OllamaClient (stream=false, context-aware) |
| `internal/llm/prompt.go` | ✅ | BuildAnalysisPrompt con template HTML, truncado a 80K chars |
| `pkg/pdfutil/extract.go` | ✅ | ExtractText + ExtractTextFromBytes usando `ledongthuc/pdf` |
| `cmd/senda/main.go` | ✅ | Wiring completo: MinIO + MongoDB + Ollama + service + handler + Gin server + graceful shutdown |
| `cmd/test-pipeline/main.go` | ✅ | Test manual del pipeline completo con polling de status |

---

## Lo Que Falta (Phase 1 MVP)

### Features pendientes de Phase 1

| # | Tarea PRD | Descripción | Prioridad |
|---|-----------|-------------|-----------|
| A | Tests unitarios | Solo `domain/document_test.go` existe — faltan tests para hasher, service, handler | Media |
| B | `middleware.go` | CORS, rate limiting, auth (opcional para MVP) | Baja |

### Ausentes por completo (Phase 2+)

| Paquete | Descripción | Fase |
|---------|-------------|------|
| `internal/queue/redis.go` | Redis queue LPUSH/BRPOP | Phase 2 |
| `internal/worker/pool.go` | Worker pool con N goroutines | Phase 2 |
| `internal/worker/job.go` | Job definition + execution | Phase 2 |
| `internal/ws/hub.go` | WebSocket Hub | Phase 3 (✅) |
| `internal/ws/client.go` | WebSocket Client | Phase 3 (✅) |
| `internal/handler/websocket.go` | WebSocket Handler | Phase 3 (✅) |

---

**Progreso Phase 1:** 100% (Funcionalidad completada; tests unitarios pendientes para robustez en Fase 2)

---

## 🚀 Phase 2 — Core Engine (Completado)

### Roadmap Phase 2

| # | Tarea | Estado | Descripción |
|---|-------|--------|-------------|
| 2.1 | Redis Infrastucture | ✅ | `internal/queue/redis.go` (LPUSH/BRPOP) |
| 2.2 | Worker Pool | ✅ | `internal/worker/pool.go` (Goroutines que consumen jobs) |
| 2.3 | Job Orchestration | ✅ | `internal/worker/job.go` (Definición de tipos de trabajo) |
| 2.4 | Async Transition | ✅ | Sustituir `processDocumentAsync` por encolamiento en Redis |
| 2.5 | Distributed Locks | ✅ | Dedup con Redis lock (`senda:lock:{hash}`) |

---

---

### 1. Infraestructura de Redis

- Configurar cliente Redis en `internal/queue/redis.go`.
- Implementar `Enqueue` (LPUSH) y `Dequeue` (BRPOP).

### 2. Implementación del Worker Pool

- Crear el pool en `internal/worker/pool.go`.
- Orquestar la ejecución de jobs en `internal/worker/job.go`.

### 3. Migración a Cola Asíncrona

- Modificar `DocumentService.ProcessUpload` para encolar en lugar de lanzar goroutine.
- Implementar el loop de los workers para procesar desde la cola.

### 4. Bloqueos Distribuidos

- Implementar `senda:lock:{hash}` para evitar procesamientos duplicados si dos usuarios suben el mismo archivo al mismo tiempo.

---

## Archivos Clave (estado actual)

```
senda/
├── cmd/
│   ├── senda/main.go              # Entry point ✅ (wiring completo + graceful shutdown)
│   ├── test-hasher/main.go        # Test de hasher ✅
│   ├── test-upload/main.go        # Test de MinIO ✅
│   ├── test-mongo/main.go         # Test de MongoDB ✅
│   ├── test-ollama/main.go        # Test de Ollama ✅
│   ├── test-extract/main.go       # Test de extracción PDF ✅
│   └── test-pipeline/main.go      # Test pipeline completo con polling ✅ (NUEVO)
├── internal/
│   ├── config/config.go           # Config loader (godotenv + stdlib manual) ✅
│   ├── domain/
│   │   ├── document.go            # Entidades de dominio ✅
│   │   ├── document_test.go       # Tests básicos ✅
│   │   └── errors.go              # Sentinel errors (7 errores) ✅
│   ├── handler/
│   │   └── document.go            # Upload + GetByID + toUploadResponse + toDetailResponse ✅
│   ├── llm/
│   │   ├── client.go              # Client interface + OllamaClient (stream=false) ✅
│   │   └── prompt.go              # BuildAnalysisPrompt con template, truncado 80K chars ✅
│   ├── platform/
│   │   └── logger.go              # zerolog init ✅
│   ├── server/
│   │   ├── server.go              # HTTP server con Read/Write/Idle timeouts ✅ (NUEVO)
│   │   └── routes.go              # Gin router + requestLogger middleware ✅ (NUEVO)
│   ├── service/
│   │   ├── hasher.go              # SHA-256 streaming (HasherAndTee) ✅
│   │   └── document.go            # ProcessUpload + GetByID + processDocumentAsync ✅
│   └── storage/
│       ├── storage.go             # Interfaces FileStore + DocumentStore ✅
│       ├── minio.go               # MinIO: Upload/Download/Delete/Exists ✅
│       └── mongo.go               # MongoDB: CRUD completo + toDomain/fromDomain ✅
│   ├── ws/
│   │   ├── hub.go                 # WebSocket Hub (broadcaster) ✅ (NUEVO)
│   │   └── client.go              # WebSocket Client (conexion individual) ✅ (NUEVO)
├── pkg/
│   └── pdfutil/
│       └── extract.go             # ExtractText + ExtractTextFromBytes (ledongthuc/pdf) ✅
├── .env.example                   # Template de config ✅
├── compose.yml                    # Docker: MinIO + MongoDB
└── go.mod                         # Dependencias
```

---

## Issues Conocidos

- ⚠️ MinIO rename no es atómico (copy + delete en `copyAndDelete`)
- ⚠️ Config usa `godotenv` + stdlib manual en lugar de `caarlos0/env/v11` (diverge del PRD §3.5)
- ⚠️ Race condition en dedup no implementada (falta Redis lock del PRD §8.3) — solo double-check en mongo error de duplicado
- ⚠️ `processDocumentAsync` usa goroutine directa, no Redis queue (MVP intencional, Phase 2 lo reemplaza)
- ⚠️ PDF extraction requiere `io.ReadAll` previo (carga en RAM) porque MinIO retorna `io.ReadCloser` sin `Seek`
- ⚠️ Tests unitarios ausentes salvo `domain/document_test.go`
- ⚠️ No hay `middleware.go` separado (CORS, rate limiting no implementados)

---

## Comandos Útiles

```bash
# Verificar compilación
go build ./...

# Test de hasher
go run cmd/test-hasher/main.go <archivo.pdf>

# Test de upload a MinIO
go run cmd/test-upload/main.go <archivo.pdf>

# Docker
docker compose up -d              # Levantar MinIO + MongoDB
docker compose logs -f            # Ver logs

# MinIO Console: http://localhost:9001 (minioadmin / minioadmin)

# Test pipeline completo (requiere Ollama corriendo)
go run cmd/test-pipeline/main.go <archivo.pdf>

# Servidor HTTP
go run cmd/senda/main.go
# → POST http://localhost:5050/api/v1/documents (multipart/form-data, field: file)
# → GET  http://localhost:5050/api/v1/documents/:id
# → GET  http://localhost:5050/health
```

---

## Historial de Sesiones

### 2026-02-20 — Phase 1 completada (~95%)

**Resuelto en esta sesión:**

| # | Cambio | Detalle |
|---|--------|---------|
| 1 | ✅ Bugs compilación (B1, B2, B3) | `s.HashAndUpload`, `toUploadResponse(*UploadResult)`, `GetByID` en service |
| 2 | ✅ `internal/server/` | `server.go` + `routes.go` con Gin, timeouts, requestLogger middleware |
| 3 | ✅ `cmd/senda/main.go` | Wiring completo: MinIO + MongoDB + Ollama + service + handler + graceful shutdown |
| 4 | ✅ `pkg/pdfutil/extract.go` | `ledongthuc/pdf`: `ExtractText(io.ReadSeeker)` + `ExtractTextFromBytes([]byte)` |
| 5 | ✅ `internal/llm/client.go` | `Client` interface + `OllamaClient` (stream=false, context cancellation) |
| 6 | ✅ `internal/llm/prompt.go` | `BuildAnalysisPrompt` con template HTML, 5 secciones, truncado 80K chars |
| 7 | ✅ `internal/service/document.go` | `processDocumentAsync`: download → extract → prompt → Ollama → save result |
| 8 | ✅ `cmd/test-pipeline/main.go` | Test manual del pipeline completo con polling cada 5s, timeout 15min |

**Estado del proyecto post-sesión:**

- `go build ./...` → sin errores
- API funcional: POST /documents acepta PDF, procesa async con Ollama, GET /documents/:id retorna resultado
- Deduplicación por hash SHA-256 funcionando (sin Redis lock aún)
- Modelo configurado: `qwen2.5:14b` (configurable via `OLLAMA_MODEL`)

### 2026-03-16 — Phase 2 completada (Core Engine)

**Resuelto en esta sesión:**

| # | Cambio | Detalle |
|---|--------|---------|
| 1 | ✅ `internal/queue/redis.go` | Implementación de cola Redis con `go-redis/v9`. Reemplazo de `SetNX` deprecado por `SetArgs`. |
| 2 | ✅ `internal/worker/` | Creación del `Worker Pool` y de la gestión de jobs (`job.go`, `pool.go`). |
| 3 | ✅ Transition Async | Modificación de `ProcessUpload` para encolar en Redis (`DocumentService.EnqueueJob`). |
| 4 | ✅ Distributed Locks | Locks en Redis (`senda:lock:{hash}`) con `AcquireLock` / `ReleaseLock` para evitar duplicación simultánea. |
| 5 | ✅ `internal/handler/document.go` | Corrección de fallos en upload con cliente PowerShell/Invoke-RestMethod (soporte `application/octet-stream`). |

**Estado del proyecto post-sesión:**

- Fase 2 completa y funcional. Los documentos ahora se envían a la cola de Redis y son procesados asíncronamente a través del pool de workers.

### 2026-03-17 — Phase 3 completada (Real-time Updates)

**Resuelto en esta sesión:**

| # | Cambio | Detalle |
|---|--------|---------|
| 1 | ✅ `internal/ws/hub.go` | Implementación del Hub de WebSockets (suscripciones a DocumentID). |
| 2 | ✅ `internal/ws/client.go` | Implementación del Cliente WebSocket, manejo de requests y reconexiones (Ping/Pong). |
| 3 | ✅ `internal/handler/websocket.go` | Handler HTTP para actualizar la conexión a WebSocket mediante `github.com/coder/websocket`. Bypass error de Gin hijack connection. |
| 4 | ✅ `internal/server/routes.go` | Inyección de rutas `/ws` permitiendo bypass en Logger Middleware para WebSockets. |
| 5 | ✅ `internal/worker/pool.go` | Los workers ahora notifican mediante el Hub el progreso de los procesos (StatusProcessing, Completado, Fracasos/Errores y Retries). |

**Estado del proyecto post-sesión:**

- Fase 3 finalizada. Los clientes WebSockets pueden suscribirse a eventos sobre `DocumentID`s y reciben progreso en tiempo real. Cierre seguro de conexiones, protección de pánicos de framework web, y reconexión activa. Todo el estado interno de la pipeline (comienzo de procesar un PDF, texto parcial subido, o fallo del LLM) se dispara a la UI inmediatamente en vez de usar base de datos en modo Polling.
