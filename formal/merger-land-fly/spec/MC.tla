------------------------------- MODULE MC -------------------------------
(***************************************************************************)
(* Model checking wrapper for base (hc-merger worker-landing flight).      *)
(*                                                                         *)
(* Counter-bounded (they INTRODUCE non-determinism / faults):              *)
(*   crash   MergerCrash                       (merger restart, any step)  *)
(*   flake   FlyLoadFlake, RoundFlake, JudgeFlake (transient git failure)  *)
(*   save    FlySaveFail, FlyTickSaveFail       (landrun write fails, E1)  *)
(*   unclaim LandFinishUnclaimFail, LandLostUnclaimFail,                   *)
(*           LandPrepUnclaimFail                (unclaim ls-remote/push)   *)
(*   hcrun   HcRunFail                          (hc run reports failure)   *)
(*   mark    LandMarkFail                       (landing mark push fails)  *)
(*   die     WorkerDie                          (worker machine/process)   *)
(*   part    Partition                          (hc exec unreachable)      *)
(*   ext     ExternalPush                       (unrelated base move)      *)
(*   bounce  PrescanBounce                      (prescan finds a conflict) *)
(*   knob    KnobFlip                           (merger_land_async flips)  *)
(*   vfail   WorkerVerifyFail                   (verification fails)       *)
(*   Tick is bounded by MaxTime in base; resubmissions by `fresh`.         *)
(*                                                                         *)
(* Unbounded (reactive): every other merger round step and worker step.    *)
(***************************************************************************)
EXTENDS base

CONSTANTS
    MaxCrash, MaxFlake, MaxSaveFail, MaxUnclaimFail, MaxHcRunFail, MaxMarkFail,
    MaxDie, MaxPartition, MaxExt, MaxBounce, MaxKnobFlip, MaxVerifyFail,
    LiveGuard        \* TRUE only for liveness cfgs: launch only if the flight can time out before MaxTime

VARIABLE fc
faultVars == <<fc>>
mcVars == <<vars, fc>>

Inc(k) == fc' = [fc EXCEPT ![k] = @ + 1]
Ok(k, lim) == fc[k] < lim

\* ---------------- bounded fault wrappers ----------------
MCMergerCrash == Ok("crash", MaxCrash) /\ MergerCrash /\ Inc("crash")
MCFlyLoadFlake == Ok("flake", MaxFlake) /\ FlyLoadFlake /\ Inc("flake")
MCRoundFlake == Ok("flake", MaxFlake) /\ RoundFlake /\ Inc("flake")
MCJudgeFlake == Ok("flake", MaxFlake) /\ JudgeFlake /\ Inc("flake")
MCFlySaveFail == Ok("save", MaxSaveFail) /\ FlySaveFail /\ Inc("save")
MCFlyTickSaveFail == Ok("save", MaxSaveFail) /\ FlyTickSaveFail /\ Inc("save")
MCLandFinishUnclaimFail == Ok("unclaim", MaxUnclaimFail) /\ LandFinishUnclaimFail /\ Inc("unclaim")
MCLandLostUnclaimFail == Ok("unclaim", MaxUnclaimFail) /\ LandLostUnclaimFail /\ Inc("unclaim")
MCLandPrepUnclaimFail == Ok("unclaim", MaxUnclaimFail) /\ LandPrepUnclaimFail /\ Inc("unclaim")
MCHcRunFail(st) == Ok("hcrun", MaxHcRunFail) /\ HcRunFail(st) /\ Inc("hcrun")
MCLandMarkFail == Ok("mark", MaxMarkFail) /\ LandMarkFail /\ Inc("mark")
MCWorkerDie(i, w) == Ok("die", MaxDie) /\ WorkerDie(i, w) /\ Inc("die")
MCPartition(m) == Ok("part", MaxPartition) /\ Partition(m) /\ Inc("part")
MCExternalPush == Ok("ext", MaxExt) /\ ExternalPush /\ Inc("ext")
MCPrescanBounce(s) == Ok("bounce", MaxBounce) /\ PrescanBounce(s) /\ Inc("bounce")
MCKnobFlip == Ok("knob", MaxKnobFlip) /\ KnobFlip /\ Inc("knob")
MCWorkerVerifyFail(i) == Ok("vfail", MaxVerifyFail) /\ WorkerVerifyFail(i) /\ Inc("vfail")

\* Liveness cfgs only: a landing launched too close to MaxTime could never reach its
\* landWait bound because the bounded clock stops.  Not a fault bound — a horizon guard.
MCLandExec(m) ==
    /\ (~LiveGuard \/ now + LandWait + MissWin + 2 <= MaxTime)
    /\ LandExec(m)

