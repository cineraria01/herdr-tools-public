# Modeling Brief: merger-land-fly (hc-merger 워커 착지 「착지 중 바퀴」)

대상 커밋 `100c0b5` (herdr-tools, 2026-12-01). 상세 근거는 `analysis-report.md`.

## 1. System Overview

- **System**: `cmd/hc-merger` — 병합 큐 병합기. 바퀴(round)마다 새 프로세스가 큐 맨 앞 묶음을 골라 기본 브랜치에 넣는다. 이번 대상은 워커 기계에 맡긴 착지를 바퀴 밖에서 기다리는 새 길(손잡이 `merger_land_async` 기본 1, `ee44af6`·`100c0b5`).
- **Language / scale**: Go. 직접 대상 약 1,400줄 — `landfly.go` 242 · `landon.go` 595 · `landrun.go` 169 · `judge.go` 510(recover·judge·jload·fin) · `round.go` round() · `landing.go` 48, 그리고 워커 쪽 `cmd/hc-lane/land.go`·`landpush.go`.
- **Category**: **A (Distributed / Message-Passing)**. 공유 상태가 원격 git 참조(원자 ref 갱신·lease)와 병합기 로컬 파일(cur·landrun)에 나뉘고, 병합기 프로세스는 어느 줄에서나 죽었다 다시 뜨며, 워커 실행과는 `hc run`/`hc exec`(실패·시간 넘김 가능)로만 닿는다. 위험의 중심은 crash 창·비원자 쓰기·외부 생존 판정이지 메모리 원자성이 아니다.
- **Protocol**: 한 번에 한 착지만 기본 브랜치를 바꿀 수 있게 하는 펜스 — 착지 차례 `refs/hc-merger/land/<base>`(부모 = 후보 커밋, 없을 때만 lease로 올림 `landon.go:443`) + 워커의 원자 push(기본 브랜치 fast-forward + 큐 표식 삭제 lease + 차례 삭제 lease `landon.go:452`, `meta.go:121-141`, `landpush.go:22-25`). 판정은 종료 코드보다 원격 증거 `refs/hc-landed/<제출 ID>`를 먼저 본다(`judge.go:41-88`, `:249-285`).
- **Deviation from reference (merger.md 「착지 중 바퀴」)**: 착지 중 상태를 디스크 파일 `landrun` 하나에 기대고(`landfly.go:94`), 판정 직전에 그 파일을 먼저 지운다(`landfly.go:165`). 착지 중 바퀴도 `prescan()`을 돌린다(`round.go:364`).
- **Concurrency model**: 상주 부모가 1분쯤마다 바퀴 일꾼 하나를 띄운다(`candidate.lock`으로 겹침 없음). 동시성은 병합기 바퀴 ↔ 워커 착지 실행(들) ↔ 레인 재제출 ↔ 관계없는 기본 브랜치 push 사이에 있다.

## 2. Scenarios

### Scenario 1: 펜스 없이 일지를 버리는 recover — 고아 착지 (HIGH)

**Mechanism**: landrun 없이 cur만 남은 바퀴의 `recover()`는 착지 차례를 지우거나 기다리지 않고 「증거 없음 → 처음부터 → fin」으로 일지를 버린다. 아직 살아 있는 워커 실행이 그 뒤 push에 성공하면 큐가 원자로 지워져 아무도 `done()`을 부르지 않는다.

