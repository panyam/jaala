package datalog

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"github.com/panyam/jaala/ns"
)

// WhyNot asks an Eval that answers no rows to fill a with why (#589). An author expected a row, and
// it isn't there. a names the first literal of the goal that no binding got past, the bindings the
// literals before it reached, and the call it made with them. When that literal reads a relation the
// query's own rules derive, a holds the same answer for each of those rules, asked with the call's
// values, three rules deep unless WhyNotLimits says otherwise. A `not` that refused the binding carries the witness of the tuple
// that refused it, and a graph.closure or graph.paths call carries how far its walk got.
//
// The literals are taken in the order they are written, except that one which can't run yet (a
// `not`, a comparison or a call whose inputs aren't bound) waits for the literals that bind what it
// needs. Every evaluator gives the same answer, since each step reruns a prefix of the body as a
// query of its own and asks only whether it has rows. That runs an Eval per literal, on a copy
// of the Base that counts no work and keeps no derived relation, each under the Eval's Budget, or
// probeBudget when it has none. An Eval that answers rows, fails, or reads Across versions runs
// no probes.
//
// a is reset when the Eval starts. Explain's Report.Empty reads the Eval's own counts, in the order
// it ran, and doesn't ask a rule for the call's values. WhyNot runs more Evals and follows the call
// into the rules behind it.
func WhyNot(a *Absence) Option {
	return func(o *evalOptions) { o.whyNot = a }
}

// An Absence is what WhyNot fills. Goal is nil when the Eval answered rows.
type Absence struct {
	Rows int         `json:"rows"`
	Goal *AbsentBody `json:"goal,omitempty"`
	// Error is why the answer stops short, such as a probe that ran out of budget. What was found
	// before it stays filled.
	Error string `json:"error,omitempty"`
}

// An AbsentBody is one body asked for the missing tuple: the goal's, or a rule's.
type AbsentBody struct {
	// Rule is the rule as written, "" for the goal. Call is what the rule was asked, its arguments
	// the values the caller had bound.
	Rule string `json:"rule,omitempty"`
	Call string `json:"call,omitempty"`
	// Mismatch says why the rule's head can't be the call, such as a constant that differs. Nothing
	// else is filled then.
	Mismatch string `json:"mismatch,omitempty"`
	// Unfollowed says why the rule wasn't asked, such as an aggregate in its head.
	Unfollowed string `json:"unfollowed,omitempty"`
	// Order is the body's literals in the order they were tried (see WhyNot).
	Order []string `json:"order,omitempty"`
	// Stopped is the first literal no binding got past. It is nil when every literal passed one,
	// which a rule asked for a tuple nobody derived shows only when a limit cut the answer.
	Stopped *AbsentLiteral `json:"stopped,omitempty"`
}

// An AbsentLiteral is the literal of a body that no binding got past.
type AbsentLiteral struct {
	// Literal is as written, and Position its place in the body, from 1.
	Literal  string `json:"literal"`
	Position int    `json:"position"`
	// Called is the literal with the first binding the literals before it reached written as values.
	Called string `json:"called,omitempty"`
	// Reached are the bindings the literals before it reached, at most five of them (see WhyNotLimits) in the
	// answer's order. More is set when there were more. Both are empty for the body's first literal.
	Reached []map[Var]ns.Value `json:"reached,omitempty"`
	More    bool               `json:"more,omitempty"`
	// Rules is each rule for the relation the literal reads, the query's own or a module's, asked for
	// Called. A module's private members show by the names its text gives them, such as
	// deps._step. Deeper is set when the depth limit stopped it.
	Rules  []*AbsentBody `json:"rules,omitempty"`
	Deeper bool          `json:"deeper,omitempty"`
	// Blocked is, for a `not`, the witness of the tuple that refused Called (see Witness).
	Blocked *Witness `json:"blocked,omitempty"`
	// Walk is, for a graph.closure or graph.paths call with one end bound, how far its walk got.
	Walk *AbsentWalk `json:"walk,omitempty"`
}

