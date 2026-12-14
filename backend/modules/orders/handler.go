package orders

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/ChisomoM/kantemba360/backend/db"
	"github.com/ChisomoM/kantemba360/backend/global"
	"github.com/ChisomoM/kantemba360/backend/modules/conversations"
	"github.com/ChisomoM/kantemba360/backend/modules/shops"
	"github.com/ChisomoM/kantemba360/backend/modules/templates"
	"github.com/ChisomoM/kantemba360/backend/pkg/channel"
	"github.com/ChisomoM/kantemba360/backend/pkg/queue"
	"github.com/ChisomoM/kantemba360/backend/pkg/response"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
)

// Handler serves the orders API.
type Handler struct {
	service Service
}

// NewHandler creates the orders handler.
func NewHandler(service Service) *Handler {
	return &Handler{service: service}
}

func tenantDB(c echo.Context) *gorm.DB { return c.Get("db").(*gorm.DB) }

func (h *Handler) fail(c echo.Context, err error, what string) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return c.JSON(http.StatusNotFound, response.Error(err.Error()))
	case errors.Is(err, ErrBadTransition):
		return c.JSON(http.StatusConflict, response.Error(err.Error()))
	case errors.Is(err, ErrBadStatus):
		return c.JSON(http.StatusBadRequest, response.Error(err.Error()))
	}
	c.Logger().Errorf("%s: %v", what, err)
	return c.JSON(http.StatusInternalServerError, response.Error("Could not "+what))
}

// List handles GET /orders?status=paid,preparing&limit=&offset=.
func (h *Handler) List(c echo.Context) error {
	limit, _ := strconv.Atoi(c.QueryParam("limit"))
	offset, _ := strconv.Atoi(c.QueryParam("offset"))
	list, total, err := h.service.List(tenantDB(c), c.QueryParam("status"), limit, offset)
	if err != nil {
		return h.fail(c, err, "load orders")
	}
	return c.JSON(http.StatusOK, response.Success(map[string]any{"items": list, "total": total}))
}

// Get handles GET /orders/:id.
func (h *Handler) Get(c echo.Context) error {
	o, err := h.service.Get(tenantDB(c), c.Param("id"))
	if err != nil {
		return h.fail(c, err, "load the order")
	}
	return c.JSON(http.StatusOK, response.Success(o))
}

// SetStatus handles PUT /orders/:id/status.
func (h *Handler) SetStatus(c echo.Context) error {
	var req StatusRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, response.Error("Invalid request body"))
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		return h.fail(c, ErrNotFound, "update the order")
	}
	actor := ActorSystem
	if uid, err := uuid.Parse(fmt.Sprint(c.Get("user_id"))); err == nil {
		actor = ActorUser(uid)
	}
	o, err := h.service.Move(c.Request().Context(), tenantDB(c), id, req.Status, actor, req.Note)
	if err != nil {
		return h.fail(c, err, "update the order")
	}
	return c.JSON(http.StatusOK, response.Success(o))
}

// RegisterRoutes adds the orders routes. require builds an RBAC check.
func RegisterRoutes(g *echo.Group, h *Handler, require func(codes ...string) echo.MiddlewareFunc) {
	g.GET("/orders", h.List, require("orders.view"))
	g.GET("/orders/:id", h.Get, require("orders.view"))
	g.PUT("/orders/:id/status", h.SetStatus, require("orders.manage"))
}

// CustomerUpdate is the message a customer gets when their order moves on,
// or "" for none.
func CustomerUpdate(o *OrderDTO, shopName, note string) string {
	var text string
	switch o.Status {
	case StatusPaid:
		text = fmt.Sprintf("Payment received for order #%d (%s). Thank you.", o.Number, o.Total)
	case StatusPreparing:
		text = fmt.Sprintf("%s is preparing your order #%d.", shopName, o.Number)
	case StatusReady:
		if o.Fulfilment == FulfilDelivery {
			text = fmt.Sprintf("Your order #%d is ready and on its way to you.", o.Number)
		} else {
			text = fmt.Sprintf("Your order #%d is ready for pickup at %s.", o.Number, shopName)
		}
	case StatusCompleted:
		text = fmt.Sprintf("Order #%d is complete. Thank you for shopping with %s.", o.Number, shopName)
	case StatusCancelled:
		text = fmt.Sprintf("Order #%d has been cancelled.", o.Number)
	default:
		return ""
	}
	if note != "" {
		text += "\n\n" + note
	}
	return text
}

// CustomerTemplate is the template that tells the customer about the
// order's status when the 24-hour window has closed, or nil when there is
// none for the status.
func CustomerTemplate(o *OrderDTO, shopName string) *channel.Template {
	n := strconv.FormatInt(o.Number, 10)
	switch o.Status {
	case StatusPaid:
		return templates.New(templates.OrderPaid, nil, n, o.Total, shopName)
	case StatusPreparing:
		return templates.New(templates.OrderPreparing, nil, shopName, n)
	case StatusReady:
		if o.Fulfilment == FulfilDelivery {
			return templates.New(templates.OrderOutForDelivery, nil, n, shopName)
		}
		return templates.New(templates.OrderReadyPickup, nil, n, shopName)
	case StatusCompleted:
		return templates.New(templates.OrderCompleted, nil, n, shopName)
	case StatusCancelled:
		return templates.New(templates.OrderCancelled, nil, n, shopName)
	}
	return nil
}

// RegisterWorkers tells customers when their order moves on. Inside the
// 24-hour window the update goes as text; outside it, as an approved
// template, or not at all when the shop has none approved yet.
func RegisterWorkers(r *queue.Registry, app *global.App, platformDB *gorm.DB, svc Service, conv conversations.Service) {
	queue.Handle(r, func(ctx context.Context, job StatusChangedJob) error {
		scoped := db.ForTenant(platformDB, job.TenantID)
		id, err := uuid.Parse(job.OrderID)
		if err != nil {
			return nil
		}
		o, err := svc.Load(scoped, id)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				return nil
			}
			return err
		}
		if o.ConversationID == nil || o.Status != job.Status {
			return nil // moved on again since; the newer job tells the customer
		}
		shop, err := shops.Current(scoped)
		if err != nil {
			return err
		}
		text := CustomerUpdate(o, shop.DisplayName, job.Note)
		if text == "" {
			return nil
		}
		_, err = conv.Queue(ctx, scoped, *o.ConversationID, channel.OutboundMessage{Type: channel.TypeText, Text: truncate(text, channel.MaxTextLength)}, nil)
		if !errors.Is(err, conversations.ErrWindowClosed) {
			return err
		}
		// More than 24 hours since the customer last wrote: only an
		// approved template may go.
		tmpl := CustomerTemplate(o, shop.DisplayName)
		if tmpl == nil || !templates.Approved(scoped, templates.ShopWaba(scoped, job.TenantID), tmpl.Name) {
			app.Logger.Infow("order update not sent: 24-hour window closed and no approved template", "order", o.ID, "status", o.Status)
			return nil
		}
		_, err = conv.Queue(ctx, scoped, *o.ConversationID, channel.OutboundMessage{Type: channel.TypeTemplate, Template: tmpl}, nil)
		return err
	})
}
