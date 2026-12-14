// Package llm is the small surface the shop assistant needs from a language
// model: run one customer turn with tools until the model has an answer.
// Modules depend on this package, never on a vendor SDK, so tests use a
// fake and the model can change without touching the modules.
package llm

import (
	"context"
	"encoding/json"
	"errors"
)

// Roles of a history turn.
const (
	RoleUser      = "user"
	RoleAssistant = "assistant"
)

// Turn is one earlier message of the conversation, as plain text, with any
// photos the customer sent (only on user turns).
type Turn struct {
	Role   string
	Text   string
	Images []Image
}

// Image is a photo for the model to look at.
type Image struct {
	MediaType string // image/jpeg, image/png, image/gif or image/webp
	Data      []byte
}

// Tool is a function the model may call. Schema is a JSON Schema object.
type Tool struct {
	Name        string
	Description string
	Schema      map[string]any
}

// Request is one customer turn.
type Request struct {
	// System is the fixed instructions; Context is per-shop and per-turn
	// detail sent after them, so the fixed part can be cached.
	System  string
	Context string
	History []Turn // oldest first; the last one is the customer's new message
	Tools   []Tool
	// MaxSteps caps model calls in the turn (each tool round is one).
	MaxSteps int
}

// Executor runs a tool call and returns the result text for the model.
// isError tells the model the call failed, with result saying why.
type Executor func(ctx context.Context, name string, input json.RawMessage) (result string, isError bool)

// Result is what the model said at the end of the turn.
type Result struct {
	Text         string
	Steps        int
	ToolCalls    []string // names, in order
	InputTokens  int64
	OutputTokens int64
	Model        string
}

// Errors from Run.
var (
	// ErrRefused means the model's safety checks declined the turn.
	ErrRefused = errors.New("llm: the model declined to answer")
	// ErrTooManySteps means the model kept calling tools past MaxSteps.
	ErrTooManySteps = errors.New("llm: too many tool rounds")
)

// Agent runs turns.
type Agent interface {
	Run(ctx context.Context, req Request, exec Executor) (*Result, error)
}
