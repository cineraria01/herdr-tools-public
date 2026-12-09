# 상태 한 장 (hc-fill state)

- 기계·대기열·레인·병합 줄·배포·감시·손잡이를 명령 하나로 보인다(2026-11-24 ops-state, 방향은 [설계안](agent-managed-design.md) 4-1).
- 왜: 전체를 보려면 지휘 에이전트가 명령 예닐곱 개(대기열 status·ls, 기계별 원격 호출, 병합기 일지, 원격 참조, 도구 판)를 손으로 맞춰야 했다.
- 사람용 `hc-fill state`와 기계가 읽는 `hc-fill state --json`은 같은 사실을 담는다.
- 읽기만 한다(잠금·상태 파일 쓰기 없음). 모르는 값은 모름(json `null`과 `why`)이고 0·정상으로 적지 않는다.
- 판단은 하지 않는다. 「눈에 띄는 것」은 판단이 필요해 보이는 사실의 목록일 뿐이고, 조치는 지휘가 정한다.

- 칸 이름은 시험 `internal/opsstate/state_test.go`(⑤)가 아래 「json 칸」 표와 맞춘다 — 칸을 더하면 표에 한 줄 더한다.

## 쓰는 법

- `hc-fill state` 사람용 표, `hc-fill state --json` 압축 json 한 줄, `--all`은 추리지 않은 전체(아래 「기본과 --all」). 인자는 이 셋뿐이고 함께 쓸 수 있다.
- 지휘 에이전트는 `--json`의 `fingerprint`를 기억해 두고, 다음에 같으면 나머지를 다시 읽지 않는다.
- `notable`이 비어 있지 않으면 `hc-fill advise`로 그 줄의 근거·다음 명령을 본다. 조치는 손잡이([손잡이](knobs.md))·`hc-fill machine`·`prio`·`retry`·`merger restart` 같은 기존 명령으로 한다.

## 기본과 --all

- 기본 출력은 지금 움직이는 것만 보이고 나머지는 개수 한 줄로 줄인다(2026-11-24 ops-state-trim — 배포 직후 942줄이었다: 레인 절 472줄 가운데 끝난 줄 291, 감시 14줄 가운데 「안 돎」 12).
  `--all`은 추리지 않은 전체, `--json`도 같은 규칙이다(`--all --json`은 전체). 숨긴 개수는 json `hidden`에 있고, `--all`이면 `hidden`이 `null`이다.
- 레인: 끝난 레인은 대기열 줄의 끝 칸이 적힌 레인이다([대기열 파일](../hc-fill/queue.md) 「끝 칸」 — run 바퀴가 끝을 안 자리에서 한 번 적고, status·state·웹·ls·advise·넘기기가 그 칸만 읽는다).
  단계 글·마지막 사건·착지 표식으로 화면마다 짐작하지 않는다(2026-12-01 ht-row-end-state — 같은 레인이 status는 「착지」, state·웹은 「감사 통과 받음」이었고, 이 판정을 다섯 번 넘게 따로 고쳤다).
  끝 칸이 있는 줄의 단계는 그 끝(착지 <sha 8> <월-일 시:분>·반송 끝 글·되돌려줌·끝남)이고, 터미널이 살아 있으면(정리 중) 끝난 레인으로 치지 않으며, 기계 연결을 모르는 것은 끝 칸이 이긴다(꺼진 기계의 끝난 줄이 「모름(연결 안 됨)」이었다).
  끝난 레인은 끝난 지(끝 시각) `state_done`분(손잡이, 기본 60) 안이면 남기고, 넘으면 숨겨 「끝난 레인 <n>줄 숨김(--all)」 한 줄로 센다.
  나머지 단계(작업 중·감사·감사 대기·완료·제출됨·주차·대기·막힘·꺼져 죽음·띄우기 거절·모름)는 나이와 무관하게 남긴다.
- 감시: 도는 것과 모름만 남기고, 안 도는 것은 「안 도는 지휘 흔적 <n>개」 한 줄로 센다.
- 배포: 배포 기록에 건너뜀만 있는 기계(이 기계 판 대상이 아님 — 다른 OS 등)는 「대상 아님 <n>대」 한 줄로 센다. 실패·충돌만 있는 기계는 모름 그대로 남는다.
- 기계 건강: 닿은 기계 모두 건강 넷이 모름이면 줄마다 적지 않고 절 끝에 「건강 값 없음 — 점검이 아직 안 남김」 한 줄, 하나라도 값이 있으면 값이 있는 기계 줄에만 적는다.
- 지문은 늘 추린 상태로 만든다(`--all`도 같은 지문 — 숨긴 줄·숨긴 개수는 지문에 없다). 눈에 띄는 것은 보이는 것으로 만든다(`--all`이면 안 도는 감시도 나온다).
- 지휘가 봐야 하는 줄(막힘·띄우기 거절·감사 대기·모름)은 숨기지 않는다. 끝난 레인만 시간으로 숨긴다.

## 어디서 모으나

