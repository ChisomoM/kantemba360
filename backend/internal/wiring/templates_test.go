package wiring

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ChisomoM/kantemba360/backend/db"
	"github.com/ChisomoM/kantemba360/backend/modules/conversations"
	"github.com/ChisomoM/kantemba360/backend/modules/orders"
	"github.com/ChisomoM/kantemba360/backend/modules/sellerbot"
	"github.com/ChisomoM/kantemba360/backend/modules/templates"
	"github.com/ChisomoM/kantemba360/backend/pkg/channel"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	shopWaba  = "102290129340398"
	adminWaba = "777000888999"
)

// templateReview is Meta's webhook for a template review result.
func templateReview(waba, name, event string) []byte {
	b, _ := json.Marshal(map[string]any{
		"object": "whatsapp_business_account",
		"entry": []map[string]any{{"id": waba, "time": 1765700000, "changes": []map[string]any{{
			"field": "message_template_status_update",
			"value": map[string]any{
				"event": event, "message_template_id": 594425479261596, "message_template_name": name,
				"message_template_language": "en", "reason": "NONE",
			},
		}}}},
	})
	return b
}

// templateOf returns the template part of a send, or nil.
func templateOf(g graphCall) map[string]any {
	t, _ := g.Body["template"].(map[string]any)
	return t
}

