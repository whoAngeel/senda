# Senda: PRD Phase 4 (Multi-Tenant & Entorno LLM Avanzado)

## 1. Resumen Ejecutivo y Principios de Diseño

La Fase 4 de Senda expande el orquestador de documentos de un sistema de inquilino único (Single-Tenant) a una verdadera plataforma multi-usuario (Multi-Tenant). Proporciona espacios de trabajo aislados a través de autenticación JWT (con roles RBAC básicos), perfiles per-collection donde se configuran el LLM a emplear y los custom prompts, y la capacidad de trackear la subida en lote (batch) administrada mediante WebSockets, además de exportar los resultados generados en múltiples formatos.
**Principios de Diseño:**
- **Compatibilidad Hacia Atrás (Legacy Mode):** El sistema debe seguir operando sin necesidad de que el usuario provea una autenticación, permitiendo al frontend migrar paulatinamente. Se empleará un fallback para documentos "huérfanos" (sin `user_id`).
- **Aislamiento de Deduplicación:** El concepto de unicidad muta de global a alcance de usuario. La lógica de control concurrente de hashes SHA-256 ahora será por la tupla `(user_id, hash)`, permitiendo que cada usuario procese independientemente el mismo archivo y mantenga su privacidad de prompts o parámetros.
- **Arquitectura Limpia & Encapsulación Crítica:** Mantenimiento de las fronteras jerárquicas `domain → service → handler`. El dominio sigue sin importar código exterior. Las APIs externas (OpenAI SDK, JWT SDK) residirán en los niveles de `service` y `handler` según corresponda. Todo fallo empleará error wrapping estandarizado: `fmt.Errorf("contexto funcional: %w", err)`.
- **Flexibilidad del Proveedor LLM (Factory Pattern):** El `interface` del cliente de Inteligencia Artificial `llm.Client` permanecerá independiente de la tecnología; su instanciación se inyectará dinámicamente según la preferencia en la `Collection` bajo el análisis.

---

## 2. Cambios al Schema de MongoDB

Se agregarán nuevas colecciones y se alterarán los índices en la ya existente.

### 2.1. Colección `users` (Nueva)
- `_id`: ObjectID
- `email`: String (Unique, Indexed)
- `password_hash`: String (bcrypt)
- `role`: String (enum: `user`, `admin`)
- `created_at`, `updated_at`: DateTime
- **Índices:** `{"email": 1}` (Unique)

### 2.2. Colección `collections` (Nueva)
- `_id`: ObjectID
- `user_id`: ObjectID (Relacionado al User)
- `name`: String
- `description`: String
- `prompt_template`: String
- `llm_provider`: String (enum: `ollama`, `openai`, `anthropic`, `groq`)
- `llm_credentials`: BSON Binary (Señas encriptadas con AES-256-GCM)
- `created_at`, `updated_at`: DateTime
- **Índices:** `{"user_id": 1, "name": 1}` (Unique Compound Index)

### 2.4. Modificaciones a la Colección `documents`
- **Nuevos Campos:**
  - `user_id`: ObjectID (Opcional, omitido si pertenece al modelo legacy)
  - `collection_id`: ObjectID (Opcional, representa a qué espacio pertenece el documento)
  - `batch_id`: ObjectID (Opcional, agrupa múltiples documentos subidos al mismo tiempo)
  - `prompt_snapshot`: String (El literal del prompt que fue usado en tiempo real)
- **Modificación de Índices:**
  - *Eliminar* índice global `{"hash": 1}` (Unique) actual.
  - *Crear* índice compuesto `{"user_id": 1, "hash": 1}` (Unique) para efectuar la deduplicación a nivel Tenant. Los documentos con `user_id` nulo o ausente deberán formar parte del partial-index o de un namespace id zero.

---

## 3. Nuevos Endpoints REST

### 3.1. Auth y Sesiones
- **`POST /api/v1/auth/register`** ➟ Crea cuenta. Retorna `201 Created`.
- **`POST /api/v1/auth/login`** ➟ Recibe email y pass. Retorna `200 OK` con `{ "access_token": "...", "refresh_token": "..." }`.
- **`POST /api/v1/auth/refresh`** ➟ Renueva JWT empleando refresh Token de larga duración.

### 3.2. Gestión de Colecciones
- **`GET /api/v1/collections`** ➟ Lista contenedores del usuario autenticado. `200 OK`.
- **`GET /api/v1/collections/:id`** ➟ Detalles de un contenedor único. `200 OK`.
- **`POST /api/v1/collections`** ➟ Crea contenedor configurando LLM. `201 Created`.
- **`PUT /api/v1/collections/:id`** ➟ Actualiza prompts o parámetros de modelo. `200 OK`.

