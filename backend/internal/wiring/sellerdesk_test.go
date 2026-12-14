package wiring

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ChisomoM/kantemba360/backend/db"
	"github.com/ChisomoM/kantemba360/backend/modules/orders"
	"github.com/ChisomoM/kantemba360/backend/pkg/llm"

	"github.com/google/uuid"
)

func imageMessage(from, id, mediaID, caption string) map[string]any {
	return map[string]any{
		"from": from, "id": id, "type": "image",
		"timestamp": fmt.Sprint(time.Now().Unix()),
		"image":     map[string]string{"id": mediaID, "mime_type": "image/jpeg", "caption": caption},
	}
}

func listReply(from, id, rowID string) map[string]any {
	return map[string]any{
		"from": from, "id": id, "type": "interactive",
		"timestamp": fmt.Sprint(time.Now().Unix()),
		"interactive": map[string]any{
			"type": "list_reply", "list_reply": map[string]string{"id": rowID, "title": "row"},
		},
	}
}

// TestSellerDesk: an owner runs the shop from the admin number: orders,
// stock, closing the shop, adding a product from a photo and answering a
// customer who asked for a person.
func TestSellerDesk(t *testing.T) {
	graph := &fakeGraph{}
	srv := httptest.NewServer(graph)
	t.Cleanup(srv.Close)
	t.Setenv("WHATSAPP_APP_SECRET", appSecret)
	t.Setenv("WHATSAPP_VERIFY_TOKEN", verifyToken)
	t.Setenv("WHATSAPP_GRAPH_URL", srv.URL)
	t.Setenv("WHATSAPP_ADMIN_PHONE_NUMBER_ID", adminNumber)
	t.Setenv("WHATSAPP_ADMIN_ACCESS_TOKEN", "admin-token")
	t.Setenv("FILE_STORAGE_DIR", t.TempDir())

	base, c, _, app := setupIntegration(t)
	ai := &scriptedAI{}
	app.AI = ai
	startWorker(t, app, base)
	ctx := context.Background()
	const owner = "260977000111"

	code, env := signup(c, "Mama Joy's Kitchen", "", "joy@example.com", "0977000111")
	if code != http.StatusCreated {
		t.Fatalf("signup: %d %s", code, env.Message)
	}
	auth := bearer(decode[struct {
		Session session `json:"session"`
	}](t, env.Data).Session.AccessToken)
	if code, env := c.do(http.MethodPost, "/api/v1/channels/whatsapp", map[string]string{
		"phone_number_id": shopNumber, "waba_id": "102290129340398", "access_token": "shop-token",
	}, auth); code != http.StatusCreated {
		t.Fatalf("connect: %d %s", code, env.Message)
	}
	code, env = c.do(http.MethodPost, "/api/v1/products", map[string]any{"name": "Nshima with T-bone", "price_ngwee": 8500, "stock_qty": 5}, auth)
	if code != http.StatusCreated {
		t.Fatalf("product: %d %s", code, env.Message)
	}
	productID := decode[struct {
		ID string `json:"id"`
	}](t, env.Data).ID
	// A second shop, run by someone else.
	if code, env := signup(c, "Chilenje Hardware", "", "tools@example.com", "0761234567"); code != http.StatusCreated {
		t.Fatalf("second signup: %d %s", code, env.Message)
	}
	var tenantID, otherTenant string
	base.DB.Raw("SELECT tenant_id FROM shops WHERE display_name = 'Mama Joy''s Kitchen'").Scan(&tenantID)
	base.DB.Raw("SELECT tenant_id FROM shops WHERE display_name = 'Chilenje Hardware'").Scan(&otherTenant)

	n := 0
	// ownerSays sends a message to the admin number and returns the reply.
	ownerSays := func(msg map[string]any) graphCall {
		t.Helper()
		before := graph.count(func(g graphCall) bool { return g.Auth == "Bearer admin-token" && g.Body["to"] == owner })
		if code := c.postWebhook(webhookBody(adminNumber, []map[string]any{msg}, nil), nil); code != http.StatusOK {
			t.Fatalf("webhook: %d", code)
		}
		var got graphCall
		waitFor(t, "desk reply to "+fmt.Sprint(msg["id"]), func() bool {
			var mine []graphCall
			for _, g := range graph.sends() {
				if g.Auth == "Bearer admin-token" && g.Body["to"] == owner {
					mine = append(mine, g)
				}
			}
			if len(mine) > before {
				got = mine[len(mine)-1]
				return true
			}
			return false
		})
		return got
	}
	next := func() string { n++; return fmt.Sprintf("wamid.OWNER%d", n) }
	send := func(text string) graphCall { return ownerSays(textMessage(owner, next(), text)) }
	tap := func(id string) graphCall { return ownerSays(replyMessage(owner, next(), id)) }
	row := func(id string) graphCall { return ownerSays(listReply(owner, next(), id)) }

	// The menu.
	menu := send("Hi")
	if s := textOf(menu); !strings.Contains(s, "desk for Mama Joy's Kitchen") {
		t.Fatalf("menu: %q", s)
	}
	if s := textOf(row(pick(t, menu, "@"+tenantID+":so"))); !strings.Contains(s, "No paid orders yet today") {
		t.Fatalf("no orders: %q", s)
	}

	// A customer writes to the shop and an order is paid.
	if code := c.postWebhook(webhookBody(shopNumber, []map[string]any{textMessage(customerWa, "wamid.C1", "hi")}, nil), nil); code != http.StatusOK {
		t.Fatal("customer webhook")
	}
	waitFor(t, "customer stored", func() bool { return sqlCountOn(base, "SELECT count(*) FROM conversations") == 1 })
	var customerRef, convRef string
	base.DB.Raw("SELECT id::text FROM customers").Scan(&customerRef)
	base.DB.Raw("SELECT id::text FROM conversations").Scan(&convRef)
	customerID, convID := uuid.MustParse(customerRef), uuid.MustParse(convRef)
	svc := NewServices(app)
	scoped := db.ForTenant(base.DB, tenantID)
	if _, err := svc.Orders.AddItem(scoped, customerID, uuid.MustParse(productID), nil, 2); err != nil {
		t.Fatal(err)
	}
	cart, err := svc.Orders.SetFulfilment(scoped, customerID, orders.FulfilPickup, "")
	if err != nil {
		t.Fatal(err)
	}
	order, _, err := svc.Orders.Place(ctx, scoped, orders.PlaceRequest{CustomerID: customerID, ConversationID: &convID, CartID: cart.ID, IdempotencyKey: "desk-1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Orders.Move(ctx, scoped, order.ID, orders.StatusPaid, orders.ActorPayment, ""); err != nil {
		t.Fatal(err)
	}

	// The owner is told, with a button to see it.
	var notice graphCall
	waitFor(t, "new order notice", func() bool {
		for _, g := range graph.sends() {
			if g.Auth == "Bearer admin-token" && strings.Contains(textOf(g), "New order #1 from Mutale Banda") {
				notice = g
				return true
			}
		}
		return false
	})
	pick(t, notice, "@"+tenantID+":sv:"+order.ID.String())

	// The owner sees it and moves it on.
	list := tap("@" + tenantID + ":so")
	if s := textOf(list); !strings.Contains(s, "1 paid order today, K170.00") || !strings.Contains(s, "1 order needs you") {
		t.Fatalf("orders: %q", s)
	}
	view := row(pick(t, list, "@"+tenantID+":sv:"+order.ID.String()))
	if s := textOf(view); !strings.Contains(s, "Order #1 from Mutale Banda") || !strings.Contains(s, "2 x Nshima with T-bone") {
		t.Fatalf("order view: %q", s)
	}
	ready := tap(pick(t, view, "@"+tenantID+":sx:"+order.ID.String()+":ready"))
	if s := textOf(ready); !strings.Contains(s, "Order #1 is ready. I've told Mutale") {
		t.Fatalf("ready: %q", s)
	}
	var status string
	base.DB.Raw("SELECT status FROM orders WHERE id = ?", order.ID).Scan(&status)
	if status != orders.StatusReady {
		t.Fatalf("order status: %s", status)
	}
	var actor string
	base.DB.Raw("SELECT actor FROM order_events WHERE to_status = 'ready'").Scan(&actor)
	if !strings.HasPrefix(actor, "user:") {
		t.Fatalf("actor: %q", actor)
	}
	// A tap on an old button doesn't move it backwards.
	if s := textOf(tap("@" + tenantID + ":sx:" + order.ID.String() + ":preparing")); !strings.Contains(s, "can't be marked being prepared") {
		t.Fatalf("stale tap: %q", s)
	}
	// A button for a shop this owner doesn't run does nothing.
	if s := textOf(tap("@" + otherTenant + ":sv:" + order.ID.String())); !strings.Contains(s, "doesn't run") {
		t.Fatalf("other shop's button: %q", s)
	}
	// Cancelling asks first.
	confirm := tap(pick(t, ready, "@"+tenantID+":sy:"))
	if s := textOf(confirm); !strings.Contains(s, "refund them yourself") {
		t.Fatalf("cancel confirm: %q", s)
	}

	// Stock: 5 less the 2 ordered; set it to 12.
	stock := send("stock")
	pickProduct := pick(t, stock, "@"+tenantID+":sp:"+productID)
	if s := textOf(row(pickProduct)); !strings.Contains(s, "has 3 in stock") {
		t.Fatalf("ask stock: %q", s)
	}
	if s := textOf(send("lots")); !strings.Contains(s, "type the number") {
		t.Fatalf("bad number: %q", s)
	}
	if s := textOf(send("12")); !strings.Contains(s, "12 in stock now") {
		t.Fatalf("set stock: %q", s)
	}
	var qty int
	base.DB.Raw("SELECT stock_qty FROM products WHERE id = ?", productID).Scan(&qty)
	if qty != 12 {
		t.Fatalf("stock: %d", qty)
	}

	// Closing the shop stops checkout but not browsing.
	if s := textOf(send("close")); !strings.Contains(s, "closed for orders") {
		t.Fatalf("close: %q", s)
	}
	var accepting bool
	base.DB.Raw("SELECT accepting_orders FROM shops WHERE tenant_id = ?", tenantID).Scan(&accepting)
	if accepting {
		t.Fatal("shop still accepting orders")
	}
	if s := textOf(send("open")); !strings.Contains(s, "is open") {
		t.Fatalf("open: %q", s)
	}

	// A product from a photo: the caption's price wins over the model's.
	ai.then(func(req llm.Request, call func(name, input string) (string, bool)) (*llm.Result, error) {
		if len(req.History) != 1 || len(req.History[0].Images) != 1 || !strings.Contains(req.History[0].Text, "Rice 25kg K450") {
			return nil, fmt.Errorf("unexpected draft request: %+v", req.History)
		}
		call("draft_product", `{"name":"Rice 25kg","price_kwacha":999,"category":"Groceries","description":"Long grain white rice."}`)
		return say("done"), nil
	})
	draft := ownerSays(imageMessage(owner, next(), "media-photo", "Rice 25kg K450, 10 in stock"))
	if s := textOf(draft); !strings.Contains(s, "Name: Rice 25kg") || !strings.Contains(s, "Price: K450.00") ||
		!strings.Contains(s, "Category: Groceries") || !strings.Contains(s, "In stock: 10") {
		t.Fatalf("draft: %q", s)
	}
	if s := textOf(send("price 400, stock 8")); !strings.Contains(s, "Price: K400.00") || !strings.Contains(s, "In stock: 8") {
		t.Fatalf("corrected draft: %q", s)
	}
	saved := tap(pick(t, draft, "@"+tenantID+":sd:save"))
	if s := textOf(saved); !strings.Contains(s, "Rice 25kg is in the shop at K400.00. 8 in stock.") {
		t.Fatalf("saved: %q", s)
	}
	var images, rice int64
	base.DB.Raw("SELECT count(*) FROM products p JOIN categories c ON c.id = p.category_id WHERE p.name = 'Rice 25kg' AND c.name = 'Groceries' AND p.price_ngwee = 40000").Scan(&rice)
	base.DB.Raw("SELECT count(*) FROM product_images i JOIN products p ON p.id = i.product_id WHERE p.name = 'Rice 25kg' AND i.storage_key <> ''").Scan(&images)
	if rice != 1 || images != 1 {
		t.Fatalf("saved product: %d products, %d photos; draft %q saved %q", rice, images, textOf(draft), textOf(saved))
	}
	// Without the AI, the caption alone is read.
	app.AI = nil
	desk := ownerSays(imageMessage(owner, next(), "media-photo", "Chitenge blue print 2 left K180"))
	if s := textOf(desk); !strings.Contains(s, "Name: Chitenge blue print") || !strings.Contains(s, "Price: K180.00") || !strings.Contains(s, "In stock: 2") {
		t.Fatalf("caption draft: %q", s)
	}
	if s := textOf(send("cancel")); !strings.Contains(s, "didn't add it") {
		t.Fatalf("cancel draft: %q", s)
	}
	app.AI = ai

	// A customer asks for a person: the owner hears and answers from here.
	shopSends := func() int {
		return graph.count(func(g graphCall) bool { return g.Body["type"] != nil && g.Auth == "Bearer shop-token" })
	}
	before := shopSends()
	if code := c.postWebhook(webhookBody(shopNumber, []map[string]any{textMessage(customerWa, "wamid.C2", "talk to us")}, nil), nil); code != http.StatusOK {
		t.Fatal("customer webhook")
	}
	var asked graphCall
	waitFor(t, "owner told", func() bool {
		for _, g := range graph.sends() {
			if g.Auth == "Bearer admin-token" && strings.Contains(textOf(g), "asked to talk to someone at Mama Joy's Kitchen") {
				asked = g
				return true
			}
		}
		return false
	})
	waitFor(t, "customer told", func() bool { return shopSends() == before+1 })
	if s := textOf(tap(pick(t, asked, "@"+tenantID+":sr:"+convID.String()))); !strings.Contains(s, "Type your message to Mutale") {
		t.Fatalf("start reply: %q", s)
	}
	if s := textOf(send("Hello Mutale, it's Joy. How can I help?")); s != "Sent to Mutale." {
		t.Fatalf("relay: %q", s)
	}
	waitFor(t, "owner's message reaches the customer", func() bool {
		return graph.count(func(g graphCall) bool {
			return g.Auth == "Bearer shop-token" && g.Body["to"] == customerWa && textOf(g) == "Hello Mutale, it's Joy. How can I help?"
		}) == 1
	})
	var sentBy *string
	base.DB.Raw("SELECT sent_by_user_id::text FROM messages WHERE body = 'Hello Mutale, it''s Joy. How can I help?'").Scan(&sentBy)
	if sentBy == nil {
		t.Fatal("owner's message not marked as theirs")
	}
	// The customer's answer comes to the owner, not the bot.
	before = shopSends()
	c.postWebhook(webhookBody(shopNumber, []map[string]any{textMessage(customerWa, "wamid.C3", "Is the T-bone ready?")}, nil), nil)
	waitFor(t, "customer's answer relayed", func() bool {
		return graph.count(func(g graphCall) bool {
			return g.Auth == "Bearer admin-token" && strings.Contains(textOf(g), "\"Is the T-bone ready?\"")
		}) == 1
	})
	time.Sleep(200 * time.Millisecond)
	if shopSends() != before {
		t.Fatal("the bot answered while the owner had the chat")
	}
	chats := send("chats")
	if s := textOf(chats); !strings.Contains(s, "1 customer is waiting for you") {
		t.Fatalf("chats: %q", s)
	}
	if s := textOf(tap("@" + tenantID + ":sb:" + convID.String())); !strings.Contains(s, "bot is answering Mutale again") {
		t.Fatalf("hand back: %q", s)
	}
	var mode string
	base.DB.Raw("SELECT mode FROM conversations WHERE id = ?", convID).Scan(&mode)
	if mode != "bot" {
		t.Fatalf("mode: %s", mode)
	}
	var sessions int64
	base.DB.Raw("SELECT count(*) FROM seller_sessions WHERE wa_id = ? AND window_expires_at > now()", owner).Scan(&sessions)
	if sessions != 1 {
		t.Fatalf("seller session: %d", sessions)
	}
}

func sqlCountOn(base *Base, q string) int64 {
	var n int64
	base.DB.Raw(q).Scan(&n)
	return n
}
