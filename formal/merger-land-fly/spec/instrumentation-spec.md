# Instrumentation Spec — merger-land-fly (hc-merger 워커 착지 「착지 중 바퀴」)

대상: `source/` = herdr-tools `100c0b5`. 스펙: `base.tla` / `Trace.tla`.
분류: Category A — 한 줄짜리 NDJSON 트레이스 하나(`traces/<name>.ndjson`)를 하네스가 시각 순서로 합친다.

줄 번호 약어: F=`cmd/hc-merger/landfly.go`, O=`cmd/hc-merger/landon.go`, J=`cmd/hc-merger/judge.go`,
R=`cmd/hc-merger/round.go`, K=`cmd/hc-merger/landing.go`, W=`cmd/hc-merger/landrun.go`,
P=`cmd/hc-lane/landpush.go`, S=`cmd/hc-lane/submit.go`, G=`cmd/hc-lane/submitguard.go`, Q=`cmd/hc-merger/prescan.go`,
Y=`cmd/hc-merger/result.go`.

---

## 1. Trace Event Schema

### 1.1 Envelope

```json
{"tag":"trace","ts":<monotonic ns>,"event":{"name":"<SpecAction>","nid":"merger|run:<i>|env","args":{...},"state":{...}}}
```

- `name` — 아래 §2 표의 스펙 행동 이름 그대로(1:1).
- `nid` — `merger`(바퀴 일꾼), `run:<i>`(워커 착지 실행, i = 차례 커밋 번호), `env`(하네스가 일으킨 사건).
- `ts` — 하네스가 합칠 때 쓰는 단조 시각. 스펙은 읽지 않는다.
- `state.now` — **행동 직전** 시계: `floor((unix초 − 시험 시작 unix초) / clockUnit) + 1`. `clockUnit`은 시험이 줄인 `landPoll`과 같게 한다(§3.1).
- `state`의 다른 칸은 **행동 직후** 스냅숏이다(아래 1.2).

### 1.2 State fields (모든 사건에 같이 싣는다)

| 칸 | TLA+ 변수 | 읽는 곳 | 값 꼴 |
|---|---|---|---|
| `now` | `now` (행동 전) | 하네스 시계 | 정수 ≥ 1 |
| `baseVer` | `baseVer` | 원본 bare 저장소 `git rev-list --count --first-parent <시험 기준>..refs/heads/<base>` | 정수 |
| `landCount` | `landCount` | 기본 브랜치 이력에서 제출마다 `refs/hc-landed/<id>`가 가리키는 커밋이 조상인 횟수(제목 꼬리 `<레인>:` 으로 센다) | `{"a":0,"b":1,...}` |
| `queue` | `queue` | `refs/merge-queue/*` → 레인별 제출 이름(§3.2 이름 표) 또는 `"none"` | `{"l1":"a","l2":"none"}` |
| `claim` | `claim` | `refs/hc-merger/land/<base>` SHA → 차례 번호(처음 본 순서 1,2,…), 없으면 0 | 정수 |
| `hcLanded` | `hcLanded` | `refs/hc-landed/<제출 ID>` 있는 제출 이름 | 배열 |
| `mark` | `mark` | `refs/herdr/landing/<큐 이름>`: 없음 `"none"`, 값 = 그 큐 SHA → `"land"`, 다른 값(갈아 끼움 기록 커밋) → `"super"` | `{"a":"land",...}` |
| `mergeFailed` | `mergeFailed` | `refs/merge-failed/*` 의 제출 이름 | 배열 |
| `cur` | `cur.sha` | `<일지>/cur` 둘째 줄의 제출 SHA → 이름, 파일 없으면 `"none"` | 문자열 |
| `cand` | `cand` | 병합기 클론 `refs/heads/<lane>` 있음 | bool |
| `landrun` | `landrun` | `<일지>/landrun` 첫 줄 `<cm> <mach> <t0> <miss>` → `{"cm":번호,"t0":시계,"miss":시계 또는 0}`, 없으면 `{"cm":0,"t0":0,"miss":0}` | 객체 |
| `knob` | `knob` | 바퀴가 읽은 `merger_land_async` | bool |
| `pc` | `pc` | (merger 사건만) 그 행동 **다음** 단계 이름 — §2 각 행의 「다음 pc」 | 문자열 |
| `tres` | `tres` | (merger 사건만) 판정에 넘길 값: `"0"`,`"1"`,`"6"`,`"lost"`,`"none"` | 문자열 |
| `rcm` | `rcm` | (merger 사건만) `m.lclaim` / `f.cm` → 차례 번호, 없으면 0 | 정수 |
| `doneRec` | `doneRec` | (Judge·Recover·LandLostRecover) 병합기 일지에 「착지」 줄이 있는 제출 이름 | 배열 |
| `run` | `run[i]` | (run:<i> 사건만) `{"st":…,"res":…,"alive":bool}` | 객체 |

