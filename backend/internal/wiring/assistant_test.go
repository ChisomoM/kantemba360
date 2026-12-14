package wiring

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/ChisomoM/kantemba360/backend/pkg/llm"
)

// scriptedAI stands in for the model: each customer turn runs the next
// script, which calls tools the way the model would.
type scriptedAI struct {
	mu       sync.Mutex
	scripts  []func(req llm.Request, call func(name, input string) (string, bool)) (*llm.Result, error)
	requests []llm.Request
}

func (s *scriptedAI) then(f func(req llm.Request, call func(name, input string) (string, bool)) (*llm.Result, error)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.scripts = append(s.scripts, f)
}

func (s *scriptedAI) Run(ctx context.Context, req llm.Request, exec llm.Executor) (*llm.Result, error) {
	s.mu.Lock()
	s.requests = append(s.requests, req)
	if len(s.scripts) == 0 {
		s.mu.Unlock()
		return nil, errors.New("no script left")
	}
	f := s.scripts[0]
	s.scripts = s.scripts[1:]
	s.mu.Unlock()
	return f(req, func(name, input string) (string, bool) { return exec(ctx, name, json.RawMessage(input)) })
}

func (s *scriptedAI) last() llm.Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.requests[len(s.requests)-1]
}

func say(text string) *llm.Result { return &llm.Result{Text: text, Model: "scripted"} }

