# Next steps

Where each line of work left off. Work items live in GitHub issues; this file points at them.
Maintained by /checkpoint: one thread per branch, pruned when the branch merges.

## At a glance

- No open branches or PRs here. `main` has #612 (memory as `turn` rows, `INGEST=turns`; closed
  #611) and #614 (chakra v0.9.7, mcpkit v0.8.32) on top of v0.1.118.
- Mission #322 (`mission_agent_frontend`) is 58/59; only #547 (`waiting` on declaire#300's step 3)
  is open. Next is Declaire's: a `local-then-frontier` arm with a scope Scorer (declaire#300).
- Mission #437 (`mission_text_memory`) is 7/8. #613 is next: an S run at 5 per type with
  `INGEST=turns` (about $20, paid, ask first), then on-demand extraction for knowledge updates.
- #573 (a ladder of N tiers) is `waiting` for a third model that earns a rung.
- Selfcheck: passed on d3ae452; 3 PRs merged since, due at 5 (`make selfcheck-status`).
- This run: merged #612 and #614; no threads left.

## Across threads

- The agent-frontend order is frontier first (the user, 2026-11-09): beat Codex on gpt-5.5, then cut
  cost, then change model. Park small-model tuning until then.