// An AbsentWalk is how far a graph.closure or graph.paths call walked from its bound end, within
// its bounds, with the other end free.
type AbsentWalk struct {
	From ns.Value `json:"from"`
	// Backward is set when the walk ran from the call's "to" end.
	Backward bool `json:"backward,omitempty"`
	// Reached is the number of nodes the walk reached, and Nodes the first of them, as many as Reached keeps.
	Reached int        `json:"reached"`
	Nodes   []ns.Value `json:"nodes,omitempty"`
}

// whyDepth and whyBindings are WhyNotLimits' defaults: how many rules deep WhyNot follows a call,
// and how many bindings and walk nodes each level keeps.
const (
	whyDepth    = 3
	whyBindings = 5
)

// WhyNotLimits sets how many rules deep a WhyNot follows a call, and how many bindings and walk
// nodes each level keeps (#593). A limit of zero or less keeps its default, 3 rules and 5
// bindings. A deeper limit runs more probes, each an Eval of its own, and more bindings make the
// answer longer without changing which literal it names.
func WhyNotLimits(depth, bindings int) Option {
	return func(o *evalOptions) { o.whyDepth, o.whyBindings = depth, bindings }
}

// errWhyStopped ends a WhyNot whose probe failed. The failure is on the Absence, and this error never
// leaves evaluateWhyNot.
var errWhyStopped = errors.New("why-not stopped")

// whyNot is one WhyNot's state: the query whose rules it asks, and how it runs a probe.
type whyNot struct {
	ctx      context.Context
	rules    []Rule
	b        *Base
	lookup   []Rule // the query's rules and the modules' it reaches, to follow a call into
	depth    int
	bindings int
	bind     map[Var][]ns.Value
	budget   int64
	rewrite  func(*Base, Query) Query
	fixpoint func(*Base, []Rule) error
	a        *Absence
	seen     map[string]bool
}

// evaluateWhyNot answers q as evaluate does, then fills o.whyNot when the answer has no rows.
func evaluateWhyNot(ctx context.Context, q Query, b *Base, opts []Option, o evalOptions, rewrite func(*Base, Query) Query, fixpoint func(*Base, []Rule) error) (*Table, error) {
	a := o.whyNot
	*a = Absence{}
	bind := maps.Clone(o.bind) // the Eval's lowering may rewrite the map it was given
	tab, err := evaluate(ctx, q, b, append(opts[:len(opts):len(opts)], func(o *evalOptions) { o.whyNot = nil }), rewrite, fixpoint)
	if err != nil {
		return tab, err
	}
	if a.Rows = tab.Len(); a.Rows > 0 {
		return tab, nil
	}
	if o.across != nil {
		a.Error = "query: WhyNot doesn't explain an Across Eval"
		return tab, nil
	}
	budget := o.budget
	if budget <= 0 || budget > probeBudget {
		budget = probeBudget
	}
	if o.at != nil {
		// The probes run on the version's own Base, as evaluate runs the Eval.
		b.refresh()
		vb, err := b.atVersion(*o.at)
		if err != nil {
			a.Error = err.Error()
			return tab, nil
		}
		b, ctx = vb, ns.WithVersion(ctx, *o.at)
	}
	linked, err := Link(q, b.reg)
	if err != nil {
		a.Error = err.Error()
		return tab, nil
	}
	w := &whyNot{ctx: ctx, rules: q.Rules, lookup: linked.Rules, b: b, depth: whyDepth, bindings: whyBindings, budget: budget, rewrite: rewrite, fixpoint: fixpoint, a: a, seen: map[string]bool{}}
	if o.whyDepth > 0 {
		w.depth = o.whyDepth
	}
	if o.whyBindings > 0 {
		w.bindings = o.whyBindings
	}
	consts := map[Var]ns.Value{}
	for v, vals := range bind {
		if len(vals) == 1 {
			consts[v] = vals[0]
		} else {
			if w.bind == nil {
				w.bind = map[Var][]ns.Value{}
			}
			w.bind[v] = vals
		}
	}
	a.Goal = &AbsentBody{}
	_ = w.body(a.Goal, q.Goal.Literals, substWhy(q.Goal, consts).Literals, 0)
	return tab, nil
}

