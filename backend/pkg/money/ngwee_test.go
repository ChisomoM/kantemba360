package money

import "testing"

func TestString(t *testing.T) {
	cases := map[Ngwee]string{
		0:         "K0.00",
		5:         "K0.05",
		1250:      "K12.50",
		125050:    "K1,250.50",
		100000000: "K1,000,000.00",
		-305:      "-K3.05",
	}
	for in, want := range cases {
		if got := in.String(); got != want {
			t.Errorf("%d: got %s, want %s", in, got, want)
		}
	}
}

func TestParseKwacha(t *testing.T) {
	ok := map[string]Ngwee{"12": 1200, "12.5": 1250, "12.05": 1205, "K1,250.50": 125050, " k20 ": 2000, "-3.05": -305}
	for in, want := range ok {
		got, err := ParseKwacha(in)
		if err != nil || got != want {
			t.Errorf("%q: got %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "abc", "1.234", "1.", ".5", "1.2.3"} {
		if _, err := ParseKwacha(bad); err == nil {
			t.Errorf("%q should fail", bad)
		}
	}
	if FromKwacha(7) != 700 {
		t.Error("FromKwacha")
	}
}
