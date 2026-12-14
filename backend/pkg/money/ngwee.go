// Package money holds amounts as whole ngwee (1 kwacha = 100 ngwee) in an
// int64, matching the BIGINT *_ngwee columns. Never use floats for money.
package money

import (
	"fmt"
	"strconv"
	"strings"
)

// Ngwee is an amount in ngwee.
type Ngwee int64

// FromKwacha converts whole kwacha to ngwee.
func FromKwacha(kwacha int64) Ngwee { return Ngwee(kwacha * 100) }

// String formats the amount as kwacha, e.g. "K1,250.50" or "-K3.05".
func (n Ngwee) String() string {
	v := int64(n)
	sign := ""
	if v < 0 {
		sign = "-"
		v = -v
	}
	whole := strconv.FormatInt(v/100, 10)
	var b strings.Builder
	for i, r := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	return fmt.Sprintf("%sK%s.%02d", sign, b.String(), v%100)
}

// ParseKwacha reads an amount typed as kwacha ("12", "12.5", "1,250.50", "K20")
// and returns it in ngwee. More than two decimal places is an error.
func ParseKwacha(s string) (Ngwee, error) {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(strings.TrimPrefix(s, "K"), "k")
	s = strings.ReplaceAll(s, ",", "")
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	whole, frac, hasFrac := strings.Cut(s, ".")
	if whole == "" || (hasFrac && (frac == "" || len(frac) > 2)) {
		return 0, fmt.Errorf("money: invalid amount %q", s)
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("money: invalid amount %q", s)
	}
	var f int64
	if hasFrac {
		if len(frac) == 1 {
			frac += "0"
		}
		f, err = strconv.ParseInt(frac, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("money: invalid amount %q", s)
		}
	}
	total := w*100 + f
	if neg {
		total = -total
	}
	return Ngwee(total), nil
}