// body asks which literal of a body no binding gets past. written are its literals as shown, and run
// the same literals with the call's values in place, which the probes run.
func (w *whyNot) body(ab *AbsentBody, written, run []Literal, depth int) error {
	placed := []Literal{}
	reached, more := []map[Var]ns.Value{{}}, false
	left := make([]int, len(run))
	for i := range left {
		left[i] = i
	}
	for len(left) > 0 {
		progressed := false
		for j, i := range left {
			try := append(placed[:len(placed):len(placed)], run[i])
			rows, over, err := w.probe(try)
			if err != nil {
				if w.stopped(err) {
					return errWhyStopped
				}
				continue // it can't run until a later literal binds what it needs
			}
			placed = try
			ab.Order = append(ab.Order, whyText(written[i].String()))
			left = append(left[:j:j], left[j+1:]...)
			if len(rows) == 0 {
				return w.stop(ab, written[i], run[i], i, reached, more, depth)
			}
			reached, more = rows, over
			progressed = true
			break
		}
		if !progressed {
			w.a.Error = fmt.Sprintf("query: WhyNot couldn't order %s", whyText(Body{Literals: written}.String()))
			return errWhyStopped
		}
	}
	return nil
}

// stop records lit, at written position i, as the literal no binding of reached got past, and asks
// the rules, walk or witness behind it.
func (w *whyNot) stop(ab *AbsentBody, written, lit Literal, i int, reached []map[Var]ns.Value, more bool, depth int) error {
	first := reached[0]
	call := substWhy(Body{Literals: []Literal{lit}}, first).Literals[0]
	sl := &AbsentLiteral{Literal: whyText(written.String()), Position: i + 1, Called: whyText(call.String())}
	if len(first) > 0 {
		sl.Reached, sl.More = reached, more
	}
	ab.Stopped = sl
	switch {
	case call.Neg != nil:
		return w.blocked(sl, *call.Neg)
	case call.Pos == nil:
		return nil
	}
	if walk := walkCalled(call.Pos.Relation); walk != nil {
		return w.walk(sl, *call.Pos)
	}
	var rules []Rule
	for _, r := range w.lookup {
		if r.Head.Relation == call.Pos.Relation && len(r.Head.Args) == len(call.Pos.Args) {
			rules = append(rules, r)
		}
	}
	if len(rules) == 0 {
		return nil
	}
	key := sl.Called
	if depth >= w.depth || w.seen[key] {
		sl.Deeper = true
		return nil
	}
	w.seen[key] = true
	defer delete(w.seen, key)
	for _, r := range rules {
		rb := &AbsentBody{Rule: whyText(r.String()), Call: whyText(call.Pos.String())}
		sl.Rules = append(sl.Rules, rb)
		run, why := unifyWhy(r, *call.Pos)
		switch {
		case why != "":
			rb.Mismatch = why
			continue
		case r.Head.hasAggregate():
			rb.Unfollowed = "an aggregate in its head merges many bindings"
			continue
		}
		written := r.Body.Literals
		for len(written) < len(run.Literals) {
			written = append(written[:len(written):len(written)], run.Literals[len(written)])
		}
		if err := w.body(rb, written, run.Literals, depth+1); err != nil {
			return err
		}
	}
	return nil
}

// blocked fills the witness of the tuple neg names, which refused the call.
func (w *whyNot) blocked(sl *AbsentLiteral, neg Atom) error {
	goal, vars := freeAnonymous(neg)
	q := Query{Rules: w.rules, Goal: Body{Literals: []Literal{{Pos: &goal}}}, Limit: 1}
	for _, v := range vars {
		q.Select = append(q.Select, Term{Var: v})
		q.OrderBy = append(q.OrderBy, Order{Term: Term{Var: v}})
	}
	tab, err := w.eval(q, Witnesses())
	if err != nil {
		if w.stopped(err) {
			return errWhyStopped
		}
		return nil
	}
	if tab.Len() > 0 {
		if row := tab.Row(0); len(row.Witness) > 0 {
			sl.Blocked = row.Witness[0]
		}
	}
	return nil
}

