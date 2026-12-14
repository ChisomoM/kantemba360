package whatsapp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ChisomoM/kantemba360/backend/pkg/channel"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func headers(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestVerifySignature(t *testing.T) {
	a := New(Config{AppSecret: "app-secret"})
	body := fixture(t, "text.json")
	good := SignatureHeader("app-secret", body)

	if !a.VerifySignature(body, headers(map[string]string{"X-Hub-Signature-256": good})) {
		t.Fatal("good signature rejected")
	}
	for name, h := range map[string]string{
		"missing":      "",
		"no prefix":    strings.TrimPrefix(good, "sha256="),
		"wrong secret": SignatureHeader("other-secret", body),
		"not hex":      "sha256=zz",
	} {
		if a.VerifySignature(body, headers(map[string]string{"X-Hub-Signature-256": h})) {
			t.Errorf("%s: signature accepted", name)
		}
	}
	tampered := append([]byte{}, body...)
	tampered[len(tampered)-3] = ' '
	if a.VerifySignature(tampered, headers(map[string]string{"X-Hub-Signature-256": good})) {
		t.Error("tampered body accepted")
	}
	if New(Config{}).VerifySignature(body, headers(map[string]string{"X-Hub-Signature-256": SignatureHeader("", body)})) {
		t.Error("an adapter with no app secret must reject everything")
	}
}

