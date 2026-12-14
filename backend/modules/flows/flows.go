// Package flows is the fixed, button-driven ordering flow in WhatsApp:
// browse categories, see a product, add to cart, choose pickup or delivery,
// confirm. It needs no AI. When an assistant is set, free text that isn't
// a command goes to it (assistant.go), and it works through the same
// catalogue, cart and order services.
package flows

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/ChisomoM/kantemba360/backend/modules/catalog"
	"github.com/ChisomoM/kantemba360/backend/modules/conversations"
	"github.com/ChisomoM/kantemba360/backend/modules/orders"
	"github.com/ChisomoM/kantemba360/backend/modules/payments"
	"github.com/ChisomoM/kantemba360/backend/modules/shops"
	"github.com/ChisomoM/kantemba360/backend/pkg/channel"
	"github.com/ChisomoM/kantemba360/backend/pkg/llm"

	"github.com/google/uuid"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

// Flow answers customers with menus and buttons.
type Flow struct {
	catalog  catalog.Service
	orders   orders.Service
	payments payments.Service
	ai       llm.Agent // nil: free text gets the menu
	log      *zap.SugaredLogger
	limits   Limits
}

// New creates the ordering flow. pay may be nil, and then orders are
// placed without asking for payment.
func New(cat catalog.Service, ord orders.Service, pay payments.Service) *Flow {
	return &Flow{catalog: cat, orders: ord, payments: pay}
}

// state is what the flow remembers between messages (conversations.state).
type state struct {
	// Await is "address" while waiting for a typed address, and
	// "momo:<order id>" while waiting for a mobile money number.
	Await string `json:"await,omitempty"`
}

// pageSize leaves room for a "More" row in a list of ten.
const pageSize = 9

// Respond implements conversations.Responder.
func (f *Flow) Respond(ctx context.Context, tx *gorm.DB, turn conversations.Turn) ([]channel.OutboundMessage, error) {
	shop, err := shops.Current(tx)
	if err != nil {
		return nil, fmt.Errorf("load shop: %w", err)
	}
	t := &run{f: f, ctx: ctx, tx: tx, turn: turn, shop: shop}
	_ = json.Unmarshal([]byte(turn.Conversation.State), &t.state)

	in := turn.In
	switch in.Type {
	case channel.TypeReaction:
		return nil, nil
	case channel.TypeReply:
		if in.Reply != nil {
			return t.action(in.Reply.ID)
		}
		return t.menu("")
	case channel.TypeText:
		return t.text(strings.TrimSpace(in.Text))
	case channel.TypeLocation:
		if t.state.Await == "address" && in.Location != nil {
			addr := in.Location.Address
			if addr == "" {
				addr = in.Location.Name
			}
			if addr == "" {
				addr = fmt.Sprintf("Pin at %.5f, %.5f", in.Location.Latitude, in.Location.Longitude)
			}
			return t.address(addr)
		}
	}
	if in.Type == channel.TypeAudio {
		return t.menu("Sorry, I can't listen to voice notes yet. Please type your message.")
	}
	return t.menu("I can only read text and button taps for now.")
}

// run is one turn of the flow.
type run struct {
	f     *Flow
	ctx   context.Context
	tx    *gorm.DB
	turn  conversations.Turn
	shop  *shops.Shop
	state state
}

func (t *run) customerID() uuid.UUID { return t.turn.Customer.ID }

func (t *run) setState(st state) error {
	b, _ := json.Marshal(st)
	t.state = st
	return conversations.SetState(t.tx, t.turn.Conversation.ID, string(b))
}

