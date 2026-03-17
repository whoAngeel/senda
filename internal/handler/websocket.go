package handler

import (
	"bufio"
	"net"
	"net/http"

	"github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"
	"github.com/whoAngeel/senda/internal/storage"
	"github.com/whoAngeel/senda/internal/ws"
)

type WebSocketHandler struct {
	hub      *ws.Hub
	logger   *zerolog.Logger
	docStore storage.DocumentStore
}

func NewWebSocketHandler(hub *ws.Hub, logger *zerolog.Logger, docStore storage.DocumentStore) *WebSocketHandler {
	l := logger.With().Str("service", "websocket").Logger()
	return &WebSocketHandler{
		hub:      hub,
		logger:   &l,
		docStore: docStore,
	}
}

type hijackWrapper struct {
	gin.ResponseWriter
	hijacker http.Hijacker
}

func (w *hijackWrapper) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return w.hijacker.Hijack()
}

// maneja GET /ws
func (h *WebSocketHandler) ServeWS(c *gin.Context) {
	var rawHijacker http.Hijacker
	if uw, ok := c.Writer.(interface{ Unwrap() http.ResponseWriter }); ok {
		if hj, ok := uw.Unwrap().(http.Hijacker); ok {
			rawHijacker = hj
		}
	}
	if rawHijacker == nil {
		rawHijacker = c.Writer.(http.Hijacker)
	}

	wrappedWriter := &hijackWrapper{
		ResponseWriter: c.Writer,
		hijacker:       rawHijacker,
	}

	conn, err := websocket.Accept(wrappedWriter, c.Request, &websocket.AcceptOptions{
		// DEV: cualquier origin
		// TODO: prod cambiar a OriginPatterns con dominios permitidos
		InsecureSkipVerify: true,
	})

	if err != nil {
		h.logger.Warn().Err(err).Str("ip", c.ClientIP()).Msg("websocket upgrade failed")
		return
	}

	h.logger.Debug().Str("ip", c.ClientIP()).Msg("websocket connected")

	// ws.Serve bloquea hasta que la conexion cierra
	ws.Serve(c.Request.Context(), h.hub, conn, h.docStore)

	h.logger.Debug().Str("ip", c.ClientIP()).Msg("websocket disconnected")
}