// TestMessageTemplates: templates are submitted for review on both business
// accounts, reviews come in by webhook, and after 24 hours of silence the
// owner and the customer get approved templates instead of free text.
func TestMessageTemplates(t *testing.T) {
	graph := &fakeGraph{}
	srv := httptest.NewServer(graph)
	t.Cleanup(srv.Close)
	t.Setenv("WHATSAPP_APP_SECRET", appSecret)
	t.Setenv("WHATSAPP_VERIFY_TOKEN", verifyToken)
	t.Setenv("WHATSAPP_GRAPH_URL", srv.URL)
	t.Setenv("WHATSAPP_ADMIN_PHONE_NUMBER_ID", adminNumber)
	t.Setenv("WHATSAPP_ADMIN_ACCESS_TOKEN", "admin-token")
	t.Setenv("WHATSAPP_ADMIN_WABA_ID", adminWaba)
	t.Setenv("FILE_STORAGE_DIR", t.TempDir())
	t.Setenv("MOCK_PAYMENT_APPROVE_AFTER", "1h")
	t.Setenv("PAYMENT_TIMEOUT", "1h")

	base, c, _, app := setupIntegration(t)
	startWorker(t, app, base)
	ctx := context.Background()
	const owner = "260977000111"
	sqlCount := func(q string, args ...any) int64 {
		var n int64
		base.DB.Raw(q, args...).Scan(&n)
		return n
	}
	status := func(waba, name string) string {
		var s string
		base.DB.Raw("SELECT status FROM message_templates WHERE waba_id = ? AND name = ?", waba, name).Scan(&s)
		return s
	}

	// The worker submits the admin number's templates when it starts.
	waitFor(t, "admin templates submitted", func() bool {
		return sqlCount("SELECT count(*) FROM message_templates WHERE waba_id = ?", adminWaba) == int64(len(templates.AdminTemplates))
	})
	created := func(waba string) []graphCall {
		var out []graphCall
		for _, g := range graph.callsTo("/v24.0/" + waba + "/message_templates") {
			if g.Body != nil {
				out = append(out, g)
			}
		}
		return out
	}
	for _, g := range created(adminWaba) {
		if g.Auth != "Bearer admin-token" || g.Body["language"] != "en" {
			t.Fatalf("admin template request: %+v", g)
		}
		if g.Body["name"] == templates.LoginCode && g.Body["category"] != "AUTHENTICATION" {
			t.Fatalf("login code template: %+v", g.Body)
		}
	}

	// A shop connects its number: its customer templates go for review.
	code, env := signup(c, "Mama Joy's Kitchen", "", "joy@example.com", "0977000111")
	if code != http.StatusCreated {
		t.Fatalf("signup: %d %s", code, env.Message)
	}
	auth := bearer(decode[struct {
		Session session `json:"session"`
	}](t, env.Data).Session.AccessToken)
	if code, env := c.do(http.MethodPost, "/api/v1/channels/whatsapp", map[string]string{
		"phone_number_id": shopNumber, "waba_id": shopWaba, "access_token": "shop-token",
	}, auth); code != http.StatusCreated {
		t.Fatalf("connect: %d %s", code, env.Message)
	}
	waitFor(t, "shop templates submitted", func() bool {
		return sqlCount("SELECT count(*) FROM message_templates WHERE waba_id = ?", shopWaba) == int64(len(templates.ShopTemplates))
	})
	for _, g := range created(shopWaba) {
		comps, _ := g.Body["components"].([]any)
		if g.Auth != "Bearer shop-token" || g.Body["category"] != "UTILITY" || len(comps) == 0 ||
			comps[0].(map[string]any)["example"] == nil {
			t.Fatalf("shop template request: %+v", g)
		}
	}
	if status(shopWaba, templates.OrderPreparing) != "PENDING" {
		t.Fatalf("status after submit: %q", status(shopWaba, templates.OrderPreparing))
	}

	// Meta's reviews come in by webhook.
	for _, r := range []struct{ waba, name, event string }{
		{adminWaba, templates.OwnerNewOrder, "APPROVED"},
		{shopWaba, templates.OrderPreparing, "APPROVED"},
		{shopWaba, templates.OrderCancelled, "REJECTED"},
		{shopWaba, "hello_world", "APPROVED"}, // not ours: ignored
	} {
		if code := c.postWebhook(templateReview(r.waba, r.name, r.event), nil); code != http.StatusOK {
			t.Fatalf("review webhook: %d", code)
		}
	}
	waitFor(t, "reviews recorded", func() bool {
		return sqlCount("SELECT count(*) FROM inbound_events WHERE kind = 'template' AND status <> 'pending'") == 4
	})
	if status(adminWaba, templates.OwnerNewOrder) != "APPROVED" || status(shopWaba, templates.OrderPreparing) != "APPROVED" ||
		status(shopWaba, templates.OrderCancelled) != "REJECTED" || sqlCount("SELECT count(*) FROM message_templates WHERE name = 'hello_world'") != 0 {
		t.Fatal("review results not recorded")
	}
	code, env = c.do(http.MethodGet, "/api/v1/channels/templates", nil, auth)
	var list []templates.Template
	_ = json.Unmarshal(env.Data, &list)
	if code != http.StatusOK || len(list) != len(templates.ShopTemplates) {
		t.Fatalf("template list: %d %s", code, env.Data)
	}
	if code, env := c.do(http.MethodPost, "/api/v1/channels/templates/sync", nil, auth); code != http.StatusAccepted {
		t.Fatalf("sync: %d %s", code, env.Message)
	}

	// A customer writes, and later orders. The owner hasn't written to the
	// admin number in a day, so they get the approved new order template.
	code, env = c.do(http.MethodPost, "/api/v1/products", map[string]any{"name": "Nshima with T-bone", "price_ngwee": 8500, "stock_qty": 5}, auth)
	if code != http.StatusCreated {
		t.Fatalf("product: %d %s", code, env.Message)
	}
	productID := uuid.MustParse(decode[struct {
		ID string `json:"id"`
	}](t, env.Data).ID)
	if code := c.postWebhook(webhookBody(shopNumber, []map[string]any{textMessage(customerWa, "wamid.T1", "hi")}, nil), nil); code != http.StatusOK {
		t.Fatalf("webhook: %d", code)
	}
	waitFor(t, "menu sent", func() bool { return len(graph.sends()) == 1 })

	var tenantID, customerID, convID string
	base.DB.Raw("SELECT tenant_id FROM shops WHERE display_name = 'Mama Joy''s Kitchen'").Scan(&tenantID)
	base.DB.Raw("SELECT id::text FROM customers WHERE wa_id = ?", customerWa).Scan(&customerID)
	base.DB.Raw("SELECT id::text FROM conversations").Scan(&convID)
	scoped := db.ForTenant(base.DB, tenantID)
	svc := NewServices(app)
	cust, conv := uuid.MustParse(customerID), uuid.MustParse(convID)
	if _, err := svc.Orders.AddItem(scoped, cust, productID, nil, 2); err != nil {
		t.Fatal(err)
	}
	cart, err := svc.Orders.SetFulfilment(scoped, cust, orders.FulfilPickup, "")
	if err != nil {
		t.Fatal(err)
	}
	order, _, err := svc.Orders.Place(ctx, scoped, orders.PlaceRequest{CustomerID: cust, ConversationID: &conv, CartID: cart.ID, IdempotencyKey: "t1"})
	if err != nil {
		t.Fatal(err)
	}
	ownerSends := func() []graphCall {
		var out []graphCall
		for _, g := range graph.sends() {
			if g.Auth == "Bearer admin-token" && g.Body["to"] == owner {
				out = append(out, g)
			}
		}
		return out
	}
	waitFor(t, "owner sent the new order template", func() bool { return len(ownerSends()) == 1 })
	tm := templateOf(ownerSends()[0])
	comps, _ := tm["components"].([]any)
	if tm["name"] != templates.OwnerNewOrder || len(comps) != 2 {
		t.Fatalf("owner template: %+v", ownerSends()[0].Body)
	}
	params := comps[0].(map[string]any)["parameters"].([]any)
	payload := comps[1].(map[string]any)["parameters"].([]any)[0].(map[string]any)["payload"]
	if params[0].(map[string]any)["text"] != "1" || params[1].(map[string]any)["text"] != "Mama Joy's Kitchen" ||
		params[2].(map[string]any)["text"] != "Mutale Banda" || payload != sellerbot.ActionID(tenantID, "sv:"+order.ID.String()) {
		t.Fatalf("owner template values: %v %v", params, payload)
	}

	// A day passes with no word from the customer. Paid has no approved
	// template, so the customer hears nothing; preparing has one.
	base.DB.Exec("UPDATE conversations SET window_expires_at = now() - interval '1 hour'")
	shopSends := func() []graphCall {
		var out []graphCall
		for _, g := range graph.sends() {
			if g.Auth == "Bearer shop-token" {
				out = append(out, g)
			}
		}
		return out
	}
	if _, err := svc.Orders.Move(ctx, scoped, order.ID, orders.StatusPaid, orders.ActorPayment, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Orders.Move(ctx, scoped, order.ID, orders.StatusPreparing, orders.ActorUser(uuid.New()), ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "customer sent the preparing template", func() bool { return len(shopSends()) == 2 })
	time.Sleep(300 * time.Millisecond)
	sent := shopSends()
	if len(sent) != 2 || templateOf(sent[1])["name"] != templates.OrderPreparing || sent[1].Body["to"] != customerWa {
		t.Fatalf("customer sends: %+v", sent)
	}
	params = templateOf(sent[1])["components"].([]any)[0].(map[string]any)["parameters"].([]any)
	if params[0].(map[string]any)["text"] != "Mama Joy's Kitchen" || params[1].(map[string]any)["text"] != "1" {
		t.Fatalf("customer template values: %v", params)
	}
	// Free text to that conversation is still refused.
	if _, err := svc.Conversations.Queue(ctx, scoped, conv, channel.OutboundMessage{Type: channel.TypeText, Text: "hello?"}, nil); !errors.Is(err, conversations.ErrWindowClosed) {
		t.Fatalf("free text after 24 hours: %v", err)
	}

	// A general notice: nothing goes until its template is approved, and
	// then the text travels on one line.
	notify := func(text string) {
		t.Helper()
		if err := base.DB.Transaction(func(tx *gorm.DB) error {
			return sellerbot.NotifyOwners(ctx, app, tx, tenantID, text)
		}); err != nil {
			t.Fatal(err)
		}
	}
	notify("Check payment P1.\nIt looks wrong.")
	time.Sleep(500 * time.Millisecond)
	if len(ownerSends()) != 1 {
		t.Fatal("a notice went without an approved template")
	}
	if code := c.postWebhook(templateReview(adminWaba, templates.OwnerNotice, "APPROVED"), nil); code != http.StatusOK {
		t.Fatalf("review webhook: %d", code)
	}
	waitFor(t, "notice approved", func() bool { return status(adminWaba, templates.OwnerNotice) == "APPROVED" })
	notify("Check payment P2.\nIt looks wrong.")
	waitFor(t, "notice sent", func() bool { return len(ownerSends()) == 2 })
	params = templateOf(ownerSends()[1])["components"].([]any)[0].(map[string]any)["parameters"].([]any)
	if params[1].(map[string]any)["text"] != "Check payment P2. It looks wrong." {
		t.Fatalf("notice values: %v", params)
	}

	// Once the owner writes to the admin number, free messages go again.
	ownerWrote(t, base, owner)
	notify("Back to normal.")
	waitFor(t, "free notice sent", func() bool { return len(ownerSends()) == 3 })
	if s := ownerSends()[2]; s.Body["type"] != "text" || !strings.Contains(textOf(s), "Back to normal.") {
		t.Fatalf("free notice: %+v", s.Body)
	}
}
