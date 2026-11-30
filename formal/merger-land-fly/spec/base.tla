------------------------------ MODULE base ------------------------------
(***************************************************************************)
(* hc-merger worker-landing "flight" (착지 중 바퀴) — base specification.   *)
(*                                                                         *)
(* Target: herdr-tools @ 100c0b5, cmd/hc-merger.                           *)
(* Category A (distributed): remote git refs updated atomically by        *)
(* compare-and-swap pushes, merger-local files (cur, landrun) that survive *)
(* a merger crash, a merger whose every round is a fresh process that can *)
(* die between any two steps, and worker landing executions reached only   *)
(* through `hc run` / `hc exec` (which can fail or time out).             *)
(*                                                                         *)
(* Scope (modeling brief §1, guidance "Scope"): ONE batch-of-one at a time *)
(* (single-submission batches; stacked / multi-member batches, culprit     *)
(* bisection, the speculation scheduler and the hc-fill queue are out of   *)
(* scope — brief §3.2).  The round is split into the steps that touch the  *)
(* modeled shared state, in the order of round.go:304-480.                 *)
(*                                                                         *)
(* Annotation convention: every block cites file:line in source/.          *)
(*   F = cmd/hc-merger/landfly.go     O = cmd/hc-merger/landon.go          *)
(*   J = cmd/hc-merger/judge.go       R = cmd/hc-merger/round.go           *)
(*   K = cmd/hc-merger/landing.go     W = cmd/hc-merger/landrun.go         *)
(*   P = cmd/hc-lane/landpush.go      S = cmd/hc-lane/submit.go            *)
(*   G = cmd/hc-lane/submitguard.go   X = cmd/hc-merger/meta.go            *)
(*   Y = cmd/hc-merger/result.go      Q = cmd/hc-merger/prescan.go         *)
(***************************************************************************)
EXTENDS Naturals, FiniteSets, TLC

CONSTANTS
    Subs,           \* submission SHAs; each one is one queue name refs/merge-queue/<n>
    Lanes,          \* lanes
    LaneOf,         \* [Subs -> Lanes]
    Order,          \* [Subs -> Nat] queue-name order (<UTC seconds>-<lane>)
    InitQueued,     \* submissions in the queue at start (at most one per lane)
    Machines,       \* worker machines a landing can be delegated to
    MaxLaunch,      \* claim commits / worker landing runs that can exist (ids 1..MaxLaunch)
    LandWait,       \* landWait() (O:283-288) in clock units
    MissWin,        \* landMiss x landPoll (O:503-507) in clock units — async path
    AwaitMiss,      \* landMiss polls (O:519) — sync path (knob 0)
    MaxTime,        \* clock bound
    \* --- variant switches (brief Scenario 2 / MC-2). Implementation = TRUE,TRUE,TRUE,TRUE since
    \*     ht-merger-fly-fence (landfly.go flyFind/flyClaim, landon.go landLost); 100c0b5 = TRUE,TRUE,FALSE,FALSE ---
    UseClaimLease,  \* worker push carries ":claim --force-with-lease=claim:cm" (O:452)
    UseQueueLease,  \* worker push carries ":q --force-with-lease=q:s" (X:124)
    FixRebuild,     \* MC-2 fix A: recover rebuilds the flight from a claim whose parent = candidate
    FixLostOrder    \* MC-2 fix B: remove landrun only after unclaim succeeded (E4)

NoSha  == "none"
NoMark == "none"
States == {"none", "launched", "verify", "pushed", "done"}   \* worker run phases
Results == {"none", "0", "1", "6", "killed", "nostart"}      \* result file contents (W:22-28, O:500-501)
Verdicts == {"none", "0", "1", "6", "lost"}                    \* what landStep/landFinish hand to judge/landLost
Pcs == {"idle", "load", "recover", "ls", "unmark", "tick", "rmfly", "finish",
        "lostUnclaim", "lostRecover", "judge", "prescan", "behind", "pick",
        "cand", "mark", "prep", "exec", "launch", "step0", "save", "await"}

ASSUME LaneOf \in [Subs -> Lanes]
ASSUME InitQueued \subseteq Subs
ASSUME MaxLaunch \in Nat \ {0}

(***************************************************************************)
(* Variables                                                               *)
(***************************************************************************)
\* ---- remote (origin) refs: each git push --atomic is one action ----
VARIABLES
    baseVer,      \* refs/heads/<base>: version counter (CAS on fast-forward)
    landCount,    \* [Subs -> Nat]: how many times a submission entered the base history
    queue,        \* [Lanes -> Subs \cup {NoSha}]: refs/merge-queue/<n> of each lane
    claim,        \* refs/hc-merger/land/<base>: 0 = absent, i = claim commit of run i
    hcLanded,     \* refs/hc-landed/<id>: proof refs pushed atomically with the base
    mark,         \* [Subs -> {"none","land","super"}]: refs/herdr/landing/<n>
    mergeFailed   \* refs/merge-failed/<n>: bounced submissions
remoteVars == <<baseVer, landCount, queue, claim, hcLanded, mark, mergeFailed>>

\* ---- merger-local persistent files (survive a merger crash) ----
VARIABLES
    cur,          \* <journal>/cur: [sha |-> s or NoSha, B |-> base version at build]
    cand,         \* refs/heads/<lane> candidate branch exists
    landrun,      \* <journal>/landrun: [cm, t0, miss] (cm = 0: absent)
    knob          \* merger_land_async (TRUE = 1 = async flight)
localVars == <<cur, cand, landrun, knob>>

\* ---- merger round (a fresh process per round; lost on crash) ----
VARIABLES
    pc,           \* step of the current round
    rfly,         \* m.fly != nil this round
    rcm,          \* m.lclaim / f.cm: claim commit this round is landing or reading
    snapClaim,    \* claim value in this round's ls-remote (m.qs, R:328)
    snapMarks,    \* landing marks in this round's ls-remote (m.qs)
    tres,         \* landing verdict handed to landFinish/judge/landLost
    awaitMissN    \* landAwait in-memory miss counter (knob 0)
