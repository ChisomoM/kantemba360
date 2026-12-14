// Package whatsapp is the WhatsApp Cloud API adapter: it checks and parses
// Meta's webhooks and sends messages through the Graph API. It implements
// channel.Adapter, so modules never call Meta directly.
//
// Meta's reference:
//   - Webhooks: https://developers.facebook.com/docs/whatsapp/cloud-api/webhooks/components
//   - Sending:  https://developers.facebook.com/docs/whatsapp/cloud-api/reference/messages
package whatsapp

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/ChisomoM/kantemba360/backend/pkg/channel"
)

// DefaultGraphURL is Meta's Graph API host.
const DefaultGraphURL = "https://graph.facebook.com"

// DefaultAPIVersion is the Graph API version used when none is configured.
// Meta retires versions about two years after release; set
// WHATSAPP_API_VERSION to move to a newer one.
const DefaultAPIVersion = "v24.0"

// Config sets up the adapter.
type Config struct {
	AppSecret  string // signs webhooks (App settings > Basic > App secret)
	GraphURL   string // defaults to DefaultGraphURL; tests point it at a mock
	APIVersion string // defaults to DefaultAPIVersion
	HTTPClient *http.Client
}

// Adapter is the WhatsApp Cloud API adapter.
type Adapter struct {
	appSecret []byte
	baseURL   string
	http      *http.Client
}

