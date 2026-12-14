package sellerdesk

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/ChisomoM/kantemba360/backend/modules/catalog"
	"github.com/ChisomoM/kantemba360/backend/modules/conversations"
	"github.com/ChisomoM/kantemba360/backend/modules/orders"
	"github.com/ChisomoM/kantemba360/backend/pkg/channel"

	"github.com/google/uuid"
)

// ---- orders ----

var statusWords = map[string]string{
	orders.StatusDraft:           "draft",
	orders.StatusAwaitingPayment: "waiting for payment",
	orders.StatusPaymentFailed:   "payment failed",
	orders.StatusPaid:            "paid",
	orders.StatusPreparing:       "being prepared",
	orders.StatusReady:           "ready",
	orders.StatusCompleted:       "completed",
	orders.StatusCancelled:       "cancelled",
}

func (t *turn) orders() ([]channel.OutboundMessage, error) {
	t.st.Await = ""
	now := t.d.now().In(lusaka)
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, lusaka)
	var today struct {
		N     int64
		Total int64
	}
	if err := t.scoped.Model(&orders.Order{}).
		Select("count(*) AS n, COALESCE(sum(total_ngwee), 0) AS total").
		Where("placed_at >= ? AND status IN ?", start,
			[]string{orders.StatusPaid, orders.StatusPreparing, orders.StatusReady, orders.StatusCompleted}).
		Scan(&today).Error; err != nil {
		return nil, err
	}
	open, total, err := t.d.ord.List(t.scoped, strings.Join([]string{orders.StatusPaid, orders.StatusPreparing, orders.StatusReady}, ","), channel.MaxListRows, 0)
	if err != nil {
		return nil, err
	}
	var b strings.Builder
	switch today.N {
	case 0:
		b.WriteString("No paid orders yet today.")
	case 1:
		fmt.Fprintf(&b, "1 paid order today, %s.", catalog.Format(today.Total))
	default:
		fmt.Fprintf(&b, "%d paid orders today, %s in all.", today.N, catalog.Format(today.Total))
	}
	if len(open) == 0 {
		b.WriteString("\n\nNothing is waiting for you. I'll message you here when a new order comes in.")
		return one(buttons(b.String(), btn(t.id("sm"), "Menu"))), nil
	}
	if total == 1 {
		b.WriteString("\n\n1 order needs you.")
	} else {
		fmt.Fprintf(&b, "\n\n%d orders need you.", total)
	}
	if total > int64(len(open)) {
		fmt.Fprintf(&b, " Here are the newest %d; the rest are on the dashboard.", len(open))
	}
	var rows []channel.ListRow
	for _, o := range open {
		rows = append(rows, row(t.id("sv:"+o.ID.String()),
			fmt.Sprintf("#%d %s", o.Number, firstWord(o.CustomerName)),
			fmt.Sprintf("%s, %s, %s", capital(statusWords[o.Status]), o.Total, o.Fulfilment)))
	}
	return one(list(b.String(), "See orders", rows)), nil
}

func (t *turn) loadOrder(id string) (*orders.OrderDTO, error) {
	o, err := t.d.ord.Get(t.scoped, id)
	if isNotFound(err) {
		return nil, nil
	}
	return o, err
}

func (t *turn) order(id, lead string) ([]channel.OutboundMessage, error) {
	o, err := t.loadOrder(id)
	if err != nil {
		return nil, err
	}
	if o == nil {
		return t.menu("I couldn't find that order in " + t.shop.DisplayName + ".")
	}
	var b strings.Builder
	if lead != "" {
		b.WriteString(lead + "\n\n")
	}
	fmt.Fprintf(&b, "Order #%d from %s", o.Number, o.CustomerName)
	if o.CustomerWaID != "" {
		fmt.Fprintf(&b, " (+%s)", o.CustomerWaID)
	}
	fmt.Fprintf(&b, ", %s.\n\n", statusWords[o.Status])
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
	if o.Note != "" {
		fmt.Fprintf(&b, "\nNote: %s", o.Note)
	}
	bs := t.orderButtons(o)
	if len(bs) == 0 {
		bs = []channel.Button{btn(t.id("so"), "Orders"), btn(t.id("sm"), "Menu")}
	}
	return one(buttons(b.String(), bs...)), nil
}

