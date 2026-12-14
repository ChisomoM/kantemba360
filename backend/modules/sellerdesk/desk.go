// Package sellerdesk lets a shop owner run their shop from WhatsApp, on the
// one KaNtemba360 admin number: see and move orders, change stock, open or
// close the shop, add a product from a photo, and answer customers who
// asked for a person.
//
// It implements sellerbot.Service. It lives apart from sellerbot because it
// builds on the catalogue, orders and conversations, which themselves use
// sellerbot to reach owners.
package sellerdesk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ChisomoM/kantemba360/backend/db"
	"github.com/ChisomoM/kantemba360/backend/global"
	"github.com/ChisomoM/kantemba360/backend/modules/catalog"
	"github.com/ChisomoM/kantemba360/backend/modules/conversations"
	"github.com/ChisomoM/kantemba360/backend/modules/orders"
	"github.com/ChisomoM/kantemba360/backend/modules/sellerbot"
	"github.com/ChisomoM/kantemba360/backend/modules/shops"
	"github.com/ChisomoM/kantemba360/backend/pkg/channel"
	"github.com/ChisomoM/kantemba360/backend/pkg/queue"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// session is what the desk remembers about one owner's WhatsApp number.
type session struct {
	WaID            string  `gorm:"column:wa_id;primaryKey"`
	TenantID        *string `gorm:"type:uuid"`
	State           string  `gorm:"type:jsonb;default:'{}'"`
	WindowExpiresAt *time.Time
	UpdatedAt       time.Time
}

func (session) TableName() string { return "seller_sessions" }

// state is what the desk is waiting for from the owner.
type state struct {
	// Await is "stock:<product>[:<variant>]", "reply:<conversation>" or
	// "draft" (a product from a photo waiting to be saved).
	Await string `json:"await,omitempty"`
	Draft *draft `json:"draft,omitempty"`
}

// Desk is the seller desk.
type Desk struct {
	app   *global.App
	cat   catalog.Service
	ord   orders.Service
	convs conversations.Service
	now   func() time.Time
}

var _ sellerbot.Service = (*Desk)(nil)

// New creates the desk. Call SetConversations before it handles messages.
func New(app *global.App, cat catalog.Service, ord orders.Service) *Desk {
	return &Desk{app: app, cat: cat, ord: ord, now: time.Now}
}

// SetConversations gives the desk the conversations service, which is built
// after it because conversations sends owner messages through the desk.
func (d *Desk) SetConversations(c conversations.Service) { d.convs = c }

// turn is one owner message being answered.
type turn struct {
	d      *Desk
	ctx    context.Context
	tx     *gorm.DB // platform level
	scoped *gorm.DB // the shop being worked on
	owners []sellerbot.Owner
	owner  sellerbot.Owner
	shop   *shops.Shop
	st     state
	msg    channel.InboundMessage
}

// HandleInbound answers one message to the admin number.
func (d *Desk) HandleInbound(ctx context.Context, tx *gorm.DB, msg channel.InboundMessage) error {
	owners, err := sellerbot.FindOwners(tx, msg.From)
	if err != nil {
		return fmt.Errorf("find owner: %w", err)
	}
	if len(owners) == 0 {
		return d.send(ctx, tx, msg.From, []channel.OutboundMessage{text(
			"Hi. This is the KaNtemba360 line for shop owners, and I don't have a shop for this number yet.\n\n" +
				"To open a shop, sign up at " + d.app.Config.DashboardURL + "/signup with this WhatsApp number.")})
	}

	sess, err := d.loadSession(tx, msg)
	if err != nil {
		return err
	}
	t := &turn{d: d, ctx: ctx, tx: tx, owners: owners, msg: msg}
	if sess.State != "" {
		_ = json.Unmarshal([]byte(sess.State), &t.st)
	}
	current := owners[0]
	if sess.TenantID != nil {
		if o, ok := t.ownerOf(*sess.TenantID); ok {
			current = o
		}
	}
	if err := t.use(current); err != nil {
		return err
	}

	replies, err := t.dispatch()
	if err != nil {
		return err
	}
	raw, _ := json.Marshal(t.st)
	if err := tx.Model(&session{}).Where("wa_id = ?", msg.From).Updates(map[string]any{
		"tenant_id": t.owner.TenantID, "state": string(raw), "updated_at": d.now(),
	}).Error; err != nil {
		return err
	}
	return d.send(ctx, tx, msg.From, replies)
}

