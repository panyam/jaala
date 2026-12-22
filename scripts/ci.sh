#!/usr/bin/env bash
# All of CI, in one place, so GitHub's runs and local runs run the same commands
# (panyam/ci-actions local-ci). Each job in .github/workflows/ci.yml sets up tools and runs one
# `make ci-<group>`, named after the job. `make ci` runs every group, one after another.
#
#   scripts/ci.sh test       the root: gofmt, vet, race tests, the corpus, wasm, standard library only
#   scripts/ci.sh nl         frontends/nl, standard library and jaala only
#   scripts/ci.sh nlmodels   frontends/nlmodels, standard library, jaala and chakra only
#   scripts/ci.sh cypher     frontends/cypher, standard library and jaala only
#   scripts/ci.sh bolt       stores/bolt against a Neo4j and a Memgraph of its own (Docker)
#   scripts/ci.sh mcp        frontends/mcp
#   scripts/ci.sh scan       staticcheck, gosec and gitleaks over every shipped module
#   scripts/ci.sh souffle    Naive against Soufflé 2.5 on the generated corpus
#   scripts/ci.sh all        every group
#
# Each step prints `ci: <step> start`, then `ci: <step> pass|FAIL, <details>`, with its output in
# $log_dir/<step>.log. A failed step doesn't stop the others; the script exits 1 at the end. The
# run ends with one `local-ci-summary:` line, also written to $GITHUB_STEP_SUMMARY on GitHub.
set -uo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
# A run from a git hook inherits GIT_DIR, which would point git in the scanners at the wrong repo.
# shellcheck disable=SC2046
unset $(git rev-parse --local-env-vars)

groups_all=(test nl nlmodels cypher bolt mcp scan souffle)
group=${1:-all}
case " all ${groups_all[*]} " in *" $group "*) ;; *) echo "usage: $0 [all|${groups_all[*]// /|}]" >&2; exit 2 ;; esac

log_dir=${LOCAL_CI_ARTIFACTS:-$(mktemp -d)}
mkdir -p "$log_dir"
failed=0 steps=0 failed_steps=()

# step <name> <command...>: runs it with its output in $log_dir/<name>.log, and prints one line.
step() {
  local name=$1 start=$SECONDS
  shift
  steps=$((steps + 1))
  echo "ci: $name start"
  if "$@" >"$log_dir/$name.log" 2>&1; then
    echo "ci: $name pass, $((SECONDS - start))s"
  else
    echo "ci: $name FAIL, $((SECONDS - start))s. Log: $log_dir/$name.log" >&2
    { grep -E '^(FAIL|--- FAIL|panic:)' "$log_dir/$name.log" || tail -20 "$log_dir/$name.log"; } | head -20 | sed 's/^/  /' >&2
    # On GitHub the log folder goes away with the runner, so the whole log goes in the job output.
    [ -z "${GITHUB_ACTIONS:-}" ] || cat "$log_dir/$name.log" >&2
    failed=1
    failed_steps+=("$name")
  fi
}

# inmod <dir> <command...>: runs the command inside a module.
inmod() { (cd "$1" && shift && "$@"); }

gofmt_check() (
  out=$(gofmt -l .)
  if [ -n "$out" ]; then echo "gofmt needed:"; echo "$out"; exit 1; fi
)

# --- test: the root module ------------------------------------------------------------------------

# The generated corpus skips under -race (#143): it evaluates one program at a time, and the
# detector made it nine times slower. Here it runs at its default 300 seeds, so its controls hold,
# and the step fails unless it ran rather than skipped.
corpus() {
  local log rc
  log=$(mktemp)
  go test -count=1 ./datalog -run '^TestGeneratedProgramsAgree$' -v | tee "$log"
  rc=$?
  grep -q '^--- PASS: TestGeneratedProgramsAgree ' "$log" || rc=1
  rm -f "$log"
  return $rc
}

