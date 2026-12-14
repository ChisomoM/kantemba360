package sellerdesk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/ChisomoM/kantemba360/backend/db"
	"github.com/ChisomoM/kantemba360/backend/modules/catalog"
	"github.com/ChisomoM/kantemba360/backend/modules/channels"
	"github.com/ChisomoM/kantemba360/backend/modules/sellerbot"
	"github.com/ChisomoM/kantemba360/backend/modules/templates"
	"github.com/ChisomoM/kantemba360/backend/pkg/channel"
	"github.com/ChisomoM/kantemba360/backend/pkg/llm"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// draft is a product made from a photo, waiting for the owner to save it.
type draft struct {
	Name        string `json:"name"`
	PriceNgwee  int64  `json:"price_ngwee"`
	Category    string `json:"category,omitempty"`
	Description string `json:"description,omitempty"`
	Stock       *int   `json:"stock,omitempty"`
	ImageKey    string `json:"image_key,omitempty"`
}

const mediaBucket = "media"

func (t *turn) addHelp() ([]channel.OutboundMessage, error) {
	t.st.Await = ""
	return one(buttons("To add a product, send me a photo of it with a caption giving the name and price, "+
		"and how many you have if you like. For example:\n\nRice 25kg K450, 10 in stock\n\n"+
		"I'll show you the product before it goes in the shop.", btn(t.id("sm"), "Menu"))), nil
}

// photo turns a photo and its caption into a product draft.
func (t *turn) photo() ([]channel.OutboundMessage, error) {
	if t.msg.Media == nil || t.msg.Media.ID == "" {
		return t.addHelp()
	}
	caption := strings.TrimSpace(t.msg.Media.Caption)
	if caption == "" {
		caption = strings.TrimSpace(t.msg.Text)
	}
	if t.st.Draft != nil {
		t.d.deleteImage(t.st.Draft.ImageKey)
	}
	data, mime, err := t.d.download(t.ctx, t.msg.Media.ID)
	if err != nil {
		t.d.app.Logger.Warnw("seller photo download failed", "error", err)
	}
	dr := &draft{}
	if data != nil {
		dr.ImageKey = t.d.keepImage(t.owner.TenantID, data)
	}
	t.d.fill(t.ctx, t.scoped, dr, caption, data, mime)
	t.st.Draft, t.st.Await = dr, "draft"
	lead := ""
	if data == nil {
		lead = "I couldn't fetch the photo, so the product has no picture for now. You can add one on the dashboard."
	} else if dr.ImageKey == "" {
		lead = "Photo storage isn't set up yet, so the product has no picture for now."
	}
	return t.showDraft(lead)
}

func (t *turn) showDraft(lead string) ([]channel.OutboundMessage, error) {
	dr := t.st.Draft
	if dr == nil {
		return t.addHelp()
	}
	var b strings.Builder
	if lead != "" {
		b.WriteString(lead + "\n\n")
	}
	b.WriteString("Here's the new product:\n")
	fmt.Fprintf(&b, "\nName: %s", orNotSet(dr.Name))
	price := "not set"
	if dr.PriceNgwee > 0 {
		price = catalog.Format(dr.PriceNgwee)
	}
	fmt.Fprintf(&b, "\nPrice: %s", price)
	fmt.Fprintf(&b, "\nCategory: %s", orNotSet(dr.Category))
	if dr.Stock != nil {
		fmt.Fprintf(&b, "\nIn stock: %d", *dr.Stock)
	} else {
		b.WriteString("\nIn stock: 0 (set it now or later)")
	}
	if dr.Description != "" {
		fmt.Fprintf(&b, "\nDescription: %s", dr.Description)
	}
	switch {
	case dr.Name == "":
		b.WriteString("\n\nWhat's it called? Type the name, like: name Rice 25kg")
	case dr.PriceNgwee <= 0:
		b.WriteString("\n\nWhat does it cost? Type the price, like: price 450")
	default:
		b.WriteString("\n\nTap Save to put it in the shop, or type a change, like: price 400, stock 12, name Rice 25kg or category Groceries.")
	}
	return one(buttons(b.String(), btn(t.id("sd:save"), "Save"), btn(t.id("sd:cancel"), "Cancel"))), nil
}