// New returns the adapter.
func New(cfg Config) *Adapter {
	graph := strings.TrimRight(cfg.GraphURL, "/")
	if graph == "" {
		graph = DefaultGraphURL
	}
	version := cfg.APIVersion
	if version == "" {
		version = DefaultAPIVersion
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	return &Adapter{appSecret: []byte(cfg.AppSecret), baseURL: graph + "/" + version, http: client}
}

// Provider implements channel.Adapter.
func (a *Adapter) Provider() string { return channel.ProviderWhatsApp }

// Configured reports whether the app secret is set; without it no webhook
// can be trusted.
func (a *Adapter) Configured() bool { return len(a.appSecret) > 0 }

// VerifySignature checks X-Hub-Signature-256, Meta's HMAC-SHA256 of the raw
// body keyed with the app secret.
func (a *Adapter) VerifySignature(body []byte, header func(string) string) bool {
	if len(a.appSecret) == 0 {
		return false
	}
	got, ok := strings.CutPrefix(header("X-Hub-Signature-256"), "sha256=")
	if !ok {
		return false
	}
	sig, err := hex.DecodeString(got)
	if err != nil {
		return false
	}
	return hmac.Equal(sig, Sign(a.appSecret, body))
}

// Sign returns the HMAC-SHA256 of body, as Meta computes it.
func Sign(secret, body []byte) []byte {
	mac := hmac.New(sha256.New, secret)
	mac.Write(body)
	return mac.Sum(nil)
}

// SignatureHeader returns the X-Hub-Signature-256 value for body. Tests and
// local tools use it to sign recorded webhooks.
func SignatureHeader(secret string, body []byte) string {
	return "sha256=" + hex.EncodeToString(Sign([]byte(secret), body))
}

// webhook mirrors the parts of Meta's payload that we read.
type webhook struct {
	Object string `json:"object"`
	Entry  []struct {
		ID      string `json:"id"` // WABA id
		Time    int64  `json:"time"`
		Changes []struct {
			Field string `json:"field"`
			Value struct {
				MessagingProduct string `json:"messaging_product"`
				Metadata         struct {
					DisplayPhoneNumber string `json:"display_phone_number"`
					PhoneNumberID      string `json:"phone_number_id"`
				} `json:"metadata"`
				Contacts []struct {
					WaID    string `json:"wa_id"`
					Profile struct {
						Name string `json:"name"`
					} `json:"profile"`
				} `json:"contacts"`
				Messages []json.RawMessage `json:"messages"`
				Statuses []json.RawMessage `json:"statuses"`

				// message_template_status_update
				Event        string      `json:"event"`
				TemplateID   json.Number `json:"message_template_id"`
				TemplateName string      `json:"message_template_name"`
				TemplateLang string      `json:"message_template_language"`
				Reason       string      `json:"reason"`
			} `json:"value"`
		} `json:"changes"`
	} `json:"entry"`
}

type message struct {
	From      string `json:"from"`
	ID        string `json:"id"`
	Timestamp string `json:"timestamp"`
	Type      string `json:"type"`
	Context   *struct {
		ID string `json:"id"`
	} `json:"context"`
	Text *struct {
		Body string `json:"body"`
	} `json:"text"`
	Image    *media `json:"image"`
	Audio    *media `json:"audio"`
	Video    *media `json:"video"`
	Document *media `json:"document"`
	Sticker  *media `json:"sticker"`
	Location *struct {
		Latitude  float64 `json:"latitude"`
		Longitude float64 `json:"longitude"`
		Name      string  `json:"name"`
		Address   string  `json:"address"`
	} `json:"location"`
	Button *struct {
		Payload string `json:"payload"`
		Text    string `json:"text"`
	} `json:"button"`
	Interactive *struct {
		Type        string `json:"type"`
		ButtonReply *struct {
			ID    string `json:"id"`
			Title string `json:"title"`
		} `json:"button_reply"`
		ListReply *struct {
			ID    string `json:"id"`
			Title string `json:"title"`
		} `json:"list_reply"`
	} `json:"interactive"`
	Reaction *struct {
		MessageID string `json:"message_id"`
		Emoji     string `json:"emoji"`
	} `json:"reaction"`
}

type media struct {
	ID       string `json:"id"`
	MimeType string `json:"mime_type"`
	Caption  string `json:"caption"`
	Filename string `json:"filename"`
	Voice    bool   `json:"voice"`
}

type status struct {
	ID          string `json:"id"`
	Status      string `json:"status"`
	Timestamp   string `json:"timestamp"`
	RecipientID string `json:"recipient_id"`
	Errors      []struct {
		Code    int    `json:"code"`
		Title   string `json:"title"`
		Message string `json:"message"`
	} `json:"errors"`
}

// Parse implements channel.Adapter. It reads "messages" changes (messages
// and delivery receipts) and template review results; other changes, such
// as account updates, are skipped.
func (a *Adapter) Parse(body []byte) (channel.Batch, error) {
	var hook webhook
	if err := json.Unmarshal(body, &hook); err != nil {
		return channel.Batch{}, fmt.Errorf("whatsapp webhook: %w", err)
	}
	if hook.Object != "whatsapp_business_account" {
		return channel.Batch{}, fmt.Errorf("whatsapp webhook: unexpected object %q", hook.Object)
	}
	var batch channel.Batch
	for _, entry := range hook.Entry {
		for _, change := range entry.Changes {
			if change.Field == "message_template_status_update" {
				v := change.Value
				if v.TemplateName == "" || v.Event == "" {
					continue
				}
				reason := v.Reason
				if reason == "NONE" {
					reason = ""
				}
				batch.Templates = append(batch.Templates, channel.TemplateUpdate{
					Provider:   channel.ProviderWhatsApp,
					AccountRef: entry.ID,
					TemplateID: v.TemplateID.String(),
					Name:       v.TemplateName,
					Language:   v.TemplateLang,
					Status:     v.Event,
					Reason:     reason,
					Timestamp:  time.Unix(entry.Time, 0).UTC(),
				})
				continue
			}
			if change.Field != "messages" {
				continue
			}
			v := change.Value
			ref := v.Metadata.PhoneNumberID
			names := map[string]string{}
			for _, c := range v.Contacts {
				names[c.WaID] = c.Profile.Name
			}
			for _, raw := range v.Messages {
				var m message
				if err := json.Unmarshal(raw, &m); err != nil {
					return channel.Batch{}, fmt.Errorf("whatsapp message: %w", err)
				}
				if m.ID == "" || m.From == "" {
					continue
				}
				batch.Messages = append(batch.Messages, toInbound(ref, names[m.From], m, raw))
			}
			for _, raw := range v.Statuses {
				var s status
				if err := json.Unmarshal(raw, &s); err != nil {
					return channel.Batch{}, fmt.Errorf("whatsapp status: %w", err)
				}
				if s.ID == "" {
					continue
				}
				u := channel.StatusUpdate{
					Provider:          channel.ProviderWhatsApp,
					ChannelRef:        ref,
					ProviderMessageID: s.ID,
					Status:            s.Status,
					RecipientID:       s.RecipientID,
					Timestamp:         unixTime(s.Timestamp),
					Raw:               raw,
				}
				if len(s.Errors) > 0 {
					e := s.Errors[0]
					u.Error = strings.TrimSpace(fmt.Sprintf("%d %s %s", e.Code, e.Title, e.Message))
				}
				batch.Statuses = append(batch.Statuses, u)
			}
		}
	}
	return batch, nil
}

func toInbound(ref, name string, m message, raw json.RawMessage) channel.InboundMessage {
	in := channel.InboundMessage{
		Provider:          channel.ProviderWhatsApp,
		ChannelRef:        ref,
		From:              m.From,
		FromName:          name,
		ProviderMessageID: m.ID,
		Type:              channel.TypeUnsupported,
		Timestamp:         unixTime(m.Timestamp),
		Raw:               raw,
	}
	if m.Context != nil {
		in.ContextID = m.Context.ID
	}
	asMedia := func(kind string, md *media) {
		if md == nil {
			return
		}
		in.Type = kind
		in.Media = &channel.Media{ID: md.ID, MimeType: md.MimeType, Caption: md.Caption, Filename: md.Filename, Voice: md.Voice}
		in.Text = md.Caption
	}
	switch m.Type {
	case "text":
		if m.Text != nil {
			in.Type = channel.TypeText
			in.Text = m.Text.Body
		}
	case "image":
		asMedia(channel.TypeImage, m.Image)
	case "audio":
		asMedia(channel.TypeAudio, m.Audio)
	case "video":
		asMedia(channel.TypeVideo, m.Video)
	case "document":
		asMedia(channel.TypeDocument, m.Document)
	case "sticker":
		asMedia(channel.TypeSticker, m.Sticker)
	case "location":
		if l := m.Location; l != nil {
			in.Type = channel.TypeLocation
			in.Location = &channel.Location{Latitude: l.Latitude, Longitude: l.Longitude, Name: l.Name, Address: l.Address}
			in.Text = l.Name
		}
	case "contacts":
		in.Type = channel.TypeContacts
	case "reaction":
		if m.Reaction != nil {
			in.Type = channel.TypeReaction
			in.Text = m.Reaction.Emoji
			in.ContextID = m.Reaction.MessageID
		}
	case "button": // quick reply button on a template
		if m.Button != nil {
			in.Type = channel.TypeReply
			in.Reply = &channel.Reply{ID: m.Button.Payload, Title: m.Button.Text}
			in.Text = m.Button.Text
		}
	case "interactive":
		if i := m.Interactive; i != nil {
			switch {
			case i.ButtonReply != nil:
				in.Reply = &channel.Reply{ID: i.ButtonReply.ID, Title: i.ButtonReply.Title}
			case i.ListReply != nil:
				in.Reply = &channel.Reply{ID: i.ListReply.ID, Title: i.ListReply.Title}
			}
			if in.Reply != nil {
				in.Type = channel.TypeReply
				in.Text = in.Reply.Title
			}
		}
	}
	return in
}

func unixTime(s string) time.Time {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 {
		return time.Now().UTC()
	}
	return time.Unix(n, 0).UTC()
}

// Send implements channel.Adapter.
func (a *Adapter) Send(ctx context.Context, acct channel.Account, msg channel.OutboundMessage) (string, error) {
	if err := msg.Validate(); err != nil {
		return "", err
	}
	payload, err := buildPayload(msg)
	if err != nil {
		return "", err
	}
	var out struct {
		Messages []struct {
			ID string `json:"id"`
		} `json:"messages"`
	}
	if err := a.call(ctx, http.MethodPost, "/"+acct.ChannelRef+"/messages", acct.AccessToken, payload, &out); err != nil {
		return "", err
	}
	if len(out.Messages) == 0 || out.Messages[0].ID == "" {
		return "", &channel.SendError{Message: "no message id in Meta's response", Retryable: false}
	}
	return out.Messages[0].ID, nil
}

// MarkRead implements channel.Adapter: the customer sees blue ticks.
func (a *Adapter) MarkRead(ctx context.Context, acct channel.Account, providerMessageID string) error {
	payload := map[string]any{
		"messaging_product": "whatsapp",
		"status":            "read",
		"message_id":        providerMessageID,
	}
	return a.call(ctx, http.MethodPost, "/"+acct.ChannelRef+"/messages", acct.AccessToken, payload, nil)
}

// PhoneNumber is what Meta reports about a business number.
type PhoneNumber struct {
	ID                 string `json:"id"`
	DisplayPhoneNumber string `json:"display_phone_number"`
	VerifiedName       string `json:"verified_name"`
	QualityRating      string `json:"quality_rating"`
}

// GetPhoneNumber reads a business number with its access token. Connecting
// a shop's number calls it to check the token works.
func (a *Adapter) GetPhoneNumber(ctx context.Context, phoneNumberID, token string) (*PhoneNumber, error) {
	var out PhoneNumber
	path := "/" + phoneNumberID + "?fields=id,display_phone_number,verified_name,quality_rating"
	if err := a.call(ctx, http.MethodGet, path, token, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CheckNumber implements channel.NumberChecker.
func (a *Adapter) CheckNumber(ctx context.Context, acct channel.Account) (*channel.NumberInfo, error) {
	pn, err := a.GetPhoneNumber(ctx, acct.ChannelRef, acct.AccessToken)
	if err != nil {
		return nil, err
	}
	return &channel.NumberInfo{DisplayNumber: pn.DisplayPhoneNumber, VerifiedName: pn.VerifiedName}, nil
}

// maxMedia is the largest attachment downloaded (Meta allows images up to 5 MB).
const maxMedia = 16 << 20

// DownloadMedia implements channel.MediaDownloader: it looks up the media's
// short-lived link, then fetches it with the same token.
func (a *Adapter) DownloadMedia(ctx context.Context, acct channel.Account, mediaID string) ([]byte, string, error) {
	if mediaID == "" || strings.ContainsAny(mediaID, "/?#") {
		return nil, "", fmt.Errorf("whatsapp: bad media id")
	}
	var info struct {
		URL      string `json:"url"`
		MimeType string `json:"mime_type"`
	}
	if err := a.call(ctx, http.MethodGet, "/"+mediaID, acct.AccessToken, nil, &info); err != nil {
		return nil, "", err
	}
	if !strings.HasPrefix(info.URL, "https://") && !strings.HasPrefix(info.URL, a.baseURL) && !strings.HasPrefix(info.URL, "http://127.0.0.1") {
		return nil, "", fmt.Errorf("whatsapp: unexpected media link")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, info.URL, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Authorization", "Bearer "+acct.AccessToken)
	resp, err := a.http.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("whatsapp media download: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return nil, "", &channel.SendError{Message: "media download: " + http.StatusText(resp.StatusCode), Retryable: resp.StatusCode >= 500}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxMedia+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) > maxMedia {
		return nil, "", fmt.Errorf("whatsapp: media is larger than %d MB", maxMedia>>20)
	}
	mime := info.MimeType
	if mime == "" {
		mime = http.DetectContentType(data)
	}
	return data, mime, nil
}

func buildPayload(msg channel.OutboundMessage) (map[string]any, error) {
	p := map[string]any{
		"messaging_product": "whatsapp",
		"recipient_type":    "individual",
		"to":                msg.To,
	}
	if msg.ReplyToID != "" {
		p["context"] = map[string]string{"message_id": msg.ReplyToID}
	}
	interactive := func(kind string, action any) map[string]any {
		body := map[string]any{
			"type":   kind,
			"body":   map[string]string{"text": msg.Text},
			"action": action,
		}
		switch {
		case kind == "button" && msg.Image != nil:
			// A photo above the buttons, so a product and its buttons
			// arrive as one message.
			img := map[string]string{}
			if msg.Image.MediaID != "" {
				img["id"] = msg.Image.MediaID
			} else {
				img["link"] = msg.Image.Link
			}
			body["header"] = map[string]any{"type": "image", "image": img}
		case msg.Header != "":
			body["header"] = map[string]string{"type": "text", "text": msg.Header}
		}
		if msg.Footer != "" {
			body["footer"] = map[string]string{"text": msg.Footer}
		}
		return body
	}
	switch msg.Type {
	case channel.TypeText:
		p["type"] = "text"
		p["text"] = map[string]any{"body": msg.Text, "preview_url": false}
	case channel.TypeImage:
		img := map[string]string{}
		if msg.Image.MediaID != "" {
			img["id"] = msg.Image.MediaID
		} else {
			img["link"] = msg.Image.Link
		}
		if msg.Image.Caption != "" {
			img["caption"] = msg.Image.Caption
		}
		p["type"] = "image"
		p["image"] = img
	case channel.TypeButtons:
		var buttons []map[string]any
		for _, b := range msg.Buttons {
			buttons = append(buttons, map[string]any{"type": "reply", "reply": map[string]string{"id": b.ID, "title": b.Title}})
		}
		p["type"] = "interactive"
		p["interactive"] = interactive("button", map[string]any{"buttons": buttons})
	case channel.TypeList:
		var sections []map[string]any
		for _, s := range msg.List.Sections {
			var rows []map[string]string
			for _, r := range s.Rows {
				row := map[string]string{"id": r.ID, "title": r.Title}
				if r.Description != "" {
					row["description"] = r.Description
				}
				rows = append(rows, row)
			}
			section := map[string]any{"rows": rows}
			if s.Title != "" {
				section["title"] = s.Title
			}
			sections = append(sections, section)
		}
		p["type"] = "interactive"
		p["interactive"] = interactive("list", map[string]any{"button": msg.List.Button, "sections": sections})
	case channel.TypeTemplate:
		t := map[string]any{
			"name":     msg.Template.Name,
			"language": map[string]string{"code": msg.Template.Language},
		}
		var components []map[string]any
		params := msg.Template.Params
		if msg.Template.Code != "" {
			params = []string{msg.Template.Code}
		}
		if len(params) > 0 {
			var ps []map[string]string
			for _, v := range params {
				ps = append(ps, map[string]string{"type": "text", "text": v})
			}
			components = append(components, map[string]any{"type": "body", "parameters": ps})
		}
		if msg.Template.Code != "" {
			components = append(components, map[string]any{
				"type": "button", "sub_type": "url", "index": "0",
				"parameters": []map[string]string{{"type": "text", "text": msg.Template.Code}},
			})
		}
		for i, payload := range msg.Template.Payloads {
			components = append(components, map[string]any{
				"type": "button", "sub_type": "quick_reply", "index": strconv.Itoa(i),
				"parameters": []map[string]string{{"type": "payload", "payload": payload}},
			})
		}
		if len(components) > 0 {
			t["components"] = components
		}
		p["type"] = "template"
		p["template"] = t
	default:
		return nil, fmt.Errorf("%w: unknown type %q", channel.ErrInvalidMessage, msg.Type)
	}
	return p, nil
}

// graphError is Meta's error body.
type graphError struct {
	Error struct {
		Message      string `json:"message"`
		Type         string `json:"type"`
		Code         int    `json:"code"`
		ErrorSubcode int    `json:"error_subcode"`
		ErrorData    struct {
			Details string `json:"details"`
		} `json:"error_data"`
	} `json:"error"`
}

// retryableCodes are Meta error codes worth trying again later: rate and
// throughput limits and temporary outages.
var retryableCodes = map[int]bool{
	1:      true, // unknown API error
	2:      true, // temporary service problem
	4:      true, // app request limit
	80007:  true, // WABA rate limit
	130429: true, // throughput limit
	131000: true, // something went wrong
	131016: true, // service unavailable
	131048: true, // spam rate limit
	131056: true, // pair rate limit
	133004: true, // server temporarily unavailable
}

func (a *Adapter) call(ctx context.Context, method, path, token string, body any, out any) error {
	var reader io.Reader
	if body != nil {
		buf, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(buf)
	}
	req, err := http.NewRequestWithContext(ctx, method, a.baseURL+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := a.http.Do(req)
	if err != nil {
		return fmt.Errorf("whatsapp %s %s: %w", method, redactPath(path), err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		var ge graphError
		_ = json.Unmarshal(data, &ge)
		msg := ge.Error.Message
		if ge.Error.ErrorData.Details != "" {
			msg += " (" + ge.Error.ErrorData.Details + ")"
		}
		if msg == "" {
			msg = http.StatusText(resp.StatusCode)
		}
		return &channel.SendError{
			Code:      ge.Error.Code,
			Message:   msg,
			Retryable: resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests || retryableCodes[ge.Error.Code],
		}
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("whatsapp response: %w", err)
		}
	}
	return nil
}

// redactPath keeps query strings out of error messages.
func redactPath(p string) string {
	path, _, _ := strings.Cut(p, "?")
	return path
}

var (
	_ channel.Adapter         = (*Adapter)(nil)
	_ channel.NumberChecker   = (*Adapter)(nil)
	_ channel.MediaDownloader = (*Adapter)(nil)
)