**Evidence**:
- Historical: `718688c`·`f27bb72`(차례 lease 설계), `aeecb40`·`4f10122`·`767a5d1`(생존 판정이 실제와 어긋났던 고침 셋), `ee44af6`(landrun 도입). 감사 atpbq7h는 「일지 있음·landrun 없음 → recover → landPrep이 기다림」으로 보고 순서를 짚지 않았다.
- Code: `round.go:324` recover가 `landPrep`(`landon.go:235`, landGo 안)보다 먼저 돈다. recover는 차례를 보지 않는다(`judge.go:218-291`). `landon.go:361` 주석 「landPrep이 기다리거나 치운 뒤 recover」는 실제 순서와 반대. 대조: `landLost`는 unclaim 먼저 → recover(`landon.go:353-369`).
- 진입점: E1 `flySave` 쓰기 실패(`landfly.go:94-96`) · E2 `hc run` 뒤 `flySave` 전 crash(landStep 한 번 ≤40초, 재시작 SIGTERM은 곧 exit `main.go:144-152`) · E3 `flyLoad`가 `rev-parse` 일시 실패(rc≠1)도 「안 맞음」으로 읽어 기록을 지움(`landfly.go:113-121`) · E4 끊김 판정 뒤 landrun을 이미 지운 상태에서 unclaim 실패·crash(`landfly.go:165` → `landon.go:361`). 옛 동기 길도 E0(landAwait 도중 crash)·E4ⓑ로 같은 틈이 있다.

**Affected code paths**: `round()`, `flyLoad`, `flySave`, `flyTick`, `landLost`, `unclaim`, `recover`, `fin`, `landPrep`/`claimHeld`, `done`.

**Suggested modeling approach**:
- Variables: 원격 `claim`, `queue[q]`, `base`, `hcLanded[id]`; 로컬 `cur`, `landrun`, `candBranch`; 워커 실행 집합 `runs`(cm, phase ∈ {fetch, verify, pushed, done}, alive); 기록 `doneRec[q]`.
- Actions: 바퀴 단계를 쪼갠다 — `LaunchClaim`, `LaunchRun`, `FlySave`(성공/실패), `RoundStart`(FlyLoad 성공/버림 — 일시 실패 포함), `Recover`, `FlyTickRead`(run/miss/done), `RemoveLandrun`, `Unclaim`(성공/실패), `Judge`, `Fin`, `LandPrep`. 각 단계 사이 `MergerCrash`. 워커 `WorkerPush`(원자: base FF + 큐·차례 lease), `WorkerDie`.
- Granularity: landrun 지우기와 unclaim을 따로 둔다(E4가 그 사이).

**Priority**: High
**Rationale**: 새 길이 진입점을 셋(E1·E2·E3) 더했고 E3은 일시 git 실패만으로 열린다. 결과는 착지된 묶음의 일지·레인 알림·레인 표식 누락(정확성 아닌 기록 완전성). 고치는 구조(차례에서 flight 다시 세우기)가 안전을 깨지 않는지를 모델로 먼저 보는 값이 크다.

---

### Scenario 2: 한 번만 넣기 — 차례 lease와 큐 lease의 역할 (HIGH)

**Mechanism**: 재시작·끊김 선언·워커 귀환·다시 착지가 섞여도 한 묶음은 기본 브랜치에 최대 한 번, push할 수 있는 실행은 한 번에 하나여야 한다. 이를 지키는 것이 차례 lease(실행 사이)와 큐 lease(같은 묶음 재착지 사이) 두 겹이다.

**Evidence**:
- Historical: `718688c`(atp2f36 낮음 — 「차례를 지운 실행은 넣지 못함」을 실제 push로 확인하는 시험 없음), `f27bb72`.
- Code: 새 차례는 없을 때만(`landon.go:443`), 워커 시작 때 `got != cm`이면 착지 안 함(`landrun.go:71-74`), push 실패 뒤 lease 대조 종료 6(`landpush.go:96-111`), push 응답 잃음 → 「원격에 이미 있음」 0(`landpush.go:82-91`). `claimHeld`는 `at`+landWait를 넘으면 생존과 무관하게 unclaim(`landon.go:269-271`).

**Affected code paths**: `runRemote`, `landPrep`, `claimHeld`, `unclaim`, `landLost`, `flyTick`, 워커 `landRun`·`landPush`.

