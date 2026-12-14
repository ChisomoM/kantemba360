package shops

import (
	"errors"
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Validation errors. The handler shows their text to the user.
var (
	ErrShopNameRequired = errors.New("shop name is required")
	ErrInvalidSlug      = errors.New("shop link must be 3 to 40 letters, numbers or single dashes")
	ErrReservedSlug     = errors.New("that shop link is reserved, please pick another")
	ErrSlugTaken        = errors.New("that shop link is taken, please pick another")
	ErrInvalidPhone     = errors.New("enter a Zambian mobile number, e.g. 0971234567")
	ErrInvalidEmail     = errors.New("a valid email is required")
	ErrInvalidTPIN      = errors.New("TPIN must be 10 digits")
	ErrInvalidJSON      = errors.New("hours and delivery_options must be JSON objects")
	ErrBadDeliveryFee   = errors.New("delivery fee must be between K0 and K100,000")
)

var slugPattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// reservedSlugs can't be shop links: they clash with routes or look official.
var reservedSlugs = map[string]bool{
	"default": true, "admin": true, "api": true, "app": true, "www": true, "dashboard": true,
	"controlhub": true, "login": true, "signup": true, "help": true, "support": true,
	"kantemba": true, "kantemba360": true, "ntemba": true, "ntemba360": true, "static": true,
	"webhooks": true, "status": true, "billing": true,
}

// Slugify turns a shop name into a link-safe slug: "Mama Joy's Kitchen" -> "mama-joys-kitchen".
func Slugify(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range norm.NFKD.String(strings.ToLower(name)) {
		switch {
		case unicode.Is(unicode.Mn, r): // drop accents
		case r == '\'' || r == '’':
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			dash = false
		default:
			if b.Len() > 0 && !dash {
				b.WriteByte('-')
				dash = true
			}
		}
	}
	s := strings.Trim(b.String(), "-")
	if len(s) > 40 {
		s = strings.Trim(s[:40], "-")
	}
	return s
}

// ValidateSlug checks format and reserved words.
func ValidateSlug(slug string) error {
	if len(slug) < 3 || len(slug) > 40 || !slugPattern.MatchString(slug) {
		return ErrInvalidSlug
	}
	if reservedSlugs[slug] {
		return ErrReservedSlug
	}
	return nil
}

// NormalizeZambianMobile returns a Zambian mobile number in E.164
// (+2609XXXXXXXX or +2607XXXXXXXX). It accepts 0971234567, 971234567,
// 260971234567 and +260 97 123 4567.
func NormalizeZambianMobile(in string) (string, error) {
	var digits strings.Builder
	for _, r := range in {
		if r >= '0' && r <= '9' {
			digits.WriteRune(r)
		} else if !strings.ContainsRune(" -()+.", r) {
			return "", ErrInvalidPhone
		}
	}
	d := digits.String()
	switch {
	case strings.HasPrefix(d, "260") && len(d) == 12:
		d = d[3:]
	case strings.HasPrefix(d, "0") && len(d) == 10:
		d = d[1:]
	}
	if len(d) != 9 || (d[0] != '9' && d[0] != '7') {
		return "", ErrInvalidPhone
	}
	return "+260" + d, nil
}

// ValidateTPIN accepts an empty value or 10 digits.
func ValidateTPIN(tpin string) error {
	if tpin == "" {
		return nil
	}
	if len(tpin) != 10 || strings.Trim(tpin, "0123456789") != "" {
		return ErrInvalidTPIN
	}
	return nil
}
