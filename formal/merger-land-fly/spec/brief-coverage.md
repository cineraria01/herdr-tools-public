# Brief Coverage — merger-land-fly

브리프 `modeling-brief.md` §2 / §5 / §6.1 과 대상 지침(guidance) 우선 질문 Q1~Q5가 스펙·cfg 어디에 걸리는지. cfg 칸은 실제 cfg 파일을 읽고 채웠다.
모든 hunt cfg 공통: `SPECIFICATION MCSpec`(liveness 둘은 `MCFairSpec`), `Subs={"a"}`·`Lanes={"l1"}`·`Machines={"w1"}`·`MaxLaunch=2`·`LandWait=2`·`MissWin=1`·`MaxTime=4` 가 기본이고 아래 「한도」 칸이 다른 것만 적는다. 고장 한도는 0이 기본.

## 1. Scenarios (brief §2)

| Scenario | 대상 hunt cfg | 고장 한도(0 아닌 것) | 비고 |
|---|---|---|---|
| S1 펜스 없는 recover — 고아 착지 | `mc_hunt_s1_orphan.cfg`(진입점 모두), `mc_hunt_s1_e1.cfg`·`_e2`·`_e3`·`_e4`(진입점 하나씩), `mc_hunt_s1_live.cfg`(DoneComplete 활성형) | orphan: crash 1·flake 1·save 1·unclaim 1·part 1 / e1: save 1 / e2: crash 1·knob 1 / e3: flake 1 / e4: part 2·unclaim 1 / live: save 1 | 행동: `FlySaveFail`(E1), `MergerCrash` at pc `step0`/`save`/`await`(E2·E0), `FlyLoadFlake`(E3), `FlyRemoveLandrun`→`LandLostUnclaimFail`(E4ⓑ), crash at `finish`/`lostUnclaim`(E4ⓐ — orphan cfg). `Recover` 가 `round.go:324` 순서대로 `LandPrep` 보다 먼저 돈다 |
| S1 고침(MC-2) | `mc_hunt_s1_fix.cfg`(FixRebuild+FixLostOrder), `mc_hunt_s1_fixorder.cfg`(FixLostOrder만) | fix: crash 1·flake 1·save 1·unclaim 1·part 2·die 1 / fixorder: part 2·unclaim 1 | 구현이 아닌 변형 상수(기본 FALSE). 브리프 MC-2가 요구 |
| S2 한 번만 넣기 | `mc_hunt_s2_once.cfg`(구현), `mc_hunt_s2_noqueue.cfg`(큐 lease 끔), `mc_hunt_s2_noclaim.cfg`(차례 lease 끔) | 셋 다: crash 1·die 1·part 2·ext 1·hcrun 1, `MaxLaunch=3`·`MaxTime=5` | 변형 상수 `UseQueueLease`·`UseClaimLease` 로 각 겹이 막는 것을 따로 본다 |
| S3 착지 중 prescan | `mc_hunt_s3_prescan.cfg` | ext 1·bounce 1·vfail 1, `Subs={"a","b"}`·`Lanes={"l1","l2"}` | `PrescanBounce` 는 착지 중 묶음을 빼지 않는다(prescan.go:54) |
| S4 끝남·얼어붙음 | `mc_hunt_s4_terminate.cfg`(liveness) | part 1·knob 1·die 1·save 1, `MaxTime=7`, `LiveGuard=TRUE` | `MCFairSpec`: 바퀴 진행·시계·워커 진행에 WF. early exit(`RoundFlake`)는 공정성 밖 |
| S5 착지 중 추측 부모 트리 | **없음 — 의도적** | — | 브리프가 「LOW for MC — 테스트로」, §3.2 「추측 소비의 트리 대조 — 코드로 닫힘 / 스케줄러 모델 안 함」. §6.2 T-1 장면 시험으로 간다(아래 §5) |

## 2. Invariants (brief §5)