**Suggested modeling approach**: Scenario 1과 같은 모델에서 `NoDoubleLand`·`SingleWriter`를 검사하고, 큐 lease를 끈 변형(차례만)과 차례를 끈 변형(큐만)을 따로 돌려 각 겹이 무엇을 막는지 본다. 착지 스크립트 저장소는 「스크립트가 extra를 원자로 싣는다」를 가정으로 둔다.

**Priority**: High
**Rationale**: 사용자 결정(손잡이 기본 1 유지, 12-15 옛 길 삭제)의 핵심 안전 조건. 코드 읽기로는 지켜진다고 보지만 crash 지점이 많고, Scenario 1을 고칠 때(차례에서 이어받기) 이 성질을 깨기 쉽다.

---

### Scenario 3: 착지 중 바퀴의 큐 변경 — prescan이 넣는 중인 묶음을 가져감 (MEDIUM)

**Mechanism**: 착지 중 바퀴도 `prescan()`이 큐 전체를 훑고(`prescan.go:54`) 착지 중 묶음(`m.b`)을 빼지 않는다. 기준이 밖에서 움직이면 넣는 중인 제출을 반송(`fail`)하거나 풀이(`conflictTake`)로 넘기고 `m.B`를 덮는다(`prescan.go:99`).

**Evidence**:
- Historical: `feb0422`(착지 중 거둔 구성원 → `gone()`), `c651c42`/`c542ad8`(반송 push 거절 vs 응답 잃음 — 두 번 고침), `bd838f3`·`9427eeb`.
- Code / 실측(서브 분석, 임시 사본 장면 시험): 착지 도중 `refs/merge-failed/…-a`로 반송, 이어 워커 nostart 70 → `landLost`가 그 워커를 죽은 기계로 적음(`landon.go:354`). 알림은 원격과 맞는다 — `fail()`은 원자 lease push 뒤에만 사건을 쓰고(`result.go:293-320`), 착지 쪽은 `gone()`·종료 6(`judge.go:92-104`).

**Affected code paths**: `prescan`, `prescanOne`, `conflictTake`, `fail`, `judge`(gone·lr 6), `landLost`, `resolveTick`.

**Suggested modeling approach**: `Prescan(q)` 행동(기준 움직임이 있을 때만 활성)을 큐 lease로 워커 push와 다투게 하고, 사건 기록 `events[q]`를 두어 한 제출에 반송·착지 사건이 함께 나가지 않는지 본다. 풀이 resubmit(큐 SHA 갈아 끼움)도 한 행동으로.

**Priority**: Medium
**Rationale**: 옛 동기 길에는 없던 교차 창(새로 생김). 정확성은 lease가 지키는 것으로 보이나, 「착지 실패 = 기계 죽음」 오분류와 헛알림이 실측됐다.

---

### Scenario 4: 착지 중 상태의 끝남과 얼어붙음 (MEDIUM)

**Mechanism**: flight는 `flyTick`에 닿는 바퀴에서만 상한(`now−t0 > landWait`, 못 읽음 `landMiss×landPoll`)이 걸린다(`landfly.go:150-159`). `round()`가 flyTick 전에 끝나는 길(`round.go:309-356`)이 이어지면 얼어 있고, landrun이 버려진 뒤에는 상한이 `claimHeld`의 `at` 기준으로 옮겨 간다.

**Evidence**:
- Historical: `aeecb40`(not_found를 모름으로 읽어 착지 상한 3.6시간 대기), `ddd951b`(고아 기록이 바퀴를 끝없이 쉬게), `a3c6b3a`.
- Code: 일지 제출 기록을 못 읽으면 flyLoad·recover 모두 쉬고, 그 기록을 받는 fetch(`round.go:350`)는 recover(`:324`) 뒤라 스스로 풀리지 않음(옛 길과 같음). 손잡이를 중간에 바꿔도 flight는 끝까지(`landfly.go:18-19`).

**Suggested modeling approach**: `Tick`에 약한 공정성(바퀴가 flyTick까지 간다)을 두고 시계 `now`를 이산 단계로. `RoundEarlyExit`는 공정성 밖 행동으로 따로.

