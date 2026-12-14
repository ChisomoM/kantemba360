package shops

import (
	"encoding/json"

	"gorm.io/gorm"
)

// DeliveryOptions is how a shop hands over orders (shops.delivery_options).
type DeliveryOptions struct {
	Pickup           bool  `json:"pickup"`
	Delivery         bool  `json:"delivery"`
	DeliveryFeeNgwee int64 `json:"delivery_fee_ngwee"`
}

// Methods lists the enabled options, pickup first. A shop with neither
// set is treated as pickup only.
func (d DeliveryOptions) Methods() []string {
	var out []string
	if d.Pickup {
		out = append(out, "pickup")
	}
	if d.Delivery {
		out = append(out, "delivery")
	}
	if len(out) == 0 {
		out = []string{"pickup"}
	}
	return out
}

// Allows reports whether the shop offers a fulfilment method.
func (d DeliveryOptions) Allows(method string) bool {
	for _, m := range d.Methods() {
		if m == method {
			return true
		}
	}
	return false
}

// Current loads the shop of a tenant-scoped session.
func Current(scoped *gorm.DB) (*Shop, error) {
	var s Shop
	if err := scoped.First(&s).Error; err != nil {
		return nil, err
	}
	return &s, nil
}

// Options reads a shop's delivery options.
func (s Shop) Options() DeliveryOptions {
	var d DeliveryOptions
	if s.DeliveryOptions != "" {
		_ = json.Unmarshal([]byte(s.DeliveryOptions), &d)
	}
	return d
}

// SetAcceptingOrders opens or closes a shop for orders.
func SetAcceptingOrders(scoped *gorm.DB, open bool) error {
	return scoped.Model(&Shop{}).Where("deleted_at IS NULL").Update("accepting_orders", open).Error
}
