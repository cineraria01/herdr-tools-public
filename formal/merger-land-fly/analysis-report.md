# Analysis Report — merger-land-fly (hc-merger 워커 착지 「착지 중 바퀴」)

대상: `source/` = herdr-tools `100c0b5` (2026-12-01). 방법: Specula code-analysis 4단계. 소스는 고치지 않았다.
분류: **Category A (Distributed / Message-Passing)** — 원격 git 참조(원자 갱신·lease)와 로컬 파일(cur·landrun)에 나뉜 상태, 어느 줄에서나 죽는 병합기 프로세스, `hc run`/`hc exec`로만 닿는 워커 실행.

## 0. 적용 범위와 숫자

| 항목 | 값 |
|---|---|
| 직접 읽은 핵심 파일 | landfly.go · landon.go · landrun.go · judge.go · round.go(round) · landing.go · prescan.go · result.go(done·fail) · meta.go(exbuild) · spec.go/specrun.go(spec·specDecide·specGroups) · cmd/hc-lane/land.go·landpush.go·landverified.go · internal/landing |
| 이력: 훑은 커밋 | 172 (`cmd/hc-merger internal/landing cmd/hc-lane/land*.go docs/hc-lane/merger.md`, 2026-11-21~12-01, 원본 클론 `~/Documents/app/herdr-tools` — 스냅숏은 커밋 1개) |
| 이력: 버그·감사 고침 | 77 (+ 같은 뿌리를 두세 번 고친 끝의 구조 다시 짜기 6) |
| 이력: 깊게 읽은 커밋 | 26 |
| 감사 보고서 | 4 (atp2f36, atp2sd0, atpbq7h, atpbtnv) — 착지 관련 지적 모두 요약 |
| GitHub 이슈 | 0건 (`gh issue list --state all`) |
| PR | 189 (MERGED 181 · CLOSED 5 · OPEN 3). 착지 직접 관련 12개 모두 MERGED, 열린 3개는 hc-fill만 — 착지·일지·표식 관련 열린 PR 없음 |
| 이슈 30개 이상 깊이 읽기 | 해당 없음(이슈 0). 대신 감사 보고서 4건과 관련 PR 본문·커밋 본문을 읽음 |
| 시험 실행 | `go test ./cmd/hc-merger -run 'TestLandFly|TestLandOn'` — `TestLandFly*` 9개 통과, `TestLandOnWorkerSetupNoCmd` 실패(한국어 로캘, 범위 밖 — CR-9) |
| 실측(임시 사본, 저장소 밖) | 장면 시험 셋: 혼자 맨 앞 뒤 추측 퇴행(T-1), 착지 중 prescan 반송(T-2) |
| 지속 발견 기록 조회 | `specula findings lookup` → 0건(이전 기록 없음) |
| 병렬 서브 분석 | 3 (이력, 착지 수명 Q1·Q2·Q4, 추측·표식·설계 표 Q3·Q5) — 원문은 부록 A·B·C |

## 1. 정찰(1단계) — 구조와 원자 경계

한 바퀴(`round.go:304`)의 순서: rbabort → status → wtclean → **flyLoad / recover**(`:324`) → fretry → ls-remote(큐·차례·표식·추측 참조 한 번) → 켬 표식 → (착지 중 아니면) landUnmark(`:347`) → 제출 기록 fetch → **flyTick**(`:357`, 착지 중) → resolveTick → **prescan**(`:364`) → (착지 중이면) **landBehind**(`:366`) 끝 / (아니면) pickBatch → fetch → existing·sameTree → filterBatch → exbuild → jwrite(cur) → 후보 작업 트리 → stack → spec → **landGo**(`:479`).

landGo(`landfly.go:44`): landMark(표식, lease 없음) → parentAlive → **landPrep**(남은 차례: 살아 있거나 모르면 기다림, 끝났거나 at+landWait 넘으면 unclaim) → landExec → runRemote: 차례 커밋(부모 = 후보, 제목에 machine·at·lane·path) **없을 때만 lease push**(`landon.go:443`) → `hc run --bg --rm`(`:457`) → (async) landStep 한 번 → 끝났으면 landFinish → 판정, 아니면 **flySave**(`:470`) → rcFly.

착지 중 바퀴: flyLoad(landrun + cur가 맞으면 — 차례 커밋의 부모 = 후보 가지 끝, jB 있음) → flyTick: landStep → run/miss/done, miss가 300초·`now−t0 > landWait`면 끝 → **landrun 지움**(`landfly.go:165`) → landFinish(로그 끝·unclaim) → landLost 또는 landDone→judge.

원자 경계:
- 원격: 각 `git push --atomic` 한 번이 한 원자 행동. 워커 착지 push = base FF + 구성원마다 큐 삭제(lease s) + 메타 삭제 + merge-done + lane 가지 삭제 + `hc-landed/<id>` + 차례 삭제(lease cm) (`meta.go:121-141`, `landon.go:452`, `landpush.go:22-25`).
- 반송 `fail()`: 큐 → merge-failed 원자 push(lease q:s, fr:"") 뒤에만 일지·사건(`result.go:293-320`).
- 로컬: `writeVia`(tmp → rename, fsync)로 cur·landrun 각각 원자. **둘 사이와 원격 사이에는 원자성이 없다**(이번 분석의 주 대상).

## 2. 이력(2단계) — 메커니즘별

부록 A에 전체. 요지:
- B(워커 착지 끊김·결과 못 읽음·신호) 6건: `718688c`(hc exec 600초 상한으로 워커 착지가 한 번도 못 돎 — High), `aeecb40`(not_found를 모름으로 읽어 상한 3.6시간 대기 — High), `4f10122`·`767a5d1`(hc kill 뒤 결과 없음), `a3c6b3a`, `2b199a8`.
- A(「모름」을 실패·없음으로 읽음) 14건 — 같은 결이 이번 E3(`flyLoad`가 rev-parse 일시 실패를 「안 맞음」으로)에 남아 있다.
- C(반송 기록 두 번/잃음) 5건, F(추측 아이디·낡음) 12건(`100c0b5` 포함), 표식 `bd838f3`·`9427eeb`.
- 같은 뿌리를 두세 번 고친 끝의 구조 변경이 6번 있었다(`ee44af6` 포함) — 이 영역은 땜질이 되풀이된 곳이다.

## 3. 깊은 분석(3단계) — 우선 질문별 판정

| 질문 | 판정 | 근거 요지 |
|---|---|---|
| Q1 두 번 넣기 · 첫 실행이 넣을 수 있는데 두 번째 착지 | **깨지지 않음(코드 읽기)** | 새 차례는 없을 때만 → 두 번째 실행은 첫 차례가 지워진 뒤에만. 지우는 길은 unclaim(본 값 lease) 또는 첫 실행의 성공 push. 전자면 첫 실행 push는 차례 lease로 거절(종료 6), 후자면 큐 lease가 재착지를 막음. crash 지점 12곳 표는 부록 B Q1. ABA(cm2=cm1)는 같은 초 재착지가 필요해 실제로 없음 |
| Q2 판정 = 원격 진실 | **판정은 맞음 / 완료 기록은 빠질 수 있음(확인)** | judge·recover가 종료 코드보다 `hc-landed/<id>` 증거를 먼저 본다. 하지만 landrun 없는 바퀴의 recover가 차례를 무시하고 일지를 버린 뒤 살아 있던 실행이 넣으면 done()(일지 「착지」 줄·outbox·레인 표식·tr/cap 정리)이 영영 빠짐 → MC-1 |
| Q3 다른 트리에서 「검증됨」 소비 | **안전 깨지지 않음 / 효율 퇴행 있음(실측)** | 아이디 = 부모 트리+무리, 그리고 착지 쪽 트리 대조 두 겹(landverified.go:32-52, herdr-verify.sh:22-29). fly 행은 원격에 저장되지 않음. 혼자 맨 앞(쌓이지 않음)은 후보 가지 = 제출 원본이라 착지 전 통과 추측을 지움 → T-1 |
| Q4 영원히 착지 중 | **flyTick에 닿으면 끝남** | t0 절대 시각 상한·못 읽음 300초. flyTick 전 일찍 끝나는 길이 이어지면 얼지만 병합기 전체가 선 상태. 일지 제출 기록 객체 없음은 스스로 안 풀림(옛 길과 같음, CR-7). landrun 버린 뒤는 claimHeld의 at+landWait가 상한 |
| Q5 표식 계약 | **안전(감사받은 커밋만 착지) 지킴 / 안내 계약(새 커밋 종료 2)은 깨질 수 있음** | 큐 lease가 감사받은 SHA만 넣게 한다. landMark 실패는 착지 내내 표식 없음(CR-2), 고아 착지는 바퀴마다 unmark→mark 깜박임 |
| 추가: 다음 바퀴 일관성 · 손잡이 0과 같은 판정 | **판정 갈래 같음, 일지 글만 다름** | flyTick이 vw.id·vw.mach·m.stk·ls0을 되살리지 않음(CR-4) |

### 3.1 확인된 결함·후보 (검증 방식별 상세는 브리프 §6)

1. **고아 착지 — 펜스 없는 recover (중간, 코드 읽기로 확인, 재현 시험 없음)**: `round.go:324`가 landPrep보다 먼저 recover. 진입점 E1~E4(브리프 Scenario 1). 대조로 landLost는 unclaim → recover 순서(`landon.go:353-369`)가 맞다. `landon.go:361` 주석은 실제 순서와 반대.
2. **착지 중 prescan이 넣는 중인 묶음을 가져감 (중간, 실측)**: `prescan.go:54`가 m.b를 빼지 않음. 알림-원격 어긋남은 없음(fail 원자 lease → 사건, judge gone/6). 부작용: 헛된 착지, 「차례 전」 글, 착지 실패를 기계 죽음으로(`landon.go:354`), 풀이 에이전트 헛알림, m.B 덮음(`prescan.go:99`).
3. **혼자 맨 앞 착지 중 뒤 추측 퇴행 (중간-효율, 실측)**: `landfly.go:218-223` × `round.go:440-443`. 동기 `fast|c` vs 비동기 `verify|c`. 기존 `TestLandFly*`는 빨리 감기 장면만이라 못 잡음.
4. **flyLoad가 일시 git 실패에 landrun을 지움 (낮음, 코드)**: `landfly.go:113-121` — rc 1과 그 밖을 가르지 않음(recover는 가른다 `judge.go:261-269`). 결함 1의 문.
5. 낮음: landMark 재시도 없음, 일지 글 차이, deadJournal specFly 칸, `--rm`으로 끝 기록 없음, 제출 기록 fetch 순서, 설계 표 어긋남, 로캘 정규식(범위 밖).

### 3.2 거짓 양성으로 뺀 것(까닭)

| 의심 | 뺀 까닭 |
|---|---|
| 착지 스크립트 저장소에서 차례 lease가 안 실림 | `landHook`이 `HERDR_LAND_PUSH_EXTRA`를 스크립트에 넘기고(`land.go:268-286`), merger.md가 스크립트에 `--atomic` 싣기를 계약으로 둔다. 병합기 코드 밖 신뢰 경계 — 가정으로 기록 |
| `landPush`의 push2(lease 없는 재시도)가 차례 lease를 빼먹음 | push2는 `mx`(레인 표식)를 뺀 것이고 `pa`(px 포함)는 그대로, 병합기 착지는 `mgx=1`이라 `mx`가 비어 push2 길 자체가 없다(`landpush.go:28-52`) |
| 「이미 들어가 있다」 길(`cand == bs`)이 차례를 무시 | `px == ""`일 때만 — 병합기는 늘 px를 준다(`land.go:387`) |
| fly 행이 같은 아이디의 원격 추측을 덮어 실패 뒤 맨 앞을 거짓 통과로 | fly 행은 메모리에만, 실패 뒤 바퀴는 원격 기록(`verified[tree]`)으로만 통과 판정 |
| specGroups 첫 무리가 우선순위 변화로 일지 묶음과 달라져 fly 아이디 어긋남 | 첫 무리는 늘 `newGroup(m.b)`(`specrun.go:358`), 큐에서 m.b는 건너뜀 |
| `defer_`가 착지 중 일지를 지움 | `defer_`는 표시만(`defer.go:19-23`) |
| 판정 전에 되살리지 않은 필드(hb·btree·C0·ex·mjx·stree·sfid·bj…)가 judge를 바꿈 | judge·fail·done·conflictTake·writeCap이 쓰지 않음(확인). 다른 것은 일지 글뿐(CR-4) |
| prescan 반송과 워커 착지가 둘 다 성공 | 같은 큐 lease를 다툼 — 서버에서 하나만, 진 쪽 fail은 사건 없이 끝남(`result.go:313-317`) |