func TestWhatsAppAssistant(t *testing.T) {
	graph := &fakeGraph{}
	srv := httptest.NewServer(graph)
	t.Cleanup(srv.Close)
	t.Setenv("WHATSAPP_APP_SECRET", appSecret)
	t.Setenv("WHATSAPP_VERIFY_TOKEN", verifyToken)
	t.Setenv("WHATSAPP_GRAPH_URL", srv.URL)
	t.Setenv("WHATSAPP_ADMIN_PHONE_NUMBER_ID", adminNumber)
	t.Setenv("WHATSAPP_ADMIN_ACCESS_TOKEN", "admin-token")
	t.Setenv("FILE_STORAGE_DIR", t.TempDir())
	t.Setenv("MOCK_PAYMENT_APPROVE_AFTER", "1h")
	t.Setenv("PAYMENT_TIMEOUT", "1h")

	base, c, _, app := setupIntegration(t)
	ai := &scriptedAI{}
	app.AI = ai
	startWorker(t, app, base)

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
	for _, p := range []map[string]any{
		{"name": "Mealie meal 25kg", "description": "Breakfast mealie meal.", "price_ngwee": 25000, "stock_qty": 10},
		{"name": "Cooking oil 2L", "price_ngwee": 8000, "stock_qty": 3},
	} {
		if code, env := c.do(http.MethodPost, "/api/v1/products", p, auth); code != http.StatusCreated {
			t.Fatalf("product: %d %s", code, env.Message)
		}
	}

	// send posts a customer message and returns the shop's replies to it.
	var n int
	send := func(text string, replies int) []graphCall {
		t.Helper()
		n++
		before := countShop(graph, len(graph.sends()))
		if code := c.postWebhook(webhookBody(shopNumber, []map[string]any{textMessage(customerWa, fmt.Sprintf("wamid.AI%d", n), text)}, nil), nil); code != http.StatusOK {
			t.Fatalf("webhook: %d", code)
		}
		waitFor(t, "reply to "+text, func() bool { return countShop(graph, len(graph.sends())) >= before+replies })
		var out []graphCall
		for _, s := range graph.sends() {
			if s.Auth == "Bearer shop-token" {
				out = append(out, s)
			}
		}
		return out[before:]
	}
	joined := func(calls []graphCall) string {
		var parts []string
		for _, c := range calls {
			parts = append(parts, textOf(c))
		}
		return strings.Join(parts, " | ")
	}
	cartQty := func() int {
		var q int
		base.DB.Raw("SELECT coalesce(sum(qty), 0) FROM cart_items ci JOIN carts c ON c.id = ci.cart_id WHERE c.status = 'open'").Scan(&q)
		return q
	}

	// Commands still get the menu without asking the model.
	if menu := send("hi", 1); !strings.Contains(textOf(menu[0]), "welcome to Mama Joy's Kitchen") {
		t.Fatalf("menu: %q", textOf(menu[0]))
	}

	// 1. The model searches, finds the product by one word, and adds two.
	var mealieID string
	ai.then(func(req llm.Request, call func(string, string) (string, bool)) (*llm.Result, error) {
		out, isErr := call("search_products", `{"query":"mealie meals please"}`)
		if isErr || !strings.Contains(out, "Mealie meal 25kg") || !strings.Contains(out, "K250.00") {
			return nil, fmt.Errorf("search: %v %s", isErr, out)
		}
		var found struct {
			Products []struct{ ID string } `json:"products"`
		}
		_ = json.Unmarshal([]byte(out), &found)
		mealieID = found.Products[0].ID
		if out, isErr := call("add_to_cart", `{"product_id":"not-an-id","quantity":1}`); !isErr || !strings.Contains(out, "Search first") {
			return nil, fmt.Errorf("bad id: %v %s", isErr, out)
		}
		if out, isErr := call("add_to_cart", `{"product_id":"`+mealieID+`","quantity":2}`); isErr || !strings.Contains(out, "K500.00") {
			return nil, fmt.Errorf("add: %v %s", isErr, out)
		}
		if out, isErr := call("add_to_cart", `{"product_id":"`+mealieID+`","quantity":20}`); !isErr || !strings.Contains(out, "Not added") {
			return nil, fmt.Errorf("too many: %v %s", isErr, out)
		}
		return say("Yes! I've added 2 bags of *Mealie meal 25kg* to your cart, K500.00."), nil
	})
	got := send("Muli na mealie meal? I want 2", 1)
	if s := textOf(got[0]); !strings.Contains(s, "added 2 bags") {
		t.Fatalf("assistant reply: %q", s)
	}
	if q := cartQty(); q != 2 {
		t.Fatalf("cart quantity: %d", q)
	}
	req := ai.last()
	if !strings.Contains(req.Context, "Shop: Mama Joy's Kitchen") || !strings.Contains(req.Context, "picked up at the shop only") || !strings.Contains(req.System, "Bemba") {
		t.Fatalf("prompt: %q", req.Context)
	}
	if h := req.History; len(h) < 2 || h[len(h)-1].Text != "Muli na mealie meal? I want 2" || h[len(h)-1].Role != llm.RoleUser || h[len(h)-2].Role != llm.RoleAssistant {
		t.Fatalf("history: %+v", req.History)
	}

	// 2. Checkout ends on the flow's own buttons; the model can't confirm.
	ai.then(func(req llm.Request, call func(string, string) (string, bool)) (*llm.Result, error) {
		if !strings.Contains(req.Context, "2 items, K500.00") {
			return nil, fmt.Errorf("context: %s", req.Context)
		}
		if h := req.History; !strings.Contains(h[len(h)-2].Text, "added 2 bags") {
			return nil, fmt.Errorf("history lost the last reply: %+v", h)
		}
		if out, isErr := call("start_checkout", `{}`); isErr {
			return nil, errors.New(out)
		}
		if out, isErr := call("talk_to_shop", `{}`); !isErr || !strings.Contains(out, "Only one") {
			return nil, fmt.Errorf("second action: %v %s", isErr, out)
		}
		return say("Sure, please check your order below."), nil
	})
	got = send("ok let me order", 2)
	if s := joined(got); !strings.Contains(s, "check your order below") || !strings.Contains(s, "Please check your order") || !strings.Contains(s, "Total K500.00") {
		t.Fatalf("checkout: %q", s)
	}
	var confirm string
	for _, g := range got {
		for _, id := range choices(g) {
			if strings.HasPrefix(id, "y:") {
				confirm = id
			}
		}
	}
	if confirm == "" {
		t.Fatalf("no confirm button: %q", joined(got))
	}
	var orders int64
	base.DB.Raw("SELECT count(*) FROM orders").Scan(&orders)
	if orders != 0 {
		t.Fatal("an order was placed without the customer's tap")
	}
	n++
	if code := c.postWebhook(webhookBody(shopNumber, []map[string]any{replyMessage(customerWa, fmt.Sprintf("wamid.AI%d", n), confirm)}, nil), nil); code != http.StatusOK {
		t.Fatalf("confirm: %d", code)
	}
	waitFor(t, "order placed", func() bool {
		base.DB.Raw("SELECT count(*) FROM orders").Scan(&orders)
		return orders == 1
	})

	// 3. Orders and payment: only the customer's own, only when payable.
	ai.then(func(req llm.Request, call func(string, string) (string, bool)) (*llm.Result, error) {
		out, isErr := call("my_orders", `{}`)
		if isErr || !strings.Contains(out, `"number":1`) || !strings.Contains(out, "waiting for payment") || !strings.Contains(out, "2 x Mealie meal 25kg") {
			return nil, fmt.Errorf("orders: %v %s", isErr, out)
		}
		if out, isErr := call("pay_for_order", `{"order_number":7}`); !isErr || !strings.Contains(out, "no order #7") {
			return nil, fmt.Errorf("pay unknown: %v %s", isErr, out)
		}
		if out, isErr := call("pay_for_order", `{"order_number":1}`); isErr {
			return nil, errors.New(out)
		}
		return say("I'll send the payment request for order #1 again."), nil
	})
	got = send("pay my order", 2)
	if s := joined(got); !strings.Contains(s, "order #1 again") || !strings.Contains(s, "#1") {
		t.Fatalf("pay: %q", s)
	}

	// 4. A refusal or a failure falls back to the menu.
	ai.then(func(llm.Request, func(string, string) (string, bool)) (*llm.Result, error) {
		return &llm.Result{}, llm.ErrRefused
	})
	if got := send("tell me a story", 1); !strings.Contains(textOf(got[0]), "I can help with Mama Joy's Kitchen's products") {
		t.Fatalf("refusal: %q", textOf(got[0]))
	}
	ai.then(func(llm.Request, func(string, string) (string, bool)) (*llm.Result, error) {
		return nil, errors.New("overloaded")
	})
	if got := send("hello there friend", 1); !strings.Contains(textOf(got[0]), "What would you like to do?") || len(choices(got[0])) != 3 {
		t.Fatalf("failure: %q", textOf(got[0]))
	}

	// 5. Asking for a person hands the chat over.
	ai.then(func(req llm.Request, call func(string, string) (string, bool)) (*llm.Result, error) {
		if out, isErr := call("talk_to_shop", `{}`); isErr {
			return nil, errors.New(out)
		}
		return say("Let me get someone for you."), nil
	})
	if got := send("I want to speak to the owner", 1); !strings.Contains(textOf(got[0]), "Someone from Mama Joy's Kitchen will reply") {
		t.Fatalf("hand over: %q", textOf(got[0]))
	}
	var mode string
	base.DB.Raw("SELECT mode FROM conversations").Scan(&mode)
	if mode != "human" {
		t.Fatalf("conversation mode: %q", mode)
	}
}
