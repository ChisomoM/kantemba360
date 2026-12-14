// Package channel holds the messaging types that every module uses, whatever
// app the customer writes from. Modules only ever see these types; each
// messaging app (WhatsApp now, Messenger and Instagram later) gets its own
// Adapter that turns its webhooks into InboundMessages and sends
// OutboundMessages.
package channel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Providers.
const (
	ProviderWhatsApp = "whatsapp"
)

// Message types, inbound and outbound.
const (
	TypeText        = "text"
	TypeImage       = "image"
	TypeAudio       = "audio"
	TypeVideo       = "video"
	TypeDocument    = "document"
	TypeSticker     = "sticker"
	TypeLocation    = "location"
	TypeContacts    = "contacts"
	TypeReaction    = "reaction"
	TypeReply       = "reply"   // the customer tapped a reply button or a list row
	TypeButtons     = "buttons" // outbound: text with up to 3 reply buttons
	TypeList        = "list"    // outbound: text with a menu of rows
	TypeTemplate    = "template"
	TypeUnsupported = "unsupported"
)

// Delivery statuses of an outbound message, in the order they happen.
const (
	StatusPending   = "pending" // stored, not handed to the provider yet
	StatusSent      = "sent"
	StatusDelivered = "delivered"
	StatusRead      = "read"
	StatusFailed    = "failed"
	StatusReceived  = "received" // inbound messages
)

// StatusRank orders delivery statuses so a late "sent" receipt never
// overwrites "read". Failed outranks everything.
func StatusRank(status string) int {
	switch status {
	case StatusPending:
		return 0
	case StatusSent:
		return 1
	case StatusDelivered:
		return 2
	case StatusRead:
		return 3
	case StatusFailed:
		return 4
	}
	return -1
}

// Media points at a file the provider holds (downloaded later by id).
type Media struct {
	ID       string `json:"id,omitempty"`
	MimeType string `json:"mime_type,omitempty"`
	Caption  string `json:"caption,omitempty"`
	Filename string `json:"filename,omitempty"`
	Voice    bool   `json:"voice,omitempty"` // audio recorded as a voice note
}

// Location is a shared pin.
type Location struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
	Name      string  `json:"name,omitempty"`
	Address   string  `json:"address,omitempty"`
}

// Reply is what the customer picked from buttons or a list.
type Reply struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// InboundMessage is one message a customer sent to a business number.
type InboundMessage struct {
	Provider string `json:"provider"`
	// ChannelRef identifies the business number the message was sent to:
	// for WhatsApp, its phone number id. It decides which shop gets it.
	ChannelRef string `json:"channel_ref"`
	// From is the sender's id on the provider: for WhatsApp, the wa_id
	// (international number without +, e.g. 260971234567).
	From              string          `json:"from"`
	FromName          string          `json:"from_name,omitempty"`
	ProviderMessageID string          `json:"provider_message_id"`
	Type              string          `json:"type"`
	Text              string          `json:"text,omitempty"` // body, caption or reply title
	Media             *Media          `json:"media,omitempty"`
	Location          *Location       `json:"location,omitempty"`
	Reply             *Reply          `json:"reply,omitempty"`
	ContextID         string          `json:"context_id,omitempty"` // message this one answers
	Timestamp         time.Time       `json:"timestamp"`
	Raw               json.RawMessage `json:"raw,omitempty"` // the provider's own JSON for this message
}

// StatusUpdate is a delivery receipt for a message the business sent.
type StatusUpdate struct {
	Provider          string          `json:"provider"`
	ChannelRef        string          `json:"channel_ref"`
	ProviderMessageID string          `json:"provider_message_id"`
	Status            string          `json:"status"`
	RecipientID       string          `json:"recipient_id,omitempty"`
	Error             string          `json:"error,omitempty"`
	Timestamp         time.Time       `json:"timestamp"`
	Raw               json.RawMessage `json:"raw,omitempty"`
}

// TemplateUpdate is the provider's review result for a message template
// (approved, rejected, paused...).
type TemplateUpdate struct {
	Provider string `json:"provider"`
	// AccountRef is the business account the template belongs to: for
	// WhatsApp, the WABA id.
	AccountRef string    `json:"account_ref"`
	TemplateID string    `json:"template_id"`
	Name       string    `json:"name"`
	Language   string    `json:"language"`
	Status     string    `json:"status"` // e.g. APPROVED, REJECTED, PAUSED
	Reason     string    `json:"reason,omitempty"`
	Timestamp  time.Time `json:"timestamp"`
}

// Batch is everything one webhook call carried.
type Batch struct {
	Messages  []InboundMessage
	Statuses  []StatusUpdate
	Templates []TemplateUpdate
}

// Button is one reply button.
type Button struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// ListRow is one row of a list menu.
type ListRow struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
}

// ListSection groups list rows under a title.
type ListSection struct {
	Title string    `json:"title,omitempty"`
	Rows  []ListRow `json:"rows"`
}

