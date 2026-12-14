package orders

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/ChisomoM/kantemba360/backend/db"
	"github.com/ChisomoM/kantemba360/backend/global"
	"github.com/ChisomoM/kantemba360/backend/modules/catalog"
	"github.com/ChisomoM/kantemba360/backend/modules/conversations"
	"github.com/ChisomoM/kantemba360/backend/modules/sellerbot"
	"github.com/ChisomoM/kantemba360/backend/modules/shops"
	"github.com/ChisomoM/kantemba360/backend/modules/templates"
	"github.com/ChisomoM/kantemba360/backend/modules/usage"
	"github.com/ChisomoM/kantemba360/backend/pkg/channel"
	"github.com/ChisomoM/kantemba360/backend/pkg/queue"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Permissions this module adds to the RBAC catalogue.
var Permissions = []string{"orders.view", "orders.manage"}

// Errors callers can show.
var (
	ErrNotFound        = errors.New("order not found")
	ErrCartEmpty       = errors.New("the cart is empty")
	ErrCartClosed      = errors.New("this cart has already been ordered")
	ErrItemNotFound    = errors.New("that item isn't in the cart")
	ErrBadQty          = errors.New("quantity must be between 1 and 99")
	ErrNoFulfilment    = errors.New("choose pickup or delivery first")
	ErrBadFulfilment   = errors.New("the shop doesn't offer that")
	ErrAddressRequired = errors.New("a delivery address is required")
	ErrBadTransition   = errors.New("the order can't move to that status")
	ErrBadStatus       = errors.New("unknown status")
)

// OutOfStockError says an item can't be had in the quantity asked.
type OutOfStockError struct {
	Name      string
	Available int
}

func (e *OutOfStockError) Error() string {
	if e.Available <= 0 {
		return e.Name + " is out of stock"
	}
	return fmt.Sprintf("only %d of %s left", e.Available, e.Name)
}

// MaxQty is the most of one item a cart line can hold.
const MaxQty = 99

// StatusChangedJob tells the customer their order moved on.
type StatusChangedJob struct {
	TenantID string `json:"tenant_id"`
	OrderID  string `json:"order_id"`
	Status   string `json:"status"`
	Note     string `json:"note,omitempty"`
}

// Kind names the job in the queue.
func (StatusChangedJob) Kind() string { return "orders.status_changed" }

// Service manages carts and orders. Every call takes a tenant-scoped session.
type Service interface {
	Cart(db *gorm.DB, customerID uuid.UUID) (*CartView, error)
	AddItem(db *gorm.DB, customerID, productID uuid.UUID, variantID *uuid.UUID, qty int) (*CartView, error)
	SetQty(db *gorm.DB, customerID, itemID uuid.UUID, qty int) (*CartView, error)
	ClearCart(db *gorm.DB, customerID uuid.UUID) error
	SetFulfilment(db *gorm.DB, customerID uuid.UUID, method, address string) (*CartView, error)

	// Place turns the cart into an order, reserving stock. Placing with the
	// same idempotency key again returns the first order and created=false.
	Place(ctx context.Context, db *gorm.DB, req PlaceRequest) (order *OrderDTO, created bool, err error)
	// Move changes an order's status, inside db's transaction when it has one.
	Move(ctx context.Context, db *gorm.DB, orderID uuid.UUID, to, actor, note string) (*OrderDTO, error)

	List(db *gorm.DB, status string, limit, offset int) ([]OrderDTO, int64, error)
	Get(db *gorm.DB, id string) (*OrderDTO, error)
	Load(db *gorm.DB, id uuid.UUID) (*OrderDTO, error)
	CustomerOrders(db *gorm.DB, customerID uuid.UUID, limit int) ([]OrderDTO, error)
}

type service struct {
	app     *global.App
	catalog catalog.Service
	now     func() time.Time
}

// NewService creates the orders service.
func NewService(app *global.App, cat catalog.Service) Service {
	return &service{app: app, catalog: cat, now: time.Now}
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// ---- carts ----

// openCart returns the customer's open cart, creating one if needed. An
// expired cart is abandoned and a fresh one started.
func (s *service) openCart(tx *gorm.DB, customerID uuid.UUID) (*Cart, error) {
	now := s.now()
	var cart Cart
	err := tx.Where("customer_id = ? AND status = ?", customerID, CartOpen).First(&cart).Error
	if err == nil && cart.ExpiresAt.After(now) {
		return &cart, nil
	}
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	if err == nil { // expired
		if err := tx.Model(&Cart{}).Where("id = ?", cart.ID).Update("status", CartAbandoned).Error; err != nil {
			return nil, err
		}
	}
	cart = Cart{CustomerID: customerID, Status: CartOpen, ExpiresAt: now.Add(CartTTL)}
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&cart).Error; err != nil {
		return nil, err
	}
	if err := tx.Where("customer_id = ? AND status = ?", customerID, CartOpen).First(&cart).Error; err != nil {
		return nil, err
	}
	return &cart, nil
}