| 불변식 | 종류 | base.tla 정의 | MC 연결 | 켜진 cfg(실제 파일) |
|---|---|---|---|---|
| NoDoubleLand | Safety | `NoDoubleLand` | base 그대로 | MC.cfg, s1_orphan, s1_e1, s1_e2, s1_e3, s1_e4, s1_fix, s1_fixorder, s2_once, s2_noqueue, s2_noclaim, s3_prescan, s4_terminate, s1_live, q5_marks |
| SingleWriter | Safety | `SingleWriter`(`PushCapable`) | base 그대로 | MC.cfg, s1_fix, s2_once, s2_noqueue, s2_noclaim |
| LandsOnlyAudited | Safety | `LandsOnlyAudited`(`unauditedLand`) | base 그대로 | MC.cfg, s2_once, s2_noqueue, s2_noclaim, q5_marks |
| NoFalseBounce | Safety | `NoFalseBounce` | base 그대로 | MC.cfg, s1_orphan, s1_e1~e4, s1_fix, s1_fixorder, s2_once, s2_noqueue, s2_noclaim, s3_prescan, q5_marks |
| NoFalseDone | Safety | `NoFalseDone` | base 그대로 | MC.cfg, s1_orphan, s1_e1~e4, s1_fix, s1_fixorder, s2_once, s2_noqueue, s2_noclaim, s3_prescan, q5_marks |
| NoUnfencedDiscard | Safety | `NoUnfencedDiscard`(`unfencedDiscard`) | base 그대로 | s1_orphan, s1_e1~e4, s1_fix, s1_fixorder (MC.cfg 에서는 주석) |
| DoneComplete | Liveness | `DoneComplete` | `MCFairSpec` | s1_live (PROPERTIES). 안전형 `DoneReachable` 을 s1_orphan, s1_e1~e4, s1_fix, s1_fixorder 에서 켬 |
| FlightTerminates | Liveness | `FlightTerminates` (+ `ClaimReleased`); MC.tla 의 시계 한도판 `FlightTerminatesH`·`ClaimReleasedH` | `MCFairSpec` (+ `MCTick`·`LiveGuard`) | s4_terminate (PROPERTIES `FlightTerminatesH`, `ClaimReleasedH`) — 시계가 MaxTime 에서 서므로 상한이 시계 안에 드는 flight·차례에만 끝남을 요구 |
| SameVerdictKnob | Safety(refinement) | **정의 안 함** | — | 아래 §4 |
| (지침 Q5 안내 계약) MarkContract | Safety | `MarkContract`(`contractBroken`) | base 그대로 | q5_marks (MC.cfg 에서는 주석) |
| (구조) FlightHasJournal, ClaimHasRun | Structural | base | — | MC.cfg (FlightHasJournal 은 s4_terminate 에도) |

## 3. Findings (brief §6.1)