### 3.3. Control de Subidas en Lote (Batch Tracking)
- **`POST /api/v1/batches`** ➟ Inicializa la subida de múltiples archivos. Retorna `201 Created` con un `batch_id`.
- **`GET /api/v1/batches/:id`** ➟ Retorna el progreso actual del lote (total, procesados, fallidos).
- *Nota sobre WebSockets:* El Hub actual de WebSockets (`internal/ws/hub.go`) se extenderá para permitir suscripciones por `batch_id`. Cuando el último documento del lote es procesado, se emite un evento `BatchCompleted` vía WebSocket.


### 3.4. Exportación y Documentos
- **`GET /api/v1/documents/:id/export?format=markdown|pdf|docx`** ➟ Descarga estática. Retornará payload con headers file-attachment `Content-Disposition`. Priorizar implementación `markdown`. Generará `200 OK` y byte array dinámicamente forjado con meta-datos del proceso LLM.
- **`POST /api/v1/documents` (Modificación)** ➟ Recibirá cabeceras JWT para asignar propietario y, opcionalmente, parámetros `collection_id` y `batch_id` en form-data mult-part.
---

## 4. Cambios a las Capas Existentes

- **`internal/domain`**: Añadiremos entidades `User`, `Collection`, y `Batch`. El struct `Document` adquirirá las claves foráneas correspondientes. Se implementarán constructores que no contengan imports infra.
- **`internal/handler`**: Construiremos el `AuthHandler`, `CollectionHandler` y `BatchHandler`. Adicionalmente se estructurará `internal/middleware/auth.go` encargado de validar tokens asimétricos y proveer ctx.Value a las subrutinas subsiguientes.
- **`internal/service`**: 
  - `auth_service.go`: Hash BCRYPT y expedición de JWT.
  - `document.go`: Se extenderá con chequeo de aislamiento para Hash-Deduplication y conteo atómico de Batch.
  - `batch.go`: Servicio para manejar la agrupación lógica de documentos y evaluar la culminación del lote.
  - `export_service.go`: Transforma el struct Output existente a texto en formato MD puro en primera instancia.
- **`internal/llm`**:
  - Implementación extendida para `anthropic.go`, `openai.go` y `groq.go`.
  - Agregado en `factory.go` para materializar el sub-client según el driver especificado dentro del objeto tipo `Collection`.
- **`internal/worker/pool.go`**: El Pool asíncrono notificará no solo el estado del `Job`/`Document` al WebSocket Hub, sino que actualizará atómicamente el documento en la DB, validará si el `batch` respectivo ha terminado, y disparará el evento final del lote por WS si es el caso.
- **`internal/storage`**: Capas repositoriales Mongo extendidas. Nuevo módulo interno utilitario para rutinas Simétricas AES-GCM (`internal/storage/crypto.go`). Adición de control transaccional o atómico `$inc` para el progreso de `batches`.

---

## 5. Project Layout Actualizado

*Reflejo de estructura general, denotando unicamente adiciones (+) y modificaciones críticas (M).*

```text
senda/
├── internal/
│   ├── domain/
│   │   ├── auth.go                  # (+) Entidades User, Roles, Tokens
│   │   ├── collection.go            # (+) Entidad Collection y constantes Provider
│   │   ├── batch.go                 # (+) Entidad Batch Config
│   │   ├── document.go              # (M) UserID, CollectionID, BatchID, PromptSnapshot
│   │   └── errors.go                # (M) Sentinel Errors de Conflictos, Auth.
│   ├── middleware/
│   │   └── auth.go                  # (+) Middlewares JWT y Context injector
│   ├── handler/
│   │   ├── auth.go                  # (+) Login y Register bindings
│   │   ├── collection.go            # (+) CRUD Collections REST
│   │   ├── batch.go                 # (+) REST para manejo control de subidas en Batch
│   │   ├── export.go                # (+) Streaming de descargas files export
│   │   └── document.go              # (M) Parametrización Tenant IDs y Batch IDs
│   ├── llm/
│   │   ├── factory.go               # (+) Resuelve qué cliente invocar
│   │   ├── openai.go                # (+) API connector a Open AI
│   │   ├── anthropic.go             # (+) API connector a Claude
│   │   ├── groq.go                  # (+) API connector a Groq
│   │   └── client.go                # (M) Adaptaciones de interfaz context-aware universal
│   ├── service/
│   │   ├── auth.go                  # (+) Tokens, Roles, y Bcrypt
│   │   ├── collection.go            # (+) Reglas CRUD relacionales
│   │   ├── batch.go                 # (+) Lógica de completitud de lote y métricas
│   │   ├── export.go                # (+) Markdown transformer util
│   │   └── document.go              # (M) Multi-Tenant scope Deduplication control
│   ├── storage/
│   │   ├── crypto.go                # (+) Encriptación Token LLM en reposo
│   │   ├── mongo.go                 # (M) UserStore, CollectionStore, BatchStore impl. Índices Update!
│   │   └── storage.go               # (M) Contracts (Interfaces) nuevas a resolver en DB
│   ├── ws/
│   │   ├── hub.go                   # (M) Soporte de broadcast events a nivel de BatchID
│   │   └── client.go                # (M) Tipado de payload para envío de métricas de lote
│   └── worker/
│       ├── pool.go                  # (M) Actualización atómica en BatchDB tras terminar la inferencia
│       └── job.go                   # (M) Struct Job payload con Collection/User y Batch metadata
```