roundVars == <<pc, rfly, rcm, snapClaim, snapMarks, tres, awaitMissN>>

\* ---- worker landing runs (hc run --bg on a worker) ----
VARIABLES
    run,          \* [1..MaxLaunch -> [st, alive, res, sha, mach, at, seen]]
    nextCm,       \* next claim commit id
    reach         \* [Machines -> BOOLEAN]: merger can reach the machine via hc exec
workerVars == <<run, nextCm, reach>>

\* ---- lanes re-submitting (hc-lane land) ----
VARIABLES
    look,         \* [Lanes -> [act, q, mk, new]]: ls-remote snapshot of a resubmission (S:387-419)
    fresh         \* new commits not yet submitted
laneVars == <<look, fresh>>

\* ---- history / ghost ----
VARIABLES
    doneRec,          \* submissions done() was called for (journal "landed" line, lane mark, event)
    unfencedDiscard,  \* recover discarded cur while a claim of that batch could still push (Scenario 1)
    contractBroken,   \* a NEW commit was accepted while the old one was being landed (Q5 contract)
    unauditedLand,    \* a push landed a submission that was not the queued one at push (Q5 safety)
    extCount,         \* unrelated base pushes so far
    now               \* wall clock (only moves forward)
histVars == <<doneRec, unfencedDiscard, contractBroken, unauditedLand, extCount, now>>

vars == <<remoteVars, localVars, roundVars, workerVars, laneVars, histVars>>

(***************************************************************************)
(* Helpers                                                                 *)
(***************************************************************************)
Runs == 1..MaxLaunch
NoCur == [sha |-> NoSha, B |-> 0]
NoFly == [cm |-> 0, t0 |-> 0, miss |-> 0]
NoRun == [st |-> "none", alive |-> FALSE, res |-> "none", sha |-> NoSha,
          mach |-> CHOOSE m \in Machines : TRUE, at |-> 0, seen |-> 0]
NoLook == [act |-> FALSE, q |-> NoSha, mk |-> NoMark, new |-> NoSha]

Queued == {queue[l] : l \in Lanes} \ {NoSha}
QHead == CHOOSE s \in Queued : \A t \in Queued : Order[s] <= Order[t]

\* hc get: worker terminal land-<cm8> is live (O:290-300). --rm: it disappears when the run ends.
TermLive(i) == run[i].alive

\* A run that can still reach its push (alive and not past push).
CanStillPush(i) == run[i].alive /\ run[i].st \in {"launched", "verify"}

\* "lane's submission s is being landed": a live run holding the claim for s.
BeingLanded(s) == \E i \in Runs : run[i].sha = s /\ claim = i /\ CanStillPush(i)

\* landStep (O:539-559) — one read of the result file plus terminal liveness.
\*   !ok (hc exec fails / times out)          -> stepMiss   (O:542-543)
\*   result present                           -> stepDone   (O:544-546)
\*   terminal gone, result still empty        -> stepDone "결과 없이 끝남" (O:549-554)
\*   terminal liveness unknown                -> stepMiss   (O:555-556)  [same reach flag]
\*   otherwise                                -> stepRun    (O:558)
StepOf(i) ==
    IF ~reach[run[i].mach] THEN [st |-> "miss", res |-> "none"]
    ELSE IF run[i].res # "none" THEN [st |-> "done", res |-> run[i].res]
    ELSE IF TermLive(i) THEN [st |-> "run", res |-> "none"]
    ELSE [st |-> "done", res |-> "gone"]

\* landParse (O:562-576): a number is an exit code; killed/nostart/anything else is "lost".
VerdictOf(res) == IF res \in {"0", "1", "6"} THEN res ELSE "lost"

\* fin (J:353-376): remove candidate branch, then cur.  Modeled atomic: a crash
\* between the two only matters to flyLoad, and every fin caller runs with no landrun.
Fin == /\ cur' = NoCur
       /\ cand' = FALSE

\* unclaim(sha) succeeded (O:303-312): ls-remote; absent/other value -> true; else lease delete.
UnclaimOK(i) == claim' = IF claim = i THEN 0 ELSE claim

ResetRound == /\ rfly' = FALSE /\ rcm' = 0 /\ snapClaim' = 0
              /\ snapMarks' = {} /\ tres' = "none" /\ awaitMissN' = 0

(***************************************************************************)
(* Init                                                                    *)
(***************************************************************************)
Init ==
    /\ baseVer = 0
    /\ landCount = [s \in Subs |-> 0]
    /\ queue = [l \in Lanes |->
                  IF \E s \in InitQueued : LaneOf[s] = l
                  THEN CHOOSE s \in InitQueued : LaneOf[s] = l ELSE NoSha]
    /\ claim = 0
    /\ hcLanded = {}
    /\ mark = [s \in Subs |-> NoMark]
    /\ mergeFailed = {}
    /\ cur = NoCur
    /\ cand = FALSE
    /\ landrun = NoFly
    /\ knob = TRUE                    \* merger_land_async default 1 (F:43)
    /\ pc = "idle"
    /\ rfly = FALSE /\ rcm = 0 /\ snapClaim = 0 /\ snapMarks = {}
    /\ tres = "none" /\ awaitMissN = 0
    /\ run = [i \in Runs |-> NoRun]
    /\ nextCm = 1
    /\ reach = [m \in Machines |-> TRUE]
    /\ look = [l \in Lanes |-> NoLook]
    /\ fresh = Subs \ InitQueued
    /\ doneRec = {}
    /\ unfencedDiscard = FALSE
    /\ contractBroken = FALSE
    /\ unauditedLand = FALSE
    /\ extCount = 0
    /\ now = 1                         \* real clock is unix seconds, never 0 (miss==0 sentinel F:152)

(***************************************************************************)
(* Merger round                                                            *)
(***************************************************************************)

\* round() start (R:304-323): rbabort, status, wtclean succeed.  Their failures
\* end the round before flyLoad and are folded into RoundFlake below.
RoundStart ==
    /\ pc = "idle"
    /\ pc' = "load"
    /\ ResetRound
    /\ UNCHANGED <<remoteVars, localVars, workerVars, laneVars, histVars>>