- 바퀴가 남긴 기록을 다시 쓴다(원격을 더 부르지 않는다). 나이는 `sources[]`의 `tick` 줄(마지막 바퀴가 끝난 뒤 초).
  - 기계 부하·코어·쓴 자리·안 띄운 까닭: `<DATA>/load.tsv`([부하](../hc-fill/load-steer.md)). 자리 상한·레인 상한은 설정 `machine` 줄과 `seats@` 손잡이.
  - 병합기 살아 있음·줄 길이: `<DATA>/merger-alive.tsv`(hc-fill 바퀴가 적는다). 바퀴가 읽은 큐의 레인도 줄 차례대로 적어(12칸), 제출한 레인의 단계가 「제출됨(병합기 줄 n번째)」다 — 큐를 못 읽었거나 옛 기록이면 「줄 모름」.
    살아 있는 병합기는 같은 줄에 [병합기 상태 한 장](../hc-lane/merger-state.md)(13칸, 못 읽은 까닭 14칸 — run 바퀴가 `hc-merger --state`로 이 기계·다른 기계 모두 같은 길로 받음)을 둔다. 지금 단계·마지막 진행·기다리는 대상(주소)·착지 안쪽 단계는 이것만 읽는다.
    그 기록의 단계가 추측 검증 기다림이면 구성원에 「· 묶음 검증 중 <기계,…> k분째 · 맨 앞 n분째」(k = 그 기계 검증을 띄운 때부터 — 다른 기계에 다시 맡기면 0부터, n = 맨 앞이 된 때부터. 2026-12-03 ht-merge-time-words — 옛 글은 n만 「검증 중 n분째」로 보였다), 일꾼이 그 기계의 도는 검증이 끝나길 기다리면(`load-wait`) 「· 묶음 검증 자리 대기(레인 검증 n) <기계> k분째 · 맨 앞 n분째」(옛 「— 부하 대기」), 맡길 기계를 기다리면(기다리는 일꾼 없음) 「· 묶음 검증 자리 기다림 · 맨 앞 n분째」, 착지면 맨 앞 레인에 「· 착지 중 n분째[ — <안쪽 단계> m분째]」를, 병합 쪽 풀이 때문에 착지를 미룬 레인(기록 `holds`)에 「· 착지 미룸 — 병합 쪽 풀이 중인 <레인>의 충돌 파일(<파일>)을 고친다 · …」를 붙인다(`hc-fill status`도 같은 덧말 — 미룬 레인은 병합기를 기다리는 것이라 멈춤으로 보지 않는다). 기록이 2분(`opsstate.MergeRecStaleS`) 넘게 묵었으면 덧말 끝에 「 (기록 n분 전)」(나이는 지금 시계로 늘린 것이라). `merge[].waits[].live`는 주소가 빈 값(병합기가 아직 못 적음 — 다시 맡긴 직후)이면 `gone`이 아니라 `?`.
  - 병합기 검증·건너뜀·맡김(이력): 같은 병합기 기록 한 장의 일지 요약 `hist`(병합기 기계의 `hc-merger --state`가 그 기계 일지에서 그 병합기 줄로 센 것 — [병합기 상태 한 장](../hc-lane/merger-state.md) 「일지 요약」). 병합기가 어느 기계든 같은 길이고, 이 기계 일지 파일은 읽지 않는다.
    최근 착지 20번(후보 SHA로 묶고 「이미 … 에 있음」 정리는 뺌 — `hc-lane merger --why`와 같은 셈)의 수·미리 검증한 판 그대로 착지 수(같은 부모·같은 내용으로 미리 돌린 검증이 통과해 다시 안 돌림 — 화면 「미리 검증 그대로 <비율>」, 옛 일지 글 「검증 건너뜀」도 셈)와 마지막 착지의 착지 시간(시작 → 끝, 검증 포함), 그 20번 동안(그 앞 착지 뒤부터)의 검증 맡김(추측 기다림 — 재감사 병합기 낮음 7 전에는 맡김 줄 마지막 20개였다). 일지는 지금 상태 판정에 쓰지 않는다.
    기록이 없으면(병합기가 안 돎·바퀴가 아직 안 읽음) 까닭은 기록 쪽 하나, 기록에 요약이 없으면(그 기계 hc-merger가 옛 판) 수는 `null`과 「검증 시간·건너뜀 이력 모름(…)」. 누구 것인지 모르는 옛 일지 줄(13칸 없음 — 후보 커밋이 그 클론에 없고 같은 큐·레인 줄도 없음, [병합기 상태 한 장](../hc-lane/merger-state.md) 「그 병합기 줄」)을 뺐으면 그 수를 `why`에 — 병합기 기계 일지 하나의 수라 그 기계의 첫 병합 줄(프로젝트 이름순)에만 한 번(2026-12-03 ht-backlog-fill-1203 — 웹 병합기 칸에 프로젝트마다 되풀이됐다).    (2026-11-30 ht-merger-record-one — 전에는 이 기계 일지를 읽어, 병합기를 다른 기계로 옮긴 뒤 「원격으로 안 읽음」이거나 묵은 숫자였다.)
  - 레인 마지막 사건·최근 사건: `<DATA>/last.tsv`([마지막 보고](../hc-fill/last-report.md)). 그 사건 시각(9칸 유닉스 초)부터 지금까지가 `stage_age_s`다.
  - 오늘 착지(`landed_today`): 착지 장부 `<DATA>/landed.tsv` **하나만** 센다 — 이 기계 오늘 것(「이미 … 에 있음」 정리는 뺌), 레인마다 마지막 하나. `last.tsv`(마지막 사건)는 더하지 않는다: 그 줄은 다음 사건에 바뀌고 병합기의 「이미 … 에 있음」 착지 사건도 착지로 적어, 장부에 없는 레인이 셌다가 빠졌다(2026-11-30 「119 까지 올라갔다가 왜 다시 118 로」, ht-landed-one-source). 이 기계 병합기 일지도 읽지 않는다(병합기 착지는 장부가 병합기 기계 사건으로 이미 센다). 같은 날 안에서 이름 집합은 줄지 않는다(`TestLandedTodayNeverShrinks`).
    장부는 run 바퀴가 쓴다: 바퀴가 읽은 레인 사건(`hc-lane events` — 병합기 기계·레인 기계 사건 모두)의 착지를 덧붙인다(첫 줄 `#read <초> <까닭|->`, 줄 「레인 프로젝트 착지 초」, 이틀 지난 줄만 버림).
    그래서 착지 뒤 「정리됨」 같은 사건이 와도 빠지지 않고, 병합기가 어느 기계에서 돌든 센다. 사건은 바퀴마다 파일 전체를 읽으니 장부를 처음 쓰는 바퀴도 그 앞 착지를 함께 적는다.
    다른 기록으로 안 되는 까닭: `last.tsv`는 레인마다 마지막 사건이고, 병합기 일지는 병합기 기계에만 있고, 착지 표식 `refs/hc-landed`는 원격이다.
    장부가 없거나(옛 판 바퀴) 마지막 바퀴가 착지 사건을 다 못 읽었으면(사건 읽기 실패, 병합기 큐·병합기 기계 사건 못 읽음, `reland_max 0`이고 PR 거울도 꺼져 바퀴가 병합기 사건을 안 읽음) `sources[]`의 `landed` 줄 `why`에 까닭 — 수는 아는 만큼이고 화면은 「모름」이다.
    이 `landed` 모름은 손댈 것 목록에 「판정 못 함」으로 보이기만 하고 다른 항목을 붙잡지 않는다(advise·운영 에이전트).
  - 대기 까닭: 띄우기 거절 기록 · `overlap.tsv` 겹침 · `need.tsv` 능력 · `pinned.tsv` 묶인 기계([묶인 기계](../hc-fill/pinned.md)) · 대기열의 선행 칸 · 그 밖은 「자리·차례」(기계별 까닭은 `machines[].skip_why`).
- 감시 터미널 이름: 이 기계 지휘는 `lane-watch-<주인 주소>`, 다른 기계 지휘(`<기계>/<ID>`)는 hc-lane이 그 기계에 띄운 `lane-watch-<ID>`이고 그 기계 터미널만 맞춘다(2026-11-30 ht-ctl-coord-paths — 넘긴 뒤 주인 칸이 모두 `<지휘 기계>/<ID>`라 맞는 감시가 돌아도 「안 돎」이었다).
- 이번에 부르는 것(`sources[]`의 `hc` 줄 — 호출 수·초): `hc ls --json`(레인 살아 있음·감시 터미널) · `hc machine ls --json`(기계 연결). 둘 다 이 기계 코어에 묻는 것이다.
- 배포 기록의 옛 이 기계 이름 `맥`은 설정 `local` 기계로 읽는다(herdr-sync가 그 이름으로 적기 전 기록 — [이 기계 이름](../herdr-sync/local-name.md)).
- 배포(`deploy` 줄): **배포 기계**의 herdr-sync 배포 기록 `~/.local/state/herdr-sync/deploy.tsv`에서 기계마다 결과가 같음·씀인 마지막 줄의 커밋(「기록상 판」)과, 그 기계 범용 저장소의 `git rev-list --count <판>..origin/main`(fetch 없이 — 판마다 한 번).
  - 배포 기계: 설정 `on-land` 줄 가운데 `herdr-sync`를 부르는 줄이 `… --on <기계> …`(`hc exec --on`)이면 그 기계, 아니면 이 기계(제어 기계). 배포 표식 `deploying`(배포 밀림 보류)·배포 직후 점검 차례([격리](../hc-fill/cordon.md))도 같은 기계에서 읽는다(2026-11-30 ht-ctl-coord-paths — 대기열을 넘긴 뒤 배포를 지휘 기계에 두면 「배포 기록 없음」만 보였다).
  - 범용 저장소: 이 기계면 `HERDR_TOOLS_REPO`, 아니면·없으면 설정 `repo <그 on-land 줄 프로젝트(없으면 herdr-tools)> <배포 기계>` 줄. 줄이 없으면 밀린 수는 모름이다.
  기계의 실제 바이너리를 보려면 `herdr-sync --status`(기계마다 원격 호출)를 쓴다.
