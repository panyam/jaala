package datalog

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/panyam/jaala/ns"
)

// asked runs query under ev with WhyNot and returns what it filled.
func asked(t *testing.T, ev Evaluator, query string, b *Base, opts ...Option) *Absence {
	t.Helper()
	var a Absence
	if _, err := ev.Eval(bg, mustParse(t, query), b, append(opts, WhyNot(&a))...); err != nil {
		t.Fatalf("%T: %s: %v", ev, query, err)
	}
	return &a
}

var whyEvaluators = []Evaluator{Naive{}, SemiNaive{}, SemiNaive{WrittenOrder: true}}

func TestWhyNotNamesTheFirstLiteralNoBindingGotPast(t *testing.T) {
	cases := []struct{ name, query, want string }{
		{"a join", `edge("a", ?x), edge(?x, "a") => ?x`, `
edge(?x, "a") matched nothing (called as edge("b", "a"))
  after ?x = "b"`},
		{"a comparison, with every binding before it", `edge(?a, ?b), ?b = "q" => ?a`, `
?b = "q" held for none (called as "b" = "q")
  after ?a = "a", ?b = "b"; ?a = "b", ?b = "c"; ?a = "c", ?b = "d"`},
		{"the first literal, with nothing reached before it", `edge("zz", ?b) => ?b`, `
edge("zz", ?b) matched nothing`},
		{"a not written first waits for what binds it", `not weight(?n, _), node(?n) => ?n`, `
not weight(?n, _) let nothing through (called as not weight("a", _))
  after ?n = "a"; ?n = "b"; ?n = "c"; ?n = "d"; ?n = "x"
  because weight("a", 1) holds`},
		{"a not over a derived relation", `heavy(?n) :- weight(?n, ?w), ?w > 2; node(?n), ?n = "d", not heavy(?n) => ?n`, `
not heavy(?n) let nothing through (called as not heavy("d"))
  after ?n = "d"
  because heavy("d") holds`},
		{"each rule asked with the call's values", `far(?a, ?c) :- edge(?a, ?b), edge(?b, ?c), weight(?c, 99); far(?a, ?c) :- edge(?c, ?a), weight(?c, 99); far("a", ?y) => ?y`, `
far("a", ?y) matched nothing
  in far(?a, ?c) :- edge(?a, ?b), edge(?b, ?c), weight(?c, 99), asked far("a", ?y):
    weight(?c, 99) matched nothing (called as weight("c", 99))
      after ?b = "b", ?c = "c"
  in far(?a, ?c) :- edge(?c, ?a), weight(?c, 99), asked far("a", ?y):
    edge(?c, ?a) matched nothing (called as edge(?c, "a"))`},
		{"a head that can't be the call", `p("b", ?y) :- edge("a", ?y); p(?x, ?y) :- edge(?x, ?y), ?y = "zz"; p("a", ?y) => ?y`, `
p("a", ?y) matched nothing
  in p("b", ?y) :- edge("a", ?y), asked p("a", ?y): can't, its head has "b" where the call has "a"
  in p(?x, ?y) :- edge(?x, ?y), ?y = "zz", asked p("a", ?y):
    ?y = "zz" held for none (called as "b" = "zz")
      after ?y = "b"`},
		{"a head expression compared with the call's value", `twice(?x, ?y * 2) :- weight(?x, ?y); twice("a", 5)`, `
twice("a", 5) matched nothing
  in twice(?x, ?y * 2) :- weight(?x, ?y), asked twice("a", 5):
    ?y * 2 = 5 held for none (called as 1 * 2 = 5)
      after ?y = 1`},
		{"recursion, as deep as whyDepth", `reach(?x, ?y) :- edge(?x, ?y); reach(?x, ?y) :- edge(?x, ?z), reach(?z, ?y); reach("b", "x")`, `
reach("b", "x") matched nothing
  in reach(?x, ?y) :- edge(?x, ?y), asked reach("b", "x"):
    edge(?x, ?y) matched nothing (called as edge("b", "x"))
  in reach(?x, ?y) :- edge(?x, ?z), reach(?z, ?y), asked reach("b", "x"):
    reach(?z, ?y) matched nothing (called as reach("c", "x"))
      after ?z = "c"
      in reach(?x, ?y) :- edge(?x, ?y), asked reach("c", "x"):
        edge(?x, ?y) matched nothing (called as edge("c", "x"))
      in reach(?x, ?y) :- edge(?x, ?z), reach(?z, ?y), asked reach("c", "x"):
        reach(?z, ?y) matched nothing (called as reach("d", "x"))
          after ?z = "d"
          in reach(?x, ?y) :- edge(?x, ?y), asked reach("d", "x"):
            edge(?x, ?y) matched nothing (called as edge("d", "x"))
          in reach(?x, ?y) :- edge(?x, ?z), reach(?z, ?y), asked reach("d", "x"):
            edge(?x, ?z) matched nothing (called as edge("d", ?z))`},
		{"a closure's walk", `edge(?a, ?b), graph.closure("edge", ?b, "x", 1, 0, ?d) => ?a`, `
graph.closure("edge", ?b, "x", 1, 0, ?d) matched nothing (called as graph.closure("edge", "b", "x", 1, 0, ?d))
  after ?a = "a", ?b = "b"; ?a = "b", ?b = "c"; ?a = "c", ?b = "d"
  the walk from "b" reached 2 nodes: "c", "d"`},
		{"a path walked back from its bound end", `graph.paths("edge", ?s, "x", "trail", 1, 3, ?p) => ?p`, `
graph.paths("edge", ?s, "x", "trail", 1, 3, ?p) matched nothing
  the walk back from "x" reached 0 nodes`},
	}
	for _, c := range cases {
		for _, ev := range whyEvaluators {
			a := asked(t, ev, c.query, baseFor(std(graph())))
			if got, want := a.String(), strings.TrimPrefix(c.want, "\n"); got != want {
				t.Errorf("%s: %T: %s\n%s\nwant\n%s", c.name, ev, c.query, got, want)
			}
		}
	}
}