---

## 6. Orden de Implementación Recomendado

Se plantea la siguiente taxonomía de avance basada en complejidad y riesgos en el runtime:

1. **Feature 4 (Exportación):** Aislado del ecosistema de usuarios. Agrega alto valor táctico produciendo el handler GET `.../export?format=markdown` aprovechando la ya funcional data en MongoDB.
2. **Feature 1 (Sistema de Usuarios):** Pilar del Tenant Model. Requiere dropear el Index viejo de hash, agregar los endpoints de Login con JWT (Access/Refresh), y condicionar el servicio de Documentos para usar `UserID == "Legacy"` temporalmente si la petición no incluye Authorization Head.
3. **Feature 2 (Colecciones & Prompts propios):** Define jerarquías. Todo documento se ancla a una Collection. Crea el versionado de templates. Transición crucial para persistir Snapshots dentro de los metadatos de MongoDB.
4. **Feature 5 (Multi-LLM):** Involucra refactor del Worker Pool para invocar el LLM Factory derivado de la base relacional de Collection en lugar de un `client` constante u hardcodeado Global. Incorporación crítica del Crypto Vault en Storage.
5. **Feature 3 (Control de Batch con WebSockets):** Se añade al final para aprovechar la arquitectura existente del hub para enviar notificaciones agregadas sobre una nueva entidad transaccional en MongoDB.
---

## 7. Decisiones Arquitectónicas (ADRs)

### ADR 1: Scope Criptográfico en Capa Storage
- **Contexto:** Las contraseñas de API para LLM Externos se recolectarán en el backend.
- **Decisión:** Nunca almacenar los Credentials en texto plano. Se implementará un `crypto.go` con encriptación simétrica AES-256-GCM. La llave maestra residirá en el environment general.
- **Trade-off:** Escondemos el acoplamiento criptográfico a nivel de Storage de datos, proveyendo al Dominio la data ya sanitizada/liberada. Añade complejidad pero es requerido para mitigar responsabilidades de filtración severa.

### ADR 2: Concurrencia en Progreso de Batch y WS Broadcast
- **Contexto:** Múltiples workers procesarán trabajos que pertenecen al mismo `batch_id` al mismo tiempo, y el backend debe dictaminar con seguridad cuándo avisar al WebSocket de que se llegó al 100%.
- **Decisión:** Nunca gestionar la sumatoria del batch en la memoria del microservicio. Se debe emplear un operador atómico de la base de datos (Ej: en MongoDB, un request de `$inc: {completed_documents: 1}` seguido de capturar el struct resultante) para evitar colisiones.
- **Trade-off:** Añade un hop de DB extra después del LLM por cada documento para evaluar si `completed_documents + failed_documents == total_documents`, pero asegura consistencia transaccional absoluta y previene falsos positivos en los broadcasts de WS al FrontEnd.

---

## 8. Riesgos y Mitigaciones

- **Riesgo Operativo (Duplicidad en Transición):** El despliegue a entorno multi-tenant causaría que viejos usuarios inserten Hashes colisionantes con el Índice General.
  - *Mitigación:* Se implementará script pre-run en `main.go` que dropee ordenadamente el index `"hash"`, y recree el índice general compuesto `{"user_id": 1, "hash": 1}` forzando a los vacíos a valer un sentinel (EJ: ZERO-OBJECT-ID).

- **Riesgo Estructural (Overflow Redis Msg Payload):** Con tokens encriptados y prompt snapshots anexos en el Queue LPUSH.
  - *Mitigación:* El Job definition que ingresa a en Redis poseerá la mínima información de ID relacional `DocumentID`, obligando al worker desatascado tras el BRPOP asincrono a buscar en MongoDB Collection Configuration y Document. Promueve que Redis quede súper ligero (< 1kb buffer msg size). En vez del contexto grueso.

---

## 9. Ejemplos de Código Go

### 9.1. Nuevos Structs de Dominio

