package wiring

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/ChisomoM/kantemba360/backend/pkg/payments"
)

func TestWhatsAppPayment(t *testing.T) {
	graph := &fakeGraph{}
	srv := httptest.NewServer(graph)
	t.Cleanup(srv.Close)
	t.Setenv("WHATSAPP_APP_SECRET", appSecret)
	t.Setenv("WHATSAPP_VERIFY_TOKEN", verifyToken)
	t.Setenv("WHATSAPP_GRAPH_URL", srv.URL)
	t.Setenv("WHATSAPP_ADMIN_PHONE_NUMBER_ID", adminNumber)
	t.Setenv("WHATSAPP_ADMIN_ACCESS_TOKEN", "admin-token")
	t.Setenv("FILE_STORAGE_DIR", t.TempDir())
	t.Setenv("MOCK_PAYMENT_SECRET", "mock-secret")
	t.Setenv("MOCK_PAYMENT_APPROVE_AFTER", "1h") // success comes by callback here
	t.Setenv("PAYMENT_POLL_EVERY", "100ms")
	t.Setenv("PAYMENT_TIMEOUT", "1500ms")

	base, c, _, app := setupIntegration(t)
	startWorker(t, app, base)
	mock := app.Payments.(*payments.Mock)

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
	ownerWrote(t, base, "260977000111")
	code, env = c.do(http.MethodPost, "/api/v1/products", map[string]any{"name": "Chicken and chips", "price_ngwee": 6000, "stock_qty": 10}, auth)
	if code != http.StatusCreated {
		t.Fatalf("product: %d %s", code, env.Message)
	}
	productID := decode[struct {
		ID string `json:"id"`
	}](t, env.Data).ID

	var n int64
	last := func() graphCall {
		s := graph.sends()
		for i := len(s) - 1; i >= 0; i-- {
			if s[i].Auth == "Bearer shop-token" {
				return s[i]
			}
		}
		return graphCall{}
	}
	send := func(msg map[string]any) graphCall {
		t.Helper()
		before := countShop(graph, len(graph.sends()))
		if code := c.postWebhook(webhookBody(shopNumber, []map[string]any{msg}, nil), nil); code != http.StatusOK {
			t.Fatalf("webhook: %d", code)
		}
		waitFor(t, "reply to "+fmt.Sprint(msg["id"]), func() bool { return countShop(graph, len(graph.sends())) > before })
		return last()
	}
	tap := func(id string) graphCall {
		t.Helper()
		return send(replyMessage(customerWa, fmt.Sprintf("wamid.PAY%d", atomic.AddInt64(&n, 1)), id))
	}
	order := func() (graphCall, string) {
		t.Helper()
		tap("a:" + productID)
		summary := tap("ko")
		placed := tap(pick(t, summary, "y:"))
		var id string
		base.DB.Raw("SELECT id FROM orders ORDER BY number DESC LIMIT 1").Scan(&id)
		return placed, id
	}
	status := func(orderID string) string {
		var s string
		base.DB.Raw("SELECT status FROM orders WHERE id = ?", orderID).Scan(&s)
		return s
	}
	customerSaw := func(part string) int {
		return graph.count(func(g graphCall) bool { return g.Auth == "Bearer shop-token" && strings.Contains(textOf(g), part) })
	}
	ownerSaw := func(part string) int {
		return graph.count(func(g graphCall) bool { return g.Auth == "Bearer admin-token" && strings.Contains(textOf(g), part) })
	}

	send(textMessage(customerWa, "wamid.HI", "hi"))

	// 1. Placing an order sends a prompt to the customer's own number.
	placed, order1 := order()
	if s := textOf(placed); !strings.Contains(s, "order #1 is placed") || !strings.Contains(s, "+260 97 123 4567") || pick(t, placed, "pn:") != "pn:"+order1 {
		t.Fatalf("placed: %q %v", s, choices(placed))
	}
	var ref string
	waitFor(t, "prompt handed to the gateway", func() bool {
		base.DB.Raw("SELECT reference FROM payment_requests WHERE order_id = ? AND provider_ref <> '' AND sent_at IS NOT NULL", order1).Scan(&ref)
		return ref != ""
	})

	// An unsigned or wrongly signed callback is refused.
	cb, _ := json.Marshal(payments.MockCallback{Reference: ref, Status: payments.StatusSucceeded, AmountNgwee: 6000})
	callback := func(body []byte, sig string) int {
		req := httptest.NewRequest(http.MethodPost, "/webhooks/payments/mock", strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		if sig != "" {
			req.Header.Set("X-Mock-Signature", sig)
		}
		rec := httptest.NewRecorder()
		c.e.ServeHTTP(rec, req)
		return rec.Code
	}
	if code := callback(cb, ""); code != http.StatusUnauthorized {
		t.Fatalf("unsigned callback: %d", code)
	}
	if code := callback(cb, (&payments.Mock{Secret: "wrong"}).Sign(cb)); code != http.StatusUnauthorized {
		t.Fatalf("badly signed callback: %d", code)
	}
	if status(order1) != "awaiting_payment" {
		t.Fatalf("order paid by a bad callback: %s", status(order1))
	}

	// A signed callback marks it paid, once, however often it comes.
	for range 3 {
		if code := callback(cb, mock.Sign(cb)); code != http.StatusOK {
			t.Fatalf("signed callback: %d", code)
		}
	}
	if status(order1) != "paid" {
		t.Fatalf("order after callback: %s", status(order1))
	}
	waitFor(t, "customer and owner told it's paid", func() bool {
		return customerSaw("Payment received for order #1") == 1 && ownerSaw("Order #1 is paid: K60.00") == 1
	})
	var applied, settled, refused int64
	base.DB.Raw("SELECT count(*) FROM payment_callbacks WHERE outcome = 'applied: succeeded'").Scan(&applied)
	base.DB.Raw("SELECT count(*) FROM payment_callbacks WHERE outcome = 'already settled'").Scan(&settled)
	base.DB.Raw("SELECT count(*) FROM payment_callbacks WHERE NOT signature_ok").Scan(&refused)
	if applied != 1 || settled != 2 || refused != 2 {
		t.Fatalf("callbacks: applied %d, settled %d, refused %d", applied, settled, refused)
	}
	var events int64
	base.DB.Raw("SELECT count(*) FROM order_events WHERE order_id = ? AND to_status = 'paid' AND actor = 'payment'", order1).Scan(&events)
	if events != 1 {
		t.Fatalf("paid events: %d", events)
	}
	// A paid order can't be charged again from the dashboard.
	if code, _ := c.do(http.MethodPost, "/api/v1/orders/"+order1+"/payments", map[string]string{}, auth); code != http.StatusConflict {
		t.Fatalf("charge a paid order: %d", code)
	}

	// 2. A prompt nobody answers expires; the customer can retry with another number.
	_, order2 := order()
	waitFor(t, "unanswered prompt expires", func() bool { return status(order2) == "payment_failed" })
	waitFor(t, "customer offered a retry", func() bool { return customerSaw("Payment for order #2 (K60.00) didn't go through") == 1 })
	failed := last()
	if got := choices(failed); len(got) != 3 || got[0] != "pr:"+order2 || got[1] != "pn:"+order2 || got[2] != "pc:"+order2 {
		t.Fatalf("retry buttons: %v", got)
	}
	waitFor(t, "owner told it failed", func() bool { return ownerSaw("Payment for order #2 (K60.00) didn't go through") == 1 })

	ask := tap("pn:" + order2)
	if !strings.Contains(textOf(ask), "Which mobile money number") {
		t.Fatalf("number prompt: %q", textOf(ask))
	}
	if bad := send(textMessage(customerWa, "wamid.BADNUM", "12345")); !strings.Contains(textOf(bad), "doesn't look like a Zambian mobile number") {
		t.Fatalf("bad number: %q", textOf(bad))
	}
	sent := send(textMessage(customerWa, "wamid.NUM", "096 000 0000"))
	if !strings.Contains(textOf(sent), "+260 96 000 0000") || status(order2) != "awaiting_payment" {
		t.Fatalf("second prompt: %q (%s)", textOf(sent), status(order2))
	}
	// That wallet has no money, so it fails straight away.
	waitFor(t, "second prompt fails", func() bool {
		return customerSaw("there wasn't enough money in the mobile money account") == 1 && status(order2) == "payment_failed"
	})

	// Another customer's buttons do nothing to this order.
	other := send(replyMessage("260955111222", "wamid.OTHER", "pc:"+order2))
	if status(order2) != "payment_failed" || !strings.Contains(textOf(other), "welcome") {
		t.Fatalf("stranger cancelled: %s %q", status(order2), textOf(other))
	}

	// The customer gives up; the order is cancelled and the stock comes back.
	cancelled := tap("pc:" + order2)
	if !strings.Contains(textOf(cancelled), "Order #2 is cancelled") || status(order2) != "cancelled" {
		t.Fatalf("cancel: %q (%s)", textOf(cancelled), status(order2))
	}
	var stock int
	base.DB.Raw("SELECT stock_qty FROM products WHERE id = ?", productID).Scan(&stock)
	if stock != 9 {
		t.Fatalf("stock: %d", stock)
	}
	waitFor(t, "owner told of the cancel", func() bool { return ownerSaw("Order #2 from Mutale Banda was cancelled by the customer") == 1 })

	// The dashboard lists the attempts, newest first.
	code, env = c.do(http.MethodGet, "/api/v1/orders/"+order2+"/payments", nil, auth)
	attempts := decode[[]struct {
		Status string `json:"status"`
		MSISDN string `json:"msisdn"`
	}](t, env.Data)
	if code != http.StatusOK || len(attempts) != 2 || attempts[0].Status != "failed" || attempts[0].MSISDN != "260960000000" || attempts[1].Status != "expired" {
		t.Fatalf("attempts: %d %s", code, env.Data)
	}
}