**Priority**: Medium
**Rationale**: 우선 질문 4. 모델 비용이 작고 Scenario 1 모델에 얹힌다.

---

### Scenario 5: 착지 중 추측의 부모 트리 가정 (LOW for MC — 테스트로)

**Mechanism**: `flyRow`는 맨 앞 자리에 후보 가지 트리(`f.ctree`)를 둔다(`landfly.go:218-223`). 쌓이지 않은 혼자 맨 앞은 후보 가지가 기준 위로 다시 얹은 것이 아니라 제출 원본이다(`round.go:440-443` — `stack()`은 `stackSolo() || len(m.b)>1`일 때만). 제출이 옛 기준 위면 ctree ≠ 착지 뒤 기준 트리라, 착지 전에 통과한 뒤 추측이 길 밖으로 지워지고 쓰일 수 없는 추측이 새로 지어진다.

**Evidence**: `100c0b5`(같은 가정이 착지 스크립트 저장소에서 틀렸던 고침). 서브 분석 실측: 동기 길 `verify|a verify|b fast|c` vs 비동기 길 `verify|a verify|b verify|c`. 안전은 트리 대조 두 겹이 지킨다(`cmd/hc-lane/landverified.go:32-52`, `.claude/herdr-verify.sh:22-29`, 통과 기록은 추측 일꾼만 씀 `specverify.go:286-300`).

**Priority**: Low (모델 검사 대상 아님 — §6.2 테스트)
**Rationale**: 우선 질문 3의 안전 부분은 코드로 닫혔고(아이디 + 트리 대조), 남은 것은 결정적 효율 퇴행이라 장면 시험이 맞다.

## 3. Modeling Recommendations

### 3.1 Model

| What | Why | How |
|---|---|---|
| 병합기 바퀴를 단계로 쪼개고 단계 사이 crash | Scenario 1·2·4 | `pc` 변수 + `MergerCrash`(로컬 파일은 남고 바퀴 상태는 사라짐) |
| 로컬 파일 cur·landrun·후보 가지의 쓰기/지우기, flySave 실패, flyLoad 버림(일시 실패 포함) | Scenario 1 E1·E3 | 각 쓰기를 성공/실패 두 행동으로 |
| 원격 참조: base·queue·claim·hcLanded·landingMark·mergeFailed | 모든 Scenario | 원자 다중 참조 갱신을 한 행동으로(`--atomic`) |
| 워커 실행 여럿(옛 실행 + 다시 띄운 실행), 죽음·귀환, 결과 파일, 터미널 생존 | Scenario 1·2 | `runs` 집합, `WorkerDie`, `ResultUnreadable` |
| 생존 판정(landStep: run/miss/done, landLive: idle/busy/unknown)의 거짓 값 | Scenario 1·2 (끊김 선언 뒤 귀환) | 판정은 비결정 — 실제 생존과 독립 |
| 레인 재제출(같은 커밋/새 커밋)과 착지 중 표식 | 우선 질문 5 | `Resubmit(l, s')` — 표식 조회 + 갈아 끼움 lease 원자 push |
| 관계없는 base push 한 번, prescan 반송/풀이 | Scenario 3 | `ExternalPush`, `Prescan(q)` |
| 손잡이 merger_land_async(0/1) 전환 | 우선 질문 4, 손잡이 0과 같은 판정 | 새 착지에만 쓰이는 상수/변수, 0이면 `AwaitInRound`(한 바퀴 안 루프) |

### 3.2 Do Not Model