`landrun.t0`·`miss`는 unix초를 `now`와 같은 식으로 바꾼 값(0은 0 그대로).

---

## 2. Action-to-Code Mapping

각 행: 스펙 행동 = 트레이스 사건 이름. 「때」는 스냅숏을 뜨는 때. 「args」는 `event.args`.

### 2.1 병합기 바퀴 (`nid":"merger"`)

| 스펙 행동 | 코드 위치 | 때 | 다음 pc | args · 메모 |
|---|---|---|---|---|
| RoundStart | R:304 `round()` 처음 (`m.flush()` 뒤), R:320 `wtclean` 성공 뒤 | 뒤 | `load` | rbabort·status·wtclean 실패로 끝나는 바퀴는 RoundFlake로 |
| FlyLoad | F:101-122 `flyLoad` 돌아오기 직전(세 return 모두) | 뒤 | `recover`(fly nil) / `ls`(fly 있음) | 기록이 버려진 경우(F:121)도 이 사건 — `landrun.cm=0` |
| FlyLoadFlake | F:113-114 `rev-parse` 가 rc∉{0,1}로 실패해 F:121에서 버린 경우 | 뒤 | `recover` | rc 1(정말 없음)과 가르려면 F:113-114의 rc를 함께 기록 |
| Recover | R:324 `m.recover()` 이 true를 돌려준 직후 (J:218-291) | 뒤 | `ls` | 실패(false)면 RoundFlake |
| LsRemote | R:328 `lsRemote` 성공 직후 | 뒤 | `tick`(fly) / `unmark` | |
| RoundFlake | J:236-244 recover 실패, R:329-333, R:350-356, R:376-380 에서 바퀴가 끝날 때 | 뒤 | `idle` | |
| LandUnmark | R:347 `landUnmark()` 끝 (K:29-47) | 뒤 | `prescan` | 지울 것이 없어도 낸다 |
| FlyTick | F:160-162 (`flySave` 성공 뒤 return false) 또는 F:164 직전(끝남) | 뒤 | `prescan` / `rmfly` | 끝남이면 `tres` 채움. flySave 실패는 FlyTickSaveFail |
| FlyTickSaveFail | F:161 `flySave` 안 F:94 `writeVia` 실패 | 뒤 | `prescan` | |
| FlyRemoveLandrun | F:165 `removeQuiet(landrun)` 뒤 | 뒤 | `finish` | |
| LandFinish | O:487-490 `landFinish` 돌아오기 직전, unclaim 성공(또는 lost) | 뒤 | `judge` / `lostUnclaim` | |
| LandFinishUnclaimFail | O:488 `unclaim` 이 false | 뒤 | `judge` | |
| LandLostUnclaim | O:361 `unclaim` true 직후 | 뒤 | `lostRecover` | |
| LandLostUnclaimFail | O:361-363 | 뒤 | `idle` | |
| LandLostRecover | O:365-368 `recover` 뒤 | 뒤 | `idle` | `doneRec` 함께 |
| Judge | J:22-143 `judge` 돌아오기 직전(모든 return) | 뒤 | `idle` | `doneRec` 함께. proofload·fetch 실패면 JudgeFlake |
| JudgeFlake | J:23-31, J:55-57 | 뒤 | `idle` | |
| Prescan | R:364 `prescan()` 끝, 반송 없음 | 뒤 | `behind` / `pick` | |
| PrescanBounce | Q:107 `fail` 이 true (반송 push 성공) | 뒤 | `behind` / `pick` | `args.sub` = 반송한 제출 이름. 한 바퀴에 둘 이상이면 하나씩 낸다 |
| LandBehind | R:366 `landBehind()` 끝 | 뒤 | `idle` | |
| PickBatch | R:369-374 (고를 것 없음) 또는 R:434 `jwrite` 뒤 | 뒤 | `idle` / `cand` | |
| CandCreate | R:440 `worktree add -B` 성공 뒤 | 뒤 | `mark` | 이 사이 stack·spec 은 모델 밖(§3.3) |
| LandMark | F:52 `landMark()` push 성공 (K:23) | 뒤 | `prep` | |
| LandMarkFail | K:23-25 push 실패 | 뒤 | `prep` | |
| LandPrep | F:56 `landPrep()` 돌아오기 직전 (O:235-249) | 뒤 | `exec` / `idle` | `claimHeld` 결과(wait·까닭)를 args에 함께 |
| LandPrepUnclaimFail | O:241 `unclaim` false 이고 `!wait` | 뒤 | `idle` | |
| LandExec | O:443 차례 push 성공 뒤 (또는 실패 → fin, O:444-446 · F:63-68) | 뒤 | `launch` / `idle` | `args.mach` = 고른 기계 |
| HcRun | O:462 `boundedRun(hc run)` rc 0 뒤 | 뒤 | `step0` | |
| HcRunFail | O:462-465 rc≠0 | 뒤 | `lostUnclaim` | `args.started` = 하네스가 그 터미널이 실제로 떴는지(가짜 hc) |
| Step0 | O:466-473 (`landStep` 한 번 뒤) 또는 O:474(손잡이 0) | 뒤 | `finish` / `save` / `await` | |
| FlySave | O:470 `flySave` 성공 | 뒤 | `idle` | |
| FlySaveFail | O:470 → F:94 실패 | 뒤 | `idle` | |
| AwaitStep | O:514 `landStep` 한 번마다 | 뒤 | `await` / `finish` | |
| MergerCrash | 하네스가 바퀴 일꾼을 죽인 때(SIGKILL·SIGTERM) | 뒤 | `idle` | 하네스 주입. 직전 사건 다음에 낸다 |
| KnobFlip | 하네스가 `HC_LANE_MERGER_LAND_ASYNC`·손잡이 참조를 바꾼 때(바퀴 사이) | 뒤 | `idle` | |

