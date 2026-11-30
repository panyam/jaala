package mcp_test

import (
	"strings"
	"testing"

	"github.com/panyam/jaala/frontends/mcp"
)

// explain with why_not follows an empty answer into the module's rules. controls: without why_not, or
// when the program answers, the text has no such part.
func TestExplainWithWhyNotSaysWhyRuleByRule(t *testing.T) {
	c := dial(t, pack, mcp.Options{})
	const head = "why no row, rule by rule:"
	text := c.ToolCall("explain", map[string]any{"program": `trip.reach("e", ?t) => ?t`, "why_not": true})
	if !strings.Contains(text, head+"\n"+`trip.reach("e", ?t) matched nothing`) || !strings.Contains(text, `in trip.reach(?a, ?b) :- road(?a, ?b), asked trip.reach("e", ?t):`) || !strings.Contains(text, `road(?a, ?b) matched nothing (called as road("e", ?b))`) {
		t.Errorf("why_not:\n%s", text)
	}
	if text := c.ToolCall("explain", map[string]any{"program": `trip.reach("e", ?t) => ?t`}); strings.Contains(text, head) || !strings.Contains(text, "matched nothing") {
		t.Errorf("control, without why_not:\n%s", text)
	}
	if text := c.ToolCall("explain", map[string]any{"program": `trip.reach("a", ?t) => ?t`, "why_not": true}); strings.Contains(text, head) || !strings.HasPrefix(text, "4 rows\n") {
		t.Errorf("control, an answer:\n%s", text)
	}
}