| ID | 메커니즘(트리거) | 기대 위반 | 대상 cfg | 도달 가능하게 하는 고장 |
|---|---|---|---|---|
| MC-1 | landrun 잃은 고아 착지 E1~E4 → `Recover` 가 차례를 안 보고 `Fin` → 살아 있는 실행 `WorkerPush` | NoUnfencedDiscard, DoneReachable, (DoneComplete) | s1_orphan(가장 짧은 반례 BFS), s1_e1, s1_e2, s1_e3, s1_e4, s1_live | save / crash / flake / part+unclaim |
| MC-2 | 고침 A(차례에서 flight 다시 세움) + 고침 B(landrun 지우기를 unclaim 뒤로): DoneComplete 가 서고 NoDoubleLand·SingleWriter 를 깨지 않나 / B 만으로 E4 닫히나 | 없어야 함(fix) / E4 만(fixorder) | s1_fix, s1_fixorder | fix: crash·flake·save·unclaim·part 2·die / fixorder: part 2·unclaim |
| MC-3 | 재시작·워커 죽음·거짓 끊김 뒤 귀환·다시 착지·`claimHeld` 시간 unclaim 이 섞일 때 차례·큐 lease 의 몫 | NoDoubleLand, SingleWriter (구현은 없어야 함, 변형에서 무엇이 깨지나) | s2_once, s2_noqueue, s2_noclaim | crash·die·part 2·ext·hcrun, `MaxLaunch=3` |
| MC-4 | 착지 중 바퀴 `PrescanBounce` 가 워커 push·judge(gone·lr 6)와 겹침 | NoFalseBounce, NoFalseDone | s3_prescan | ext 1 (충돌의 전제) · bounce 1 · vfail 1 |
| MC-5 | 재제출(새 커밋) 이 `LandMarkFail` 창 또는 고아 착지의 unmark→mark 깜박임 창에 받아짐 | LandsOnlyAudited(안전 — 없어야 함), MarkContract(안내 계약 — 위반 예상) | q5_marks | mark 1 · save 1(고아 깜박임), `Subs={"a","a2"}` |
| MC-6 | flyTick 에 닿는 바퀴가 공정하게 오면 flight 가 상한 안에 끝나고 차례가 풀리나; 손잡이 중간 변경·landrun/cur 어긋남 포함 | FlightTerminates, ClaimReleased | s4_terminate | part·knob·die·save |

## 4. 대상 지침(guidance) 우선 질문이 놓인 곳

| 지침 질문 | 스펙에서 | 다른 길(왜) |
|---|---|---|
| Q1 두 번 넣기 / 첫 실행이 넣을 수 있는데 두 번째 착지 | NoDoubleLand·SingleWriter in s2_once (+ s1_fix: 고침이 깨지 않나). 차례 id 는 단조 증가 — ABA(같은 초 같은 차례 SHA)는 모델에 없다(분석 Q1: 같은 초 재착지가 필요) | — |
| Q2 판정 = 원격 진실 | NoFalseDone·NoFalseBounce(모든 hunt), DoneReachable/DoneComplete(잃은 flight 가 실제로 넣은 경우 recover 가 완료로 알아보나) | — |
| Q3 다른 트리에서 「검증됨」 소비 | **모델 안 함**. `LandBehind` 는 상태를 바꾸지 않는 바퀴 끝 단계 | 브리프 §3.2·Scenario 5: 아이디 = 부모 트리+무리 이고 착지 쪽 트리 대조 두 겹(`cmd/hc-lane/landverified.go:32-52`, `.claude/herdr-verify.sh:22-29`)이 코드로 닫는다. 남은 것은 결정적 효율 퇴행(혼자 맨 앞, 착지 스크립트 저장소)이라 장면 시험 T-1 이 맞다. 기호 트리를 넣으면 ID 일치 조건과 같은 말이 되어 TLC 가 알려 줄 것이 없다 |
| Q4 영원히 착지 중 | FlightTerminates·ClaimReleased(s4_terminate), FlightHasJournal(구조). `KnobFlip`·`FlyLoad` 버림·`FlySaveFail` 포함 | 제출 기록 객체 없음으로 영원히 쉬는 길(CR-7)은 `jload` ok=false 를 모델하지 않아 빠짐 — 코드 리뷰 |
| Q5 표식 계약 · 감사받은 커밋만 | LandsOnlyAudited·MarkContract(q5_marks). `LaneLookup`/`LanePush` 를 조회↔push 두 단계로 쪼개 R-213 lease 를 본다. 같은 커밋 재제출(아무것도 안 함)은 상태 변화가 없어 모델하지 않는다 | — |
| 추가: 손잡이 0 과 같은 판정 | knob 0 길(`AwaitStep`)과 1 길(`FlyTick`)이 같은 `StepOf`·`LandFinish`·`Judge` 를 쓴다(구조상 같은 판정 함수). `KnobFlip` 이 s1_e2 에 켜져 E0(옛 길 crash)도 같은 hunt 에서 나온다 | refinement 불변식(SameVerdictKnob)은 정의하지 않았다 — 두 길의 판정 함수가 스펙에서 같은 연산자라 별도 불변식이 같은 말이 된다. 일지 글 차이(CR-4)는 코드 리뷰 |
| 추가: 끝난 다음 바퀴 / 잇단 두 flight | s3_prescan·q5_marks 는 제출 둘, s2_* 는 `MaxLaunch=3` 으로 잇단 착지를 포함 | — |

