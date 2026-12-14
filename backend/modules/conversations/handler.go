package conversations

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/ChisomoM/kantemba360/backend/pkg/channel"
	"github.com/ChisomoM/kantemba360/backend/pkg/response"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
)

// Handler defines conversation HTTP handlers.
type Handler interface {
	List(c echo.Context) error
	Get(c echo.Context) error
	Messages(c echo.Context) error
	Reply(c echo.Context) error
	SetMode(c echo.Context) error
}

type handler struct {
	service Service
}

// NewHandler creates the conversations handler.
func NewHandler(service Service) Handler {
	return &handler{service: service}
}

func tenantDB(c echo.Context) *gorm.DB { return c.Get("db").(*gorm.DB) }

func currentUser(c echo.Context) *uuid.UUID {
	s, _ := c.Get("user_id").(string)
	id, err := uuid.Parse(s)
	if err != nil {
		return nil
	}
	return &id
}

func (h *handler) fail(c echo.Context, err error, what string) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return c.JSON(http.StatusNotFound, response.Error(err.Error()))
	case errors.Is(err, ErrWindowClosed):
		return c.JSON(http.StatusConflict, response.Error(err.Error()))
	case errors.Is(err, ErrEmptyReply), errors.Is(err, ErrInvalidMode), errors.Is(err, channel.ErrInvalidMessage):
		return c.JSON(http.StatusBadRequest, response.Error(err.Error()))
	}
	c.Logger().Errorf("%s: %v", what, err)
	return c.JSON(http.StatusInternalServerError, response.Error("Could not "+what))
}

// List handles GET /api/v1/conversations.
func (h *handler) List(c echo.Context) error {
	limit, _ := strconv.Atoi(c.QueryParam("limit"))
	convs, err := h.service.List(tenantDB(c), limit)
	if err != nil {
		return h.fail(c, err, "load conversations")
	}
	return c.JSON(http.StatusOK, response.Success(convs))
}

// Get handles GET /api/v1/conversations/:id.
func (h *handler) Get(c echo.Context) error {
	conv, err := h.service.Get(tenantDB(c), c.Param("id"))
	if err != nil {
		return h.fail(c, err, "load the conversation")
	}
	return c.JSON(http.StatusOK, response.Success(conv))
}

// Messages handles GET /api/v1/conversations/:id/messages.
func (h *handler) Messages(c echo.Context) error {
	limit, _ := strconv.Atoi(c.QueryParam("limit"))
	msgs, err := h.service.Messages(tenantDB(c), c.Param("id"), limit)
	if err != nil {
		return h.fail(c, err, "load messages")
	}
	return c.JSON(http.StatusOK, response.Success(msgs))
}

// Reply handles POST /api/v1/conversations/:id/messages: a staff member
// answers the customer. Replying hands the conversation to a person, so the
// bot stops answering until someone hands it back.
func (h *handler) Reply(c echo.Context) error {
	var req ReplyRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, response.Error("Invalid request"))
	}
	text := strings.TrimSpace(req.Text)
	if text == "" {
		return h.fail(c, ErrEmptyReply, "send")
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		return h.fail(c, ErrNotFound, "send")
	}
	db := tenantDB(c)
	user := currentUser(c)
	conv, err := h.service.Get(db, id.String())
	if err != nil {
		return h.fail(c, err, "send")
	}
	if conv.Mode != ModeHuman {
		if _, err := h.service.SetMode(db, id.String(), ModeHuman, user); err != nil {
			return h.fail(c, err, "take over the conversation")
		}
	}
	msg, err := h.service.Queue(c.Request().Context(), db, id, channel.OutboundMessage{Type: channel.TypeText, Text: text}, user)
	if err != nil {
		return h.fail(c, err, "send")
	}
	return c.JSON(http.StatusCreated, response.Success(msg))
}

// SetMode handles PUT /api/v1/conversations/:id/mode.
func (h *handler) SetMode(c echo.Context) error {
	var req ModeRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, response.Error("Invalid request"))
	}
	conv, err := h.service.SetMode(tenantDB(c), c.Param("id"), req.Mode, currentUser(c))
	if err != nil {
		return h.fail(c, err, "change who answers")
	}
	return c.JSON(http.StatusOK, response.Success(conv))
}