// loadSession locks the owner's session row, creating it the first time,
// and moves their 24-hour window on.
func (d *Desk) loadSession(tx *gorm.DB, msg channel.InboundMessage) (*session, error) {
	at := msg.Timestamp
	if at.IsZero() {
		at = d.now()
	}
	expires := at.Add(conversations.Window)
	if err := tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "wa_id"}},
		DoUpdates: clause.Assignments(map[string]any{"window_expires_at": gorm.Expr("GREATEST(seller_sessions.window_expires_at, ?)", expires)}),
	}).Create(&session{WaID: msg.From, State: "{}", WindowExpiresAt: &expires, UpdatedAt: d.now()}).Error; err != nil {
		return nil, fmt.Errorf("save seller session: %w", err)
	}
	var s session
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("wa_id = ?", msg.From).First(&s).Error; err != nil {
		return nil, err
	}
	return &s, nil
}

func (d *Desk) send(ctx context.Context, tx *gorm.DB, to string, msgs []channel.OutboundMessage) error {
	for _, m := range msgs {
		job := sellerbot.SendJob{To: to}
		if m.Type == channel.TypeText {
			job.Text = m.Text
		} else {
			m := m
			job.Message = &m
		}
		if err := d.app.Queue.EnqueueTx(ctx, tx, job, &queue.Options{MaxAttempts: 5}); err != nil {
			return err
		}
	}
	return nil
}

func (t *turn) ownerOf(tenantID string) (sellerbot.Owner, bool) {
	for _, o := range t.owners {
		if o.TenantID == tenantID {
			return o, true
		}
	}
	return sellerbot.Owner{}, false
}

// use switches the turn to one of the owner's shops.
func (t *turn) use(o sellerbot.Owner) error {
	if t.owner.TenantID != "" && t.owner.TenantID != o.TenantID {
		t.st = state{} // what we waited for belonged to the other shop
	}
	t.owner = o
	t.scoped = db.ForTenant(t.tx, o.TenantID)
	shop, err := shops.Current(t.scoped)
	if err != nil {
		return fmt.Errorf("load shop: %w", err)
	}
	t.shop = shop
	return nil
}

func (t *turn) userID() *uuid.UUID {
	id, err := uuid.Parse(t.owner.UserID)
	if err != nil {
		return nil
	}
	return &id
}

// id names a button or row for the current shop, so a tap on an old
// message still acts on the shop it was about.
func (t *turn) id(action string) string { return sellerbot.ActionID(t.owner.TenantID, action) }

func (t *turn) dispatch() ([]channel.OutboundMessage, error) {
	switch t.msg.Type {
	case channel.TypeReply:
		if t.msg.Reply == nil {
			return t.menu("")
		}
		return t.action(t.msg.Reply.ID)
	case channel.TypeImage:
		return t.photo()
	case channel.TypeText:
		return t.text(strings.TrimSpace(t.msg.Text))
	case channel.TypeReaction:
		return nil, nil
	}
	return t.menu("I can read text, photos and button taps here.")
}