// walk fills how far a graph.closure or graph.paths call got from its bound end: the call again with
// its other end and its last argument, the hops or path, free.
func (w *whyNot) walk(sl *AbsentLiteral, call Atom) error {
	if len(call.Args) < 3 {
		return nil
	}
	from, to := 1, 2
	if call.Args[from].Const == nil {
		from, to = 2, 1
	}
	if call.Args[from].Const == nil {
		return nil
	}
	free := call
	free.Args = append([]Term(nil), call.Args...)
	free.Args[to] = Term{Var: "whynot_node"}
	free.Args[len(free.Args)-1] = Term{Var: "whynot_out"}
	node := Term{Var: "whynot_node"}
	var total int
	q := Query{Rules: w.rules, Goal: Body{Literals: []Literal{{Pos: &free}}}, Select: []Term{node}, OrderBy: []Order{{Term: node}}, Limit: w.bindings}
	tab, err := w.eval(q, Total(&total))
	if err != nil {
		if w.stopped(err) {
			return errWhyStopped
		}
		return nil
	}
	sl.Walk = &AbsentWalk{From: *call.Args[from].Const, Backward: from == 2, Reached: total}
	for i := 0; i < tab.Len(); i++ {
		sl.Walk.Nodes = append(sl.Walk.Nodes, tab.Row(i).Bind["whynot_node"])
	}
	return nil
}

// probe runs lits as a goal of their own, and returns its first w.bindings bindings in the answer's
// order and whether it had more. Each binding carries the variables an equality binds too. A goal's
// default columns leave them out, and the call after `?n = "a"` would then be asked unbound (#595).
func (w *whyNot) probe(lits []Literal) ([]map[Var]ns.Value, bool, error) {
	q := Query{Rules: w.rules, Goal: Body{Literals: lits}}
	q.Select = defaultSelect(q.Goal)
	for _, v := range equalityVars(lits) {
		if !slices.ContainsFunc(q.Select, func(t Term) bool { return t.Var == v }) {
			q.Select = append(q.Select, Term{Var: v})
		}
	}
	cols := q.Columns()
	for _, c := range cols {
		q.OrderBy = append(q.OrderBy, Order{Term: Term{Var: c}})
	}
	q.Limit = w.bindings + 1
	var opts []Option
	if bind := w.bindFor(cols); bind != nil {
		opts = append(opts, Bind(bind))
	}
	tab, err := w.eval(q, opts...)
	if err != nil {
		return nil, false, err
	}
	var rows []map[Var]ns.Value
	for i := 0; i < tab.Len() && i < w.bindings; i++ {
		rows = append(rows, tab.Row(i).Bind)
	}
	return rows, tab.Len() > w.bindings, nil
}

// equalityVars are the variables lits set with an equality to a constant or an expression, either
// way round, first-seen. `?a = ?b` sets neither, since the engine refuses it as unbound.
func equalityVars(lits []Literal) []Var {
	var out []Var
	for _, l := range lits {
		c := l.Compare
		if c == nil || c.Op != "=" {
			continue
		}
		for _, s := range [][2]Term{{c.Left, c.Right}, {c.Right, c.Left}} {
			v, k := s[0], s[1]
			if v.Var != "" && v.Var != "_" && v.Expr == nil && (k.Const != nil || k.Expr != nil) && !slices.Contains(out, v.Var) {
				out = append(out, v.Var)
			}
		}
	}
	return out
}

// bindFor is the host's values of several values each for the variables among cols.
func (w *whyNot) bindFor(cols []Var) map[Var][]ns.Value {
	var out map[Var][]ns.Value
	for _, c := range cols {
		if vals, ok := w.bind[c]; ok {
			if out == nil {
				out = map[Var][]ns.Value{}
			}
			out[c] = vals
		}
	}
	return out
}