```go
// internal/domain/collection.go
package domain

import "time"

// LLMProvider denota los drivers para inteligencias soportadas
type LLMProvider string

const (
	ProviderOllama    LLMProvider = "ollama"
	ProviderOpenAI    LLMProvider = "openai"
	ProviderAnthropic LLMProvider = "anthropic"
	ProviderGroq      LLMProvider = "groq"
)

// Collection define el agrupador donde conviven varios Documentos anidados.
type Collection struct {
	ID             string      `json:"id"`
	UserID         string      `json:"user_id"`
	Name           string      `json:"name"`
	Description    string      `json:"description"`
	PromptTemplate string      `json:"prompt_template"`
	LLMProvider    LLMProvider `json:"llm_provider"`
	LLMCredentials []byte      `json:"-"` // Protegido del parseo JSON directo
	CreatedAt      time.Time   `json:"created_at"`
	UpdatedAt      time.Time   `json:"updated_at"`
}

// Validate efectúa chequeos puros de entidad
func (c *Collection) Validate() error {
	if c.Name == "" || c.UserID == "" {
		return ErrValidation
	}
	// Expandible a Validar Providers conocidos.
	return nil
}
```

```go
// internal/domain/document.go (Actualización)
package domain

import "time"

// Document refleja metadato base alterado con referencias Multi-Tenant
type Document struct {
	ID             string    `json:"id"`
	UserID         string    `json:"user_id,omitempty"`       
	CollectionID   string    `json:"collection_id,omitempty"` 
	BatchID        string    `json:"batch_id,omitempty"` 
	Hash           string    `json:"hash"`
	Filename       string    `json:"filename"`
	FileSize       int64     `json:"file_size"`
	MimeType       string    `json:"mime_type"`
	MinioKey       string    `json:"-"`
	Status         DocStatus `json:"status"`
	PromptSnapshot string    `json:"prompt_snapshot,omitempty"` 

    // Legacy fields mantenidos
    // RetryCount, LLMResult, timestamps ...
}
```

### 9.2. Nuevas Interfaces de Almacenamiento

```go
// internal/storage/storage.go
package storage

import (
	"context"

	"github.com/tu-repo/senda/internal/domain"
)

// CollectionStore abarca operaciones CRUD a contenedores Multi-Tenant.
type CollectionStore interface {
	Create(ctx context.Context, col *domain.Collection) error
	GetByID(ctx context.Context, id string) (*domain.Collection, error)
	ListByUser(ctx context.Context, userID string) ([]*domain.Collection, error)
	Update(ctx context.Context, col *domain.Collection) error
}

// UserStore gestiona persistencia puramente identitaria.
type UserStore interface {
	Create(ctx context.Context, user *domain.User) error
	GetByEmail(ctx context.Context, email string) (*domain.User, error)
	GetByID(ctx context.Context, id string) (*domain.User, error)
}
```

### 9.3. Ejemplo del Handler (Inversión Dependencias)

```go
// internal/handler/collection.go
package handler

import (
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/tu-repo/senda/internal/domain"
	"github.com/tu-repo/senda/internal/middleware"
)

// collectionService es la interface local demandada por capa HTTP.
type collectionService interface {
	CreateCollection(ctx context.Context, req domain.Collection) (*domain.Collection, error)
	GetUserCollections(ctx context.Context, userID string) ([]*domain.Collection, error)
}

type CollectionHandler struct {
	service collectionService 
}

func NewCollectionHandler(svc collectionService) *CollectionHandler {
	return &CollectionHandler{service: svc}
}

// RegisterRoutes asegura rutas bajo el contexto Auth validado por el interceptor del engine.
func (h *CollectionHandler) RegisterRoutes(router *gin.RouterGroup) {
	collections := router.Group("/collections")
	collections.Use(middleware.RequireAuth()) 
	{
		collections.POST("", h.handleCreate)
		collections.GET("", h.handleList)
	}
}

func (h *CollectionHandler) handleCreate(c *gin.Context) {
	// 1. Context Resolution validando existencia del Claim previo
	userID, exists := middleware.GetUserIDFromContext(c)
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "autorización requerida"})
		return
	}

	// 2. Extraccción Payload Input Layer
	var req struct {
		Name           string             `json:"name" binding:"required"`
		Description    string             `json:"description"`
		PromptTemplate string             `json:"prompt_template"`
		LLMProvider    domain.LLMProvider `json:"llm_provider" binding:"required"`
		Credentials    string             `json:"credentials"` 
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("datos inválidos: %v", err)})
		return
	}

	// 3. Transformación Domain Layer entity, obviando inyectar dependencias externas aquí.
	col := domain.Collection{
		UserID:         userID,
		Name:           req.Name,
		Description:    req.Description,
		PromptTemplate: req.PromptTemplate,
		LLMProvider:    req.LLMProvider,
		LLMCredentials: []byte(req.Credentials), 
	}

	// 4. Servicio Process logic delegation
	created, err := h.service.CreateCollection(c.Request.Context(), col)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": fmt.Sprintf("fallo creando colección: %v", err)})
		return
	}

	// 5. Success mapping (201 state code HTTP)
	c.JSON(http.StatusCreated, created)
}
```
