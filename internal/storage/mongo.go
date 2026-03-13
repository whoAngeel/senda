package storage

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/whoAngeel/senda/internal/domain"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type mongoDocument struct {
	ID           bson.ObjectID   `bson:"_id,omitempty"`
	Hash         string          `bson:"hash"`
	Filename     string          `bson:"filename"`
	FileSize     int64           `bson:"file_size"`
	MimeType     string          `bson:"mime_type"`
	MinioKey     string          `bson:"minio_key"`
	Status       string          `bson:"status"`
	RetryCount   int             `bson:"retry_count"`
	ErrorMessage string          `bson:"error_message,omitempty"`
	LLMResult    *mongoLLMResult `bson:"llm_result,omitempty"`
	CreatedAt    time.Time       `bson:"created_at"`
	UpdatedAt    time.Time       `bson:"updated_at"`
	ProcessedAt  *time.Time      `bson:"processed_at,omitempty"`
}

type mongoLLMResult struct {
	Model      string `bson:"model"`
	PromptHash string `bson:"prompt_hash"`
	Output     string `bson:"output"`
	TokensUsed int    `bson:"tokens_used"`
	DurationMs int64  `bson:"duration_ms"`
}

type MongoStore struct {
	collection *mongo.Collection
}

func NewMongoStore(ctx context.Context, uri, database, collectionName string) (*MongoStore, error) {
	clientOpts := options.Client().ApplyURI(uri)
	client, err := mongo.Connect(clientOpts)
	if err != nil {
		return nil, fmt.Errorf("mongo connect: %w", err)
	}

	// ping
	if err := client.Ping(ctx, nil); err != nil {
		return nil, fmt.Errorf("mongo ping: %w", err)
	}

	collection := client.Database(database).Collection(collectionName)

	// crear indice unico en hash para deduplicacion nili
	indexModel := mongo.IndexModel{
		Keys:    bson.D{{Key: "hash", Value: 1}},
		Options: options.Index().SetUnique(true),
	}
	if _, err := collection.Indexes().CreateOne(ctx, indexModel); err != nil {
		return nil, fmt.Errorf("create hash intex: %w", err)
	}

	return &MongoStore{
		collection: collection,
	}, nil
}

// create inserta un nuevo documento en la base de datos
func (s *MongoStore) Create(ctx context.Context, doc *domain.Document) error {
	m := fromDomain(doc)
	m.CreatedAt = time.Now()
	m.UpdatedAt = time.Now()

	result, err := s.collection.InsertOne(ctx, m)
	if err != nil {
		// detectar error de duplicado (hash unico)
		if mongo.IsDuplicateKeyError(err) {
			return domain.ErrDuplicateDocument
		}
		return fmt.Errorf("mongo create document: %w", err)
	}
	// asignar el id generado por mongodb al documento de dominio
	if oid, ok := result.InsertedID.(bson.ObjectID); ok {
		doc.ID = oid.Hex()
	}

	return nil
}

// getbyid
func (s *MongoStore) GetByID(ctx context.Context, id string) (*domain.Document, error) {
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return nil, fmt.Errorf("invalid object id %q: %w", id, err)
	}

	var m mongoDocument
	if err := s.collection.FindOne(ctx, bson.M{"_id": oid}).Decode(&m); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, domain.ErrDocumentNotFound
		}
		return nil, fmt.Errorf("mongo get by id %q: %w", id, err)
	}
	return m.toDomain(), nil
}

// getbyhash
func (s *MongoStore) GetByHash(ctx context.Context, hash string) (*domain.Document, error) {
	var m mongoDocument
	if err := s.collection.FindOne(ctx, bson.M{"hash": hash}).Decode(&m); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, domain.ErrDocumentNotFound
		}
		return nil, fmt.Errorf("mongo get by hash %q: %w", hash, err)
	}
	return m.toDomain(), nil
}

