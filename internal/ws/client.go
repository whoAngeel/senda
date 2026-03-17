package ws

import (
	"context"
	"encoding/json"
	"time"

	"github.com/coder/websocket"
	"github.com/whoAngeel/senda/internal/storage"
)

const outboxSize = 32

// client representa una conexion websocket individual
type Client struct {
	conn     *websocket.Conn
	hub      *Hub
	outbox   chan []byte         // mensajes pendientes de enviar al cliente
	docIDs   map[string]struct{} // documentos a los que esta suscrito
	docStore storage.DocumentStore
}

// implementa ws.subscriber
// Non-blocking; descarta si el buffer esta lleno (cliente lento o desconectado)
func (c *Client) Send(data []byte) {
	select {
	case c.outbox <- data:
	default:
		// no bloqueamos el hub por un cliente lento
	}
}

// bloquea hasta que un cliente se desconecta o ctx es cancelado
func Serve(ctx context.Context, hub *Hub, conn *websocket.Conn, docStore storage.DocumentStore) {
	c := &Client{
		hub:      hub,
		conn:     conn,
		outbox:   make(chan []byte, outboxSize),
		docIDs:   make(map[string]struct{}),
		docStore: docStore,
	}

	runCtx, cancel := context.WithCancel(ctx)
	go c.writePump(runCtx, cancel)
	c.readPump(runCtx, cancel) // bloqueante hasta que la conexion cierra

	// cleanup
	for docId := range c.docIDs {
		hub.Unsubscribe(docId, c)
	}
	conn.Close(websocket.StatusNormalClosure, "")
}

// readPump lee mensajes del cliente y los procesa
func (c *Client) readPump(ctx context.Context, cancel context.CancelFunc) {
	defer cancel()

	for {
		_, data, err := c.conn.Read(ctx)
		if err != nil {
			return // conexion cerrada; contexto cancelado
		}
		var msg ClientMessage
		if err := json.Unmarshal(data, &msg); err != nil {
			continue // mensaje invalido; ignorar
		}

		switch msg.Type {
		case "subscribe":
			if msg.DocumentID != "" {
				c.docIDs[msg.DocumentID] = struct{}{}
				c.hub.Subscribe(msg.DocumentID, c)
				
				// -- Fallback de estado inicial --
				// Enviamos el estado del documento al momento de suscribirse para
				// evitar que el cliente se pierda eventos si ya se completó.
				if c.docStore != nil {
					// Lanzamos una goroutine porque readPump lee los mensajes 
					go func(docID string) {
						docCtx, docCancel := context.WithTimeout(context.Background(), 5*time.Second)
						defer docCancel()
						doc, err := c.docStore.GetByID(docCtx, docID)
						if err == nil && doc != nil {
							var evt ServerEvent
							if doc.Status == "completed" && doc.LLMResult != nil {
								evt = NewCompletedEvent(docID, doc.LLMResult.Output, doc.LLMResult.DurationMs)
							} else if doc.Status == "failed" {
								evt = NewErrorEvent(docID, doc.ErrorMessage, doc.RetryCount, 3) 
							} else {
								evt = NewStatusEvent(docID, string(doc.Status), "Recopilando estado inicial...")
							}
							evtData, _ := json.Marshal(evt)
							c.Send(evtData)
						}
					}(msg.DocumentID)
				}
			}
		case "unsubscribe":
			if msg.DocumentID != "" {
				delete(c.docIDs, msg.DocumentID)
				c.hub.Unsubscribe(msg.DocumentID, c)
			}
		case "ping":
			pong, _ := json.Marshal(ServerEvent{Type: EventTypePong, Timestamp: time.Now().Format(time.RFC3339)})
			c.Send(pong)
		}
	}
}

// drena el outbox y escribe al websocket
// solo una goroutine puede escribir en una conexion a la vez
func (c *Client) writePump(ctx context.Context, cancel context.CancelFunc) {
	defer cancel()
	for {
		select {
		case <-ctx.Done():
			return
		case data, ok := <-c.outbox:
			if !ok {
				return
			}
			if err := c.conn.Write(ctx, websocket.MessageText, data); err != nil {
				return // write fallo; conexion muerta
			}
		}
	}
}