\* flyLoad (R:324, F:101-122) — a landrun that matches cur and the candidate is a flight.
FlyLoad ==
    /\ pc = "load"
    /\ IF landrun.cm = 0
       THEN \* no landrun file (F:103-105)
            /\ rfly' = FALSE /\ rcm' = 0
            /\ pc' = "recover"
            /\ UNCHANGED landrun
       ELSE IF /\ cur.sha # NoSha                       \* has (F:109)
               /\ cand                                  \* rev-parse refs/heads/<br> (F:114)
               /\ run[landrun.cm].sha = cur.sha         \* claim commit parent = candidate (F:113,115)
            THEN \* matches — this round is an in-flight round (F:115-117)
                 /\ rfly' = TRUE /\ rcm' = landrun.cm
                 /\ pc' = "ls"
                 /\ UNCHANGED landrun
            ELSE \* broken or does not match the journal — drop it (F:120-121)
                 /\ landrun' = NoFly
                 /\ rfly' = FALSE /\ rcm' = 0
                 /\ pc' = "recover"
    /\ UNCHANGED <<remoteVars, cur, cand, knob, snapClaim, snapMarks, tres, awaitMissN,
                   workerVars, laneVars, histVars>>

\* E3 (brief Scenario 1): rev-parse fails transiently (rc != 0, not rc 1) and the
\* matching record is read as "does not match" and dropped (F:113-121).
FlyLoadFlake ==
    /\ pc = "load"
    /\ landrun.cm # 0
    /\ cur.sha # NoSha /\ cand /\ run[landrun.cm].sha = cur.sha
    /\ landrun' = NoFly
    /\ rfly' = FALSE /\ rcm' = 0
    /\ pc' = "recover"
    /\ UNCHANGED <<remoteVars, cur, cand, knob, snapClaim, snapMarks, tres, awaitMissN,
                   workerVars, laneVars, histVars>>