\* Liveness cfgs only: the launch steps (claim push .. flySave) take one landStep
\* (<= 40 s, O:580) in reality — far below landWait — so the clock does not move
\* between LandExec and FlySave; otherwise t0 (flySave time) could slide past MaxTime.
MCTick ==
    /\ (~LiveGuard \/ pc \notin {"launch", "step0", "save"})
    /\ Tick

\* ---------------- unbounded reactive steps ----------------
MCRound ==
    \/ RoundStart \/ FlyLoad \/ Recover \/ LsRemote \/ LandUnmark \/ FlyTick
    \/ FlyRemoveLandrun \/ LandFinish \/ LandLostUnclaim \/ LandLostRecover \/ Judge
    \/ Prescan \/ LandBehind \/ PickBatch \/ CandCreate \/ LandMark \/ LandPrep
    \/ (\E m \in Machines : MCLandExec(m)) \/ HcRun \/ Step0 \/ FlySave \/ AwaitStep

MCWorkerStep(i) == WorkerStart(i) \/ WorkerPush(i) \/ WorkerWriteResult(i)

MCEnv ==
    \/ MCTick
    \/ \E l \in Lanes : \E n \in Subs : LaneLookup(l, n)
    \/ \E l \in Lanes : LanePush(l)

MCFaults ==
    \/ MCMergerCrash \/ MCFlyLoadFlake \/ MCRoundFlake \/ MCJudgeFlake
    \/ MCFlySaveFail \/ MCFlyTickSaveFail
    \/ MCLandFinishUnclaimFail \/ MCLandLostUnclaimFail \/ MCLandPrepUnclaimFail
    \/ MCHcRunFail(TRUE) \/ MCHcRunFail(FALSE) \/ MCLandMarkFail
    \/ \E i \in Runs : \E w \in BOOLEAN : MCWorkerDie(i, w)
    \/ \E m \in Machines : MCPartition(m)
    \/ MCExternalPush
    \/ \E s \in Subs : MCPrescanBounce(s)
    \/ MCKnobFlip
    \/ \E i \in Runs : MCWorkerVerifyFail(i)

MCInit ==
    /\ Init
    /\ fc = [k \in {"crash", "flake", "save", "unclaim", "hcrun", "mark", "die", "part",
                    "ext", "bounce", "knob", "vfail"} |-> 0]

MCNext ==
    \/ (MCRound \/ (\E i \in Runs : MCWorkerStep(i)) \/ MCEnv) /\ UNCHANGED fc
    \/ MCFaults

MCSpec == MCInit /\ [][MCNext]_mcVars

MCFairSpec ==
    /\ MCSpec
    /\ WF_mcVars(MCRound /\ UNCHANGED fc)
    /\ WF_mcVars(MCTick /\ UNCHANGED fc)
    /\ \A i \in Runs : WF_mcVars(MCWorkerStep(i) /\ UNCHANGED fc)

\* ---------------- symmetry / view ----------------
MachineSym == Permutations(Machines)
\* Counters excluded from the view (spec-validation runs only; hunt cfgs keep them).
MCView == vars

\* ---------------- bounded-horizon liveness (liveness cfgs) ----------------
\* The clock stops at MaxTime, so a flight whose landWait bound (now - t0 > LandWait,
\* F:157-159) or a claim whose claimHeld bound (now - at > LandWait, O:269-271) lies
\* beyond MaxTime can never be resolved by the model — not a property of the code.
\* These forms only require termination when the bound fits inside the horizon.
FlightTerminatesH ==
    [](landrun.cm # 0 /\ landrun.t0 + LandWait + 1 <= MaxTime => <>(landrun.cm = 0))
\* A claim held by a still-pending flight is released only through that flight
\* (landFinish / landLost), so its flight bound must fit too (t0 = flySave time >= at).
ClaimReleasedH ==
    [](/\ claim # 0 /\ run[claim].at + LandWait + 1 <= MaxTime
       /\ (landrun.cm = 0 \/ landrun.t0 + LandWait + 1 <= MaxTime)
       => <>(claim = 0))

\* ---------------- model values for cfgs ----------------
\* a and a2 belong to lane l1 (a2 = a NEW commit re-submitted for l1), b to lane l2.
\* Queue order: a (oldest) < b < a2 (a re-submission gets a fresh <UTC seconds> name).
MCLaneOf == [s \in Subs |-> IF s = "b" THEN "l2" ELSE "l1"]
MCOrder == [s \in Subs |-> IF s = "a" THEN 1 ELSE IF s = "b" THEN 2 ELSE 3]
MCInitQueued == Subs \ {"a2"}

\* ---------------- invariants re-exported for cfgs ----------------
MCTypeOK == TypeOK /\ fc \in [DOMAIN fc -> Nat]

=============================================================================
