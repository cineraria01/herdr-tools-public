# 병합기 상태 한 장 (merger-state)

2026-11-26 사용자 결정 「구조를 다시 짜기」(ht-merger-state-record). hc-fill이 병합기 상태를 **밖에서 짐작**하던 것(터미널 이름 정규식, 일지 마지막 줄 시각, specwait·child 직접 읽기, 일지 「착지 실행」 줄로 착지 기계 짐작)을 다섯 번 고쳤다. 이제 **병합기가 자기 상태를 한 장에 쓰고 hc-fill은 그 한 장만 읽는다**.

## 기록 — 병합기가 쓴다
- 자리: 병합기 클론의 `<git-path hc-merger>/state.json`(specwait·specshard·child가 있는 폴더). 임시 파일 → rename(반쯤 쓴 판 없음). 꼴과 읽기·쓰기는 `internal/mergerstate` 한 곳.
- 언제: 바퀴마다(끝에서 한 번), 단계가 바뀔 때, 병합기 기계 착지 중에는 30초마다(바퀴 일꾼이 착지를 기다리며 막혀 있어도). 쓰기 실패는 경고만 — 차례·검증·착지 동작은 바꾸지 않는다.
- 워커 착지는 바퀴 밖에서 돈다([병합기 「착지 중 바퀴」](merger.md)): 착지 중 바퀴마다 `land-on`을 다시 쓰고(같은 맨 앞이면 단계 시작·주소를 잇고, `probeEvery`마다 그 워커의 착지 터미널·안쪽 단계를 잰다) 바퀴 끝에도 그대로 둔다. 손잡이 `merger_land_async` 0(옛 길)이면 지금처럼 바퀴 안에서 30초마다.
- 칸:

| 칸 | 뜻 |
|---|---|
| `v` | 판 번호(지금 1). 읽는 쪽이 모르는 판이면 「모름(기록 판 n)」 |
| `at` | 기록 시각(초) |
| `progress_at` | **마지막 진행 시각** — 아래 「진행」 |
| `machine`·`term`·`base` | 병합기 기계, 병합기 터미널(`HC_TERMINAL_ID`), 기본 브랜치 |
| `phase`·`phase_since`·`why` | 단계(아래 목록), 그 단계 시작, 사람이 읽는 한 줄 까닭 |
| `front`·`members` | 맨 앞 제출 SHA, 지금 도는 묶음의 구성원 레인(차례대로) |
| `queue` | 병합기가 본 줄 차례(레인, 우선 반영) — 길이 = 큐 수 |
| `waits` | 기다리는 대상마다 `machine`·`addr`(터미널 **주소**, 못 찾았으면 빈 값 — hc-fill은 살아 있나를 「?」(모름)로, 없음 아님)·`role`(추측·몫 i/K·마무리·착지 실행)·`at`(띄운 시각 — hc-fill 레인 줄 「묶음 검증 중 <기계> k분째」의 k)·`hold`(그 일꾼이 검증 전에 기다리는 것 「검증 자리 대기(레인 검증 n)」 — 단계 `load-wait`, 없으면 칸 없음. 2026-12-03 ht-merge-time-words) |
| `inner` | 착지 안쪽 단계 `line`(착지 스크립트가 쓴 한 줄)·`at`(병합기가 그 줄을 처음 본 때). 안 쓰면 없음 = 「안쪽 단계 모름」 |
| `land_on`·`land_on_at` | 마지막 직접 검증 착지의 기계 결정 「<기계>(<까닭>)」과 그 결정을 한 때(이력 — 미리 검증한 판 그대로 착지는 안 바꾼다. status 병합기 줄 「마지막 직접 검증 착지 <나이> 전: … · 마지막 착지 <나이> 전」 — 뒤 칸은 일지 요약 `hist.land_at`(마지막 착지의 끝, 돌려보냄 뺌)). 옛 기록에는 `land_on_at`이 없다 = 나이 없이 「마지막 직접 검증 착지: …」 |
| `agents` | 병합기가 띄워 지금 맡긴 에이전트마다 `machine`·`addr`·`name`(띄울 때 준 터미널 이름)·`role`·`at` — 충돌 풀이(단계 resolve)·풀이 감사(audit). hc-fill 자리 셈이 주소+이름으로 「도구가 띄운 것」으로 센다([자리 세기](../hc-fill/slots.md)). 옛 기록에는 없다 |
| `fails` | 레인 → 지금 줄에 선 그 제출(큐 이름)이 든 묶음이 실패한 바퀴 수 — 병합기 일지의 「묶음 실패」 줄(구성원마다 한 줄)을 센다. 1 이상만, 없으면 칸 없음. advise 「거둘 수 있음」의 재료([거두기](../hc-fill/withdraw.md)) |
| `holds` | 레인 → 착지 미룸 까닭 한 줄 「착지 미룸 — 병합 쪽 풀이 중인 <레인>의 충돌 파일(<파일…>)을 고친다 · 그 풀이가 끝나면 차례대로」 — 병합 쪽 풀이 중인 제출보다 줄 뒤에 서고 그 충돌 파일을 고쳐 이 바퀴 줄에서 뺀 제출([병합기](merger.md) 「풀이 중 미룸」). 장부 `<기록 폴더>/resolve-hold`에서, 미루게 한 풀이가 아직 있는 줄만. 이 레인들은 `queue`에 없다. hc-fill status·state가 그 레인 줄 덧말로 보인다. 없으면 칸 없음(옛 기록에도 없다) |
| `probe_at` | 기다리는 일꾼의 진행을 마지막으로 잰 때(병합기 안 — 바퀴마다 원격을 재지 않게 60초에 한 번) |