\* recover body (J:218-291). nextPc: where the round continues on "true".
\*   no cur -> true (J:219-222)
\*   proof Yes (refs/hc-landed/<id> in base, J:249-252) -> done() + fin (J:276-288)
\*   proof No  -> "처음부터": continue, then fin (J:253-254, 286-288) — the claim is NOT looked at.
RecoverBody(nextPc) ==
    LET s == cur.sha IN
    \/ /\ s = NoSha
       /\ pc' = nextPc
       /\ UNCHANGED <<cur, cand, landrun, rfly, rcm, doneRec, unfencedDiscard>>
    \/ \* MC-2 fix A (implemented by ht-merger-fly-fence as landfly.go flyClaim, before recover): a claim whose parent is the candidate
       \* (claim commit subject has machine/at/path, O:441) re-establishes the flight.
       /\ FixRebuild
       /\ s # NoSha /\ s \notin hcLanded
       /\ claim # 0 /\ run[claim].sha = s /\ cand
       /\ landrun' = [cm |-> claim, t0 |-> run[claim].at, miss |-> 0]
       /\ rfly' = TRUE /\ rcm' = claim
       /\ pc' = "ls"
       /\ UNCHANGED <<cur, cand, doneRec, unfencedDiscard>>
    \/ /\ s # NoSha
       /\ s \in hcLanded                            \* proof Yes (J:249-252)
       /\ doneRec' = doneRec \cup {s}               \* done() (J:281, Y:112-198)
       /\ Fin                                        \* fin (J:286)
       /\ pc' = nextPc                               \* m.mq = "x", return true (J:289-290)
       /\ UNCHANGED <<landrun, rfly, rcm, unfencedDiscard>>
    \/ /\ s # NoSha
       /\ s \notin hcLanded                         \* proof No -> continue (J:253-254)
       /\ ~(FixRebuild /\ claim # 0 /\ run[claim].sha = s /\ cand)
       /\ Fin                                        \* fin (J:286) — discard, "처음부터"
       /\ unfencedDiscard' = (unfencedDiscard \/
                               (claim # 0 /\ run[claim].sha = s /\ CanStillPush(claim)))
       /\ pc' = nextPc
       /\ UNCHANGED <<landrun, rfly, rcm, doneRec>>

\* round.go:324 — recover() runs BEFORE landPrep (landGo) looks at the claim.
Recover ==
    /\ pc = "recover"
    /\ RecoverBody("ls")
    /\ UNCHANGED <<remoteVars, knob, snapClaim, snapMarks, tres, awaitMissN,
                   workerVars, laneVars, contractBroken, unauditedLand, extCount, now>>

\* ls-remote of queue, claim, marks (R:328-333) -> m.qs snapshot.
LsRemote ==
    /\ pc = "ls"
    /\ snapClaim' = claim
    /\ snapMarks' = {s \in Subs : mark[s] # NoMark}
    /\ pc' = IF rfly THEN "tick" ELSE "unmark"     \* landUnmark only if not in flight (R:346-348)
    /\ UNCHANGED <<remoteVars, localVars, rfly, rcm, tres, awaitMissN,
                   workerVars, laneVars, histVars>>

\* Transient failure that ends the round early: proofload/fetch in recover
\* (J:236-244), ls-remote (R:329-333), meta fetch (R:350-356), pick fetch (R:376-380).
RoundFlake ==
    /\ pc \in {"recover", "ls", "pick"}
    /\ pc' = "idle"
    /\ UNCHANGED <<remoteVars, localVars, rfly, rcm, snapClaim, snapMarks, tres, awaitMissN,
                   workerVars, laneVars, histVars>>

\* landUnmark (R:346-348, K:29-47): delete every mark in the snapshot — no lease.
LandUnmark ==
    /\ pc = "unmark"
    /\ mark' = [s \in Subs |-> IF s \in snapMarks THEN NoMark ELSE mark[s]]
    /\ pc' = "prescan"
    /\ UNCHANGED <<baseVer, landCount, queue, claim, hcLanded, mergeFailed, localVars,
                   rfly, rcm, snapClaim, snapMarks, tres, awaitMissN,
                   workerVars, laneVars, histVars>>

\* flyTick (R:357, F:143-163) — one landStep plus the miss / landWait bounds.
\* saveOK = FALSE models flySave failing (F:94-96): the old landrun stays.
FlyTickNext(saveOK) ==
    LET f   == landrun
        o   == StepOf(rcm)
        st1 == o.st
        \* miss bookkeeping (F:149-156)
        m1  == IF st1 = "run" THEN 0
               ELSE IF st1 = "miss" /\ f.miss = 0 THEN now
               ELSE f.miss
        st2 == IF st1 = "miss" /\ f.miss # 0 /\ now - f.miss >= MissWin THEN "done" ELSE st1
        \* landWait from t0 (F:157-159)
        st3 == IF st2 # "done" /\ now - f.t0 > LandWait THEN "done" ELSE st2
        v   == IF st1 = "done" THEN VerdictOf(o.res) ELSE "lost"
    IN
    /\ pc = "tick" /\ rfly
    /\ IF st3 # "done"
       THEN \* still running: flySave and continue the round (F:160-162)
            /\ landrun' = IF saveOK THEN [f EXCEPT !.miss = m1] ELSE landrun
            /\ pc' = "prescan"
            /\ UNCHANGED tres
       ELSE \* finished or lost: go to remove landrun (F:164-165)
            /\ saveOK      \* (no save on this branch — one action)
            /\ tres' = v
            /\ pc' = "rmfly"
            /\ UNCHANGED landrun
    /\ UNCHANGED <<remoteVars, cur, cand, knob, rfly, rcm, snapClaim, snapMarks, awaitMissN,
                   workerVars, laneVars, histVars>>

FlyTick == FlyTickNext(TRUE)
FlyTickSaveFail == FlyTickNext(FALSE) /\ pc' = "prescan"

\* m.fly = nil; removeQuiet(landrun) BEFORE landFinish/landLost/judge (F:164-165).
\* FixLostOrder: keep it for lost flights until unclaim succeeded.
FlyRemoveLandrun ==
    /\ pc = "rmfly"
    /\ landrun' = IF FixLostOrder /\ tres = "lost" THEN landrun ELSE NoFly
    /\ rfly' = FALSE
    /\ pc' = "finish"
    /\ UNCHANGED <<remoteVars, cur, cand, knob, rcm, snapClaim, snapMarks, tres, awaitMissN,
                   workerVars, laneVars, histVars>>

\* landFinish (O:482-491): log tail; if not lost, unclaim(cm) — result ignored.
\* ok = FALSE: that unclaim failed (O:304-306 ls-remote / lease push failed).
LandFinishNext(ok) ==
    /\ pc = "finish"
    /\ IF tres # "lost" /\ ok THEN UnclaimOK(rcm) ELSE UNCHANGED claim
    /\ pc' = IF tres = "lost" THEN "lostUnclaim" ELSE "judge"   \* F:168-172 / O:344-348
    /\ UNCHANGED <<baseVer, landCount, queue, hcLanded, mark, mergeFailed, localVars,
                   rfly, rcm, snapClaim, snapMarks, tres, awaitMissN,
                   workerVars, laneVars, histVars>>

LandFinish == LandFinishNext(TRUE)
LandFinishUnclaimFail == /\ tres # "lost" /\ LandFinishNext(FALSE)

\* landLost (O:353-364): landDeadAdd, journal line, then unclaim(m.lclaim).
\* Failure -> keep cur, end round (O:361-364): next round runs recover BEFORE landPrep.
LandLostUnclaim ==
    /\ pc = "lostUnclaim"
    /\ UnclaimOK(rcm)
    /\ landrun' = IF FixLostOrder THEN NoFly ELSE landrun
    /\ pc' = "lostRecover"
    /\ UNCHANGED <<baseVer, landCount, queue, hcLanded, mark, mergeFailed, cur, cand, knob,
                   rfly, rcm, snapClaim, snapMarks, tres, awaitMissN,
                   workerVars, laneVars, histVars>>

LandLostUnclaimFail ==
    /\ pc = "lostUnclaim"
    /\ pc' = "idle"                                   \* m.mer, return rcLost (O:361-364)
    /\ UNCHANGED <<remoteVars, localVars, rfly, rcm, snapClaim, snapMarks, tres, awaitMissN,
                   workerVars, laneVars, histVars>>

\* landLost -> recover (O:365-368); the round ends either way (rcLost).
LandLostRecover ==
    /\ pc = "lostRecover"
    /\ RecoverBody("idle")
    /\ pc' = "idle"
    /\ UNCHANGED <<remoteVars, knob, snapClaim, snapMarks, tres, awaitMissN,
                   workerVars, laneVars, contractBroken, unauditedLand, extCount, now>>

\* judge (J:22-143) for a single-submission batch with a submission ID.
Judge ==
    LET s == cur.sha
        l == LaneOf[s]
    IN
    /\ pc = "judge"
    /\ s # NoSha
    /\ \/ \* proof Yes -> doneAll, capEnd, fin (J:41-88)
          /\ s \in hcLanded
          /\ doneRec' = doneRec \cup {s}
          /\ Fin
          /\ UNCHANGED <<queue, mergeFailed>>
       \/ \* lease changed (exit 6) -> fin, next round (J:92-96)
          /\ s \notin hcLanded /\ tres = "6"
          /\ Fin
          /\ UNCHANGED <<doneRec, queue, mergeFailed>>
       \/ \* a member left the queue (withdrawn / resubmitted) -> fin (J:98-103)
          /\ s \notin hcLanded /\ tres # "6" /\ queue[l] # s
          /\ Fin
          /\ UNCHANGED <<doneRec, queue, mergeFailed>>
       \/ \* single submission failed -> fin, then fail(): atomic move q -> merge-failed
          \* with lease q:s (J:125-142, Y:293-320); a rejected lease writes no event.
          /\ s \notin hcLanded /\ tres # "6" /\ queue[l] = s
          /\ Fin
          /\ queue' = [queue EXCEPT ![l] = NoSha]
          /\ mergeFailed' = mergeFailed \cup {s}
          /\ UNCHANGED doneRec
    /\ pc' = "idle"
    /\ UNCHANGED <<baseVer, landCount, claim, hcLanded, mark, landrun, knob,
                   rfly, rcm, snapClaim, snapMarks, tres, awaitMissN,
                   workerVars, laneVars, unfencedDiscard, contractBroken, unauditedLand,
                   extCount, now>>

\* judge's proofload / fetch fails -> keep cur, end round (J:23-31, 55-57).
JudgeFlake ==
    /\ pc = "judge"
    /\ pc' = "idle"
    /\ UNCHANGED <<remoteVars, localVars, rfly, rcm, snapClaim, snapMarks, tres, awaitMissN,
                   workerVars, laneVars, histVars>>

\* prescan (R:364, Q:38-110): no conflict found -> continue.
Prescan ==
    /\ pc = "prescan"
    /\ pc' = IF rfly THEN "behind" ELSE "pick"
    /\ UNCHANGED <<remoteVars, localVars, rfly, rcm, snapClaim, snapMarks, tres, awaitMissN,
                   workerVars, laneVars, histVars>>

\* prescan finds a real conflict with the moved base and bounces s with
\* fail(): q -> merge-failed under lease q:s (Q:94-110, Y:293-320).  A conflict is
\* only possible once the base moved outside this merger (Scenario 3).  It does NOT
\* exclude the in-flight batch (Q:54).
PrescanBounce(s) ==
    /\ pc = "prescan"
    /\ extCount > 0
    /\ s \in Queued
    /\ queue' = [queue EXCEPT ![LaneOf[s]] = NoSha]
    /\ mergeFailed' = mergeFailed \cup {s}
    /\ pc' = IF rfly THEN "behind" ELSE "pick"
    /\ UNCHANGED <<baseVer, landCount, claim, hcLanded, mark, localVars,
                   rfly, rcm, snapClaim, snapMarks, tres, awaitMissN,
                   workerVars, laneVars, histVars>>

\* landBehind (R:365-367, F:177-214): speculation behind the in-flight candidate;
\* no modeled shared state changes (brief §3.2), the round ends.
LandBehind ==
    /\ pc = "behind"
    /\ pc' = "idle"
    /\ UNCHANGED <<remoteVars, localVars, rfly, rcm, snapClaim, snapMarks, tres, awaitMissN,
                   workerVars, laneVars, histVars>>

\* pickBatch + fetch + jwrite (R:369-434): head of the queue; cur written before the
\* candidate worktree (R:434 "행동 전에").
PickBatch ==
    /\ pc = "pick"
    /\ IF Queued = {}
       THEN /\ pc' = "idle"                          \* R:369-374
            /\ UNCHANGED cur
       ELSE /\ cur' = [sha |-> QHead, B |-> baseVer]  \* jwrite (R:434, R:119-128)
            /\ pc' = "cand"
    /\ UNCHANGED <<remoteVars, cand, landrun, knob, rfly, rcm, snapClaim, snapMarks, tres,
                   awaitMissN, workerVars, laneVars, histVars>>

\* worktree add -B <br> (R:437-442)
CandCreate ==
    /\ pc = "cand"
    /\ cand' = TRUE
    /\ pc' = "mark"
    /\ UNCHANGED <<remoteVars, cur, landrun, knob, rfly, rcm, snapClaim, snapMarks, tres,
                   awaitMissN, workerVars, laneVars, histVars>>

\* landGo -> landMark (F:52, K:18-26): "+" push, no lease.  ok = FALSE: push failed
\* ("착지는 그대로 한다", K:23-25) — the mark is simply absent for the whole landing.
LandMarkNext(ok) ==
    /\ pc = "mark"
    /\ mark' = IF ok THEN [mark EXCEPT ![cur.sha] = "land"] ELSE mark
    /\ pc' = "prep"
    /\ UNCHANGED <<baseVer, landCount, queue, claim, hcLanded, mergeFailed, localVars,
                   rfly, rcm, snapClaim, snapMarks, tres, awaitMissN,
                   workerVars, laneVars, histVars>>

LandMark == LandMarkNext(TRUE)
LandMarkFail == LandMarkNext(FALSE)

\* landPrep (F:56, O:235-249) with claimHeld (O:252-279) on the snapshot claim.
\*   fetch of the claim ref fails (e.g. it is gone) -> wait (O:253-255)
\*   now - at > landWait -> not wait (O:269-271)
\*   landLive idle -> not wait; busy / unknown -> wait (O:272-278)
ClaimWait(i) ==
    \/ claim = 0
    \/ /\ now - run[i].at <= LandWait
       /\ (~reach[run[i].mach] \/ TermLive(i))

LandPrep ==
    /\ pc = "prep"
    /\ IF snapClaim = 0
       THEN /\ pc' = "exec"                                   \* O:236-239
            /\ UNCHANGED <<claim, cur, cand>>
       ELSE IF ~ClaimWait(snapClaim)
            THEN /\ UnclaimOK(snapClaim)                      \* O:241-243
                 /\ pc' = "exec"
                 /\ UNCHANGED <<cur, cand>>
            ELSE /\ Fin                                       \* fin + defer (O:245-248)
                 /\ pc' = "idle"
                 /\ UNCHANGED claim
    /\ UNCHANGED <<baseVer, landCount, queue, hcLanded, mark, mergeFailed, landrun, knob,
                   rfly, rcm, snapClaim, snapMarks, tres, awaitMissN,
                   workerVars, laneVars, histVars>>

\* landPrep where the unclaim fails (O:241, O:304-311) -> fin + defer.
LandPrepUnclaimFail ==
    /\ pc = "prep"
    /\ snapClaim # 0 /\ ~ClaimWait(snapClaim)
    /\ Fin
    /\ pc' = "idle"
    /\ UNCHANGED <<remoteVars, landrun, knob, rfly, rcm, snapClaim, snapMarks, tres, awaitMissN,
                   workerVars, laneVars, histVars>>

\* landExec -> runRemote: claim commit (parent = candidate, machine/at/lane/path in
\* the subject, O:441) pushed only if absent (O:443).  Failure -> rcNotRun -> fin
\* + defer (O:443-446, F:63-68).
LandExec(m) ==
    /\ pc = "exec"
    /\ nextCm <= MaxLaunch
    /\ IF claim = 0
       THEN /\ claim' = nextCm
            /\ run' = [run EXCEPT ![nextCm] = [NoRun EXCEPT !.sha = cur.sha, !.mach = m,
                                                            !.at = now]]
            /\ rcm' = nextCm                                  \* m.lclaim = cm (O:447)
            /\ nextCm' = nextCm + 1
            /\ pc' = "launch"
            /\ UNCHANGED <<cur, cand>>
       ELSE /\ Fin
            /\ pc' = "idle"
            /\ UNCHANGED <<claim, run, rcm, nextCm>>
    /\ UNCHANGED <<baseVer, landCount, queue, hcLanded, mark, mergeFailed, landrun, knob,
                   rfly, snapClaim, snapMarks, tres, awaitMissN, reach, laneVars, histVars>>

