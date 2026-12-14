// Package claude runs llm turns on the Claude API.
package claude

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/ChisomoM/kantemba360/backend/pkg/llm"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

// DefaultModel is Claude Haiku 5.5: fast and cheap enough for shop chat.
const DefaultModel = "claude-haiku-5-5"

// Config sets up the client.
type Config struct {
	APIKey    string
	Model     string        // default DefaultModel
	MaxTokens int64         // per model call, default 1024
	Timeout   time.Duration // per model call, default 30s
	BaseURL   string        // for tests
}

// Agent runs turns on Claude.
type Agent struct {
	client anthropic.Client
	model  string
	max    int64
}

// New creates the agent.
func New(cfg Config) *Agent {
	opts := []option.RequestOption{option.WithAPIKey(cfg.APIKey), option.WithMaxRetries(2)}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	opts = append(opts, option.WithRequestTimeout(timeout))
	if cfg.BaseURL != "" {
		opts = append(opts, option.WithBaseURL(cfg.BaseURL))
	}
	a := &Agent{client: anthropic.NewClient(opts...), model: cfg.Model, max: cfg.MaxTokens}
	if a.model == "" {
		a.model = DefaultModel
	}
	if a.max <= 0 {
		a.max = 1024
	}
	return a
}

// history turns plain turns into API messages: roles alternate and the
// first message is the customer's.
func history(turns []llm.Turn) []anthropic.MessageParam {
	var out []anthropic.MessageParam
	var role string
	var blocks []anthropic.ContentBlockParamUnion
	flush := func() {
		if len(blocks) == 0 {
			return
		}
		if role == llm.RoleAssistant {
			out = append(out, anthropic.NewAssistantMessage(blocks...))
		} else {
			out = append(out, anthropic.NewUserMessage(blocks...))
		}
		blocks = nil
	}
	for _, t := range turns {
		tx := strings.TrimSpace(t.Text)
		r := llm.RoleUser
		if t.Role == llm.RoleAssistant {
			r = llm.RoleAssistant
		}
		var add []anthropic.ContentBlockParamUnion
		if r == llm.RoleUser {
			for _, img := range t.Images {
				if len(img.Data) > 0 {
					add = append(add, anthropic.NewImageBlockBase64(img.MediaType, base64.StdEncoding.EncodeToString(img.Data)))
				}
			}
		}
		if tx != "" {
			add = append(add, anthropic.NewTextBlock(tx))
		}
		if len(add) == 0 {
			continue
		}
		if role == "" && r == llm.RoleAssistant {
			continue // the API wants the customer first
		}
		if r != role {
			flush()
			role = r
		}
		blocks = append(blocks, add...)
	}
	flush()
	return out
}

func tools(ts []llm.Tool) []anthropic.ToolUnionParam {
	out := make([]anthropic.ToolUnionParam, 0, len(ts))
	for i := range ts {
		t := ts[i]
		schema := anthropic.ToolInputSchemaParam{Properties: t.Schema["properties"]}
		if req, ok := t.Schema["required"].([]string); ok {
			schema.Required = req
		}
		p := anthropic.ToolParam{Name: t.Name, Description: anthropic.String(t.Description), InputSchema: schema}
		out = append(out, anthropic.ToolUnionParam{OfTool: &p})
	}
	return out
}

// Run implements llm.Agent with a manual tool loop.
func (a *Agent) Run(ctx context.Context, req llm.Request, exec llm.Executor) (*llm.Result, error) {
	msgs := history(req.History)
	if len(msgs) == 0 {
		return nil, fmt.Errorf("claude: no customer message")
	}
	system := []anthropic.TextBlockParam{{Text: req.System, CacheControl: anthropic.NewCacheControlEphemeralParam()}}
	if req.Context != "" {
		system = append(system, anthropic.TextBlockParam{Text: req.Context})
	}
	maxSteps := req.MaxSteps
	if maxSteps <= 0 {
		maxSteps = 6
	}
	res := &llm.Result{Model: a.model}
	toolDefs := tools(req.Tools)
	for res.Steps < maxSteps {
		res.Steps++
		resp, err := a.client.Messages.New(ctx, anthropic.MessageNewParams{
			Model:        a.model,
			MaxTokens:    a.max,
			System:       system,
			Messages:     msgs,
			Tools:        toolDefs,
			OutputConfig: anthropic.OutputConfigParam{Effort: anthropic.OutputConfigEffortLow},
		})
		if err != nil {
			return res, fmt.Errorf("claude: %w", err)
		}
		res.InputTokens += resp.Usage.InputTokens + resp.Usage.CacheReadInputTokens + resp.Usage.CacheCreationInputTokens
		res.OutputTokens += resp.Usage.OutputTokens
		if resp.StopReason == anthropic.StopReasonRefusal {
			return res, llm.ErrRefused
		}
		// Keep the reply as it came, thinking blocks included, for the next call.
		msgs = append(msgs, resp.ToParam())

		var text []string
		var results []anthropic.ContentBlockParamUnion
		for _, block := range resp.Content {
			switch b := block.AsAny().(type) {
			case anthropic.TextBlock:
				if s := strings.TrimSpace(b.Text); s != "" {
					text = append(text, s)
				}
			case anthropic.ToolUseBlock:
				res.ToolCalls = append(res.ToolCalls, b.Name)
				out, isErr := exec(ctx, b.Name, json.RawMessage(b.JSON.Input.Raw()))
				results = append(results, anthropic.NewToolResultBlock(b.ID, out, isErr))
			}
		}
		if resp.StopReason != anthropic.StopReasonToolUse || len(results) == 0 {
			res.Text = strings.Join(text, "\n\n")
			return res, nil
		}
		msgs = append(msgs, anthropic.NewUserMessage(results...))
	}
	return res, llm.ErrTooManySteps
}
