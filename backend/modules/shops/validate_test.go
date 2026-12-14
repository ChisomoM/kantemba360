package shops

import "testing"

func TestSlugify(t *testing.T) {
	cases := map[string]string{
		"Mama Joy's Kitchen":      "mama-joys-kitchen",
		"  Chilenje  Hardware!! ": "chilenje-hardware",
		"Café Ñandú":              "cafe-nandu",
		"---":                     "",
		"ABC 123":                 "abc-123",
		"a very long shop name that goes on and on and on forever": "a-very-long-shop-name-that-goes-on-and-o",
	}
	for in, want := range cases {
		if got := Slugify(in); got != want {
			t.Errorf("Slugify(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestValidateSlug(t *testing.T) {
	for _, ok := range []string{"abc", "mama-joys", "shop-1"} {
		if err := ValidateSlug(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"ab", "-abc", "abc-", "a--b", "Abc", "a_b", "admin", "kantemba360"} {
		if ValidateSlug(bad) == nil {
			t.Errorf("%q should be rejected", bad)
		}
	}
}

func TestNormalizeZambianMobile(t *testing.T) {
	ok := map[string]string{
		"0971234567":       "+260971234567",
		"971234567":        "+260971234567",
		"260971234567":     "+260971234567",
		"+260 97 123 4567": "+260971234567",
		"0761234567":       "+260761234567",
		"(077) 123-4567":   "+260771234567",
	}
	for in, want := range ok {
		got, err := NormalizeZambianMobile(in)
		if err != nil || got != want {
			t.Errorf("%q: got %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "12345", "0211234567", "+27821234567", "09712345678", "097abc4567"} {
		if _, err := NormalizeZambianMobile(bad); err == nil {
			t.Errorf("%q should be rejected", bad)
		}
	}
}

func TestValidateTPIN(t *testing.T) {
	if ValidateTPIN("") != nil || ValidateTPIN("1001234567") != nil {
		t.Error("valid TPIN rejected")
	}
	if ValidateTPIN("123") == nil || ValidateTPIN("10012345ab") == nil {
		t.Error("invalid TPIN accepted")
	}
}