\* hc run --bg --rm on the worker (O:457-465).
HcRun ==
    /\ pc = "launch"
    /\ run' = [run EXCEPT ![rcm].st = "launched", ![rcm].alive = TRUE]
    /\ pc' = "step0"
    /\ UNCHANGED <<remoteVars, localVars, rfly, rcm, snapClaim, snapMarks, tres, awaitMissN,
                   nextCm, reach, laneVars, histVars>>

\* hc run reported failure ("못 띄움", O:462-465) -> landLost (O:344-348).
\* started = TRUE: the terminal actually started although hc returned an error.
HcRunFail(started) ==
    /\ pc = "launch"
    /\ run' = IF started THEN [run EXCEPT ![rcm].st = "launched", ![rcm].alive = TRUE] ELSE run
    /\ tres' = "lost"
    /\ pc' = "lostUnclaim"
    /\ UNCHANGED <<remoteVars, localVars, rfly, rcm, snapClaim, snapMarks, awaitMissN,
                   nextCm, reach, laneVars, histVars>>

\* runRemote after the launch (O:466-477).
\*   knob 1: landStep once; done -> landFinish; else go write landrun (O:466-472)
\*   knob 0: landAwait in this round (O:474-477)
Step0 ==
    /\ pc = "step0"
    /\ IF knob
       THEN LET o == StepOf(rcm) IN
            IF o.st = "done"
            THEN /\ tres' = VerdictOf(o.res)
                 /\ pc' = "finish"
            ELSE /\ pc' = "save"
                 /\ UNCHANGED tres
       ELSE /\ pc' = "await"
            /\ UNCHANGED tres
    /\ awaitMissN' = 0
    /\ UNCHANGED <<remoteVars, localVars, rfly, rcm, snapClaim, snapMarks,
                   workerVars, laneVars, histVars>>