// action handles a button or list row the owner tapped.
func (t *turn) action(id string) ([]channel.OutboundMessage, error) {
	if strings.HasPrefix(id, "@") && len(id) > 38 && id[37] == ':' {
		o, ok := t.ownerOf(id[1:37])
		if !ok {
			return t.menu("That button is for a shop this number doesn't run.")
		}
		if err := t.use(o); err != nil {
			return nil, err
		}
		id = id[38:]
	}
	verb, arg, _ := strings.Cut(id, ":")
	switch verb {
	case "sm":
		return t.menu("")
	case "so":
		return t.orders()
	case "sv":
		return t.order(arg, "")
	case "sx":
		oid, to, _ := strings.Cut(arg, ":")
		return t.move(oid, to)
	case "sy":
		return t.confirmCancel(arg)
	case "ss":
		return t.stock("")
	case "sp":
		return t.product(arg)
	case "sq":
		return t.askStock(arg)
	case "sz":
		return t.setStock(arg, 0)
	case "st":
		return t.openClose(arg == "open")
	case "sc":
		return t.chats()
	case "sh":
		return t.chat(arg)
	case "sr":
		return t.startReply(arg, false)
	case "sk":
		return t.startReply(arg, true)
	case "sb":
		return t.handBack(arg)
	case "sa":
		return t.addHelp()
	case "sd":
		if arg == "save" {
			return t.saveDraft()
		}
		return t.dropDraft()
	case "sw":
		if arg == "" {
			return t.shopsList()
		}
		return t.menu("")
	}
	return t.menu("")
}

func (t *turn) text(s string) ([]channel.OutboundMessage, error) {
	word := strings.ToLower(strings.Trim(s, " .!?"))
	switch word {
	case "menu", "hi", "hello", "hey", "start", "help", "done":
		if t.st.Await == "draft" && word != "menu" && word != "done" {
			break
		}
		t.st.Await = ""
		return t.menu("")
	case "cancel", "stop":
		if t.st.Await == "draft" {
			return t.dropDraft()
		}
		t.st.Await = ""
		return t.menu("Okay, cancelled.")
	case "orders", "order", "today":
		t.st.Await = ""
		return t.orders()
	case "stock":
		t.st.Await = ""
		return t.stock("")
	case "open":
		return t.openClose(true)
	case "close":
		return t.openClose(false)
	case "chats", "chat", "inbox":
		t.st.Await = ""
		return t.chats()
	case "switch", "shops":
		return t.shopsList()
	case "add", "add product", "new product":
		return t.addHelp()
	}

	kind, arg, _ := strings.Cut(t.st.Await, ":")
	switch kind {
	case "stock":
		n, ok := wholeNumber(s)
		if !ok {
			return one(text("Please type the number in stock, like 12, or type menu.")), nil
		}
		return t.setStock(arg, n)
	case "reply":
		return t.relay(arg, s)
	case "draft":
		return t.correctDraft(s)
	}
	if rest, ok := cutWord(s, "stock"); ok {
		return t.stock(rest)
	}
	return t.menu("I didn't catch that. Here's what I can do.")
}

// ---- menu and shops ----

func (t *turn) menu(lead string) ([]channel.OutboundMessage, error) {
	t.st.Await = ""
	var b strings.Builder
	if lead != "" {
		b.WriteString(lead + "\n\n")
	}
	name := t.owner.FirstName
	if name == "" {
		name = "there"
	}
	fmt.Fprintf(&b, "Hi %s. This is the desk for %s.", name, t.shop.DisplayName)
	if !t.shop.AcceptingOrders {
		b.WriteString(" The shop is closed for orders right now.")
	}
	b.WriteString(" What would you like to do?")
	rows := []channel.ListRow{
		row(t.id("so"), "Orders", "Today's orders and the ones that need you"),
		row(t.id("ss"), "Stock", "See and change what's in stock"),
		row(t.id("sa"), "Add a product", "Send a photo with the name and price"),
		row(t.id("sc"), "Customer chats", "Answer customers who asked for a person"),
	}
	if t.shop.AcceptingOrders {
		rows = append(rows, row(t.id("st:close"), "Close the shop", "Stop taking orders for now"))
	} else {
		rows = append(rows, row(t.id("st:open"), "Open the shop", "Start taking orders again"))
	}
	if len(t.owners) > 1 {
		rows = append(rows, row(t.id("sw"), "Switch shop", "Work on another of your shops"))
	}
	return one(list(b.String(), "Choose", rows)), nil
}