func orNotSet(s string) string {
	if s == "" {
		return "not set"
	}
	return s
}

var fieldWords = map[string]string{
	"name": "name", "called": "name", "title": "name",
	"price": "price", "cost": "price", "costs": "price",
	"stock": "stock", "qty": "stock", "quantity": "stock",
	"category": "category", "cat": "category",
	"description": "description", "desc": "description", "about": "description",
}

// correctDraft applies changes the owner typed, one per line or comma.
func (t *turn) correctDraft(s string) ([]channel.OutboundMessage, error) {
	dr := t.st.Draft
	if dr == nil {
		t.st.Await = ""
		return t.menu("")
	}
	changed := false
	var bad []string
	for _, part := range splitChanges(s) {
		part = strings.TrimSpace(part)
		f := strings.Fields(part)
		if len(f) == 0 {
			continue
		}
		field, ok := fieldWords[strings.ToLower(strings.TrimRight(f[0], ":"))]
		value := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(part[len(f[0]):]), ":"))
		if !ok || value == "" {
			bad = append(bad, part)
			continue
		}
		switch field {
		case "name":
			dr.Name = clip(value, 120)
		case "category":
			dr.Category = clip(value, 60)
		case "description":
			dr.Description = clip(value, 500)
		case "price":
			n, ok := parseKwacha(value)
			if !ok {
				bad = append(bad, part)
				continue
			}
			dr.PriceNgwee = n
		case "stock":
			n, ok := wholeNumber(strings.Fields(value)[0])
			if !ok {
				bad = append(bad, part)
				continue
			}
			dr.Stock = &n
		}
		changed = true
	}
	if !changed {
		return t.showDraft("I didn't understand that. Start each change with what it is, like: price 400")
	}
	lead := ""
	if len(bad) > 0 {
		lead = "I didn't understand \"" + strings.Join(bad, ", ") + "\", but changed the rest."
	}
	return t.showDraft(lead)
}

func splitChanges(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == '\n' || r == ',' || r == ';' })
}

func (t *turn) saveDraft() ([]channel.OutboundMessage, error) {
	dr := t.st.Draft
	if dr == nil {
		return t.addHelp()
	}
	if dr.Name == "" || dr.PriceNgwee <= 0 {
		return t.showDraft("")
	}
	req := catalog.ProductRequest{Name: dr.Name, Description: dr.Description, PriceNgwee: dr.PriceNgwee}
	if dr.Stock != nil {
		req.StockQty = *dr.Stock
	}
	if dr.Category != "" {
		cid, err := t.category(dr.Category)
		if err != nil {
			return nil, err
		}
		req.CategoryID = cid
	}
	p, err := t.d.cat.CreateProduct(t.scoped, req)
	if err != nil {
		var msg string
		switch {
		case errors.Is(err, catalog.ErrNameRequired), errors.Is(err, catalog.ErrBadPrice), errors.Is(err, catalog.ErrBadStock):
			msg = err.Error()
		default:
			return nil, err
		}
		return t.showDraft("I couldn't save it: " + msg + ".")
	}
	note := ""
	if dr.ImageKey != "" {
		if data, err := t.d.app.Upload.Download(mediaBucket, dr.ImageKey); err == nil {
			if _, err := t.d.cat.UploadImage(t.scoped, p.ID.String(), data); err != nil {
				t.d.app.Logger.Warnw("seller photo not added to product", "error", err)
				note = " I couldn't add the photo, so you can add one on the dashboard."
			}
		} else {
			t.d.app.Logger.Warnw("seller draft photo missing", "error", err)
			note = " I couldn't add the photo, so you can add one on the dashboard."
		}
		t.d.deleteImage(dr.ImageKey)
	}
	t.st = state{}
	stock := "It's sold out until you add stock."
	if p.StockQty > 0 {
		stock = fmt.Sprintf("%d in stock.", p.StockQty)
	}
	return one(buttons(fmt.Sprintf("%s is in the shop at %s. %s%s", p.Name, p.Price, stock, note),
		btn(t.id("sa"), "Add another"), btn(t.id("sm"), "Menu"))), nil
}

