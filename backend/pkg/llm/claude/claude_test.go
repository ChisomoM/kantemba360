package claude

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/ChisomoM/kantemba360/backend/pkg/llm"
)

// fakeAPI answers /v1/messages with canned responses, in order, and keeps
// the request bodies.
type fakeAPI struct {
	mu        sync.Mutex
	responses []string
	bodies    []map[string]any
}

func (f *fakeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.URL.Path != "/v1/messages" || (r.Header.Get("X-Api-Key") != "test-key" && r.Header.Get("Authorization") != "Bearer test-key") {
		http.Error(w, `{"type":"error","error":{"type":"not_found_error","message":"no"}}`, http.StatusNotFound)
		return
	}
	raw, _ := io.ReadAll(r.Body)
	var body map[string]any
	_ = json.Unmarshal(raw, &body)
	f.bodies = append(f.bodies, body)
	if len(f.responses) == 0 {
		http.Error(w, `{"type":"error","error":{"type":"api_error","message":"no more"}}`, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, f.responses[0])
	f.responses = f.responses[1:]
}

func message(stop string, content string) string {
	return `{"id":"msg_1","type":"message","role":"assistant","model":"claude-haiku-5-5","stop_reason":"` + stop +
		`","content":` + content + `,"usage":{"input_tokens":100,"output_tokens":20,"cache_read_input_tokens":50}}`
}

func newAgent(t *testing.T, api *fakeAPI) *Agent {
	t.Helper()
	srv := httptest.NewServer(api)
	t.Cleanup(srv.Close)
	return New(Config{APIKey: "test-key", BaseURL: srv.URL})
}

func TestRunToolLoop(t *testing.T) {
	api := &fakeAPI{responses: []string{
		message("tool_use", `[{"type":"text","text":"Let me check."},{"type":"tool_use","id":"toolu_1","name":"search_products","input":{"query":"rice"}}]`),
		message("end_turn", `[{"type":"text","text":"Yes, we have *Rice 10kg* for K180.00."}]`),
	}}
	agent := newAgent(t, api)

	var calls []string
	res, err := agent.Run(context.Background(), llm.Request{
		System:  "You are a shop assistant.",
		Context: "Shop: Test",
		History: []llm.Turn{
			{Role: llm.RoleAssistant, Text: "Welcome!"}, // dropped: the customer goes first
			{Role: llm.RoleUser, Text: "hi"},
			{Role: llm.RoleUser, Text: "do you have rice?"}, // merged with "hi"
		},
		Tools: []llm.Tool{{Name: "search_products", Description: "Search.", Schema: map[string]any{
			"properties": map[string]any{"query": map[string]any{"type": "string"}}, "required": []string{"query"},
		}}},
	}, func(_ context.Context, name string, input json.RawMessage) (string, bool) {
		calls = append(calls, name+" "+string(input))
		return `{"products":[{"name":"Rice 10kg","price":"K180.00"}]}`, false
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Text != "Yes, we have *Rice 10kg* for K180.00." || res.Steps != 2 || len(res.ToolCalls) != 1 {
		t.Fatalf("result: %+v", res)
	}
	if res.InputTokens != 300 || res.OutputTokens != 40 {
		t.Fatalf("usage: %d in, %d out", res.InputTokens, res.OutputTokens)
	}
	if len(calls) != 1 || !strings.Contains(calls[0], `"query":"rice"`) {
		t.Fatalf("tool calls: %v", calls)
	}

	first := api.bodies[0]
	if first["model"] != DefaultModel {
		t.Fatalf("model: %v", first["model"])
	}
	if oc, _ := first["output_config"].(map[string]any); oc["effort"] != "low" {
		t.Fatalf("output_config: %v", first["output_config"])
	}
	if _, ok := first["thinking"]; ok {
		t.Fatal("thinking should be left to the model's default")
	}
	system, _ := first["system"].([]any)
	if len(system) != 2 || system[0].(map[string]any)["cache_control"] == nil || system[1].(map[string]any)["cache_control"] != nil {
		t.Fatalf("system blocks: %v", system)
	}
	msgs, _ := first["messages"].([]any)
	if len(msgs) != 1 || msgs[0].(map[string]any)["role"] != "user" {
		t.Fatalf("history: %v", msgs)
	}
	content := msgs[0].(map[string]any)["content"].([]any)
	if len(content) != 2 || content[0].(map[string]any)["text"] != "hi" || content[1].(map[string]any)["text"] != "do you have rice?" {
		t.Fatalf("merged turns: %v", content)
	}

	// The second call carries the model's turn and the tool result.
	msgs, _ = api.bodies[1]["messages"].([]any)
	if len(msgs) != 3 {
		t.Fatalf("second call messages: %d", len(msgs))
	}
	result := msgs[2].(map[string]any)["content"].([]any)[0].(map[string]any)
	if result["type"] != "tool_result" || result["tool_use_id"] != "toolu_1" {
		t.Fatalf("tool result: %v", result)
	}
}

func TestRunRefusalAndLimits(t *testing.T) {
	ctx := context.Background()
	req := llm.Request{System: "s", History: []llm.Turn{{Role: llm.RoleUser, Text: "hello"}}, MaxSteps: 2}
	noTools := func(context.Context, string, json.RawMessage) (string, bool) { return "", true }

	api := &fakeAPI{responses: []string{message("refusal", `[]`)}}
	if _, err := newAgent(t, api).Run(ctx, req, noTools); !errors.Is(err, llm.ErrRefused) {
		t.Fatalf("refusal: %v", err)
	}

	loop := message("tool_use", `[{"type":"tool_use","id":"toolu_1","name":"x","input":{}}]`)
	api = &fakeAPI{responses: []string{loop, loop, loop}}
	if _, err := newAgent(t, api).Run(ctx, req, noTools); !errors.Is(err, llm.ErrTooManySteps) {
		t.Fatalf("step limit: %v", err)
	}
	if len(api.bodies) != 2 {
		t.Fatalf("calls made: %d", len(api.bodies))
	}

	api = &fakeAPI{}
	if _, err := newAgent(t, api).Run(ctx, req, noTools); err == nil {
		t.Fatal("API error not returned")
	}
	if _, err := newAgent(t, &fakeAPI{}).Run(ctx, llm.Request{History: []llm.Turn{{Role: llm.RoleAssistant, Text: "x"}}}, noTools); err == nil {
		t.Fatal("no customer message accepted")
	}
}

func TestHistoryImages(t *testing.T) {
	msgs := history([]llm.Turn{
		{Role: llm.RoleUser, Text: "Blue chitenge K150", Images: []llm.Image{{MediaType: "image/jpeg", Data: []byte("jpeg")}}},
		{Role: llm.RoleAssistant, Text: "ok", Images: []llm.Image{{MediaType: "image/jpeg", Data: []byte("ignored")}}},
	})
	b, _ := json.Marshal(msgs)
	s := string(b)
	if len(msgs) != 2 || !strings.Contains(s, `"media_type":"image/jpeg"`) || !strings.Contains(s, `"data":"anBlZw=="`) || strings.Contains(s, "aWdub3JlZA") {
		t.Fatalf("history: %s", s)
	}
}