- 단계: `idle`(줄 빔·할 일 없음) · `round`(그 밖 바퀴 일 — 큐 읽기·풀이·미리 훑기·일시 실패로 쉼, `why`에 까닭) · `spec-wait`(맨 앞 추측 검증 기다림 — 추측·나눔 몫 i/K·마무리는 `waits`의 역할로) · `load-wait`(그 추측 일꾼이 검증 자리를 기다림 — 그 기계의 도는 검증이 끝나길, 정상 대기, `why`에 일꾼이 쓴 줄 「검증 자리 대기(레인 검증 n) — <기계> <잰 값>」, 그 일꾼 `waits[].hold`에 머리. 단계 이름은 옛 「부하 대기」 때 것 그대로. 지휘 전달 2026-11-26 22:4x 사례) · `land`(병합기 기계에서 착지: 준비 훅·`hc-lane land` 또는 착지 스크립트) · `land-on`(워커에서 착지 실행) · `prev-land`(앞 병합기 실행이 남긴 착지 자식이 아직 돎 — 다시 띄운 직후) · `resolve`(바퀴가 다른 단계를 정하지 않았는데 병합 쪽 충돌 풀이가 돎 — `why`에 걸음마다 「충돌 풀이 중(<레인>)」·「풀이 감사 중(<레인>)」, 멈춘 에이전트는 「<역할> 에이전트 멈춤 — 사람 확인 기다림(<레인>)」, `phase_since`는 가장 오래된 걸음을 띄운 때, `waits`에 그 에이전트(역할 풀이·풀이 감사). 풀이 중인 제출은 바퀴 줄에서 빠져 전에는 `idle 줄 빔`·진행 없음으로 적혔다 — 2026-12-03 ht-merge-stall-words).
- **진행**(`progress_at`을 지금으로): 단계·맨 앞이 바뀜, 바퀴가 일을 함(착지·반송·풀이 — 바퀴 종료 76), 일꾼을 띄움, 기다리는 일꾼이 진행 중(그 기계에서 로그·작업 트리·부하 대기 표시·안쪽 단계 파일이 `merger_spec_fresh`분 안에 갱신 — `verified.FreshSh`, 나눔이면 몫 하나라도), 병합기 기계 착지 자식이 살아 있음, 안쪽 단계 줄이 바뀜, 단계 `resolve`에서 그 바퀴의 풀이 감시(`rwatch`)가 그 터미널을 실제로 보았고 풀이 걸음이 상한(`resolve_max`) 안이며 에이전트가 working·막 띄움(status 없음, 또는 이 바퀴에 처음 띄워 아직 안 봄)·멈춤 문턱 전 blocked(손잡이 `merger_resolve_stuck`분 넘게 blocked·error면 `waits[].hold` 「사람 확인 기다림」 — 진행 아님, 손잡이가 0이면 blocked는 진행 아님). idle·done·터미널 없음·hc get 못 함은 진행이 아니고 `why` 끝에 「— 에이전트 <본 것>」. 바퀴가 풀이를 살피기 전에 끝났으면(원격 못 읽음·켬 표식 없음 등) `resolve`가 아니라 기존 「쉼 — …」(감사 atpg6zs M-1). **진행 아님**: 같은 단계로 바퀴만 돎(병합기는 몇 초마다 바퀴를 돈다), 기록만 다시 씀. 사람에게는 「마지막 진행 N분 전」으로 보인다(옛 글 「마지막 바퀴」는 뜻이 틀려 바꿨다 — json 칸 이름 `last_round_age_s`만 그대로). 다시 띄운 병합기는 앞 기록의 `progress_at`·`phase_since`·`waits`·`inner`를 같은 단계·같은 맨 앞이면 이어 쓴다(`spec-wait`↔`load-wait`는 같은 기다림).
- 안쪽 단계 계약(착지와 추측 검증 같은 길): 병합기는 착지(`hc-lane land`·`.claude/herdr-land.sh`)와 추측 일꾼의 검증 스크립트에 `HERDR_LAND_PHASE=<파일>`을 준다. 스크립트는 단계가 바뀔 때 그 파일을 한 줄로 **덮어쓴다**(예 `공개 선점 기다림 — 쥔 쪽 ln-x(box-2)`·`부하 기다림 — 코어당 5.1 · 기준 4`). 안 쓰면 「안쪽 단계 모름」. 병합기 기계 착지는 `<기록 폴더>/land-phase`, 워커 착지는 `<클론>.land-wt/<차례 12>.phase`, 추측 일꾼은 `<클론>.spec-wt/<아이디 8>[-s<i>].phase`(진행을 잴 때 한 번의 `hc exec`로 함께 읽음). 추측 일꾼 자신의 검증 자리 기다림(`busy_wait`)은 일꾼이 `<…>.wait`에 쓰고 병합기가 `load-wait`로 적는다 — 새 판정 층 없이 같은 기록 칸.

