# Developer setup and release. Every recipe calls a script in scripts/, so the shell stays out of
# make. The engine itself needs nothing but Go; Soufflé (#23) and llama.cpp (#330) are only for
# ./selfcheck.sh, and never a Go dependency.

.PHONY: setup souffle llama selfcheck selfcheck-status exercise-graph-server exercise-memory servers-up servers-down lint vulncheck seccheck secrets audit tag tag-push tag-next bump-root

# =============================================================================
# CI (panyam/ci-actions local-ci): each job in .github/workflows/ci.yml sets up tools and runs one
# make ci-<group>, so GitHub and a laptop run the same commands
# =============================================================================

CI_GROUPS := test nl nlmodels cypher bolt mcp scan souffle
.PHONY: ci $(addprefix ci-,$(CI_GROUPS)) hooks prepush

ci: ## Run every CI group, the same commands GitHub's ci workflow runs (bolt needs Docker)
	@./scripts/ci.sh all

$(addprefix ci-,$(CI_GROUPS)): ## Run one CI group (scripts/ci.sh)
	@./scripts/ci.sh $(@:ci-%=%)

hooks: ## Install local-ci's pre-push hook, which runs make prepush, or make ci when the repo's CI_MODE is local
	@scripts/local-ci install-hook

prepush: ## What the pre-push hook runs while CI runs on GitHub: gofmt over every module, and go vet at the root
	@./scripts/prepush.sh

setup: souffle llama

souffle: ## Install Soufflé 2.5, CI's version, for selfcheck's differential
	@./scripts/setup-souffle.sh

llama: ## Install llama-server and fetch its 1 MB test model, for selfcheck's grammar check
	@./scripts/setup-llama.sh

selfcheck: ## Run ./selfcheck.sh on a commit in its own worktree and note the result on it (make selfcheck REF=origin/main SEEDS=5000 FUZZ=30s CYPHER_FUZZ=2m STORES=neo4j,memgraph)
	@REF="$(REF)" SEEDS="$(SEEDS)" FUZZ="$(FUZZ)" CYPHER_FUZZ="$(CYPHER_FUZZ)" STORES="$(STORES)" NOPUSH="$(NOPUSH)" ./scripts/selfcheck-run.sh

servers-up: ## Start the graph-server pair every worktree shares (Neo4j on 17687, Memgraph on 17688), and print its URLs
	@./scripts/bolt-compose.sh up

servers-down: ## Remove the shared graph-server pair, and every namespace's graph with it
	@./scripts/bolt-compose.sh down

exercise-graph-server: ## The graph-server mission's exercise (#420) over the servers STORES names (make exercise-graph-server STORES=neo4j,memgraph)
	@STORES="$(STORES)" ./scripts/exercise-graph-server.sh

exercise-memory: ## The text-memory mission's exercise (#437), paid: LongMemEval through three arms (make exercise-memory PRICE_IN=.. PRICE_OUT=.. SIZE=oracle PER_TYPE=2 ARMS=long,oneshot,agent INGEST=facts)
	@SIZE="$(SIZE)" INGEST="$(INGEST)" PER_TYPE="$(PER_TYPE)" ARMS="$(ARMS)" PRICE_IN="$(PRICE_IN)" PRICE_OUT="$(PRICE_OUT)" PRICE_CACHED="$(PRICE_CACHED)" EXTRACT_MODEL="$(EXTRACT_MODEL)" EXTRACT_PRICE_IN="$(EXTRACT_PRICE_IN)" EXTRACT_PRICE_OUT="$(EXTRACT_PRICE_OUT)" EXTRACT_PRICE_CACHED="$(EXTRACT_PRICE_CACHED)" ./scripts/exercise-memory.sh

selfcheck-status: ## The last selfcheck pass on origin/main, any failure since, and whether a run is due (make selfcheck-status EVERY=5)
	@EVERY="$(EVERY)" ./scripts/selfcheck-status.sh

# =============================================================================
# Security and lint scanners (#459, after agni's): scripts/scan.sh says what each one covers
# =============================================================================

# Each runs through `go run` at the version pinned here, so CI and a developer's machine run the same
# one with nothing installed. Bump a version here, never to @latest. They cover every module jaala
# ships: the root and SUB_MODS_TO_TAG (below). The docsite is a site, not a module anyone imports.
STATICCHECK := honnef.co/go/tools/cmd/staticcheck@v0.8.2
GOVULNCHECK := golang.org/x/vuln/cmd/govulncheck@v1.8.0
GOSEC := github.com/securego/gosec/v2/cmd/gosec@v2.29.0
GITLEAKS := github.com/zricethezav/gitleaks/v8@v8.30.1
export STATICCHECK GOVULNCHECK GOSEC GITLEAKS

lint: ## staticcheck over each shipped module (CI's scan job)
	@MODULES="$(SUB_MODS_TO_TAG)" ./scripts/scan.sh lint

vulncheck: ## Known vulnerabilities reachable from each shipped module; weekly and on each tag, not per PR, since the advisory database moves on its own
	@MODULES="$(SUB_MODS_TO_TAG)" ./scripts/scan.sh vulncheck

seccheck: ## gosec at medium severity and above over each shipped module, under go.mod's Go (CI's scan job)
	@MODULES="$(SUB_MODS_TO_TAG)" ./scripts/scan.sh seccheck

secrets: ## gitleaks over the whole history, allowlisting exact values in .gitleaks.toml (CI's scan job)
	@./scripts/scan.sh secrets

audit: lint seccheck secrets vulncheck ## Every scanner, vulncheck included

# =============================================================================
# Release (after mcpkit's): contributing/releasing.md says when
# =============================================================================

# The sub-modules published with jaala, each tagged <dir>/vX at the same commit as jaala's vX. A
# release of some of them names them: make tag-push V=... SUB_MODS_TO_TAG=frontends/nl (none: jaala alone).
SUB_MODS_TO_TAG := frontends/nl frontends/nlmodels frontends/mcp frontends/cypher stores/bolt
export SUB_MODS_TO_TAG

tag: ## Tag jaala and its sub-modules at HEAD, the notes from NOTES (make tag V=v0.1.N NOTES=notes.txt)
	@V="$(V)" NOTES="$(NOTES)" ./scripts/tag-all.sh

tag-push: ## Tag, push and publish the release (make tag-push V=v0.1.N NOTES=notes.txt)
	@$(MAKE) tag V=$(V) NOTES=$(NOTES)
	@V="$(V)" ./scripts/tag-push.sh

# devci runs this after a green run on main, in a worktree detached at that commit. It tags
# the next patch version without a GitHub release; `dagbump publish` makes the release later.
# The flags are in dagbump's README, "Staged releases".
tag-next:
	go run github.com/panyam/devloop/cmd/dagbump@v0.9.14 release --next-patch --no-github-release --allow-lagging --branch $(LOCAL_CI_BRANCH)

bump-root: ## Point the sub-modules at the version about to be tagged, before make tag-push (make bump-root V=v0.1.N)
	@V="$(V)" ./scripts/bump-root.sh