func (s *service) touch(tx *gorm.DB, cartID uuid.UUID) error {
	return tx.Model(&Cart{}).Where("id = ?", cartID).Update("expires_at", s.now().Add(CartTTL)).Error
}

func (s *service) view(tx *gorm.DB, cart *Cart) (*CartView, error) {
	var items []CartItem
	if err := tx.Where("cart_id = ?", cart.ID).Order("created_at").Find(&items).Error; err != nil {
		return nil, err
	}
	v := &CartView{ID: cart.ID, Items: []CartLine{}, Fulfilment: cart.Fulfilment, Address: cart.Address}
	for _, it := range items {
		line := CartLine{ID: it.ID, ProductID: it.ProductID, VariantID: it.VariantID, Qty: it.Qty, UnitPriceNgwee: it.UnitPriceNgwee}
		priced, err := s.catalog.Price(tx, it.ProductID, it.VariantID)
		switch {
		case err == nil:
			line.Name, line.UnitPriceNgwee, line.Available = priced.Name, priced.PriceNgwee, true
		case errors.Is(err, catalog.ErrNotFound), errors.Is(err, catalog.ErrVariantNotFound), errors.Is(err, catalog.ErrVariantNeeded):
			line.Name = s.lineName(tx, it)
		default:
			return nil, err
		}
		line.LineTotalNgwee = line.UnitPriceNgwee * int64(line.Qty)
		if line.Available {
			v.SubtotalNgwee += line.LineTotalNgwee
		}
		v.Items = append(v.Items, line)
	}
	return v, nil
}

// lineName names a cart line whose product is no longer on sale.
func (s *service) lineName(tx *gorm.DB, it CartItem) string {
	var name string
	tx.Unscoped().Model(&catalog.Product{}).Where("id = ?", it.ProductID).Pluck("name", &name)
	if name == "" {
		name = "An item"
	}
	return name
}

func (s *service) Cart(scoped *gorm.DB, customerID uuid.UUID) (*CartView, error) {
	var out *CartView
	err := scoped.Transaction(func(tx *gorm.DB) error {
		cart, err := s.openCart(tx, customerID)
		if err != nil {
			return err
		}
		out, err = s.view(tx, cart)
		return err
	})
	return out, err
}

// available returns how many units can be had now, or -1 for no limit.
func available(priced *catalog.Priced) int {
	if !priced.Product.TrackStock {
		return -1
	}
	if priced.Variant != nil {
		return priced.Variant.StockQty
	}
	return priced.Product.StockQty
}

func (s *service) AddItem(scoped *gorm.DB, customerID, productID uuid.UUID, variantID *uuid.UUID, qty int) (*CartView, error) {
	if qty < 1 || qty > MaxQty {
		return nil, ErrBadQty
	}
	var out *CartView
	err := scoped.Transaction(func(tx *gorm.DB) error {
		priced, err := s.catalog.Price(tx, productID, variantID)
		if err != nil {
			return err
		}
		cart, err := s.openCart(tx, customerID)
		if err != nil {
			return err
		}
		var line CartItem
		q := tx.Where("cart_id = ? AND product_id = ?", cart.ID, productID)
		if variantID == nil {
			q = q.Where("variant_id IS NULL")
		} else {
			q = q.Where("variant_id = ?", *variantID)
		}
		err = q.First(&line).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		want := qty
		if err == nil {
			want += line.Qty
		}
		if want > MaxQty {
			return ErrBadQty
		}
		if n := available(priced); n >= 0 && want > n {
			return &OutOfStockError{Name: priced.Name, Available: n}
		}
		if line.ID == uuid.Nil {
			line = CartItem{CartID: cart.ID, ProductID: productID, VariantID: variantID, Qty: want, UnitPriceNgwee: priced.PriceNgwee}
			if err := tx.Create(&line).Error; err != nil {
				return err
			}
		} else if err := tx.Model(&CartItem{}).Where("id = ?", line.ID).Updates(map[string]any{
			"qty": want, "unit_price_ngwee": priced.PriceNgwee,
		}).Error; err != nil {
			return err
		}
		if err := s.touch(tx, cart.ID); err != nil {
			return err
		}
		out, err = s.view(tx, cart)
		return err
	})
	return out, err
}