// orderButtons offers the next steps a shop takes on an order, at most
// three. Payment steps are left to the payment provider.
func (t *turn) orderButtons(o *orders.OrderDTO) []channel.Button {
	done := "Collected"
	if o.Fulfilment == orders.FulfilDelivery {
		done = "Delivered"
	}
	oid := o.ID.String()
	move := func(to, title string) channel.Button { return btn(t.id("sx:"+oid+":"+to), title) }
	cancel := btn(t.id("sy:"+oid), "Cancel order")
	switch o.Status {
	case orders.StatusPaid:
		return []channel.Button{move(orders.StatusPreparing, "Preparing"), move(orders.StatusReady, "Ready"), cancel}
	case orders.StatusPreparing:
		return []channel.Button{move(orders.StatusReady, "Ready"), cancel}
	case orders.StatusReady:
		return []channel.Button{move(orders.StatusCompleted, done), cancel}
	case orders.StatusAwaitingPayment, orders.StatusPaymentFailed, orders.StatusDraft:
		return []channel.Button{cancel, btn(t.id("so"), "Orders")}
	}
	return nil
}

func (t *turn) confirmCancel(id string) ([]channel.OutboundMessage, error) {
	o, err := t.loadOrder(id)
	if err != nil {
		return nil, err
	}
	if o == nil {
		return t.menu("I couldn't find that order in " + t.shop.DisplayName + ".")
	}
	if !orders.CanMove(o.Status, orders.StatusCancelled) {
		return t.order(id, fmt.Sprintf("Order #%d is %s, so it can't be cancelled here.", o.Number, statusWords[o.Status]))
	}
	msg := fmt.Sprintf("Cancel order #%d from %s? I'll tell %s, and the items go back into stock.",
		o.Number, o.CustomerName, firstWord(o.CustomerName))
	if o.Status != orders.StatusAwaitingPayment && o.Status != orders.StatusPaymentFailed && o.Status != orders.StatusDraft {
		msg += " The customer has paid, so you'll need to refund them yourself."
	}
	return one(buttons(msg, btn(t.id("sx:"+id+":"+orders.StatusCancelled), "Yes, cancel it"), btn(t.id("sv:"+id), "Keep it"))), nil
}

func (t *turn) move(id, to string) ([]channel.OutboundMessage, error) {
	oid, err := uuid.Parse(id)
	if err != nil {
		return t.menu("I couldn't find that order.")
	}
	before, err := t.loadOrder(id)
	if err != nil {
		return nil, err
	}
	if before == nil {
		return t.menu("I couldn't find that order in " + t.shop.DisplayName + ".")
	}
	actor := orders.ActorSystem
	if uid := t.userID(); uid != nil {
		actor = orders.ActorUser(*uid)
	}
	o, err := t.d.ord.Move(t.ctx, t.scoped, oid, to, actor, "from WhatsApp")
	if errors.Is(err, orders.ErrBadTransition) || errors.Is(err, orders.ErrBadStatus) {
		return t.order(id, fmt.Sprintf("Order #%d is %s now, so it can't be marked %s.", before.Number, statusWords[before.Status], statusWords[to]))
	}
	if err != nil {
		return nil, err
	}
	if before.Status == o.Status && before.Status != to {
		return t.order(id, "")
	}
	lead := fmt.Sprintf("Order #%d is %s.", o.Number, statusWords[o.Status])
	if o.ConversationID != nil && before.Status != o.Status {
		lead += " I've told " + firstWord(o.CustomerName) + "."
	}
	if o.Status == orders.StatusCompleted || o.Status == orders.StatusCancelled {
		return one(buttons(lead, btn(t.id("so"), "Orders"), btn(t.id("sm"), "Menu"))), nil
	}
	return t.order(id, lead)
}