- 손잡이: 공통 손잡이 저장의 살아 있는 줄. 최근 조치: 운영 일지 24시간 안 마지막 5줄([일지](journal.md)).

## 모름

- 마지막 바퀴에 그 기계 부하를 못 읽었으면(읽은 때가 바퀴 끝보다 5분 넘게 앞) `load1`·`cores`·`load_per_core`는 `null`이고 치우침에도 안 쓴다.
- `verifies`는 부하와 같은 호출에서 읽어 같은 규칙으로 `null`이고, 그 기계에서 `hc-lane merger --spec-idle`을 못 부르면(옛 판 등) 부하만 있고 `null`이다. 기계 줄·치우침 근거에는 1 이상일 때만 「검증 n」으로 보인다(모름을 0으로 적지 않는다, 2026-11-26 ht-skew-verify-cause — 레인 0인 바쁜 기계가 병합기 추측 검증으로 바빴는데 「도는 레인 0」만 보여 같은 날 두 번 손으로 찾았다).
- 닿지 못한 기계(`hc machine ls`에서 연결 아님)는 `reach: unknown`·`why: 연결 안 됨`이고 잰 칸은 모두 `null`이다 — 바퀴 기록에 지난 부하가 있어도 지금 값으로 적지 않는다.
- `hc machine ls`를 못 읽으면 이 기계 말고는 모두 `연결 모름`. `hc ls`를 못 읽으면 레인 단계가 「모름(hc ls 못 읽음)」이고 `lanes`·`watch[].alive`는 `null`.
- 아직 모으는 곳이 없는 칸은 `null`이다:
  - `machines[].health` 넷(잠자기·키체인·디스크·Tailscale) — 기계 건강 점검이 기록을 남기면 채운다.
  - `merge[].recent_verify_s`·`skip_ratio`·`lands`·`skipped`·`delegated`(이력 — 일지 통계) — 병합기 기록이 없거나, 기록에 일지 요약이 없거나(그 기계 hc-merger가 옛 판), 병합기 기계에서 일지를 못 읽었으면 모두 모름(`merge[].why`에 까닭). 병합기가 어느 기계든 같다.
  - `merge[].last_round_age_s`·`phase…`·`waits`·`inner` — 병합기 기록(run 바퀴가 `hc-merger --state`로 이 기계·다른 기계 모두 같은 길로 받아 둔 것)이 없으면 모름. 옛 판 병합기면 `why`에 「모름(옛 판 병합기 — 다시 띄우면 기록)」.
- `stage_age_s`는 마지막 사건 시각에서 잰다 — `last.tsv` 9칸(유닉스 초)으로. 9칸이 없는 옛 줄(끊긴 기계의 지난 값)만 4칸 시:분으로 재서 하루 넘게 머문 단계가 하루 미만으로 읽힌다.
  2026-11-30 ht-board-fix 전에는 모든 줄이 시:분이라, 며칠 전 정리된 레인이 몇 분 전으로 읽혀 끝난 줄 창(`state_done`)에 안 걸렸다(지휘 맥 `lanes` 72줄 가운데 54줄이 끝난 줄).
  사건이 아직 없는 레인은 `stage_age_s`가 null이고(판정 — advise 「같은 단계에 오래」 — 은 그대로), 사람 출력 레인 절만 같은 한 장의 `machines[].work[].since`(그 레인 터미널을 띄운 때)로 「n분째(띄운 뒤)」를 보인다 — 전에는 일하는 레인이 모두 「모름째」였다(ht-smalls-1130).

## 상태 지문

- 판단 칸만으로 만든 12자: 기계(닿음·까닭·에이전트 수·자리·레인·상한·건강·조정·안 띄운 까닭) · 대기열(상태별 수·가장 오래 기다린 줄과 까닭) · 레인(이름·기계·단계·마지막 사건) · 병합 줄(길이·병합기) · 배포(판·밀림·까닭) · 감시 · 손잡이 · 최근 조치·사건 · 눈에 띄는 것.
- 넣지 않는 것: 만든 시각, 재료 나이, 머문 시간·기다린 시간, 1분 부하·코어당 부하, 검증 시간·건너뜀 비율. 글 칸(눈에 띄는 것·안 띄운 까닭)은 숫자를 빼고 넣는다 — 「95분」이 「96분」이 되어도 같은 지문이다.
  레인 단계 글은 경과 분(「감사 대기(자리 없음 N분)」)만 빼고 넣는다 — 감사 차수·sha는 판단 칸이라 남는다.
- 시간만으로 바뀌는 길 하나: 최근 조치는 24시간 창의 꼬리라, 새 조치가 없어도 오래된 줄이 창 밖으로 빠지면 지문이 바뀐다(보이는 사실도 실제로 바뀐다).
- 최근 사건은 `last.tsv` 사건 시각(9칸 유닉스 초)으로 늦은 것 먼저 세운다. 9칸이 없는 옛 줄은 뒤에 선다(시:분 글자로 세우면 며칠 전 23시대 사건이 늘 맨 위였다).

## 눈에 띄는 것

- [지금 손댈 것](advise.md)(`hc-fill advise`)의 항목을 요약 한 줄씩(「무엇 — 근거」) 적는다 — 같은 판정을 두 군데 두지 않는다(2026-11-24 ops-advise).
  항목 종류·문턱 손잡이·다음 명령·확신은 그 문서에 있다. 상태 한 장에는 다음 명령이 없으니, 줄이 있으면 `hc-fill advise`로 본다.