\* flySave of a new flight (O:470, F:91-97) then rcFly: the round ends.
\* ok = FALSE is E1: the file is not written, cur + claim stay.
FlySaveNext(ok) ==
    /\ pc = "save"
    /\ landrun' = IF ok THEN [cm |-> rcm, t0 |-> now, miss |-> 0] ELSE landrun
    /\ pc' = "idle"
    /\ UNCHANGED <<remoteVars, cur, cand, knob, rfly, rcm, snapClaim, snapMarks, tres,
                   awaitMissN, workerVars, laneVars, histVars>>

FlySave == FlySaveNext(TRUE)
FlySaveFail == FlySaveNext(FALSE)

\* landAwait (O:511-529): poll inside the round (knob 0); a crash here is E0.
AwaitStep ==
    LET o == StepOf(rcm) IN
    /\ pc = "await"
    /\ IF o.st = "done"
       THEN /\ tres' = VerdictOf(o.res) /\ pc' = "finish" /\ UNCHANGED awaitMissN
       ELSE IF o.st = "miss" /\ awaitMissN + 1 >= AwaitMiss
       THEN /\ tres' = "lost" /\ pc' = "finish" /\ UNCHANGED awaitMissN       \* O:518-521
       ELSE IF now > run[rcm].at + LandWait
       THEN /\ tres' = "lost" /\ pc' = "finish" /\ UNCHANGED awaitMissN       \* O:525-527
       ELSE /\ awaitMissN' = IF o.st = "miss" THEN awaitMissN + 1 ELSE 0      \* O:518-524
            /\ UNCHANGED <<tres, pc>>
    /\ UNCHANGED <<remoteVars, localVars, rfly, rcm, snapClaim, snapMarks,
                   workerVars, laneVars, histVars>>

\* The merger worker process dies (restart SIGTERM exits at once, main.go:144-152;
\* the resident parent may be restarted at any point).  Local files survive.
MergerCrash ==
    /\ pc # "idle"
    /\ pc' = "idle"
    /\ ResetRound
    /\ UNCHANGED <<remoteVars, localVars, workerVars, laneVars, histVars>>

\* merger_land_async changes between rounds (knobs read each round, R:334).
KnobFlip ==
    /\ pc = "idle"
    /\ knob' = ~knob
    /\ UNCHANGED <<remoteVars, cur, cand, landrun, roundVars, workerVars, laneVars, histVars>>

(***************************************************************************)
(* Worker landing run (hc-lane merger --land-run -> hc-lane land)          *)
(***************************************************************************)

\* landRun start (W:33-74): fetch claim; got != cm -> do not land (nostart).
WorkerStart(i) ==
    /\ run[i].st = "launched" /\ run[i].alive
    /\ IF claim # i
       THEN run' = [run EXCEPT ![i].res = "nostart", ![i].st = "done", ![i].alive = FALSE]
       ELSE run' = [run EXCEPT ![i].st = "verify", ![i].seen = baseVer]
    /\ UNCHANGED <<remoteVars, localVars, roundVars, nextCm, reach, laneVars, histVars>>

