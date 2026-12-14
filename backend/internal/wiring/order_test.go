package wiring

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ChisomoM/kantemba360/backend/global"
	"github.com/ChisomoM/kantemba360/backend/pkg/queue"

	"github.com/jackc/pgx/v5/pgxpool"
)

// ownerWrote records that the owner wrote to the admin number in the last
// day, so the seller bot may send them free messages.
func ownerWrote(t *testing.T, base *Base, waID string) {
	t.Helper()
	if err := base.DB.Exec(`INSERT INTO seller_sessions (wa_id, window_expires_at) VALUES (?, now() + interval '1 day')
		ON CONFLICT (wa_id) DO UPDATE SET window_expires_at = EXCLUDED.window_expires_at`, waID).Error; err != nil {
		t.Fatal(err)
	}
}

// startWorker runs the background jobs the way cmd/worker does.
func startWorker(t *testing.T, app *global.App, base *Base) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	pool, err := pgxpool.New(ctx, os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	registry := queue.NewRegistry()
	RegisterWorkers(registry, app, base.DB)
	worker, err := queue.NewWorkerClient(pool, registry, queue.WorkerConfig{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := worker.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		stopCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		_ = worker.Stop(stopCtx)
	})
}

// choices lists the button and list-row ids of a sent message.
func choices(c graphCall) []string {
	i, _ := c.Body["interactive"].(map[string]any)
	a, _ := i["action"].(map[string]any)
	var out []string
	if bs, ok := a["buttons"].([]any); ok {
		for _, b := range bs {
			r, _ := b.(map[string]any)["reply"].(map[string]any)
			out = append(out, fmt.Sprint(r["id"]))
		}
	}
	if ss, ok := a["sections"].([]any); ok {
		for _, s := range ss {
			rows, _ := s.(map[string]any)["rows"].([]any)
			for _, r := range rows {
				out = append(out, fmt.Sprint(r.(map[string]any)["id"]))
			}
		}
	}
	return out
}

func pick(t *testing.T, c graphCall, prefix string) string {
	t.Helper()
	for _, id := range choices(c) {
		if strings.HasPrefix(id, prefix) {
			return id
		}
	}
	t.Fatalf("no choice starting %q in %q (%v)", prefix, textOf(c), choices(c))
	return ""
}

func replyMessage(from, id, replyID string) map[string]any {
	return map[string]any{
		"from": from, "id": id, "type": "interactive",
		"timestamp": fmt.Sprint(time.Now().Unix()),
		"interactive": map[string]any{
			"type": "button_reply", "button_reply": map[string]string{"id": replyID, "title": "tap"},
		},
	}
}

