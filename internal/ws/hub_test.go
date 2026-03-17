package ws_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/whoAngeel/senda/internal/ws"
)

// mockSubscriber implementa ws.Subscriber para tests.
// Usa un channel para sincronizar sin time.Sleep.
type mockSubscriber struct {
	received chan []byte
}

func newMockSub() *mockSubscriber {
	return &mockSubscriber{received: make(chan []byte, 8)}
}

func (m *mockSubscriber) Send(data []byte) {
	m.received <- data
}

// waitMsg espera a que llegue un mensaje o falla por timeout.
func waitMsg(t *testing.T, sub *mockSubscriber) []byte {
	t.Helper()
	select {
	case data := <-sub.received:
		return data
	case <-time.After(200 * time.Millisecond):
		t.Fatal("timed out waiting for message")
		return nil
	}
}

// --- Tests de constructores de eventos ---

func TestNewStatusEvent(t *testing.T) {
	tests := []struct {
		name       string
		documentID string
		status     string
		progress   string
		wantType   ws.EventType
	}{
		{
			name:       "processing event has correct type",
			documentID: "doc_abc",
			status:     "processing",
			progress:   "Extracting text...",
			wantType:   ws.EventTypeStatusUpdate,
		},
		{
			name:       "empty progress is valid",
			documentID: "doc_xyz",
			status:     "processing",
			progress:   "",
			wantType:   ws.EventTypeStatusUpdate,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ws.NewStatusEvent(tt.documentID, tt.status, tt.progress)

			if got.Type != tt.wantType {
				t.Errorf("Type = %q, want %q", got.Type, tt.wantType)
			}
			if got.DocumentID != tt.documentID {
				t.Errorf("DocumentID = %q, want %q", got.DocumentID, tt.documentID)
			}
			if got.Timestamp == "" {
				t.Error("Timestamp must not be empty")
			}
		})
	}
}

func TestNewCompletedEvent(t *testing.T) {
	tests := []struct {
		name          string
		documentID    string
		resultPreview string
		durationMs    int64
	}{
		{
			name:          "completed event preserves duration",
			documentID:    "doc_abc",
			resultPreview: "Summary of the document...",
			durationMs:    1234,
		},
		{
			name:          "zero duration is valid",
			documentID:    "doc_xyz",
			resultPreview: "",
			durationMs:    0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ws.NewCompletedEvent(tt.documentID, tt.resultPreview, tt.durationMs)

			if got.Type != ws.EventTypeCompleted {
				t.Errorf("Type = %q, want %q", got.Type, ws.EventTypeCompleted)
			}
			if got.DurationMs != tt.durationMs {
				t.Errorf("DurationMs = %d, want %d", got.DurationMs, tt.durationMs)
			}
			if got.Status != "completed" {
				t.Errorf("Status = %q, want %q", got.Status, "completed")
			}
		})
	}
}

// --- Tests de routing del Hub ---

func TestHub_Broadcast(t *testing.T) {
	tests := []struct {
		name           string
		subscribeDocID string // el cliente se suscribe a este documento
		broadcastDocID string // el hub hace broadcast a este documento
		wantReceive    bool
	}{
		{
			name:           "subscribed client receives broadcast",
			subscribeDocID: "doc_abc",
			broadcastDocID: "doc_abc",
			wantReceive:    true,
		},
		{
			name:           "client on different doc does not receive",
			subscribeDocID: "doc_abc",
			broadcastDocID: "doc_xyz",
			wantReceive:    false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			hub := ws.NewHub()
			go hub.Run(ctx)

			sub := newMockSub()
			hub.Subscribe(tt.subscribeDocID, sub)
			time.Sleep(10 * time.Millisecond) // deja que el select procese el registro

			hub.Broadcast(tt.broadcastDocID, ws.NewStatusEvent(tt.broadcastDocID, "processing", "test"))

			if tt.wantReceive {
				data := waitMsg(t, sub)
				var got ws.ServerEvent
				if err := json.Unmarshal(data, &got); err != nil {
					t.Fatalf("failed to unmarshal event: %v", err)
				}
				if got.DocumentID != tt.broadcastDocID {
					t.Errorf("DocumentID = %q, want %q", got.DocumentID, tt.broadcastDocID)
				}
			} else {
				select {
				case <-sub.received:
					t.Error("expected no message but received one")
				case <-time.After(50 * time.Millisecond):
					// correcto: no llegó nada
				}
			}
		})
	}
}

func TestHub_Unsubscribe(t *testing.T) {
	tests := []struct {
		name        string
		unsubBefore bool
		wantReceive bool
	}{
		{
			name:        "active subscriber receives broadcast",
			unsubBefore: false,
			wantReceive: true,
		},
		{
			name:        "unsubscribed client does not receive",
			unsubBefore: true,
			wantReceive: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			hub := ws.NewHub()
			go hub.Run(ctx)

			sub := newMockSub()
			docID := "doc_test"
			hub.Subscribe(docID, sub)
			time.Sleep(10 * time.Millisecond)

			if tt.unsubBefore {
				hub.Unsubscribe(docID, sub)
				time.Sleep(10 * time.Millisecond)
			}

			hub.Broadcast(docID, ws.NewStatusEvent(docID, "processing", ""))

			if tt.wantReceive {
				waitMsg(t, sub)
			} else {
				select {
				case <-sub.received:
					t.Error("expected no message but received one")
				case <-time.After(50 * time.Millisecond):
					// correcto
				}
			}
		})
	}
}
