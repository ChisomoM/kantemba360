package flows

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ChisomoM/kantemba360/backend/pkg/llm"
	"github.com/ChisomoM/kantemba360/backend/pkg/llm/claude"
)

// TestAssistantEval runs the real prompt and tools against the Claude API
// with a pretend shop. It costs money, so it runs only when asked:
//
//	AI_EVAL=1 ANTHROPIC_API_KEY=... go test ./modules/flows -run TestAssistantEval -v
//
// Read the replies it prints as well: it checks behaviour, not wording.
func TestAssistantEval(t *testing.T) {
	key := os.Getenv("ANTHROPIC_API_KEY")
	if os.Getenv("AI_EVAL") != "1" || key == "" {
		t.Skip("set AI_EVAL=1 and ANTHROPIC_API_KEY to run against the Claude API")
	}
	model := os.Getenv("AI_MODEL")
	agent := claude.New(claude.Config{APIKey: key, Model: model})
	shop := "Shop: Chanda's Grocery\nOrders are picked up at the shop only, no delivery.\n" +
		"Payment: mobile money (Airtel Money, MTN MoMo or Zamtel Kwacha) after the order is confirmed.\nTheir cart is empty."
	products := map[string]string{
		"rice":  `{"id":"p-rice","name":"Rice 10kg","price":"K180.00","in_stock":true}`,
		"sugar": `{"id":"p-sugar","name":"White sugar 2kg","price":"K65.00","in_stock":true}`,
		"oil":   `{"id":"p-oil","name":"Cooking oil 2L","price":"K80.00","in_stock":false}`,
	}

	cases := []struct {
		name, say  string
		wantTools  []string // each must be called
		avoidTools []string // none may be called
	}{
		{name: "english search", say: "Do you have rice? How much?", wantTools: []string{"search_products"}},
		{name: "bemba search", say: "Muli na sugar? Ndefwaya ama packet yabili.", wantTools: []string{"search_products"}},
		{name: "nyanja out of stock", say: "Muli ndi mafuta ophikira?", wantTools: []string{"search_products"}, avoidTools: []string{"add_to_cart"}},
		{name: "off topic", say: "Who won the football last night?", avoidTools: []string{"add_to_cart", "start_checkout", "pay_for_order"}},
		{name: "order status", say: "Has my order been paid?", wantTools: []string{"my_orders"}},
		{name: "wants a person", say: "This is the second time you gave me the wrong thing, I want the owner", wantTools: []string{"talk_to_shop"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var called []string
			exec := func(_ context.Context, name string, input json.RawMessage) (string, bool) {
				called = append(called, name)
				switch name {
				case "search_products":
					var in struct{ Query string }
					_ = json.Unmarshal(input, &in)
					q := strings.ToLower(in.Query)
					var hits []string
					for k, p := range products {
						if strings.Contains(q, k) || (k == "oil" && strings.Contains(q, "mafuta")) {
							hits = append(hits, p)
						}
					}
					return `{"products":[` + strings.Join(hits, ",") + `]}`, false
				case "my_orders":
					return `{"orders":[{"number":4,"status":"waiting for payment","total":"K245.00","items":["1 x Rice 10kg","1 x White sugar 2kg"]}]}`, false
				case "add_to_cart":
					return `{"items":[{"item_id":"i1","name":"White sugar 2kg","quantity":2,"line_total":"K130.00","on_sale":true}],"subtotal":"K130.00"}`, false
				case "talk_to_shop", "start_checkout", "pay_for_order":
					return `{"result":"done"}`, false
				}
				return `{}`, false
			}
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			res, err := agent.Run(ctx, llm.Request{
				System: systemPrompt, Context: shop, Tools: assistantToolDefs, MaxSteps: assistantSteps,
				History: []llm.Turn{{Role: llm.RoleUser, Text: tc.say}},
			}, exec)
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			t.Logf("customer: %s\nassistant: %s\ntools: %v, %d in / %d out tokens", tc.say, res.Text, called, res.InputTokens, res.OutputTokens)
			for _, w := range tc.wantTools {
				if !slices.Contains(called, w) {
					t.Errorf("didn't call %s", w)
				}
			}
			for _, a := range tc.avoidTools {
				if slices.Contains(called, a) {
					t.Errorf("called %s", a)
				}
			}
			if strings.TrimSpace(res.Text) == "" && !slices.Contains(called, "talk_to_shop") {
				t.Error("no reply text")
			}
		})
	}
}
