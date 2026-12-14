package payments

import (
	"context"
	"net/http"
	"testing"
	"time"
)

func TestMockOutcomes(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	m := &Mock{Secret: "s", ApproveAfter: 5 * time.Second, Now: func() time.Time { return now }}
	cases := map[string]Status{
		"260971234567": StatusSucceeded,
		"260971230000": StatusFailed,
		"260971231111": StatusFailed,
		"260971239999": StatusPending,
	}
	for msisdn, want := range cases {
		res, err := m.RequestPayment(context.Background(), Request{Reference: "r1", MSISDN: msisdn, AmountNgwee: 2500})
		if err != nil || res.Status != StatusPending {
			t.Fatalf("%s request: %+v %v", msisdn, res, err)
		}
		st, _ := m.GetStatus(context.Background(), "r1", res.ProviderRef)
		if want == StatusFailed {
			if st.Status != StatusFailed {
				t.Fatalf("%s: a failing wallet should answer at once, got %s", msisdn, st.Status)
			}
		} else if st.Status != StatusPending {
			t.Fatalf("%s answered before ApproveAfter", msisdn)
		}
		later := *m
		later.Now = func() time.Time { return now.Add(6 * time.Second) }
		st, err = later.GetStatus(context.Background(), "r1", res.ProviderRef)
		if err != nil || st.Status != want || st.AmountNgwee != 2500 {
			t.Fatalf("%s: got %+v %v, want %s", msisdn, st, err, want)
		}
	}
	if res, _ := m.RequestPayment(context.Background(), Request{Reference: "r2", MSISDN: "260971234567"}); res.Status != StatusFailed {
		t.Fatal("zero amount accepted")
	}
}

func TestMockCallbackSignature(t *testing.T) {
	m := &Mock{Secret: "s"}
	body := []byte(`{"reference":"r1","status":"succeeded","amount_ngwee":2500}`)
	h := http.Header{}
	h.Set("X-Mock-Signature", m.Sign(body))
	res, err := m.ParseCallback(h, body)
	if err != nil || res.Status != StatusSucceeded || res.AmountNgwee != 2500 {
		t.Fatalf("good callback: %+v %v", res, err)
	}
	h.Set("X-Mock-Signature", (&Mock{Secret: "other"}).Sign(body))
	if _, err := m.ParseCallback(h, body); err != ErrBadSignature {
		t.Fatalf("bad signature: %v", err)
	}
	if _, err := (&Mock{}).ParseCallback(h, body); err != ErrBadSignature {
		t.Fatal("empty secret accepted a callback")
	}
}
