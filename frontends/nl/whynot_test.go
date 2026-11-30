package nl_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/panyam/jaala/frontends/nl"
	"github.com/panyam/jaala/internal/guide"
)

// With Options.WhyNot an empty answer follows the missing row into the module's rules, and its error,
// which goes back to the model, carries that after Prompts.WhyNot, or a host's own heading. control:
// without the option there is no Absence and no heading.
func TestAnEmptyAnswerSaysWhyRuleByRuleWhenAsked(t *testing.T) {
	v, b := guide.Deps(t)
	ctx := context.Background()
	draw := func(o nl.Options) *nl.EmptyAnswer {
		s, err := nl.NewSession(ctx, "q", v, nil, o)
		if err != nil {
			t.Fatal(err)
		}
		_, _, err = s.Draw(ctx, nl.Try{Text: `deps.depends_on("util", ?d) => ?d`})
		var ea *nl.EmptyAnswer
		if !errors.As(err, &ea) {
			t.Fatalf("not empty: %v", err)
		}
		return ea
	}
	head := nl.DefaultPrompts().WhyNot
	ea := draw(nl.Options{Base: b, WhyNot: true})
	if ea.Absence == nil || ea.Absence.Goal == nil || !strings.Contains(ea.Error(), head+"\n"+ea.Absence.String()) || !strings.Contains(ea.Error(), `deps._step("util", ?b)`) {
		t.Errorf("WhyNot: %v\n%+v", ea, ea.Absence)
	}
	own := draw(nl.Options{Base: b, WhyNot: true, Pack: &nl.Pack{Prompts: &nl.Prompts{WhyNot: "Rule by rule:"}}})
	if !strings.Contains(own.Error(), "Rule by rule:\n") || strings.Contains(own.Error(), head) {
		t.Errorf("a host's heading: %v", own)
	}
	off := draw(nl.Options{Base: b})
	if off.Absence != nil || strings.Contains(off.Error(), head) {
		t.Errorf("control, off: %v", off)
	}
}
