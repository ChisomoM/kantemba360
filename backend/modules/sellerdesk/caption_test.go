package sellerdesk

import "testing"

func TestParseCaption(t *testing.T) {
	cases := []struct {
		caption string
		name    string
		price   int64
		stock   int // -1: not stated
	}{
		{"Rice 25kg K450, 10 in stock", "Rice 25kg", 45000, 10},
		{"Chitenge blue print 2 left K180", "Chitenge blue print", 18000, 2},
		{"Cooking oil 2L - 85 kwacha", "Cooking oil 2L", 8500, -1},
		{"Sugar 2kg price: 1,250.50 stock: 4", "Sugar 2kg", 125050, 4},
		{"Kapenta", "Kapenta", 0, -1},
	}
	for _, c := range cases {
		var d draft
		parseCaption(&d, c.caption)
		stock := -1
		if d.Stock != nil {
			stock = *d.Stock
		}
		if d.Name != c.name || d.PriceNgwee != c.price || stock != c.stock {
			t.Errorf("%q: got %q %d %d, want %q %d %d", c.caption, d.Name, d.PriceNgwee, stock, c.name, c.price, c.stock)
		}
	}
}

func TestParseKwacha(t *testing.T) {
	for in, want := range map[string]int64{"450": 45000, "K450": 45000, "k 12.5": 1250, "1,200": 120000, "30 kwacha": 3000} {
		if got, ok := parseKwacha(in); !ok || got != want {
			t.Errorf("%q: got %d %v, want %d", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "free", "-5", "0"} {
		if _, ok := parseKwacha(in); ok {
			t.Errorf("%q accepted", in)
		}
	}
}