## 4. 모델링 브리프(4단계)

`modeling-brief.md` — Scenario 5개(고아 착지 / 한 번만 넣기 / 착지 중 큐 변경 / 끝남 / 추측 부모 트리), 불변식 9개, MC 6 · 테스트 5 · 코드 리뷰 9.

## 5. 분석 환경 메모

편집 가드(cotenant-guard)가 `.specula-output/` 쓰기를 판정 불가로 막았다 — 이 실행의 `GIT_CEILING_DIRECTORIES=…/merger-land-fly` 때문에 상위 `~/.local/share/specula/.git`을 열지 못함. 서브 분석은 가드를 우회하지 않고 `/tmp`에 썼고, 이 보고서와 브리프는 `/tmp`에서 쓴 뒤 복사했다. 가드나 환경은 바꾸지 않았다.

---

# 부록

## 부록 A — 이력 조사 원문


대상: `herdr-tools` 맥 클론 `~/Documents/app/herdr-tools` (main `100c0b5`, 2026-12-01). 읽기 전용 조사.
관심 주제: 착지 차례 `refs/hc-merger/land/<base>`(lease), 일지 `<journal>/cur`·`recover()`·`judge()`, 새 `landrun`(landfly.go — `ee44af6`·`100c0b5`), 착지 중 표식 `refs/herdr/landing/*`(landing.go·internal/landing), 추측 아이디(부모 트리+무리), 워커 죽음·결과 못 읽음·시간 넘김.

## 1. 훑은 범위와 분류

`git log -- cmd/hc-merger internal/landing cmd/hc-lane/land.go cmd/hc-lane/landpush.go docs/hc-lane/merger.md` → **172개**(2026-11-21 ~ 12-01, 11일).

| 분류 | 개수 | 비고 |
|---|---|---|
| 버그 고침·감사 지적 고침 | **77** | 메시지에 고침·감사(atp…)·높음/중간/낮음·race·「작업 중 발견」·거짓 경보·잃음 등이 있고 실제로 틀린 동작을 바로잡은 것 |
| 구조 다시 짜기(같은 뿌리를 두세 번 고친 끝) | 6 | `ee44af6`(착지 중 바퀴), `d8955d2`(고르기 한 곳), `182f7a4`·`e107e27`(반송 주인 하나), `2c744a1`(상태 한 장), `53458a3` |
| 기능·문서·시험 준비·리팩터·개인 값 검사 | 89 | |

버그 고침 77개를 메커니즘별로 묶으면(한 커밋이 둘에 걸치면 주된 쪽):

| 메커니즘 묶음 | 개수 | 대표 커밋 |
|---|---|---|
| A. 「모름」을 실패·없음·통과로 읽음(외부 응답 판독) | 14 | `dc08d60` `aeecb40` `436821a` `9427eeb` `3626282` `76d7ffd` `ba6bafa` `cccdeb0` `01c5b31` `b9347b6` `aa7046c` `1a87650` `34ef12c` `cb86f9c` |
| B. 워커 착지 끊김·결과 못 읽음·신호(수명 끝 판정) | 6 | `718688c` `4f10122` `767a5d1` `aeecb40` `a3c6b3a` `2b199a8` |
| C. 일지·반송 기록의 두 번 쓰기/잃음(응답 끊김 vs 서버 거절) | 5 | `c651c42` `c542ad8` `feb0422` `18dfa41` `54c493c` |
| D. 프로세스 무리·고아 기록·출력 관(바퀴가 끝없이 쉼·거짓 실패) | 6 | `123ace3` `ddd951b` `4a3ff9f` `456017a` `0a03bca` `acb47ae` |
| E. 착지 환경 차이로 멀쩡한 제출 반송(127·TMPDIR·셸) | 6 | `d7fd4f6` `af6c44d` `9444f90` `e47c903` `b264071` `48a5681` |
| F. 추측(spec) 아이디·낡음·환경 실패를 시험 실패로 셈 | 12 | `100c0b5` `b04b65f` `b4b6dcd` `0193454` `07a99d4` `af7adae` `fc81bb4` `6cfc150` `46a6b66` `3e259a6` `51832af` `eed11cb` |
| G. 시험 경합·격리(-race·전역 변수) | 4 | `07ad20b` `3079358` `7d925c3` `7a0d624` |
| H. 표시·알림 글이 사실과 다름(거짓 경보·까닭) | 12 | `e0cdcae` `df2839e` `871b646` `8151a4b` `d8da252` `6e6cae5` `2ca4ccf` `675ac27` `1c47c7a` `049d46e` `fd1e631` `914e4bf` |
| I. 쌓인 제출·충돌 판정 | 5 | `9f36596` `e2b658c` `cad1520` `a42fa1f` `4593982` |
| J. 그 밖(손잡이·옛 판·낮음 모음) | 7 | `6a8d4e5` `5e12416` `ad2f2a9` `b1fcb3c` `ec74fb8` `8672c06` `74b6a4e` |

## 2. 관심 주제에 닿는 고침(깊게 읽음 — `git show --stat` + diff/본문)

| 커밋 | 날짜 | 한 줄 요약 | 근본 원인 | 구성요소 | 심각도 |
|---|---|---|---|---|---|
| `718688c` | 11-26 | 감사 atp2f36 높음: 워커 착지를 `hc exec --timeout 12600`으로 띄워 늘 거절(상한 600초) → `hc run --bg --rm` + 결과 파일 `<클론>.land-wt/<차례12>.rc` 읽기로. 중간: 워커 쪽 시작 못 함(cd 실패 1·hc-lane 없음 127·옛 판 1)이 「착지 실패」로 읽혀 멀쩡한 제출 반송 → 감싸개가 `nostart <종료>` | 외부 계약 가정 틀림(hc exec 상한) · 누락 검사(시작 못 함과 착지 실패 구분 없음) | landon.go runRemote·landWrap·claimHeld | High(운영에서 워커 착지가 한 번도 못 돎·멀쩡한 제출 반송) |
| `aeecb40` | 11-26 | 맡긴 착지 터미널이 사라졌는데 `hc get`의 not_found(표준 오류)를 못 읽어 「모름」 → 착지 상한(≈3.6시간)까지 줄 막음. `hcGet`으로 고치고 「살아 있음 모름」이 이어지면 landMiss에서 끊김 | 외부 응답 판독 오류(모름 ↔ 없음) | landLive·specfront·resolvewatch | High(줄이 15분+ 섬, 상한까지 갈 수 있었음) |
| `4f10122` | 11-26 | 워커 착지가 hc kill로 끊기면 감싸개 셸도 죽어 결과 없음·작업 트리 남음 → 다음 실행이 같은 가지(`hc-merger-land/<레인>`)에 막혀 nostart 70. trap으로 `killed` 적기 + 가지 이름을 실행마다 다르게 | 비원자 종료(신호 때 결과 미기록) · 자원 이름 충돌 | landWrap·landrun.go | Medium |
| `767a5d1` | 11-26 | 감사 atp2sd0 중간 1: trap을 앞일에 걸어 KILL(hc kill은 HUP·TERM 약 1초 뒤 KILL) 전에 못 돎 → 착지를 `&`로 띄우고 `wait` | 외부 동작 가정 틀림(신호 순서) | landWrap | Medium |
| `ee44af6` | 12-01 | 워커 착지를 바퀴 밖에서 기다림 — `landrun` 기록, `flyLoad`/`flyTick`/`landBehind`, 착지 중엔 recover·표식 치우기 건너뜀 | (구조 변경) 바퀴가 착지 58분 동안 섬 | landfly.go·round.go·judge.go | — (새 상태 기계) |
| `100c0b5` | 12-01 | 감사 atpbq7h 중간 1: 착지 스크립트 저장소는 착지가 후보 위에 커밋을 더 얹어 「착지 뒤 기준 트리 = 후보 트리」 가정이 틀림 → 착지 중 뒤 추측을 짓지 않음 | 로직 오류(추측 아이디의 부모 가정) | landfly.go landBehind | Medium(자원 낭비, 정확성은 무해) |
| `bd838f3` | 11-22 | 착지 중 표식 `refs/herdr/landing/<큐>` 도입 — hc-lane land 재제출·hc-fill 다시 맞춤이 착지 중 레인을 갈아 끼우지 않게 | 경쟁(착지 중 재제출) | internal/landing·landing.go·hc-lane | Medium |
| `9427eeb` | 11-22 | 재감사: 재제출 원자 push가 착지 표식 자리에 「갈아 끼움 표식」을 본 값 lease로 씀(lane/R-213), 엄격 `landing.Parse`, landUnmark는 꼴 틀린 목록이면 안 지움, ls-remote 잘린 응답은 모름 | 경쟁(조회↔push 사이 표식 섬) · 부분 응답을 완전한 것으로 읽음 | internal/landing·landing.go·gitx | High(조회 뒤 표식이 서면 착지 중 레인을 갈아 끼움) |
| `feb0422` | 11-27 | 착지 중 지휘가 거둔(withdraw) 구성원이 있으면 결과를 버림(`gone()`) — 전엔 거둔 맨 앞에 반송 사건을 한 번 더, 남은 구성원 묶음 줄이기 | 누락 검사(큐에서 빠진 구성원) | judge.go | Medium |
| `c651c42` / `c542ad8` | 11-27 | 반송 push가 서버에 거절됐는데 「응답만 끊김」으로 읽어 일지·사건 두 번 → `--porcelain`의 `!`로 가름. 그 고침이 자기 앞 시도(fretry)까지 「남이 옮김」으로 읽어 다시 고침 | 응답 판독(거절 vs 유실) — 두 번째 고침 | result.go fail | Medium |
| `ddd951b` | 11-23 | 재감사 3바퀴 높음: 고아 착지 자식 기록이 바퀴를 끝없이 75로 쉬게 함, 띄우지 않음은 모름(124), 착지 상한 HERDR_TIMEOUT_LAND | 누락 상한·고아 기록 수명 | proc·main.go·landing 실행 | High |
| `123ace3` | 11-22 | proc 계약 P1~P5(고아 셈·준비 마감·keep 표식 — 「부모가 죽어도 그 일은 끝까지, 다음 실행은 끝날 때까지 센다」 — 착지 복구 설계의 바탕) | 경쟁·소유 불명확 | internal/proc | High |
| `dc08d60` | 11-21 | 모름을 실패·없음으로 읽지 않기(반송 기록 읽기 실패·로컬 git 시간 넘김·hc get 해석 실패), writeVia fsync, 착지 124는 일시 실패 | 응답 판독 · 비원자 쓰기(fsync 없음) | judge.go·result.go·atomic | High |
| `a3c6b3a` | 11-28 | 맡긴 추측 일꾼의 기계가 꺼졌는데 상한(1500초)까지 기다림 → 연속 180초 안 닿음·터미널·결과 없음이면 끊김 | 누락 검사(죽음 확신 판정 없음) | specdead.go | Medium |
| `2b199a8` / `acb47ae` | 11-22 / 11-30 | 바퀴 일꾼 실행 파일 자리가 지워지면 상주가 127로 섬 → 바퀴마다 경로 새로 찾기. 리눅스 `/proc/self/exe`가 mv된 옛 판을 따라감 | 외부 환경 가정 | main.go 상주 고리 | Medium |
| `3079358` / `07ad20b` | 11-27 | 착지 맥박 고루틴이 멈춘 뒤에도 전역 박자 값을 읽어 -race(시험), 거짓 반송까지 | 경쟁(고루틴 수명) | staterec.go | Low(시험) / 거짓 반송은 Medium |
| `e47c903` | 12-01 | 병합기 기계 착지가 기본 TMPDIR에서 돌아 레인과 다른 결과(반송) | 환경 불일치 | specverify.go shellCmd | Medium |
| `d7fd4f6` / `af6c44d` | 11-26 / 11-30 | 워커·병합기 기계 준비 훅 127(도구 PATH 없음)이 일시 실패 3번 → 감사 통과 제출 반송 → `nocmd`로 기계 문제 처리 | 누락 검사(기계 문제 vs 제출 탓) | landrun.go·landon.go runLocal | High(멀쩡한 제출 반송) |
| `d8da252` | 11-30 | 병합기가 다른 기계일 때 일지 숫자·착지 예상·--why가 틀림 → 기록 한 장 | 상태가 기계마다 흩어짐(같은 뿌리 세 번째) | staterec·mergerstate | Low |
| `1a87650` | 11-26 | 워커 착지 중 일지가 「착지 실행」 한 줄뿐이라 advise가 「줄이 안 움직임」 거짓 경보 | 관측 누락 | hc-fill advise | Low |

## 3. 시나리오 후보(메커니즘별)

