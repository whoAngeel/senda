package handler

import (
	"github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"
	"github.com/whoAngeel/senda/internal/ws"
)

type WebSocketHandler struct {
	hub    *ws.Hub
	logger *zerolog.Logger
}

func NewWebSocketHandler(hub *ws.Hub, logger *zerolog.Logger) *WebSocketHandler {
	l := logger.With().Str("service", "websocket").Logger()
	return &WebSocketHandler{
		hub:    hub,
		logger: &l,
	}
}

// maneja GET /ws
func (h *WebSocketHandler) ServeWS(c *gin.Context) {
	conn, err := websocket.Accept(c.Writer, c.Request, &websocket.AcceptOptions{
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
	ws.Serve(c.Request.Context(), h.hub, conn)

	h.logger.Debug().Str("ip", c.ClientIP()).Msg("websocket disconnected")
}