func TestParseText(t *testing.T) {
	batch, err := New(Config{}).Parse(fixture(t, "text.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(batch.Messages) != 1 || len(batch.Statuses) != 0 {
		t.Fatalf("got %d messages, %d statuses", len(batch.Messages), len(batch.Statuses))
	}
	m := batch.Messages[0]
	want := channel.InboundMessage{
		Provider:          "whatsapp",
		ChannelRef:        "106540352242922",
		From:              "260971234567",
		FromName:          "Mutale Banda",
		ProviderMessageID: "wamid.HBgMMjYwOTcxMjM0NTY3FQIAEhgUM0EwMUE2QjQ2OEQzRUE1RjYwQTUA",
		Type:              channel.TypeText,
		Text:              "Muli shani, do you have Chibuku?",
		Timestamp:         time.Unix(1765712345, 0).UTC(),
	}
	m.Raw = nil
	if b1, b2 := mustJSON(t, m), mustJSON(t, want); b1 != b2 {
		t.Fatalf("got  %s\nwant %s", b1, b2)
	}
	if !json.Valid(batch.Messages[0].Raw) {
		t.Fatal("raw message JSON not kept")
	}
}

func TestParseInteractiveAndMedia(t *testing.T) {
	a := New(Config{})
	batch, err := a.Parse(fixture(t, "interactive.json"))
	if err != nil {
		t.Fatal(err)
	}
	replies := []struct{ id, title string }{{"menu.browse", "Browse"}, {"cat.drinks", "Drinks"}, {"order.track", "Track order"}}
	if len(batch.Messages) != len(replies) {
		t.Fatalf("got %d messages", len(batch.Messages))
	}
	for i, r := range replies {
		m := batch.Messages[i]
		if m.Type != channel.TypeReply || m.Reply == nil || m.Reply.ID != r.id || m.Text != r.title {
			t.Errorf("message %d: %+v", i, m)
		}
	}
	if batch.Messages[0].ContextID != "wamid.OUTBOUND1" {
		t.Errorf("context id: %q", batch.Messages[0].ContextID)
	}

	batch, err = a.Parse(fixture(t, "media.json"))
	if err != nil {
		t.Fatal(err)
	}
	img, voice, loc, other := batch.Messages[0], batch.Messages[1], batch.Messages[2], batch.Messages[3]
	if img.Type != channel.TypeImage || img.Media.ID != "1479537139650973" || img.Text != "This one please" {
		t.Errorf("image: %+v", img)
	}
	if voice.Type != channel.TypeAudio || !voice.Media.Voice || voice.Media.MimeType != "audio/ogg; codecs=opus" {
		t.Errorf("voice note: %+v", voice)
	}
	if loc.Type != channel.TypeLocation || loc.Location.Latitude != -15.4521 || loc.Text != "Chilenje Market" {
		t.Errorf("location: %+v", loc)
	}
	if other.Type != channel.TypeUnsupported {
		t.Errorf("unsupported: %+v", other)
	}
}

func TestParseStatuses(t *testing.T) {
	batch, err := New(Config{}).Parse(fixture(t, "statuses.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(batch.Messages) != 0 || len(batch.Statuses) != 2 {
		t.Fatalf("got %d messages, %d statuses", len(batch.Messages), len(batch.Statuses))
	}
	d, f := batch.Statuses[0], batch.Statuses[1]
	if d.Status != "delivered" || d.ProviderMessageID != "wamid.OUTBOUND1" || d.ChannelRef != "106540352242922" {
		t.Errorf("delivered: %+v", d)
	}
	if f.Status != "failed" || !strings.Contains(f.Error, "131047") {
		t.Errorf("failed: %+v", f)
	}
}

func TestParseRejectsOtherObjects(t *testing.T) {
	if _, err := New(Config{}).Parse([]byte(`{"object":"page","entry":[]}`)); err == nil {
		t.Fatal("expected an error for a non-WhatsApp object")
	}
	if _, err := New(Config{}).Parse([]byte(`not json`)); err == nil {
		t.Fatal("expected an error for bad JSON")
	}
}

// graphMock records requests and answers like the Graph API.
type graphMock struct {
	t        *testing.T
	requests []recorded
	respond  func(w http.ResponseWriter, r *http.Request)
}

type recorded struct {
	Method, Path, Auth string
	Body               map[string]any
}

func (g *graphMock) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rec := recorded{Method: r.Method, Path: r.URL.Path, Auth: r.Header.Get("Authorization")}
	if b, _ := io.ReadAll(r.Body); len(b) > 0 {
		if err := json.Unmarshal(b, &rec.Body); err != nil {
			g.t.Errorf("request body is not JSON: %s", b)
		}
	}
	g.requests = append(g.requests, rec)
	if g.respond != nil {
		g.respond(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, `{"messaging_product":"whatsapp","contacts":[{"input":"260971234567","wa_id":"260971234567"}],"messages":[{"id":"wamid.SENT1"}]}`)
}

func newMock(t *testing.T) (*graphMock, *Adapter) {
	g := &graphMock{t: t}
	srv := httptest.NewServer(g)
	t.Cleanup(srv.Close)
	return g, New(Config{AppSecret: "s", GraphURL: srv.URL, APIVersion: "v24.0"})
}

var acct = channel.Account{Provider: "whatsapp", ChannelRef: "106540352242922", AccessToken: "shop-token"}

func TestSendPayloads(t *testing.T) {
	g, a := newMock(t)
	ctx := context.Background()
	msgs := []channel.OutboundMessage{
		{To: "260971234567", Type: channel.TypeText, Text: "Yes, K25 each", ReplyToID: "wamid.IN1"},
		{To: "260971234567", Type: channel.TypeButtons, Text: "What next?", Footer: "KaNtemba360",
			Buttons: []channel.Button{{ID: "menu.browse", Title: "Browse"}, {ID: "menu.cart", Title: "My cart"}}},
		{To: "260971234567", Type: channel.TypeList, Text: "Pick a category", List: &channel.List{
			Button: "Categories", Sections: []channel.ListSection{{Title: "Food", Rows: []channel.ListRow{{ID: "cat.drinks", Title: "Drinks", Description: "Cold"}}}},
		}},
		{To: "260971234567", Type: channel.TypeImage, Image: &channel.Image{Link: "https://example.com/p.jpg", Caption: "Chibuku"}},
		{To: "260971234567", Type: channel.TypeTemplate, Template: &channel.Template{Name: "order_ready", Language: "en_US", Params: []string{"Mutale", "#1042"}}},
	}
	for _, m := range msgs {
		id, err := a.Send(ctx, acct, m)
		if err != nil || id != "wamid.SENT1" {
			t.Fatalf("send %s: %q %v", m.Type, id, err)
		}
	}
	if err := a.MarkRead(ctx, acct, "wamid.IN1"); err != nil {
		t.Fatal(err)
	}

	for _, r := range g.requests {
		if r.Method != http.MethodPost || r.Path != "/v24.0/106540352242922/messages" || r.Auth != "Bearer shop-token" {
			t.Fatalf("unexpected request: %+v", r)
		}
		if r.Body["messaging_product"] != "whatsapp" {
			t.Fatalf("missing messaging_product: %v", r.Body)
		}
	}
	text := g.requests[0].Body
	if text["type"] != "text" || text["text"].(map[string]any)["body"] != "Yes, K25 each" ||
		text["context"].(map[string]any)["message_id"] != "wamid.IN1" {
		t.Errorf("text payload: %v", text)
	}
	buttons := g.requests[1].Body["interactive"].(map[string]any)
	if buttons["type"] != "button" || len(buttons["action"].(map[string]any)["buttons"].([]any)) != 2 ||
		buttons["footer"].(map[string]any)["text"] != "KaNtemba360" {
		t.Errorf("buttons payload: %v", buttons)
	}
	list := g.requests[2].Body["interactive"].(map[string]any)
	if list["type"] != "list" || list["action"].(map[string]any)["button"] != "Categories" {
		t.Errorf("list payload: %v", list)
	}
	image := g.requests[3].Body["image"].(map[string]any)
	if image["link"] != "https://example.com/p.jpg" || image["caption"] != "Chibuku" {
		t.Errorf("image payload: %v", image)
	}
	tmpl := g.requests[4].Body["template"].(map[string]any)
	params := tmpl["components"].([]any)[0].(map[string]any)["parameters"].([]any)
	if tmpl["name"] != "order_ready" || len(params) != 2 {
		t.Errorf("template payload: %v", tmpl)
	}
	read := g.requests[5].Body
	if read["status"] != "read" || read["message_id"] != "wamid.IN1" {
		t.Errorf("mark read payload: %v", read)
	}
}

func TestSendButtonsWithPhoto(t *testing.T) {
	g, a := newMock(t)
	_, err := a.Send(context.Background(), acct, channel.OutboundMessage{
		To: "260971234567", Type: channel.TypeButtons, Text: "Chibuku, K25.00",
		Image:   &channel.Image{Link: "https://example.com/p.jpg"},
		Buttons: []channel.Button{{ID: "a:1", Title: "Add to cart"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	header := g.requests[0].Body["interactive"].(map[string]any)["header"].(map[string]any)
	if header["type"] != "image" || header["image"].(map[string]any)["link"] != "https://example.com/p.jpg" {
		t.Fatalf("photo header: %v", header)
	}
}

func TestSendValidatesBeforeCalling(t *testing.T) {
	g, a := newMock(t)
	bad := []channel.OutboundMessage{
		{To: "", Type: channel.TypeText, Text: "hi"},
		{To: "260971234567", Type: channel.TypeText},
		{To: "260971234567", Type: channel.TypeButtons, Text: "x", Buttons: []channel.Button{{ID: "a", Title: "1"}, {ID: "b", Title: "2"}, {ID: "c", Title: "3"}, {ID: "d", Title: "4"}}},
		{To: "260971234567", Type: channel.TypeButtons, Text: "x", Buttons: []channel.Button{{ID: "a", Title: "A title that is far too long"}}},
		{To: "260971234567", Type: channel.TypeList, Text: "x", List: &channel.List{Button: "Open"}},
		{To: "260971234567", Type: "video"},
	}
	for i, m := range bad {
		_, err := a.Send(context.Background(), acct, m)
		if !errors.Is(err, channel.ErrInvalidMessage) {
			t.Errorf("case %d: expected invalid message, got %v", i, err)
		}
		if channel.IsRetryable(err) {
			t.Errorf("case %d: invalid message must not be retried", i)
		}
	}
	if len(g.requests) != 0 {
		t.Fatalf("invalid messages reached Meta: %d", len(g.requests))
	}
}

func TestSendErrors(t *testing.T) {
	cases := []struct {
		status    int
		body      string
		code      int
		retryable bool
	}{
		{400, `{"error":{"message":"Re-engagement message","code":131047,"error_data":{"details":"More than 24 hours"}}}`, 131047, false},
		{401, `{"error":{"message":"Invalid OAuth access token","type":"OAuthException","code":190}}`, 190, false},
		{400, `{"error":{"message":"Rate limit hit","code":130429}}`, 130429, true},
		{503, `oops`, 0, true},
	}
	for _, c := range cases {
		g, a := newMock(t)
		g.respond = func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(c.status)
			_, _ = io.WriteString(w, c.body)
		}
		_, err := a.Send(context.Background(), acct, channel.OutboundMessage{To: "260971234567", Type: channel.TypeText, Text: "hi"})
		var se *channel.SendError
		if !errors.As(err, &se) || se.Code != c.code || channel.IsRetryable(err) != c.retryable {
			t.Errorf("status %d: got %v (retryable %v)", c.status, err, channel.IsRetryable(err))
		}
		if strings.Contains(err.Error(), "shop-token") {
			t.Error("token leaked into the error")
		}
	}
}

func TestGetPhoneNumber(t *testing.T) {
	g, a := newMock(t)
	g.respond = func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("fields") == "" {
			t.Error("fields not requested")
		}
		_, _ = io.WriteString(w, `{"id":"106540352242922","display_phone_number":"+1 555-078-3881","verified_name":"Test Number","quality_rating":"GREEN"}`)
	}
	pn, err := a.GetPhoneNumber(context.Background(), "106540352242922", "shop-token")
	if err != nil || pn.DisplayPhoneNumber != "+1 555-078-3881" || pn.VerifiedName != "Test Number" {
		t.Fatalf("%+v %v", pn, err)
	}
	if g.requests[0].Method != http.MethodGet || g.requests[0].Path != "/v24.0/106540352242922" {
		t.Fatalf("request: %+v", g.requests[0])
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