- 규칙으로 조치하지 않는다. 문턱은 손잡이다(`hc-fill knob set <이름> <값> --why …`): `state_stage`·`idle`·`advise_wait`(부하 치우침은 [한 장](#한-장)의 판정).
- 이 기계의 상주가 옛 판·판 모름이면(hc-sweep 상주 판 점검 결과 한 장, [상주 판 점검](../hc-sweep/resident.md), 문턱 `sweep_resident_grace`) 그 줄도 여기에 나온다.

## 흔한 판단 예

- 「기계 A 코어당 3.1, 기계 B 0.1」 → 대기 줄이 있으면 `hc-fill machine A --seats <n> --for 60 --why …`로 A 자리를 잠깐 줄인다. 대기 줄이 없으면 그대로 둔다.
- 「레인 X 같은 단계에 120분 — 작업 중」 → 그 레인 화면을 `hc read`로 본다. 「완료」 단계에 오래면 감사 수거가 막혔는지 `hc-fill status`의 감사 비고를 본다.
- 「배포 4커밋 밀림」 → `herdr-sync --status`로 실제 판을 확인하고, 병합 줄이 비었을 때 배포한다.
- 「병합기 p: gone」 → `hc-fill merger restart p --why …`.
- 「지휘 t 감시 안 돎」 → 다음 바퀴에 hc-fill이 다시 띄운다(열린 레인이 있는 주인). 이어지면 `hc-lane coord --watch t`.

## 한 장
기계마다 「지금 하는 일 한 장」(`internal/busy` — 2026-12-03 ht-busy-one-sheet·ht-busy-sheet-users, 사용자 「쉬는중이라고 나오면서 90% … 맞지 않지 않나?」 → 「위와 비슷한 부분들 모두 조사후 수정」)과 그 한 장을 보는 바쁨 판정 하나(`busy.Busy`)를 쓰는 곳이 모두 같은 결과만 읽는다.
- 배치(등급 건너뜀·같은 등급 안 차례·모두 바쁨 관문·부하 여유) · 병합기 검증 기계 고르기(`hc-merger` `pickState` — 같은 재기 `hc-lane merger --spec-idle`을 `busy.ProbeSheet`로) · 코어 업데이트(`hc-core-relaunch --update`의 「검증 중」) · 상태 한 장 `machines[].sheet` · `hc-fill status` 기계 줄 끝 「판정 …」 · 상황판 · advise 치우침(바쁨 = 판정 `바쁨`, 한가 = 판정 `한가함` — 코어당 부하 잣대를 따로 두지 않는다. 옛 손잡이 `state_hot`·`state_cool`은 없앴다).
- 「같은 한 장 → 같은 단계」는 판정 재료(검증 갈래·못 잼·묵음)에서 그렇다. 부하 문턱은 쓰는 쪽 손잡이라 다를 수 있다 — 배치·상태 한 장은 `load_busy`(코어당 3.0), 병합기 고르기는 `merger_idle_load`(코어당 0.5 — 검증 0 기계 사이 차례에만). 검증 0·코어당 1.0인 기계는 병합기에게 「검증 0·부하 높음」, 상태 한 장에서는 「한가함」이다. advise 치우침의 한가 쪽 목록에는 그 기계 코어당 값을 붙여 사람이 가늠한다.
- 검증 수는 레인 갈래(레인 검증 스크립트·`hc-lane land`·레인이 스크립트 밖에서 바로 돌리는 시험·렌더 — `go test`·`bun test`·`pytest`·`vitest`·`jest`·`ffmpeg`·`xcodebuild` 등)와 병합 갈래(추측 일꾼·착지 실행·병합기 기계의 `hc-merger --round` 아래 착지)로 가른다.
- 값마다 잰 때가 따로다: 1분 부하·검증 수는 바퀴의 부하 조각(`sheet.load_at`), CPU·메모리·SSD는 2분마다 재는 수치 조각(`measured_at`). 한 줄에 둘을 한 나이로 묶지 않는다(사람 글 `opsstate.SheetNote` 「판정 검증 중(검증 2(레인 1 · 병합 1)) · 부하 5.2/10 1분 전 · CPU 29% 3분 전」 — 사람 표·`hc-fill status`·상황판이 같은 글).
- 바퀴 기록이 한도(`sources[].limit_s`)를 넘게 묵으면 손댈 것 `tick-stale` 「판정 못 함: 바퀴 기록 n분 전」(위험)을 한 번 낸다(`opsstate.TickStaleWhat` 한 곳). 상황판 위 줄도 「갱신 n초 전」 옆에 바퀴 기록 나이를 보이고 묵으면 같은 글로 바꾼다.

## json 칸

값이 모름이면 `null`이고, 그 까닭은 같은 줄의 `why`에 있다.

| 칸 | 뜻 |
|---|---|
| `schema` | 꼴 판(정수). 칸 뜻이 바뀌면 올린다 |
| `at` | 만든 시각(RFC3339) |
| `fingerprint` | 상태 지문 — 판단 칸만으로 만든 짧은 값. 지난번과 같으면 다시 읽지 않아도 된다 |
| `sources` | 재료마다 어디서 언제 읽었나 |
| `sources[].name` | 재료 이름: `tick` 대기열 바퀴 기록 · `hc` 이번에 부른 hc ls·hc machine ls · `deploy` 배포 기록과 git rev-list · `journal` 운영 일지 · `landed` 착지 장부(나이는 장부를 마지막으로 쓴 바퀴부터) |
| `sources[].age_s` | 재료 나이(초), 모르면 `null` |
| `sources[].calls` | 이번 호출에서 부른 바깥 명령 수(`hc` 줄은 이 기계 코어에 묻는 hc, `deploy` 줄은 이 기계 git rev-list) |
| `sources[].secs` | 이번 호출에서 그 재료에 든 초 |
| `sources[].why` | 못 읽었으면 까닭 |
| `sources[].limit_s` | 이 나이를 넘으면 그 재료로 판정 못 함(초) — `tick`만: 바퀴 간격(`tick.tsv` 최근 바퀴 끝 사이 중앙값)의 5배, 10분 밑으로는 안 내림. 바퀴 기록이 둘 미만이면 `null`. 넘으면 손댈 것 `tick-stale` 「판정 못 함: 바퀴 기록 n분 전」(위험) 한 번 — 자리·빈 자리·부하·병합기 살아 있음·대기 까닭이 모두 그 바퀴 값이다(2026-12-03 ht-busy-sheet-users, 조사 J-9) |
| `machines` | 기계마다 한 줄 — 설정 `machine` 줄 차례, 그 뒤에 설정에 없는 hc 기계(이 기계 + `hc machine ls`에 등록된 기계, `no_queue`) |
| `machines[].no_queue` | 설정 `machine` 줄이 없는 기계(루프 기계·리눅스 서버·Windows 등) — 보이기만 한다: 자리·레인·빈 자리 칸은 `null`, `hc-fill advise`·지문은 이 기계를 안 본다. 수치·부하는 2분마다 따로 잰다([웹 상황판](web.md) 「재기」) |
| `machines[].name` | 기계 이름 |
| `machines[].reach` | `ok` 닿음 · `unknown` 모름 |
| `machines[].why` | 모름의 까닭 |
| `machines[].load1` | 1분 부하 |
| `machines[].cores` | 코어 수 |
| `machines[].load_per_core` | 코어당 부하 |
| `machines[].live` | 자리를 쓰는 에이전트 수 — 대기열이 띄워 지금 일하는 것([자리 세기](../hc-fill/slots.md)) |
| `machines[].resting` | 자리에 안 드는 쉬는(done·idle) 대기열 터미널 수(감사·착지·다시 넣기 기다림) — 옛 기록이면 `null` |
| `machines[].outside` | 자리에 안 드는 대기열 밖 에이전트 수(사람·지휘 세션·손으로 띄운 레인·루프 — 상태를 보내는 터미널) — 옛 기록이면 `null`. 에이전트 수이지 부하의 까닭이 아니다(대개 쉬는 세션) — 부하는 그 기계에서 도는 레인·검증부터 본다 |
| `machines[].seats` | 자리 상한 |
| `machines[].lanes` | hc-fill이 띄운 레인 수 |
| `machines[].verifies` | 도는 저장소 검증 수(레인·추측·착지 검증 합친 검증 나무 수, `hc-lane merger --spec-idle`과 같은 셈, 부하와 같은 때 읽음) |
| `machines[].merge_verifies` | 그 가운데 병합기 검증(추측 일꾼·착지 실행, `--spec-idle`의 `gates=`) 수 — 자리·레인 상한에는 안 든다. 옛 판 워커·모름이면 `null` |
| `machines[].lane_cap` | hc-fill 레인 상한 |
| `machines[].sheet` | 그 기계의 「지금 하는 일 한 장」과 바쁨 판정([한 장](#한-장)) — 닿지 않음·대기열 밖 기계는 `null` |
| `machines[].sheet.level` | 판정 `한가함` · `검증 중` · `모름` · `바쁨` — 대기열 배치(모두 바쁨 관문 `load_busy`, 부하 여유를 켠 기계는 CPU·바탕 PC CPU 넘침이 이어짐)와 같은 함수 `busy.Busy` |
| `machines[].sheet.why` | 판정 까닭(「검증 2(레인 1 · 병합 1)」·「코어당 4.27」·「부하 모름」), 한가함이면 빈 글 |
| `machines[].sheet.ver_lane` | 레인 갈래 검증 나무 수(레인 검증 스크립트·`hc-lane land`·레인이 바로 돌리는 시험·렌더 — `go test`·`ffmpeg` 등), 모름 `null` |
| `machines[].sheet.ver_merge` | 병합 갈래(추측 일꾼·착지 실행·병합기 기계의 `hc-merger --round` 아래 착지), 모름 `null` |
| `machines[].sheet.load_at` | 1분 부하·검증 수를 잰 때(RFC3339, 같은 조각) — CPU·메모리를 잰 때는 `measured_at`(다른 조각, 2분마다). 모름 `null` |
| `machines[].sheet.host_cpu` | 바탕 PC(WSL이 도는 Windows) CPU %, 바탕 없음·10분 넘게 묵음 `null` |
| `machines[].free` | 마지막 바퀴의 띄우기가 판정한 보통 레인 빈 자리(연결·유형 모를 터미널·멈춤·자리·레인상한을 띄우기와 같은 함수로, `load.tsv`) — 옛 기록이면 모름. `hc-fill advise`의 빈 자리는 이 값만 읽는다 |
| `machines[].cordon` | 어느 점검 항목으로든 격리 중이면 `{"since_s": 가장 이른 시작부터 초, "why": "<까닭>; <까닭>…"}`(저장소 읽기는 「<프로젝트> <폴더>: <오류>」, 그 밖은 항목 머리 「원격 쓰기 거절 — 」 등 + 글), 아니면 `null`([격리](../hc-fill/cordon.md)) |
| `machines[].accept` | 받기 상태(손잡이 `pause@<기계>` — `hc-fill machine <기계> --pause`·`--out`·`--resume`, [부하 보고 고르기](../hc-fill/load-steer.md) 「받기 상태」): `받는 중` · `이번 일까지만`(새 레인을 안 받음) · `뺌`(병합 검증·착지 실행도 안 받음). 대기열 밖 기계(`no_queue`)는 빈 글 |
| `machines[].accept_until` | 그 받기 상태의 기한(유닉스 초, `0` = 계속 — `--for`가 지나면 전 상태로) |
| `machines[].accept_from` | 그 값을 어디서 정했나 — `실행 중 조정`(손잡이) · `설정 파일`(개인 설정 knobs.tsv), 받는 중의 기본이면 빈 글 |
| `machines[].out_pending` | `뺌`인데 병합기 검증 목록 표식(`refs/herdr/spec-verifiers`)에 아직 안 닿음 — 다음 `hc-fill run` 바퀴가 올리기 전이거나 올리기가 실패(다음 바퀴에 다시). 그동안 병합기는 그 기계를 고를 수 있다 |
| `machines[].health` | 건강 |
| `machines[].health.sleep` | 잠자기 끔 상태 |
| `machines[].health.keychain` | 키체인 |
| `machines[].health.disk_free_gb` | 디스크 여유(GB) |
| `machines[].health.tailscale` | Tailscale 연결 |
| `machines[].steer` | 걸려 있는 조정(손잡이) |
| `machines[].steer_tags` | 그 조정마다 짧은 낱말(`자리 n`·`이번 일까지만`·`뺌`(표식에 아직 안 닿았으면 `뺌 · 병합기에 아직 안 닿음`)·`가벼운 일만`·`지목만`·`등급 n` — 웹 상황판 칩, 원문은 `steer`), 없으면 `null`. 이번 일까지만인 기계가 설정 `merger_verifiers`에 든 병합 검증 기계면 `이번 일까지만` 대신 `병합 검증 전용` |
| `machines[].skip_why` | 이번 바퀴 안 띄운 까닭 |
| `machines[].uptime_s` | 가동 시간(초) — 아래 수치는 모두 부하 조각이 마지막으로 잰 값([웹 상황판](web.md) 「재기」), 모르면 `null` |
| `machines[].cpu_pct` | CPU 사용률(%) — 리눅스는 0.2초 사이 `/proc/stat` 두 번, macOS는 `ps` 프로세스 %cpu 합 ÷ 코어 수 |
| `machines[].mem_total` | 메모리 전체(바이트) |
| `machines[].mem_free` | 메모리 남은 것(바이트) — 리눅스 `MemAvailable`, macOS는 전체 − 활성 상태 보기의 「사용된 메모리」 |
| `machines[].disk_total` | 홈이 있는 볼륨 전체(바이트, macOS는 데이터 볼륨) |
| `machines[].disk_free` | 그 볼륨의 쓸 수 있는 공간(바이트) |
| `machines[].measured_at` | 위 수치를 잰 때(RFC3339), 잰 적 없으면 `null` — 묵은 정도는 이것으로 본다(지난 값을 지금 값처럼 적지 않는다) |
| `machines[].sys_why` | 수치를 모르는 까닭(재서 일부 칸만 모르면 빈 값) |
| `machines[].work` | 그 기계에서 지금 도는 일 — 이번 `hc ls`의 이름 붙은 에이전트 터미널 + 병합기 기록이 그 기계에 맡긴 검증 + 남은 병합기 검증 수 + 「바쁨 — 하는 일 모름」(판정 한 곳 `statesys.go`, [웹 상황판](web.md) 「지금 하는 일」). 빈 목록 = 쉬는 중. `hc ls`를 못 읽었으면 `null` |
| `machines[].work[].name` | 터미널 이름(병합 검증은 그 묶음 레인, 대상 모름은 「병합 검증 n개(대상 모름)」) |
| `machines[].work[].kind` | `lane` 대기열 레인 · `audit` 감사(`audit-…`) · `merge` 병합 검증(병합기 기록의 기다리는 대상 — 기계 `merge[].waits[].machine`, 그 주소가 이번 `hc ls`에 있으면 그 터미널, 단계 `land`면 병합기 기계 — 단계는 「병합 검증 · <역할> (<프로젝트>)」. 기록에 대상이 없는데 그 기계 `merge_verifies`가 남으면 그 수만큼 대상 모름 한 줄) · `agent` 그 밖 상태를 보내는 에이전트(루프·지휘·손 레인) · `busy` 아는 일이 0인데 한 장의 판정이 검증 중·바쁨(이름 「<판정> — 하는 일 모름」, 단계 = 판정 까닭) 또는 10분 안에 잰 CPU가 `web_cpu_warn_pct`를 넘음(단계 「CPU n%」). 상태 없는 셸·env 터미널(프록시 등)은 안 넣는다 |
| `machines[].work[].stage` | 단계 — 레인은 `lanes[].stage`와 같은 글, 그 밖은 상태(작업 중·쉼·끝남·막힘) |
| `machines[].work[].since` | 그 줄의 지금 단계가 시작된 때 — `agent`·`audit`(단계 = hc 상태)는 그 상태가 마지막으로 바뀐 때(`hc get`의 `status_ms`), `lane`·`merge`는 터미널을 띄운 때(`created_ms` — 대기열·병합기가 띄운 때가 곧 일을 시작한 때). 모르면 `null`. 며칠씩 열어 둔 지휘·사람 세션이 「작업 중 8일째」로 보였다(만든 때를 일한 시간으로 썼다, 2026-11-30 ht-board-session-age) |
| `machines[].work[].opened` | 터미널을 만든 때(`hc get`의 `created_ms`), 모르면 `null`. `hc get`은 터미널마다 이 기계 코어에 한 번(`sources[]`의 `hc` 호출 수에 셈) |
| `machines[].work[].agent`·`.model`·`.effort` | 회사(에이전트 종류 `claude`·`codex`·`agy`·`grok`·`cursor`)·모델·추론 — 위 `hc get` 한 번의 `status.app` → `foreground.argv` → `argv` → `hc ls`의 agent 칸 차례(모델·추론은 `--model`/`-m`·`--effort`/`model_reasoning_effort=`), 빈 칸은 이 기계 `hc-lane` 실행 기록 `runs.tsv`. 원격 조회를 늘리지 않는다. 모르면 칸 없음, 지문 밖(`cmd/hc-fill/statemodel.go`, 2026-12-07 ht-cross-model-bus) |
| `queue` | 대기열 |
| `queue.counts` | 상태별 줄 수 — `wait`·`up`·`sent`, 끝 칸이 적힌 끝난 줄은 `end`(끝이 꺼져 죽음인 줄은 할 일이 남아 `up`) |
| `queue.oldest` | 가장 오래 기다린 줄, 없으면 `null` |
| `queue.oldest.lane` | 레인 이름 |
| `queue.oldest.age_s` | 기다린 초 |
| `queue.oldest.why` | 기다리는 까닭(선행·겹침·자리·거절) |
| `queue.waits` | 까닭 나이가 기록된 대기 줄마다 한 줄(바퀴의 `whysince.tsv` — [advise 「오래 선 것」](advise.md)), 기록이 없으면 칸 없음. 사람용은 대기열 줄 아래 「대기 <레인> — <종류>(<까닭>) 이 까닭으로 n째」 |
| `queue.waits[].lane` | 레인 이름 |
| `queue.waits[].age_s` | 넣은 뒤 초 |
| `queue.waits[].why` | 기다리는 까닭(`queue.oldest.why`와 같은 글) |
| `queue.waits[].why_kind` | 나이를 세는 까닭 종류: 거절·선행·먼저(먼저 띄우려다 겹침·단독에 막힘)·줄·가벼움·단독·겹침·묶임·자리 |
| `queue.waits[].why_s` | 그 종류가 이어진 초 — 앞 레인이 바뀌어도 종류가 같으면 이어 센다(사슬 전체 나이) |
| `lanes` | 떠 있는 레인마다 한 줄 |
| `lanes[].name` | 레인 이름 |
| `lanes[].project` | 프로젝트(대기열 줄) |
| `lanes[].machine` | 기계 |
| `lanes[].stage` | 단계(`hc-fill status`와 같은 글). 막힘 보고 뒤 답이 간 줄(막힘 뒤 지휘 note — `coord-notes.md` 시각 머리 줄, 또는 병합기 반송을 자동 다시 맞춤이 받은 `reland.tsv` 줄 — [advise](advise.md) `lane-escalated`가 「움직임」으로 보는 같은 읽기)은 터미널 working이면 「작업 중 · 막힘에 지휘 답함(HH:MM)」(종류 `work`), idle·done이면 「쉼 · 막힘에 지휘 답함(HH:MM) — 레인이 아직 안 움직임」(종류 `blocked`), `stage_age_s`는 답부터. 답이 없거나 못 읽음(모름)·답 뒤 새 막힘 보고·답 없이 working은 「막힘: <글>」 그대로(2026-12-01 ht-blocked-answered — 지휘가 답해 고치는 중인 막힘이 다음 보고까지 몇 시간 빨간 막힘이었다). 완료 보고 뒤 감사·착지를 기다리는 단계(종류 `audit` — 「지휘로 넘김」·「감사 통과 받음」·「완료 <sha>」 등, 터미널 있음)도 같은 읽기로 완료 뒤 답(지휘 note · 자동 다시 맞춤이 반송을 맡음 · 대기열 제출이 끝나지 못해 레인에 넘기고 깨움 — 감사 차수 깃발 `asub`이고 `asubok` 아님)을 보고, 답 뒤 터미널 working이거나 답 뒤 커밋이면 「작업 중 · 지휘 답 뒤 다시 고침(HH:MM)」·「작업 중 · 제출 충돌 풀이(HH:MM)」(종류 `work`, `stage_age_s`는 답부터) — 아니면 그 단계 그대로. 판정은 한 함수 `movedAfter`(`cmd/hc-fill/advise.go`, 기준 = 마지막 보고의 사건 초 — last.tsv 9칸, 그 칸 없는 옛 줄은 보고 분의 다음 분)이고 hc-fill 「완료 뒤 멈춤」도 같은 함수를 읽는다(2026-12-01 ht-lane-moved — 지휘 note 뒤 다시 고치는 두 레인이 흐름 칸에서 「작업 0」이었다) |
| `lanes[].kind` | 단계 종류 — 단계 글을 만드는 자리(`stStep`)가 함께 정한다(글의 낱말로 가르지 않는다): `wait` 대기(주차·반송 뒤 다시 띄움 대기 포함) · `work` 작업 · `audit` 감사(완료 보고 뒤 판정까지) · `merge` 병합(제출 뒤) · `blocked` 지휘 판단(막힘 「막힘(지휘 판단): …」, 꺼져 죽음 포함) · `human` 사람 할 일(「막힘(사람 할 일): …」 — 로그인·키체인·사용자 결정, [단계 글](../hc-fill/queue.md)) · `done` 끝남(줄의 끝 칸이 적힌 줄만 — 착지·반송 끝·되돌려줌·끝남) · `unknown` 모름(끊긴 기계, 끝 칸 없이 터미널만 없음 「터미널 없음(끝 모름)」, 끝 칸 전의 착지 보고 「착지 보고 <sha>(끝 확인 전)」) |
| `lanes[].stage_age_s` | 그 단계에 머문 초 — 끝난 줄은 끝난 지 초 |
| `lanes[].last_event` | 마지막 사건 한 줄 |
| `lanes[].done` | 더 할 일 없음 — 대기열 줄의 끝 칸이 적혔다(착지·반송 끝·되돌려줌·끝남, 꺼져 죽음은 아님). 이 칸이 끝을 아는 하나다(opsstate `Ended`) |
| `lanes[].open` | 터미널이 살아 있음(또는 살았는지 모름 — 끝 칸이 적힌 줄은 모름이면 아님) — 끝난 레인으로 치지 않는다 |
| `lanes[].wait` | 대기열이 스스로 세워 둔 정상 기다림 `{"kind","on"}`, 아니면 null — `kind` `merge`(병합 줄: 병합기가 살아 있고 그 제출이 줄에 있거나 도는 묶음의 구성원) · `pred`(선행 착지: 선행이 아직 안 들어가 대기열이 감사 통과를 보류했고 그 선행 줄이 대기열에 있음, `on`은 그 줄의 지금 선행 목록) · `fix`(가져간 fix 판정을 고치는 중: 대기열 「수거 뒤」 확인이 맡은 차수, `on`은 감사 차수 ID). 「같은 단계 오래」(lane-long)와 hc-fill 「완료 뒤 멈춤」(`done_stall`)은 이 칸 하나만 본다(정하는 곳은 `cmd/hc-fill/stall.go` `laneWait` 한 곳 — 2026-11-30 ht-stall-one-wait) — 기다리는 대상이 멈추면 그 대상의 항목이 본다. 2026-11-29 ht-held-wait-stage가 옛 `lanes[].queued`(병합 줄만의 참·거짓)를 이 칸으로 옮겼다 |
| `lanes[].agent`·`.model`·`.effort`·`.audit_agent`·`.audit_model`·`.audit_effort` | 작업 모델(살아 있는 레인 터미널 — `machines[].work[]`와 같은 값, 정리된 뒤는 `runs.tsv` 작업 실행)과 감사 모델(그 레인을 감사하는 `audit-<ID>` 실행 — 지금 도는 감사가 먼저, 아니면 `runs.tsv`의 마지막 차수, 감사 줄 15칸·`audit.tsv`로 레인에 잇는다). `landed_today[]`도 `runs.tsv`에 있으면 `agent`·`model`·`effort`. 모르면 칸 없음, 지문 밖 |
| `lanes[].pr` | PR 거울이 연 PR `PR #n <주소>`([PR 거울](../hc-fill/pr.md)) — PR이 없으면 칸이 없다 |
| `lanes[].bg_cmd` | 터미널이 턴 끝인데 안에서 일이 돎(run 바퀴의 쉼 한 문 `rest.tsv` — [정말 쉬는가 「턴 끝과 쉼」](../hc-sweep/busy-idle.md)) — 그 까닭(「배경 작업 n개 도는 중」·「배경 하위 에이전트 n개 안 끝남」), 아니면 칸이 없다. 끝난 줄이면 [손댈 것](advise.md) `lane-bg-left` |
| `lanes[].sub_summary` | 그룹 안쪽 하위 작업 요약(ht-group-lead-hardening): 터미널이 살아 있는 레인만 — `bg_cmd`가 하위 에이전트·배경 작업 까닭이면 그 글, 마지막 사건이 「중간」이면 「중간: <글>」(`last.tsv`의 한 줄 글), 둘은 「 · 」로. 없으면 칸 없음. 보이기만(지문·손댈 것 밖) |
| `lanes[].peers` | 그 레인 터미널을 주인으로 둔 살아 있는 동료 터미널(이번 `hc ls`의 라벨 `hc-peer=1`·`hc-peer-owner` — 기계까지 맞춘다: 접두 없는 주인 칸은 같은 기계 동료라 동료 주소의 기계 접두를 붙이고, `--on`으로 띄운 동료의 `<띄운 기계>/<tN>`은 그대로, `?/<tN>`은 어느 레인과도 안 맞음, 추가 hc 호출 없음). 없으면 칸 없음, 지문 밖 |
| `lanes[].peers[].addr` | 동료 주소(다른 기계면 `기계/tN`) |
| `lanes[].peers[].name` | 동료 터미널 이름 |
| `lanes[].peers[].agent` | 동료 종류(라벨 `hc-peer-agent`, 없으면 hc의 agent 칸) |
| `lanes[].peers[].status` | 동료 hc 상태(working·idle·done 등) |
| `merge` | 병합 줄(프로젝트마다) |
| `merge[].project` | 프로젝트 |
| `merge[].length` | 줄 길이 |
| `merge[].merger` | 병합기 `alive` · `gone` · `unknown` |
| `merge[].last_round_age_s` | 「마지막 진행」 나이(초 — 이름은 옛 것 그대로) — 병합기 기록의 마지막 진행 시각(`progress_at`)부터. 바퀴가 도는 시각(몇 초마다)도 일지 줄 시각도 아니다. 기록 모름이면 null |
| `merge[].recent_verify_s` | 마지막 착지의 착지 시간(초, 검증 포함) |
| `merge[].skip_ratio` | 최근 착지의 미리 검증한 판 그대로 착지 비율(0~1) |
| `merge[].lands` | 최근 착지 수(20번까지) |
| `merge[].skipped` | 그중 미리 검증한 판 그대로 착지 수 |
| `merge[].delegated` | 최근 검증 맡김 수(20번까지) |
| `merge[].oldest_age_s` | 줄에 선 가장 오래된 제출의 나이(초, 큐 참조 이름의 초 — `hc-fill status`의 「가장 오래」와 같은 출처) |
| `merge[].oldest_lane` | 그 제출의 레인 |
| `merge[].landing` | 병합기 기록의 단계가 착지(`land` 병합기 기계 · `land-on` 워커)면 맨 앞 레인(기록 `members` 첫째). 아니면·기록 모름이면 빈 값 |
| `merge[].landing_age_s` | 그 착지 단계의 나이(초, 기록 `phase_since`부터) |
| `merge[].phase` | 병합기 기록의 단계(`idle`·`round`·`spec-wait`·`land`·`land-on`·`prev-land` — [병합기 상태 한 장](../hc-lane/merger-state.md)). 기록 모름이면 빈 값(까닭은 `why` — 옛 판 병합기면 「모름(옛 판 병합기 — 다시 띄우면 기록)」) |
| `merge[].phase_why` | 그 단계의 까닭 한 줄(병합기가 쓴 글) |
| `merge[].phase_age_s` | 그 단계의 나이(초) |
| `merge[].rec_age_s` | 기록 나이(초, 병합기가 마지막으로 쓴 때 — 착지 중에도 30초마다 쓴다) |
| `merge[].waits` | 병합기가 기다리는 대상들 — `machine`·`addr`(터미널 주소, 병합기가 못 찾았으면 빈 값)·`role`(추측·몫 i/K·마무리·착지 실행 등 병합기가 쓴 글)·`age_s`(띄운 뒤 나이)·`live`(이번 `hc ls`에서 그 주소가 살아 있으면 `live`, 없으면 `gone`, `hc ls`를 못 읽으면 `?`) |
| `merge[].inner` | 착지 안쪽 단계 한 줄(착지 스크립트가 `HERDR_LAND_PHASE` 파일에 쓴 것 — 예 공개 선점 기다림), 안 쓰면 빈 값 |
| `merge[].inner_age_s` | 그 줄을 병합기가 처음 본 뒤 나이(초) |
| `merge[].land_on` | 단계가 워커 착지(`land-on`)면 그 워커, 아니면 빈 값 |
| `merge[].why` | 모르는 칸의 까닭 |
| `merge[].fails` | 레인 → 지금 줄에 선 그 제출이 든 묶음이 실패한 바퀴 수(병합기 기록 `fails`, 1 이상만). 기록 모름이면 null. 3 이상이면 advise 「거둘 수 있음」(`withdraw`) |
| `merge[].spec_miss` | 병합기 일지 요약의 맨 끝 착지부터 이어진 「추측 실패 → 직접 통과」 — `run`(이어진 착지 수)·`lanes`·`tests`(최근 5번의 레인·첫 실패 시험, 이른 차례). 기록·요약 모름·옛 판 병합기면 null. `run`이 `advise_spec_miss` 이상이면 advise 「미리 검증만 계속 짐」(`merge-spec-miss`, [병합기 상태 한 장](../hc-lane/merger-state.md)) |
| `deploy` | 배포(기계마다) |
| `deploy[].machine` | 기계 |
| `deploy[].version` | 깔린 판 |
| `deploy[].behind` | origin/main에서 밀린 커밋 수 |
| `deploy[].why` | 모름의 까닭 |
| `watch` | 감시(지휘마다) |
| `watch[].owner` | 지휘 주소 |
| `watch[].alive` | watch가 도는가 |
| `knobs` | 켜져 있는 손잡이 |
| `knobs[].name` | 이름 |
| `knobs[].value` | 값 |
| `knobs[].by` | 누가 |
| `knobs[].why` | 왜 |
| `knobs[].until` | 언제까지 |
| `journal` | 최근 조치(일지 꼬리) |
| `events` | 최근 사건 요약 |
| `landed_today` | 오늘(이 기계 날짜) main에 들어간 레인, 레인마다 마지막 하나를 이른 차례로. 없으면 `[]`. 지문에 안 든다(착지는 사건·대기열 수에 남는다) |
| `landed_today[].lane` | 레인 |
| `landed_today[].project` | 프로젝트(대기열 줄로 — 모르면 빈 값) |
| `landed_today[].at` | 착지한 때(RFC3339 — 착지 장부의 착지 사건 시각) |
| `notable` | 눈에 띄는 것 — 지금 손댈 것(`hc-fill advise`)의 요약 한 줄씩 |
| `attention` | 봐야 할 것 한 목록([자동 처리](auto-handle.md)) — 지금 손댈 것(`hc-fill advise`가 낸 그 항목 그대로) + 기계 항목(SSD 낮음·메모리 낮음·대기열 밖 기계 닿지 않음·수치 모름). 위험 → 주의 → 모름 차례. 지문에 안 든다(손댈 것은 `notable`로 이미 든다) |
| `attention[].key` | 열쇠 — 손댈 것은 그 열쇠 그대로, 기계 항목은 `ssd:`·`mem:`·`down:`·`sys:<기계>` |
| `attention[].kind` | 종류 — 손댈 것 종류(`lane-escalated` 등) 또는 `ssd`·`mem`·`down`·`sys` |
| `attention[].level` | 등급 `crit` 위험 · `warn` 주의 · `unknown` 모름 |
| `attention[].up` | 오래 선 것의 올린 단계([advise 「오래 선 것」](advise.md)) — 위험 등급이고 목록 맨 위, 아니면 칸 없음 |
| `attention[].target` | 대상 이름(기계·레인·프로젝트, 없으면 빈 값) |
| `attention[].target_kind` | `machine` · `lane` · `project` · 빈 값 |
| `attention[].text` | 한 줄 글(손댈 것은 `notable` 줄과 같은 글) |
| `attention[].at` | 근거 시각 — 기계 항목은 수치를 잰 때, 손댈 것은 이 상태 한 장의 때 |
| `attention[].handling` | 처리 상태 — 기록에서만 채운다(없으면 `none`) |
| `attention[].handling.state` | `auto` 누가 하는 중 · `done` 무엇을 했나 · `human` 사람이 정한다 · `none` 기록 없음 |
| `attention[].handling.by` | 누가(`hc-sweep`·`hc-fill 대기열`·`운영 에이전트 <실행 ID>`·일지의 부른 주소) |
| `attention[].handling.what` | 무엇을·까닭 한 줄 |
| `attention[].handling.at` | 언제(RFC3339), 모르면 `null` |
| `recent_acts` | 운영 일지 마지막 8줄(늦은 것 먼저 — 웹 상황판 「최근 자동 조치」), 일지를 못 읽으면 `[]`. 지문에 안 든다 |
| `recent_acts[].at` | 시각(RFC3339) |
| `recent_acts[].by` | 누가(부른 터미널 주소 또는 「사람」·「hc-fill 스스로」) |
| `recent_acts[].action` | 동작(knob set·nudge …) |
| `recent_acts[].target` | 대상 |
| `recent_acts[].why` | 왜(`--why`) |
| `recent_acts[].result` | 결과 |
| `recent_acts[].undo` | 되돌리는 명령 |
| `deploy_hold` | 배포 밀림을 아직 따지지 않을 까닭(배포 도는 중·착지 뒤 명령 차례 남음·마지막 착지 뒤 `deploy_grace`분 안 — 손댈 것과 같은 값), 밀린 기계가 없거나 보류가 아니면 빈 글. 웹 「도구 판」은 이 값이 있으면 밀림을 노랑 대신 「보류」로 보인다. 지문에 안 든다 |
| `hidden` | 기본 출력이 숨긴 개수, `--all`이면 `null` |
| `hidden.lanes` | 숨긴 끝난 레인(더 할 일 없음, 끝난 지 `state_done`분 넘음) 수 |
| `hidden.watch` | 숨긴 안 도는 지휘 감시 흔적 수 |
| `hidden.deploy` | 숨긴 배포 대상 아닌 기계 수 |
| `nas` | NAS 사용량 — NAS 정리(hc-sweep C)가 하루 한 번 쓴 한 장 `<XDG_STATE_HOME, 없으면 ~/.local/state>/hc-sweep/nas-usage`. 이 기계가 보관 기계(손잡이 `nas_retention_host`)일 때만 읽고, 아니면 모든 칸 `null`과 `why`(원격으로 안 읽는다) |
| `nas.at` | 쓴 때(RFC3339) |
| `nas.secs` | 그 정리에 든 초 |
| `nas.total` | 공유 폴더 사용량(바이트, 휴지통 뺌 — 그 실행이 지운 것을 뺀 뒤) |
| `nas.qa` | 그 가운데 `qa/` |
| `nas.archive` | `archive/` |
| `nas.media` | `media/` |
| `nas.tools` | `tools/` |
| `nas.other` | 그 밖(등록부·예고·맨 위 파일 등) |
| `nas.quota` | 할당량(바이트, 손잡이 `nas_quota_gb` — GiB) |
| `nas.units` | 등록된 묶음 수(등록부를 못 읽었거나 틀린 줄이 있으면 `null`) |
| `nas.up` | 그날 올림 — 등록부의 옮긴날이 그날인 묶음 수(어느 기계가 올렸든) |
| `nas.up_bytes` | 그 크기 |
| `nas.deleted` | 그 실행이 지운 파일 수(기한·할당량 지킴) |
| `nas.deleted_bytes` | 그 크기 |
| `nas.pending` | 그날 지울 예고에 든 파일 수 |
| `nas.pending_bytes` | 그 크기 |
| `nas.why` | 모르는 까닭 |
