#!/usr/bin/env bash
# Checks the formal model. CI does not run this; `make model` does.
# Needs Node for npx, and Java 21 for `quint verify`.
set -euo pipefail
cd "$(dirname "$0")"

quint() {
  npx --yes @informalsystems/quint@0.35.1 "$@"
}

for module in *.qnt tests/*.qnt; do
  quint typecheck "$module"
done
for module in tests/*_test.qnt; do
  quint test "$module"
done

# Every trace of three steps. The other modules need many minutes.
for module in policy safety machine recovery update landing claims; do
  quint verify --main="${module}Main" --invariant=allInvariants --max-steps=3 "$module.qnt"
done

# Liveness: all states of small bounds. TLC needs a few minutes for `policy`.
live() {
  local main=$1 step=$2 property
  shift 2
  for property in "$@"; do
    quint verify --backend tlc --main="${main}_live" --init=liveInit --step="$step" --temporal="$property" "${main}_live.qnt"
  done
}
cd tests
live policy liveStep labelsBackResume validPairActivates
live safety liveStep closedWorkReachesGitHub
live retry liveStep noDeadEnd baseRepairResumes publishingDoesNotStall
live claims claimStep readyTicketClaimed silentTasksMarked
live claims writeStep handoverResolves
live choosing liveStep freeTicketTaken unblockedTicketTaken passCompletes
live machine liveStep noStarvation fileRebuilt
live landing liveStep queueNeverStuck personMergeCompletes uncertainMergeResolves
live update liveStep transactionEnds releaseArrives
live recovery liveStep blockedStartsRecovery goneCauseResumes
