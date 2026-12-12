# hc-history: 작업 이력 DB (쌓기·누가·묻기·지난 기록 채우기)

```sh
hc-history ingest [--state] · hc-history backfill · hc-history who <sha|레인> [--json] · hc-history ask '<SQL>'|--q <이름> [--json] · hc-history backup · hc-history notes [--dry-run]
```

- 목적: 흩어진 도구 기록을 SQLite 한 파일에 쌓아 「이 착지는 누가 작업·감사·병합했나」를 한 번에 묻는다(2026-12-03 사용자 「누가 병합 시켰는지 누가 감사를 했는지, 누가 작업을 했는지 등등 기록을 좀 모두 남겨놓아야 … sqlite3 같은걸로」 → 「사건 DB + 커밋 꼬리말 (추천)」).
- 쓰는 쪽 도구는 그대로다 — 이 도구는 기록을 읽어 쌓기만 한다.
- 하위 명령 바로 뒤의 `--help`·`-h`는 그 명령의 도움말(`help/<명령>.txt`)을 내고 종료 0이다(sqlite3가 없어도 — `TestSubHelp`).
- 표 꼴은 [표 꼴](schema.md) 한 곳이고, 실행 기록(모델·추론)·커밋 노트는 뒤 레인(ht-history-runs·ht-history-notes)이 그 꼴에 맞춘다.

## DB

- SQLite 한 파일이고, Go 의존성을 늘리지 않으려고 시스템 `sqlite3`(맥·리눅스 `/usr/bin/sqlite3`)를 부른다.
- `sqlite3`가 PATH에 없으면 모든 명령이 한 줄 안내와 종료 2로 끝난다(이 도구만 멈추고 다른 도구는 그대로).
- 자리는 개인 설정 키 `history.db`(`~/`는 집)이고, 없으면 `${XDG_DATA_HOME:-~/.local/share}/hc-history/history.db`다.
- `~/.sqliterc`는 읽지 않는다(`-init /dev/null`).

## 쌓기 (ingest)