func (t *turn) dropDraft() ([]channel.OutboundMessage, error) {
	if t.st.Draft != nil {
		t.d.deleteImage(t.st.Draft.ImageKey)
	}
	t.st = state{}
	return t.menu("Okay, I didn't add it.")
}

// category finds a category by name, ignoring case, or creates it.
func (t *turn) category(name string) (*uuid.UUID, error) {
	cats, err := t.d.cat.Categories(t.scoped, false)
	if err != nil {
		return nil, err
	}
	for _, c := range cats {
		if strings.EqualFold(strings.TrimSpace(c.Name), strings.TrimSpace(name)) {
			id := c.ID
			return &id, nil
		}
	}
	c, err := t.d.cat.CreateCategory(t.scoped, catalog.CategoryRequest{Name: name, SortOrder: len(cats)})
	if err != nil {
		return nil, err
	}
	return &c.ID, nil
}

// ---- photos ----

func (d *Desk) download(ctx context.Context, mediaID string) ([]byte, string, error) {
	acct, ok := channels.AdminAccount(d.app)
	if !ok {
		return nil, "", errors.New("admin number not configured")
	}
	adapter, ok := d.app.Channels.Get(acct.Provider)
	if !ok {
		return nil, "", errors.New("no adapter for " + acct.Provider)
	}
	dl, ok := adapter.(channel.MediaDownloader)
	if !ok {
		return nil, "", errors.New(acct.Provider + " can't download media")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	data, mime, err := dl.DownloadMedia(ctx, acct, mediaID)
	if err != nil {
		return nil, "", err
	}
	if mime == "" {
		mime = http.DetectContentType(data)
	}
	return data, mime, nil
}

// keepImage stores a draft's photo until it is saved or dropped. It returns
// "" when there is no file storage.
func (d *Desk) keepImage(tenantID string, data []byte) string {
	if d.app.Upload == nil {
		return ""
	}
	key := path.Join(tenantID, "drafts", uuid.NewString())
	if _, err := d.app.Upload.Upload(mediaBucket, key, data); err != nil {
		d.app.Logger.Warnw("seller draft photo not stored", "error", err)
		return ""
	}
	return key
}

func (d *Desk) deleteImage(key string) {
	if key == "" || d.app.Upload == nil {
		return
	}
	if err := d.app.Upload.Delete(mediaBucket, key); err != nil {
		d.app.Logger.Warnw("seller draft photo not deleted", "error", err)
	}
}

// ---- reading the caption ----

// fill drafts the product from the caption, with the AI when it is on and
// by reading the caption otherwise.
func (d *Desk) fill(ctx context.Context, scoped *gorm.DB, dr *draft, caption string, img []byte, mime string) {
	parseCaption(dr, caption)
	if d.app.AI == nil {
		return
	}
	var cats []string
	if list, err := d.cat.Categories(scoped, false); err == nil {
		for _, c := range list {
			cats = append(cats, c.Name)
		}
	}
	got, err := d.aiDraft(ctx, caption, img, mime, cats)
	if err != nil {
		d.app.Logger.Warnw("AI product draft failed; using the caption", "error", err, "tenant", db.TenantOf(scoped))
		return
	}
	if got.Name != "" {
		dr.Name = clip(got.Name, 120)
	}
	// What the owner typed wins over what the model read.
	if dr.PriceNgwee <= 0 && got.PriceNgwee > 0 {
		dr.PriceNgwee = got.PriceNgwee
	}
	if dr.Stock == nil && got.Stock != nil {
		dr.Stock = got.Stock
	}
	if got.Category != "" {
		dr.Category = clip(got.Category, 60)
	}
	if got.Description != "" {
		dr.Description = clip(got.Description, 500)
	}
}

const draftSystem = `You help a small shop in Zambia add products to its WhatsApp shop. The owner sends a photo of one product, usually with a caption giving its name, price in kwacha and how many they have.

Call draft_product exactly once with what the caption and photo show:
- name: short and clear, as a customer would search for it, including size or weight when shown, like "Rice 25kg" or "Chitenge, blue print". Use the owner's own name for it when the caption gives one.
- price_kwacha: only a price the caption states. Never guess a price.
- stock: only a quantity the caption states.
- category: one of the shop's existing categories when one fits; otherwise a short new one, like "Groceries".
- description: one plain sentence a customer would find useful, from what you can see. Leave it empty if there is nothing useful to say.

Don't invent brands, sizes or claims the photo and caption don't show. After calling the tool, reply with one word: done.`

func (d *Desk) aiDraft(ctx context.Context, caption string, img []byte, mime string, cats []string) (*draft, error) {
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	user := llm.Turn{Role: llm.RoleUser, Text: "Caption: " + caption}
	if caption == "" {
		user.Text = "The owner sent no caption."
	}
	switch mime {
	case "image/jpeg", "image/png", "image/gif", "image/webp":
		user.Images = []llm.Image{{MediaType: mime, Data: img}}
	}
	shopInfo := "The shop has no categories yet."
	if len(cats) > 0 {
		shopInfo = "The shop's categories: " + strings.Join(cats, ", ") + "."
	}
	var got *draft
	_, err := d.app.AI.Run(ctx, llm.Request{
		System:   draftSystem,
		Context:  shopInfo,
		History:  []llm.Turn{user},
		MaxSteps: 3,
		Tools: []llm.Tool{{
			Name:        "draft_product",
			Description: "Record the product the owner wants to add.",
			Schema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name":         map[string]any{"type": "string"},
					"price_kwacha": map[string]any{"type": "number", "description": "Price in kwacha as stated in the caption; omit if not stated."},
					"stock":        map[string]any{"type": "integer", "description": "Quantity as stated in the caption; omit if not stated."},
					"category":     map[string]any{"type": "string"},
					"description":  map[string]any{"type": "string"},
				},
				"required": []string{"name"},
			},
		}},
	}, func(_ context.Context, name string, input json.RawMessage) (string, bool) {
		if name != "draft_product" {
			return "unknown tool", true
		}
		var in struct {
			Name        string   `json:"name"`
			Price       *float64 `json:"price_kwacha"`
			Stock       *int     `json:"stock"`
			Category    string   `json:"category"`
			Description string   `json:"description"`
		}
		if err := json.Unmarshal(input, &in); err != nil {
			return "input is not valid: " + err.Error(), true
		}
		dr := &draft{Name: strings.TrimSpace(in.Name), Category: strings.TrimSpace(in.Category), Description: strings.TrimSpace(in.Description)}
		if in.Price != nil && *in.Price > 0 && *in.Price < 10_000_000 {
			dr.PriceNgwee = int64(*in.Price*100 + 0.5)
		}
		if in.Stock != nil && *in.Stock >= 0 && *in.Stock < 1_000_000 {
			dr.Stock = in.Stock
		}
		got = dr
		return "Recorded. The owner will check it before it is saved.", false
	})
	if err != nil {
		return nil, err
	}
	if got == nil {
		return nil, errors.New("the model did not draft the product")
	}
	return got, nil
}