// One level past whyDepth is left unasked and marked, and a chain one step shorter is asked to its end:
// the control shows the depth, not the chain's end, stopped the deeper one.
func TestWhyNotStopsAtItsDepth(t *testing.T) {
	const rules = `reach(?x, ?y) :- edge(?x, ?y); reach(?x, ?y) :- edge(?x, ?z), reach(?z, ?y); `
	deepest := func(a *Absence) *AbsentLiteral {
		sl := a.Goal.Stopped
		for len(sl.Rules) == 2 && sl.Rules[1].Stopped != nil && sl.Rules[1].Stopped.Literal == "reach(?z, ?y)" {
			sl = sl.Rules[1].Stopped
		}
		return sl
	}
	deep := deepest(asked(t, SemiNaive{}, rules+`reach("a", "x")`, baseFor(std(graph()))))
	if !deep.Deeper || len(deep.Rules) != 0 || deep.Called != `reach("d", "x")` {
		t.Errorf("from a: %+v", deep)
	}
	short := deepest(asked(t, SemiNaive{}, rules+`reach("b", "x")`, baseFor(std(graph()))))
	if short.Deeper || len(short.Rules) != 2 {
		t.Errorf("control, from b: %+v", short)
	}
}

func TestWhyNotLeavesAnAnsweringQueryAlone(t *testing.T) {
	a := asked(t, SemiNaive{}, `edge(?a, ?b) => ?a`, baseFor(std(graph())))
	if a.Rows != 3 || a.Goal != nil || a.Error != "" {
		t.Errorf("%+v", a)
	}
	a = asked(t, SemiNaive{}, `edge("zz", ?b) => ?b`, baseFor(std(graph())))
	if a.Rows != 0 || a.Goal == nil {
		t.Errorf("control, an empty answer: %+v", a)
	}
}

