package memory

import (
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// pilotSettings is one run of TestPilot, read from the environment so `make exercise-memory` can set
// it. It lives outside the eval_llm build tag so CI tests how it reads the environment.
type pilotSettings struct {
	model, judge      string
	perType           int
	concurrency       int
	path              string
	arms              []string
	priceIn, priceOut float64
	// priceCached is the rate for cached prompt tokens, or nil to bill them at priceIn.
	priceCached *float64
	// ingest is IngestFacts or IngestTurns, for Config.Ingest.
	ingest string
	// extractModel reads the sessions into facts, model by default. When it differs under IngestFacts,
	// it has prices of its own, in the same shape as model's.
	extractModel          string
	extractIn, extractOut float64
	extractCached         *float64
}

// pilotArms are the arms TestPilot can run: LongMemEval's long-context arm (1), jaala's one-shot arm
// (3), and chakra's MemoryArm over a jaala Memory (4).
var pilotArms = []string{"long", "oneshot", "agent"}

// pilotFiles are the dataset's files by size, under a chakra checkout's dataDir.
var pilotFiles = map[string]string{"oracle": "longmemeval_oracle.json", "s": "longmemeval_s_cleaned.json"}

const dataDir = "benchmarks/LongMemEval/data"

// pilotFromEnv reads a run's settings. A run without prices is refused, since it would spend money
// and report no cost per correct answer.
func pilotFromEnv(getenv func(string) string) (pilotSettings, error) {
	or := func(name, fallback string) string {
		if v := getenv(name); v != "" {
			return v
		}
		return fallback
	}
	s := pilotSettings{model: or("JAALA_PILOT_MODEL", "gpt-5.5"), judge: or("JAALA_PILOT_JUDGE", "gpt-4o-2024-08-06")}
	var errs []error
	positive := func(name, fallback string) int {
		n, err := strconv.Atoi(or(name, fallback))
		if err != nil || n < 1 {
			errs = append(errs, fmt.Errorf("%s=%q is not a positive count", name, getenv(name)))
		}
		return n
	}
	s.perType = positive("JAALA_PILOT_PER_TYPE", "2")
	s.concurrency = positive("JAALA_PILOT_CONCURRENCY", "4")

	size := or("JAALA_PILOT_SIZE", "oracle")
	file, ok := pilotFiles[size]
	switch {
	case !ok:
		errs = append(errs, fmt.Errorf("JAALA_PILOT_SIZE=%q is not oracle or s", size))
	case getenv("LONGMEMEVAL_DATA_PATH") != "":
		s.path = getenv("LONGMEMEVAL_DATA_PATH")
	case getenv("CHAKRA_DIR") != "":
		s.path = filepath.Join(getenv("CHAKRA_DIR"), dataDir, file)
	default:
		errs = append(errs, errors.New("neither LONGMEMEVAL_DATA_PATH nor CHAKRA_DIR is set, so the dataset can't be found"))
	}

	for _, a := range strings.Split(or("JAALA_PILOT_ARMS", strings.Join(pilotArms, ",")), ",") {
		a = strings.TrimSpace(a)
		known := false
		for _, k := range pilotArms {
			known = known || a == k
		}
		if !known {
			errs = append(errs, fmt.Errorf("JAALA_PILOT_ARMS names %q, not one of %s", a, strings.Join(pilotArms, ", ")))
			continue
		}
		s.arms = append(s.arms, a)
	}

	prices := func(prefix, model string) (in, out float64, cached *float64) {
		in, _ = strconv.ParseFloat(getenv(prefix+"_IN"), 64)
		out, _ = strconv.ParseFloat(getenv(prefix+"_OUT"), 64)
		if in <= 0 || out <= 0 {
			errs = append(errs, fmt.Errorf("%s_IN and %s_OUT must give %s's dollars per million tokens in and out", prefix, prefix, model))
		}
		if v := getenv(prefix + "_CACHED"); v != "" {
			c, err := strconv.ParseFloat(v, 64)
			if err != nil || c < 0 {
				errs = append(errs, fmt.Errorf("%s_CACHED=%q is not a price", prefix, v))
			}
			cached = &c
		}
		return in, out, cached
	}
	s.priceIn, s.priceOut, s.priceCached = prices("JAALA_PILOT_PRICE", s.model)
	s.ingest = or("JAALA_PILOT_INGEST", IngestFacts)
	if s.ingest != IngestFacts && s.ingest != IngestTurns {
		errs = append(errs, fmt.Errorf("JAALA_PILOT_INGEST=%q is not %s or %s", s.ingest, IngestFacts, IngestTurns))
	}
	s.extractModel = or("JAALA_PILOT_EXTRACT_MODEL", s.model)
	if s.extractModel != s.model && s.ingest == IngestFacts {
		s.extractIn, s.extractOut, s.extractCached = prices("JAALA_PILOT_EXTRACT_PRICE", s.extractModel)
	}
	return s, errors.Join(errs...)
}

func envOf(vars map[string]string) func(string) string {
	return func(name string) string { return vars[name] }
}

var priced = map[string]string{"JAALA_PILOT_PRICE_IN": "5", "JAALA_PILOT_PRICE_OUT": "30", "CHAKRA_DIR": "/c"}

func with(extra map[string]string) func(string) string {
	vars := map[string]string{}
	for k, v := range priced {
		vars[k] = v
	}
	for k, v := range extra {
		vars[k] = v
	}
	return envOf(vars)
}

func TestThePilotDefaultsToOracleTwoPerTypeEveryArm(t *testing.T) {
	s, err := pilotFromEnv(with(nil))
	if err != nil {
		t.Fatal(err)
	}
	want := pilotSettings{model: "gpt-5.5", judge: "gpt-4o-2024-08-06", perType: 2, concurrency: 4,
		path: "/c/benchmarks/LongMemEval/data/longmemeval_oracle.json", arms: pilotArms, priceIn: 5, priceOut: 30, ingest: IngestFacts, extractModel: "gpt-5.5"}
	if fmt.Sprint(s) != fmt.Sprint(want) {
		t.Errorf("settings\n%+v\nwant\n%+v", s, want)
	}
}

func TestThePilotsSizePicksTheFileAndADataPathWins(t *testing.T) {
	s, err := pilotFromEnv(with(map[string]string{"JAALA_PILOT_SIZE": "s"}))
	if err != nil {
		t.Fatal(err)
	}
	if s.path != "/c/benchmarks/LongMemEval/data/longmemeval_s_cleaned.json" {
		t.Errorf("size s reads %s", s.path)
	}
	s, err = pilotFromEnv(with(map[string]string{"JAALA_PILOT_SIZE": "s", "LONGMEMEVAL_DATA_PATH": "/d/mine.json"}))
	if err != nil {
		t.Fatal(err)
	}
	if s.path != "/d/mine.json" {
		t.Errorf("with LONGMEMEVAL_DATA_PATH set it reads %s", s.path)
	}
}

func TestThePilotRunsTheArmsNamed(t *testing.T) {
	s, err := pilotFromEnv(with(map[string]string{"JAALA_PILOT_ARMS": "agent, long"}))
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(s.arms) != "[agent long]" {
		t.Errorf("arms %v, want [agent long]", s.arms)
	}
}

func TestThePilotRefusesWhatItCantRun(t *testing.T) {
	for name, c := range map[string]struct {
		env  func(string) string
		want string
	}{
		"unpriced":       {envOf(map[string]string{"CHAKRA_DIR": "/c", "JAALA_PILOT_PRICE_IN": "5"}), "JAALA_PILOT_PRICE_OUT"},
		"no dataset":     {envOf(map[string]string{"JAALA_PILOT_PRICE_IN": "5", "JAALA_PILOT_PRICE_OUT": "30"}), "CHAKRA_DIR"},
		"unknown size":   {with(map[string]string{"JAALA_PILOT_SIZE": "m"}), `"m" is not oracle or s`},
		"unknown arm":    {with(map[string]string{"JAALA_PILOT_ARMS": "long,rag"}), `"rag"`},
		"no cases":       {with(map[string]string{"JAALA_PILOT_PER_TYPE": "0"}), "JAALA_PILOT_PER_TYPE"},
		"no concurrency": {with(map[string]string{"JAALA_PILOT_CONCURRENCY": "x"}), "JAALA_PILOT_CONCURRENCY"},
		"bad cached":     {with(map[string]string{"JAALA_PILOT_PRICE_CACHED": "cheap"}), "JAALA_PILOT_PRICE_CACHED"},
		"unknown ingest": {with(map[string]string{"JAALA_PILOT_INGEST": "all"}), `JAALA_PILOT_INGEST="all"`},
		"unpriced extractor": {with(map[string]string{"JAALA_PILOT_EXTRACT_MODEL": "small", "JAALA_PILOT_EXTRACT_PRICE_IN": "1"}),
			"JAALA_PILOT_EXTRACT_PRICE_OUT must give small's"},
	} {
		_, err := pilotFromEnv(c.env)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want one naming %s", name, err, c.want)
		}
	}
}