// List is a menu the customer opens with one button.
type List struct {
	Button   string        `json:"button"` // label of the button that opens the menu
	Sections []ListSection `json:"sections"`
}

// Image is an outbound picture, by public link or by uploaded media id.
type Image struct {
	Link    string `json:"link,omitempty"`
	MediaID string `json:"media_id,omitempty"`
	Caption string `json:"caption,omitempty"`
}

// Template is a pre-approved message, the only kind that may be sent
// outside the 24-hour window.
type Template struct {
	Name     string   `json:"name"`
	Language string   `json:"language"`         // e.g. en_US
	Params   []string `json:"params,omitempty"` // body placeholders {{1}}, {{2}}, ...
	// Payloads are what each quick reply button of the template sends back
	// when tapped, in button order. The button titles are fixed in the
	// template itself.
	Payloads []string `json:"payloads,omitempty"`
	// Code fills an authentication template's one-time code and its copy
	// button.
	Code string `json:"code,omitempty"`
}

// OutboundMessage is one message the business sends.
type OutboundMessage struct {
	To        string    `json:"to"`
	Type      string    `json:"type"`
	Text      string    `json:"text,omitempty"` // body text for text, buttons and list
	Header    string    `json:"header,omitempty"`
	Footer    string    `json:"footer,omitempty"`
	Buttons   []Button  `json:"buttons,omitempty"`
	List      *List     `json:"list,omitempty"`
	Image     *Image    `json:"image,omitempty"` // for buttons: a photo shown above the text
	Template  *Template `json:"template,omitempty"`
	ReplyToID string    `json:"reply_to_id,omitempty"` // quote this inbound message
}

// IsFreeForm reports whether the message needs an open customer service
// window. Only templates may be sent outside it.
func (m OutboundMessage) IsFreeForm() bool { return m.Type != TypeTemplate }

// Summary is a short text for lists and logs.
func (m OutboundMessage) Summary() string {
	switch m.Type {
	case TypeTemplate:
		if m.Template != nil {
			return "[template " + m.Template.Name + "]"
		}
	case TypeImage:
		if m.Image != nil && m.Image.Caption != "" {
			return m.Image.Caption
		}
		return "[image]"
	}
	return m.Text
}

// Limits the providers enforce, checked before sending so mistakes show up
// as clear errors instead of provider codes.
const (
	MaxTextLength    = 4096
	MaxButtons       = 3
	MaxButtonTitle   = 20
	MaxListRows      = 10
	MaxListRowTitle  = 24
	MaxListButton    = 20
	MaxInteractiveTx = 1024
	MaxHeader        = 60
	MaxRowDesc       = 72
)

// ErrInvalidMessage wraps problems found by Validate.
var ErrInvalidMessage = errors.New("invalid message")

// Validate checks an outbound message against the limits above.
func (m OutboundMessage) Validate() error {
	bad := func(format string, args ...any) error {
		return fmt.Errorf("%w: %s", ErrInvalidMessage, fmt.Sprintf(format, args...))
	}
	if m.To == "" {
		return bad("recipient is required")
	}
	if len([]rune(m.Header)) > MaxHeader {
		return bad("header must be at most %d characters", MaxHeader)
	}
	switch m.Type {
	case TypeText:
		if m.Text == "" || len([]rune(m.Text)) > MaxTextLength {
			return bad("text must be 1 to %d characters", MaxTextLength)
		}
	case TypeButtons:
		if m.Text == "" || len([]rune(m.Text)) > MaxInteractiveTx {
			return bad("button message text must be 1 to %d characters", MaxInteractiveTx)
		}
		if len(m.Buttons) == 0 || len(m.Buttons) > MaxButtons {
			return bad("1 to %d buttons are allowed", MaxButtons)
		}
		if m.Image != nil && m.Image.Link == "" && m.Image.MediaID == "" {
			return bad("a button message photo needs a link or a media id")
		}
		for _, b := range m.Buttons {
			if b.ID == "" || b.Title == "" || len([]rune(b.Title)) > MaxButtonTitle {
				return bad("each button needs an id and a title of up to %d characters", MaxButtonTitle)
			}
		}
	case TypeList:
		if m.Text == "" || len([]rune(m.Text)) > MaxInteractiveTx {
			return bad("list message text must be 1 to %d characters", MaxInteractiveTx)
		}
		if m.List == nil || m.List.Button == "" || len([]rune(m.List.Button)) > MaxListButton {
			return bad("a list needs a button label of up to %d characters", MaxListButton)
		}
		rows := 0
		for _, s := range m.List.Sections {
			for _, r := range s.Rows {
				rows++
				if r.ID == "" || r.Title == "" || len([]rune(r.Title)) > MaxListRowTitle {
					return bad("each list row needs an id and a title of up to %d characters", MaxListRowTitle)
				}
			}
		}
		if rows == 0 || rows > MaxListRows {
			return bad("a list holds 1 to %d rows", MaxListRows)
		}
	case TypeImage:
		if m.Image == nil || (m.Image.Link == "" && m.Image.MediaID == "") {
			return bad("an image needs a link or a media id")
		}
	case TypeTemplate:
		if m.Template == nil || m.Template.Name == "" || m.Template.Language == "" {
			return bad("a template needs a name and a language")
		}
		if len(m.Template.Payloads) > 10 {
			return bad("a template has at most 10 buttons")
		}
		for _, p := range m.Template.Params {
			if p == "" || strings.ContainsAny(p, "\n\t") || strings.Contains(p, "     ") {
				return bad("template values must be non-empty, on one line, without tabs or runs of spaces")
			}
		}
	default:
		return bad("unknown type %q", m.Type)
	}
	return nil
}

