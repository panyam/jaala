//go:build eval_llm

package memory

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"

	agent "github.com/panyam/chakra"
	"github.com/panyam/chakra/connection"
	"github.com/panyam/chakra/eval"
	"github.com/panyam/chakra/eval/longmemeval"
	"github.com/panyam/chakra/provider"
	"github.com/panyam/jaala/frontends/nlmodels/translator"
)

// TestPilot is #415's pilot: LongMemEval's long-context arm (1), jaala's one-shot arm (3) and chakra's
// MemoryArm over a jaala Memory (4), on the same model, graded by the benchmark's own judge. It costs
// money, so it runs only when asked, never in CI. `make exercise-memory` runs it; pilotFromEnv lists
// the settings. The key comes from OPENAI_API_KEY, and JAALA_PILOT=1 turns it on. The judge is
// upstream's gpt-4o-2024-08-06 by default, whatever model answers, as chakra's DatasetAdapter.Judge.
// It reports and never gates: the numbers go on #437.
func TestPilot(t *testing.T) {
	if os.Getenv("JAALA_PILOT") == "" || os.Getenv("OPENAI_API_KEY") == "" {
		t.Skip("JAALA_PILOT or OPENAI_API_KEY is not set")
	}
	run, err := pilotFromEnv(os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	model, judgeModel := run.model, run.judge
	p, err := provider.NewResponses(provider.ResponsesConfig{BaseURL: "https://api.openai.com/v1", Model: model,
		APIKey: os.Getenv("OPENAI_API_KEY")})
	if err != nil {
		t.Fatal(err)
	}
	prices := eval.Prices{model: {Input: run.priceIn, CachedInput: run.priceCached, Output: run.priceOut}}
	if run.extractModel != model {
		prices[run.extractModel] = connection.Price{Input: run.extractIn, CachedInput: run.extractCached, Output: run.extractOut}
	}
	jp, err := provider.NewResponses(provider.ResponsesConfig{BaseURL: "https://api.openai.com/v1", Model: judgeModel,
		APIKey: os.Getenv("OPENAI_API_KEY")})
	if err != nil {
		t.Fatal(err)
	}
	// A reasoning model spends a plain role's MaxTokens on thinking and replies empty, so both roles reason.
	role := translator.Role{Provider: p, Label: model, Reasoning: true}
	extract := role
	if run.extractModel != model {
		xp, err := provider.NewResponses(provider.ResponsesConfig{BaseURL: "https://api.openai.com/v1", Model: run.extractModel,
			APIKey: os.Getenv("OPENAI_API_KEY")})
		if err != nil {
			t.Fatal(err)
		}
		extract = translator.Role{Provider: xp, Label: run.extractModel, Reasoning: true}
	}
	cfg := Config{Ingest: run.ingest, Extract: extract, Ask: role}
	adapters := map[string]struct {
		name    string
		adapter longmemeval.DatasetAdapter
	}{
		"long":    {"long context", longmemeval.DatasetAdapter{LongContext: true}},
		"oneshot": {"jaala one shot", longmemeval.DatasetAdapter{Arm: OneShotArm(cfg)}},
		"agent": {"jaala agent", longmemeval.DatasetAdapter{Arm: longmemeval.MemoryArm(func() (longmemeval.SessionMemory, error) {
			return New(Config{Ingest: run.ingest, Extract: extract})
		})}},
	}
	by := "ingested as turns, no model"
	if run.ingest == IngestFacts {
		by = "extracted by " + run.extractModel
	}
	t.Logf("%s, %d per type, arms %v, %s, judged by %s", run.path, run.perType, run.arms, by, judgeModel)
	var arms []struct {
		name    string
		adapter longmemeval.DatasetAdapter
	}
	for _, a := range run.arms {
		arm := adapters[a]
		arm.adapter.Path, arm.adapter.OfficialJudge, arm.adapter.Judge = run.path, true, jp
		arms = append(arms, arm)
	}
	for _, arm := range arms {
		suite := perTypeSuite(t, agent.RunnerConfig{Provider: p}, arm.adapter, run.perType)
		suite.ModelName, suite.Prices, suite.Concurrency = model, prices, run.concurrency
		rep := suite.Run(context.Background())
		t.Logf("== %s on %s, judged by %s: %d/%d\n%s", arm.name, model, judgeModel, rep.Passed, rep.Total, byAbility(rep))
		setup, turns := tokens(rep)
		t.Logf("tokens in/out: setup %d/%d, answering %d/%d", setup.InputTokens, setup.OutputTokens, turns.InputTokens, turns.OutputTokens)
		if c, ok := rep.CostPerCorrect(); ok {
			t.Logf("cost per correct answer: $%.4f", c)
		}
		for _, c := range rep.Cases {
			if !c.Pass {
				var why []string
				for _, sc := range c.Scores {
					why = append(why, sc.Name+": "+sc.Detail)
				}
				t.Logf("  failed %s: %s %s\n    answer: %q", c.Case, c.RunErr, strings.Join(why, "; "), c.Answer)
			}
		}
	}
}

// tokens adds up a report's setup usage (ingestion, and arm 3's question) and its answering usage,
// over every model.
func tokens(rep eval.SuiteReport) (setup, turns agent.Usage) {
	for _, c := range rep.Cases {
		for _, u := range c.SetupUsage {
			setup.InputTokens += u.InputTokens
			setup.OutputTokens += u.OutputTokens
		}
		for _, u := range c.Usage {
			turns.InputTokens += u.InputTokens
			turns.OutputTokens += u.OutputTokens
		}
	}
	return setup, turns
}

// questionTypes are LongMemEval's six question types.
var questionTypes = []string{"single-session-user", "single-session-assistant", "single-session-preference",
	"multi-session", "knowledge-update", "temporal-reasoning"}

// perTypeSuite is a's first n questions of each question type, as one suite. The file opens with
// 133 temporal-reasoning questions, so a plain Limit would test one ability.
func perTypeSuite(t *testing.T, cfg agent.RunnerConfig, a longmemeval.DatasetAdapter, n int) eval.Suite {
	t.Helper()
	var all eval.Suite
	for _, qt := range questionTypes {
		a.Types, a.Limit = func(got string) bool { return got == qt }, n
		s, ok, err := eval.LoadSuite(cfg, a)
		if err != nil {
			t.Fatal(err)
		}
		if !ok {
			t.Skip("the dataset gave no cases")
		}
		if all.Cases == nil {
			all = s
			continue
		}
		all.Cases = append(all.Cases, s.Cases...)
	}
	return all
}

// byAbility tallies a report's cases by question type, the part of a case's name before its slash.
func byAbility(rep eval.SuiteReport) string {
	pass, total := map[string]int{}, map[string]int{}
	for _, c := range rep.Cases {
		ability, _, _ := strings.Cut(c.Case, "/")
		total[ability]++
		if c.Pass {
			pass[ability]++
		}
	}
	names := make([]string, 0, len(total))
	for n := range total {
		names = append(names, n)
	}
	sort.Strings(names)
	var b strings.Builder
	for _, n := range names {
		fmt.Fprintf(&b, "  %-28s %d/%d\n", n, pass[n], total[n])
	}
	return b.String()
}