// ---- stock ----

func (t *turn) stock(search string) ([]channel.OutboundMessage, error) {
	t.st.Await = ""
	list0, total, err := t.d.cat.Products(t.scoped, catalog.ProductFilter{ActiveOnly: true, Search: search, Limit: 200})
	if err != nil {
		return nil, err
	}
	if len(list0) == 0 {
		if search != "" {
			return one(buttons("I couldn't find a product matching \""+search+"\".", btn(t.id("ss"), "All stock"), btn(t.id("sm"), "Menu"))), nil
		}
		return one(buttons("You have no products yet. Send me a photo of one with its name and price to add it.",
			btn(t.id("sa"), "How to add"), btn(t.id("sm"), "Menu"))), nil
	}
	// Lowest stock first, since that's what needs attention.
	sort.SliceStable(list0, func(i, j int) bool {
		a, b := list0[i], list0[j]
		if a.TrackStock != b.TrackStock {
			return a.TrackStock
		}
		return a.StockQty < b.StockQty
	})
	shown := list0
	if len(shown) > channel.MaxListRows {
		shown = shown[:channel.MaxListRows]
	}
	var rows []channel.ListRow
	out := 0
	for _, p := range list0 {
		if !p.InStock() {
			out++
		}
	}
	for _, p := range shown {
		rows = append(rows, row(t.id("sp:"+p.ID.String()), p.Name, stockWords(p.TrackStock, p.StockQty)+", "+p.Price))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d products", total)
	if out > 0 {
		fmt.Fprintf(&b, ", %d sold out", out)
	}
	b.WriteString(". Tap one to change its stock.")
	if int(total) > len(shown) {
		fmt.Fprintf(&b, " These are the %d lowest. To find another, type stock and its name, like \"stock rice\".", len(shown))
	}
	return one(list(b.String(), "Products", rows)), nil
}

func stockWords(track bool, n int) string {
	switch {
	case !track:
		return "Always available"
	case n == 0:
		return "Sold out"
	default:
		return fmt.Sprintf("%d in stock", n)
	}
}

func (t *turn) product(id string) ([]channel.OutboundMessage, error) {
	p, err := t.d.cat.Product(t.scoped, id)
	if isNotFound(err) {
		return t.stock("")
	}
	if err != nil {
		return nil, err
	}
	if len(p.Variants) == 0 {
		return t.askStock(id)
	}
	var rows []channel.ListRow
	for _, v := range p.Variants {
		if !v.IsActive {
			continue
		}
		rows = append(rows, row(t.id("sq:"+id+":"+v.ID.String()), v.Name, stockWords(true, v.StockQty)+", "+catalog.Format(v.PriceNgwee)))
		if len(rows) == channel.MaxListRows {
			break
		}
	}
	if len(rows) == 0 {
		return t.askStock(id)
	}
	return one(list(p.Name+" comes in these options. Which one's stock would you like to change?", "Options", rows)), nil
}

// askStock waits for the number in stock of a product or one of its options.
func (t *turn) askStock(ref string) ([]channel.OutboundMessage, error) {
	name, now, err := t.stockOf(ref)
	if err != nil {
		return nil, err
	}
	if name == "" {
		return t.stock("")
	}
	t.st.Await = "stock:" + ref
	return one(buttons(fmt.Sprintf("%s has %d in stock. How many do you have now? Type the number.", name, now),
		btn(t.id("sz:"+ref), "Sold out"), btn(t.id("ss"), "Back to stock"))), nil
}

// stockOf names a product or variant ("<product>[:<variant>]") and gives
// its stock. The name is empty when it doesn't exist.
func (t *turn) stockOf(ref string) (string, int, error) {
	pid, vid, _ := strings.Cut(ref, ":")
	p, err := t.d.cat.Product(t.scoped, pid)
	if isNotFound(err) {
		return "", 0, nil
	}
	if err != nil {
		return "", 0, err
	}
	if vid == "" {
		return p.Name, p.StockQty, nil
	}
	for _, v := range p.Variants {
		if v.ID.String() == vid {
			return p.Name + " (" + v.Name + ")", v.StockQty, nil
		}
	}
	return "", 0, nil
}

func (t *turn) setStock(ref string, n int) ([]channel.OutboundMessage, error) {
	t.st.Await = ""
	pid, vid, _ := strings.Cut(ref, ":")
	req := catalog.StockRequest{StockQty: n}
	if vid != "" {
		v, err := uuid.Parse(vid)
		if err != nil {
			return t.stock("")
		}
		req.VariantID = &v
	}
	_, err := t.d.cat.SetStock(t.scoped, pid, req)
	if isNotFound(err) || errors.Is(err, catalog.ErrVariantNotFound) {
		return t.stock("")
	}
	if errors.Is(err, catalog.ErrVariantNeeded) {
		return t.product(pid)
	}
	if err != nil {
		return nil, err
	}
	name, _, err := t.stockOf(ref)
	if err != nil {
		return nil, err
	}
	msg := fmt.Sprintf("%s: %d in stock now.", name, n)
	if n == 0 {
		msg = name + " is sold out now. Customers see it as out of stock until you add more."
	}
	return one(buttons(msg, btn(t.id("ss"), "More stock"), btn(t.id("sm"), "Menu"))), nil
}

// ---- customer chats ----

func (t *turn) chats() ([]channel.OutboundMessage, error) {
	t.st.Await = ""
	convs, err := t.d.convs.List(t.scoped, 50)
	if err != nil {
		return nil, err
	}
	// Chats waiting for a person first, then the latest ones the bot has.
	sort.SliceStable(convs, func(i, j int) bool {
		return convs[i].Mode == conversations.ModeHuman && convs[j].Mode != conversations.ModeHuman
	})
	waiting := 0
	var rows []channel.ListRow
	for _, c := range convs {
		desc := "Bot answering"
		if c.Mode == conversations.ModeHuman {
			waiting++
			desc = "With you"
		}
		if c.LastMessage != "" {
			desc += ": " + c.LastMessage
		}
		if len(rows) < channel.MaxListRows {
			rows = append(rows, row(t.id("sh:"+c.ID.String()), chatName(c), desc))
		}
	}
	if len(rows) == 0 {
		return one(buttons("No customers have written yet. When one asks for a person, I'll message you here.", btn(t.id("sm"), "Menu"))), nil
	}
	lead := "No customers are waiting for you. Here are the latest chats, which the bot is answering."
	switch {
	case waiting == 1:
		lead = "1 customer is waiting for you."
	case waiting > 1:
		lead = fmt.Sprintf("%d customers are waiting for you.", waiting)
	}
	return one(list(lead+" Tap a chat to read it.", "Chats", rows)), nil
}

func chatName(c conversations.ConversationDTO) string {
	if c.CustomerName != "" {
		return c.CustomerName
	}
	return "+" + c.CustomerWaID
}

func (t *turn) loadChat(id string) (*conversations.ConversationDTO, error) {
	c, err := t.d.convs.Get(t.scoped, id)
	if isNotFound(err) {
		return nil, nil
	}
	return c, err
}

func (t *turn) chat(id string) ([]channel.OutboundMessage, error) {
	c, err := t.loadChat(id)
	if err != nil {
		return nil, err
	}
	if c == nil {
		return t.chats()
	}
	msgs, err := t.d.convs.Messages(t.scoped, id, 6)
	if err != nil {
		return nil, err
	}
	name := firstWord(chatName(*c))
	var b strings.Builder
	fmt.Fprintf(&b, "Chat with %s (+%s):\n", chatName(*c), c.CustomerWaID)
	for _, m := range msgs {
		who := name
		if m.Direction == conversations.DirectionOut {
			who = "Shop"
		}
		body := m.Body
		if body == "" {
			body = "[" + m.Type + "]"
		}
		fmt.Fprintf(&b, "\n%s: %s", who, clip(body, 200))
	}
	if !c.WindowOpen {
		b.WriteString("\n\n" + name + "'s last message was more than 24 hours ago, so WhatsApp won't let the shop write freely until they write again.")
	}
	if c.Mode == conversations.ModeHuman {
		return one(buttons(b.String(), btn(t.id("sr:"+id), "Reply"), btn(t.id("sb:"+id), "Hand to the bot"), btn(t.id("sc"), "All chats"))), nil
	}
	return one(buttons(b.String(), btn(t.id("sk:"+id), "Take over"), btn(t.id("sc"), "All chats"))), nil
}

// startReply waits for the owner's message to a customer. takeOver also
// stops the bot answering that customer.
func (t *turn) startReply(id string, takeOver bool) ([]channel.OutboundMessage, error) {
	c, err := t.loadChat(id)
	if err != nil {
		return nil, err
	}
	if c == nil {
		return t.chats()
	}
	if c.Mode != conversations.ModeHuman || takeOver {
		if _, err := t.d.convs.SetMode(t.scoped, id, conversations.ModeHuman, t.userID()); err != nil {
			return nil, err
		}
	}
	name := firstWord(chatName(*c))
	t.st.Await = "reply:" + id
	lead := ""
	if c.Mode != conversations.ModeHuman {
		lead = "You've taken over the chat with " + name + ", so the bot stays quiet there. "
	}
	return one(buttons(lead+"Type your message to "+name+" and I'll send it from "+t.shop.DisplayName+"'s number. "+
		"Everything you type goes to "+name+" until you tap Done.",
		btn(t.id("sb:"+id), "Hand to the bot"), btn(t.id("sm"), "Done"))), nil
}

// relay sends the owner's text to the customer.
func (t *turn) relay(id, body string) ([]channel.OutboundMessage, error) {
	c, err := t.loadChat(id)
	if err != nil {
		return nil, err
	}
	if c == nil {
		t.st.Await = ""
		return t.chats()
	}
	cid, _ := uuid.Parse(id)
	name := firstWord(chatName(*c))
	if c.Mode != conversations.ModeHuman {
		if _, err := t.d.convs.SetMode(t.scoped, id, conversations.ModeHuman, t.userID()); err != nil {
			return nil, err
		}
	}
	_, err = t.d.convs.Queue(t.ctx, t.scoped, cid, channel.OutboundMessage{Type: channel.TypeText, Text: clip(body, channel.MaxTextLength)}, t.userID())
	if errors.Is(err, conversations.ErrWindowClosed) {
		t.st.Await = ""
		return one(buttons(name+"'s last message was more than 24 hours ago, so WhatsApp won't let the shop write freely. "+
			"Your message wasn't sent. It can go once "+name+" writes again.", btn(t.id("sc"), "Chats"), btn(t.id("sm"), "Menu"))), nil
	}
	if err != nil {
		return nil, err
	}
	return one(buttons("Sent to "+name+".", btn(t.id("sb:"+id), "Hand to the bot"), btn(t.id("sm"), "Done"))), nil
}

func (t *turn) handBack(id string) ([]channel.OutboundMessage, error) {
	t.st.Await = ""
	c, err := t.loadChat(id)
	if err != nil {
		return nil, err
	}
	if c == nil {
		return t.chats()
	}
	if _, err := t.d.convs.SetMode(t.scoped, id, conversations.ModeBot, nil); err != nil {
		return nil, err
	}
	return one(buttons("The bot is answering "+firstWord(chatName(*c))+" again.", btn(t.id("sc"), "Chats"), btn(t.id("sm"), "Menu"))), nil
}

func capital(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