# Only the standard library. A dependency here becomes every host's dependency.
stdlib_only() (
  extra=$(go list -deps ./... | grep '\.' | grep -v '^github.com/panyam/jaala' | grep -v '^vendor/' || true)
  if [ -n "$extra" ]; then echo "non-stdlib dependencies:"; echo "$extra"; exit 1; fi
)

group_test() {
  step check-workflows scripts/local-ci check-workflows
  step check-binaries scripts/local-ci check-binaries
  step gofmt gofmt_check
  step vet go vet ./...
  step test go test -race -count=1 ./...
  step corpus corpus
  # The engine runs in the browser for its first host, so it may import nothing that does not
  # build for WebAssembly: no os, net or cgo.
  step wasm-build env GOOS=js GOARCH=wasm go build ./...
  step stdlib-only stdlib_only
}

# --- the front-end modules ------------------------------------------------------------------------

jaala_only() (
  extra=$(go list -deps -f '{{if not .Standard}}{{.ImportPath}}{{end}}' ./... | grep -v '^github.com/panyam/jaala' || true)
  if [ -n "$extra" ]; then echo "dependencies outside jaala:"; echo "$extra"; exit 1; fi
)

# The plain-language front end stays standard library and jaala only, and builds for the browser
# as the engine does.
group_nl() {
  step nl-gofmt inmod frontends/nl gofmt_check
  step nl-vet inmod frontends/nl go vet ./...
  step nl-test inmod frontends/nl go test -race -count=1 ./...
  step nl-wasm-build inmod frontends/nl env GOOS=js GOARCH=wasm go build ./...
  step nl-jaala-only inmod frontends/nl jaala_only
}

jaala_chakra_only() (
  deps() { go list -deps -f '{{if not .Standard}}{{.ImportPath}}{{end}}' "$@" | grep -v '^github.com/panyam/jaala' | sort -u; }
  # chakra's presets package (#528), its LongMemEval harness (memory, #415) and its connection
  # router (route, #579) are chakra's too, though its root package imports none of them.
  # So are think and chakratest, which left chakra's root package in v0.6.0.
  extra=$(comm -23 <(deps ./...) <(deps github.com/panyam/chakra github.com/panyam/chakra/presets github.com/panyam/chakra/eval/longmemeval github.com/panyam/chakra/connection github.com/panyam/chakra/think github.com/panyam/chakra/chakratest))
  if [ -n "$extra" ]; then echo "dependencies outside jaala and chakra:"; echo "$extra"; exit 1; fi
)

# The local-model clients (#330) may use the network, and send through chakra's providers, but
# nothing else outside jaala.
group_nlmodels() {
  step nlmodels-gofmt inmod frontends/nlmodels gofmt_check
  step nlmodels-vet inmod frontends/nlmodels go vet ./...
  # memory/pilot_test.go is behind the eval_llm tag, so ./... skips it (#592). Vet compiles it and
  # calls no model.
  step nlmodels-vet-eval-llm inmod frontends/nlmodels go vet -tags eval_llm ./...
  step nlmodels-test inmod frontends/nlmodels go test -race -count=1 ./...
  step nlmodels-wasm-build inmod frontends/nlmodels env GOOS=js GOARCH=wasm go build ./...
  step nlmodels-jaala-chakra-only inmod frontends/nlmodels jaala_chakra_only
}

group_cypher() {
  step cypher-gofmt inmod frontends/cypher gofmt_check
  step cypher-vet inmod frontends/cypher go vet ./...
  step cypher-test inmod frontends/cypher go test -race -count=1 ./...
  step cypher-wasm-build inmod frontends/cypher env GOOS=js GOARCH=wasm go build ./...
  step cypher-jaala-only inmod frontends/cypher jaala_only
}

group_mcp() {
  step mcp-gofmt inmod frontends/mcp gofmt_check
  step mcp-vet inmod frontends/mcp go vet ./...
  step mcp-test inmod frontends/mcp go test -race -count=1 ./...
}