\* setup hook / verification fails -> result "<rc>" (W:106-120).
WorkerVerifyFail(i) ==
    /\ run[i].st = "verify" /\ run[i].alive
    /\ run' = [run EXCEPT ![i].res = "1", ![i].st = "done", ![i].alive = FALSE]
    /\ UNCHANGED <<remoteVars, localVars, roundVars, nextCm, reach, laneVars, histVars>>

\* landPush (P:14-120) of the rebased candidate with HERDR_LAND_PUSH_EXTRA (exbuild
\* X:121-141 + ":claim --force-with-lease=claim:cm", O:452), one git push --atomic.
\*   all leases hold and fast-forward -> base, queue delete, hcLanded, claim delete
\*   a lease ref changed -> exit 6 (P:96-111)
\*   only the base moved -> -1: rebase on the new base and verify again (P:112-119)
WorkerPush(i) ==
    LET s  == run[i].sha
        l  == LaneOf[s]
        qOK == ~UseQueueLease \/ queue[l] = s
        cOK == ~UseClaimLease \/ claim = i
        ff  == baseVer = run[i].seen
    IN
    /\ run[i].st = "verify" /\ run[i].alive
    /\ IF qOK /\ cOK /\ ff
       THEN /\ baseVer' = baseVer + 1
            /\ landCount' = [landCount EXCEPT ![s] = @ + 1]
            /\ queue' = IF queue[l] = s THEN [queue EXCEPT ![l] = NoSha] ELSE queue
            /\ hcLanded' = hcLanded \cup {s}
            /\ claim' = IF claim = i THEN 0 ELSE claim
            /\ run' = [run EXCEPT ![i].st = "pushed"]
            /\ unauditedLand' = (unauditedLand \/ queue[l] # s)
       ELSE IF ~(qOK /\ cOK)
       THEN /\ run' = [run EXCEPT ![i].res = "6", ![i].st = "done", ![i].alive = FALSE]
            /\ UNCHANGED <<baseVer, landCount, queue, hcLanded, claim, unauditedLand>>
       ELSE /\ run' = [run EXCEPT ![i].seen = baseVer]
            /\ UNCHANGED <<baseVer, landCount, queue, hcLanded, claim, unauditedLand>>
    /\ UNCHANGED <<mark, mergeFailed, localVars, roundVars, nextCm, reach, laneVars,
                   doneRec, unfencedDiscard, contractBroken, extCount, now>>

\* result file "0" written after a successful push (W:22-28); terminal then ends (--rm).
WorkerWriteResult(i) ==
    /\ run[i].st = "pushed" /\ run[i].alive
    /\ run' = [run EXCEPT ![i].res = "0", ![i].st = "done", ![i].alive = FALSE]
    /\ UNCHANGED <<remoteVars, localVars, roundVars, nextCm, reach, laneVars, histVars>>

\* worker machine / process dies.  The trap may write "killed" (O:500-501); a
\* direct KILL writes nothing.  Phase is kept (a pushed run stays pushed).
WorkerDie(i, writeKilled) ==
    /\ run[i].alive
    /\ run' = [run EXCEPT ![i].alive = FALSE,
                          ![i].res = IF writeKilled /\ run[i].res = "none" THEN "killed" ELSE @]
    /\ UNCHANGED <<remoteVars, localVars, roundVars, nextCm, reach, laneVars, histVars>>

\* hc exec to the machine starts / stops failing (result unreadable, liveness unknown).
Partition(m) ==
    /\ reach' = [reach EXCEPT ![m] = ~@]
    /\ UNCHANGED <<remoteVars, localVars, roundVars, run, nextCm, laneVars, histVars>>

(***************************************************************************)
(* Environment                                                             *)
(***************************************************************************)

\* An unrelated push moves the base (HERDR_LAND=1 gate outside this merger).
ExternalPush ==
    /\ baseVer' = baseVer + 1
    /\ extCount' = extCount + 1
    /\ UNCHANGED <<landCount, queue, claim, hcLanded, mark, mergeFailed, localVars, roundVars,
                   workerVars, laneVars, doneRec, unfencedDiscard, contractBroken,
                   unauditedLand, now>>

Tick ==
    /\ now < MaxTime
    /\ now' = now + 1
    /\ UNCHANGED <<remoteVars, localVars, roundVars, workerVars, laneVars, doneRec,
                   unfencedDiscard, contractBroken, unauditedLand, extCount>>

\* hc-lane land re-submission of lane l with a NEW commit n — step 1: ls-remote of
\* queue + marks (S:387-419).  Only replacing an existing queue entry is modeled.
LaneLookup(l, n) ==
    /\ n \in fresh /\ LaneOf[n] = l
    /\ ~look[l].act
    /\ queue[l] # NoSha
    /\ look' = [look EXCEPT ![l] = [act |-> TRUE, q |-> queue[l], mk |-> mark[queue[l]], new |-> n]]
    /\ UNCHANGED <<remoteVars, localVars, roundVars, workerVars, fresh, histVars>>

\* step 2: submitGuard (G:14-18) refuses with exit 2 if landing.Of saw the queue
\* SHA marked; otherwise one atomic push (S:535-540): new queue ref, delete the old
\* one under lease, supersede mark on the old slot under lease of the value seen.
LanePush(l) ==
    LET k == look[l] IN
    /\ k.act
    /\ IF k.mk = "land"
       THEN \* exit 2 — "병합기가 지금 착지 중"
            UNCHANGED <<queue, mark, fresh, contractBroken>>
       ELSE IF queue[l] = k.q /\ mark[k.q] = k.mk
       THEN /\ queue' = [queue EXCEPT ![l] = k.new]
            /\ mark' = [mark EXCEPT ![k.q] = "super"]
            /\ fresh' = fresh \ {k.new}
            /\ contractBroken' = (contractBroken \/ BeingLanded(k.q))
       ELSE \* a lease failed: the server rejects the whole push
            UNCHANGED <<queue, mark, fresh, contractBroken>>
    /\ look' = [look EXCEPT ![l] = NoLook]
    /\ UNCHANGED <<baseVer, landCount, claim, hcLanded, mergeFailed, localVars, roundVars,
                   workerVars, doneRec, unfencedDiscard, unauditedLand, extCount, now>>