// eval runs q on a copy of the Base that counts no work and keeps no derived relation, as alone's
// probes run.
func (w *whyNot) eval(q Query, opts ...Option) (*Table, error) {
	probe := *w.b
	probe.derived, probe.work = nil, nil
	opts = append(opts, Budget(w.budget), func(o *evalOptions) { o.cold, o.private = true, true })
	return evaluate(w.ctx, q, &probe, opts, w.rewrite, w.fixpoint)
}

// stopped reports whether err ends the WhyNot, rather than saying a prefix can't run yet, and when it
// does records it.
func (w *whyNot) stopped(err error) bool {
	var be *BudgetExceeded
	if errors.As(err, &be) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		if w.a.Error == "" {
			w.a.Error = err.Error()
		}
		return true
	}
	return false
}

// unifyWhy is r's body asked for call: each head variable the call gives a value written as it, and
// a head expression compared with its value. why says why the head can't be the call.
func unifyWhy(r Rule, call Atom) (Body, string) {
	consts := map[Var]ns.Value{}
	var extra []Literal
	for i, c := range call.Args {
		if c.Const == nil {
			continue
		}
		h := r.Head.Args[i]
		switch {
		case h.Var != "" && h.Var != "_":
			if prev, ok := consts[h.Var]; ok && !sameWritten(prev, *c.Const) {
				return Body{}, fmt.Sprintf("its head repeats ?%s, which the call gives %s and %s", h.Var, Term{Const: &prev}, c)
			}
			consts[h.Var] = *c.Const
		case h.Const != nil:
			if !sameWritten(*h.Const, *c.Const) {
				return Body{}, fmt.Sprintf("its head has %s where the call has %s", h, c)
			}
		case h.Expr != nil:
			extra = append(extra, Literal{Compare: &Compare{Left: h, Op: "=", Right: c}})
		}
	}
	body := substWhy(r.Body, consts)
	body.Literals = append(body.Literals, extra...)
	return body, ""
}

// sameWritten is whether two values written in a program are the same: equal, or the same text, as a
// constant written for a number argument is read.
func sameWritten(a, b ns.Value) bool {
	return valueEq(a, b) || (!a.Absent && !b.Absent && a.S == b.S)
}

// substWhy writes consts' values in place of their variables in body, an optional's body included.
func substWhy(body Body, consts map[Var]ns.Value) Body {
	if len(consts) == 0 {
		return body
	}
	out := substBody(body, func(t Term) Term { return substConst(t, consts) })
	for i, l := range out.Literals {
		if l.Opt != nil {
			opt := substWhy(*l.Opt, consts)
			out.Literals[i].Opt = &opt
		}
	}
	return out
}

// freeAnonymous is a with each `_` a variable of its own, and those variables in order.
func freeAnonymous(a Atom) (Atom, []Var) {
	out := a
	out.Args = append([]Term(nil), a.Args...)
	var vars []Var
	for i, t := range out.Args {
		if t.Var == "_" {
			v := Var(fmt.Sprintf("whynot_%d", len(vars)+1))
			out.Args[i] = Term{Var: v}
			vars = append(vars, v)
		}
	}
	return out, vars
}

// hasAggregate is whether a head reduces an aggregate.
func (a Atom) hasAggregate() bool {
	for _, t := range a.Args {
		if t.Agg != nil {
			return true
		}
	}
	return false
}

// String writes the answer as text, one literal a line, each rule's under the literal that called
// it: what a person, or a model retrying the program, reads.
func (a *Absence) String() string {
	var sb strings.Builder
	switch {
	case a.Rows > 0:
		fmt.Fprintf(&sb, "the query answered %d rows\n", a.Rows)
	case a.Goal != nil:
		a.Goal.write(&sb, "")
	}
	if a.Error != "" {
		fmt.Fprintf(&sb, "stopped: %s\n", a.Error)
	}
	return strings.TrimSuffix(sb.String(), "\n")
}

