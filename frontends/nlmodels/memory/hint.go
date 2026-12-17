package memory

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"unicode"

	"github.com/panyam/jaala/datalog"
)

// hintMax caps how many held values a hint lists for one constant.
const hintMax = 8

// hint is the Pack's Hint: for a fact or event call that matched nothing even alone, each string
// constant the memory doesn't hold at its place, with the held values that share a word with it, most
// shared words first. Extraction words a fact's attribute freely ("recent korean restaurants tried"),
// so a program that guesses the wording ("number of korean restaurants tried") matches nothing (#611).
// It reads the relation's values at that place once per constant, which a memory's size allows.
func (m *Memory) hint(ctx context.Context, why *datalog.EmptyReport) string {
	r := culprit(why)
	if r == nil {
		return ""
	}
	var lines []string
	for i, a := range r.Args {
		if a == nil || a.Num != nil || a.S == "" {
			continue
		}
		held, err := m.heldAt(ctx, r.Relation, len(r.Args), i)
		if err != nil {
			continue
		}
		if near, has := sharing(a.S, held); !has && len(near) > 0 {
			lines = append(lines, fmt.Sprintf(m.prompts.Hint, r.Relation, i+1, a.S, `"`+strings.Join(near, `", "`)+`"`))
		}
	}
	return strings.Join(lines, "\n")
}

// culprit is the deepest report under why on a fact or event atom that matched nothing even alone,
// nil when there is none.
func culprit(why *datalog.EmptyReport) *datalog.EmptyReport {
	if why == nil {
		return nil
	}
	for _, b := range why.Because {
		if c := culprit(b); c != nil {
			return c
		}
	}
	if (why.Relation == RelFact || why.Relation == RelEvent) && why.Alone != nil && !*why.Alone {
		return why
	}
	return nil
}

// heldAt is every distinct value rel holds at argument at, of arity args.
func (m *Memory) heldAt(ctx context.Context, rel string, args, at int) ([]string, error) {
	vars := make([]string, args)
	for i := range vars {
		vars[i] = fmt.Sprintf("?a%d", i)
	}
	q, err := datalog.Parse(fmt.Sprintf("%s(%s) => %s", rel, strings.Join(vars, ", "), vars[at]))
	if err != nil {
		return nil, err
	}
	tab, err := datalog.SemiNaive{}.EvalTable(ctx, q, m.base)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []string
	for _, row := range tab.Rows {
		if s := row[0].S; row[0].Num == nil && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out, nil
}

// sharing is up to hintMax of held that share a word of three letters or more with s, most shared
// first, then in held's order, and whether held has s itself.
func sharing(s string, held []string) ([]string, bool) {
	want := words(s)
	type scored struct {
		v string
		n int
	}
	var hits []scored
	for _, h := range held {
		if h == s {
			return nil, true
		}
		n := 0
		for w := range words(h) {
			if want[w] {
				n++
			}
		}
		if n > 0 {
			hits = append(hits, scored{h, n})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].n > hits[j].n })
	var out []string
	for i := 0; i < len(hits) && i < hintMax; i++ {
		out = append(out, hits[i].v)
	}
	return out, false
}

// words are s's lower-cased runs of letters and digits, three or more long.
func words(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if len(w) >= 3 {
			out[w] = true
		}
	}
	return out
}