### S1. 펜스 없이 일지를 「처음부터」로 정리 → 늦게 넣은 착지의 완료 기록 잃음
- 메커니즘: `recover()`는 차례(`refs/hc-merger/land/<base>`)를 먼저 치우지 않은 채 증거(`refs/hc-landed/<id>`)가 아직 없으면 `fin()`으로 일지를 지운다. 그 뒤 살아 있던 워커가 차례 lease를 지닌 채 push에 성공하면, 큐 참조는 그 원자 push로 사라져 병합기는 그 묶음에 `done()`(레인 표식 `refs/hc-landed/<레인>/<초>`·결과 사건·일지 「착지」 줄)을 다시 부르지 않는다.
- 근거: `718688c`·`f27bb72`(차례 lease 설계), `aeecb40`·`4f10122`·`767a5d1`(끊김 판정이 실제 생존과 어긋남), `ee44af6`(landrun). 코드: `round.go:324`는 `flyLoad` 뒤 `fly == nil`이면 **바퀴 처음에** `recover()`, `landPrep`(차례 기다림)은 훨씬 뒤 `landGo`에서만.
- landfly에서 이 길이 열리는 곳(코드 읽기로 확인, 실측은 안 함):
  1. `flyTick`은 `landFinish`·`landLost` **앞에서** `landrun`을 지운다(landfly.go:165). `landLost`에서 `unclaim`이 실패하면(ls-remote 실패 등) 「일지를 두고 다음 바퀴에(landPrep이 기다리거나 치운 뒤 recover)」라고 주석이 적지만, 다음 바퀴는 `landPrep`보다 **먼저** `recover()`를 돈다 — 주석의 순서 가정이 코드와 다르다. 기계가 5분 안 닿아 끊김으로 본 경우는 워커가 실제로 살아 있을 수 있다.
  2. `flySave` 쓰기 실패(「다음 바퀴는 일지로 판정한다」), `runRemote`의 `hc run` 뒤 `flySave` 앞에서 바퀴 일꾼이 죽음, `flyLoad`가 기록을 「깨졌거나 안 맞음」으로 버림 — 모두 `unclaim` 없이 `recover()`.
  3. 병합기를 다른 기계로 옮김(켬 표식 기계 바뀜): 새 기계엔 일지·landrun이 없어 옛 실행이 넣어도 아무도 `done()`을 안 부른다.
- 영향: 두 번 넣기는 없다(차례 lease와 큐 lease가 막음). 잃는 것은 완료 기록·알림이다. hc-fill `onlandHit`은 커밋 제목 일치로 일부 보완한다(추측: 묶음·이름 바뀐 레인은 못 채울 수 있음).
- 의견: 같은 메커니즘이 sync 길(옛 `landAwait`)의 병합기 재시작에도 있었고, landfly가 바퀴를 수십 번 도는 동안 열려 있는 상태를 디스크 파일 하나에 기대면서 창이 착지 시간 전체로 넓어졌다. Specula 불변식 후보: 「일지 cur를 지울 때 그 차례가 원격에 없거나 펜스로 지워졌다」, 활성 성질 「main에 든 묶음은 언젠가 done 기록」.

### S2. 착지 실행의 생존 판정이 실제와 어긋남(모름·끊김·신호)
- 메커니즘: 병합기는 워커의 착지 생존을 `hc exec`로 결과 파일·`hc get`으로 터미널을 읽어 짐작한다. 외부 응답의 판독(상한·not_found·신호 순서)이 틀릴 때마다 「살아 있는데 죽음」 또는 「죽었는데 모름」이 생겼다.
- 근거: `718688c`(hc exec 600초 상한), `aeecb40`(not_found를 모름으로 읽어 3.6시간 대기), `4f10122`·`767a5d1`(hc kill은 1초 뒤 KILL — trap 미실행), `a3c6b3a`(추측 일꾼 기계 꺼짐), `dc08d60`(hc get 해석 실패).
- 의견: landfly의 `flyTick`은 `landStep` 한 번을 바퀴마다 부르고 못 읽음 시작 시각을 `landrun`의 `miss` 칸에 둔다. 바퀴 간격(`merger_tick` 10초)과 실제 `hc exec` 걸린 시간(최대 40초+`hc get`)이 섞여 「5분」 창은 벽시계 기준이라 옛 landAwait(20번 연속)와 같지 않다 — 정확성 문제는 아님(펜스가 지킴). 다만 끊김 판정 → `landLost` → `unclaim` 실패 → S1로 이어지는 문이 이 묶음이다. `claimHeld`의 `landLive` idIdle(터미널 없음)을 「실행 끝남」으로 믿고 `unclaim`하는 것은 안전(늦은 push는 lease 거절).

### S3. 착지 중 줄을 바꾸는 다른 단계와 착지 결과의 교차(반송 두 번·결과 버림)
- 메커니즘: 착지가 도는 동안 같은 묶음 구성원의 큐 참조를 다른 길(지휘 withdraw·재제출·미리 훑기 반송·풀이)이 바꾸면, 착지 결과 판정이 「착지 실패」로 그 구성원을 또 반송하거나 남은 구성원을 줄였다.
- 근거: `feb0422`(withdraw → `gone()`), `c651c42`/`c542ad8`(서버 거절을 응답 끊김으로 → 두 번째 고침), `bd838f3`·`9427eeb`(착지 중 표식·갈아 끼움 표식 lease), `18dfa41`(재제출 응답 잃음).
- 의견: 옛 동기 길에선 착지 중에 `resolveTick`·`prescan`이 돌지 않았다. landfly는 착지 중 바퀴마다 이 둘을 돌린다(round.go:357-366) — 교차 창이 새로 열렸다. 감사 atpbq7h는 「착지 중 남이 main을 움직이면 prescan이 먼저 `conflictTake`, judge의 `conflictTake`가 『이미 푸는 중』」으로 반송 두 번이 없음을 확인했다. 남는 틈(추측): `gone()`은 ls-remote 실패 시 빈 값을 돌려 「빠진 구성원 없음」으로 읽혀, 이미 반송된 구성원이 든 묶음을 줄이기(cap)할 수 있다. 착지 중 표식은 착지 중 바퀴 내내 남고(landUnmark 건너뜀) 끝난 바퀴 다음에 지워진다 — 의도대로.

### S4. 추측 아이디(부모 트리+무리)의 부모 가정
- 메커니즘: 추측 결과는 `specID(부모 트리, 무리)`로 다시 쓰인다. 「착지 뒤 기준 트리 = 후보 트리」를 가정한 곳이 착지 스크립트 저장소에서 틀렸다.
- 근거: `100c0b5`(감사 atpbq7h 중간 1), `b4b6dcd`(같은 아이디의 미리 줄 추측 실패로 반송하지 않음), `0193454`·`07a99d4`(착지 스크립트 저장소 추측 실패·상한 다시 맡김 무한), `6cfc150`(끝낸 일꾼 작업 트리), `b04b65f`(환경 실패를 시험 실패로).
- 의견: 정확성은 main CAS와 트리 일치 기록이 지켜 「쓰이지 못하고 자원만 쥠」 꼴이다. landfly에 남은 틈(추측, Low): 착지 중 바퀴의 `landBehind`·`flyRow`는 `m.B`(flyLoad가 일지 기준으로 채움)를 쓰는데, 같은 바퀴 앞의 `prescan`(prescan.go:99)·풀이 시작(resolve.go:141)이 충돌을 찾으면 `m.B`를 원격 기준으로 덮는다. 기준이 그대로면 같은 값이라 무해하고, 착지가 이미 push했는데 결과를 아직 못 읽은 바퀴라면 맨 앞 행 아이디가 달라져 원격 맨 앞 추측 참조를 길 밖으로 치울 수 있다(뒤 무리 아이디는 후보 트리 부모라 그대로).

### S5. 착지 환경·기계 문제를 제출 탓으로 셈(멀쩡한 제출 반송)
- 메커니즘: 착지를 어느 기계·어느 셸에서 돌리느냐에 따라 같은 제출이 다르게 끝났고, 그 종료 코드를 판정이 「착지 실패」로 읽었다.
- 근거: `718688c` 중간 1(cd 1·127·옛 판 1), `d7fd4f6`·`af6c44d`(준비 훅 127 → 일시 실패 3번 → 반송), `e47c903`(TMPDIR), `9444f90`, `dc08d60`(124 일시 실패).
- 의견: landfly 길은 결과 판정을 `landStep`·`landParse`·`landFinish`로 옛 길과 공유해 새 구멍은 보이지 않는다. 다만 결과 꼴이 `nostart`·`nocmd`·`killed`·숫자 넷뿐이고 그 밖은 「결과 꼴 모름」 → 끊김(lost)이라, 워커 판이 앞선 새 꼴은 반송이 아니라 기계 빼기로 떨어진다(안전 쪽).

### S6. 일지·기록 파일의 비원자 쓰기와 고아 기록
- 메커니즘: 병합기 상태가 디스크 파일(cur·landrun·landdead·landnocmd·fail/<이름>)과 프로세스 기록(고아·keep)에 흩어져, 쓰다 끊기거나 남은 기록이 바퀴를 잘못 이끌었다.
- 근거: `dc08d60`(writeVia fsync), `123ace3`·`ddd951b`(고아 기록이 바퀴를 끝없이 쉬게), `c542ad8`(fail/<이름> 기록으로 앞 시도 가름), `d8da252`·`2c744a1`(기록 한 장으로 — 같은 뿌리 세 번째).
- 의견: landfly는 파일 하나(`landrun`)를 더했다. `flySave`가 실패해도 계속 가고(S1-2), `landdead`는 맨 앞 SHA별로 덮어쓰며, 판정 직전 landrun을 먼저 지운다. 재시작 정합은 `flyLoad`의 「차례 커밋의 부모 = 후보 가지 끝」 한 검사에 기댄다 — Specula 모델에서 「병합기 프로세스가 어느 줄 사이에서든 죽음」을 사건으로 두면 S1과 함께 덮을 수 있다.

## 4. 저장소·운영 감사 기록(착지 관련만)

저장소 `.qa/`에는 `2026-11-27/ht-overlap-fair` 하나뿐(무관). `docs/`에는 merger.md에 atpbq7h 언급 한 줄. 보고서 원본은 감사를 돌린 기계의 `~/.local/share/hc-fill/reports/`(맥 `audit.tsv`가 가리킴)에서 `hc exec`로 읽었다.

- **atp2f36-6o4owl**(ht-merger-land-offload @29906aa, 워커 기계): 높음 1·중간 1·낮음 2 — 「착지하면 안 된다」. 높음: hc exec 600초 상한으로 워커 착지가 한 번도 못 돎(실제 hc로 재현). 중간: 워커 시작 못 함(경로·127·옛 판)이 반송. 낮음: 죽은 실행의 pid·작업 트리 잔재(pid 재사용 시 3시간 대기 가능), 「차례를 지운 실행은 넣지 못함」을 실제 push로 확인하는 시험 없음. → `718688c`로 고침.
- **atp2sd0-1maiiu**(ht-land-run-killed @2465727, mini-m4): 중간 1 — trap이 앞일 자식 때문에 미뤄져 hc kill의 1초 뒤 KILL에 잘림(실측). 낮음 1 — 형제 레인과 merger.md 같은 줄 충돌. 덧붙임: `--rm` 때문에 착지 터미널 끝 기록(signal·reason)이 남지 않아 사고 원인을 못 가림(제안: `--rm` 빼고 읽은 뒤 `hc rm`) — **반영 안 됨**(현재 runRemote에 `--rm` 그대로). → `767a5d1`.
- **atpbq7h-jpym8t**(ht-merger-round-live 1차 @098743e, mini-m4): 중간 1(착지 스크립트 저장소에서 뒤 추측 못 씀 → `100c0b5`), 낮음 1(병합기 기계 직접 검증 착지는 여전히 바퀴를 세움 — 후속 레인 후보, **미해결**), 낮음 2(기계 죽음 뒤 같은 기준이면 뒤 추측 유지 — 지시문과 다름, 정확성 영향 없음), 낮음 3(`TestLandFlyOrderTable`은 칸을 시험 이름으로만 묶음, 「쉼 × 병합기 재시작」 칸 시험 없음 — **미해결**). 운영 상태 확인: 「옛 판이 착지 도중 죽었으면(일지 있음·landrun 없음) recover → landPrep이 그 차례를 기다리거나 치운다」 — S1에서 본 「recover가 먼저 일지를 지움」은 이 감사가 짚지 않았다. Specula는 「차례 lease·main CAS를 건드리지 않음」을 근거로 돌리지 않음.
- **atpbtnv-sd9vjx**(같은 레인 2차 @c890d5c): 높음 0·중간 0·낮음 3(앞 낮음 셋 그대로). 착지 스크립트 저장소에선 착지 중 `spec()`을 안 불러 착지 전 띄운 뒤 추측이 착지 끝까지 남지만 회귀 아님.

