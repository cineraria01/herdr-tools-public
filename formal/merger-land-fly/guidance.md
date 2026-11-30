# Target-Specific Modeling Guidance — hc-merger worker-landing "flight" (착지 중 바퀴)

## Required

### Goal

- Decide whether the new asynchronous worker-landing path in `cmd/hc-merger` (lane ht-merger-round-live, landed 2026-12-01) keeps the merger's core safety rules: a submission reaches the base branch at most once, the recorded verdict matches what is actually on the base branch, and no speculation built on a different tree is ever consumed. This run supports the decision to keep knob `merger_land_async` at its default 1 and to delete the old synchronous path on 2026-12-15.

### Scope

- In scope: ONE topic — the life cycle of a single landing delegated to a worker machine ("flight") and its interaction with merger rounds: `landGo` → `landPrep` → `landExec` → write `<journal dir>/landrun` → later rounds `flyLoad`/`flyTick` → `landStep` → `landFinish` → `judge` or `landLost`; `landBehind`/`flyRow` (speculation placed behind the in-flight candidate); `recover()` and landing-mark cleanup that are skipped while a flight is on; merger restart (every round is a fresh process; the resident parent may be restarted at any point).
- Shared state to model: journal `cur` (the batch being landed), the `landrun` file (`<lease commit> <machine> <launched at> <first unread at|0>`), the candidate branch, the remote landing lease ref `refs/hc-merger/land/<base>` (a commit whose parent is the candidate), the base branch ref (updated only by compare-and-swap push), the landing mark refs `refs/herdr/landing/<queue name>`, and speculation records keyed by "parent tree + group".
- Boundaries/exclusions: do NOT model the speculation scheduler (`specPick`, machine choice), culprit bisection, conflict-resolve lanes, the hc-fill queue, the contents of the verification script, or landings executed on the merger machine itself (`runLocal`, still awaited inside the round) except as the contrast path for knob 0. Treat git ref updates as atomic; treat `hc exec` to a worker as an operation that may fail or time out at any call.

### Priority Questions

1. When the merger restarts, or reading the worker's result fails for `landMiss`×`landPoll` (about 5 minutes) and the flight is declared lost, or the worker machine dies and comes back — can the same batch be pushed to the base branch twice, or can a second landing be launched while the first one can still push?
   Expected behavior: at most one push per batch. A restarted merger with matching `landrun` + journal resumes reading that one execution and never relaunches it; the lease ref and the base-branch compare-and-swap stop a late first execution from landing after a relaunch.
2. When a flight ends (done, failed, lost, timed out) — can a batch that IS on the base branch be judged failed and bounced back to its lane, or a batch that is NOT on the base branch be recorded as landed?
   Expected behavior: the verdict equals remote truth; a lost flight whose push actually succeeded is recognized as landed by the journal/tree-match path (`recover`), not bounced.
3. While a flight is on, later submissions get speculation built on top of the in-flight candidate (`landBehind`). When the flight fails, the base moves under it, the worker dies and the batch is re-landed, or the repository uses a landing script that adds commits on top of the candidate — can such a speculation be consumed as "verified" for a base whose tree differs from the tree it was verified on?
   Expected behavior: a speculation is reused only when the base tree after the flight is identical to the candidate tree it was built on (ID = parent tree + group); otherwise it is stale and discarded. Landing-script repositories build no speculation during the flight.
4. Can the merger stay in the in-flight state forever (a `landrun` that no round ever resolves) — for example `landrun` and journal disagree after a crash between "launch landing" and "write landrun", or between "judge" and "remove landrun"; the knob is flipped to 0 mid-flight; the lease commit's parent no longer equals the candidate?
   Expected behavior: every flight ends in `judge` or `landLost` within the bound (`landMiss`×`landPoll` unread, or setup+land timeout + 5 minutes); a `landrun` that does not match the journal or candidate is dropped and the round falls back to `recover()`. A flight already in progress is read to the end regardless of the knob.
5. In-flight rounds skip `recover()` and landing-mark cleanup. Can that skip leave a mark that makes `hc-lane land` wrongly reject or wrongly accept a re-submission of the lane being landed (contract: while a lane's submission is being landed, a NEW commit is refused with exit 2, the SAME commit is a no-op), or let a re-submitted commit be landed in place of the audited one?
   Expected behavior: the contract above holds for the whole flight, including across merger restarts; what lands is exactly the candidate recorded in the journal.

### Must-cover Interactions

- Merger round (fresh process each minute) ↔ worker landing execution: launch, one read per round, done / failed / unread / timed out.
- `landrun` file ↔ journal `cur` ↔ remote lease ref: every crash point between writing and removing each of them, then a restart.
- Base branch ref ↔ in-flight candidate: an unrelated push moves the base during the flight.
- New submission / replaced submission (same lane, new commit) arriving during the flight ↔ `landBehind` speculation and landing marks.
- Consider: worker machine dies mid-landing (before push, after push but before the result is written); the result file exists but cannot be read for several rounds, then becomes readable; knob `merger_land_async` changes between rounds; two consecutive flights (the round after a flight ends starts the next landing).

### Assumptions

- One merger per repository at a time (a resident lock); rounds do not overlap.
- Git ref updates on the remote are atomic; the base branch is only updated by compare-and-swap pushes.
- A worker can die at any moment; `hc exec` can fail at any call; wall-clock time only moves forward.
- Suggested bounds: 1 merger, 1 worker landing execution at a time, up to 2 submissions behind the flight, at most 1 merger restart, 1 worker death, and 1 unrelated base move per behavior.

## Optional

### Known Incidents and References

- 2026-11-30 18:02–19:00: one worker landing took 58 minutes while the round only waited for it; six later submissions got no speculation and two finished conflict-resolve results could not advance for 40+ minutes. This is why the wait moved out of the round.
- Audit atpbq7h (medium): in landing-script repositories the speculation built during the flight could never be used (the script adds commits on top of the candidate) and only held a worker's verification seat — fixed by building none; test `TestLandFlyLandScriptNoBehind`.
- Design text: `docs/hc-lane/merger.md` section 「착지 중 바퀴」 including the state × event table, and the header comment of `cmd/hc-merger/landfly.go`. Existing tests: `cmd/hc-merger/landawait_test.go` (`TestLandFly*`, order table `TestLandFlyOrderTable`).

### Suggested Starting Points

- `cmd/hc-merger/landfly.go`: `landGo`, `flySave`, `flyLoad`, `flyTick`, `landBehind`, `flyRow` — the flight state and in-flight rounds.
- `cmd/hc-merger/landon.go`: `landPrep`, `landExec`, `landStep`, `landFinish`, `landLost`, constants `landPoll`/`landMiss` — launching and reading a worker landing, the lease ref.
- `cmd/hc-merger/judge.go`: `recover`, `judge`, `jload` — journal recovery and the verdict.
- `cmd/hc-merger/round.go`: `round` — the order of steps inside one round. `cmd/hc-merger/landing.go`: `landMark` — landing marks.

### Additional Exploration

- After the priority questions: the round immediately after a flight ends (does it see a consistent journal before starting the next landing), and the knob-0 path producing the same verdicts as the flight path for the same event order.