func (t *run) text(text string) ([]channel.OutboundMessage, error) {
	lower := strings.ToLower(strings.Trim(text, " .!?"))
	switch lower {
	case "menu", "hi", "hello", "hey", "start", "muli shani", "mwapoleni", "muli bwanji":
		return t.menu("")
	case "cart", "basket", "my cart":
		return t.action("k")
	case "orders", "my orders", "order status":
		return t.action("o")
	case "browse", "shop", "products":
		return t.action("b")
	case "help", "human", "agent", "talk to us":
		return t.action("h")
	}
	if t.state.Await == "address" && text != "" {
		return t.address(text)
	}
	if id, ok := strings.CutPrefix(t.state.Await, "momo:"); ok && text != "" {
		return t.payWith(id, text)
	}
	if t.f.ai != nil && text != "" {
		return t.assist(text)
	}
	return t.menu("")
}

// action handles a button or list tap. ids look like "p:<product id>".
func (t *run) action(id string) ([]channel.OutboundMessage, error) {
	parts := strings.Split(id, ":")
	arg := func(i int) string {
		if i < len(parts) {
			return parts[i]
		}
		return ""
	}
	page := func(i int) int {
		n, _ := strconv.Atoi(arg(i))
		return max(n, 0)
	}
	switch parts[0] {
	case "m":
		return t.menu("")
	case "b":
		return t.browse(page(1))
	case "c":
		return t.category(arg(1), page(2))
	case "p":
		return t.product(arg(1))
	case "v":
		return t.variants(arg(1))
	case "a":
		return t.add(arg(1), arg(2))
	case "k":
		return t.cart("")
	case "kr":
		return t.editCart()
	case "r":
		return t.remove(arg(1))
	case "kc":
		if err := t.f.orders.ClearCart(t.tx, t.customerID()); err != nil {
			return nil, err
		}
		return t.menu("Your cart is now empty.")
	case "ko":
		return t.checkout()
	case "f":
		return t.fulfil(arg(1))
	case "y":
		return t.confirm(arg(1))
	case "o":
		return t.myOrders()
	case "h":
		return t.human()
	case payments.ReplyRetry:
		return t.retryPayment(arg(1))
	case payments.ReplyNumber:
		return t.askNumber(arg(1))
	case payments.ReplyCancel:
		return t.cancelUnpaid(arg(1))
	}
	return t.menu("")
}

// ---- messages ----

func buttons(text string, bs ...channel.Button) channel.OutboundMessage {
	return channel.OutboundMessage{Type: channel.TypeButtons, Text: clip(text, channel.MaxInteractiveTx), Buttons: bs}
}

func btn(id, title string) channel.Button {
	return channel.Button{ID: id, Title: clip(title, channel.MaxButtonTitle)}
}

func list(text, button string, rows []channel.ListRow) channel.OutboundMessage {
	return channel.OutboundMessage{Type: channel.TypeList, Text: clip(text, channel.MaxInteractiveTx), List: &channel.List{
		Button: clip(button, channel.MaxListButton), Sections: []channel.ListSection{{Rows: rows}},
	}}
}