func (t *turn) shopsList() ([]channel.OutboundMessage, error) {
	if len(t.owners) < 2 {
		return t.menu("You run one shop on this number.")
	}
	var rows []channel.ListRow
	for _, o := range t.owners {
		desc := ""
		if o.TenantID == t.owner.TenantID {
			desc = "The one you're working on now"
		}
		rows = append(rows, row(sellerbot.ActionID(o.TenantID, "sm"), o.ShopName, desc))
		if len(rows) == channel.MaxListRows {
			break
		}
	}
	return one(list("Which shop would you like to work on?", "Shops", rows)), nil
}

func (t *turn) openClose(open bool) ([]channel.OutboundMessage, error) {
	t.st.Await = ""
	if err := shops.SetAcceptingOrders(t.scoped, open); err != nil {
		return nil, err
	}
	t.shop.AcceptingOrders = open
	if open {
		return one(buttons(t.shop.DisplayName+" is open, and customers can order again.",
			btn(t.id("st:close"), "Close again"), btn(t.id("sm"), "Menu"))), nil
	}
	return one(buttons(t.shop.DisplayName+" is closed for orders. Customers can still look around and ask questions, "+
		"and their carts are kept for when you open.",
		btn(t.id("st:open"), "Open again"), btn(t.id("sm"), "Menu"))), nil
}

// ---- messages ----

func text(s string) channel.OutboundMessage {
	return channel.OutboundMessage{Type: channel.TypeText, Text: clip(s, channel.MaxTextLength)}
}

func buttons(s string, bs ...channel.Button) channel.OutboundMessage {
	return channel.OutboundMessage{Type: channel.TypeButtons, Text: clip(s, channel.MaxInteractiveTx), Buttons: bs}
}

func btn(id, title string) channel.Button {
	return channel.Button{ID: id, Title: clip(title, channel.MaxButtonTitle)}
}

func list(s, button string, rows []channel.ListRow) channel.OutboundMessage {
	return channel.OutboundMessage{Type: channel.TypeList, Text: clip(s, channel.MaxInteractiveTx), List: &channel.List{
		Button: clip(button, channel.MaxListButton), Sections: []channel.ListSection{{Rows: rows}},
	}}
}

func row(id, title, desc string) channel.ListRow {
	return channel.ListRow{ID: id, Title: clip(title, channel.MaxListRowTitle), Description: clip(desc, channel.MaxRowDesc)}
}

func one(m channel.OutboundMessage) []channel.OutboundMessage { return []channel.OutboundMessage{m} }

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

func firstWord(s string) string {
	if f := strings.Fields(s); len(f) > 0 {
		return f[0]
	}
	return s
}

// cutWord reports whether s starts with the word w, and returns the rest.
func cutWord(s, w string) (string, bool) {
	f := strings.Fields(s)
	if len(f) == 0 || !strings.EqualFold(f[0], w) {
		return "", false
	}
	return strings.TrimSpace(s[len(f[0]):]), true
}

func wholeNumber(s string) (int, bool) {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 6 {
		return 0, false
	}
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, false
		}
		n = n*10 + int(r-'0')
	}
	return n, true
}

// isNotFound covers the not-found errors of the services the desk uses.
func isNotFound(err error) bool {
	return errors.Is(err, orders.ErrNotFound) || errors.Is(err, catalog.ErrNotFound) ||
		errors.Is(err, conversations.ErrNotFound) || errors.Is(err, gorm.ErrRecordNotFound)
}

// lusaka is Zambia's time zone (no daylight saving).
var lusaka = func() *time.Location {
	if loc, err := time.LoadLocation("Africa/Lusaka"); err == nil {
		return loc
	}
	return time.FixedZone("CAT", 2*60*60)
}()