| What | Why |
|---|---|
| 추측 스케줄러(specPick·기계 고르기·나눔·범인 가리기·미리 줄) | 지침 범위 밖. 추측은 `specRecord(parentTree, group)` 기호 값 하나로 충분 |
| 추측 소비의 트리 대조 | 코드로 닫힘(landverified.go·herdr-verify.sh); 효율 퇴행은 §6.2 테스트 |
| 검증 스크립트 내용, rerere, rebase 충돌 판정 | 충돌 여부는 비결정 입력으로 |
| 병합기 기계 착지 runLocal(손잡이 0 대비 외) | 지침 범위 밖, 바퀴 안 동기 |
| hc-fill 큐·다시 맞춤, PR 머리, 상태 한 장(state.json), 로그 끝 붙이기 | 정확성 무관 |
| 일지 글 문구 차이(vw.id·쌓임 꼬리표·ls0) | 코드 리뷰(§6.3) |
| 한국어 로캘 `missingRe` | 범위 밖 문자열 판독 |

## 4. Proposed Extensions

| Extension | Variables | Purpose | Scenario |
|---|---|---|---|
| RoundPhases | `pc`, `cur`, `landrun`, `cand` | 바퀴 단계와 crash 창 | 1, 4 |
| ClaimFence | `claim`, `runs[r].cm` | 실행 사이 펜스, unclaim 성공/실패 | 1, 2 |
| QueueLease | `queue`, `base`, `hcLanded` | 원자 착지 push와 반송·재제출 경합 | 2, 3 |
| LivenessOracle | `runs[r].alive`, `reach` | 거짓 끊김 선언·귀환 | 1, 2 |
| Records | `doneRec`, `events` | 일지 「착지」 줄·레인 사건 | 1, 3 |
| Marks | `landingMark` | 재제출 계약(안내) | 질문 5 |
| PrescanOverlap | `extMoved` | 착지 중 바퀴의 prescan | 3 |

## 5. Proposed Invariants

| Invariant | Type | Description | Targets |
|---|---|---|---|
| NoDoubleLand | Safety | 한 큐 항목(제출 SHA)이 base 이력에 두 번 들어가지 않음 | Scenario 2, 우선 질문 1 |
| SingleWriter | Safety | `claim = r.cm`인 살아 있는 실행은 최대 하나, 그리고 push 가능한 실행은 claim 소유 실행뿐 | Scenario 2 |
| LandsOnlyAudited | Safety | base에 들어간 제출 SHA = 그 push 순간 큐에 있던 SHA(재제출 커밋이 대신 들어가지 않음) | 우선 질문 5 |
| NoFalseBounce | Safety | base에 든 제출에 반송 사건(`events[q]=bounced`)이나 `mergeFailed[q]`가 없음 | Scenario 3, 우선 질문 2 |
| NoFalseDone | Safety | `doneRec[q]`이면 그 제출이 base에 있음 | 우선 질문 2 |
| NoUnfencedDiscard | Safety | cur를 「처음부터」로 지우는 순간 그 묶음의 claim이 없거나 claim 실행이 죽었음 | Scenario 1 (위반 예상) |
| DoneComplete | Liveness | base에 든 묶음은 언젠가 `doneRec` | Scenario 1 (위반 예상) |
| FlightTerminates | Liveness (WF on Tick) | landrun은 t0+landWait 안에 사라지고 claim은 at+landWait 안에 풀림 | Scenario 4 |
| SameVerdictKnob | Safety (refinement 선택) | 같은 사건 순서에 손잡이 0/1의 판정 갈래가 같음 | 추가 탐색 |

## 6. Findings Pending Verification

### 6.1 Model-Checkable