// A goal variable the host binds reads as the constant it stands for, whether bound to one value or
// several.
func TestWhyNotReadsTheHostsBindings(t *testing.T) {
	q := `edge(?s, ?x), edge(?x, "a") => ?x`
	one := asked(t, SemiNaive{}, q, baseFor(std(graph())), Bind(map[Var][]ns.Value{"s": {ns.S("b")}}))
	if sl := one.Goal.Stopped; sl == nil || sl.Called != `edge("c", "a")` {
		t.Errorf("one value: %s", one)
	}
	several := asked(t, SemiNaive{}, q, baseFor(std(graph())), Bind(map[Var][]ns.Value{"s": {ns.S("b"), ns.S("c")}}))
	if sl := several.Goal.Stopped; sl == nil || sl.Called != `edge("c", "a")` || len(sl.Reached) != 2 || sl.Reached[1]["x"].S != "d" {
		t.Errorf("several values: %s", several)
	}
	unbound := asked(t, SemiNaive{}, q, baseFor(std(graph())))
	if sl := unbound.Goal.Stopped; sl == nil || sl.Called != `edge("b", "a")` {
		t.Errorf("control, unbound: %s", unbound)
	}
}

func TestWhyNotsProbesCountNoWork(t *testing.T) {
	q := `reach(?x, ?y) :- edge(?x, ?y); reach(?x, ?y) :- edge(?x, ?z), reach(?z, ?y); reach("a", "x")`
	plain := baseFor(std(graph()))
	if _, err := (SemiNaive{}).Eval(bg, mustParse(t, q), plain); err != nil {
		t.Fatal(err)
	}
	withWhy := baseFor(std(graph()))
	asked(t, SemiNaive{}, q, withWhy)
	if plain.Work() == 0 || withWhy.Work() != plain.Work() {
		t.Errorf("work %d with WhyNot, %d without", withWhy.Work(), plain.Work())
	}
}

// A probe that runs out of the Eval's budget ends the answer with why, keeping what came before it.
// The planned goal reads edge first, from its constant, so the Eval fits the budget; the written
// order's first probe derives reach whole, and doesn't.
func TestWhyNotStopsAtItsBudget(t *testing.T) {
	src := ns.NewMemSource().Declare("edge", "from", "to")
	for i := 0; i < 60; i++ {
		src.Add("edge", ns.Tuple{Vals: []ns.Value{ns.S(fmt.Sprint(i)), ns.S(fmt.Sprint(i + 1))}})
	}
	q := `reach(?x, ?y) :- edge(?x, ?y); reach(?x, ?y) :- edge(?x, ?z), reach(?z, ?y); reach(?a, ?b), edge(?b, "zz") => ?a`
	a := asked(t, SemiNaive{}, q, baseFor(std(src)), Budget(2000))
	if a.Error == "" || !strings.Contains(a.Error, "budget") || a.Goal == nil || a.Goal.Stopped != nil {
		t.Errorf("%+v\n%s", a, a)
	}
	a = asked(t, SemiNaive{}, q, baseFor(std(src)))
	if a.Error != "" || a.Goal.Stopped == nil || a.Goal.Stopped.Literal != `edge(?b, "zz")` {
		t.Errorf("control, no budget: %s", a)
	}
}

func TestAnAbsenceReadsBackFromJSON(t *testing.T) {
	a := asked(t, SemiNaive{}, `heavy(?n) :- weight(?n, ?w), ?w > 2; node(?n), ?n = "d", not heavy(?n) => ?n`, baseFor(std(graph())))
	if a.Goal.Stopped.Blocked == nil || a.Goal.Stopped.Blocked.Rule == "" {
		t.Fatalf("no derived witness: %s", a)
	}
	data, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	var back Absence
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	if back.String() != a.String() || back.Goal.Stopped.Blocked.Rule != a.Goal.Stopped.Blocked.Rule {
		t.Errorf("read back\n%s\nwant\n%s", back.String(), a.String())
	}
}

// Under At the probes read the version the Eval did. Version 0 holds a->b and not b->c, version 1 the
// reverse, so at 0 the second literal stops the row and at 1 the first does. The Across control
// explains nothing and says so.
func TestWhyNotAsksTheEvalsVersion(t *testing.T) {
	src := ns.NewTimedMemSource(ns.Span(0, 2))
	src.Declare("edge", "from", "to")
	src.Add("edge", ns.Bits(0), nil, ns.S("a"), ns.S("b"))
	src.Add("edge", ns.Bits(1), nil, ns.S("b"), ns.S("c"))
	q := `edge("a", ?x), edge(?x, "c") => ?x`
	for v, want := range map[ns.Version]string{0: `edge(?x, "c")`, 1: `edge("a", ?x)`} {
		a := asked(t, SemiNaive{}, q, baseFor(std(src)), At(v))
		if a.Goal == nil || a.Goal.Stopped == nil || a.Goal.Stopped.Literal != want {
			t.Errorf("at %d: %s", v, a)
		}
	}
	a := asked(t, SemiNaive{}, q, baseFor(std(src)), Across(ns.Span(0, 2)))
	if a.Goal != nil || !strings.Contains(a.Error, "Across") {
		t.Errorf("across: %+v", a)
	}
}