func TestThePilotTakesACachedRateOnlyWhenGiven(t *testing.T) {
	s, err := pilotFromEnv(with(map[string]string{"JAALA_PILOT_PRICE_CACHED": "0.5"}))
	if err != nil {
		t.Fatal(err)
	}
	if s.priceCached == nil || *s.priceCached != 0.5 {
		t.Errorf("cached rate %v, want 0.5", s.priceCached)
	}
	// control: without it, cached tokens bill at the input rate
	if s, _ := pilotFromEnv(with(nil)); s.priceCached != nil {
		t.Errorf("cached rate %v with none given, want nil", *s.priceCached)
	}
}

func TestThePilotPricesAnExtractionModelOfItsOwn(t *testing.T) {
	s, err := pilotFromEnv(with(map[string]string{"JAALA_PILOT_EXTRACT_MODEL": "small",
		"JAALA_PILOT_EXTRACT_PRICE_IN": "0.5", "JAALA_PILOT_EXTRACT_PRICE_OUT": "2", "JAALA_PILOT_EXTRACT_PRICE_CACHED": "0.05"}))
	if err != nil {
		t.Fatal(err)
	}
	if s.extractModel != "small" || s.extractIn != 0.5 || s.extractOut != 2 || s.extractCached == nil || *s.extractCached != 0.05 {
		t.Errorf("extraction %s at %v/%v/%v", s.extractModel, s.extractIn, s.extractOut, s.extractCached)
	}
	if s.priceIn != 5 || s.priceOut != 30 {
		t.Errorf("the answering model's prices moved to %v/%v", s.priceIn, s.priceOut)
	}
	// control: naming the answering model again needs no second prices
	if s, err := pilotFromEnv(with(map[string]string{"JAALA_PILOT_EXTRACT_MODEL": "gpt-5.5"})); err != nil || s.extractModel != "gpt-5.5" {
		t.Errorf("the same model again: %s, %v", s.extractModel, err)
	}
}

// Turns ingestion asks no extraction model, so naming one needs no prices for it. control: the same
// setting under facts ingestion is refused without them.
func TestThePilotIngestsTurnsWithoutExtractionPrices(t *testing.T) {
	env := map[string]string{"JAALA_PILOT_INGEST": "turns", "JAALA_PILOT_EXTRACT_MODEL": "small"}
	s, err := pilotFromEnv(with(env))
	if err != nil || s.ingest != IngestTurns {
		t.Errorf("turns ingest: %q, %v", s.ingest, err)
	}
	env["JAALA_PILOT_INGEST"] = "facts"
	if _, err := pilotFromEnv(with(env)); err == nil {
		t.Error("control: facts ingest with an unpriced extraction model was accepted")
	}
}