// updatestatus
func (s *MongoStore) UpdateStatus(ctx context.Context, id string, status domain.Status, result *domain.LLMResult, errorMessage string) error {
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return fmt.Errorf("invalid object id %q: %w", id, err)
	}

	fields := bson.M{
		"status":     string(status),
		"updated_at": time.Now(),
	}

	// si es processing, limpiar errores previos y resultados antiguos
	if status == domain.StatusProcessing {
		fields["error_message"] = ""
		fields["llm_result"] = nil
		fields["processed_at"] = nil
	}

	// si es completed, agregar resultado y temestamp
	if status == domain.StatusCompleted && result != nil {
		now := time.Now()
		fields["processed_at"] = now
		fields["llm_result"] = mongoLLMResult{
			Model:      result.Model,
			PromptHash: result.PromptHash,
			Output:     result.Output,
			TokensUsed: result.TokensUsed,
			DurationMs: result.DurationMs,
		}
	}

	// si es failed, agregar error message
	if status == domain.StatusFailed {
		fields["error_message"] = errorMessage
	}

	res, err := s.collection.UpdateOne(ctx, bson.M{"_id": oid}, bson.M{"$set": fields})
	if err != nil {
		return fmt.Errorf("mongo update status: %w", err)
	}
	if res.MatchedCount == 0 {
		return domain.ErrDocumentNotFound
	}
	return nil
}

// incrementRetry
func (s *MongoStore) IncrementRetry(ctx context.Context, id string) error {
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return fmt.Errorf("invalid object id %q: %w", id, err)
	}

	res, err := s.collection.UpdateOne(
		ctx,
		bson.M{"_id": oid},
		bson.M{
			"$inc": bson.M{"retry_count": 1},
			"$set": bson.M{"updated_at": time.Now()},
		},
	)

	if err != nil {
		return fmt.Errorf("mongo increment retry %q: %w", id, err)
	}

	if res.MatchedCount == 0 {
		return domain.ErrDocumentNotFound
	}
	return nil
}

// translate en layers
func (m *mongoDocument) toDomain() *domain.Document {
	doc := &domain.Document{
		ID:           m.ID.Hex(),
		Hash:         m.Hash,
		Filename:     m.Filename,
		FileSize:     m.FileSize,
		MimeType:     m.MimeType,
		MinioKey:     m.MinioKey,
		Status:       domain.Status(m.Status),
		RetryCount:   m.RetryCount,
		ErrorMessage: m.ErrorMessage,
		CreatedAt:    m.CreatedAt,
		UpdatedAt:    m.UpdatedAt,
		ProcessedAt:  m.ProcessedAt,
	}

	if m.LLMResult != nil {
		doc.LLMResult = &domain.LLMResult{
			Model:      m.LLMResult.Model,
			PromptHash: m.LLMResult.PromptHash,
			Output:     m.LLMResult.Output,
			TokensUsed: m.LLMResult.TokensUsed,
			DurationMs: m.LLMResult.DurationMs,
		}
	}

	return doc
}

func fromDomain(doc *domain.Document) *mongoDocument {
	m := &mongoDocument{
		Hash:         doc.Hash,
		Filename:     doc.Filename,
		FileSize:     doc.FileSize,
		MimeType:     doc.MimeType,
		MinioKey:     doc.MinioKey,
		Status:       string(doc.Status),
		RetryCount:   doc.RetryCount,
		ErrorMessage: doc.ErrorMessage,
		ProcessedAt:  doc.ProcessedAt,
	}

	if doc.ID != "" {
		if oid, err := bson.ObjectIDFromHex(doc.ID); err == nil {
			m.ID = oid
		}
	}

	if doc.LLMResult != nil {
		m.LLMResult = &mongoLLMResult{
			Model:      doc.LLMResult.Model,
			PromptHash: doc.LLMResult.PromptHash,
			Output:     doc.LLMResult.Output,
			TokensUsed: doc.LLMResult.TokensUsed,
			DurationMs: doc.LLMResult.DurationMs,
		}
	}

	return m
}
