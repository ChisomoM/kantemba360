// Package usage counts what each shop uses per day: WhatsApp messages in
// and out (templates by Meta's billing category), AI turns and tokens, and
// orders. The platform pays Meta and the AI provider and bills shops, and
// the AI limits read the same counters.
package usage

import (
	"strings"
	"time"

	"gorm.io/gorm"
)

// Metrics.
const (
	MessagesIn  = "messages_in"  // customer messages to the shop's number
	MessagesOut = "messages_out" // messages the shop's number sent, templates included
	// TemplatePrefix + lower-case category (marketing, utility,
	// authentication) counts templates, which Meta charges for.
	TemplatePrefix = "template_"
	AITurns        = "ai_turns"      // customer messages the assistant answered
	AITokensIn     = "ai_tokens_in"  // model input tokens
	AITokensOut    = "ai_tokens_out" // model output tokens
	AILimited      = "ai_limited"    // messages that got the menu because a limit was reached
	OrdersPlaced   = "orders_placed"
)

// Template returns the metric for a sent template of this Meta category.
func Template(category string) string {
	if category == "" {
		category = "unknown"
	}
	return TemplatePrefix + strings.ToLower(category)
}

// Zone is the time zone days are counted in.
var Zone = func() *time.Location {
	if loc, err := time.LoadLocation("Africa/Lusaka"); err == nil {
		return loc
	}
	return time.FixedZone("CAT", 2*60*60)
}()

// Day is the counting day of t, as YYYY-MM-DD.
func Day(t time.Time) string { return t.In(Zone).Format(time.DateOnly) }

// Add adds n to a shop's metric for today. It runs in a savepoint when db
// is in a transaction, so a failure never spoils the caller's work; the
// error is returned for logging only.
func Add(db *gorm.DB, tenantID, metric string, n int64) error {
	if tenantID == "" || n == 0 {
		return nil
	}
	plain := db.Session(&gorm.Session{NewDB: true})
	return plain.Transaction(func(tx *gorm.DB) error {
		return tx.Exec(`INSERT INTO usage_counters (tenant_id, day, metric, amount) VALUES (?, ?, ?, ?)
			ON CONFLICT (tenant_id, day, metric)
			DO UPDATE SET amount = usage_counters.amount + EXCLUDED.amount, updated_at = now()`,
			tenantID, Day(time.Now()), metric, n).Error
	})
}

// Today returns a shop's count of metric so far today.
func Today(db *gorm.DB, tenantID, metric string) int64 {
	var n int64
	_ = db.Session(&gorm.Session{NewDB: true}).Raw(
		`SELECT COALESCE(SUM(amount), 0) FROM usage_counters WHERE tenant_id = ? AND day = ? AND metric = ?`,
		tenantID, Day(time.Now()), metric).Scan(&n).Error
	return n
}

// Row is one shop's total of one metric over a period.
type Row struct {
	TenantID string `json:"tenant_id,omitempty"`
	Shop     string `json:"shop,omitempty"`
	Metric   string `json:"metric"`
	Amount   int64  `json:"amount"`
}

// Day is one day of one metric.
type DayRow struct {
	Day    string `json:"day"`
	Metric string `json:"metric"`
	Amount int64  `json:"amount"`
}

// Period is a span of counting days, both ends included.
type Period struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// ParsePeriod reads from and to (YYYY-MM-DD). Missing ends default to the
// current month so far.
func ParsePeriod(from, to string) (Period, bool) {
	now := time.Now().In(Zone)
	p := Period{From: now.Format("2006-01") + "-01", To: now.Format(time.DateOnly)}
	if from != "" {
		if _, err := time.Parse(time.DateOnly, from); err != nil {
			return p, false
		}
		p.From = from
	}
	if to != "" {
		if _, err := time.Parse(time.DateOnly, to); err != nil {
			return p, false
		}
		p.To = to
	}
	return p, p.From <= p.To
}

// ForShop returns one shop's usage per day over the period. db is scoped to
// the shop.
func ForShop(db *gorm.DB, tenantID string, p Period) ([]DayRow, error) {
	rows := []DayRow{}
	err := db.Session(&gorm.Session{NewDB: true}).Raw(`SELECT to_char(day, 'YYYY-MM-DD') AS day, metric, amount
		FROM usage_counters WHERE tenant_id = ? AND day BETWEEN ? AND ? ORDER BY day, metric`,
		tenantID, p.From, p.To).Scan(&rows).Error
	return rows, err
}

// AllShops returns every shop's totals over the period (platform db).
func AllShops(platform *gorm.DB, p Period) ([]Row, error) {
	rows := []Row{}
	err := platform.Raw(`SELECT u.tenant_id::text AS tenant_id, t.slug AS shop, u.metric, SUM(u.amount) AS amount
		FROM usage_counters u JOIN tenants t ON t.id = u.tenant_id
		WHERE u.day BETWEEN ? AND ? GROUP BY u.tenant_id, t.slug, u.metric ORDER BY t.slug, u.metric`,
		p.From, p.To).Scan(&rows).Error
	return rows, err
}
