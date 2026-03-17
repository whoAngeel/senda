package ws

import (
	"context"
	"encoding/json"
	"time"
)

// subscriber es cualquier conexion que puede recibir eventos serializados
type Subscriber interface {
	Send([]byte)
}

// tipo de mensaje servidor>cliente
type EventType string

const (
	EventTypeStatusUpdate EventType = "status_update"
	EventTypeCompleted    EventType = "completed"
	EventTypeError        EventType = "error"
	EventTypePong         EventType = "pong"
)

// es el mensaje que el servidor envia a los clientes
type ServerEvent struct {
	Type          EventType `json:"type"`
	DocumentID    string    `json:"document_id,omitempty"`
	Status        string    `json:"status,omitempty"`
	Progress      string    `json:"progress,omitempty"`
	ResultPreview string    `json:"result_preview,omitempty"`
	DurationMs    int64     `json:"duration_ms,omitempty"`
	Error         string    `json:"error,omitempty"`
	RetryCount    int       `json:"retry_count,omitempty"`
	MaxRetries    int       `json:"max_retries,omitempty"`
	Timestamp     string    `json:"timestamp"`
}

type ClientMessage struct {
	Type       string `json:"type"`                  // subscribe | unsubscribe | ping
	DocumentID string `json:"document_id,omitempty"` // requerido para subscribe/unsubscribe
}

// ---- Constructores de Eventos ----
func NewStatusEvent(documentID, status, progress string) ServerEvent {
	return ServerEvent{
		Type:       EventTypeStatusUpdate,
		DocumentID: documentID,
		Status:     status,
		Progress:   progress,
		Timestamp:  time.Now().Format(time.RFC3339),
	}
}

func NewCompletedEvent(documentID, resultPreview string, durationMs int64) ServerEvent {
	return ServerEvent{
		Type:          EventTypeCompleted,
		DocumentID:    documentID,
		Status:        "completed",
		ResultPreview: resultPreview,
		DurationMs:    durationMs,
		Timestamp:     time.Now().Format(time.RFC3339),
	}
}

func NewErrorEvent(documentID, errMsg string, retryCount, maxRetries int) ServerEvent {
	return ServerEvent{
		Type:       EventTypeError,
		DocumentID: documentID,
		Error:      errMsg,
		RetryCount: retryCount,
		MaxRetries: maxRetries,
		Timestamp:  time.Now().Format(time.RFC3339),
	}
}

// ---- HUB ----

type subscriptionMsg struct {
	documentID string
	sub        Subscriber
}

type broadcastMsg struct {
	documentID string
	payload    []byte
}

// gestiona todas las subscripciones websocket activas
type Hub struct {
	subscriptions map[string]map[Subscriber]struct{}

	registerCh   chan subscriptionMsg
	unregisterCh chan subscriptionMsg
	broadcastMsg chan broadcastMsg
}

func NewHub() *Hub {
	return &Hub{
		subscriptions: make(map[string]map[Subscriber]struct{}),
		registerCh:    make(chan subscriptionMsg, 64),
		unregisterCh:  make(chan subscriptionMsg, 64),
		broadcastMsg:  make(chan broadcastMsg, 256),
	}
}

// inicia el event loop del hub. debe llamarse en una goroutine
func (h *Hub) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case msg := <-h.registerCh:
			if h.subscriptions[msg.documentID] == nil {
				h.subscriptions[msg.documentID] = make(map[Subscriber]struct{})
			}
			h.subscriptions[msg.documentID][msg.sub] = struct{}{}
		case msg := <-h.unregisterCh:
			subs := h.subscriptions[msg.documentID]
			if subs != nil {
				delete(subs, msg.sub)
				if len(subs) == 0 {
					delete(h.subscriptions, msg.documentID)
				}
			}
		case msg := <-h.broadcastMsg:
			for sub := range h.subscriptions[msg.documentID] {
				sub.Send(msg.payload)
			}
		}
	}
}

// registra un subscriber para recibir eventos de un documentID
func (h *Hub) Subscribe(documentID string, sub Subscriber) {
	h.registerCh <- subscriptionMsg{documentID: documentID, sub: sub}
}

// elimina un subscriber para un documentID
func (h *Hub) Unsubscribe(documentID string, sub Subscriber) {
	h.unregisterCh <- subscriptionMsg{documentID: documentID, sub: sub}
}

// broadcast serializa el evento y lo encola para todos los subscribers del documentId
func (h *Hub) Broadcast(documentID string, event ServerEvent) {
	data, err := json.Marshal(event)
	if err != nil {
		return
	}
	select {
	case h.broadcastMsg <- broadcastMsg{
		documentID: documentID,
		payload:    data,
	}:
	default:
		// canal lleno bajo cara extrema: mensaje descartado
	}
}
