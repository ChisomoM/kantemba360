package tokens

import "testing"

func TestGenerate(t *testing.T) {
	a, ha, err := Generate()
	if err != nil {
		t.Fatal(err)
	}
	b, hb, _ := Generate()
	if a == b || ha == hb {
		t.Fatal("tokens should be unique")
	}
	if len(a) != 43 {
		t.Fatalf("raw token length %d, want 43", len(a))
	}
	if Hash(a) != ha || len(ha) != 64 {
		t.Fatal("hash mismatch")
	}
}