## 읽기 — hc-fill은 읽기만
- 읽는 명령 하나: `hc-merger --state <클론>` — 그 클론의 기록에 아래 「일지 요약」(`hist`)을 붙여 찍는다(종료 0), 기록 없음 3, 못 읽음 1. hc-fill run 바퀴(병합기 살아 있음, `mergeralive.go`)가 살아 있는 병합기 터미널의 폴더로 `onm`(이 기계면 `sh`, 다른 기계면 `hc exec --on` — 같은 길) 한 번 불러 **merger-alive.tsv 그 줄**에 담는다(13칸 기록, 14칸 못 읽은 까닭). 병합기 살아 있음 기록과 하나다.
- state·advise·status는 그 줄만 읽는다. 기다리는 일꾼이 살아 있는지는 기록의 **주소**를 이번 `hc ls`에서 찾는다. 「마지막 바퀴 N분 전」 = 지금 − `progress_at`.
- 옛 판 병합기(기록 없음)·옛 판 `hc-merger`(`--state` 모름, 종료 2): 짐작하지 않고 「모름(옛 판 병합기 — 다시 띄우면 기록)」, merge-stall을 정하지 않는다. 모르는 판 번호도 모름.
- 병합기가 죽었는지는 밖에서만 — 지금 그대로 병합기 살아 있음(터미널 없음 `merger_dead`분)이 낸다. 기록이 낡음(`at`)은 근거에 「기록 n분 전」으로 보인다.
- 일지(`merger-journal.tsv`)는 이력 — 최근 착지·건너뜀·맡김 수·검증 시간(통계)만 읽고 지금 상태 판정에는 안 쓴다. 읽는 쪽은 일지 파일을 읽지 않고 아래 「일지 요약」(기록의 `hist`)만 읽는다.
- 줄 차례(status·state의 「병합기 줄 n번째」)는 기록의 `queue`(병합기 자신의 차례, 우선 반영)로 세운다 — 제출 초 순으로 세면 착지 중인 높음 레인이 「2번째」, 기다리는 보통 레인이 「맨 앞」이었다(ht-smalls-1130). 줄에 있나는 run 바퀴가 읽은 원격 큐(사실)라 기록에만 있는 레인은 빼고 기록에 없는 제출은 뒤에 제출 순으로 둔다. 기록이 없으면(병합기가 죽음·옛 판·못 읽음) 원격 제출 순이고 단계 글에 「· 제출 순」이 붙는다. 기록의 `queue`는 status 병합기 줄에도 그대로 보인다.

