package wiring

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ChisomoM/kantemba360/backend/pkg/queue"
	"github.com/ChisomoM/kantemba360/backend/pkg/whatsapp"

	"github.com/jackc/pgx/v5/pgxpool"
)

// fakeGraph stands in for Meta's Graph API: it records every call and
// answers like Meta does.
type fakeGraph struct {
	mu        sync.Mutex
	calls     []graphCall
	n         int
	templates int
}

type graphCall struct {
	Path string
	Auth string
	Body map[string]any
}

func (g *fakeGraph) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	call := graphCall{Path: r.URL.Path, Auth: r.Header.Get("Authorization")}
	if b, _ := io.ReadAll(r.Body); len(b) > 0 {
		_ = json.Unmarshal(b, &call.Body)
	}
	g.calls = append(g.calls, call)
	w.Header().Set("Content-Type", "application/json")
	switch {
	case r.Method == http.MethodGet && call.Auth == "Bearer bad-token":
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"message":"Invalid OAuth access token","code":190}}`)
	case strings.HasSuffix(r.URL.Path, "/message_templates") && r.Method == http.MethodGet:
		_, _ = io.WriteString(w, `{"data":[]}`)
	case strings.HasSuffix(r.URL.Path, "/message_templates"):
		g.templates++
		fmt.Fprintf(w, `{"id":"tmpl%d","status":"PENDING","category":"UTILITY"}`, g.templates)
	case r.Method == http.MethodGet && r.URL.Path == "/download/media-photo":
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write(fakeJPEG)
	case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/media-photo"):
		fmt.Fprintf(w, `{"url":"http://%s/download/media-photo","mime_type":"image/jpeg"}`, r.Host)
	case r.Method == http.MethodGet:
		_, _ = io.WriteString(w, `{"id":"106540352242922","display_phone_number":"+1 555-078-3881","verified_name":"Test Number"}`)
	case call.Body["status"] == "read":
		_, _ = io.WriteString(w, `{"success":true}`)
	default:
		g.n++
		fmt.Fprintf(w, `{"messaging_product":"whatsapp","messages":[{"id":"wamid.OUT%d"}]}`, g.n)
	}
}

// fakeJPEG is what the fake Graph API serves as a photo a sender attached.
var fakeJPEG = append([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00}, make([]byte, 600)...)

// sends returns the message sends (not mark-as-read calls) made so far.
func (g *fakeGraph) sends() []graphCall {
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []graphCall
	for _, c := range g.calls {
		if c.Body != nil && c.Body["type"] != nil {
			out = append(out, c)
		}
	}
	return out
}

// callsTo returns the calls made to one path.
func (g *fakeGraph) callsTo(path string) []graphCall {
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []graphCall
	for _, c := range g.calls {
		if c.Path == path {
			out = append(out, c)
		}
	}
	return out
}

func (g *fakeGraph) count(pred func(graphCall) bool) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	n := 0
	for _, c := range g.calls {
		if pred(c) {
			n++
		}
	}
	return n
}

// textOf is the text of a sent message, plain or the body of buttons or a list.
func textOf(c graphCall) string {
	if t, ok := c.Body["text"].(map[string]any); ok {
		s, _ := t["body"].(string)
		return s
	}
	i, _ := c.Body["interactive"].(map[string]any)
	b, _ := i["body"].(map[string]any)
	s, _ := b["text"].(string)
	return s
}

const (
	appSecret   = "test-app-secret"
	verifyToken = "test-verify-token"
	shopNumber  = "106540352242922"
	adminNumber = "999000111222"
	customerWa  = "260971234567"
)

func webhookBody(phoneNumberID string, messages []map[string]any, statuses []map[string]any) []byte {
	value := map[string]any{
		"messaging_product": "whatsapp",
		"metadata":          map[string]string{"display_phone_number": "15550783881", "phone_number_id": phoneNumberID},
	}
	if len(messages) > 0 {
		from, _ := messages[0]["from"].(string)
		value["contacts"] = []map[string]any{{"wa_id": from, "profile": map[string]string{"name": "Mutale Banda"}}}
		value["messages"] = messages
	}
	if len(statuses) > 0 {
		value["statuses"] = statuses
	}
	b, _ := json.Marshal(map[string]any{
		"object": "whatsapp_business_account",
		"entry":  []map[string]any{{"id": "102290129340398", "changes": []map[string]any{{"field": "messages", "value": value}}}},
	})
	return b
}

func textMessage(from, id, text string) map[string]any {
	return map[string]any{
		"from": from, "id": id, "type": "text",
		"timestamp": fmt.Sprint(time.Now().Unix()),
		"text":      map[string]string{"body": text},
	}
}

func receipt(id, status string) map[string]any {
	return map[string]any{"id": id, "status": status, "timestamp": fmt.Sprint(time.Now().Unix()), "recipient_id": customerWa}
}

// postWebhook sends a webhook body, signed unless sig is given.
func (c client) postWebhook(body []byte, sig *string) int {
	c.t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/webhooks/whatsapp", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if sig == nil {
		req.Header.Set("X-Hub-Signature-256", whatsapp.SignatureHeader(appSecret, body))
	} else if *sig != "" {
		req.Header.Set("X-Hub-Signature-256", *sig)
	}
	rec := httptest.NewRecorder()
	c.e.ServeHTTP(rec, req)
	return rec.Code
}

func (c client) getRaw(path string) (int, string) {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	rec := httptest.NewRecorder()
	c.e.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestWhatsAppLoop(t *testing.T) {
	graph := &fakeGraph{}
	srv := httptest.NewServer(graph)
	t.Cleanup(srv.Close)
	t.Setenv("WHATSAPP_APP_SECRET", appSecret)
	t.Setenv("WHATSAPP_VERIFY_TOKEN", verifyToken)
	t.Setenv("WHATSAPP_GRAPH_URL", srv.URL)
	t.Setenv("WHATSAPP_ADMIN_PHONE_NUMBER_ID", adminNumber)
	t.Setenv("WHATSAPP_ADMIN_ACCESS_TOKEN", "admin-token")

	base, c, _, app := setupIntegration(t)
	sqlCount := func(query string, args ...any) int64 {
		t.Helper()
		var n int64
		if err := base.DB.Raw(query, args...).Scan(&n).Error; err != nil {
			t.Fatal(err)
		}
		return n
	}

	// The worker, exactly as cmd/worker runs it.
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

	// Meta's handshake when the webhook URL is saved.
	if code, body := c.getRaw("/webhooks/whatsapp?hub.mode=subscribe&hub.verify_token=" + verifyToken + "&hub.challenge=1158201444"); code != http.StatusOK || body != "1158201444" {
		t.Fatalf("verify: %d %q", code, body)
	}
	if code, _ := c.getRaw("/webhooks/whatsapp?hub.mode=subscribe&hub.verify_token=wrong&hub.challenge=1"); code != http.StatusForbidden {
		t.Fatalf("verify with a wrong token: %d", code)
	}

	// A shop signs up and connects its WhatsApp number.
	code, env := signup(c, "Mama Joy's Kitchen", "", "joy@example.com", "0971234567")
	if code != http.StatusCreated {
		t.Fatalf("signup: %d %s", code, env.Message)
	}
	owner := decode[struct {
		Session session `json:"session"`
	}](t, env.Data).Session
	auth := bearer(owner.AccessToken)

	connect := func(token, number string, headers map[string]string) (int, envelope) {
		return c.do(http.MethodPost, "/api/v1/channels/whatsapp", map[string]string{
			"phone_number_id": number, "waba_id": "102290129340398", "access_token": token,
		}, headers)
	}
	if code, env := connect("bad-token", shopNumber, auth); code != http.StatusBadRequest || !strings.Contains(env.Message, "Invalid OAuth") {
		t.Fatalf("connect with a bad token: %d %s", code, env.Message)
	}
	if code, _ := connect("shop-token", adminNumber, auth); code != http.StatusConflict {
		t.Fatalf("connect the admin number: %d", code)
	}
	code, env = connect("shop-token", shopNumber, auth)
	if code != http.StatusCreated || !strings.Contains(string(env.Data), "+1 555-078-3881") {
		t.Fatalf("connect: %d %s %s", code, env.Message, env.Data)
	}
	if strings.Contains(string(env.Data), "shop-token") {
		t.Fatal("access token returned by the API")
	}
	ownerWrote(t, base, "260971234567")
	var stored string
	base.DB.Raw("SELECT token_enc FROM channel_accounts").Scan(&stored)
	if stored == "" || strings.Contains(stored, "shop-token") {
		t.Fatalf("token not encrypted at rest: %q", stored)
	}
	if code, _ := connect("shop-token", shopNumber, auth); code != http.StatusConflict {
		t.Fatalf("second connect: %d", code)
	}
	accountID := decode[struct {
		ID string `json:"id"`
	}](t, env.Data).ID

	// Another shop can't take the same number.
	code, env = signup(c, "Chilenje Hardware", "", "tools@example.com", "0761234567")
	if code != http.StatusCreated {
		t.Fatalf("second signup: %d", code)
	}
	other := bearer(decode[struct {
		Session session `json:"session"`
	}](t, env.Data).Session.AccessToken)
	if code, _ := connect("shop-token", shopNumber, other); code != http.StatusConflict {
		t.Fatalf("same number for another shop: %d", code)
	}

	// Unsigned or wrongly signed webhooks are refused.
	hello := webhookBody(shopNumber, []map[string]any{textMessage(customerWa, "wamid.IN1", "Muli shani, do you have Chibuku?")}, nil)
	empty, wrong := "", whatsapp.SignatureHeader("not-the-secret", hello)
	if code := c.postWebhook(hello, &empty); code != http.StatusUnauthorized {
		t.Fatalf("unsigned webhook: %d", code)
	}
	if code := c.postWebhook(hello, &wrong); code != http.StatusUnauthorized {
		t.Fatalf("wrongly signed webhook: %d", code)
	}
	if n := sqlCount("SELECT count(*) FROM inbound_events"); n != 0 {
		t.Fatalf("refused webhooks stored %d events", n)
	}

	// A customer message lands under the right shop and gets the main menu.
	if code := c.postWebhook(hello, nil); code != http.StatusOK {
		t.Fatalf("webhook: %d", code)
	}
	waitFor(t, "menu sent", func() bool {
		return sqlCount("SELECT count(*) FROM messages WHERE direction = 'out' AND status = 'sent'") == 1
	})
	sends := graph.sends()
	if len(sends) != 1 || !strings.Contains(textOf(sends[0]), "Hi Mutale, welcome to Mama Joy's Kitchen") ||
		sends[0].Body["to"] != customerWa || sends[0].Auth != "Bearer shop-token" ||
		sends[0].Path != "/v24.0/"+shopNumber+"/messages" {
		t.Fatalf("menu send: %+v", sends)
	}
	waitFor(t, "mark as read", func() bool {
		return graph.count(func(c graphCall) bool { return c.Body["status"] == "read" && c.Body["message_id"] == "wamid.IN1" }) == 1
	})

	// The same webhook again changes nothing.
	if code := c.postWebhook(hello, nil); code != http.StatusOK {
		t.Fatalf("duplicate webhook: %d", code)
	}
	time.Sleep(300 * time.Millisecond)
	if n := sqlCount("SELECT count(*) FROM inbound_events"); n != 1 {
		t.Fatalf("duplicate stored: %d events", n)
	}
	if n := sqlCount("SELECT count(*) FROM messages"); n != 2 {
		t.Fatalf("duplicate processed: %d messages", n)
	}
	if len(graph.sends()) != 1 {
		t.Fatal("duplicate webhook sent a second reply")
	}

	// Delivery receipts move the status forward only.
	for _, st := range []string{"delivered", "read", "sent"} {
		if code := c.postWebhook(webhookBody(shopNumber, nil, []map[string]any{receipt("wamid.OUT1", st)}), nil); code != http.StatusOK {
			t.Fatalf("receipt %s: %d", st, code)
		}
	}
	waitFor(t, "receipts processed", func() bool {
		return sqlCount("SELECT count(*) FROM inbound_events WHERE kind = 'status' AND status <> 'pending'") == 3
	})
	var outStatus string
	base.DB.Raw("SELECT status FROM messages WHERE provider_message_id = 'wamid.OUT1'").Scan(&outStatus)
	if outStatus != "read" {
		t.Fatalf("outbound status after receipts: %q", outStatus)
	}

	// The dashboard sees the conversation; the other shop doesn't.
	code, env = c.do(http.MethodGet, "/api/v1/conversations", nil, auth)
	convs := decode[[]struct {
		ID           string `json:"id"`
		Mode         string `json:"mode"`
		CustomerName string `json:"customer_name"`
		CustomerWaID string `json:"customer_wa_id"`
		WindowOpen   bool   `json:"window_open"`
		LastMessage  string `json:"last_message"`
	}](t, env.Data)
	if code != http.StatusOK || len(convs) != 1 || convs[0].CustomerName != "Mutale Banda" || convs[0].CustomerWaID != customerWa ||
		convs[0].Mode != "bot" || !convs[0].WindowOpen || !strings.Contains(convs[0].LastMessage, "Mama Joy's Kitchen") {
		t.Fatalf("conversations: %d %s", code, env.Data)
	}
	convID := convs[0].ID
	code, env = c.do(http.MethodGet, "/api/v1/conversations/"+convID+"/messages", nil, auth)
	if code != http.StatusOK || strings.Count(string(env.Data), `"direction"`) != 2 {
		t.Fatalf("messages: %d %s", code, env.Data)
	}
	_, env = c.do(http.MethodGet, "/api/v1/conversations", nil, other)
	if string(env.Data) != "[]" {
		t.Fatalf("other shop sees conversations: %s", env.Data)
	}
	if code, _ := c.do(http.MethodGet, "/api/v1/conversations/"+convID+"/messages", nil, other); code != http.StatusNotFound {
		t.Fatalf("other shop reads messages: %d", code)
	}

	// A staff reply takes the conversation over; the bot then stays quiet.
	code, env = c.do(http.MethodPost, "/api/v1/conversations/"+convID+"/messages", map[string]string{"text": "Yes, K25 a carton"}, auth)
	if code != http.StatusCreated {
		t.Fatalf("staff reply: %d %s", code, env.Message)
	}
	waitFor(t, "staff reply sent", func() bool { return len(graph.sends()) == 2 })
	if textOf(graph.sends()[1]) != "Yes, K25 a carton" {
		t.Fatalf("staff reply text: %+v", graph.sends()[1])
	}
	_, env = c.do(http.MethodGet, "/api/v1/conversations/"+convID, nil, auth)
	if !strings.Contains(string(env.Data), `"mode":"human"`) {
		t.Fatalf("reply did not take over: %s", env.Data)
	}
	if code := c.postWebhook(webhookBody(shopNumber, []map[string]any{textMessage(customerWa, "wamid.IN2", "Great, I'll come at 5")}, nil), nil); code != http.StatusOK {
		t.Fatalf("webhook in human mode: %d", code)
	}
	waitFor(t, "message stored in human mode", func() bool {
		return sqlCount("SELECT count(*) FROM messages WHERE provider_message_id = 'wamid.IN2'") == 1
	})
	// The owner gets the message on the admin number, with a way to answer.
	waitFor(t, "owner told of the message", func() bool {
		return graph.count(func(g graphCall) bool {
			return g.Auth == "Bearer admin-token" && strings.Contains(textOf(g), "Great, I'll come at 5")
		}) == 1
	})
	time.Sleep(300 * time.Millisecond)
	shopSends := func() int {
		return graph.count(func(g graphCall) bool { return g.Body["type"] != nil && g.Auth != "Bearer admin-token" })
	}
	if shopSends() != 2 {
		t.Fatal("the bot answered a conversation in human mode")
	}

	// Hand back to the bot: it answers again.
	if code, env := c.do(http.MethodPut, "/api/v1/conversations/"+convID+"/mode", map[string]string{"mode": "bot"}, auth); code != http.StatusOK {
		t.Fatalf("hand back: %d %s", code, env.Message)
	}
	if code, _ := c.do(http.MethodPut, "/api/v1/conversations/"+convID+"/mode", map[string]string{"mode": "robot"}, auth); code != http.StatusBadRequest {
		t.Fatalf("bad mode: %d", code)
	}
	c.postWebhook(webhookBody(shopNumber, []map[string]any{textMessage(customerWa, "wamid.IN3", "Thanks")}, nil), nil)
	waitFor(t, "bot answers again", func() bool { return shopSends() == 3 })

	// After 24 hours only templates may go out.
	base.DB.Exec("UPDATE conversations SET window_expires_at = now() - interval '1 minute'")
	if code, env := c.do(http.MethodPost, "/api/v1/conversations/"+convID+"/messages", map[string]string{"text": "Are you still there?"}, auth); code != http.StatusConflict {
		t.Fatalf("reply outside the window: %d %s", code, env.Message)
	}

	// Messages to a number no shop owns are kept but ignored.
	c.postWebhook(webhookBody("555000999", []map[string]any{textMessage(customerWa, "wamid.STRAY1", "hello?")}, nil), nil)
	waitFor(t, "stray message ignored", func() bool {
		return sqlCount("SELECT count(*) FROM inbound_events WHERE provider_message_id = 'wamid.STRAY1' AND status = 'ignored'") == 1
	})

	// The admin number recognises the owner by their WhatsApp number.
	c.postWebhook(webhookBody(adminNumber, []map[string]any{textMessage(customerWa, "wamid.ADMIN1", "Hi")}, nil), nil)
	c.postWebhook(webhookBody(adminNumber, []map[string]any{textMessage("260955555555", "wamid.ADMIN2", "Hi")}, nil), nil)
	waitFor(t, "seller bot replies", func() bool {
		return graph.count(func(c graphCall) bool {
			return c.Auth == "Bearer admin-token" && (strings.Contains(textOf(c), "desk for") || strings.Contains(textOf(c), "/signup"))
		}) == 2
	})
	var ownerReply, strangerReply string
	for _, s := range graph.sends() {
		if s.Auth != "Bearer admin-token" || !(strings.Contains(textOf(s), "desk for") || strings.Contains(textOf(s), "/signup")) {
			continue
		}
		if s.Body["to"] == customerWa {
			ownerReply = textOf(s)
		} else {
			strangerReply = textOf(s)
		}
	}
	if !strings.Contains(ownerReply, "Hi Mutale") || !strings.Contains(ownerReply, "Mama Joy's Kitchen") {
		t.Fatalf("owner reply: %q", ownerReply)
	}
	if !strings.Contains(strangerReply, "/signup") {
		t.Fatalf("stranger reply: %q", strangerReply)
	}
	if n := sqlCount("SELECT count(*) FROM customers"); n != 1 {
		t.Fatalf("admin-number senders became shop customers: %d", n)
	}

	// Disconnecting the number stops routing to the shop.
	if code, _ := c.do(http.MethodDelete, "/api/v1/channels/"+accountID, nil, other); code != http.StatusNotFound {
		t.Fatalf("other shop disconnects: %d", code)
	}
	if code, _ := c.do(http.MethodDelete, "/api/v1/channels/"+accountID, nil, auth); code != http.StatusOK {
		t.Fatalf("disconnect: %d", code)
	}
	c.postWebhook(webhookBody(shopNumber, []map[string]any{textMessage(customerWa, "wamid.IN4", "Hello again")}, nil), nil)
	waitFor(t, "message after disconnect ignored", func() bool {
		return sqlCount("SELECT count(*) FROM inbound_events WHERE provider_message_id = 'wamid.IN4' AND status = 'ignored'") == 1
	})
}