| ID | Description | Expected invariant violation | Scenario |
|---|---|---|---|
| MC-1 | landrun을 잃은 고아 착지(E1 flySave 실패 · E2 띄움~flySave crash · E3 flyLoad의 일시 rev-parse 실패 · E4 landrun 지운 뒤 unclaim 실패/crash)에서 recover가 펜스 없이 일지를 버린 뒤, 살아 있는 실행이 push에 성공하면 그 묶음이 완료 기록 없이 base에 남는가? 가장 짧은 반례는 어느 진입점인가? | NoUnfencedDiscard, DoneComplete | 1 |
| MC-2 | 고치는 길로 「cur + 부모=후보인 claim이 있으면 recover가 버리지 않고 flight를 다시 세움(claim 커밋의 machine·at·path로)」을 넣으면 DoneComplete가 서면서 NoDoubleLand·SingleWriter가 지켜지는가 — 특히 이어받은 flight와 landPrep의 unclaim, 끊김 선언 뒤 귀환한 워커가 겹칠 때? 「landrun 지우기를 unclaim 성공 뒤로」만으로 E4가 닫히는가? | NoDoubleLand, SingleWriter, DoneComplete | 1, 2 |
| MC-3 | 병합기 재시작 ≤1, 워커 죽음 ≤1, 거짓 끊김 선언 뒤 귀환, 다시 착지가 섞일 때 차례 lease만으로 SingleWriter가 서는가, NoDoubleLand가 큐 lease에 기대는 순서는 무엇인가(claimHeld의 at+landWait 시간 unclaim 포함)? | NoDoubleLand, SingleWriter | 2 |
| MC-4 | 착지 중 바퀴의 prescan 반송·풀이 resubmit이 워커 착지 push·judge(gone·lr 6)와 겹칠 때, 한 제출에 반송과 착지가 함께 기록되거나 base에 든 제출이 반송으로 남는 순서가 있는가? | NoFalseBounce, NoFalseDone | 3 |
| MC-5 | 재제출(새 커밋)이 착지 중 표식 깜박임 창(landMark 실패, 고아 착지의 unmark→mark 사이)에 받아질 때 감사받지 않은 커밋이 base에 들어갈 수 있는가? | LandsOnlyAudited | 질문 5 |
| MC-6 | flyTick에 닿는 바퀴가 공정하게 오면 모든 flight가 상한 안에 끝나고 claim이 풀리는가; 손잡이를 착지 중에 0으로 바꾸거나 landrun·cur가 어긋난 상태에서도? | FlightTerminates | 4 |

### 6.2 Test-Verifiable

| ID | Description | Suggested test approach |
|---|---|---|
| T-1 | 쌓이지 않은 혼자 맨 앞(제출이 옛 기준 위)의 착지 중 바퀴가 착지 전에 통과한 뒤 추측과 verified 기록을 지우고 쓰일 수 없는 추측을 새로 띄움(`landfly.go:218-223`, `round.go:440-443`) — 손잡이 0보다 퇴행 | `landawait_test.go` 장면: 맨 앞 b·c 모두 옛 기준 위 제출, 동기/비동기 착지 로그 `fast|c` vs `verify|c` 비교 |
| T-2 | 착지 중 바퀴 prescan이 기준 움직임 뒤 착지 중 묶음 구성원을 반송하고, 이어지는 착지 실패를 기계 죽음(`landDeadAdd`)으로 셈, 사건 글 「차례 전」 | 장면 시험: 착지 붙잡기 → 바깥 push → 바퀴 → `refs/merge-failed`·`landdead` 확인 |
| T-3 | `flyLoad`가 `rev-parse` 일시 실패(rc≠1)를 「안 맞음」으로 읽어 landrun을 지움(`landfly.go:113-121`) | git 실패 주입(가짜 git 래퍼) 뒤 landrun 남는지 |
| T-4 | 고아 착지 성공 뒤 `done()` 누락(MC-1의 결정적 재현) | flySave 실패 주입 → 다음 바퀴 → 워커 push → 일지 「착지」 줄·outbox 없음 확인 |
| T-5 | `TestLandFlyOrderTable`의 「쉼 × 병합기 재시작」 칸 시험 없음(감사 atpbq7h 낮음 3) | 칸 추가 |

### 6.3 Code-Review-Only