## 일지 요약 (`hist` — 2026-11-30 ht-merger-record-one)
- 왜: 이력을 읽는 곳(hc-fill state 병합 줄·status 착지 예상·`hc-lane merger --why`)이 저마다 **친 기계의** 일지를 읽었다. 병합기를 다른 기계(제어 기계)로 옮기자 지휘 기계에서 「최근 착지 20번」이 이사 전 아침 숫자로, `hc-lane stats` 기본이 57건 대신 5건으로 경고 없이 나왔다. 같은 뿌리를 두 번 고쳤다(지금 상태 → 기록 한 장, 오늘 착지 → 착지 장부). 셋째는 덧대지 않고 이력도 같은 한 장으로.
- 누가 만드나: `hc-merger --state <클론>`이 **내보낼 때** 그 기계 일지에서 그 병합기 줄만으로 센다(파일 `state.json`에는 없다 — 바퀴마다 일지를 다시 훑지 않는다). 그래서 읽는 길은 지금 상태와 같은 하나(run 바퀴 `onm` → merger-alive.tsv 13칸)다.
- 그 병합기 줄: 일지 13칸(그 병합기의 기록 폴더 — 실제 경로)이 같은 줄. 13칸이 없는 옛 줄은 후보 SHA(11칸)가 그 병합기 클론에 있으면(`git cat-file --batch-check` 한 번) 그 병합기 것, 클론에 없으면 남의 저장소 것(안 셈), SHA가 없는 줄(돌려보냄·묶음 실패 등)은 같은 큐 이름·레인의 그 병합기 줄이 있으면 그 병합기 것, 남의 줄(남의 13칸·클론에 없는 SHA)이 있으면 남의 것이다. 끝내 모르는 줄만 빼고 뺀 수(`old`)를 싣는다 — 그 기계 병합기가 하나뿐(`HC_MERGER_ALONE=1`)이면 클론에 없는 SHA 줄도 gc된 제 것일 수 있어 `old`에 센다(재감사 병합기 낮음 1·2, 2026-12-01 — 병합기 여럿인 기계에서 옛 줄을 모두 빼 그 뒤 착지가 없는 병합기가 「최근 착지 0번」, 하나면 남의 저장소 옛 줄까지 셌다). 클론을 못 보면(git 실패) 그 전 판정 — 그 기계 병합기가 하나일 때만(hc-fill이 설정 `merger` 줄로 정해 환경 `HC_MERGER_ALONE=1`로 넘김) 옛 줄을 그 병합기 것으로, 여럿이면 빼고 수만.
- 칸: `n`(최근 착지 수 — 기본 20, `HC_MERGER_HIST_N`) · `why`(`hc-lane merger --why` 한 줄) · `lands`·`skipped`·`delegated`·`verify_s`(최근 n번 착지·미리 검증한 판 그대로 착지(옛 글 「검증 건너뜀」 포함 — `mergerstate.PreVerified`)·검증 맡김 수, 마지막 착지 시간 — state 병합 줄) · `runs`(최근 착지 6번의 걸린 초·묶음 크기)·`run_end`(마지막 착지·돌려보냄 끝 — status 착지 예상) · `last`(그 병합기 일지 마지막 줄 시각) · `old` · `err`(일지를 못 읽음 — 나머지는 모름) · `spec_miss`(맨 끝 착지부터 이어진 「추측 실패 → 직접 통과」 `run`과 최근 5번의 `lanes`·`tests` — 일지 「추측 실패 기록」 줄과 착지 줄을 큐 이름으로 이어 센다, advise `merge-spec-miss` — [지금 손댈 것](../ops/advise.md) 「미리 검증만 계속 짐」. 옛 판 hc-merger 요약엔 없다). 일지가 없으면 빈 요약(착지 0번 — 모름이 아니다).
- 환경으로 받는 까닭: 옛 판 `hc-merger --state`는 인자가 하나가 아니면 실패한다. 새 hc-fill · 옛 hc-merger가 섞여도 기록은 읽히고 요약만 없다(읽는 쪽 「이력 모름(… hc-merger가 옛 판 — 일지 요약 없음)」).
- 읽는 곳: hc-fill state 병합 줄([상태 한 장](../ops/state.md)) · hc-fill status 착지 예상 · `hc-fill merger why [N]`(= `hc-merger --why` = `hc-lane merger --why`, 설정의 병합기마다 `--state`를 N으로 바로 읽음 — run 바퀴 기록을 기다리지 않음).
- 오늘 착지는 여기 싣지 않는다 — 착지 장부(`landed.tsv`)가 정본이다(같은 사실을 두 곳에 두지 않음).
- 남은 한계: `hc-lane stats`는 기계마다 파일을 모으는 통계라 이 길이 아니다 — 기본(이 기계만)은 첫 줄에 「이 기계만 — 다른 기계(병합기 기계 포함)의 착지는 --all」을 밝힌다.