var (
	priceRe = regexp.MustCompile(`(?i)(?:\bK\s?|\bZMW\s?|\bprice[:\s]+K?\s?)(\d[\d,]*(?:\.\d{1,2})?)|(\d[\d,]*(?:\.\d{1,2})?)\s*(?:kwacha|ZMW)\b`)
	stockRe = regexp.MustCompile(`(?i)\b(\d{1,6})\s*(?:in stock|left|available|pcs|pieces|units|bags|packets)\b|\bstock[:\s]+(\d{1,6})\b|\b(?:qty|quantity)[:\s]+(\d{1,6})\b`)
)

// parseCaption reads the name, price and stock from a caption like
// "Rice 25kg K450, 10 in stock".
func parseCaption(dr *draft, caption string) {
	rest := caption
	if m := priceRe.FindStringSubmatchIndex(rest); m != nil {
		num := ""
		for g := 1; g <= 2; g++ {
			if m[2*g] >= 0 {
				num = rest[m[2*g]:m[2*g+1]]
			}
		}
		if n, ok := parseKwacha(num); ok {
			dr.PriceNgwee = n
		}
		rest = rest[:m[0]] + " " + rest[m[1]:]
	}
	if m := stockRe.FindStringSubmatchIndex(rest); m != nil {
		for g := 1; g <= 3; g++ {
			if m[2*g] >= 0 {
				if n, ok := wholeNumber(rest[m[2*g]:m[2*g+1]]); ok {
					dr.Stock = &n
				}
			}
		}
		rest = rest[:m[0]] + " " + rest[m[1]:]
	}
	name := strings.Join(strings.Fields(rest), " ")
	name = strings.Trim(name, " ,.;:-–")
	if name != "" {
		dr.Name = clip(name, 120)
	}
}