## 5. PR·이슈

- PR 189개(MERGED 181 · CLOSED 5 · OPEN 3). 병합기·착지 관련 제목 약 75개.
- 착지 수명 직접 관련(모두 MERGED): #43 ht-merger-land-offload, #53 ht-land-offload-lost, #54 ht-land-run-killed, #75 ht-merger-landon-env, #80 ht-merger-state-record, #89 ht-merger-withdraw, #99 ht-merger-dead-worker, #156 ht-merger-hook-env, #167 ht-merger-pick-one, #172 ht-merger-record-one, #178 ht-merger-same-tmp, #184 ht-merger-round-live(landfly).
- OPEN 3개(#187 ht-row-end-state, #188 ht-audit-carry-safe, #189 ht-prkey-thenmap)는 모두 hc-fill 쪽이고 `cmd/hc-merger`·`internal/landing`·착지 파일을 건드리지 않는다(파일 목록 확인). 착지·일지·표식 관련 **열린 미해결 PR 없음**. #184 본문에도 남은 문제 목록 없음(도구 관리 문구뿐).
- 이슈: `gh issue list --state all` 결과 **0건**.

## 6. 알려진 미해결(이 조사 기준)

1. 병합기 기계 직접 검증 착지(`runLocal`)는 여전히 바퀴를 세운다(atpbq7h 낮음 1).
2. `TestLandFlyOrderTable` 칸의 다음 상태를 실제로 단언하지 않고, 「쉼 × 병합기 재시작」 칸 시험 없음(atpbq7h 낮음 3).
3. 착지 터미널 `--rm`으로 끊긴 실행의 signal·reason 기록이 남지 않음(atp2sd0 제안 미반영).
4. 옛 동기 길과 손잡이 `merger_land_async`는 2026-12-15에 지울 예정 — 그 전까지 두 길이 같은 `landStep`·`landFinish`를 공유.
5. (이 조사의 추측) S1 — `landLost`의 `unclaim` 실패·`flySave` 실패·`flyLoad` 버림 뒤 `recover()`가 펜스 없이 일지를 지워 늦은 착지의 완료 기록을 잃을 수 있음. landon.go `landLost`의 주석 「landPrep이 기다리거나 치운 뒤 recover」는 round.go의 실제 순서(recover가 먼저)와 다르다.
6. (추측, Low) S4 — 착지 중 바퀴에서 prescan·풀이 시작이 `m.B`를 원격 기준으로 덮어 `flyRow` 아이디가 달라질 수 있음.

## 부록 B — 착지 수명(Q1·Q2·Q4) 원문


> 원래 경로 `~/.local/share/specula/runs/merger-landfly-1201/merger-land-fly/.specula-output/work/deep-lifecycle.md`에 쓰려 했으나 편집 가드(cotenant-guard)가 막았다.
> 까닭: 환경의 `GIT_CEILING_DIRECTORIES=…/merger-land-fly` 때문에 상위 `~/.local/share/specula/.git`을 git이 열지 못했다.
> 가드를 우회하지 않고 이 임시 경로에 같은 내용을 썼다. 옮기는 것은 지휘가 정한다.

대상: `source/` (커밋 100c0b5), `cmd/hc-merger` 워커 착지 flight. 읽기 전용 — 소스는 고치지 않았다(`git status` 빈 값 확인).
줄 번호는 모두 `source/` 기준.

## 0. 시험 실행

`go test ./cmd/hc-merger -run 'TestLandFly|TestLandOn' -count=1` (약 120초)

- `TestLandFly*` 9개는 모두 통과했다.
- `TestLandOnWorkerSetupNoCmd` 하나가 실패했다(`landon_env_test.go:83`). 사건 글에 명령 이름이 `?`로 찍혔다.
  - 까닭: 이 맥의 bash는 한국어 로캘이라 「`bash: 줄 1: X: 명령을 찾을 수 없음`」으로 찍는다(실측). `missingRe`(`landrun.go:136`)는 영어 「command not found」만 읽는다.
  - flight 수명과는 상관없다. 다만 한국어 로캘 bash를 쓰는 워커에서는 nocmd 사건의 명령 이름이 늘 `?`가 된다(실제 제품 빈틈, 낮음).

## 1. 바탕 — 두 번 넣기를 막는 장치는 둘이다

1. **착지 차례 lease**
   - 차례를 올릴 때는 「없을 때만」 lease로 올린다(`landon.go:443`).
   - 워커 push는 「차례 삭제 + 본 값 lease」를 함께 싣는다(`landon.go:452`). 그 인자는 `landpush.go:22-25`에서 `--atomic`과 같은 push에 실리고, 다시 시도하는 push2에도 그대로 실린다(`landpush.go:45-52`).
   - 차례가 바뀌었거나 지워졌으면 push는 거절된다. 그러면 lease 대조에서 종료 6이다(`landpush.go:96-111`).
   - 워커 쪽은 시작할 때도 `got != cm`이면 착지하지 않는다(`landrun.go:71-74`).
2. **큐 lease**(차례와 따로)
   - exbuild가 묶음 구성원마다 `:q --force-with-lease=q:s`를 싣는다(`meta.go:124`). 그래서 한 번 들어간 묶음의 큐 표식은 같은 원자 push로 지워진다.
   - 그 뒤 같은 묶음을 싣는 push는 어느 기계에서 오든 거절된다.
   - 이미 들어간 묶음을 다시 rebase하면 `cand == 원격 기본`이 된다. 이때 `landPush`는 「이미 들어감 → 0」으로 끝나고(`landpush.go:82-91`), main은 움직이지 않는다.

- 바퀴 겹침은 일꾼마다 `candidate.lock`(`main.go:535-541`)으로 막는다. 두 바퀴가 동시에 돌지 않는다.
- 판정 순서:
  - `judge`와 `recover`는 종료 코드보다 **증거(refs/hc-landed/<제출 ID>가 main 조상인가)를 먼저** 본다(`judge.go:41-88`, `judge.go:249-285`).
  - 워커 착지는 제출 ID가 없는 손 제출이 든 묶음을 맡지 않는다(`landon.go:136-140`). 그래서 워커 착지 판정은 늘 증거로 한다.

## Q1. 같은 묶음이 두 번 들어가나 / 첫 실행이 아직 넣을 수 있는데 두 번째 착지가 뜨나

**판정: 깨질 수 없다.**

- 두 번째 착지를 띄우려면 새 차례 push(lease 「없음」)가 성공해야 한다(`landon.go:443`). 성공했다는 것은 첫 차례 cm1이 이미 지워졌다는 뜻이다.
- cm1을 지우는 길은 둘뿐이다. ① 병합기 `unclaim`(본 값 lease, `landon.go:303-312`) ② 첫 실행 자신의 성공 push.
  - ①이면 첫 실행의 push는 차례 lease에 막힌다(값이 cm2이거나 없음 → 종료 6).
  - ②이면 묶음은 이미 들어갔다. 이어지는 착지는 큐 lease에 막힌다.
- 이론상 남는 경우는 ABA 하나다. cm2가 cm1과 같은 SHA가 되려면 같은 기계·같은 경로·같은 `at=` 초·같은 커밋 시각이어야 한다(`landon.go:441`). 다시 띄우는 것은 빨라도 다음 바퀴(1분 뒤)이므로 생기지 않는다.

crash 지점별 실행 순서와 결과:

| crash 지점 | 다음 바퀴의 길 | 두 번 넣기 | 비고 |
|---|---|---|---|
| jwrite 뒤, 차례 push 전 (`round.go:434` → `landon.go:443`) | landrun 없음 → `recover`: main에 없음 → `fin` → 처음부터 | 없음 | 원격에 아무것도 없다 |
| 차례 push 뒤, hc run 전 (`:443`~`:462`) | `recover` → fin → 같은 묶음을 고름 → `landPrep`: 차례 있음 → `claimHeld`: 터미널 없음(idIdle) → 「실행 끝남」 → unclaim → 새로 띄움 | 없음 | 죽은 일꾼의 `hc run` 자식이 늦게 터미널을 띄워도, 그 실행은 차례를 fetch하지 못하거나(지워짐) `got != cm`이라 착지하지 않는다(`landrun.go:54-56,71-74`) |
| hc run 뒤 ~ landStep 한 번 읽는 중 ~ flySave 전 (`:462`~`:470`) | landrun 없음·cur 있음 → `recover`가 차례를 지우지 않고 「main에 없음 → 처음부터 → fin」(`judge.go:270-286`). 다음 `landPrep`이 차례를 보고, 그 실행이 살아 있거나 모르는 동안(최대 at+landWait) 기다린다(`landon.go:252-279`) | 없음 | **완료 기록이 빠질 수 있다 → Q2 E2**. 병합기 재시작(SIGTERM)은 `onSignals`가 자식을 끄고 곧 `os.Exit`한다(`main.go:144-152`). 그래서 이 창(landStep의 hc exec, 최대 40초)이 실제 재시작에서 열린다 |
| flySave 실패 (`landfly.go:94-96`) | 위와 같다 | 없음 | Q2 E1 |
| flySave 뒤 | flyLoad가 이어받는다 → flyTick | 없음 | `TestLandFlyRestartLandsOnce` |
| flyTick: landrun 지우기(`landfly.go:165`) 뒤, landFinish/landLost 전 | cur만 남음 → `recover`(차례를 지우지 않음) | 없음 | 그 실행이 결과를 내고 끝났으면(stepDone+rc) 더 넣을 수 없다. 끊김 판정(miss·시간 넘김·killed)이었으면 아직 살아 있을 수 있다 → Q2 E4 |
| landFinish 안, 로그 끝 붙인 뒤 unclaim 전 (`landon.go:483-489`) | 위와 같다 | 없음 | 끝난 실행이다(결과 파일이 있음) |
| landLost: unclaim 전 (`landon.go:354-361`) | 위와 같다 | 없음 | Q2 E4와 같은 창 |
| landLost: unclaim 뒤, recover 전 | `recover`: 차례는 이미 없다 → 바른 판정 | 없음 | 이것이 설계가 뜻한 순서다 |
| judge 중 (proofload·fetch 실패, 또는 crash) | cur만 → `recover`가 같은 증거로 판정 | 없음 | 끝난 실행 — 다른 판정은 「실패 → 반송」 대신 「처음부터 다시」(한 번 더 착지)뿐 |
| fin 안(가지 지운 뒤 cur 지우기 전 등) | `recover`: 제출 ID가 있는 구성원은 증거로 본다. 가지가 없으면 jC(`judge.go:260-265`) | 없음 | |
| 「결과 읽기 5분 못 닿음」으로 끊김 선언, 워커는 살아 돌아옴 | unclaim 성공 → recover → 처음부터 → 다음 바퀴에 다른 기계(landDead) | 없음 | 돌아온 워커의 push는 종료 6(차례 lease). 그 결과 파일은 아무도 읽지 않는다(무해) |

- 착지 스크립트 저장소(`landHook`, `land.go:242-310`)는 `HERDR_LAND_PUSH_EXTRA`를 스크립트에 넘긴다(`land.go:268-286`). 원자 push는 **그 스크립트가 지킨다**(병합기 코드 밖의 신뢰 경계, 이 분석으로 확인하지 않았다).
- 덧붙임: prescan(`prescan.go:99-107`)은 착지 중인 맨 앞 제출도 훑는다.
  - 기준이 밖에서 움직였을 때만 해당한다(병합기가 켜져 있으면 HERDR_LAND=1 관문 밖의 push).
  - 그때 `conflictTake`/`fail`이 그 제출을 풀이·반송으로 넘길 수 있다.
  - 하지만 fail의 push와 워커 push는 같은 큐 lease(`result.go:293` · `meta.go:124`)를 다투므로 서버에서 하나만 이긴다.
  - 워커가 이기면 fail은 default 길로 사건 없이 끝난다(`result.go:313-317`). 그래서 두 번 넣기도, 들어간 것의 반송도 없다(낮음, 기록만).

## Q2. 끝날 때 잘못 판정되나 — 「일지는 있고 landrun은 없는 바퀴」

**판정**

- (a) 들어간 묶음이 실패·반송으로 판정되는가: **깨질 수 없다.** judge와 recover가 증거를 먼저 본다(`judge.go:41-88`, `:249-285`). 반송(fail)도 큐 lease를 다툰다.
- (b) 안 들어간 묶음이 완료로 기록되는가: **깨질 수 없다.** done은 증거가 있을 때만 부른다(제출 ID 표식은 main push와 원자).
- (c) **들어간 묶음의 완료 정리(done)가 영영 빠질 수 있다: 깨질 수 있다(확인됨).**

실행 순서(E1 기준 — 다른 진입점도 3단계부터 같다):

1. 바퀴 R0의 `runRemote`가 차례 cm1을 올리고 워커 v1에 착지를 띄운다(`landon.go:443,462`). `flySave`가 실패한다(`landfly.go:94`). → landrun 없음, cur 있음, 차례 cm1 있음, v1은 도는 중.
2. R1: `flyLoad`가 파일이 없어 `m.fly = nil`이 된다(`landfly.go:103-105`). `round.go:324`가 `recover()`를 부른다.
3. `recover`: 증거가 없다(아직 안 넣음) → `continue` → `fin()`이 후보 가지와 cur를 지운다(`judge.go:250-256,286`). → 「처음부터」. 차례는 건드리지 않는다.
4. R1이 이어서 `pickBatch`로 같은 묶음을 고르고 `jwrite`로 cur를 다시 쓴다(`round.go:434`). 이어 `landGo → landPrep`이 차례 cm1을 본다. `claimHeld`: v1이 살아 있음 → wait → `fin()`(cur를 다시 지움) + defer(`landon.go:245-247`). R2, R3…도 같다.
5. v1이 push에 성공한다. 원자 push가 main·큐 표식 삭제·기록 → merge-done·lane 가지 삭제·hc-landed/<ID>·작업 표식·차례 삭제를 함께 한다(exbuild `meta.go:121-141`).
6. 다음 바퀴: 큐에 그 제출이 없고, cur도 landrun도 차례도 없다 → 아무도 `done()`을 부르지 않는다.

빠지는 것(`done`, `result.go:112-198`이 하던 일):
- 레인 착지 표식 `refs/hc-landed/<레인>/<초>`(`result.go:172-182`). 병합기 안 착지(`mgx=1`)에서는 레인 쪽 landPush도 그 표식을 싣지 않는다(`landpush.go:28-36`).
- 병합기 일지 「착지」 줄(`jonce`, `:188`).
- 보낼 함·레인 알림 「착지」 사건(`outbox` + `send`, `:192-195`).
- `<레인>.tr` 일시 실패 횟수 지우기(`:187`), 그리고 judge 쪽 `capEnd`(cap·solo 파일).

남는 것은 원격 정리 참조다(exbuild가 한 원자 push로 했다): main, 큐 삭제, merge-done, hc-landed/<ID>, 작업 표식.

보상 장치:
- 병합기 안에는 없다. 큐가 사라져 `existing()`(`judge.go:436-446`) 길에도 안 들어온다. 일지·표식을 다시 맞추는 훑기도 없다.
- hc-fill은 착지를 주로 레인 표식으로 본다. 대체 판독은 「main의 접수 뒤 커밋 제목 머리 `<레인>:`」(onlandHit, `cmd/hc-fill/onland.go:105`, `stall.go:40-49`)이다. 그래서 일부(--on-land·멈춤 판정)만 그 길로 풀리고, status_done(레인 표식만 봄)·병합기 일지 통계·레인 알림은 빠진 채 남는다.
- cap·solo가 남으면 다음 묶음 크기가 줄어든 채 이어질 수 있다(작음).

landLost와 순서 비교:
- landLost는 **unclaim 먼저 → recover**다(`landon.go:361-367`). unclaim이 성공하면 그 실행은 더 넣을 수 없으므로 recover의 「처음부터」가 안전하다.
- 반면 「cur만 있는 바퀴」의 recover는 차례를 모른 채 버린다. 그래서 순서가 뒤집힌 것과 같다.
- `landLost`가 unclaim에 실패하면 cur를 두고 끝나는데, 주석(`landon.go:361` 「landPrep이 기다리거나 치운 뒤 recover」)과 달리 **다음 바퀴는 `round.go:324`의 recover를 landPrep보다 먼저** 돈다. 주석이 실제 순서와 다르다.

이 틈의 진입점:

| 진입점 | 옛 동기 길(손잡이 0)에도 있나 | 새 길에서 새로 생김 |
|---|---|---|
| E0 `landAwait` 도중 병합기 일꾼 crash·재시작(최대 landWait 내내 창이 열림) | **있음(가장 큰 창)** | 새 길은 이 창을 [hc run, flySave]로 줄였다 |
| E1 처음 flySave 실패(`landfly.go:94`, `landon.go:470`) | 없음 | 새로 생김 |
| E2 hc run 뒤 ~ flySave 전 crash(landStep 최대 40초 포함, SIGTERM은 곧 exit `main.go:150-151`) | (E0에 포함) | 새로 생김(작은 창) |
| E3 flyLoad가 기록을 버림(`landfly.go:113-121`): ① parseFlight 실패 ② `rev-parse cm^`·`refs/heads/<br>`가 **일시 git 실패**(rc≠0이면 모두 「안 맞음」 — 「모름」을 「아니오」로 읽음, recover는 rc 1과 그 밖을 가른다 `judge.go:261-269`) ③ 부모≠후보 ④ jB 빈 값 ⑤ cur 없음 | 없음 | 새로 생김 — ②가 가장 쉬운 문 |
| E4 끊김 판정(miss 5분·시간 넘김·killed) 뒤 landrun을 이미 지운 상태(`landfly.go:165`)에서 ⓐ crash가 unclaim 전 ⓑ unclaim 실패(ls-remote·lease push 실패 — 「결과 읽기 못 닿음」과 같은 망 장애일 때 함께 일어나기 쉽다) | ⓑ 있음(`landAwait` → landLost 같은 코드) | ⓐ는 landrun을 판정 앞에서 지우는 순서 때문에 새로 생김 |

- 판정 뒤 일시 실패(judge의 proofload·fetch 실패 → cur만 남김)는 실행이 이미 끝났으므로(stepDone+rc) 더 넣지 않는다. recover의 판정도 같다 — 틈이 아니다.
- 반대쪽, 곧 끝난 실행이 실패였는데 recover가 「처음부터」로 버린 경우(E1~E4의 실패 끝): 그 실패 판정(반송·try 횟수·묶음 줄이기)이 빠지고 한 번 더 착지한다. 정확성 문제는 아니고 낭비 한 번이다.

## Q4. 착지 중 상태가 영원히 안 끝나나

**판정: 「flyTick이 도는 한」은 끝난다(상한이 걸린다). 다만 flyTick까지 못 가는 바퀴가 이어지면 flight는 그대로 얼어 있고, 그동안은 병합기 전체가 서 있다. 한 가지 자가 회복 못 하는 길이 있다(낮음).**

- flyTick의 상한(`landfly.go:150-159`):
  - 결과 있음 → 끝.
  - stepRun → `now − t0 > landWait()`이면 「시간 넘김」으로 끝. t0는 파일에 적힌 절대 시각이라 바퀴가 쉬었다가 돌아와도 바로 걸린다.
  - stepMiss → 처음 못 읽은 때부터 `landMiss×landPoll`(300초)이면 끝. stepRun이 되면 0으로 돌린다.
  - landWait는 하루를 넘지 않는다(`landon.go:283-288`).
  - flySave가 실패해도 옛 파일은 그대로다(writeVia는 tmp → place). 그래서 miss 시각만 늦어지고 t0 상한은 그대로 걸린다.
- flyTick 앞에서 바퀴가 끝나는 길(`round.go`):
  - rbabort 실패 `:309-312`, wtclean 실패 `:320-323`, ls-remote 실패 `:328-333`, 켬 표식 없음 `:342-345`, 제출 기록 fetch 실패 `:350-356` → 쉬고 다음 바퀴.
  - status가 더럽거나(`:317-319`) 켬 표식이 다른 기계(`:336-341`)면 die.
  - 모두 병합기 전체가 서는 길이다. 풀리면 첫 flyTick에서 t0 상한이 곧 걸린다.
  - 오래 끈 뒤(하루 넘게) 결과 파일이 그 워커의 다음 land-run의 `landSweep`(`landrun.go:153-163`)에 지워질 수 있다. 그때는 「결과 없이 끝남」 → landLost → unclaim: 넣었으면 차례가 이미 없어 true → recover → 증거 → done. 바르게 끝난다.
- landrun과 cur가 어긋나는 경우:
  - 띄움~landrun 쓰기 사이 crash(E2): flight가 아니라 「cur만」이 된다 → recover → `landPrep`/`claimHeld`가 `at` 기준 landWait까지 기다린 뒤 치운다(`landon.go:269-271`). 상한은 걸린다(완료 기록이 빠지는 것은 Q2).
  - judge와 landrun 지우기 사이: 순서가 반대(지우기가 먼저 `:165`)라 그 꼴은 없다.
  - landrun은 있고 cur가 없는 꼴: flyLoad가 버린다(`:115,120-121`). 그 실행은 `landPrep`이 기다린다.
- 손잡이를 중간에 0으로: flight는 손잡이를 보지 않는다(`landfly.go:18-19`, flyLoad에 손잡이 검사가 없다). 그대로 끝까지 간다. 새 착지만 옛 길이 된다.
- 차례 커밋의 부모 ≠ 후보: flyLoad가 버린다 → recover → 「cur만」 길. 끝나기는 하지만 Q2 E3이다.
- 일지 제출 기록을 못 읽음(`readMeta` 실패):
  - flyLoad는 기록을 두고 `m.fly = nil`(`landfly.go:110-112`) → recover도 `!ok` → 쉼(`judge.go:223-226`) → 바퀴 끝. flyTick이 돌지 않으니 상한도 안 걸린다.
  - 그런데 제출 기록 fetch(`round.go:350-356`)는 recover **뒤**에 있다. 그래서 로컬 기록 객체가 없어서 생긴 실패라면 스스로 풀리지 않는다(영원히 쉼 + 사건은 deferNote 몫). 옛 길의 recover와 같은 순서라 새로 생긴 것은 아니다.
  - 이 병합기 클론이 cur를 쓸 때 그 객체를 받아 두었으므로 실제로는 드물다(낮음).
- 켬 표식이 다른 기계로 옮겨지면 이 병합기는 die를 되풀이하고 flight는 그대로 남는다. 새 병합기는 자기 일지 폴더에서 같은 큐를 고르고 차례를 기다리거나 치운다. 그 실행이 넣었으면 그 완료 정리는 Q2처럼 빠진다(운영 사건, 낮음).

## 추가 — 다음 바퀴의 일관성, 손잡이 0 길과 같은 판정인가

- 끝난 바퀴의 정리:
  - 판정 끝에 `fin`(cur·후보 가지)과 landrun 지우기가 모두 끝나면 다음 바퀴는 recover가 할 일 없음 → `landUnmark` → `pickBatch`로 새로 시작한다. 일관된다.
  - 판정이 일시 실패로 cur를 남기면 다음 바퀴는 recover로 같은 증거 판정을 한다(일관됨, 끝난 실행이라 안전).
- flyTick이 되살리는 것: lgf, ls0(=t0), vw.why, lclaim, mlab, mbn, mq. flyLoad가 되살리는 것: b(jload — q,s,l,m,d,v,p,ow,owr), br, B.
- judge·fail·done·conflictTake·writeCap·jround가 쓰는데 **되살리지 않은 필드**:
  1. `m.vw.id`·`m.vw.mach`(`landfly.go:145`는 why만 넣는다).
     - 맨 앞 추측이 통과했는데 병합기 기계에 준비 훅 명령이 없어(`landon.go:318` nc≠"") 워커로 간 착지에서는 결과가 갈린다. 동기 길의 vtag는 「, 검증 건너뜀(추측 <id> · <기계>)」, 착지 중 길은 「, 직접 검증(<why>)」 또는 빈 값(`why.go:76-`).
     - 일지 까닭 글만 다르고 판정은 같다.
  2. `m.stk`(쌓인 제출 표).
     - `queue()`→`stackOrder`(`stack.go:50,105`)만 채우는데, flight 바퀴는 flyTick 전에 queue를 부르지 않는다.
     - 그래서 doneAll의 「, 쌓임 <선행>」(`judge.go:342-344`)과 jround 구성원 꼬리표(`jround.go:41-46`)가 빠진다. 글만 다르다(git grep으로 그 글을 읽는 코드가 없음을 확인).
  3. `m.ls0`: 동기 길은 landGo 처음(`landfly.go:54`), 착지 중 길은 hc run 뒤(`landon.go:470`)의 시각이다. 일지 「착지 시작」 칸이 수 초 차이 난다.
  4. `m.qs`: 착지 중 길은 판정 바퀴의 새 ls-remote, 동기 길은 착지 전 바퀴 처음의 것이다. done의 `prLane`/`prNote`(`result.go:131,191`)에 쓴다. 착지 중 길이 더 새 값이다.
  5. 판정에 안 쓰여 상관없는 것(확인함): hb·btree·C0·ex·mjx·stree·sfid·sparts·bj/bd/bv/bp·capTo(judge는 `writeCap(len(m.b)-1)`).
     - `m.B`=jB는 동기 길의 바퀴 기준과 같은 값이다(conflicts·fail 글).
     - conflictTake는 `m.O`를 받는다. 손잡이(loadKnobs `round.go:334`)는 flyTick 전에 읽는다.
- 판정이 같은가: 같은 사건 순서에서 결과 갈래(완료·반송·줄이기·일시 실패·lease 6·거둠·끊김)는 같다. 다른 것은 일지 글 세 가지(1~3)뿐이다.
- 사소한 것: flight 바퀴의 prescan이 충돌을 찾으면 `m.B = B`(`prescan.go:99`)로 바꾼다. 그 뒤 landBehind의 기준·flyRow 부모가 그 값이 된다. 바깥 push로 기준이 움직였을 때만 생기고, 추측 아이디가 달라져 길 밖으로 치워질 뿐이다.

## 확인된 결함 후보

1. **[중간] 착지 중 기록이 없는데 cur가 있는 바퀴의 `recover`가 살아 있는 착지 차례를 무시하고 일지를 버린다.**
   - 그 실행이 나중에 넣으면 done()의 레인 표식·병합기 일지 「착지」·레인 알림·tr/cap 정리가 영영 빠진다.
   - 진입점: E1 flySave 실패, E2 hc run~flySave 사이 crash(재시작 SIGTERM 포함), E3 flyLoad 버림(특히 일시 git 실패를 「안 맞음」으로 읽음), E4 끊김 뒤 unclaim 실패·unclaim 전 crash(landrun을 판정 앞에서 지우는 순서). 동기 길에도 E0·E4ⓑ로 이미 있다.
   - 차례 커밋 메시지에 machine·at·lane·path가 있다(`landon.go:441`). 그래서 「cur + 부모=후보인 차례」를 보면 flight를 다시 세우거나, 최소한 recover가 그 차례가 풀릴 때까지 cur를 버리지 않는 구조로 바꾸면 막힌다(구조 문제 — 덧대기 말고 지휘 판단).
2. **[낮음] `landon.go:361` 주석과 실제 순서가 다르다.** 다음 바퀴는 recover가 landPrep보다 먼저다(`round.go:324`).
3. **[낮음] flyLoad가 `rev-parse` rc≠0(rc 1과 일시 실패를 가리지 않음)이면 기록을 버린다**(`landfly.go:113-121`). 결함 1의 E3 문이다.
4. **[낮음] 착지 중 길의 일지 글이 동기 길과 다르다:** vw.id·mach, m.stk(쌓임 꼬리표), ls0 시각.
5. **[낮음, 기존] 일지 제출 기록 객체가 없으면 recover·flyLoad가 쉬기만 하고, 받는 fetch는 그 뒤에 있어 스스로 풀리지 않는다**(`round.go:324` vs `:350`).
6. **[낮음, 범위 밖] 한국어 로캘 bash의 「명령을 찾을 수 없음」을 `missingRe`가 못 읽어 nocmd 명령 이름이 `?`가 된다**(`landrun.go:136`, 시험 `TestLandOnWorkerSetupNoCmd`가 이 맥에서 실패).

## TLA+로 볼 가치가 있는 열린 질문

- 상태 변수:
  - 원격: main, queue[q], claim, hcLanded[id]
  - 병합기 로컬: cur, landrun, candBranch
  - 워커 실행 집합: 각 실행의 {cm, phase ∈ fetch/verify/push/done, alive, reachable}
  - 완료 기록: journal[id], laneMark[ln]
- 행동: 바퀴의 모든 단계 사이 crash, 망 단절(병합기↔origin, 병합기↔워커 따로), unclaim 성공·실패, flySave 실패, git 일시 실패.
- 불변식·성질 후보:
  - `NoDoubleLand`: 한 큐 항목의 내용이 main에 두 번 들어가지 않는다. 차례 lease만으로 되는지, 큐 lease까지 필요한지를 따로 끄고 보기.
  - `SingleWriter`: 실행 둘이 동시에 push 가능 상태(claim = 자기 cm)가 아니다.
  - `NoFalseBounce` / `NoFalseDone`.
  - `DoneComplete`(성질): main에 든 묶음은 언젠가 journal·laneMark가 있다. 결함 1의 반례가 나와야 한다 — 고친 설계의 검증용.
  - `FlightTerminates`(약한 공정성: 바퀴가 flyTick까지 간다): landrun은 t0+landWait 안에 사라진다.
- 열린 질문:
  1. 「cur만 있는 바퀴에서 차례를 보고 flight를 다시 세움」으로 고치면 DoneComplete가 서는가? 같은 차례를 두 바퀴가 이어받는 꼴(이어받기 + landPrep unclaim 경합)이 새로 생기지 않는가?
  2. landLost에서 「landrun 지우기를 unclaim 성공 뒤로 미룸」만으로 E4가 닫히는가?
  3. ABA(cm2 = cm1)가 정말 불가능한 시간 가정이 무엇인가(모델에 at 해상도를 넣어).
  4. 밖에서 기준이 움직였을 때 prescan의 fail·conflictTake와 착지 중 워커 push의 경합이 NoFalseBounce를 지키는가(풀이가 이미 든 제출을 다시 넣는 길 포함).

## 부록 C — 추측·표식·설계 표(Q3·Q5) 원문


> 이 파일은 원래 `~/.local/share/specula/runs/merger-landfly-1201/merger-land-fly/.specula-output/work/deep-spec-marks.md`에 쓸 것이었다.
> 편집 가드(cotenant-guard)가 「~/.local/share/specula/.git 을 git이 저장소로 열지 못했다 — 사람에게 알려라」로 막아 임시로 여기 둔다. 셸의 git은 그 저장소를 정상으로 연다(`rev-parse` 성공).

대상: `source/` (HEAD 100c0b5), `cmd/hc-merger` 착지 중 바퀴. 읽기 전용 분석이다. 실측은 저장소 밖 임시 사본(`/tmp/lfx`, 끝난 뒤 지움)에 장면 시험 셋을 더해 돌린 것뿐이고, 저장소 파일은 고치지 않았다.

## 한 줄 판정

| 질문 | 판정 |
|---|---|
| Q3 안전: 뒤 추측이 검증한 트리와 다른 기준 트리에서 「검증됨」으로 쓰이나 | **깨질 수 없다.** 아이디가 우연히 맞아도 착지 단계의 트리 대조(바이트까지 같은 트리 + 원격 기록)가 따로 막는다. 두 번째 방어가 맞다 |
| Q3 fly 행이 원격에 저장되나 / 착지 실패 뒤 맨 앞을 거짓 「통과」로 읽나 | **없다.** fly 행을 push하는 길은 없고, 실패 뒤 바퀴는 원격 기록으로만 판정한다 |
| Q3 specLoad 실패 바퀴 | **안전.** 아무것도 짓지도 지우지도 않는다(`freezeClear`만 한다) |
| Q3 착지 중 바퀴의 specClean이 착지 전 뒤 추측을 지우나 | **지운다 — 확인된 결함(효율 퇴행).** 혼자 맨 앞인데 그 제출이 지금 기준 위가 아니면 생긴다. 실측: 동기 길 `fast|c` → 비동기 길 `verify|c` |
| Q5 표식 계약(새 커밋은 종료 2, 같은 커밋은 아무것도 안 함) | **안전은 지켜지고, 안내 계약은 깨질 수 있다.** landMark 실패, landrun을 잃은 고아 착지의 깜박임 창에서 새 커밋이 받아진다. 감사받은 커밋 대신 재제출 커밋이 착지되는 길은 없다(큐 lease) |
| Q5 착지 중 바퀴의 prescan이 착지 중인 묶음을 가져가나 | **가져간다 — 확인된 결함(중간).** 실측: 착지 도중 `refs/merge-failed/…-a`로 반송됐다. 알림과 원격 결과는 맞는다(fail의 원자 lease, 사건은 push 뒤에 쓴다) |

---

## Q3. 착지 중에 지은 뒤 추측의 정확성

### 3-1. 두 번째 방어: 트리 대조 (판정: 안전)

근거:
- **추측 아이디** = sha256(부모 트리 + " " + 무리 열쇠) (`spec.go:108-111`).
  - fly 행: 아이디는 `specID(m.btree, key0)`, tree는 `f.ctree`(후보 가지 트리), commit은 `f.cand`다(`landfly.go:218-223`).
  - 뒤 무리: 부모 트리가 ctree인 아이디를 받는다(`spec.go:209-212` — 통과 행이면 `cur = r.tree`).
- **통과 기록을 쓰는 곳은 추측 일꾼 하나뿐이다.**
  - `specWrite`가 spec 참조가 그 커밋 그대로인지 확인한 뒤 그 추측 커밋의 트리로만 `verified.Record`를 쓴다(`specverify.go:286-300`).
  - 다른 길은 없다. `verified.Record`를 부르는 곳은 이 한 곳뿐이다(grep으로 확인).
- **착지 쪽 대조는 두 겹이다.**
  - (가) `hc-lane land`의 `verifiedEnv(cand)`(`cmd/hc-lane/landverified.go:32-52`): rebase한 HEAD 트리가 `HERDR_SPEC_TREE`와 다르면 넘기지 않는다. 같아도 원격 기록이 있고 검증 스크립트 blob이 같을 때만 `HERDR_VERIFIED_TREE`를 둔다.
  - (나) 검증 스크립트(`.claude/herdr-verify.sh:22-29`): 지금 `HEAD^{tree}`가 같고, 추적 파일이 깨끗하고, 원격 기록이 아직 있을 때만 건너뛴다.
- 착지 중 바퀴에서 `spec()`의 반환은 버려진다(`landfly.go:210`). `m.stree`는 착지 중 바퀴에서 쓰이지 않는다. `landGo`는 착지 중이 아닌 바퀴에서만 돈다(`round.go:365-368`, `479`).

사건별 실행 순서:
- **착지 실패(반송):** flyTick → landDone → judge → fail(`judge.go:133`·끝)
  1. 다음 바퀴(착지 중 아님)의 길은 기준 트리 → 다음 맨 앞 b다. 부모가 ctree인 c 추측은 아이디가 달라 길 밖이다.
  2. 그래서 specStale이 지운다(`TestLandFlyFailStalesBehind`).
  3. 혹시 아이디가 겹쳐도 (가)·(나)가 트리 불일치로 직접 검증한다.
- **끊김(landLost, `landon.go:353-369`):** 차례를 치우고(unclaim) → recover → fin.
  1. 다음 바퀴에 같은 묶음, 같은 기준으로 후보를 다시 짓는다. 묶음이면 같은 트리, 혼자면 원본 SHA 그대로다.
  2. ctree가 같으니 착지 중에 지은 뒤 추측 아이디도 같다. 그 추측은 검증한 바로 그 트리로만 쓰인다.
- **기준이 움직임(관계없는 push):**
  1. 착지는 새 기준에 rebase한다(main CAS).
  2. 착지 뒤 기준 트리 ≠ ctree라 아이디가 다르다. 그 추측은 길 밖이다(`TestLandFlyBaseMoved`).
- **워커가 죽어 다시 착지:** 위 끊김과 같다. 차례 lease(`landon.go:441-447` — 차례 커밋을 `--force-with-lease=<차례>:`로 올림, 착지 push가 `:<차례>`를 본 값 lease로 지움, `landon.go:452`)가 두 실행이 함께 넣는 것을 막는다.
- **착지 스크립트 저장소:** 착지 중 바퀴는 뒤 추측을 짓지 않는다(`landfly.go:185-193`).
  - specClean·offPathKill도 돌지 않으니 착지 전 추측을 건드리지 않는다.
  - 스크립트가 후보 위에 커밋을 더 얹어도, 착지 스크립트 길의 `verifiedEnv("")`(`cmd/hc-lane/land.go:197`)는 트리 대조를 검증 스크립트 (나)에 맡긴다.
  - 남는 위험: 다른 저장소의 착지 스크립트·검증 스크립트가 (나)의 트리 대조를 빠뜨리면 이 방어가 그 저장소 스크립트에 달린다. 이 저장소 스크립트는 지킨다.

보상 장치: 트리 키 기록, 착지의 트리 대조, 검증 스크립트의 트리 대조, main CAS, 차례 lease, 큐 lease.

### 3-2. fly 행의 처리 — 원격에 저장되거나 거짓 「통과」가 되는 길 (판정: 없음)

fly 행: `state=specPass`, `fly=true`, `commit=f.cand`. 원격 추측 행과 아이디가 같다. `specWalk`의 `by` 맵은 뒤에 넣은 행이 이긴다(`spec.go:194-197`). flyRow는 specLoad 행들 뒤에 붙으니(`specrun.go:79`) 길에서는 fly 행이 맨 앞 자리를 차지한다.

| 함수 | fly 행/specFly 처리 | 근거 |
|---|---|---|
| specBuild | 줄이 없는(row nil) 마지막 자리만 짓는다. fly 행은 늘 st[0]에 있어 짓지 않는다 | `specrun.go:120-123`, `423-483` |
| specRedo·workerRedo·specBusyRedo | specFrontRedo가 통과 행이면 곧바로 돌아온다 | `specfront.go:202-203` |
| specKill(offPathKill·preempt) | `state==specRun`만 본다. fly 행의 아이디는 keep에 든다 | `frontsteady.go:320-325`, `357` |
| preempt 부르기 | `len(st)==1`일 때만 부른다. 착지 중 바퀴의 st는 늘 2 이상 | `specrun.go:128` |
| shardStep·shardBusyRedo | `st[0].row.state != specRun`이면 돌아온다 | `specshards.go:283-285`, `318-320` |
| shardSettle | `r == front`(fly 행 포인터)만 뺀다. 같은 아이디의 원격 맨 앞 추측은 나눔 몫이 다 끝났으면 메모리 안에서만 모름으로 바뀐다. 원격 쓰기는 없다 | `specshards.go:95-117` |
| specClean / specStale | fly 아이디는 길 위라 stale이 아니다. keepID·keepTree에 들어 같은 아이디의 원격 추측, spec-fail, verified/<ctree>가 지워지지 않는다 | `spec.go:257-271`, `specrun.go:542-575` |
| freezeAt | specFly → `freezeClear`(얼린 맨 앞 표식을 지움). 착지 중에는 쓰지 않는 값이라 해가 없다 | `frontsteady.go:82-88` |
| deadJournal | 같은 아이디의 원격 맨 앞 추측 일꾼이 죽으면 `front=true`지만 specFly에 맞는 칸이 없다. 그래서 「모름 — 그 자리의 모름 길」로 적힌다(일지 글만 틀림, 낮음) | `specdead.go:99-102`, `216-226` |
| specSolo·prefix(범인 가리기) | `m.fly != nil`이면 하지 않는다 | `culprit.go:63`, `294` |
| landFirst·frontOver·specFrontLand | specFront가 specFly를 돌려주니 셋 다 손대지 않는다 | `landon.go:115`, `specfront.go:44`, `specrun.go:184` |
| specCulpritWhy | 통과 행이라 false | `specrun.go:201` |
| m.sfid | fly 아이디가 들어가지만(`specrun.go:158-160`) 쓰는 곳은 `d==specLand`뿐(`specrun.go:63`)이고, 착지 중 바퀴는 착지하지 않는다 | — |

착지가 실패한 뒤 같은 묶음·같은 기준 바퀴:
- m.fly는 nil이고 fly 행은 원격에 없다.
- 맨 앞 상태는 원격 기록(`specResolve` — 통과는 `verified[r.tree]`일 때만)으로만 정한다.
- 착지 중에 keepTree로 남긴 verified/<ctree>는 진짜 일꾼의 기록뿐이다. 그 트리를 「통과」로 읽어도 뜻이 맞다.
- 판정: 거짓 통과로 가는 길 없음.

### 3-3. specLoad 실패 바퀴 (판정: 안전)

1. landBehind → `m.spec()` → specDecide.
2. `specLoad()`가 false면 `specrun.go:71-77`에서 `(specLand, "")`로 곧바로 돌아온다. flyRow, specGroups, specDead, offPathKill, specBuild, specClean 어느 것도 돌지 않는다.
3. spec()이 이어서 하는 일:
   - `deadJournal(specLand)`: 새 일꾼이라 m.dead가 nil → 바로 돌아온다.
   - `freezeAt(specLand)` → freezeClear.
   - `sfid==""` → directParts를 하지 않는다.
4. landBehind가 그 결과를 버린다.

맨 앞을 새로 짓지도 지우지도 않는다. 원격 쓰기는 0이다. 그 바퀴는 뒤 추측을 짓지 못할 뿐이다.

### 3-4. 착지 중 바퀴의 specClean이 착지 전에 지은 뒤 추측을 지운다 — **확인된 결함**

원인: 혼자 맨 앞인데 쌓인 제출이 아니면 후보 가지가 기준 위로 다시 얹은 것이 아니라 **제출 원본**이다.
- `round.go:440`: `worktree add -B <가지> … C0`, 여기서 C0은 `b[0].s`.
- `round.go:443`: `stack()`(기준 위로 다시 얹음 — `frontArgs`, `stack.go:329-335`)은 `stackSolo() || len(m.b)>1`일 때만 돈다.

그래서 맨 앞 제출이 지금 기준 B 위에서 만든 것이 아니면(줄이 밀린 보통 경우), 세 트리가 다르다:
- `f.ctree` = 원본 트리(옛 기준 + 제출)
- 착지 전 바퀴의 맨 앞 추측 트리 T0 = B 위로 얹은 트리(`specBuild` → `specStack(B, …)`, `specrun.go:425-453`)
- 착지 뒤 기준 트리 = T0(착지가 B 위로 rebase함)

실행 순서(실측과 같음):
1. 바퀴 R0, 착지 전 — 맨 앞 b(옛 기준 m0 위 제출). 맨 앞 추측(state local, 트리 T0 = m0+a+b)을 짓는다. 뒤 c 추측은 부모가 T0로 v2에 띄운다. landGo → 워커 착지 → landrun을 적는다.
2. c 추측이 통과한다 → verified/<T0+c>.
3. 바퀴 R1, 착지 중:
   1. flyRow(tree = 원본 b 트리 m0+b ≠ T0)가 by 맵에서 같은 아이디의 원격 맨 앞 추측을 덮는다.
   2. 길은 c, 부모가 m0+b인 자리로 간다. 착지 전 c 추측 `specID(T0, c)`는 keep 밖이다.
   3. 도는 중이면 offPathKill로 터미널을 끝낸다(`specrun.go:83-85`).
   4. 통과면 specClean이 spec 참조와 verified/<T0+c>를 지운다(`specrun.go:157`, keepTree에 없음).
   5. 그리고 부모가 m0+b인 새 c 추측을 짓고 띄운다. 이 추측은 쓰일 수 없다.
4. 착지가 끝나면 기준 트리 = T0이다. `specID(T0, c)`는 이미 지워졌다 → c는 직접 검증이다.

실측(임시 사본, 장면 시험 `flyFx`, 맨 앞 b·c 모두 m0 위 제출, a는 먼저 착지):
- 비동기(기본): R0 바퀴 c 추측 `2b2626…`(v2)이 통과해 `verified/dcec3c…`. R1 바퀴 뒤 원격 추측은 `[cdc102…(새, v2에 띄움), e20876…]`, verified는 `[]`. 끝 landlog = `verify|a verify|b verify|c`.
- 같은 장면, `HC_LANE_MERGER_LAND_ASYNC=0`: landlog = `verify|a verify|b fast|c`.
- **판정: 옛 동기 길보다 나빠진다(효율 퇴행, 안전 문제는 아님).**
  - 혼자 맨 앞 착지마다 이미 통과한 뒤 추측을 버린다.
  - 쓰일 수 없는 추측으로 워커 검증 자리를 쥔다.
  - 끊김으로 다시 착지하면 R0 꼴 바퀴와 착지 중 바퀴가 서로의 뒤 추측을 번갈아 끝낸다(헛돎).
- 착지 실패 때의 손해: 반송이면 길이 어차피 바뀌어 추가 손해는 없다. 일시 실패·끊김(같은 맨 앞, 같은 기준)이면 위와 같은 헛돎이다. **가장 큰 손해는 착지가 성공할 때다.**
- 시험이 못 잡은 까닭: `TestLandFly*`는 모두 착지 맨 앞의 제출이 지금 기준 바로 위에 있는 장면(빨리 감기 꼴)이다.
- 고칠 방향(구현하지 않음):
  - flyRow의 tree·commit으로 후보 가지 대신, 일지 기준 위로 얹은 트리를 쓴다. 같은 아이디의 원격 맨 앞 추측이 있으면 그 tree·commit, 없으면 그 자리에서 `specStack(m.B, g.shas)`.
  - 또는 혼자 맨 앞도 후보를 기준 위로 얹는다(승인 착지의 `HERDR_LAND_SHA` 조건과 부딪히는지 따로 봐야 한다).

### 3-5. (추가) 착지 중 바퀴의 prescan이 m.B를 덮는다 — 낮음

- `prescan.go:99`(`m.B = B`)와 `resolve.go:141`은 충돌을 찾으면 m.B를 지금 원격 기준으로 바꾼다.
- 착지 중 바퀴에서는 그 뒤 landBehind가 그 m.B로 `m.btree`를 정한다(`landfly.go:185`, `201`). 그러면 fly 행 아이디가 바뀌고, 원격 맨 앞 추측(옛 기준 아이디)이 길 밖이 된다. 도는 중이면 끝낸다.
- 이 일은 기준이 이미 움직였을 때만 생긴다. 그때는 그 추측이 어차피 쓰이지 않으니 손해는 작다.
- 정확성 영향은 없다(아이디와 트리 대조).

---

## Q5. 착지 중 표식(refs/herdr/landing/)과 재제출 계약

계약 코드:
- `hc-lane` 제출(`cmd/hc-lane/submit.go`)
  - 419: `landing.Of`
  - 420-431: 같은 커밋이 큐에 그대로면 표식과 상관없이 종료 0(아무것도 안 함)
  - 438: `submitGuard`, `submitguard.go:15-18`에서 착지 중이면 종료 2
  - 539: 갈아 끼움 표식을 본 값 lease로
- `landing.Of`(`internal/landing/landing.go:112-125`): 표식 SHA가 같은 이름 큐 SHA와 같을 때만 착지 중이다.
- hc-fill(`cmd/hc-fill/merger.go:66-80`)도 같은 판정을 쓴다.
- 병합기
  - `landMark`(`cmd/hc-merger/landing.go:18-26`, lease 없이 `+`)
  - `landUnmark`(`landing.go:29-48`)는 착지 중이 아닌 바퀴에서만 돈다(`round.go:346-348`).

### 5-1. 정상 착지 중과 병합기 재시작 (판정: 계약 지킴)

1. landGo가 landMark를 올린다 → runRemote → flySave.
2. 착지 중 바퀴들은 unmark를 건너뛴다. 표식 = s, 큐 = s → `landing.Of`가 참 → 새 커밋은 종료 2, 같은 커밋은 종료 0.
3. 병합기를 다시 띄워도 landrun과 일지가 맞으면 착지 중이다(`landfly.go:101-118`). unmark는 여전히 건너뛴다.
4. 경합 — 레인 조회 뒤 병합기 landMark: 레인 push의 갈아 끼움 lease(`mk:<본 값>`)가 서버에서 거절된다.
5. 경합 — 레인 push가 먼저: landMark가 표식을 `+`로 덮지만, 착지의 큐 lease(`exbuild` — `:<큐>` + `--force-with-lease=<큐>:<s>`, `meta.go:121-141`)가 깨져 넣지 못한다. 그 뒤 judge는 종료 6 또는 `gone()`(`judge.go:92`, `98`)으로 fin만 하고 반송·사건이 없다.
6. 감사받은 커밋 대신 재제출 커밋이 착지되는 길: **없다.** 착지는 일지 후보만 넣고, 큐 SHA lease가 「그 큐가 아직 감사받은 s」임을 원자로 확인한다.

### 5-2. landMark 실패 (판정: 안내 계약 깨짐, 안전 유지)

1. `landing.go:23-25`: 실패해도 착지는 그대로 한다. 착지 중 바퀴에는 다시 올리는 길이 없다.
2. 그래서 착지 내내 표식이 없다. `landing.Of`가 거짓 → 새 커밋 제출이 submitGuard를 지나고 push도 받아진다(갈아 끼움 lease `mk:""` 성립).
3. 결과: 착지 push가 큐 lease로 거절된다 → 종료 6·gone → fin. 감사받은 착지가 헛된다. 새 커밋은 줄 끝에서 다시.
4. 설계 글 머리말(`landing.go:3-7`)이 「표식은 길 안내」라 밝힌 행동이다.
5. 보상 장치: 큐 lease, main CAS. 고칠 방향(선택): 착지 중 바퀴에서 표식이 없으면 다시 올리기.

### 5-3. landrun을 잃은 고아 착지의 표식 깜박임 (판정: 안내 계약 깨짐, 안전 유지, 열린 질문 하나)

들어가는 길:
- (a) `flySave` 쓰기 실패(`landfly.go:94-96`)
- (b) `flyLoad`에서 rev-parse가 일시 실패하면 landrun을 지운다(`landfly.go:113-121` — `rc1/rc2 != 0`이면 「깨짐」으로 보고 removeQuiet)
- (c) landLost에서 unclaim 실패(`landon.go:361-364` — landrun은 flyTick이 이미 지움)

실행 순서(바퀴마다 되풀이, 길면 landWait ≈ 3.5시간):
1. `round.go:324`: m.fly nil → `recover()` → proof No(아직 안 넣음) → `fin()`이 일지와 후보 가지를 지운다(`judge.go` recover 끝). recover는 차례를 보지 않는다.
2. `round.go:347`: landUnmark가 표식을 지운다(큐는 그대로 s). **이 순간부터 착지 중 아님.**
3. fetch·resolveTick(바뀌면 여기서 바퀴 끝 — 표식 없이 끝남)·prescan·pickBatch(실패하면 끝)·filterBatch·stack·spec(specWaitFront·Reject·Shrink면 끝)
4. 위 3을 지나면 landGo → landMark(표식 다시) → landPrep: 앞 실행의 차례가 살아 있어 기다림 → fin → defer_.

결과:
- 2~4 사이와, 3에서 끝난 바퀴 전체 동안 새 커밋 제출이 받아진다(종료 2 계약이 깨짐).
- 안전은 그대로다. 고아 착지의 push는 큐 lease로 거절된다(재제출이 큐를 바꿨으므로). 넣은 뒤라면 재제출이 옛 큐 lease에서 거절된다.

열린 질문(중간 확신): 고아 착지가 **성공**하면 그 뒤 누가 `done()`(착지 일지 줄·레인 사건)을 부르나?
- 착지 push가 큐를 지우니 pickBatch도 recover도 다시 보지 않는다. 기록은 `refs/merge-done`·`refs/hc-landed`만 남는다.
- 다만 landPrep 바퀴가 그 push 직후 「실행 끝남」으로 차례를 치우고 다시 착지를 띄우면, 워커가 메타를 못 받아 시작하지 못한다(nostart). 그러면 landLost → recover가 proof Yes → done()으로 거두기도 한다. 때맞춤에 달려 있다.
- hc-fill `stall.go`가 이를 받는지는 확인하지 않았다.

### 5-4. 착지 중 바퀴의 prescan·resolveTick이 착지 중인 묶음을 가져가는가 — **확인된 결함(중간)**

근거:
- `prescan.go:54-58`은 큐 전체(`m.queue()`)를 훑는다. 착지 중 바퀴의 `m.b`(일지 묶음)를 빼지 않는다.
- 기준이 움직이면 seen 기록이 무효(`prescan.go:47`)라 착지 중인 구성원도 다시 본다.
- 충돌이면 `conflictTake`(풀이) 또는 `fail()`(반송)로 간다(`prescan.go:99-111`).
- 착지 중이 아닌 바퀴에서 prescan은 pickBatch 앞에 돌아 같은 제출을 「차례 전」에 보지만, 착지 중 바퀴에서는 이미 넣는 중인 묶음을 본다.

실행 순서(실측, `HC_LANE_MERGER_CONFLICT=reject`):
1. 바퀴 1: a 착지 시작 → 워커 v1 붙잡힘, landrun, 표식 = s.
2. 관계없는 push가 a.txt를 다르게 만든다.
3. 바퀴 2(착지 중):
   1. flyTick은 도는 중.
   2. prescan: qb가 바뀜 → a를 rebase로 시험 → 충돌 → `fail()`.
   3. 원자 push: 큐 → merge-failed, lease `<큐>:<s>`.
   4. 일지 「돌려보냄 … — 미리 훑기(차례 전)」, 레인에 막힘 사건.
   5. 관측: `failed=[refs/merge-failed/1000000001-a] queue=[] landing=[refs/herdr/landing/1000000001-a]`
4. 워커 착지를 풀어 줌 → 「제출 기록을 받지 못했다」 종료 70 → nostart → landLost:
   - **v1을 그 맨 앞의 죽은 기계로 적는다(`landDeadAdd`, `landon.go:354`)**
   - 일지에 「v1 착지 실행 끊김(워커가 착지를 시작 못 함(종료 70)) — … 다음 바퀴에 다른 워커로」
   - recover → fin.

알림과 원격 결과가 어긋나는가 — **어긋나지 않는다.**
- `fail()`(`result.go:262-331`)의 순서: 미결 파일 → 원자 push(큐 lease `q:s`, 실패 참조 lease `fr:""`, `result.go:293`) → 그 뒤에야 `jonce`·`outbox`(`result.go:320`).
- 착지가 먼저 넣었으면 fail push가 lease로 거절된다. 이때 `default`(`result.go:313`)라 사건을 쓰지 않는다.
- fail이 먼저면 착지 push가 큐 lease로 거절된다. 이때 judge `gone()`·종료 6이라 사건이 없다.
- 그래서 레인이 받는 알림은 늘 원격의 실제 결과(merge-failed 또는 merge-done) 하나와 맞는다.

그래도 결함인 까닭:
- (1) 넣는 중인 착지를 헛되게 한다. 워커 rerere가 병합기 클론 rerere와 달라 착지는 풀 수 있었을 수도 있다.
- (2) 사건 글이 「차례 전」이라 말하지만 실제로는 착지 중이었다.
- (3) 반송 뒤 착지 실패를 「기계 죽음」으로 세어 그 워커를 이 맨 앞의 착지 후보에서 뺀다. 같은 SHA를 다시 넣으면 그 기계는 빠진다.
- (4) 풀이 손잡이(기본 agent)면 착지 중인 제출에 풀이 에이전트를 띄우고 「충돌 — 풀 수 있음」 사건을 낸다. 그 뒤 따라오는 것:
  - 착지가 끝내 충돌(종료 3)이면 judge의 conflictTake가 「이미 푸는 중」으로 이어 간다(맞음, `judge.go:133`).
  - 착지가 성공(워커 rerere)하면 다음 바퀴 resolveTick이 큐 불일치로 풀이를 치운다(`resolve.go` resolveTick). 그 사이 막힘 사건 하나가 헛알림이 된다.
  - 풀이가 먼저 다시 넣으면(resubmit, 큐 lease) 착지는 종료 6이고, 감사받은 풀이 R이 나중에 착지한다. 이것도 안전하다.
- (5) 3-5와 같이 m.B를 덮는다.

resolveTick 자체는 착지 중 묶음을 가져가지 않는다. 착지 중이 아닌 바퀴에서 resolveTick이 푸는 제출을 m.qs에서 빼니 pickBatch가 고를 수 없다. 착지 중 묶음이 「풀이 중」이 되는 길은 위 prescan 하나뿐이다.

고칠 방향(구현하지 않음):
- 착지 중 바퀴의 prescan은 `m.b`의 큐를 건너뛴다. 착지 결과가 정한다(착지 중이 아닌 바퀴의 차례 판정과 같은 뜻).
- 또는 prescan을 착지 중 바퀴에서 `m.B`를 건드리지 않게 한다.

---

## 설계 글 표(docs/hc-lane/merger.md 「착지 중 바퀴」)와 코드 대조

| 칸 | 코드와 맞나 | 어긋남 |
|---|---|---|
| 착지 중 × 착지 끝 통과 | 조건부 | 「착지 중에 받은 추측이 통과면 묶음·검증 건너뜀」은 착지 후보 트리 = 착지 뒤 기준 트리일 때만 맞다(묶음, 또는 혼자인데 제출이 기준 바로 위). 혼자 맨 앞이 옛 기준 위 제출이면 틀리고, 착지 전 통과 추측까지 지운다(3-4, 실측). 같은 절 272줄의 「후보(일지의 묶음을 기준 위에 얹은 후보 가지 끝)」와 `landfly.go:12-13` 머리말도 혼자·쌓이지 않은 제출에는 틀리다(`round.go:440-443`) |
| 착지 중 × 착지 끝 실패 | 대체로 | 「뒤 추측은 길 밖이라 치움」은 반송·줄이기에 맞다. 일시 실패(같은 맨 앞, 같은 기준)는 ctree = T0이면 뒤 추측이 길 위라 남는다. 「→ 다음 맨 앞」도 일시 실패·줄이기에서는 같은 맨 앞이다(낮음) |
| 착지 중 × 기계 죽음 | 조건부 | 「같은 기준이면 뒤 추측 그대로」는 ctree = T0일 때만 맞다. 아니면 다시 착지하는 바퀴(T0 부모)와 착지 중 바퀴(ctree 부모)가 서로 끝낸다(3-4). unclaim 실패 때 landrun이 이미 지워져 고아 착지·표식 깜박임이 되는 것도 표에 없다(5-3) |
| 착지 중 × 기준 움직임 | **어긋남** | 「착지 중 그대로」가 아니다. 착지 중 바퀴 prescan이 그 착지 묶음을 반송·풀이로 가져갈 수 있다(5-4, 실측). 그 뒤 착지 실패는 「기계 죽음」으로 세어지고, prescan이 m.B를 덮는다 |
| 착지 중 × 병합기 재시작 | 대체로 | landrun이 맞으면 맞다. landrun이 일시 git 실패로 버려지면(`landfly.go:113-121`) 「이어받음」이 아니라 recover → fin, 고아 착지·표식 깜박임이 된다(5-3) |
| 착지 중 × 새 제출 | 맞음 | specBusy(`spec.go:249`)가 착지 기계를 빼고, 착지 스크립트 저장소는 짓지 않는다(`landfly.go:190`). 단 specLoad가 실패한 바퀴는 짓지 않는다(정상) |
| 착지 중 × 추측 끝 | 맞음 | 결과는 원격 참조로 다음 바퀴가 읽는다. 「기록은 착지 뒤 바퀴가 씀」 — 일지 줄 기준이면 맞다 |
| 풀이 중 × 착지 끝 통과/실패 | 맞음 + 빠진 칸 | 「착지 중이면서 그 맨 앞이 풀이 중」(5-4 (4))이라는 겹친 상태가 표에 없다 |
| 나머지(추측 중·쉼 줄) | 이 범위 밖 | 착지 중 관련 칸만 대조했다 |
| 279줄 「착지 중인 맨 앞에는 혼자·앞 무리·맨 앞 다시 맡김 없음」 | 맞음 | `culprit.go:63`, `294`, `specfront.go:202` |
| 280-281줄 재시작·`landrun`이 깨졌으면 버림 | 맞음, 단 「깨짐」에 일시 rev-parse 실패도 든다 | — |

---

## TLA+로 볼 가치가 있는 열린 질문

1. **표식·큐·차례·main 네 참조의 끼어듦**
   - 모델:
     - 병합기 바퀴(착지 중 여부, recover, unmark/mark, landPrep 기다림, prescan fail)
     - 워커 착지(메타 받기, rebase, 원자 push = main CAS + 큐 lease + 차례 lease)
     - 레인 제출(조회 → 지킴 → 원자 push + 갈아 끼움 lease)
     - 고아 착지(landrun 잃음)
   - 불변식:
     - S1: main에 든 제출 = 그 push 순간 큐에 있던 같은 SHA
     - S2: 한 차례에 두 실행이 넣지 않음
     - S3: 레인 사건(넣음·반송)은 원격 결과와 하나씩 맞음
   - 속성:
     - L1: 넣은 제출은 언젠가 done 일지·사건을 받는다. 5-3 고아 성공이 깰 것으로 보인다.
     - G1(안내): 착지 실행이 살아 있는 동안 새 커밋 제출은 거절된다. 5-2·5-3에서 깨질 것으로 예상하며, 반례 길이를 재 볼 가치가 있다.
2. **착지 중 prescan과 착지 결과의 경합.** 반송 사건 수 ≤ 1, 넣었는데 반송 사건이 나가지 않음(S3). 풀이 resubmit과 착지 push가 함께 일어나는 경우도 넣는다.
3. **추측 아이디의 쓰임**(효율이라 선택). 트리를 기호 값으로 두고 「착지 뒤 기준 트리 = flyRow 트리」인지 본다. 혼자·옛 기준이면 늘 거짓임을 반례로 확인하고, 착지 전·착지 중 바퀴가 서로 끝내는 헛돎을 보인다.

---

## 확인하지 않은 것

- hc-fill `stall.go`가 고아 착지 성공을 거둬 레인에 알리는지(5-3 열린 질문).
- `stack()`의 뒤 구성원 rebase는 `--reapply-cherry-picks` 없이 하고 `specStack`은 붙여서 한다. 패치가 같은 커밋이 끼면 ctree ≠ T0가 되는 드문 경우인데, 실측하지 않았다.
- 다른 저장소의 착지·검증 스크립트가 트리 대조를 하는지.