func (ab *AbsentBody) write(sb *strings.Builder, indent string) {
	if ab.Rule != "" {
		fmt.Fprintf(sb, "%sin %s, asked %s", indent, ab.Rule, ab.Call)
		switch {
		case ab.Mismatch != "":
			fmt.Fprintf(sb, ": can't, %s\n", ab.Mismatch)
			return
		case ab.Unfollowed != "":
			fmt.Fprintf(sb, ": not followed, %s\n", ab.Unfollowed)
			return
		}
		sb.WriteString(":\n")
		indent += "  "
	}
	if ab.Stopped == nil {
		fmt.Fprintf(sb, "%severy literal passed a binding on\n", indent)
		return
	}
	ab.Stopped.write(sb, indent)
}

func (sl *AbsentLiteral) write(sb *strings.Builder, indent string) {
	missed := "matched nothing"
	switch {
	case strings.HasPrefix(sl.Literal, "not "):
		missed = "let nothing through"
	case !strings.Contains(sl.Literal, "("):
		missed = "held for none"
	}
	fmt.Fprintf(sb, "%s%s %s", indent, sl.Literal, missed)
	if sl.Called != sl.Literal {
		fmt.Fprintf(sb, " (called as %s)", sl.Called)
	}
	sb.WriteString("\n")
	if len(sl.Reached) > 0 {
		var bs []string
		for _, b := range sl.Reached {
			bs = append(bs, bindingText(b))
		}
		more := ""
		if sl.More {
			more = ", …"
		}
		fmt.Fprintf(sb, "%s  after %s%s\n", indent, strings.Join(bs, "; "), more)
	}
	if sl.Blocked != nil {
		fmt.Fprintf(sb, "%s  because %s holds\n", indent, witnessText(sl.Blocked))
	}
	if sl.Walk != nil {
		dir := "from"
		if sl.Walk.Backward {
			dir = "back from"
		}
		var ns []string
		for _, v := range sl.Walk.Nodes {
			ns = append(ns, Term{Const: &v}.String())
		}
		fmt.Fprintf(sb, "%s  the walk %s %s reached %d nodes", indent, dir, Term{Const: &sl.Walk.From}, sl.Walk.Reached)
		if len(ns) > 0 {
			fmt.Fprintf(sb, ": %s", strings.Join(ns, ", "))
			if sl.Walk.Reached > len(ns) {
				sb.WriteString(", …")
			}
		}
		sb.WriteString("\n")
	}
	for _, r := range sl.Rules {
		r.write(sb, indent+"  ")
	}
	if sl.Deeper {
		fmt.Fprintf(sb, "%s  (not followed further)\n", indent)
	}
}

// bindingText is a binding as ?x = "a", ?y = 2, its variables sorted.
func bindingText(b map[Var]ns.Value) string {
	keys := make([]string, 0, len(b))
	for k := range b {
		keys = append(keys, string(k))
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		v := b[Var(k)]
		parts[i] = fmt.Sprintf("?%s = %s", k, Term{Const: &v})
	}
	return strings.Join(parts, ", ")
}

// witnessText is a witness's tuple as the relation called with its values.
func witnessText(wt *Witness) string {
	args := make([]Term, len(wt.Values))
	for i := range wt.Values {
		args[i] = Term{Const: &wt.Values[i]}
	}
	return whyText(Atom{Relation: wt.Relation, Args: args}.String())
}

// whyText is text with each private member's linked name written as its module names it: deps._step
// for the linker's deps._step~3 (see displayName). Quoted constants are left as they are.
func whyText(s string) string {
	if !strings.Contains(s, privateSep) {
		return s
	}
	var sb strings.Builder
	quoted := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quoted && c == '\\' && i+1 < len(s):
			sb.WriteByte(c)
			i++
			c = s[i]
		case c == '"':
			quoted = !quoted
		case !quoted && strings.HasPrefix(s[i:], privateSep) && i+1 < len(s) && s[i+1] >= '0' && s[i+1] <= '9':
			for i+1 < len(s) && s[i+1] >= '0' && s[i+1] <= '9' {
				i++
			}
			continue
		}
		sb.WriteByte(c)
	}
	return sb.String()
}