## 5. 모델 밖으로 둔 것(정직하게)

- 묶음(구성원 둘 이상)·쌓인 제출·범인 가리기·cap: 브리프 범위 밖. `Judge` 는 혼자 묶음 갈래만(`judge.go:113-121` 묶음 실패 갈래 없음).
- `fin()` 을 원자로 둠: 가지 지움과 cur 지움 사이 crash 는 flyLoad 에만 의미가 있는데, fin 을 부르는 모든 곳에서 landrun 이 이미 없다.
- `landDeadAdd`·`landChoose`: 기계 고르기는 비결정 `\E m \in Machines`.
- resolveTick·conflictTake: prescan 의 풀이 넘김은 같은 큐 lease 를 쓰므로 `PrescanBounce` 하나로 대표.
- S5 / T-1~T-5 / CR-1~CR-9: 브리프 §6.2·§6.3 — 장면 시험·코드 리뷰 몫.

## 6. 생성 단계에서 돌려 본 결과(검증 단계 아님 — 스펙이 돌고 예상대로 반응하는지만)

TLC 2026.10.28, 8 workers. 「상한」 = `timeout` 초.

| cfg | 결과 | 상태 수 / 깊이 |
|---|---|---|
| base.cfg | 위반 없음(전수) | 9,844,952 / 60 |
| MC.cfg | 위반 없음(전수) | 2,734,939 / 82 |
| mc_hunt_s1_e1 | NoUnfencedDiscard 위반(예상) | 336 / 20 |
| mc_hunt_s1_e2 | NoUnfencedDiscard 위반(예상) | 763 / 19 |
| mc_hunt_s1_e3 | NoUnfencedDiscard 위반(예상) | 413 / 20 |
| mc_hunt_s1_e4 (crash 0) | NoUnfencedDiscard 위반(예상, E4ⓑ) | — / 30 |
| mc_hunt_s1_orphan | NoUnfencedDiscard 위반(예상) | 994 / 19 |
| mc_hunt_s1_fix | 위반 없음(전수) | 2,671,468 / 91 |
| mc_hunt_s1_fixorder (crash 0) | 위반 없음(전수) — 고침 B 만으로 E4ⓑ 닫힘 | 38,908 / 87 |
| mc_hunt_s1_live | DoneComplete 위반(예상) | 3,910 |
| mc_hunt_s2_once | 240초 상한까지 위반 없음(전수 아님) | >4,200,000 |
| mc_hunt_s2_noqueue | 240초 상한까지 위반 없음(전수 아님) | — |
| mc_hunt_s2_noclaim | SingleWriter 위반(변형 — 차례 lease 가 막는 것) | 247,689 / 29 |
| mc_hunt_s3_prescan | 위반 없음(전수) | 59,643 / 72 |
| mc_hunt_s4_terminate | 위반 없음(전수) | 321,286 |
| mc_hunt_q5_marks | MarkContract 위반(예상 — 안내 계약) | 593 / 17 |

반례 해석·재현 판정은 다음 단계(검증·버그 확인) 몫이다. s4 를 맞추는 동안 고친 것은 모두 시계 한도(MaxTime) 탓의 모델 인공물이었다:
`CHECK_DEADLOCK FALSE`(LiveGuard 가 끝 무렵 새 착지를 막아 서는 것), `MCTick`(liveness cfg 에서만 claim push~flySave 사이 시계 고정),
`*H` 성질(상한이 시계 안일 때만 끝남 요구).
