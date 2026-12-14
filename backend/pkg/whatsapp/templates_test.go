package whatsapp

import (
	"context"
	"io"
	"net/http"
	"testing"

	"github.com/ChisomoM/kantemba360/backend/pkg/channel"
)

func TestParseTemplateUpdate(t *testing.T) {
	body := []byte(`{"object":"whatsapp_business_account","entry":[{"id":"102290129340398","time":1765700000,"changes":[{"field":"message_template_status_update","value":{"event":"REJECTED","message_template_id":594425479261596,"message_template_name":"kt_order_ready_pickup","message_template_language":"en","reason":"INVALID_FORMAT"}}]}]}`)
	batch, err := New(Config{}).Parse(body)
	if err != nil {
		t.Fatal(err)
	}
	if len(batch.Templates) != 1 || len(batch.Messages) != 0 {
		t.Fatalf("batch: %+v", batch)
	}
	u := batch.Templates[0]
	if u.AccountRef != "102290129340398" || u.TemplateID != "594425479261596" || u.Name != "kt_order_ready_pickup" ||
		u.Language != "en" || u.Status != "REJECTED" || u.Reason != "INVALID_FORMAT" || u.Timestamp.Unix() != 1765700000 {
		t.Errorf("update: %+v", u)
	}
}

func TestSendTemplateButtonsAndCode(t *testing.T) {
	g, a := newMock(t)
	ctx := context.Background()
	_, err := a.Send(ctx, acct, channel.OutboundMessage{To: "260971234567", Type: channel.TypeTemplate, Template: &channel.Template{
		Name: "kt_owner_new_order", Language: "en", Params: []string{"12", "Mama's"}, Payloads: []string{"@t:sv:1"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	comps := g.requests[0].Body["template"].(map[string]any)["components"].([]any)
	button := comps[1].(map[string]any)
	if len(comps) != 2 || button["sub_type"] != "quick_reply" || button["index"] != "0" ||
		button["parameters"].([]any)[0].(map[string]any)["payload"] != "@t:sv:1" {
		t.Errorf("components: %v", comps)
	}

	if _, err := a.Send(ctx, acct, channel.OutboundMessage{To: "260971234567", Type: channel.TypeTemplate, Template: &channel.Template{
		Name: "kt_login_code", Language: "en", Code: "483921",
	}}); err != nil {
		t.Fatal(err)
	}
	comps = g.requests[1].Body["template"].(map[string]any)["components"].([]any)
	if len(comps) != 2 || comps[1].(map[string]any)["sub_type"] != "url" ||
		comps[0].(map[string]any)["parameters"].([]any)[0].(map[string]any)["text"] != "483921" {
		t.Errorf("code components: %v", comps)
	}

	err = channel.OutboundMessage{To: "1", Type: channel.TypeTemplate, Template: &channel.Template{
		Name: "x", Language: "en", Params: []string{"two\nlines"},
	}}.Validate()
	if err == nil {
		t.Error("a value with a new line should be refused")
	}
}

func TestCreateAndListTemplates(t *testing.T) {
	g, a := newMock(t)
	g.respond = func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost {
			_, _ = io.WriteString(w, `{"id":"5944","status":"PENDING","category":"UTILITY"}`)
			return
		}
		if r.URL.Query().Get("after") == "" {
			_, _ = io.WriteString(w, `{"data":[{"id":"1","name":"kt_a","language":"en","status":"APPROVED","category":"UTILITY","rejected_reason":"NONE"}],"paging":{"cursors":{"after":"C2"},"next":"https://graph/next"}}`)
			return
		}
		_, _ = io.WriteString(w, `{"data":[{"id":"2","name":"kt_b","language":"en","status":"REJECTED","category":"UTILITY","rejected_reason":"INVALID_FORMAT"}],"paging":{"cursors":{"after":"C3"}}}`)
	}
	ctx := context.Background()
	info, err := a.CreateTemplate(ctx, acct, "102290129340398", channel.TemplateDef{
		Name: "kt_a", Language: "en", Category: channel.CategoryUtility,
		Body: "Order #{{1}} is ready at {{2}}. See you soon.", Examples: []string{"12", "Mama's"}, Buttons: []string{"View order"},
	})
	if err != nil || info.ID != "5944" || info.Status != "PENDING" {
		t.Fatalf("create: %+v %v", info, err)
	}
	req := g.requests[0]
	if req.Path != "/v24.0/102290129340398/message_templates" || req.Body["category"] != "UTILITY" {
		t.Errorf("create request: %+v", req)
	}
	comps := req.Body["components"].([]any)
	if len(comps) != 2 || comps[0].(map[string]any)["example"] == nil {
		t.Errorf("components: %v", comps)
	}

	if _, err := a.CreateTemplate(ctx, acct, "102290129340398", channel.TemplateDef{
		Name: "kt_login_code", Language: "en", Category: channel.CategoryAuthentication, CodeExpiryMinutes: 10,
	}); err != nil {
		t.Fatal(err)
	}
	auth := g.requests[1].Body["components"].([]any)
	if len(auth) != 3 || auth[1].(map[string]any)["code_expiration_minutes"] != float64(10) {
		t.Errorf("auth components: %v", auth)
	}

	list, err := a.ListTemplates(ctx, acct, "102290129340398")
	if err != nil || len(list) != 2 {
		t.Fatalf("list: %+v %v", list, err)
	}
	if list[0].Reason != "" || list[1].Status != "REJECTED" || list[1].Reason != "INVALID_FORMAT" {
		t.Errorf("list: %+v", list)
	}
}