- `hc-history ingest`는 표준 입력의 `hc-lane logs` 출력(`기계<TAB>파일<TAB>줄` — [hc-lane logs](../hc-lane/logs.md) 「출력과 종료」)을 넣는다.
- 파일 칸으로 표를 고른다: 사건 → events, 병합기 일지 → merges, 운영 기록 → ops, 쓸기 기록 → closes, 대기열 감시 기록의 PR 줄 → prs, 병합기 로그 실패 줄 → ops, 실행 기록 `runs.tsv` → runs([실행 기록](../hc-lane/launch.md#실행-기록-runstsv)).
- 모든 줄(모르는 파일 포함)은 원본 그대로 raw에도 들어간다.
- `(잘림 — 앞 n바이트 건너뜀)` 줄은 빠진 구간(gaps) 한 줄이 된다 — 그 뒤 같은 기계·파일의 첫 줄을 함께 적어 같은 입력이면 같은 줄이다.
- `hc-history ingest --state`는 이 기계의 상태 표에서 바뀐 줄만 넣는다: 대기열 `queue.tsv`·감사 `audit.tsv`·착지 장부 `landed.tsv`(hc-fill 자료 폴더), 운영 일지 `journal.jsonl`(넘긴 옛 파일까지), 배포 기록 `deploy.tsv`(herdr-sync 상태 폴더), 레인 기록 `lanes.tsv`(hc-lane 상태 폴더). 끝 줄바꿈 뒤 반쪽 줄은 쓰는 중일 수 있어 넣지 않는다 — 다 쓴 뒤 다음 부름에 든다(2026-12-12 ht-audit-fix-1212, backfill·logs와 같다).
- 경로는 각 도구의 규칙 그대로다(환경 `HC_FILL_DATA`·`XDG_STATE_HOME`·`HERDR_TOOLS_JOURNAL`) — 그 도구 코드의 규칙 글이 바뀌면 `TestStatePathsMatchTools`가 실패한다.
- 같은 줄을 두 번 넣어도 한 줄이다(표마다 열쇠 — [표 꼴](schema.md) 「열쇠」) — 기록 모으기는 「잃는 것보다 두 번」이라 같은 줄이 다시 온다.
- 한 번 넣기는 한 묶음(`BEGIN IMMEDIATE … COMMIT`)이다 — 한 단계라도 실패하면 아무것도 안 들어가고 종료 1.
- 출력은 `넣음: <표> <새 줄 수> · … · raw 보관 기한 넘어 지움 <n> (DB <경로>)` 한 줄이다.

## 기록 줄은 믿지 않는 글이다

- 값은 SQL 글에 잇지 않는다: 임시 CSV 파일 → `sqlite3 .import`로 받는 표 `hc_stage` → `INSERT … SELECT`로만 옮긴다.
- SQL 글에 들어가는 것은 이 도구가 정한 표·칸 이름과 정수뿐이다.
- 작은따옴표·탭·줄바꿈은 그대로 들어간다(`TestUntrustedLines` — `'); DROP TABLE` 꼴 줄이 글로 남고 표는 그대로).
- NUL 바이트는 `sqlite3 .import`가 그 자리에서 칸을 끊어 `␀`(U+2400)로 바꿔 넣는다.

## 원본 줄 보관

- raw 표는 손잡이 `history_raw_days`(기본 90일, [손잡이](../ops/knobs.md))보다 오래된 줄을 ingest·backfill 끝에 같은 묶음 안에서 지운다.
- 줄의 나이는 줄 머리 시각(첫 칸이 RFC3339 또는 `2006-01-02T15:04:05-0700`)이고, 못 읽으면 넣은 때다.
- 정리된 표(사건·착지·감사·조치·오류·배포·닫음 등)는 지우지 않는다(설계 「지우지 않는다」 — 1년에 200MB 아래 어림).
- 기본 90일의 근거: 원본 줄은 정리된 표가 못 담은 것을 되짚는 데만 쓰고, 석 달이면 지난 감사 두세 바퀴를 덮는다.

## 지난 기록 채우기 (backfill)

- 이 기계 상태 표 전부(`ingest --state`와 같은 것)를 넣는다.
- 이 기계와 `hc machine ls`의 연결된 기계마다 사건·병합기 일지·실행 기록·대기열 감시 기록·운영 기록(넘긴 `ops.tsv.1`까지)·쓸기 기록 전부(logs가 받는 파일 모두 — `TestBackfillCoversLogTable`)와 병합기·착지 로그(`merger-logs/`·`land-logs/`)의 실패 줄 전부를 넣는다.
- 파일 칸은 `hc-lane logs`와 같은 글자라 나중에 logs로 같은 줄이 와도 한 열쇠다.
- 다른 기계는 `hc exec --json`으로 4MB씩 나눠 읽는다(hc exec 출력 상한 8MB — 12-01 재감사 H1). 읽는 사이 파일이 줄면(넘기기) 짧게 온 조각은 버리고 그 앞의 완전한 줄까지 넣는다. 조각 사이에 다른 파일로 바뀌었으면(inode가 다름 — 더 커졌어도) 그 조각부터 같은 규칙으로 버린다(옛 판·새 판 조각을 이어 붙이지 않는다, 2026-12-12 ht-audit-fix-1212).
- 실패 줄은 로그 50개씩 묶어 읽고, 4MB를 넘으면 묶음을 반으로 줄인다(로그 하나가 넘으면 그 기계는 실패). 빈 로그 폴더·파일이 아닌 항목은 이 기계 읽기처럼 빈 결과·건너뜀이다(2026-12-12 ht-audit-fix-1212 — 옛 판은 원격 목록 글이 종료 1이라 그 기계 전체가 「못 넣음」).
- 끝 줄바꿈 뒤 반쪽 줄은 받지 않는다(쓰는 중일 수 있다 — logs와 같다).
- 기계 하나가 한 묶음이고, 못 읽은 기계·연결 안 된 기계가 있으면 그 기계는 넣지 않고 종료 1이다.
- sh 없는 기계(읽기가 실패했는데 [기계 OS 등록부](../go/machine-os.md)가 Windows라 하는 기계 — 오류 글로 가리지 않는다, herdr-sync와 같다)는 원래 기록이 없는 곳이라 `<기계>: 건너뜀 (sh 없음 — Windows 등)`으로 적고 못 넣은 대수·종료 코드에 넣지 않는다([hc-lane logs](../hc-lane/logs.md)의 「sh 없음 — 대수 밖」과 같다).
- 다시 불러도 줄이 늘지 않는다.
- 기록 위치 파일 `logs-cursor.tsv`는 읽지도 쓰지도 않는다(자가 점검 모으기가 쓴다).

## 누가 (who)

- `hc-history who <sha 앞 7자 이상|레인>`은 보기 `provenance`의 그 착지마다 한 덩이를 낸다.
- 칸: 지휘, 작업 기계(터미널), 작업 실행(기계·모델·추론·대화 기록 폴더·시작 시각 — runs 표, 착지 시각까지, 없으면 `실행 기록 없음`), 감사 차수·마지막 판정·높음/중간/낮음·기계, 병합기·검증 길(미리 검증/직접 검증)·검증 기계·까닭, 반송 수와 까닭, PR, 착지 시각·기계, 배포.
- 빈 칸은 `없음`, 감사가 없는 착지는 `!! 감사 없음 !!`이다.
- 착지 기록이 없으면 `착지 기록 없음`과 종료 1, 꼴이 아닌 인자는 종료 2다.
- 감사 실행은 그 레인 감사 줄(`audit-<ID>`)의 실행마다 `감사 실행   <차수>차 <기계> <모델>·<추론> · 대화 기록: …` 한 줄이다.
- `--json`은 provenance 칸 그대로에 그 착지의 실행 목록 `runs`(sha·role·machine·model·effort·transcript·at·round)를 더한다.
- 그 착지가 고친 결함 장부 줄마다 `닫은 결함 <열쇠 12자> <상태> — <제목>` 한 줄(`--json`은 칸 `defects` — k·title·status·fix_sha)을 더한다([결함 장부](defects.md)).
- 인자는 꼴(16진 sha·레인 이름 글자)을 본 뒤에만 질문 글에 든다.

## 묻기 (ask)

- `hc-history ask '<SQL>'`은 `sqlite3 -readonly -safe`로 연다 — 머리 줄이 있는 탭 칸, `--json`이면 JSON.
- sqlite3 출력은 늘 `-json`으로 받아 이 도구가 탭 칸으로 바꾼다 — sqlite3 자체의 탭 꼴은 판마다 달라서다(3.54는 공백·한글·빈 값을 따옴표로 감싼다, 3.45는 안 감싼다 — `TestSqliteJSONOnly`).
- 문장마다 SELECT·WITH·VALUES·EXPLAIN으로 시작해야 하고, 따옴표·주석 밖에 쓰기·붙이기·설정 낱말(INSERT·UPDATE·DELETE·REPLACE INTO·CREATE·DROP·ALTER·ATTACH·VACUUM·PRAGMA·BEGIN 등)이 있으면 거절(종료 2, DB를 열지 않음)이다.
- SQL은 인자로 넘겨 점 명령(`.shell` 등)이 끼지 못하고, 첫 글자 `.`도 거절이다.
- `-safe`가 파일 쓰기·확장 읽기 함수를 막는다(`writefile` 시험).
- 이름 붙인 질문 `ask --q <이름>`: `bounce-why`(반송 까닭 순위), `held`(기계별 정리 막힘), `land-time`(프로젝트·날짜별 착지 수·제출→착지 분), `ops-kind`(오류 종류별 수), `lands-day`(날짜별 착지·반송).
- 이름 붙인 질문의 결과는 `TestNamedQueries`가 가짜 원본을 따로 센 값과 맞춘다.
- 기록의 시각은 UTC(`…Z`) 그대로다.
- 이름 붙인 질문이 날짜로 가를 때(`lands-day`·`land-time`)는 이 기계 시간대(`TZ`, 없으면 시스템 시간대)로 가르고 머리를 `날짜(이 기계 시간)`로 적는다 — 사용자 「한국 시간으로 해야 하는거 아니야?」, `hc-lane events·stats --since`가 시간대 없는 날짜를 이 기계 시간대로 읽는 것과 같은 뜻.
- 직접 묻는 SQL도 같게 하려면 `date(at,'localtime')`을 쓴다.

## 사본 (backup)

- `hc-history backup`은 DB 옆에 `<DB>.<YYYYMMDD>.bak`을 하루 한 번(`sqlite3 .backup`) 만들고 날짜 사본은 가장 새것 7개만 둔다.
- 오늘 사본이 있으면 만들지 않는다.
- 다른 기계로 옮기기는 이 명령 밖이다(NAS 계획과 함께 따로).

## 커밋 노트 (notes)

- `hc-history notes`는 착지한 커밋마다 「누가 작업·감사·병합했나」 꼬리말 줄을 이 기계 전용 참조 `refs/notes/hc-local`에 붙여 origin `refs/notes/hc`로 올린다 — [커밋 노트](notes.md).

## 결함 장부 (defect)

- `hc-history defect scan|add|ls|show|decide`는 찾은 문제(자가 점검 후보·착지한 레인의 남은 감사 지적·되풀이 알림·흔들리는 시험·손으로)를 뿌리마다 한 줄로 쌓고, 사람·지휘가 정한 것(둠·잡음·닫힘·열림)을 적는다 — [결함 장부](defects.md).
- `hc-history dispatch`는 열린 결함을 읽기 전용 분류 레인으로 가른 뒤 새 결함만 받은편지 고침 요청으로 낸다(위험 영역·구조 필요는 지휘에게) — [나누기](dispatch.md)·[분류](triage.md).

## 깔기

- 바이너리 줄은 `도구  .local/bin/hc-history  tools:cmd/hc-history  macos`이다(DB가 지휘 맥, 제어 상태 표가 제어 기계 — 모두 macOS).
- 리눅스 워커에는 깔지 않는다: 상태 표가 없고, 그 기계 기록은 지휘 맥의 backfill·logs가 hc exec로 읽는다.