# --- bolt: stores/bolt against servers of its own -------------------------------------------------

jaala_driver_only() (
  extra=$(go list -deps -f '{{if not .Standard}}{{.ImportPath}}{{end}}' ./... | grep -v '^github.com/panyam/jaala' | grep -v '^github.com/neo4j/neo4j-go-driver/v5' || true)
  if [ -n "$extra" ]; then echo "dependencies outside jaala and the driver:"; echo "$extra"; exit 1; fi
)

# scripts/bolt-servers.sh with EXCLUSIVE=1 starts a Neo4j and a Memgraph in Docker on free ports,
# waits for each, and removes them after. The servers are the run's own, so the Cypher differential
# may clear them (#413). JAALA_BOLT_REQUIRE makes the tests fail rather than skip without them.
bolt_test() {
  (
    cd stores/bolt &&
      env -u JAALA_BOLT_NEO4J -u JAALA_BOLT_MEMGRAPH EXCLUSIVE=1 STORES=neo4j,memgraph \
        JAALA_BOLT_SEEDS=300 JAALA_BOLT_CYPHER_SEEDS=100 \
        ../../scripts/bolt-servers.sh go test -race -count=1 -timeout 20m ./...
  )
}

group_bolt() {
  step bolt-gofmt inmod stores/bolt gofmt_check
  step bolt-vet inmod stores/bolt go vet ./...
  step bolt-test bolt_test
  step bolt-wasm-build inmod stores/bolt env GOOS=js GOARCH=wasm go build ./...
  step bolt-jaala-driver-only inmod stores/bolt jaala_driver_only
}

# --- scan and souffle -----------------------------------------------------------------------------

# Each scanner's version is pinned in the Makefile and run through go run. govulncheck is
# time-sensitive rather than change-sensitive, so it runs on a clock instead (vulncheck.yml).
# gitleaks reads the whole history, so the GitHub job checks out with fetch-depth 0.
group_scan() {
  step staticcheck make lint
  step gosec make seccheck
  step gitleaks make secrets
}

# Soufflé is installed by scripts/setup-souffle.sh only, from its release, so it never becomes a Go
# dependency. The test is test code and runs the souffle binary.
group_souffle() {
  step souffle-install bash -c './scripts/setup-souffle.sh && souffle --version'
  step souffle-differential env JAALA_SOUFFLE=require JAALA_SOUFFLE_SEEDS=1000 go test -count=1 -timeout 30m ./datalog -run '^(TestSouffleAgreesWithNaive|TestSouffleCatchesAWrongTranslation|TestSouffleTranslation)$' -v
}

run_group() {
  case "$1" in
    test) group_test ;;
    nl) group_nl ;;
    nlmodels) group_nlmodels ;;
    cypher) group_cypher ;;
    bolt) group_bolt ;;
    mcp) group_mcp ;;
    scan) group_scan ;;
    souffle) group_souffle ;;
  esac
}

echo "ci: $group (logs in $log_dir)"
if [ "$group" = all ]; then
  for g in "${groups_all[@]}"; do run_group "$g"; done
else
  run_group "$group"
fi

# make ci leaves the tracked files as it found them.
dirty=$(git status --porcelain)
if [ -n "$dirty" ]; then
  echo "ci: the run left the tree dirty:" >&2
  echo "$dirty" | sed 's/^/  /' >&2
  failed=1
  failed_steps+=("clean-tree")
fi

go_pkgs=$(cat "$log_dir"/*.log 2>/dev/null | grep -cE '^ok[[:space:]]' || true)
line="local-ci-summary: $group: $steps steps, $go_pkgs Go test packages passed"
[ "$failed" = 0 ] || line="$line, FAILED: ${failed_steps[*]}"
echo "$line"
[ -z "${GITHUB_STEP_SUMMARY:-}" ] || echo "$line" >>"$GITHUB_STEP_SUMMARY"
exit "$failed"