// Account is what an adapter needs to act for one business number.
type Account struct {
	Provider    string
	ChannelRef  string // WhatsApp phone number id
	AccessToken string
}

// SendError is returned by Send when the provider refused a message.
// Retryable is true for rate limits and provider outages.
type SendError struct {
	Code      int
	Message   string
	Retryable bool
}

func (e *SendError) Error() string {
	return fmt.Sprintf("provider error %d: %s", e.Code, e.Message)
}

// IsRetryable reports whether err is worth trying again later.
func IsRetryable(err error) bool {
	var se *SendError
	if errors.As(err, &se) {
		return se.Retryable
	}
	if errors.Is(err, ErrInvalidMessage) {
		return false
	}
	// Network errors and timeouts: try again.
	return err != nil
}

// Adapter connects one messaging app.
type Adapter interface {
	// Provider names the app, e.g. "whatsapp".
	Provider() string
	// VerifySignature checks that a webhook body really came from the app.
	VerifySignature(body []byte, header func(string) string) bool
	// Parse turns a webhook body into messages and delivery receipts.
	Parse(body []byte) (Batch, error)
	// Send delivers a message and returns the provider's message id.
	Send(ctx context.Context, acct Account, msg OutboundMessage) (string, error)
	// MarkRead shows the customer their message was read.
	MarkRead(ctx context.Context, acct Account, providerMessageID string) error
}

// NumberInfo is what a provider reports about a business number.
type NumberInfo struct {
	DisplayNumber string
	VerifiedName  string
}

// NumberChecker is implemented by adapters that can confirm an account's
// credentials work before the account is saved.
type NumberChecker interface {
	CheckNumber(ctx context.Context, acct Account) (*NumberInfo, error)
}

// MediaDownloader is implemented by adapters that can fetch a photo or file
// a sender attached to a message.
type MediaDownloader interface {
	DownloadMedia(ctx context.Context, acct Account, mediaID string) (data []byte, mimeType string, err error)
}

// Registry holds the adapter for each provider.
type Registry struct {
	adapters map[string]Adapter
}

// NewRegistry returns a registry with the given adapters.
func NewRegistry(adapters ...Adapter) *Registry {
	r := &Registry{adapters: map[string]Adapter{}}
	for _, a := range adapters {
		r.adapters[a.Provider()] = a
	}
	return r
}

// Get returns the adapter for provider, if there is one.
func (r *Registry) Get(provider string) (Adapter, bool) {
	if r == nil {
		return nil, false
	}
	a, ok := r.adapters[provider]
	return a, ok
}

// Providers lists the registered providers.
func (r *Registry) Providers() []string {
	var out []string
	for p := range r.adapters {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// Template categories.
const (
	CategoryUtility        = "UTILITY"
	CategoryAuthentication = "AUTHENTICATION"
)

// Template review statuses, as Meta names them.
const (
	TemplatePending  = "PENDING"
	TemplateApproved = "APPROVED"
	TemplateRejected = "REJECTED"
	TemplatePaused   = "PAUSED"
	TemplateDisabled = "DISABLED"
)

// TemplateDef describes a template to submit for review.
type TemplateDef struct {
	Name     string
	Language string
	Category string
	// Body uses {{1}}, {{2}}... for values. Unused for authentication
	// templates, whose wording the provider sets.
	Body     string
	Examples []string // one example value per placeholder
	Footer   string
	Buttons  []string // quick reply button titles
	// CodeExpiryMinutes is shown under an authentication template's code.
	CodeExpiryMinutes int
}

// TemplateInfo is a template as the provider has it.
type TemplateInfo struct {
	ID       string
	Name     string
	Language string
	Category string
	Status   string
	Reason   string
}

// TemplateManager is implemented by adapters whose provider reviews
// templates per business account.
type TemplateManager interface {
	// CreateTemplate submits a template for review.
	CreateTemplate(ctx context.Context, acct Account, accountRef string, def TemplateDef) (TemplateInfo, error)
	// ListTemplates returns the business account's templates.
	ListTemplates(ctx context.Context, acct Account, accountRef string) ([]TemplateInfo, error)
}
