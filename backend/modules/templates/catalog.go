// Package templates keeps KaNtemba360's WhatsApp message templates. WhatsApp
// only lets a business send free messages within 24 hours of the person's
// last message; after that, only a template Meta has approved can be sent.
//
// The templates are defined here in code. Each shop's WhatsApp Business
// Account gets the customer set, and the admin number's account gets the
// owner set. A sync job submits missing ones for review and refreshes their
// status, and Meta's review webhooks keep the status current in between.
// Senders ask Approved before using one and skip it otherwise.
package templates

import (
	"strings"

	"github.com/ChisomoM/kantemba360/backend/pkg/channel"
)

// Language is the language every template is submitted in.
const Language = "en"

// Customer templates, sent from a shop's own number.
const (
	OrderPaid           = "kt_order_paid"
	OrderPreparing      = "kt_order_preparing"
	OrderReadyPickup    = "kt_order_ready_pickup"
	OrderOutForDelivery = "kt_order_out_for_delivery"
	OrderCompleted      = "kt_order_completed"
	OrderCancelled      = "kt_order_cancelled"
)

// Owner templates, sent from the admin number.
const (
	OwnerNewOrder        = "kt_owner_new_order"
	OwnerOrderPaid       = "kt_owner_order_paid"
	OwnerCustomerWaiting = "kt_owner_customer_waiting"
	OwnerNotice          = "kt_owner_notice"
	LoginCode            = "kt_login_code"
)

// The wording of a template can't change once Meta has approved it under
// that name, so a change in wording needs a new name.
//
// Meta refuses a body that starts or ends with a value, so every body has
// words before the first {{n}} and after the last.

// ShopTemplates go to every shop's WhatsApp Business Account.
var ShopTemplates = []channel.TemplateDef{
	{
		Name: OrderPaid, Category: channel.CategoryUtility,
		Body:     "Payment received for order #{{1}} ({{2}}) at {{3}}. Thank you for shopping with us.",
		Examples: []string{"1042", "K125.00", "Mama Chanda's Shop"},
	},
	{
		Name: OrderPreparing, Category: channel.CategoryUtility,
		Body:     "Good news: {{1}} is preparing your order #{{2}}. We'll message you when it's ready.",
		Examples: []string{"Mama Chanda's Shop", "1042"},
	},
	{
		Name: OrderReadyPickup, Category: channel.CategoryUtility,
		Body:     "Your order #{{1}} is ready for pickup at {{2}}. See you soon.",
		Examples: []string{"1042", "Mama Chanda's Shop"},
	},
	{
		Name: OrderOutForDelivery, Category: channel.CategoryUtility,
		Body:     "Your order #{{1}} from {{2}} is ready and on its way to you.",
		Examples: []string{"1042", "Mama Chanda's Shop"},
	},
	{
		Name: OrderCompleted, Category: channel.CategoryUtility,
		Body:     "Order #{{1}} from {{2}} is complete. Thank you for shopping with us.",
		Examples: []string{"1042", "Mama Chanda's Shop"},
	},
	{
		Name: OrderCancelled, Category: channel.CategoryUtility,
		Body:     "Order #{{1}} from {{2}} has been cancelled. Reply to this message if you have any questions.",
		Examples: []string{"1042", "Mama Chanda's Shop"},
	},
}

// AdminTemplates go to the admin number's WhatsApp Business Account.
var AdminTemplates = []channel.TemplateDef{
	{
		Name: OwnerNewOrder, Category: channel.CategoryUtility,
		Body:     "New order #{{1}} at {{2}} from {{3}}, total {{4}}. Tap below to see what was ordered.",
		Examples: []string{"1042", "Mama Chanda's Shop", "Mutale", "K125.00"},
		Buttons:  []string{"View order"},
	},
	{
		Name: OwnerOrderPaid, Category: channel.CategoryUtility,
		Body:     "Order #{{1}} at {{2}} is paid: {{3}} from {{4}} by mobile money. Tap below when you start on it.",
		Examples: []string{"1042", "Mama Chanda's Shop", "K125.00", "Mutale"},
		Buttons:  []string{"Preparing", "Ready", "View order"},
	},
	{
		Name: OwnerCustomerWaiting, Category: channel.CategoryUtility,
		Body:     "A customer, {{1}}, wrote to your shop {{2}} and is waiting for a reply from you.",
		Examples: []string{"Mutale", "Mama Chanda's Shop"},
		Buttons:  []string{"Reply", "Hand to the bot"},
	},
	{
		Name: OwnerNotice, Category: channel.CategoryUtility,
		Body:     "Update for your shop {{1}}: {{2}} Tap below to open your shop desk.",
		Examples: []string{"Mama Chanda's Shop", "Order #1042 was cancelled by the customer before paying."},
		Buttons:  []string{"Open desk"},
	},
	{
		Name: LoginCode, Category: channel.CategoryAuthentication, CodeExpiryMinutes: 10,
	},
}

func init() {
	for _, set := range [][]channel.TemplateDef{ShopTemplates, AdminTemplates} {
		for i := range set {
			set[i].Language = Language
		}
	}
}

// MaxValue is the longest value we put in a template; Meta allows more, but
// a notice is meant to be short.
const MaxValue = 600

// Value makes text safe to put in a template: Meta refuses values with new
// lines, tabs or more than four spaces in a row, and empty values.
func Value(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		s = "-"
	}
	if r := []rune(s); len(r) > MaxValue {
		s = string(r[:MaxValue-1]) + "…"
	}
	return s
}

// New builds a template message with safe values.
func New(name string, payloads []string, values ...string) *channel.Template {
	t := &channel.Template{Name: name, Language: Language, Payloads: payloads}
	for _, v := range values {
		t.Params = append(t.Params, Value(v))
	}
	return t
}

// CategoryOf returns the Meta category of one of KaNtemba360's templates,
// or "" for a name it doesn't know.
func CategoryOf(name string) string {
	for _, set := range [][]channel.TemplateDef{ShopTemplates, AdminTemplates} {
		for _, d := range set {
			if d.Name == name {
				return d.Category
			}
		}
	}
	return ""
}
