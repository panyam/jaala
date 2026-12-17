#!/usr/bin/env bash
# The exercise of mission_text_memory (#437): LongMemEval questions through the long-context arm,
# jaala's one-shot arm and an agent with jaala's memory tools, on one OpenAI model, graded by the
# benchmark's judge. It costs money. SIZE is oracle or s, PER_TYPE the questions of each of the six
# types, ARMS a list of long, oneshot and agent. PRICE_IN and PRICE_OUT are the model's dollars per
# million tokens, and the run refuses to start without them. PRICE_CACHED is the rate for cached
# prompt tokens; without it they bill at PRICE_IN. EXTRACT_MODEL reads the sessions into facts in
# place of the answering model, and then needs EXTRACT_PRICE_IN and EXTRACT_PRICE_OUT, with
# EXTRACT_PRICE_CACHED optional. INGEST=turns keeps each session's messages and calls no model to
# ingest, in place of the default INGEST=facts. CHAKRA_DIR defaults to the chakra
# checkout beside the folder holding this repo's clone, where the dataset sits under
# benchmarks/LongMemEval/data.
set -uo pipefail
cd "$(dirname "$0")/.."
clone=$(cd "$(git rev-parse --path-format=absolute --git-common-dir)/.." && pwd)
export JAALA_PILOT=1
export CHAKRA_DIR=${CHAKRA_DIR:-$(dirname "$(dirname "$clone")")/chakra}
export JAALA_PILOT_SIZE=${SIZE:-${JAALA_PILOT_SIZE:-oracle}}
export JAALA_PILOT_PER_TYPE=${PER_TYPE:-${JAALA_PILOT_PER_TYPE:-2}}
export JAALA_PILOT_ARMS=${ARMS:-${JAALA_PILOT_ARMS:-long,oneshot,agent}}
export JAALA_PILOT_PRICE_IN=${PRICE_IN:-${JAALA_PILOT_PRICE_IN:-}}
export JAALA_PILOT_PRICE_OUT=${PRICE_OUT:-${JAALA_PILOT_PRICE_OUT:-}}
export JAALA_PILOT_PRICE_CACHED=${PRICE_CACHED:-${JAALA_PILOT_PRICE_CACHED:-}}
export JAALA_PILOT_INGEST=${INGEST:-${JAALA_PILOT_INGEST:-}}
export JAALA_PILOT_EXTRACT_MODEL=${EXTRACT_MODEL:-${JAALA_PILOT_EXTRACT_MODEL:-}}
export JAALA_PILOT_EXTRACT_PRICE_IN=${EXTRACT_PRICE_IN:-${JAALA_PILOT_EXTRACT_PRICE_IN:-}}
export JAALA_PILOT_EXTRACT_PRICE_OUT=${EXTRACT_PRICE_OUT:-${JAALA_PILOT_EXTRACT_PRICE_OUT:-}}
export JAALA_PILOT_EXTRACT_PRICE_CACHED=${EXTRACT_PRICE_CACHED:-${JAALA_PILOT_EXTRACT_PRICE_CACHED:-}}
if [ -z "${OPENAI_API_KEY:-}" ]; then
	echo "exercise: could not run (OPENAI_API_KEY is not set)"
	exit 3
fi
cd frontends/nlmodels || exit
go test -tags eval_llm -count=1 -run '^TestPilot$' -v -timeout "${TIMEOUT:-6h}" ./memory | grep -vE '^(=== RUN|PASS$)'
exit "${PIPESTATUS[0]}"