### 2.2 워커 착지 실행 (`nid":"run:<i>"`, `args.run = i`)

| 스펙 행동 | 코드 위치 | 때 | 메모 |
|---|---|---|---|
| WorkerStart | W:71-74 차례 대조 직후(맞음 → 계속 / 다름 → rcLandRunNot) | 뒤 | 다르면 감싸개가 `nostart` 를 쓴 뒤(O:500-501)에 낸다 |
| WorkerVerifyFail | W:111-120 착지가 0 아닌 종료 코드로 끝나 결과 파일을 쓴 뒤(W:25) — 단 6 제외 | 뒤 | |
| WorkerPush | P:44 첫 push 뒤 — 성공(P:53-67), 거절 후 lease 바뀜 종료 6(P:107-110, 결과 파일 쓴 뒤), 기준 움직임 -1(P:119) 셋 다 | 뒤 | 셋 중 무엇인지 `args.outcome` = `ok`/`lease`/`rebase` (스펙은 상태로 가린다) |
| WorkerWriteResult | W:25 결과 `0` 쓴 뒤 | 뒤 | |
| WorkerDie | 하네스가 착지 터미널을 죽인 때(`hc kill` 또는 프로세스 KILL) | 뒤 | `args.killed` = 덫이 `killed`를 썼는가(결과 파일로 확인) |

### 2.3 환경 (`nid":"env"`)