// A module's rules are followed as the query's own are, its private members named as its text names
// them. The control shows a goal still can't call a private member: only WhyNot's probes may.
func TestWhyNotFollowsAModulesRules(t *testing.T) {
	mods := []string{"deps", `reaches(?a, ?b) :- _hop(?a, ?b); reaches(?a, ?c) :- _hop(?a, ?b), reaches(?b, ?c); _hop(?a, ?b) :- edge(?a, ?b), weight(?b, ?w), ?w < 4;`}
	want := `
deps.reaches("c", "d") matched nothing
  in deps.reaches(?a, ?b) :- deps._hop(?a, ?b), asked deps.reaches("c", "d"):
    deps._hop(?a, ?b) matched nothing (called as deps._hop("c", "d"))
      in deps._hop(?a, ?b) :- edge(?a, ?b), weight(?b, ?w), ?w < 4, asked deps._hop("c", "d"):
        ?w < 4 held for none (called as 4 < 4)
          after ?w = 4
  in deps.reaches(?a, ?c) :- deps._hop(?a, ?b), deps.reaches(?b, ?c), asked deps.reaches("c", "d"):
    deps._hop(?a, ?b) matched nothing (called as deps._hop("c", ?b))
      in deps._hop(?a, ?b) :- edge(?a, ?b), weight(?b, ?w), ?w < 4, asked deps._hop("c", ?b):
        ?w < 4 held for none (called as 4 < 4)
          after ?b = "d", ?w = 4`
	for _, ev := range whyEvaluators {
		a := asked(t, ev, `deps.reaches("c", "d")`, baseFor(withModules(t, mods...)))
		if got := a.String(); got != strings.TrimPrefix(want, "\n") {
			t.Errorf("%T:\n%s\nwant\n%s", ev, got, strings.TrimPrefix(want, "\n"))
		}
	}
	v := withModules(t, mods...)
	linked, err := Link(mustParse(t, `deps.reaches("c", "d")`), v)
	if err != nil {
		t.Fatal(err)
	}
	private := ""
	for _, r := range linked.Rules {
		if strings.Contains(r.Head.Relation, privateSep) {
			private = r.Head.Relation
		}
	}
	q := Query{Goal: Body{Literals: []Literal{Pos(Rel(private, Str("c"), V("b")))}}}
	if _, err := (SemiNaive{}).Eval(bg, q, baseFor(v)); private == "" || err == nil || !strings.Contains(err.Error(), "unknown") {
		t.Errorf("control: a goal called the private member %q: %v", private, err)
	}
	if _, err := (SemiNaive{}).Eval(bg, q, baseFor(v), func(o *evalOptions) { o.private = true }); err != nil {
		t.Errorf("control: a probe can't call the private member %q: %v", private, err)
	}
}

