# hc-history: 표 꼴 (뒤 레인이 맞추는 정본)

- 이 문서가 작업 이력 DB 표 꼴의 정본이다 — 코드의 정의는 `cmd/hc-history/schema.go` `tables`·`provenanceView` 한 곳이다.
- 실행 기록을 채우는 레인(ht-history-runs)·커밋 노트 레인(ht-history-notes)은 이 꼴에 맞춘다.
- 칸은 원본 파일의 칸을 그대로 옮긴다(원본 꼴의 정본은 그 도구 코드·문서) — 이름이 SQL 낱말인 칸만 바꿨다(`to` → `to_addr`, `key` → `rkey`, `by` → `by_who`, `source`).
- 도구가 원본에서 갈라 붙인 칸은 `x_` 머리다.
- 모든 값 칸은 `TEXT NOT NULL DEFAULT ''`이다(`raw.at`만 정수) — 원본에 없는 칸은 빈 값.
- 표를 만드는 글은 넣을 때마다 `CREATE TABLE IF NOT EXISTS`로 돌고, 보기는 늘 다시 만든다 — 칸을 더할 때는 새 칸을 끝에 두고 옛 DB를 옮기는 글을 같은 레인이 더한다.

## 모든 표 앞 세 칸

| 칸 | 뜻 |
|---|---|
| `k` | 열쇠(PRIMARY KEY) — sha256(표 이름 · 모은 기계 · 원본 줄[ · 덧붙임])의 앞 32자(16진). 덧붙임은 raw·gaps의 파일 칸, gaps의 다음 줄 |
| `src` | 줄을 모은 기계(hc-lane logs 출력 1칸, 이 기계에서 읽은 상태 표는 이 기계 이름 — `HC_LANE_MACHINE`, 없으면 hostname 첫 마디, hc-lane과 같은 규칙) |
| `seen` | 넣은 때(유닉스 초). 상태 표는 같은 줄을 다시 본 때로 새로 |

## 열쇠 — 같은 줄을 두 번 넣어도 한 줄

- 쌓는 표(아래 「상태」가 아닌 표)는 `INSERT OR IGNORE` — 같은 열쇠면 그대로다.
- 상태 표(`queue`·`audits` — 같은 줄이 고쳐지는 파일)는 바뀐 판마다 한 줄이고, 같은 판을 다시 보면 `seen`만 새로 한다(`ON CONFLICT(k) DO UPDATE SET seen`).
- 그래서 상태 표의 지금 판은 그 이름(대기열 `name`·감사 `aid`)에서 `seen`이 가장 큰 줄이다.
- 같은 기계의 같은 줄은 어느 길(logs·backfill)로 와도 한 열쇠다 — 파일 칸을 logs와 같은 글자로 적는 까닭이다(backfill의 `ops.tsv.1`도 `ops.tsv` 칸).
- 같은 줄이 다른 기계에서 오면 두 줄이다(모은 기계가 열쇠에 든다).
- 하나 다른 것: `runs`의 열쇠는 sha256(`runs` · 실행 기계 · 주소 · created_ms)이다 — 실행 하나가 한 줄(어느 기계가 모아 와도). created_ms를 모르는(`-`) 줄만 위 규칙(모은 기계 · 원본 줄)이다.
- 그래서 시각이 없는 줄(쓸기 기록의 「남김: …」, 로그의 같은 FAIL 줄)은 일어난 수가 아니라 다른 글의 수만 남는다 — `closes`·로그 실패 줄을 세는 질문(`held`)은 「다른 줄 수」다.

## 표