(***************************************************************************)
(* Next                                                                    *)
(***************************************************************************)
MergerNext ==
    \/ RoundStart \/ FlyLoad \/ FlyLoadFlake \/ Recover \/ LsRemote \/ RoundFlake
    \/ LandUnmark \/ FlyTick \/ FlyTickSaveFail \/ FlyRemoveLandrun
    \/ LandFinish \/ LandFinishUnclaimFail \/ LandLostUnclaim \/ LandLostUnclaimFail
    \/ LandLostRecover \/ Judge \/ JudgeFlake \/ Prescan \/ \E s \in Subs : PrescanBounce(s)
    \/ LandBehind \/ PickBatch \/ CandCreate \/ LandMark \/ LandMarkFail
    \/ LandPrep \/ LandPrepUnclaimFail \/ \E m \in Machines : LandExec(m)
    \/ HcRun \/ HcRunFail(TRUE) \/ HcRunFail(FALSE) \/ Step0 \/ FlySave \/ FlySaveFail
    \/ AwaitStep \/ MergerCrash \/ KnobFlip

WorkerNext ==
    \E i \in Runs :
        \/ WorkerStart(i) \/ WorkerVerifyFail(i) \/ WorkerPush(i) \/ WorkerWriteResult(i)
        \/ WorkerDie(i, TRUE) \/ WorkerDie(i, FALSE)

EnvNext ==
    \/ \E m \in Machines : Partition(m)
    \/ ExternalPush
    \/ Tick
    \/ \E l \in Lanes : \E n \in Subs : LaneLookup(l, n)
    \/ \E l \in Lanes : LanePush(l)

Next == MergerNext \/ WorkerNext \/ EnvNext

Spec == Init /\ [][Next]_vars

\* Fairness for the liveness properties (Scenario 4): the merger keeps running rounds
\* that reach flyTick, the clock advances, and workers progress.  Fault actions and
\* early exits are not fair.
RoundProgress ==
    \/ RoundStart \/ FlyLoad \/ Recover \/ LsRemote \/ LandUnmark \/ FlyTick
    \/ FlyRemoveLandrun \/ LandFinish \/ LandLostUnclaim \/ LandLostRecover \/ Judge
    \/ Prescan \/ LandBehind \/ PickBatch \/ CandCreate \/ LandMark \/ LandPrep
    \/ (\E m \in Machines : LandExec(m)) \/ HcRun \/ Step0 \/ FlySave \/ AwaitStep

WorkerProgress(i) == WorkerStart(i) \/ WorkerPush(i) \/ WorkerWriteResult(i)

FairSpec == Spec /\ WF_vars(RoundProgress) /\ WF_vars(Tick)
                 /\ \A i \in Runs : WF_vars(WorkerProgress(i))

\* Defaults so base.cfg can run alone (MC.tla gives the multi-lane ones).
SingleLaneOf == [s \in Subs |-> CHOOSE l \in Lanes : TRUE]
FlatOrder == [s \in Subs |-> 1]
\* base.cfg only: ExternalPush is unbounded in base.
BaseConstraint == extCount <= 1

(***************************************************************************)
(* Invariants                                                              *)
(***************************************************************************)
TypeOK ==
    /\ baseVer \in Nat
    /\ landCount \in [Subs -> Nat]
    /\ queue \in [Lanes -> Subs \cup {NoSha}]
    /\ claim \in 0..MaxLaunch
    /\ hcLanded \subseteq Subs
    /\ mark \in [Subs -> {"none", "land", "super"}]
    /\ mergeFailed \subseteq Subs
    /\ cur.sha \in Subs \cup {NoSha}
    /\ cand \in BOOLEAN
    /\ landrun.cm \in 0..MaxLaunch
    /\ knob \in BOOLEAN
    /\ pc \in Pcs
    /\ tres \in Verdicts
    /\ \A i \in Runs : run[i].st \in States /\ run[i].res \in Results
    /\ nextCm \in 1..(MaxLaunch + 1)

\* --- standard safety (brief §5) ---
\* A submission enters the base history at most once (Q1).
NoDoubleLand == \A s \in Subs : landCount[s] <= 1

\* At most one run can push at a time: the push-capable run is the claim holder.
PushCapable(i) ==
    /\ run[i].alive /\ run[i].st = "verify"
    /\ (~UseClaimLease \/ claim = i)
    /\ (~UseQueueLease \/ queue[LaneOf[run[i].sha]] = run[i].sha)
SingleWriter == \A i, j \in Runs : (i # j /\ PushCapable(i)) => ~PushCapable(j)

\* What lands is the queued (audited) submission at push time (Q5 safety).
LandsOnlyAudited == ~unauditedLand

\* A submission in the base is never bounced; a bounced one never lands (Q2).
NoFalseBounce == \A s \in Subs : ~(s \in mergeFailed /\ landCount[s] >= 1)

\* done() only for submissions that are in the base (Q2).
NoFalseDone == \A s \in doneRec : landCount[s] >= 1

\* --- extension invariants (Scenarios) ---
\* Scenario 1: recover never discards cur while a claim of that batch can still push.
NoUnfencedDiscard == ~unfencedDiscard

\* Scenario 1 (safety form of DoneComplete): between rounds, a landed submission
\* that is not recorded done is still in the journal — otherwise nobody calls done().
DoneReachable ==
    pc = "idle" => \A s \in Subs : (landCount[s] >= 1 /\ s \notin doneRec) => cur.sha = s

\* Q5 contract: while a lane's submission is being landed, a NEW commit is refused.
MarkContract == ~contractBroken

\* --- structural ---
FlightHasJournal == landrun.cm # 0 => cur.sha # NoSha
ClaimHasRun == claim # 0 => run[claim].sha # NoSha

\* --- liveness (brief §5, Scenario 4 / Scenario 1) ---
FlightTerminates == [](landrun.cm # 0 => <>(landrun.cm = 0))
ClaimReleased == [](claim # 0 => <>(claim = 0))
DoneComplete == \A s \in Subs : [](landCount[s] >= 1 => <>(s \in doneRec))

=============================================================================