// SetQty changes a line's quantity; 0 removes it.
func (s *service) SetQty(scoped *gorm.DB, customerID, itemID uuid.UUID, qty int) (*CartView, error) {
	if qty < 0 || qty > MaxQty {
		return nil, ErrBadQty
	}
	var out *CartView
	err := scoped.Transaction(func(tx *gorm.DB) error {
		cart, err := s.openCart(tx, customerID)
		if err != nil {
			return err
		}
		var line CartItem
		if err := tx.First(&line, "id = ? AND cart_id = ?", itemID, cart.ID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrItemNotFound
			}
			return err
		}
		if qty == 0 {
			err = tx.Where("id = ?", line.ID).Delete(&CartItem{}).Error
		} else {
			priced, perr := s.catalog.Price(tx, line.ProductID, line.VariantID)
			if perr != nil {
				return perr
			}
			if n := available(priced); n >= 0 && qty > n {
				return &OutOfStockError{Name: priced.Name, Available: n}
			}
			err = tx.Model(&CartItem{}).Where("id = ?", line.ID).Update("qty", qty).Error
		}
		if err != nil {
			return err
		}
		out, err = s.view(tx, cart)
		return err
	})
	return out, err
}

func (s *service) ClearCart(scoped *gorm.DB, customerID uuid.UUID) error {
	return scoped.Transaction(func(tx *gorm.DB) error {
		cart, err := s.openCart(tx, customerID)
		if err != nil {
			return err
		}
		if err := tx.Where("cart_id = ?", cart.ID).Delete(&CartItem{}).Error; err != nil {
			return err
		}
		return tx.Model(&Cart{}).Where("id = ?", cart.ID).Updates(map[string]any{"fulfilment": "", "address": ""}).Error
	})
}

func (s *service) SetFulfilment(scoped *gorm.DB, customerID uuid.UUID, method, address string) (*CartView, error) {
	address = strings.TrimSpace(address)
	var out *CartView
	err := scoped.Transaction(func(tx *gorm.DB) error {
		shop, err := shops.Current(tx)
		if err != nil {
			return err
		}
		if !shop.Options().Allows(method) {
			return ErrBadFulfilment
		}
		if method == FulfilPickup {
			address = ""
		}
		cart, err := s.openCart(tx, customerID)
		if err != nil {
			return err
		}
		if err := tx.Model(&Cart{}).Where("id = ?", cart.ID).Updates(map[string]any{
			"fulfilment": method, "address": address,
		}).Error; err != nil {
			return err
		}
		cart.Fulfilment, cart.Address = method, address
		out, err = s.view(tx, cart)
		return err
	})
	return out, err
}

// ---- orders ----