| 스펙 행동 | 무엇 | args |
|---|---|---|
| Partition | 가짜 `hc exec`/`hc get` 이 그 기계에 실패(시간 넘김)를 돌려주기 시작·멈춤 | `mach`, `reach`(바뀐 뒤 값) |
| ExternalPush | 하네스가 `HERDR_LAND=1` 로 관계없는 커밋을 기본 브랜치에 push | — |
| LaneLookup | `hc-lane land` 재제출이 S:387 `lsq` 를 끝낸 직후 | `lane`, `new`(새 커밋 이름), `seenMark` = S:419 `landing.Of` 가 본 그 큐 표식 값(`land`/`super`/`none`) |
| LanePush | S:540 뒤 원자 push 결과, 또는 G:15-17 종료 2 | `lane`, `outcome` = `ok`/`refused2`/`rejected` |

Tick 은 사건이 없다(스펙의 조용한 행동 — 다음 사건의 `now` 까지만).

---

## 3. Special Considerations

### 3.1 시계와 상한

- 스펙의 `LandWait`·`MissWin` 은 시계 단위다. 하네스는 `landPoll`(시험이 줄임, `landawait_test.go`의 꼴)을 `clockUnit` 으로 삼고,
  `Trace.cfg` 의 `MissWin = landMiss`(= `landMiss×landPoll / clockUnit`), `LandWait = landWait()/clockUnit` 을 그 시험 값으로 맞춘다.
- `landrun` 의 `miss = 0` 은 「못 읽음 시작 전」 표식이다(F:152). 시계가 1부터라 겹치지 않는다.

### 3.2 이름 표(제출·차례)

- 제출: 시험 장면이 만든 커밋을 `a`(lane l1 첫 제출), `a2`(l1 새 커밋 재제출), `b`(lane l2)로 부른다. 큐 이름 순서 a < b < a2.
- 차례 커밋: `refs/hc-merger/land/<base>` 에 처음 나타난 순서대로 1, 2, … (`run:<i>` 의 i 와 같다). 같은 SHA가 다시 나오면 같은 번호.
- 기계: `w1`, `w2`.

### 3.3 모델 밖에서 일어나는 것

- stack·spec·specWait·filterBatch·sameTree·existing(R:384-478)은 사건을 내지 않는다. 장면은 이 길이 착지로 곧장 가게
  고른다(쌓이지 않은 혼자 제출, 추측 없음 — 손잡이 `merger_spec` 0).
- landBehind 안의 추측 짓기는 상태를 바꾸지 않는 것으로 본다(브리프 §3.2).
- resolveTick(R:360)이 큐를 바꾸는 장면은 쓰지 않는다.

### 3.4 동시에 도는 것

- 병합기 바퀴 일꾼, 워커 착지 실행(들), 하네스 환경 사건이 서로 다른 프로세스다. 하네스는 각자 쓴 줄을 `ts` 로 합친다.
  원격 상태 스냅숏은 각 사건을 쓰는 순간 bare 원본에서 다시 읽으므로, 합친 순서가 실제 원격 갱신 순서와 맞아야 검증이 통과한다
  (가짜 `hc` 와 git 래퍼로 원격 push 를 한 줄씩 직렬화한다).
- 워커 push(P:44)와 병합기 push(차례·표식·반송)는 같은 bare 원본에 대한 원자 갱신이라 그 순서가 곧 서버 순서다.

### 3.5 기록하기 어려운 값

- `landCount`: 원격 기본 브랜치 이력을 사건마다 훑어야 한다 — 시험 저장소가 작아 그대로 센다.
- `doneRec`: 병합기 일지의 「착지」 줄(`jonce`, Y:188)에서 읽는다.
- `run.alive`: 가짜 `hc get` 의 터미널 표가 정본(`--rm` 이라 끝나면 사라짐, O:457).
- 바퀴 일꾼을 죽이는 MergerCrash 는 계측 코드가 아니라 하네스가 낸다. 죽인 바로 그 사이(앞 사건 뒤 · 다음 사건 전)에 낸다.

### 3.6 시작 상태

- `TraceInit` = 스펙 `Init`: 원격에 큐만 있음(`InitQueued` 는 첫 사건의 `state.queue` 에서), 차례·표식·반송 없음, 일지·landrun 없음,
  손잡이 1, 시계 1.
