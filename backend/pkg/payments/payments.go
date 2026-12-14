// Package payments talks to the mobile money gateway that sends payment
// prompts ("push" requests) to customers' phones. The gateway is not chosen
// yet, so the platform runs on Mock; a real gateway is one more Provider.
package payments

import (
	"context"
	"errors"
	"net/http"
)

// Status of a payment request at the gateway.
type Status string

const (
	StatusPending   Status = "pending"   // the prompt is on the customer's phone
	StatusSucceeded Status = "succeeded" // money received
	StatusFailed    Status = "failed"    // declined, not enough money, wrong PIN...
	StatusExpired   Status = "expired"   // nobody answered in time
)

// Final reports whether the status will not change any more.
func (s Status) Final() bool { return s != StatusPending }

// Request asks the gateway to send a payment prompt.
type Request struct {
	Reference   string // ours, unique; the gateway sends it back
	MSISDN      string // mobile money number, digits only, e.g. 260971234567
	AmountNgwee int64
	Currency    string // ZMW
	Description string // shown on the prompt where the network allows
	CallbackURL string // where the gateway posts the outcome
}

// Result is what the gateway says about a request.
type Result struct {
	Reference   string
	ProviderRef string
	Status      Status
	AmountNgwee int64  // 0 when the gateway doesn't say
	Reason      string // why it failed, in words a customer understands
}

// Provider is one payment gateway.
type Provider interface {
	Name() string
	// RequestPayment sends the prompt. A gateway that refuses straight away
	// (for example an unsupported network) returns a failed Result, not an
	// error; an error means "try again later".
	RequestPayment(ctx context.Context, req Request) (*Result, error)
	// ParseCallback checks the signature and reads a callback.
	ParseCallback(header http.Header, body []byte) (*Result, error)
	// GetStatus asks the gateway where a request stands.
	GetStatus(ctx context.Context, reference, providerRef string) (*Result, error)
}

// ErrBadSignature means a callback was not signed by the gateway.
var ErrBadSignature = errors.New("payments: bad callback signature")
