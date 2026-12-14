// Package orders holds carts and orders, and is the only place an order's
// status changes.
package orders

import (
	"time"

	"github.com/ChisomoM/kantemba360/backend/models"

	"github.com/google/uuid"
)

// Order statuses. An order runs draft → awaiting_payment → paid → preparing
// → ready → completed, with cancelled and payment_failed as exits.
const (
	StatusDraft           = "draft"
	StatusAwaitingPayment = "awaiting_payment"
	StatusPaid            = "paid"
	StatusPreparing       = "preparing"
	StatusReady           = "ready"
	StatusCompleted       = "completed"
	StatusCancelled       = "cancelled"
	StatusPaymentFailed   = "payment_failed"
)

// transitions lists where each status may go next.
var transitions = map[string][]string{
	StatusDraft:           {StatusAwaitingPayment, StatusCancelled},
	StatusAwaitingPayment: {StatusPaid, StatusPaymentFailed, StatusCancelled},
	StatusPaymentFailed:   {StatusAwaitingPayment, StatusPaid, StatusCancelled},
	StatusPaid:            {StatusPreparing, StatusReady, StatusCompleted, StatusCancelled},
	StatusPreparing:       {StatusReady, StatusCancelled},
	StatusReady:           {StatusCompleted, StatusCancelled},
}

// CanMove reports whether an order may go from one status to another.
func CanMove(from, to string) bool {
	for _, s := range transitions[from] {
		if s == to {
			return true
		}
	}
	return false
}

// Fulfilment methods.
const (
	FulfilPickup   = "pickup"
	FulfilDelivery = "delivery"
)

// Cart statuses.
const (
	CartOpen      = "open"
	CartOrdered   = "ordered"
	CartAbandoned = "abandoned"
)

// CartTTL is how long an untouched cart stays open.
const CartTTL = 72 * time.Hour

// Cart is a customer's basket before checkout.
type Cart struct {
	models.TenantBaseModel
	CustomerID uuid.UUID
	Status     string `gorm:"default:open"`
	Fulfilment string
	Address    string
	ExpiresAt  time.Time
}

// TableName sets the table for Cart.
func (Cart) TableName() string { return "carts" }

// CartItem is one line in a cart.
type CartItem struct {
	models.TenantBaseModel
	CartID         uuid.UUID
	ProductID      uuid.UUID
	VariantID      *uuid.UUID
	Qty            int
	UnitPriceNgwee int64
}

// TableName sets the table for CartItem.
func (CartItem) TableName() string { return "cart_items" }

// Order is a placed order.
type Order struct {
	models.TenantBaseModel
	Number           int64
	CustomerID       uuid.UUID
	ConversationID   *uuid.UUID
	CartID           *uuid.UUID
	Status           string
	Currency         string `gorm:"default:ZMW"`
	SubtotalNgwee    int64
	DeliveryFeeNgwee int64
	TotalNgwee       int64
	Fulfilment       string
	Address          string
	Note             string
	IdempotencyKey   string
	BuyerTPIN        string `gorm:"column:buyer_tpin"`
	ZraReceiptNo     string `gorm:"column:zra_receipt_no"`
	ZraQR            string `gorm:"column:zra_qr"`
	StockReleased    bool
	PlacedAt         time.Time
}

// TableName sets the table for Order.
func (Order) TableName() string { return "orders" }

// OrderItem is one line of an order, with the name and price at the time.
type OrderItem struct {
	models.TenantBaseModel
	OrderID        uuid.UUID
	ProductID      uuid.UUID
	VariantID      *uuid.UUID
	Name           string
	Qty            int
	UnitPriceNgwee int64
	LineTotalNgwee int64
	UnspscCode     string `gorm:"column:unspsc_code"`
	TaxCategory    string
}

// TableName sets the table for OrderItem.
func (OrderItem) TableName() string { return "order_items" }