func (s *service) Place(ctx context.Context, scoped *gorm.DB, req PlaceRequest) (*OrderDTO, bool, error) {
	if req.IdempotencyKey == "" {
		req.IdempotencyKey = "cart:" + req.CartID.String()
	}
	var orderID uuid.UUID
	created := false
	err := scoped.Transaction(func(tx *gorm.DB) error {
		var existing Order
		err := tx.Where("idempotency_key = ?", req.IdempotencyKey).First(&existing).Error
		if err == nil {
			orderID = existing.ID
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		var cart Cart
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&cart, "id = ? AND customer_id = ?", req.CartID, req.CustomerID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrCartEmpty
			}
			return err
		}
		if cart.Status != CartOpen {
			// A second confirm of the same cart: return the order it made.
			if err := tx.Where("cart_id = ?", cart.ID).First(&existing).Error; err == nil {
				orderID = existing.ID
				return nil
			}
			return ErrCartClosed
		}
		shop, err := shops.Current(tx)
		if err != nil {
			return err
		}
		opts := shop.Options()
		if cart.Fulfilment == "" {
			return ErrNoFulfilment
		}
		if !opts.Allows(cart.Fulfilment) {
			return ErrBadFulfilment
		}
		if cart.Fulfilment == FulfilDelivery && strings.TrimSpace(cart.Address) == "" {
			return ErrAddressRequired
		}
		var items []CartItem
		if err := tx.Where("cart_id = ?", cart.ID).Order("created_at").Find(&items).Error; err != nil {
			return err
		}
		if len(items) == 0 {
			return ErrCartEmpty
		}
		tenantID := db.TenantOf(tx)
		order := Order{
			CustomerID: req.CustomerID, ConversationID: req.ConversationID, CartID: &cart.ID,
			Status: StatusAwaitingPayment, Currency: shop.Currency, Fulfilment: cart.Fulfilment,
			Address: cart.Address, Note: strings.TrimSpace(req.Note), IdempotencyKey: req.IdempotencyKey,
			PlacedAt: s.now(),
		}
		var lines []OrderItem
		for _, it := range items {
			priced, err := s.catalog.Price(tx, it.ProductID, it.VariantID)
			if err != nil {
				if errors.Is(err, catalog.ErrNotFound) || errors.Is(err, catalog.ErrVariantNotFound) || errors.Is(err, catalog.ErrVariantNeeded) {
					return &OutOfStockError{Name: s.lineName(tx, it)}
				}
				return err
			}
			if err := s.reserve(tx, tenantID, priced, it.Qty); err != nil {
				return err
			}
			line := OrderItem{
				ProductID: it.ProductID, VariantID: it.VariantID, Name: priced.Name, Qty: it.Qty,
				UnitPriceNgwee: priced.PriceNgwee, LineTotalNgwee: priced.PriceNgwee * int64(it.Qty),
				UnspscCode: priced.Product.UnspscCode, TaxCategory: priced.Product.TaxCategory,
			}
			order.SubtotalNgwee += line.LineTotalNgwee
			lines = append(lines, line)
		}
		if order.Fulfilment == FulfilDelivery {
			order.DeliveryFeeNgwee = opts.DeliveryFeeNgwee
		}
		order.TotalNgwee = order.SubtotalNgwee + order.DeliveryFeeNgwee
		if err := tx.Raw(`
			INSERT INTO order_counters (tenant_id, last_number) VALUES (?, 1)
			ON CONFLICT (tenant_id) DO UPDATE SET last_number = order_counters.last_number + 1
			RETURNING last_number`, tenantID).Scan(&order.Number).Error; err != nil {
			return err
		}
		if err := tx.Create(&order).Error; err != nil {
			return err
		}
		for i := range lines {
			lines[i].OrderID = order.ID
		}
		if err := tx.Create(&lines).Error; err != nil {
			return err
		}
		if err := tx.Create(&OrderEvent{OrderID: order.ID, ToStatus: order.Status, Actor: ActorCustomer, Note: "placed"}).Error; err != nil {
			return err
		}
		if err := tx.Model(&Cart{}).Where("id = ?", cart.ID).Update("status", CartOrdered).Error; err != nil {
			return err
		}
		orderID, created = order.ID, true
		if err := usage.Add(tx, tenantID, usage.OrdersPlaced, 1); err != nil {
			s.app.Logger.Warnw("count order", "tenant_id", tenantID, "error", err)
		}
		return s.notifySeller(ctx, tx, tenantID, order.ID)
	})
	if err != nil {
		if isUniqueViolation(err) { // another worker placed it first
			var o Order
			if e := scoped.Where("idempotency_key = ?", req.IdempotencyKey).First(&o).Error; e == nil {
				dto, e := s.Load(scoped, o.ID)
				return dto, false, e
			}
		}
		return nil, false, err
	}
	dto, err := s.Load(scoped, orderID)
	return dto, created, err
}

// reserve takes stock for an order line, failing if there isn't enough.
func (s *service) reserve(tx *gorm.DB, tenantID string, priced *catalog.Priced, qty int) error {
	if !priced.Product.TrackStock {
		return nil
	}
	var res *gorm.DB
	if priced.Variant != nil {
		res = tx.Exec(`UPDATE product_variants SET stock_qty = stock_qty - ?, updated_at = now()
			WHERE id = ? AND tenant_id = ? AND stock_qty >= ?`, qty, priced.Variant.ID, tenantID, qty)
	} else {
		res = tx.Exec(`UPDATE products SET stock_qty = stock_qty - ?, updated_at = now()
			WHERE id = ? AND tenant_id = ? AND stock_qty >= ?`, qty, priced.Product.ID, tenantID, qty)
	}
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return &OutOfStockError{Name: priced.Name, Available: available(priced)}
	}
	return nil
}

