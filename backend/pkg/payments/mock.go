package payments

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Mock stands in for the gateway until one is chosen. It keeps no state: the
// outcome is decided by the last digits of the number charged, and the
// request time travels in ProviderRef.
//
//	...0000  fails at once: not enough money
//	...1111  fails at once: the customer declined
//	...9999  never answered (the request expires)
//	others   succeed ApproveAfter after the request
//
// Callbacks are JSON signed with HMAC-SHA256 of the body in X-Mock-Signature.
type Mock struct {
	Secret       string
	ApproveAfter time.Duration
	Now          func() time.Time // for tests; defaults to time.Now
}

// MockName is the provider name in URLs and the database.
const MockName = "mock"

// Name implements Provider.
func (m *Mock) Name() string { return MockName }

func (m *Mock) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

// MockCallback is the body of a mock callback.
type MockCallback struct {
	Reference   string `json:"reference"`
	ProviderRef string `json:"provider_ref"`
	Status      Status `json:"status"`
	AmountNgwee int64  `json:"amount_ngwee"`
	Reason      string `json:"reason,omitempty"`
}

// RequestPayment implements Provider.
func (m *Mock) RequestPayment(_ context.Context, req Request) (*Result, error) {
	if req.AmountNgwee <= 0 || req.Reference == "" || len(req.MSISDN) < 9 {
		return &Result{Reference: req.Reference, Status: StatusFailed, Reason: "the payment request was not valid"}, nil
	}
	ref := fmt.Sprintf("mock-%d-%d-%s", m.now().UnixMilli(), req.AmountNgwee, req.MSISDN[len(req.MSISDN)-4:])
	return &Result{Reference: req.Reference, ProviderRef: ref, Status: StatusPending, AmountNgwee: req.AmountNgwee}, nil
}

// GetStatus implements Provider.
func (m *Mock) GetStatus(_ context.Context, reference, providerRef string) (*Result, error) {
	parts := strings.Split(providerRef, "-")
	if len(parts) != 4 || parts[0] != "mock" {
		return nil, fmt.Errorf("mock: unknown payment %q", providerRef)
	}
	ms, err1 := strconv.ParseInt(parts[1], 10, 64)
	amount, err2 := strconv.ParseInt(parts[2], 10, 64)
	if err1 != nil || err2 != nil {
		return nil, fmt.Errorf("mock: unknown payment %q", providerRef)
	}
	res := &Result{Reference: reference, ProviderRef: providerRef, Status: StatusPending, AmountNgwee: amount}
	switch parts[3] {
	case "0000": // fails at once, as a wallet without enough money does
		res.Status, res.Reason = StatusFailed, "there wasn't enough money in the mobile money account"
	case "1111":
		res.Status, res.Reason = StatusFailed, "the payment was declined on the phone"
	case "9999":
		// never answered
	default:
		if !m.now().Before(time.UnixMilli(ms).Add(m.ApproveAfter)) {
			res.Status = StatusSucceeded
		}
	}
	return res, nil
}

// Sign returns the signature header value for a callback body.
func (m *Mock) Sign(body []byte) string {
	mac := hmac.New(sha256.New, []byte(m.Secret))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

// ParseCallback implements Provider.
func (m *Mock) ParseCallback(header http.Header, body []byte) (*Result, error) {
	got, err := hex.DecodeString(header.Get("X-Mock-Signature"))
	want, _ := hex.DecodeString(m.Sign(body))
	if m.Secret == "" || err != nil || !hmac.Equal(got, want) {
		return nil, ErrBadSignature
	}
	var cb MockCallback
	if err := json.Unmarshal(body, &cb); err != nil || cb.Reference == "" {
		return nil, fmt.Errorf("mock: bad callback body")
	}
	switch cb.Status {
	case StatusSucceeded, StatusFailed, StatusExpired, StatusPending:
	default:
		return nil, fmt.Errorf("mock: bad status %q", cb.Status)
	}
	return &Result{Reference: cb.Reference, ProviderRef: cb.ProviderRef, Status: cb.Status, AmountNgwee: cb.AmountNgwee, Reason: cb.Reason}, nil
}
