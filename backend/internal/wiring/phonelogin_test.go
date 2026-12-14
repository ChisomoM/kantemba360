package wiring

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"
)

var sixDigits = regexp.MustCompile(`\b\d{6}\b`)

// TestWhatsAppSignInCode: a person can sign in to the dashboard with a code
// sent to their WhatsApp number from the admin number, as free text inside
// the 24-hour window and as the approved template outside it.
func TestWhatsAppSignInCode(t *testing.T) {
	graph := &fakeGraph{}
	srv := httptest.NewServer(graph)
	t.Cleanup(srv.Close)
	t.Setenv("WHATSAPP_APP_SECRET", appSecret)
	t.Setenv("WHATSAPP_VERIFY_TOKEN", verifyToken)
	t.Setenv("WHATSAPP_GRAPH_URL", srv.URL)
	t.Setenv("WHATSAPP_ADMIN_PHONE_NUMBER_ID", adminNumber)
	t.Setenv("WHATSAPP_ADMIN_ACCESS_TOKEN", "admin-token")
	t.Setenv("WHATSAPP_ADMIN_WABA_ID", adminWaba)

	base, c, _, _ := setupIntegration(t)
	if code, env := signup(c, "Code Shop", "code-shop", "owner@code.test", "0977000111"); code != http.StatusCreated {
		t.Fatalf("signup: %d %s", code, env.Message)
	}
	const owner = "260977000111"
	shop := map[string]string{"X-Tenant": "code-shop"}
	ask := func(phone string) {
		t.Helper()
		if code, env := c.do(http.MethodPost, "/api/v1/auth/whatsapp/code", map[string]string{"phone": phone}, shop); code != http.StatusOK {
			t.Fatalf("ask for code: %d %s", code, env.Message)
		}
	}
	login := func(code string) (int, envelope) {
		return c.do(http.MethodPost, "/api/v1/auth/whatsapp/login", map[string]string{"phone": "0977000111", "code": code}, shop)
	}
	codes := func() int64 {
		var n int64
		base.DB.Raw(`SELECT count(*) FROM login_codes`).Scan(&n)
		return n
	}
	// Lets the next request through the one-a-minute limit.
	later := func() { base.DB.Exec(`UPDATE login_codes SET created_at = created_at - interval '2 minutes'`) }
	sentCodes := func() []string {
		var out []string
		for _, s := range graph.sends() {
			if s.Body["to"] != owner {
				continue
			}
			raw, _ := json.Marshal(s.Body)
			if m := sixDigits.FindString(string(raw)); m != "" {
				out = append(out, m)
			}
		}
		return out
	}
	nextCode := func(n int) string {
		t.Helper()
		waitFor(t, "code on WhatsApp", func() bool { return len(sentCodes()) >= n })
		return sentCodes()[n-1]
	}

	// A number nobody in the shop has gets the same answer and nothing is made.
	ask("0966000999")
	if codes() != 0 {
		t.Fatal("code made for an unknown number")
	}

	// Window closed and no approved template: a code is made but can't be sent.
	ask("0977000111")
	if codes() != 1 || len(graph.sends()) != 0 {
		t.Fatalf("codes %d, sends %d", codes(), len(graph.sends()))
	}
	// A second ask within the minute is ignored.
	ask("0977000111")
	if codes() != 1 {
		t.Fatalf("cooldown: %d codes", codes())
	}

	// Inside the window the code goes as plain text.
	ownerWrote(t, base, owner)
	later()
	ask("+260977000111")
	first := nextCode(1)
	if s := graph.sends()[0]; textOf(s) == "" || s.Body["type"] != "text" {
		t.Fatalf("first code send: %+v", s.Body)
	}
	if code, _ := login("000000"); code != http.StatusUnauthorized && first != "000000" {
		t.Fatalf("wrong code: %d", code)
	}
	code, env := login(first)
	if code != http.StatusOK {
		t.Fatalf("login with code: %d %s", code, env.Message)
	}
	tok := bearer(decode[session](t, env.Data).AccessToken)
	if code, env := c.do(http.MethodGet, "/api/v1/staff", nil, tok); code != http.StatusOK {
		t.Fatalf("signed-in request: %d %s", code, env.Message)
	}
	if code, _ := login(first); code != http.StatusUnauthorized {
		t.Fatalf("code used twice: %d", code)
	}

	// Five wrong tries spend the code.
	later()
	ask("0977000111")
	second := nextCode(2)
	wrong := "111111"
	if second == wrong {
		wrong = "222222"
	}
	for i := 0; i < 5; i++ {
		if code, _ := login(wrong); code != http.StatusUnauthorized {
			t.Fatalf("wrong try %d: %d", i, code)
		}
	}
	if code, _ := login(second); code != http.StatusUnauthorized {
		t.Fatalf("code after five wrong tries: %d", code)
	}

	// Outside the window the approved template carries the code.
	base.DB.Exec(`UPDATE seller_sessions SET window_expires_at = now() - interval '1 hour' WHERE wa_id = ?`, owner)
	base.DB.Exec(`INSERT INTO message_templates (waba_id, name, language, status) VALUES (?, 'kt_login_code', 'en', 'APPROVED')`, adminWaba)
	later()
	ask("0977000111")
	third := nextCode(3)
	if s := graph.sends()[2]; s.Body["type"] != "template" || templateOf(s)["name"] != "kt_login_code" {
		t.Fatalf("template send: %+v", s.Body)
	}
	if code, env := login(third); code != http.StatusOK {
		t.Fatalf("login with template code: %d %s", code, env.Message)
	}

	// Another shop doesn't know this number.
	if code, _ := c.do(http.MethodPost, "/api/v1/auth/whatsapp/login", map[string]string{"phone": "0977000111", "code": third},
		map[string]string{"X-Tenant": "no-such-shop"}); code == http.StatusOK {
		t.Fatal("login on another shop")
	}
}
