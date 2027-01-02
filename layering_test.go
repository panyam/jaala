package jaala_test

import (
	"go/build"
	"os"
	"slices"
	"strings"
	"testing"
)

// The packages layer one way, and the layering is what lets a host use part of jaala without the
// rest: a fact layer that may not import an engine (agni's C29) imports ns, and stdlib for the
// standard predicates, and never pulls in datalog.
//
//	ns       the contract                imports nothing in jaala
//	stdlib   the standard vocabulary     imports ns, never datalog
//	datalog  the engine                  imports ns only
//	frontends/nl        the plain-language front end (#321)   imports ns, datalog and internal/gbnf, in a module of its own
//	frontends/cypher    the Cypher front end (#352)            imports ns, datalog, internal/gbnf and nl (whose FrontEnd it is, #354), in a module of its own
//	frontends/nlmodels  the translator on chakra (#330, #487, #496)  import frontends/nl, in a module of their own; internal/modeltest runs tests' nl.Models on it
//	internal/gbnf  GBNF tables and a recognizer   imports nothing; the front ends render and sample their grammars with it (#324, #354)
//	internal/guide the guide's example     the front ends' shared test fixture (#352); only tests import it
//
// Test files are not checked: datalog's tests use stdlib for their fixtures.
func TestLayering(t *testing.T) {
	const mod = "github.com/panyam/jaala/"
	allowed := map[string][]string{
		"ns":                                    {},
		"stdlib":                                {"ns"},
		"datalog":                               {"ns"},
		"frontends/nl":                          {"ns", "datalog", "internal/gbnf"},
		"frontends/cypher":                      {"ns", "datalog", "internal/gbnf", "frontends/nl"},
		"frontends/nlmodels/translator":         {"ns", "datalog", "frontends/nl"},
		"frontends/nlmodels/internal/modeltest": {"ns", "frontends/nl", "frontends/nlmodels/translator"},
		"internal/gbnf":                         {},
	}
	for dir, may := range allowed {
		pkg, err := build.ImportDir(dir, 0)
		if err != nil {
			t.Fatalf("%s: %v", dir, err)
		}
		for _, imp := range pkg.Imports {
			if rest, ok := strings.CutPrefix(imp, mod); ok && !slices.Contains(may, rest) {
				t.Errorf("%s imports %s; it may import only %v from jaala", dir, rest, may)
			}
		}
		// Positive control: what a package is meant to import, it does, so this check can see imports.
		for _, want := range may {
			if !slices.Contains(pkg.Imports, mod+want) {
				t.Errorf("control: %s does not import %s, so this check is reading the wrong thing", dir, want)
			}
		}
	}
}

// The docsite's examples run without an agent framework, so the translator can move to a repo of its
// own (#620). The docsite is built only on a release, so the check is here, where every PR runs it.
func TestTheDocsiteNeedsNoAgentFramework(t *testing.T) {
	b, err := os.ReadFile("docsite/go.mod")
	if err != nil {
		t.Fatal(err)
	}
	mod := string(b)
	for _, dep := range []string{"github.com/panyam/chakra", "github.com/panyam/jaala/frontends/nlmodels"} {
		if strings.Contains(mod, dep) {
			t.Errorf("docsite/go.mod has %s", dep)
		}
	}
	if !strings.Contains(mod, "github.com/panyam/jaala/frontends/nl ") {
		t.Error("control: docsite/go.mod has no frontends/nl, so this check is reading the wrong thing")
	}
}