// parseKwacha reads "450", "K450", "1,200.50" or "450 kwacha" as ngwee.
func parseKwacha(s string) (int64, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.TrimSuffix(strings.TrimSuffix(s, "kwacha"), "zmw")
	s = strings.TrimPrefix(strings.TrimPrefix(s, "zmw"), "k")
	s = strings.ReplaceAll(strings.TrimSpace(s), ",", "")
	if s == "" {
		return 0, false
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f <= 0 || f >= 10_000_000 {
		return 0, false
	}
	return int64(f*100 + 0.5), true
}

// ---- customers waiting for a person ----

// CustomerWaiting tells the shop's owners on the admin number that a
// customer wants a person, with buttons to answer.
func (d *Desk) CustomerWaiting(ctx context.Context, scoped *gorm.DB, w sellerbot.Waiting) error {
	tenantID := db.TenantOf(scoped)
	name := w.CustomerName
	if name == "" {
		name = "A customer"
	}
	who := name
	if w.CustomerWaID != "" {
		who += " (+" + w.CustomerWaID + ")"
	}
	shop := "the shop"
	var s struct{ DisplayName string }
	if err := scoped.Table("shops").Select("display_name").Where("deleted_at IS NULL").Take(&s).Error; err == nil && s.DisplayName != "" {
		shop = s.DisplayName
	}
	var b strings.Builder
	if w.JustAsked {
		fmt.Fprintf(&b, "%s asked to talk to someone at %s, so the bot has stopped answering them.", who, shop)
		if w.Text != "" {
			fmt.Fprintf(&b, "\n\nTheir last message: \"%s\"", clip(w.Text, 600))
		}
	} else {
		fmt.Fprintf(&b, "%s wrote to %s:\n\n\"%s\"", who, shop, clip(w.Text, 800))
	}
	id := func(a string) string { return sellerbot.ActionID(tenantID, a+":"+w.ConversationID) }
	customer := w.CustomerName
	if customer == "" {
		customer = "+" + w.CustomerWaID
	}
	return sellerbot.NotifyOwnersOr(ctx, d.app, scoped, tenantID, buttons(b.String(),
		btn(id("sr"), "Reply"), btn(id("sb"), "Hand to the bot")),
		templates.New(templates.OwnerCustomerWaiting, []string{id("sr"), id("sb")}, customer, shop))
}