func row(id, title, desc string) channel.ListRow {
	return channel.ListRow{ID: id, Title: clip(title, channel.MaxListRowTitle), Description: clip(desc, channel.MaxRowDesc)}
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

func one(m channel.OutboundMessage) []channel.OutboundMessage { return []channel.OutboundMessage{m} }

func (t *run) menu(lead string) ([]channel.OutboundMessage, error) {
	if err := t.clearAwait(); err != nil {
		return nil, err
	}
	var b strings.Builder
	if lead != "" {
		b.WriteString(lead + "\n\n")
	}
	name := t.turn.Customer.Name
	if name != "" {
		fmt.Fprintf(&b, "Hi %s, welcome to %s.", firstWord(name), t.shop.DisplayName)
	} else {
		fmt.Fprintf(&b, "Welcome to %s.", t.shop.DisplayName)
	}
	cart, err := t.f.orders.Cart(t.tx, t.customerID())
	if err != nil {
		return nil, err
	}
	if n := cart.Count(); n > 0 {
		fmt.Fprintf(&b, " You have %d %s in your cart.", n, plural(n, "item", "items"))
	}
	if !t.shop.AcceptingOrders {
		b.WriteString("\n\n" + t.shop.DisplayName + " isn't taking orders right now, but you can still look around.")
	}
	b.WriteString("\n\nWhat would you like to do? You can also send *orders* to see your orders.")
	return one(buttons(b.String(), btn("b", "Browse"), btn("k", "My cart"), btn("h", "Talk to us"))), nil
}

func (t *run) clearAwait() error {
	if t.state.Await == "" {
		return nil
	}
	return t.setState(state{})
}

func firstWord(s string) string {
	if f := strings.Fields(s); len(f) > 0 {
		return f[0]
	}
	return s
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// ---- browsing ----

func (t *run) browse(pg int) ([]channel.OutboundMessage, error) {
	cats, err := t.f.catalog.Categories(t.tx, true)
	if err != nil {
		return nil, err
	}
	var rows []channel.ListRow
	for _, c := range cats {
		if c.Products > 0 {
			rows = append(rows, row("c:"+c.ID.String()+":0", c.Name, fmt.Sprintf("%d %s", c.Products, plural(int(c.Products), "item", "items"))))
		}
	}
	_, loose, err := t.f.catalog.Products(t.tx, catalog.ProductFilter{CategoryID: "none", ActiveOnly: true, Limit: 1})
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return t.category("all", 0)
	}
	if loose > 0 {
		rows = append(rows, row("c:none:0", "Other", fmt.Sprintf("%d %s", loose, plural(int(loose), "item", "items"))))
	}
	rows, more := pageRows(rows, pg)
	if more {
		rows = append(rows, row(fmt.Sprintf("b:%d", pg+1), "More categories", ""))
	}
	return one(list("What are you looking for?", "Categories", rows)), nil
}

// pageRows cuts rows to one page and says whether more follow.
func pageRows(rows []channel.ListRow, pg int) ([]channel.ListRow, bool) {
	start := pg * pageSize
	if start >= len(rows) {
		start = 0
	}
	end := min(start+pageSize, len(rows))
	// Ten rows fit exactly when this is the last page.
	if len(rows)-start == channel.MaxListRows {
		return rows[start:], false
	}
	return rows[start:end], end < len(rows)
}

func (t *run) category(cat string, pg int) ([]channel.OutboundMessage, error) {
	filter := catalog.ProductFilter{ActiveOnly: true, Offset: pg * pageSize, Limit: channel.MaxListRows}
	switch cat {
	case "all":
	case "none":
		filter.CategoryID = "none"
	default:
		if _, err := uuid.Parse(cat); err != nil {
			return t.menu("")
		}
		filter.CategoryID = cat
	}
	products, total, err := t.f.catalog.Products(t.tx, filter)
	if errors.Is(err, catalog.ErrBadCategory) {
		return t.browse(0)
	}
	if err != nil {
		return nil, err
	}
	if total == 0 {
		return one(buttons(t.shop.DisplayName+" hasn't added any products yet. Please check back soon.", btn("h", "Talk to us"))), nil
	}
	if len(products) == 0 && pg > 0 {
		return t.category(cat, 0)
	}
	var rows []channel.ListRow
	for _, p := range products {
		desc := p.Price
		if !p.InStock() {
			desc += ", out of stock"
		}
		rows = append(rows, row("p:"+p.ID.String(), p.Name, desc))
	}
	// Ten rows fit when they are the last ten; otherwise keep nine and add "More".
	if len(rows) > pageSize && total-int64(filter.Offset) > int64(channel.MaxListRows) {
		rows = rows[:pageSize]
		rows = append(rows, row(fmt.Sprintf("c:%s:%d", cat, pg+1), "More products", ""))
	}
	return one(list("Tap a product to see it.", "Products", rows)), nil
}

func (t *run) product(id string) ([]channel.OutboundMessage, error) {
	p, err := t.f.catalog.Product(t.tx, id)
	if errors.Is(err, catalog.ErrNotFound) || (err == nil && !p.IsActive) {
		return t.menu("Sorry, that product isn't available any more.")
	}
	if err != nil {
		return nil, err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "*%s*\n%s", p.Name, priceRange(p))
	if p.Description != "" {
		b.WriteString("\n\n" + p.Description)
	}
	back := btn("b", "Back")
	if p.CategoryID != nil {
		back = btn("c:"+p.CategoryID.String()+":0", "Back")
	}
	var msg channel.OutboundMessage
	switch {
	case !p.InStock():
		b.WriteString("\n\nSorry, this is out of stock right now.")
		msg = buttons(b.String(), back, btn("k", "My cart"))
	case len(activeVariants(p)) > 0:
		msg = buttons(b.String(), btn("v:"+p.ID.String(), "Choose option"), back, btn("k", "My cart"))
	default:
		msg = buttons(b.String(), btn("a:"+p.ID.String(), "Add to cart"), back, btn("k", "My cart"))
	}
	if len(p.Images) > 0 {
		msg.Image = &channel.Image{Link: p.Images[0].URL}
	}
	return one(msg), nil
}

func activeVariants(p *catalog.ProductDTO) []catalog.VariantDTO {
	var out []catalog.VariantDTO
	for _, v := range p.Variants {
		if v.IsActive {
			out = append(out, v)
		}
	}
	return out
}

func priceRange(p *catalog.ProductDTO) string {
	vs := activeVariants(p)
	if len(vs) == 0 {
		return p.Price
	}
	lo, hi := vs[0].PriceNgwee, vs[0].PriceNgwee
	for _, v := range vs {
		lo, hi = min(lo, v.PriceNgwee), max(hi, v.PriceNgwee)
	}
	if lo == hi {
		return catalog.Format(lo)
	}
	return catalog.Format(lo) + " to " + catalog.Format(hi)
}

func (t *run) variants(id string) ([]channel.OutboundMessage, error) {
	p, err := t.f.catalog.Product(t.tx, id)
	if errors.Is(err, catalog.ErrNotFound) || (err == nil && !p.IsActive) {
		return t.menu("Sorry, that product isn't available any more.")
	}
	if err != nil {
		return nil, err
	}
	var rows []channel.ListRow
	for _, v := range activeVariants(p) {
		desc := catalog.Format(v.PriceNgwee)
		if p.TrackStock && v.StockQty <= 0 {
			desc += ", out of stock"
		}
		rows = append(rows, row("a:"+p.ID.String()+":"+v.ID.String(), v.Name, desc))
	}
	if len(rows) == 0 {
		return t.product(id)
	}
	if len(rows) > channel.MaxListRows {
		rows = rows[:channel.MaxListRows]
	}
	return one(list("Which "+p.Name+" would you like?", "Options", rows)), nil
}

// ---- cart ----

func (t *run) add(productID, variantID string) ([]channel.OutboundMessage, error) {
	pid, err := uuid.Parse(productID)
	if err != nil {
		return t.menu("")
	}
	var vid *uuid.UUID
	if variantID != "" {
		v, err := uuid.Parse(variantID)
		if err != nil {
			return t.menu("")
		}
		vid = &v
	}
	cart, err := t.f.orders.AddItem(t.tx, t.customerID(), pid, vid, 1)
	var oos *orders.OutOfStockError
	switch {
	case errors.As(err, &oos):
		return one(buttons("Sorry, "+oos.Error()+".", btn("b", "Keep shopping"), btn("k", "My cart"))), nil
	case errors.Is(err, catalog.ErrVariantNeeded):
		return t.variants(productID)
	case errors.Is(err, catalog.ErrNotFound), errors.Is(err, catalog.ErrVariantNotFound):
		return t.menu("Sorry, that product isn't available any more.")
	case errors.Is(err, orders.ErrBadQty):
		return one(buttons(fmt.Sprintf("You can order up to %d of one item at a time.", orders.MaxQty), btn("k", "My cart"))), nil
	case err != nil:
		return nil, err
	}
	name := "it"
	for _, it := range cart.Items {
		if it.ProductID == pid && sameVariant(it.VariantID, vid) {
			name = it.Name
		}
	}
	addOne := "a:" + productID
	if variantID != "" {
		addOne += ":" + variantID
	}
	n := cart.Count()
	text := fmt.Sprintf("Added %s. Your cart has %d %s, %s.", name, n, plural(n, "item", "items"), catalog.Format(cart.SubtotalNgwee))
	return one(buttons(text, btn("ko", "Checkout"), btn(addOne, "Add one more"), btn("b", "Keep shopping"))), nil
}

func sameVariant(a, b *uuid.UUID) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func cartLines(cart *orders.CartView) string {
	var b strings.Builder
	for _, it := range cart.Items {
		if it.Available {
			fmt.Fprintf(&b, "%d x %s  %s\n", it.Qty, it.Name, catalog.Format(it.LineTotalNgwee))
		} else {
			fmt.Fprintf(&b, "%d x %s  (no longer available)\n", it.Qty, it.Name)
		}
	}
	return b.String()
}

func unavailable(cart *orders.CartView) bool {
	for _, it := range cart.Items {
		if !it.Available {
			return true
		}
	}
	return false
}

func (t *run) cart(lead string) ([]channel.OutboundMessage, error) {
	if err := t.clearAwait(); err != nil {
		return nil, err
	}
	cart, err := t.f.orders.Cart(t.tx, t.customerID())
	if err != nil {
		return nil, err
	}
	prefix := ""
	if lead != "" {
		prefix = lead + "\n\n"
	}
	if cart.Empty() {
		return one(buttons(prefix+"Your cart is empty.", btn("b", "Browse"))), nil
	}
	text := prefix + "*Your cart*\n" + cartLines(cart) + "\nTotal " + catalog.Format(cart.SubtotalNgwee)
	return one(buttons(text, btn("ko", "Checkout"), btn("b", "Keep shopping"), btn("kr", "Edit cart"))), nil
}

func (t *run) editCart() ([]channel.OutboundMessage, error) {
	cart, err := t.f.orders.Cart(t.tx, t.customerID())
	if err != nil {
		return nil, err
	}
	if cart.Empty() {
		return t.cart("")
	}
	var rows []channel.ListRow
	for _, it := range cart.Items {
		if len(rows) == channel.MaxListRows-1 {
			break
		}
		desc := "Take one off"
		if it.Qty == 1 {
			desc = "Remove it"
		}
		rows = append(rows, row("r:"+it.ID.String(), fmt.Sprintf("%d x %s", it.Qty, it.Name), desc))
	}
	rows = append(rows, row("kc", "Empty the cart", "Remove everything"))
	return one(list("What would you like to change?", "Change cart", rows)), nil
}

// remove takes one unit off a cart line.
func (t *run) remove(itemID string) ([]channel.OutboundMessage, error) {
	id, err := uuid.Parse(itemID)
	if err != nil {
		return t.cart("")
	}
	cart, err := t.f.orders.Cart(t.tx, t.customerID())
	if err != nil {
		return nil, err
	}
	for _, it := range cart.Items {
		if it.ID == id {
			if _, err := t.f.orders.SetQty(t.tx, t.customerID(), id, it.Qty-1); err != nil {
				var oos *orders.OutOfStockError
				if !errors.As(err, &oos) && !errors.Is(err, catalog.ErrNotFound) && !errors.Is(err, catalog.ErrVariantNotFound) {
					return nil, err
				}
				// The product is gone or short: drop the whole line.
				if _, err := t.f.orders.SetQty(t.tx, t.customerID(), id, 0); err != nil {
					return nil, err
				}
			}
			return t.cart("Done.")
		}
	}
	return t.cart("")
}

// ---- checkout ----

// closed answers a checkout while the shop isn't taking orders.
func (t *run) closed() []channel.OutboundMessage {
	return one(buttons("Sorry, "+t.shop.DisplayName+" isn't taking orders right now. Your cart is kept, so you can order when it opens again.",
		btn("b", "Keep looking"), btn("h", "Talk to us")))
}

func (t *run) checkout() ([]channel.OutboundMessage, error) {
	if !t.shop.AcceptingOrders {
		return t.closed(), nil
	}
	cart, err := t.f.orders.Cart(t.tx, t.customerID())
	if err != nil {
		return nil, err
	}
	if cart.Empty() {
		return t.cart("")
	}
	if unavailable(cart) {
		return one(buttons("Some items in your cart are no longer available. Please remove them first.\n\n"+cartLines(cart),
			btn("kr", "Edit cart"), btn("b", "Keep shopping"))), nil
	}
	opts := t.shop.Options()
	methods := opts.Methods()
	if len(methods) == 1 {
		return t.fulfil(methods[0])
	}
	text := "How would you like to get your order?"
	if opts.DeliveryFeeNgwee > 0 {
		text += "\n\nDelivery costs " + catalog.Format(opts.DeliveryFeeNgwee) + "."
	}
	return one(buttons(text, btn("f:pickup", "Pickup"), btn("f:delivery", "Delivery"))), nil
}

func (t *run) fulfil(method string) ([]channel.OutboundMessage, error) {
	if method == orders.FulfilDelivery {
		if !t.shop.Options().Allows(method) {
			return t.checkout()
		}
		if err := t.setState(state{Await: "address"}); err != nil {
			return nil, err
		}
		text := "Please type your delivery address, with a landmark if you can, or share your location."
		if addr := t.turn.Customer.DefaultAddress; addr != "" {
			text += "\n\nLast time we delivered to: " + addr + ". Type *same* to use it again."
		}
		return one(channel.OutboundMessage{Type: channel.TypeText, Text: text}), nil
	}
	if _, err := t.f.orders.SetFulfilment(t.tx, t.customerID(), method, ""); err != nil {
		if errors.Is(err, orders.ErrBadFulfilment) {
			return t.checkout()
		}
		return nil, err
	}
	return t.summary()
}

func (t *run) address(addr string) ([]channel.OutboundMessage, error) {
	if strings.EqualFold(strings.TrimSpace(addr), "same") && t.turn.Customer.DefaultAddress != "" {
		addr = t.turn.Customer.DefaultAddress
	}
	addr = clip(strings.TrimSpace(addr), 300)
	if err := t.setState(state{}); err != nil {
		return nil, err
	}
	if _, err := t.f.orders.SetFulfilment(t.tx, t.customerID(), orders.FulfilDelivery, addr); err != nil {
		if errors.Is(err, orders.ErrBadFulfilment) {
			return t.checkout()
		}
		return nil, err
	}
	if err := t.tx.Model(&conversations.Customer{}).Where("id = ?", t.customerID()).Update("default_address", addr).Error; err != nil {
		return nil, err
	}
	return t.summary()
}

func (t *run) summary() ([]channel.OutboundMessage, error) {
	cart, err := t.f.orders.Cart(t.tx, t.customerID())
	if err != nil {
		return nil, err
	}
	if cart.Empty() {
		return t.cart("")
	}
	var b strings.Builder
	b.WriteString("*Please check your order*\n")
	b.WriteString(cartLines(cart))
	total := cart.SubtotalNgwee
	if cart.Fulfilment == orders.FulfilDelivery {
		if fee := t.shop.Options().DeliveryFeeNgwee; fee > 0 {
			fmt.Fprintf(&b, "Delivery  %s\n", catalog.Format(fee))
			total += fee
		}
		fmt.Fprintf(&b, "\nTotal %s\nDelivery to: %s", catalog.Format(total), cart.Address)
	} else {
		fmt.Fprintf(&b, "\nTotal %s\nPickup at %s", catalog.Format(total), t.shop.DisplayName)
	}
	return one(buttons(b.String(), btn("y:"+cart.ID.String(), "Confirm order"), btn("kr", "Edit cart"), btn("b", "Keep shopping"))), nil
}

func (t *run) confirm(cartID string) ([]channel.OutboundMessage, error) {
	if !t.shop.AcceptingOrders {
		return t.closed(), nil
	}
	cid, err := uuid.Parse(cartID)
	if err != nil {
		return t.cart("")
	}
	convID := t.turn.Conversation.ID
	order, created, err := t.f.orders.Place(t.ctx, t.tx, orders.PlaceRequest{
		CustomerID: t.customerID(), ConversationID: &convID, CartID: cid,
	})
	var oos *orders.OutOfStockError
	switch {
	case errors.As(err, &oos):
		return one(buttons("Sorry, "+oos.Error()+". Please change your cart and try again.", btn("kr", "Edit cart"), btn("b", "Keep shopping"))), nil
	case errors.Is(err, orders.ErrCartEmpty), errors.Is(err, orders.ErrCartClosed):
		return t.cart("That cart has already been ordered or emptied.")
	case errors.Is(err, orders.ErrNoFulfilment), errors.Is(err, orders.ErrBadFulfilment), errors.Is(err, orders.ErrAddressRequired):
		return t.checkout()
	case err != nil:
		return nil, err
	}
	if !created {
		return one(channel.OutboundMessage{Type: channel.TypeText, Text: fmt.Sprintf("That order is already placed as #%d.", order.Number)}), nil
	}
	if t.f.payments == nil {
		text := fmt.Sprintf("Thank you. Your order #%d is placed. Total %s.\n\n%s will let you know when it's ready.", order.Number, order.Total, t.shop.DisplayName)
		return one(channel.OutboundMessage{Type: channel.TypeText, Text: text}), nil
	}
	placed := fmt.Sprintf("Thank you. Your order #%d is placed. Total %s.", order.Number, order.Total)
	number, err := payments.NormalizeMSISDN(t.turn.Customer.WaID)
	if err != nil {
		// Not a Zambian number, so it can't pay by mobile money as it is.
		if err := t.setState(state{Await: "momo:" + order.ID.String()}); err != nil {
			return nil, err
		}
		return one(payments.AskNumber(placed)), nil
	}
	return t.requestPayment(order, number, true)
}

// ---- other ----

func (t *run) myOrders() ([]channel.OutboundMessage, error) {
	list, err := t.f.orders.CustomerOrders(t.tx, t.customerID(), 5)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return one(buttons("You haven't placed an order with "+t.shop.DisplayName+" yet.", btn("b", "Browse"))), nil
	}
	var b strings.Builder
	b.WriteString("*Your recent orders*\n")
	for _, o := range list {
		fmt.Fprintf(&b, "#%d  %s  %s\n", o.Number, o.Total, StatusLabel(o.Status))
	}
	return one(buttons(b.String(), btn("b", "Browse"), btn("h", "Talk to us"))), nil
}

// StatusLabel says an order status in plain words.
func StatusLabel(status string) string {
	switch status {
	case orders.StatusAwaitingPayment:
		return "waiting for payment"
	case orders.StatusPaymentFailed:
		return "payment didn't go through"
	case orders.StatusPaid:
		return "paid"
	case orders.StatusPreparing:
		return "being prepared"
	case orders.StatusReady:
		return "ready"
	case orders.StatusCompleted:
		return "done"
	case orders.StatusCancelled:
		return "cancelled"
	}
	return status
}

func (t *run) human() ([]channel.OutboundMessage, error) {
	if err := conversations.HandToHuman(t.tx, t.turn.Conversation.ID); err != nil {
		return nil, err
	}
	if err := t.setState(state{}); err != nil {
		return nil, err
	}
	return one(channel.OutboundMessage{Type: channel.TypeText,
		Text: "OK. Someone from " + t.shop.DisplayName + " will reply to you here."}), nil
}