| 표 | 원본(정본) | 칸 |
|---|---|---|
| `events` | hc-lane 사건 `events.tsv`(`internal/events` Event, [사건](../hc-lane/events.md)) | `time machine term lane state sha msg turn to_addr run owner rkey repo kind rest` + `x_kind`(`Event.KindOf` — `lane`·`ops`). `rest`는 14칸 뒤 그대로 |
| `merges` | 병합기 일지 `merger-journal.tsv` 13칸(`cmd/hc-merger` result.go `jline`) | `at queue lane submit_id job_id submitted batch land_start land_end result cand why clone` + `x_path`(`미리 검증`·`직접 검증`·빈 값 — `mergerstate.PreVerified`) `x_vmach`(미리 검증의 검증 기계) |
| `audits` (상태) | 감사 기록 `audit.tsv` 17칸(`cmd/hc-fill` cols.go `at…`) | `aid lane round run sha machine addr state fixes verdict wakes waited checked woke no_verdict flags note` + `x_hml`(표시 칸의 `hml=<높음>.<중간>.<낮음>`). 옛 5~16칸 줄은 레인·sha·차수·지적 수·상태만 |
| `queue` (상태) | 대기열 `queue.tsv` 21칸(`cmd/hc-fill` cols.go `q…`, [대기열 파일](../hc-fill/queue.md)) | `name project brief after only state machine addr stuck added reply owner prio early audit overlap rid weight end end_at end_ref` |
| `landed` | 착지 장부 `landed.tsv`(`internal/opsstate` LedgerRead — 머리 줄 `#read` 빼고) | `lane project at` |
| `lanes` | 레인 기록 `lanes.tsv`(`cmd/hc-lane` launchsteps.go recordLane) | `addr name owner kind` |
| `actions` | 운영 일지 `journal.jsonl`(`internal/journal` Entry 키, [운영 일지](../ops/journal.md)) | `time by_who tool action target why result undo state same` |
| `deploys` | 배포 기록 `deploy.tsv` 8칸(`cmd/herdr-sync` deploylog.go) | `at kind code c12 source p12 caller results` |
| `ops` | 운영 기록 `ops.tsv` 8칸(`internal/oplog`, [운영 기록](../go/oplog.md)) | `at tool sub pid kind code cwd msg`. 병합기·착지 로그 실패 줄도 여기: `tool`=`merger-logs`·`land-logs`, `sub`=로그 이름, `kind`=`FAIL`·`panic`, `msg`=그 줄 |
| `closes` | 쓸기 기록 `hc-sweep.log`(`cmd/hc-sweep` terminals.go 「<결과>: <줄>」) | `kind msg` — `kind`는 `닫힘`·`남김`·`실패`(줄 머리) 또는 `쥔 프로세스`(그 글이 든 줄), 그 밖의 줄은 raw에만 |
| `prs` | 대기열 감시 기록 hc-fill `watch.log`의 PR 줄(`cmd/hc-fill` pr.go·pr2.go·prland.go) | `num act lane msg` — `act`는 `열음`·`닫음`·`착지` |
| `runs` | 실행 기록 `runs.tsv` 13칸(`cmd/hc-lane` runs.go `runCols`, [실행 기록](../hc-lane/launch.md#실행-기록-runstsv)) | `at machine addr lane role model effort cwd transcript`. `machine`은 실행 기계, `role`은 `작업`·`감사`·`읽기`, `model`·`effort`는 실행 인자의 값만(전체 인자는 비밀이 섞일 수 있어 안 남김, 없으면 `-`), `transcript`는 `<실행 기계>:~/.claude/projects/<작업 폴더 이름>/`(경로만 — 그 실행의 파일은 `at` 근처). 원본의 created_ms·지휘·저장소·지시문 사본 칸은 raw에만 |
| `gaps` | hc-lane logs의 `(잘림 — 앞 n바이트 건너뜀)` 줄 | `file skipped next` — `next`는 그 뒤 같은 기계·파일의 첫 줄(없으면 빈 값) |
| `raw` | hc-lane logs의 모든 줄(모르는 파일·상태 줄 포함), 꼴이 아닌 줄은 `src` `-`·`file` `(꼴 아님)` | `file line at`(정수 — 줄 머리 시각, 못 읽으면 넣은 때). 손잡이 `history_raw_days`(기본 90일)를 넘으면 지움 |

- 찾아보기: `events(lane)`·`events(sha)`·`events(state)`·`merges(lane)`·`audits(lane)`·`queue(name)`·`lanes(name)`·`prs(lane)`·`raw(at)`·`ops(kind)`.

## 보기 provenance — 착지 한 번 = 한 줄

- 착지: 레인 사건 「착지」(`x_kind`=`lane`, sha 7자 이상, 「이미 … 에 있음」 정리 빼고 — `opsstate.LandedEvents`와 같은 셈)를 레인·sha 앞 8자로 묶는다(병합기 기계와 레인이 같은 착지를 함께 적어도 한 줄).
- 이어 붙이기는 모두 레인 이름으로 한다(같은 이름을 다시 쓴 레인은 감사·PR이 섞일 수 있다 — 반송만 그 착지 앞으로 자른다).

| 칸 | 어디서 |
|---|---|
| `sha` `lane` `landed_at` `land_machine` `repo` | 착지 사건(sha는 가장 긴 것, 시각은 가장 이른 것) |
| `project` | 대기열 지금 판의 `project` |
| `owner` | 대기열 지금 판의 `owner` → 레인 기록 `owner` → 사건 `owner`(처음 있는 것) |
| `work_machine` `work_term` | 그 착지 앞 마지막 「완료」 사건의 기계·터미널 |
| `audit_rounds` | 그 레인의 감사 차수 ID 수(0 = 감사 없음) |
| `audit_verdict` `audit_hml` `audit_machine` | 가장 높은 차수의 판정(`pass`·`fix`)·`x_hml`·기계 |
| `merger_machine` `merge_queue` `merger_clone` `merge_why` `verify_path` `verify_machine` `submitted_at` `merged_at` | 후보 SHA가 착지 sha와 같은(앞자리) 병합기 「착지」 일지 줄 |
| `bounces` `bounce_why` | 그 착지 앞 「돌려보냄」 일지 줄 수와 까닭(` \| `로 이음) |
| `prs` | 그 레인의 PR 번호(쉼표) |
| `deploy` | 범용 커밋 12자(`c12`)와 착지 sha가 앞자리로 맞는(어느 쪽이 짧든) 첫 배포 줄(파일 차례)의 `at results` — 그 커밋을 그대로 배포한 때만 찬다. 여러 착지 뒤 머리 하나를 배포하면 앞 착지들은 「없음」(조상 판단은 노트 레인 몫) |

- sha는 양쪽 앞자리로 맞춘다 — 사건 sha는 보고한 글자 그대로라 직접 착지는 8자만 남고, `who`에 전체 sha를 줘도 그 착지가 나온다(감사 atpfh0e M-1, `TestWhoShortLandingSha`).

## 결함 장부 — defects · defect_obs

- 모은 줄이 아니라 판정한 줄이라 앞 세 칸(`k`·`src`·`seen`) 꼴 밖이다 — 정의는 `cmd/hc-history/defects.go` `defectsDDL`, 쓰는 법은 [결함 장부](defects.md).

| 표 | 칸 |
|---|---|
| `defects` | `k`(PRIMARY KEY — sha256("defect" · 출처 · 서명) 앞 32자) `source`(`selfcheck`·`audit`·`notice`·`flaky`·`manual`) `sig` `tool`(도구·파일) `title` `evidence`(가장 늦게 본 것) `status`(열림·요청함·레인·착지·닫힘·결정 필요·구조 필요) `fix_lane`(고침 레인 이름 — 나누기(dispatch)가 요청마다 하나뿐인 이름 `ht-dfx-<열쇠 6자>-<n>`으로 채운다, 착지는 이 이름으로만 잇는다) `fix_sha` `fix_at`(정수) `hits`(정수 — 본 횟수) `first_at` `last_at`(정수) `risk`(위험 영역 이름, 아니면 빈 값 — `internal/riskarea`) |
| `defect_obs` | `k` `obs` `at`(정수) `evidence` — PRIMARY KEY(`k`, `obs`): 한 번 본 것. `k`가 빈 줄은 읽음 표식(`report:<감사 ID>`) |
| `defect_acts` | 나누기 기록 — [나누기](dispatch.md) 「기록 표」 |

- 찾아보기: `defects(status)`.
