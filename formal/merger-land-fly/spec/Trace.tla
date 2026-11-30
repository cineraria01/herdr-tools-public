------------------------------ MODULE Trace ------------------------------
(***************************************************************************)
(* Trace validation for base (hc-merger worker-landing flight).            *)
(*                                                                         *)
(* Category A: one linear NDJSON trace merged by the harness from          *)
(*   - the merger round worker (nid "merger") — one event per base action, *)
(*   - worker landing runs (nid "run:<i>") — WorkerStart/Push/...,         *)
(*   - the harness environment (nid "env") — ExternalPush, Partition,      *)
(*     WorkerDie, KnobFlip, LaneLookup/LanePush.                           *)
(* Every event carries a post-state snapshot (instrumentation-spec.md §1)  *)
(* and `now` (pre-state clock, seconds since test start + 1).              *)
(* Tick is the only silent action and may only advance `now` up to the     *)
(* next event's clock.                                                     *)
(***************************************************************************)
EXTENDS base, Json, IOUtils, Sequences, TLC

\* ---------------------------------------------------------------- loading
JsonFile ==
    IF "JSON" \in DOMAIN IOEnv THEN IOEnv.JSON
    ELSE "../traces/trace.ndjson"

TraceLog == TLCEval(
    LET all == ndJsonDeserialize(JsonFile)
    IN SelectSeq(all, LAMBDA x : /\ "tag" \in DOMAIN x
                                 /\ x.tag = "trace"
                                 /\ "event" \in DOMAIN x))

ASSUME Len(TraceLog) > 0

VARIABLE l
traceVars == <<l>>

logline == TraceLog[l]
E == logline.event
S == E.state

\* ------------------------------------------------- constants from the trace
\* Same naming as MC: a, a2 on lane l1 (a2 = re-submitted NEW commit), b on l2.
TraceLaneOf == [s \in Subs |-> IF s = "b" THEN "l2" ELSE "l1"]
TraceOrder == [s \in Subs |-> IF s = "a" THEN 1 ELSE IF s = "b" THEN 2 ELSE 3]
TraceInitQueued ==
    TLCEval({TraceLog[1].event.state.queue[x] : x \in DOMAIN TraceLog[1].event.state.queue} \ {NoSha})

ToSet(q) == {q[k] : k \in DOMAIN q}

\* ------------------------------------------------------- event predicates
IsEvent(n) ==
    /\ l <= Len(TraceLog)
    /\ E.name = n
    /\ now = S.now               \* the action happens at the recorded clock

\* ------------------------------------------------- post-state validation
\* Remote refs (harness reads the bare origin after the event, exact).
ValidateRemote ==
    /\ baseVer' = S.baseVer
    /\ landCount' = [s \in Subs |-> S.landCount[s]]
    /\ queue' = [x \in Lanes |-> S.queue[x]]
    /\ claim' = S.claim
    /\ hcLanded' = ToSet(S.hcLanded)
    /\ mark' = [s \in Subs |-> S.mark[s]]
    /\ mergeFailed' = ToSet(S.mergeFailed)

\* Merger-local files (exact).
ValidateLocal ==
    /\ cur'.sha = S.cur
    /\ cand' = S.cand
    /\ landrun'.cm = S.landrun.cm
    /\ landrun'.t0 = S.landrun.t0
    /\ landrun'.miss = S.landrun.miss
    /\ knob' = S.knob

\* Merger round step: plus next step label and verdict.
ValidateMerger ==
    /\ ValidateRemote /\ ValidateLocal
    /\ pc' = S.pc
    /\ tres' = S.tres
    /\ rcm' = S.rcm

\* Worker run i: its own fields plus remote refs.
ValidateRun(i) ==
    /\ ValidateRemote
    /\ run'[i].st = S.run.st
    /\ run'[i].res = S.run.res
    /\ run'[i].alive = S.run.alive

Step == l' = l + 1

\* ------------------------------------------------------- merger wrappers
TRoundStart       == IsEvent("RoundStart")       /\ RoundStart       /\ ValidateMerger /\ Step
TFlyLoad          == IsEvent("FlyLoad")          /\ FlyLoad          /\ ValidateMerger /\ Step
TFlyLoadFlake     == IsEvent("FlyLoadFlake")     /\ FlyLoadFlake     /\ ValidateMerger /\ Step
TRecover          == IsEvent("Recover")          /\ Recover          /\ ValidateMerger /\ Step
TLsRemote         == IsEvent("LsRemote")         /\ LsRemote         /\ ValidateMerger /\ Step
TRoundFlake       == IsEvent("RoundFlake")       /\ RoundFlake       /\ ValidateMerger /\ Step
TLandUnmark       == IsEvent("LandUnmark")       /\ LandUnmark       /\ ValidateMerger /\ Step
TFlyTick          == IsEvent("FlyTick")          /\ FlyTick          /\ ValidateMerger /\ Step
TFlyTickSaveFail  == IsEvent("FlyTickSaveFail")  /\ FlyTickSaveFail  /\ ValidateMerger /\ Step
TFlyRemoveLandrun == IsEvent("FlyRemoveLandrun") /\ FlyRemoveLandrun /\ ValidateMerger /\ Step
TLandFinish       == IsEvent("LandFinish")       /\ LandFinish       /\ ValidateMerger /\ Step
TLandFinishUnclaimFail == IsEvent("LandFinishUnclaimFail") /\ LandFinishUnclaimFail /\ ValidateMerger /\ Step
TLandLostUnclaim  == IsEvent("LandLostUnclaim")  /\ LandLostUnclaim  /\ ValidateMerger /\ Step
TLandLostUnclaimFail == IsEvent("LandLostUnclaimFail") /\ LandLostUnclaimFail /\ ValidateMerger /\ Step
TLandLostRecover  == IsEvent("LandLostRecover")  /\ LandLostRecover  /\ ValidateMerger /\ Step
TJudge            == IsEvent("Judge")            /\ Judge            /\ ValidateMerger
                     /\ doneRec' = ToSet(S.doneRec) /\ Step
TJudgeFlake       == IsEvent("JudgeFlake")       /\ JudgeFlake       /\ ValidateMerger /\ Step
TPrescan          == IsEvent("Prescan")          /\ Prescan          /\ ValidateMerger /\ Step
TPrescanBounce    == IsEvent("PrescanBounce")    /\ PrescanBounce(E.args.sub) /\ ValidateMerger /\ Step
TLandBehind       == IsEvent("LandBehind")       /\ LandBehind       /\ ValidateMerger /\ Step
TPickBatch        == IsEvent("PickBatch")        /\ PickBatch        /\ ValidateMerger /\ Step
TCandCreate       == IsEvent("CandCreate")       /\ CandCreate       /\ ValidateMerger /\ Step
TLandMark         == IsEvent("LandMark")         /\ LandMark         /\ ValidateMerger /\ Step
TLandMarkFail     == IsEvent("LandMarkFail")     /\ LandMarkFail     /\ ValidateMerger /\ Step
TLandPrep         == IsEvent("LandPrep")         /\ LandPrep         /\ ValidateMerger /\ Step
TLandPrepUnclaimFail == IsEvent("LandPrepUnclaimFail") /\ LandPrepUnclaimFail /\ ValidateMerger /\ Step
TLandExec         == IsEvent("LandExec")         /\ LandExec(E.args.mach) /\ ValidateMerger /\ Step
THcRun            == IsEvent("HcRun")            /\ HcRun            /\ ValidateMerger /\ Step
THcRunFail        == IsEvent("HcRunFail")        /\ HcRunFail(E.args.started) /\ ValidateMerger /\ Step
TStep0            == IsEvent("Step0")            /\ Step0            /\ ValidateMerger /\ Step
TFlySave          == IsEvent("FlySave")          /\ FlySave          /\ ValidateMerger /\ Step
TFlySaveFail      == IsEvent("FlySaveFail")      /\ FlySaveFail      /\ ValidateMerger /\ Step
TAwaitStep        == IsEvent("AwaitStep")        /\ AwaitStep        /\ ValidateMerger /\ Step
TMergerCrash      == IsEvent("MergerCrash")      /\ MergerCrash      /\ ValidateMerger /\ Step
TKnobFlip         == IsEvent("KnobFlip")         /\ KnobFlip         /\ ValidateMerger /\ Step

\* Recover / LandLostRecover also write doneRec: validate it there too.
TRecoverD         == TRecover         /\ doneRec' = ToSet(S.doneRec)
TLandLostRecoverD == TLandLostRecover /\ doneRec' = ToSet(S.doneRec)

\* ------------------------------------------------------- worker wrappers
TWorkerStart(i)       == IsEvent("WorkerStart")       /\ i = E.args.run /\ WorkerStart(i)       /\ ValidateRun(i) /\ Step
TWorkerVerifyFail(i)  == IsEvent("WorkerVerifyFail")  /\ i = E.args.run /\ WorkerVerifyFail(i)  /\ ValidateRun(i) /\ Step
TWorkerPush(i)        == IsEvent("WorkerPush")        /\ i = E.args.run /\ WorkerPush(i)        /\ ValidateRun(i) /\ Step
TWorkerWriteResult(i) == IsEvent("WorkerWriteResult") /\ i = E.args.run /\ WorkerWriteResult(i) /\ ValidateRun(i) /\ Step
TWorkerDie(i)         == IsEvent("WorkerDie")         /\ i = E.args.run /\ WorkerDie(i, E.args.killed) /\ ValidateRun(i) /\ Step

\* ---------------------------------------------------- environment wrappers
TPartition      == IsEvent("Partition")    /\ Partition(E.args.mach) /\ reach'[E.args.mach] = E.args.reach /\ Step
TExternalPush   == IsEvent("ExternalPush") /\ ExternalPush /\ ValidateRemote /\ Step
TLaneLookup     == IsEvent("LaneLookup")   /\ LaneLookup(E.args.lane, E.args.new)
                   /\ look'[E.args.lane].mk = E.args.seenMark /\ Step
TLanePush       == IsEvent("LanePush")     /\ LanePush(E.args.lane) /\ ValidateRemote /\ Step

\* ---------------------------------------------------------------- silent
\* Clock advance only, never past the next event's clock.
SilentTick ==
    /\ l <= Len(TraceLog)
    /\ now < S.now
    /\ Tick
    /\ UNCHANGED l

\* ------------------------------------------------------------------ spec
TraceInit == Init /\ l = 1

TraceNext ==
    \/ TRoundStart \/ TFlyLoad \/ TFlyLoadFlake \/ TRecoverD \/ TLsRemote \/ TRoundFlake
    \/ TLandUnmark \/ TFlyTick \/ TFlyTickSaveFail \/ TFlyRemoveLandrun
    \/ TLandFinish \/ TLandFinishUnclaimFail \/ TLandLostUnclaim \/ TLandLostUnclaimFail
    \/ TLandLostRecoverD \/ TJudge \/ TJudgeFlake \/ TPrescan \/ TPrescanBounce
    \/ TLandBehind \/ TPickBatch \/ TCandCreate \/ TLandMark \/ TLandMarkFail
    \/ TLandPrep \/ TLandPrepUnclaimFail \/ TLandExec \/ THcRun \/ THcRunFail
    \/ TStep0 \/ TFlySave \/ TFlySaveFail \/ TAwaitStep \/ TMergerCrash \/ TKnobFlip
    \/ \E i \in Runs : TWorkerStart(i) \/ TWorkerVerifyFail(i) \/ TWorkerPush(i)
                       \/ TWorkerWriteResult(i) \/ TWorkerDie(i)
    \/ TPartition \/ TExternalPush \/ TLaneLookup \/ TLanePush
    \/ SilentTick

TraceSpec == TraceInit /\ [][TraceNext]_<<l, vars>> /\ WF_<<l, vars>>(TraceNext)

TraceView == <<vars, l>>

TraceMatched == <>(l > Len(TraceLog))

TraceAlias ==
    [ l |-> l, event |-> IF l <= Len(TraceLog) THEN E.name ELSE "END",
      pc |-> pc, cur |-> cur, landrun |-> landrun, claim |-> claim, queue |-> queue,
      run |-> run, now |-> now, tres |-> tres ]

=============================================================================