| ID | Description | Suggested action |
|---|---|---|
| CR-1 | `landon.go:361` 주석 「landPrep이 기다리거나 치운 뒤 recover」가 `round.go:324` 실제 순서와 반대 | 주석 또는 순서 수정(MC-2 결과에 따라) |
| CR-2 | `landMark` 실패(`landing.go:23-25`) 뒤 착지 중 바퀴가 표식을 다시 올리지 않음 — 착지 내내 새 커밋 재제출이 받아짐 | 착지 중 바퀴에서 표식 없으면 다시 올리기 검토 |
| CR-3 | 착지 중 바퀴 prescan이 `m.B`를 덮음(`prescan.go:99`) → `landBehind`의 btree·flyRow 아이디가 바뀜 | prescan을 착지 중 묶음·m.B와 분리 |
| CR-4 | `flyTick`이 `vw.id`·`vw.mach`·`m.stk`·ls0을 되살리지 않아 일지 글(검증 건너뜀·쌓임 꼬리표·착지 시작 시각)이 손잡이 0과 다름 | landrun에 vw 칸 추가 또는 판정 전 queue() |
| CR-5 | `deadJournal`에 specFly 칸 없음 — 착지 중 맨 앞 추측 일꾼 죽음이 「모름 — 그 자리의 모름 길」로 적힘(`specdead.go:216-226`) | 칸 추가 |
| CR-6 | 설계 표 「착지 중 × 기준 움직임」(prescan이 가져감), 「착지 끝 통과」·「기계 죽음」(혼자 맨 앞 조건부), 「착지 중이면서 풀이 중」 겹침 없음; landfly.go 머리말 「기준 위에 얹은 후보 가지 끝」은 혼자 맨 앞에 틀림 | 문서 고침 |
| CR-7 | 일지 제출 기록 객체가 없으면 recover·flyLoad가 쉬기만 하고 받는 fetch(`round.go:350`)는 그 뒤 — 스스로 안 풀림(옛 길과 같음) | fetch를 recover 앞으로 |
| CR-8 | 착지 터미널 `--rm`(`landon.go:457`)으로 끊긴 실행의 signal·reason이 남지 않음(감사 atp2sd0 제안 미반영) | 읽은 뒤 `hc rm` |
| CR-9 | 한국어 로캘 bash의 「명령을 찾을 수 없음」을 `missingRe`(`landrun.go:136`)가 못 읽어 nocmd 명령이 `?`; `TestLandOnWorkerSetupNoCmd`가 이 맥에서 실패 | 정규식에 로캘 꼴 추가 또는 `LC_ALL=C` |

## 7. Reference Pointers

- 상세 근거: `analysis-report.md`(같은 폴더).
- 핵심 소스: `cmd/hc-merger/landfly.go:42-242`, `landon.go:235-312`(landPrep·claimHeld·unclaim), `:316-369`(landExec·landLost), `:429-490`(runRemote·landFinish), `:511-575`(landAwait·landStep·landParse), `landrun.go:22-120`, `judge.go:22-160`(judge), `:218-291`(recover), `:295-334`(jload), `round.go:304-368`, `:430-479`, `landing.go`, `prescan.go:38-120`, `result.go:112-198`(done)·`:262-328`(fail), `meta.go:121-141`(exbuild), `cmd/hc-lane/landpush.go:14-120`, `cmd/hc-lane/landverified.go:32-52`, `internal/landing/landing.go`.
- 설계: `docs/hc-lane/merger.md` 「착지 중 바퀴」(상태 × 사건 표). 시험: `cmd/hc-merger/landawait_test.go`(`TestLandFly*` 9개 통과 확인).
- 이력(근거로만, 모델 대상 아님): `ee44af6`·`100c0b5`(landfly), `718688c`·`aeecb40`·`4f10122`·`767a5d1`(워커 착지 끊김), `bd838f3`·`9427eeb`(착지 중 표식), `feb0422`·`c651c42`·`c542ad8`(착지 중 큐 변경·반송 판독), `dc08d60`·`ddd951b`·`123ace3`(모름 판독·고아 기록). 감사 atp2f36·atp2sd0·atpbq7h·atpbtnv. 이슈 0건, 관련 열린 PR 없음.
- 사고: 2026-11-30 18:02–19:00 한 워커 착지 58분 동안 뒤 제출 여섯이 추측을 못 받음(이 길이 생긴 까닭).