// OrderEvent records one status change.
type OrderEvent struct {
	models.TenantBaseModel
	OrderID    uuid.UUID
	FromStatus string
	ToStatus   string
	Actor      string
	Note       string
}

// TableName sets the table for OrderEvent.
func (OrderEvent) TableName() string { return "order_events" }

// Actors that change orders.
const (
	ActorCustomer = "customer"
	ActorSystem   = "system"
	ActorPayment  = "payment"
)

// ActorUser names a signed-in user as the actor.
func ActorUser(id uuid.UUID) string { return "user:" + id.String() }

// CartLine is one cart line priced now.
type CartLine struct {
	ID             uuid.UUID  `json:"id"`
	ProductID      uuid.UUID  `json:"product_id"`
	VariantID      *uuid.UUID `json:"variant_id"`
	Name           string     `json:"name"`
	Qty            int        `json:"qty"`
	UnitPriceNgwee int64      `json:"unit_price_ngwee"`
	LineTotalNgwee int64      `json:"line_total_ngwee"`
	Available      bool       `json:"available"` // still on sale
}

// CartView is a customer's open cart priced now.
type CartView struct {
	ID            uuid.UUID  `json:"id"`
	Items         []CartLine `json:"items"`
	SubtotalNgwee int64      `json:"subtotal_ngwee"`
	Fulfilment    string     `json:"fulfilment"`
	Address       string     `json:"address"`
}

// Empty reports whether the cart has nothing to order.
func (c CartView) Empty() bool { return len(c.Items) == 0 }

// Count is the number of units in the cart.
func (c CartView) Count() int {
	n := 0
	for _, it := range c.Items {
		n += it.Qty
	}
	return n
}

// PlaceRequest turns a customer's open cart into an order.
type PlaceRequest struct {
	CustomerID     uuid.UUID
	ConversationID *uuid.UUID
	CartID         uuid.UUID
	// IdempotencyKey makes placing the same order twice return the first one.
	IdempotencyKey string
	Note           string
}

// ItemDTO is an order line as the API returns it.
type ItemDTO struct {
	ProductID      uuid.UUID  `json:"product_id"`
	VariantID      *uuid.UUID `json:"variant_id"`
	Name           string     `json:"name"`
	Qty            int        `json:"qty"`
	UnitPriceNgwee int64      `json:"unit_price_ngwee"`
	LineTotalNgwee int64      `json:"line_total_ngwee"`
}

// EventDTO is a status change as the API returns it.
type EventDTO struct {
	From  string    `json:"from"`
	To    string    `json:"to"`
	Actor string    `json:"actor"`
	Note  string    `json:"note"`
	At    time.Time `json:"at"`
}

// OrderDTO is an order as the API returns it.
type OrderDTO struct {
	ID               uuid.UUID  `json:"id"`
	Number           int64      `json:"number"`
	Status           string     `json:"status"`
	CustomerID       uuid.UUID  `json:"customer_id"`
	CustomerName     string     `json:"customer_name"`
	CustomerWaID     string     `json:"customer_wa_id"`
	ConversationID   *uuid.UUID `json:"conversation_id"`
	Currency         string     `json:"currency"`
	SubtotalNgwee    int64      `json:"subtotal_ngwee"`
	DeliveryFeeNgwee int64      `json:"delivery_fee_ngwee"`
	TotalNgwee       int64      `json:"total_ngwee"`
	Total            string     `json:"total"`
	Fulfilment       string     `json:"fulfilment"`
	Address          string     `json:"address"`
	Note             string     `json:"note"`
	PlacedAt         time.Time  `json:"placed_at"`
	Items            []ItemDTO  `json:"items"`
	Events           []EventDTO `json:"events,omitempty"`
	NextStatuses     []string   `json:"next_statuses"`
}

// StatusRequest moves an order on from the dashboard.
type StatusRequest struct {
	Status string `json:"status"`
	Note   string `json:"note"`
}