## 판정 (advise)
- 착지 단계(`land`·`land-on`)이고 진행이 `advise_wait`분 안: 안 움직임이 아니라 단계 나이를 `advise_merge_slow`와 견준다(merge-slow). 안쪽 단계가 있으면 「착지 검증 N분째」 대신 그 줄과 나이.
- 그 밖: 조용한 시간 = min(가장 오래된 제출 나이, 지금 − `progress_at`) ≥ `advise_wait`분이면 merge-stall. 근거에 단계·까닭, 기다리는 대상마다 「<역할> <주소> 터미널 없음」 또는 「<역할> <주소> 진행 없음」.
- 단계 `resolve`이고 기다리는 풀이 에이전트가 모두 `hold` 「사람 확인 기다림」이면 merge-stall을 내지 않는다 — 병합기가 멈춤 사건(`hc-merger-resolve-stuck:…`, 막힘)을 이미 사람 할 일로 보냈다(ht-merge-stall-words).

## 걷어낸 것 (hc-fill·opsstate)
`statemerge.go`의 `specIDRe`·`landIDRe`(이름 정규식)·`stateFresh`(이름으로 터미널 찾아 원격 FreshSh)·`stateSpecWait`·`specWaitRec`(specwait 풀기)·`stateLanding`·`landLogRe`·`mergerGitDir`(child·착지 로그 이름 풀기)·`stateLandOn`, `landon.go`의 `maLandOn`(일지 마지막 「착지 실행」 줄), `opsstate`의 `JournalFacts.LastAt`·`LandOn*`·`LandRemote`, `MergeLine`의 `spec_*`·`land_on_{age_s,term,fresh,why}`, 손잡이 `advise_spec_fresh`(병합기 `merger_spec_fresh`가 진행을 잰다). 지킴 시험(`cmd/hc-fill/staterec_test.go`): hc-fill·opsstate 소스에 병합기 이름 꼴(`spec-`·`land-`·`specwait`·`.spec-wt` 등)이 다시 생기면, 그리고 `verified.FreshSh`를 병합기 밖에서 부르면 실패.

## 저장소 전체 훑기 (병합기 상태를 밖에서 짐작하는 곳)
| 곳 | 하는 일 | 판정인가 | 처리 |
|---|---|---|---|
| `cmd/hc-fill` statemerge·landon·state·status | 이름 정규식·specwait·child·착지 로그 이름·일지 마지막 줄 | 판정 | 걷어 내고 기록으로 |
| `internal/opsstate` mergestall·trim | 일지 마지막 줄 시각·「착지 실행」 줄 | 판정 | 기록 칸으로 |
| `internal/verified` FreshSh | 병합기 이름 꼴 폴더로 진행 재기 | 판정 재료 | 병합기만 부름(지킴) |
| `internal/landing` | 병합기가 올린 착지 중 원격 표식 | 계약된 표식 | 그대로 — 병합기가 쓰는 표식이지 짐작이 아니다 |
| `cmd/hc-lane` logs·stats | 일지·착지 로그 모으기·통계 | 아님(이력) | 그대로 |
| `internal/resident`·`internal/hcjson` ServiceTerm | 상주 종류·서비스 터미널 라벨 | 아님 | 그대로 |
| hc-sweep·운영 에이전트 지시문·docs/ops 그 밖 | 병합기 이름·기록을 판정에 쓰지 않음 | — | 해당 없음 |

## 합친 것
- hc-fill이 읽던 다섯 재료(specwait·child·착지 로그 이름·일지 마지막 줄·spec/land 터미널 이름) → 병합기 기록 한 장.
- 그 한 장의 사본 → 병합기 살아 있음 기록(merger-alive.tsv) 한 줄에(따로 파일을 두지 않음).
- specwait·specshard·child는 병합기 안 작업 메모로 남는다(일지 한 줄 모으기·나눔·고아 착지 확인) — 바깥 독자는 이제 없다.