// TestWhatsAppOrder: a customer orders in WhatsApp with buttons, the shop
// gets told and sees it in the dashboard, and stock goes down once.
func TestWhatsAppOrder(t *testing.T) {
	graph := &fakeGraph{}
	srv := httptest.NewServer(graph)
	t.Cleanup(srv.Close)
	t.Setenv("WHATSAPP_APP_SECRET", appSecret)
	t.Setenv("WHATSAPP_VERIFY_TOKEN", verifyToken)
	t.Setenv("WHATSAPP_GRAPH_URL", srv.URL)
	t.Setenv("WHATSAPP_ADMIN_PHONE_NUMBER_ID", adminNumber)
	t.Setenv("WHATSAPP_ADMIN_ACCESS_TOKEN", "admin-token")
	t.Setenv("FILE_STORAGE_DIR", t.TempDir())
	t.Setenv("MOCK_PAYMENT_APPROVE_AFTER", "1h") // the shop marks it paid by hand below
	t.Setenv("PAYMENT_TIMEOUT", "1h")

	base, c, _, app := setupIntegration(t)
	startWorker(t, app, base)
	stock := func(name string) int {
		t.Helper()
		var n int
		if err := base.DB.Raw("SELECT stock_qty FROM products WHERE name = ?", name).Scan(&n).Error; err != nil {
			t.Fatal(err)
		}
		return n
	}

	// The shop signs up, connects its number and offers delivery for K30.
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
	if code, env := c.do(http.MethodPut, "/api/v1/shops/me", map[string]any{
		"delivery_options": map[string]any{"pickup": true, "delivery": true, "delivery_fee_ngwee": 3000},
	}, auth); code != http.StatusOK {
		t.Fatalf("delivery options: %d %s", code, env.Message)
	}

	// It adds a category and a product with a photo.
	code, env = c.do(http.MethodPost, "/api/v1/categories", map[string]any{"name": "Meals"}, auth)
	if code != http.StatusCreated {
		t.Fatalf("category: %d %s", code, env.Message)
	}
	catID := decode[struct {
		ID string `json:"id"`
	}](t, env.Data).ID
	code, env = c.do(http.MethodPost, "/api/v1/products", map[string]any{
		"category_id": catID, "name": "Nshima with T-bone", "description": "With rape and beans.",
		"price_ngwee": 8500, "stock_qty": 5,
	}, auth)
	if code != http.StatusCreated {
		t.Fatalf("product: %d %s", code, env.Message)
	}
	productID := decode[struct {
		ID string `json:"id"`
	}](t, env.Data).ID
	if code, env := c.do(http.MethodPost, "/api/v1/products/"+productID+"/images", map[string]string{"url": "https://cdn.example.com/tbone.jpg"}, auth); code != http.StatusCreated {
		t.Fatalf("photo: %d %s", code, env.Message)
	}
	// An uploaded photo is stored and served back.
	png := append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{0}, 2<<20)...) // 2 MB, over the usual body limit
	var form bytes.Buffer
	mw := multipart.NewWriter(&form)
	fw, _ := mw.CreateFormFile("file", "plate.png")
	_, _ = fw.Write(png)
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/products/"+productID+"/images", &form)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", auth["Authorization"])
	rec := httptest.NewRecorder()
	c.e.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body.String())
	}
	var link string
	base.DB.Raw("SELECT url FROM product_images WHERE storage_key <> ''").Scan(&link)
	if !strings.HasPrefix(link, "http://localhost:8080/files/media/") {
		t.Fatalf("uploaded photo link: %q", link)
	}
	if code, body := c.getRaw(strings.TrimPrefix(link, "http://localhost:8080")); code != http.StatusOK || len(body) != len(png) {
		t.Fatalf("serve photo: %d, %d bytes", code, len(body))
	}
	if code, _ := c.getRaw("/files/media/..%2f..%2fetc/passwd"); code != http.StatusNotFound {
		t.Fatalf("path escape: %d", code)
	}
	if code, _ := c.do(http.MethodPost, "/api/v1/products", map[string]any{"name": "Free lunch", "price_ngwee": 0}, auth); code != http.StatusBadRequest {
		t.Fatalf("zero price accepted: %d", code)
	}

	// The customer orders with taps.
	var n int64
	send := func(msg map[string]any) graphCall {
		t.Helper()
		before := len(graph.sends())
		if code := c.postWebhook(webhookBody(shopNumber, []map[string]any{msg}, nil), nil); code != http.StatusOK {
			t.Fatalf("webhook: %d", code)
		}
		waitFor(t, "reply to "+fmt.Sprint(msg["id"]), func() bool {
			return graph.count(func(g graphCall) bool { return g.Auth == "Bearer shop-token" && g.Body["type"] != nil }) > countShop(graph, before)
		})
		s := graph.sends()
		for i := len(s) - 1; i >= 0; i-- {
			if s[i].Auth == "Bearer shop-token" {
				return s[i]
			}
		}
		t.Fatal("no reply")
		return graphCall{}
	}
	tap := func(id string) graphCall {
		t.Helper()
		return send(replyMessage(customerWa, fmt.Sprintf("wamid.TAP%d", atomic.AddInt64(&n, 1)), id))
	}

	menu := send(textMessage(customerWa, "wamid.HI", "hi"))
	if !strings.Contains(textOf(menu), "welcome to Mama Joy's Kitchen") {
		t.Fatalf("menu: %q", textOf(menu))
	}
	cats := tap(pick(t, menu, "b"))
	products := tap(pick(t, cats, "c:"+catID))
	product := tap(pick(t, products, "p:"+productID))
	i, _ := product.Body["interactive"].(map[string]any)
	header, _ := i["header"].(map[string]any)
	if !strings.Contains(textOf(product), "K85.00") || header["type"] != "image" {
		t.Fatalf("product view: %q header %v", textOf(product), header)
	}
	added := tap(pick(t, product, "a:"))
	if !strings.Contains(textOf(added), "1 item, K85.00") {
		t.Fatalf("added: %q", textOf(added))
	}
	added = tap(pick(t, added, "a:")) // "Add one more"
	if !strings.Contains(textOf(added), "2 items, K170.00") {
		t.Fatalf("added again: %q", textOf(added))
	}
	how := tap(pick(t, added, "ko"))
	ask := tap(pick(t, how, "f:delivery"))
	if !strings.Contains(textOf(ask), "delivery address") {
		t.Fatalf("address prompt: %q", textOf(ask))
	}
	summary := send(textMessage(customerWa, "wamid.ADDR", "Plot 12, Chalala, near the filling station"))
	if s := textOf(summary); !strings.Contains(s, "Delivery  K30.00") || !strings.Contains(s, "Total K200.00") || !strings.Contains(s, "Chalala") {
		t.Fatalf("summary: %q", s)
	}
	confirm := pick(t, summary, "y:")
	if stock("Nshima with T-bone") != 5 {
		t.Fatal("stock taken before the order was placed")
	}
	placed := tap(confirm)
	if s := textOf(placed); !strings.Contains(s, "order #1 is placed. Total K200.00") || !strings.Contains(s, "+260 97 123 4567") {
		t.Fatalf("placed: %q", textOf(placed))
	}
	if got := stock("Nshima with T-bone"); got != 3 {
		t.Fatalf("stock after order: %d", got)
	}

	// The owner hears about it on the admin number.
	waitFor(t, "seller told", func() bool {
		return graph.count(func(g graphCall) bool {
			return g.Auth == "Bearer admin-token" && g.Body["to"] == "260977000111" && strings.Contains(textOf(g), "New order #1 from Mutale Banda")
		}) == 1
	})

	// A second tap on Confirm places nothing new.
	again := tap(confirm)
	if !strings.Contains(textOf(again), "already placed as #1") {
		t.Fatalf("second confirm: %q", textOf(again))
	}
	if got := stock("Nshima with T-bone"); got != 3 {
		t.Fatalf("stock after a second confirm: %d", got)
	}
	var orders int64
	base.DB.Raw("SELECT count(*) FROM orders").Scan(&orders)
	if orders != 1 {
		t.Fatalf("orders: %d", orders)
	}

	// The dashboard shows it.
	code, env = c.do(http.MethodGet, "/api/v1/orders", nil, auth)
	list := decode[struct {
		Items []struct {
			ID           string `json:"id"`
			Number       int64  `json:"number"`
			Status       string `json:"status"`
			TotalNgwee   int64  `json:"total_ngwee"`
			CustomerName string `json:"customer_name"`
			Address      string `json:"address"`
			Items        []struct {
				Qty int `json:"qty"`
			} `json:"items"`
		} `json:"items"`
		Total int64 `json:"total"`
	}](t, env.Data)
	if code != http.StatusOK || list.Total != 1 || list.Items[0].Number != 1 || list.Items[0].TotalNgwee != 20000 ||
		list.Items[0].Status != "awaiting_payment" || list.Items[0].CustomerName != "Mutale Banda" || list.Items[0].Items[0].Qty != 2 {
		t.Fatalf("orders list: %d %s", code, env.Data)
	}
	orderID := list.Items[0].ID

	// The shop moves it on; the customer is told; a bad move is refused.
	if code, _ := c.do(http.MethodPut, "/api/v1/orders/"+orderID+"/status", map[string]string{"status": "completed"}, auth); code != http.StatusConflict {
		t.Fatalf("awaiting_payment to completed: %d", code)
	}
	for _, st := range []string{"paid", "ready"} {
		if code, env := c.do(http.MethodPut, "/api/v1/orders/"+orderID+"/status", map[string]string{"status": st}, auth); code != http.StatusOK {
			t.Fatalf("move to %s: %d %s", st, code, env.Message)
		}
	}
	waitFor(t, "customer told it's ready", func() bool {
		return graph.count(func(g graphCall) bool {
			return g.Auth == "Bearer shop-token" && strings.Contains(textOf(g), "#1") && strings.Contains(strings.ToLower(textOf(g)), "ready")
		}) >= 1
	})

	// Cancelling puts the stock back, once.
	for range 2 {
		if code, env := c.do(http.MethodPut, "/api/v1/orders/"+orderID+"/status", map[string]string{"status": "cancelled"}, auth); code != http.StatusOK {
			t.Fatalf("cancel: %d %s", code, env.Message)
		}
	}
	if got := stock("Nshima with T-bone"); got != 5 {
		t.Fatalf("stock after cancel: %d", got)
	}
	waitFor(t, "customer told it's cancelled", func() bool {
		return graph.count(func(g graphCall) bool { return strings.Contains(textOf(g), "#1 has been cancelled") }) == 1
	})

	// Another shop sees none of it.
	code, env = signup(c, "Chilenje Hardware", "", "tools@example.com", "0761234567")
	if code != http.StatusCreated {
		t.Fatalf("second signup: %d", code)
	}
	other := bearer(decode[struct {
		Session session `json:"session"`
	}](t, env.Data).Session.AccessToken)
	if _, env := c.do(http.MethodGet, "/api/v1/orders", nil, other); !strings.Contains(string(env.Data), `"total":0`) {
		t.Fatalf("other shop sees orders: %s", env.Data)
	}
	if code, _ := c.do(http.MethodGet, "/api/v1/orders/"+orderID, nil, other); code != http.StatusNotFound {
		t.Fatalf("other shop reads the order: %d", code)
	}
	if code, _ := c.do(http.MethodGet, "/api/v1/products/"+productID, nil, other); code != http.StatusNotFound {
		t.Fatalf("other shop reads the product: %d", code)
	}

	// "Talk to us" hands the chat to a person.
	cart := send(textMessage(customerWa, "wamid.MENU2", "menu"))
	tap(pick(t, cart, "h"))
	var mode string
	base.DB.Raw("SELECT mode FROM conversations").Scan(&mode)
	if mode != "human" {
		t.Fatalf("mode after talk to us: %q", mode)
	}
}

// countShop counts message sends through the shop's number among the first n sends.
func countShop(g *fakeGraph, n int) int {
	s := g.sends()
	if n > len(s) {
		n = len(s)
	}
	c := 0
	for _, x := range s[:n] {
		if x.Auth == "Bearer shop-token" {
			c++
		}
	}
	return c
}
