package whatsapp

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/ChisomoM/kantemba360/backend/pkg/channel"
)

// CreateTemplate implements channel.TemplateManager: it submits a template
// to the WhatsApp Business Account for Meta's review.
func (a *Adapter) CreateTemplate(ctx context.Context, acct channel.Account, wabaID string, def channel.TemplateDef) (channel.TemplateInfo, error) {
	body := map[string]any{
		"name":       def.Name,
		"language":   def.Language,
		"category":   def.Category,
		"components": templateComponents(def),
	}
	var out struct {
		ID       string `json:"id"`
		Status   string `json:"status"`
		Category string `json:"category"`
	}
	if err := a.call(ctx, http.MethodPost, "/"+wabaID+"/message_templates", acct.AccessToken, body, &out); err != nil {
		return channel.TemplateInfo{}, err
	}
	status := out.Status
	if status == "" {
		status = channel.TemplatePending
	}
	category := out.Category
	if category == "" {
		category = def.Category
	}
	return channel.TemplateInfo{ID: out.ID, Name: def.Name, Language: def.Language, Category: category, Status: status}, nil
}

func templateComponents(def channel.TemplateDef) []map[string]any {
	if def.Category == channel.CategoryAuthentication {
		comps := []map[string]any{
			{"type": "BODY", "add_security_recommendation": true},
		}
		if def.CodeExpiryMinutes > 0 {
			comps = append(comps, map[string]any{"type": "FOOTER", "code_expiration_minutes": def.CodeExpiryMinutes})
		}
		return append(comps, map[string]any{
			"type":    "BUTTONS",
			"buttons": []map[string]any{{"type": "OTP", "otp_type": "COPY_CODE", "text": "Copy code"}},
		})
	}
	bodyComp := map[string]any{"type": "BODY", "text": def.Body}
	if len(def.Examples) > 0 {
		bodyComp["example"] = map[string]any{"body_text": [][]string{def.Examples}}
	}
	comps := []map[string]any{bodyComp}
	if def.Footer != "" {
		comps = append(comps, map[string]any{"type": "FOOTER", "text": def.Footer})
	}
	if len(def.Buttons) > 0 {
		var buttons []map[string]any
		for _, title := range def.Buttons {
			buttons = append(buttons, map[string]any{"type": "QUICK_REPLY", "text": title})
		}
		comps = append(comps, map[string]any{"type": "BUTTONS", "buttons": buttons})
	}
	return comps
}

// ListTemplates implements channel.TemplateManager.
func (a *Adapter) ListTemplates(ctx context.Context, acct channel.Account, wabaID string) ([]channel.TemplateInfo, error) {
	var all []channel.TemplateInfo
	after := ""
	for page := 0; page < 20; page++ {
		q := url.Values{}
		q.Set("fields", "id,name,language,status,category,rejected_reason")
		q.Set("limit", "100")
		if after != "" {
			q.Set("after", after)
		}
		var out struct {
			Data []struct {
				ID             string `json:"id"`
				Name           string `json:"name"`
				Language       string `json:"language"`
				Status         string `json:"status"`
				Category       string `json:"category"`
				RejectedReason string `json:"rejected_reason"`
			} `json:"data"`
			Paging struct {
				Cursors struct {
					After string `json:"after"`
				} `json:"cursors"`
				Next string `json:"next"`
			} `json:"paging"`
		}
		if err := a.call(ctx, http.MethodGet, "/"+wabaID+"/message_templates?"+q.Encode(), acct.AccessToken, nil, &out); err != nil {
			return nil, err
		}
		for _, t := range out.Data {
			reason := t.RejectedReason
			if strings.EqualFold(reason, "NONE") {
				reason = ""
			}
			all = append(all, channel.TemplateInfo{
				ID: t.ID, Name: t.Name, Language: t.Language, Category: t.Category, Status: t.Status, Reason: reason,
			})
		}
		if out.Paging.Next == "" || out.Paging.Cursors.After == "" {
			break
		}
		after = out.Paging.Cursors.After
	}
	return all, nil
}

var _ channel.TemplateManager = (*Adapter)(nil)