// A variable an equality binds goes into the call, as one an atom binds does (#595). The control
// binds ?n with an atom first, the form that already worked, and gives the same answer. A host that
// binds ?n to another value still sees the equality refuse it.
func TestWhyNotCallsWithWhatAnEqualityBinds(t *testing.T) {
	v := withModules(t, "house", `probe(?n) :- node(?n), edge(?n, "zz");`)
	own := `probe(?n) :- node(?n), edge(?n, "zz"); `
	want := `
probe(?n) matched nothing (called as probe("a"))
  after ?n = "a"
  in probe(?n) :- node(?n), edge(?n, "zz"), asked probe("a"):
    edge(?n, "zz") matched nothing (called as edge("a", "zz"))`
	module := strings.ReplaceAll(want, "probe(", "house.probe(")
	cases := []struct {
		name, query, want string
		bind              []ns.Value
	}{
		{"a leading equality", own + `?n = "a", probe(?n) => ?n`, want, nil},
		{"the constant on the left, and no answer columns", own + `"a" = ?n, probe(?n)`, want, nil},
		{"a module's relation", `?n = "a", house.probe(?n) => ?n`, module, nil},
		{"an equality to an expression", `probe(?n) :- weight(?x, ?n), ?n > 50; weight("a", ?w), ?n = ?w + 1, probe(?n) => ?n`, `
probe(?n) matched nothing (called as probe(2))
  after ?n = 2, ?w = 1
  in probe(?n) :- weight(?x, ?n), ?n > 50, asked probe(2):
    ?n > 50 held for none (called as 2 > 50)
      after ?x = "b"`, nil},
		{"the host binds ?n too", own + `?n = "a", probe(?n) => ?n`, want, []ns.Value{ns.S("a"), ns.S("b")}},
		{"control: the host binds ?n to another value", own + `?n = "a", probe(?n) => ?n`, `
?n = "a" held for none (called as "b" = "a")`, []ns.Value{ns.S("b")}},
		{"control: an atom binds ?n first", own + `node(?n), ?n = "a", probe(?n) => ?n`, want, nil},
		{"a module's relation after an atom and a filter (#596)", `node(?n), str.prefix(?n, "a"), house.probe(?n) => ?n`, module, nil},
	}
	for _, c := range cases {
		var opts []Option
		if c.bind != nil {
			opts = append(opts, Bind(map[Var][]ns.Value{"n": c.bind}))
		}
		for _, ev := range whyEvaluators {
			a := asked(t, ev, c.query, baseFor(v), opts...)
			if got := a.String(); got != strings.TrimPrefix(c.want, "\n") {
				t.Errorf("%s, %T:\n%s\nwant\n%s", c.name, ev, got, strings.TrimPrefix(c.want, "\n"))
			}
		}
	}
}

func TestWhyNotLimitsSetsItsDepthAndBindings(t *testing.T) {
	q := `reach(?x, ?y) :- edge(?x, ?y); reach(?x, ?y) :- edge(?x, ?z), reach(?z, ?y); reach("a", "x")`
	shallow := asked(t, SemiNaive{}, q, baseFor(std(graph())), WhyNotLimits(1, 0))
	if sl := shallow.Goal.Stopped.Rules[1].Stopped; !sl.Deeper || len(sl.Rules) != 0 {
		t.Errorf("depth 1: %s", shallow)
	}
	deep := asked(t, SemiNaive{}, q, baseFor(std(graph())))
	if sl := deep.Goal.Stopped.Rules[1].Stopped; sl.Deeper || len(sl.Rules) != 2 {
		t.Errorf("control, depth 3: %s", deep)
	}
	few := asked(t, SemiNaive{}, `edge(?a, ?b), ?b = "q" => ?a`, baseFor(std(graph())), WhyNotLimits(0, 2))
	if sl := few.Goal.Stopped; len(sl.Reached) != 2 || !sl.More {
		t.Errorf("bindings 2: %s", few)
	}
	all := asked(t, SemiNaive{}, `edge(?a, ?b), ?b = "q" => ?a`, baseFor(std(graph())))
	if sl := all.Goal.Stopped; len(sl.Reached) != 3 || sl.More {
		t.Errorf("control, bindings 5: %s", all)
	}
}

func TestWhyTextKeepsAQuotedTilde(t *testing.T) {
	if got, want := whyText(`deps._hop~12(?a, "b~3\"~4"), x~`), `deps._hop(?a, "b~3\"~4"), x~`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// Report.Empty names a module's private member as the module writes it, not by its linked name.
// control: the trail does reach the private member's rule.
func TestExplainNamesAPrivateMemberAsWritten(t *testing.T) {
	v := withModules(t, "deps", `reaches(?a, ?b) :- _hop(?a, ?b); _hop(?a, ?b) :- edge(?a, ?b), weight(?b, ?w), ?w < 0;`)
	r := explained(t, SemiNaive{WrittenOrder: true}, `deps.reaches("c", "d")`, baseFor(v), Witnesses())
	text := r.Empty.String()
	if strings.Contains(text, privateSep) || !strings.Contains(text, "deps._hop") {
		t.Errorf("%s", text)
	}
}