// release puts a cancelled order's stock back, once.
func (s *service) release(tx *gorm.DB, tenantID string, order *Order) error {
	res := tx.Exec(`UPDATE orders SET stock_released = true WHERE id = ? AND tenant_id = ? AND NOT stock_released`, order.ID, tenantID)
	if res.Error != nil || res.RowsAffected == 0 {
		return res.Error
	}
	var items []OrderItem
	if err := tx.Where("order_id = ?", order.ID).Find(&items).Error; err != nil {
		return err
	}
	for _, it := range items {
		var err error
		if it.VariantID != nil {
			err = tx.Exec(`UPDATE product_variants v SET stock_qty = v.stock_qty + ?, updated_at = now()
				FROM products p WHERE v.id = ? AND v.tenant_id = ? AND p.id = v.product_id AND p.track_stock`,
				it.Qty, *it.VariantID, tenantID).Error
		} else {
			err = tx.Exec(`UPDATE products SET stock_qty = stock_qty + ?, updated_at = now()
				WHERE id = ? AND tenant_id = ? AND track_stock`, it.Qty, it.ProductID, tenantID).Error
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *service) notifySeller(ctx context.Context, tx *gorm.DB, tenantID string, orderID uuid.UUID) error {
	o, err := s.Load(tx, orderID)
	if err != nil {
		return err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "New order #%d from %s", o.Number, o.CustomerName)
	if o.CustomerWaID != "" {
		fmt.Fprintf(&b, " (+%s)", o.CustomerWaID)
	}
	b.WriteString(":\n")
	for _, it := range o.Items {
		fmt.Fprintf(&b, "%d x %s  %s\n", it.Qty, it.Name, catalog.Format(it.LineTotalNgwee))
	}
	if o.DeliveryFeeNgwee > 0 {
		fmt.Fprintf(&b, "Delivery  %s\n", catalog.Format(o.DeliveryFeeNgwee))
	}
	fmt.Fprintf(&b, "Total %s, %s", o.Total, o.Fulfilment)
	if o.Address != "" {
		fmt.Fprintf(&b, " to %s", o.Address)
	}
	buttons := sellerbot.OrderButtons(tenantID, orderID.String())
	shopName := ""
	if shop, err := shops.Current(tx); err == nil {
		shopName = shop.DisplayName
	}
	customer := o.CustomerName
	if customer == "" {
		customer = "+" + o.CustomerWaID
	}
	return sellerbot.NotifyOwnersOr(ctx, s.app, tx, tenantID, channel.OutboundMessage{
		Type: channel.TypeButtons, Text: truncate(b.String(), channel.MaxInteractiveTx), Buttons: buttons,
	}, templates.New(templates.OwnerNewOrder, buttonIDs(buttons), strconv.FormatInt(o.Number, 10), shopName, customer, o.Total))
}

// buttonIDs lists the ids of buttons, to use as a template's button payloads.
func buttonIDs(bs []channel.Button) []string {
	ids := make([]string, len(bs))
	for i, b := range bs {
		ids[i] = b.ID
	}
	return ids
}

func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

func (s *service) Move(ctx context.Context, scoped *gorm.DB, orderID uuid.UUID, to, actor, note string) (*OrderDTO, error) {
	if _, ok := transitions[to]; !ok && to != StatusCompleted && to != StatusCancelled {
		return nil, ErrBadStatus
	}
	err := scoped.Transaction(func(tx *gorm.DB) error {
		var o Order
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&o, "id = ?", orderID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return err
		}
		if o.Status == to {
			return nil // already there; a repeated callback or click changes nothing
		}
		if !CanMove(o.Status, to) {
			return fmt.Errorf("%w: %s to %s", ErrBadTransition, o.Status, to)
		}
		tenantID := db.TenantOf(tx)
		if err := tx.Model(&Order{}).Where("id = ?", o.ID).Update("status", to).Error; err != nil {
			return err
		}
		if err := tx.Create(&OrderEvent{OrderID: o.ID, FromStatus: o.Status, ToStatus: to, Actor: actor, Note: strings.TrimSpace(note)}).Error; err != nil {
			return err
		}
		if to == StatusCancelled {
			if err := s.release(tx, tenantID, &o); err != nil {
				return err
			}
		}
		if actor == ActorCustomer || o.ConversationID == nil {
			return nil
		}
		return s.app.Queue.EnqueueTx(ctx, tx, StatusChangedJob{
			TenantID: tenantID, OrderID: o.ID.String(), Status: to, Note: strings.TrimSpace(note),
		}, &queue.Options{MaxAttempts: 5})
	})
	if err != nil {
		return nil, err
	}
	return s.Load(scoped, orderID)
}

// ---- reading ----

func (s *service) List(scoped *gorm.DB, status string, limit, offset int) ([]OrderDTO, int64, error) {
	q := scoped.Model(&Order{})
	if status != "" {
		statuses := strings.Split(status, ",")
		for _, st := range statuses {
			if _, ok := transitions[st]; !ok && st != StatusCompleted && st != StatusCancelled {
				return nil, 0, ErrBadStatus
			}
		}
		q = q.Where("status IN ?", statuses)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var list []Order
	if err := q.Order("placed_at DESC").Offset(max(offset, 0)).Limit(limit).Find(&list).Error; err != nil {
		return nil, 0, err
	}
	out, err := s.toDTOs(scoped, list, false)
	return out, total, err
}

func (s *service) Get(scoped *gorm.DB, id string) (*OrderDTO, error) {
	oid, err := uuid.Parse(id)
	if err != nil {
		return nil, ErrNotFound
	}
	return s.Load(scoped, oid)
}

func (s *service) Load(scoped *gorm.DB, id uuid.UUID) (*OrderDTO, error) {
	var o Order
	if err := scoped.First(&o, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	out, err := s.toDTOs(scoped, []Order{o}, true)
	if err != nil {
		return nil, err
	}
	return &out[0], nil
}

func (s *service) CustomerOrders(scoped *gorm.DB, customerID uuid.UUID, limit int) ([]OrderDTO, error) {
	if limit <= 0 {
		limit = 5
	}
	var list []Order
	if err := scoped.Where("customer_id = ?", customerID).Order("placed_at DESC").Limit(limit).Find(&list).Error; err != nil {
		return nil, err
	}
	return s.toDTOs(scoped, list, false)
}

func (s *service) toDTOs(scoped *gorm.DB, list []Order, withEvents bool) ([]OrderDTO, error) {
	out := make([]OrderDTO, 0, len(list))
	if len(list) == 0 {
		return out, nil
	}
	ids := make([]uuid.UUID, len(list))
	custIDs := make([]uuid.UUID, len(list))
	for i, o := range list {
		ids[i], custIDs[i] = o.ID, o.CustomerID
	}
	var items []OrderItem
	if err := scoped.Where("order_id IN ?", ids).Order("created_at").Find(&items).Error; err != nil {
		return nil, err
	}
	var customers []conversations.Customer
	if err := scoped.Where("id IN ?", custIDs).Find(&customers).Error; err != nil {
		return nil, err
	}
	var events []OrderEvent
	if withEvents {
		if err := scoped.Where("order_id IN ?", ids).Order("created_at").Find(&events).Error; err != nil {
			return nil, err
		}
	}
	itemsBy := map[uuid.UUID][]ItemDTO{}
	for _, it := range items {
		itemsBy[it.OrderID] = append(itemsBy[it.OrderID], ItemDTO{
			ProductID: it.ProductID, VariantID: it.VariantID, Name: it.Name, Qty: it.Qty,
			UnitPriceNgwee: it.UnitPriceNgwee, LineTotalNgwee: it.LineTotalNgwee,
		})
	}
	custBy := map[uuid.UUID]conversations.Customer{}
	for _, c := range customers {
		custBy[c.ID] = c
	}
	eventsBy := map[uuid.UUID][]EventDTO{}
	for _, e := range events {
		eventsBy[e.OrderID] = append(eventsBy[e.OrderID], EventDTO{From: e.FromStatus, To: e.ToStatus, Actor: e.Actor, Note: e.Note, At: e.CreatedAt})
	}
	for _, o := range list {
		c := custBy[o.CustomerID]
		next := transitions[o.Status]
		if next == nil {
			next = []string{}
		}
		d := OrderDTO{
			ID: o.ID, Number: o.Number, Status: o.Status, CustomerID: o.CustomerID,
			CustomerName: c.Name, CustomerWaID: c.WaID, ConversationID: o.ConversationID,
			Currency: o.Currency, SubtotalNgwee: o.SubtotalNgwee, DeliveryFeeNgwee: o.DeliveryFeeNgwee,
			TotalNgwee: o.TotalNgwee, Total: catalog.Format(o.TotalNgwee), Fulfilment: o.Fulfilment,
			Address: o.Address, Note: o.Note, PlacedAt: o.PlacedAt, Items: itemsBy[o.ID],
			Events: eventsBy[o.ID], NextStatuses: next,
		}
		if d.Items == nil {
			d.Items = []ItemDTO{}
		}
		if d.CustomerName == "" {
			d.CustomerName = "a customer"
		}
		out = append(out, d)
	}
	return out, nil
}
