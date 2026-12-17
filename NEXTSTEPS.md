# Next steps

Where each line of work left off. Work items live in GitHub issues; this file points at them.
Maintained by /checkpoint: one thread per branch, pruned when the branch merges.

## At a glance

- No open branches or PRs here. `main` is v0.1.116 plus #608 (vulncheck action v0.6.2) and #609
  (Go 1.27.5 as each module's `toolchain`, x/net v0.64.0; closed #607). Tag a release to see
  vulncheck green on a tag; the weekly run sees it Monday.
- Mission #322 (`mission_agent_frontend`) is 58/59; only #547 (`waiting` on declaire#300's step 3)
  is open. Next is Declaire's: a `local-then-frontier` arm with a scope Scorer (declaire#300).
- Mission #437 (`mission_text_memory`) is 5/6. #415 is next: arm 4 (`MemoryArm`, `read_session`)
  and an S-size run (paid calls; `TestPilot` as #561's "Try it" says).
- #573 (a ladder of N tiers) is `waiting` for a third model that earns a rung.
- Selfcheck is due: last pass 2026-11-30 on go1.27.4, 10 PRs merged since. Run `make selfcheck`.
- This run: merged PR 609 for #607; no threads left.

## Across threads

- The agent-frontend order is frontier first (the user, 2026-11-09): beat Codex on gpt-5.5, then cut
  cost, then change model. Park small-model tuning until then.
