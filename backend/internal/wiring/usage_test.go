package wiring

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ChisomoM/kantemba360/backend/modules/ops"
	"github.com/ChisomoM/kantemba360/backend/pkg/llm"
	"github.com/ChisomoM/kantemba360/backend/pkg/queue"
)

// TestUsageAndLimits: messages, AI turns and orders are counted per shop
// and day, the assistant stops at a customer's hourly limit, and jobs that
// fail for good are listed, alerted on and can be retried.
func TestUsageAndLimits(t *testing.T) {
	graph := &fakeGraph{}
	srv := httptest.NewServer(graph)
	t.Cleanup(srv.Close)
	t.Setenv("WHATSAPP_APP_SECRET", appSecret)
	t.Setenv("WHATSAPP_VERIFY_TOKEN", verifyToken)
	t.Setenv("WHATSAPP_GRAPH_URL", srv.URL)
	t.Setenv("WHATSAPP_ADMIN_PHONE_NUMBER_ID", adminNumber)
	t.Setenv("WHATSAPP_ADMIN_ACCESS_TOKEN", "admin-token")
	t.Setenv("FILE_STORAGE_DIR", t.TempDir())
	t.Setenv("AI_CUSTOMER_TURNS_PER_HOUR", "2")
	t.Setenv("ALERT_EMAIL", "ops@kantemba.test")

	base, c, mail, app := setupIntegration(t)
	ai := &scriptedAI{}
	app.AI = ai
	startWorker(t, app, base)

	code, env := signup(c, "Usage Shop", "usage-shop", "owner@usage.test", "0977000111")
	if code != http.StatusCreated {
		t.Fatalf("signup: %d %s", code, env.Message)
	}
	auth := bearer(decode[struct {
		Session session `json:"session"`
	}](t, env.Data).Session.AccessToken)
	if code, env := c.do(http.MethodPost, "/api/v1/channels/whatsapp", map[string]string{
		"phone_number_id": shopNumber, "access_token": "shop-token",
	}, auth); code != http.StatusCreated {
		t.Fatalf("connect: %d %s", code, env.Message)
	}

	var n int
	send := func(text string) string {
		t.Helper()
		n++
		before := countShop(graph, len(graph.sends()))
		if code := c.postWebhook(webhookBody(shopNumber, []map[string]any{textMessage(customerWa, fmt.Sprintf("wamid.U%d", n), text)}, nil), nil); code != http.StatusOK {
			t.Fatalf("webhook: %d", code)
		}
		waitFor(t, "reply to "+text, func() bool { return countShop(graph, len(graph.sends())) > before })
		var last graphCall
		for _, s := range graph.sends() {
			if s.Auth == "Bearer shop-token" {
				last = s
			}
		}
		return textOf(last)
	}
	for i := 0; i < 2; i++ {
		ai.then(func(llm.Request, func(string, string) (string, bool)) (*llm.Result, error) {
			return &llm.Result{Text: "We sell groceries.", Model: "scripted", InputTokens: 100, OutputTokens: 20}, nil
		})
	}
	if got := send("what do you sell?"); got != "We sell groceries." {
		t.Fatalf("first answer: %q", got)
	}
	if got := send("and on sundays?"); got != "We sell groceries." {
		t.Fatalf("second answer: %q", got)
	}
	// The third message in the hour gets the menu, not the model.
	if got := send("one more thing"); !strings.Contains(got, "I can't chat more just now") {
		t.Fatalf("limited answer: %q", got)
	}

	metric := func(name string) int64 {
		var v int64
		base.DB.Raw(`SELECT COALESCE(SUM(amount), 0) FROM usage_counters WHERE metric = ?`, name).Scan(&v)
		return v
	}
	waitFor(t, "sent messages counted", func() bool { return metric("messages_out") >= 3 })
	for name, want := range map[string]int64{
		"messages_in": 3, "ai_turns": 2, "ai_tokens_in": 200, "ai_tokens_out": 40, "ai_limited": 1,
	} {
		if got := metric(name); got != want {
			t.Errorf("%s = %d, want %d", name, got, want)
		}
	}

	// The owner sees the shop's usage by day.
	code, env = c.do(http.MethodGet, "/api/v1/shops/me/usage", nil, auth)
	if code != http.StatusOK {
		t.Fatalf("usage: %d %s", code, env.Message)
	}
	got := decode[struct {
		Days []struct {
			Day    string `json:"day"`
			Metric string `json:"metric"`
			Amount int64  `json:"amount"`
		} `json:"days"`
	}](t, env.Data)
	found := false
	for _, d := range got.Days {
		if d.Metric == "ai_turns" && d.Amount == 2 {
			found = true
		}
	}
	if !found {
		t.Fatalf("usage days: %+v", got.Days)
	}
	if code, _ := c.do(http.MethodGet, "/api/v1/shops/me/usage?from=yesterday", nil, auth); code != http.StatusBadRequest {
		t.Fatalf("bad date: %d", code)
	}

	// A job that failed every attempt is listed, alerted on and retried.
	var jobID int64
	if err := base.DB.Raw(`INSERT INTO river_job (args, kind, max_attempts, queue, state, attempt, attempted_at, finalized_at, errors)
		VALUES ('{}', 'test.broken', 1, 'parked', 'discarded', 1, now(), now(),
			ARRAY['{"at":"2026-12-14T10:00:00Z","attempt":1,"error":"boom"}'::jsonb]) RETURNING id`).Scan(&jobID).Error; err != nil {
		t.Fatal(err)
	}
	failed, err := queue.Failed(base.DB, 10)
	if err != nil || len(failed) == 0 || failed[0].Kind != "test.broken" || failed[0].LastError != "boom" {
		t.Fatalf("failed jobs: %+v %v", failed, err)
	}
	if err := ops.CheckFailed(context.Background(), app, base.DB, time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(mail.last, "test.broken: 1") {
		t.Fatalf("alert mail: %q", mail.last)
	}
	if err := app.Queue.(*queue.RiverQueue).Retry(context.Background(), jobID); err != nil {
		t.Fatal(err)
	}
	var state string
	base.DB.Raw(`SELECT state FROM river_job WHERE id = ?`, jobID).Scan(&state)
	if state != "available" {
		t.Fatalf("retried job state: %s", state)
	}
}
