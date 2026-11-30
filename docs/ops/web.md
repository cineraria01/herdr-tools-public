# 웹 상황판 (hc-fill web)

- 지휘 맥에서 모든 기계의 지금 상태를 브라우저 한 화면으로 본다 — 기계마다 지금 하는 일·가동 시간·CPU·메모리·SSD, 레인·병합기·도구 판·NAS(2026-11-30 ht-web-board).
- 사용자 결정: 「허더 툴스를 설치해두면 지휘컴에서는 전체 서버들 상태를 웹페이지에서 볼수 있으면 좋겠는데」 → 방식 「Go 내장 웹 화면 (추천)」, 보는 곳 「Tailscale 안 기기도 (휴대폰 포함)」, 첫 판 범위 「디스크·NAS 넣기 (추천)」.
  「현재 무슨일들을 하고 있는지, 그리고 얼마동안 구동중인지, 그리고 서버의 용량, cpu 사용량, 메모리 남은것, ssd 용량 등을 데시보드에서 볼수 있으면 좋겠고」.
  모으는 길 「있는 hc 통로로 가서 읽기 (추천)」(새 상주 에이전트·새 프로토콜 없음), 화면 「이 시안대로 만들기 (추천)」.
- 왜: 전체를 보려면 `hc-fill state`를 터미널에서 읽거나 기계마다 원격 호출을 손으로 맞춰야 했다. 휴대폰에서는 볼 길이 없었다.

## 무엇을 보이나

- 화면은 [상태 한 장](state.md)(`hc-fill state --json`)을 그대로 그린다 — 같은 사실, 새 판정 없음. `GET /api/state`는 이 실행 파일의 `state --json` 출력 그대로다(요청마다 새로 띄워 손잡이·설정을 그때 읽는다, 보는 사람이 여럿이어도 3초 안에는 한 번만).
- 화면은 2판(2026-11-30 ht-board-fix — 사용자 「디자인도 좀더 사용성에 맞게 보드 변경」 → 시안 승인 「이 2판대로 바꾸기 (추천)」. 1판은 카드가 커서 13대를 보려면 스크롤이 길고, 쉬는 기계가 일하는 기계와 같은 자리를 차지하고, 끝난 레인이 표를 채웠다):
  - **한 줄 판정**: 「모두 정상」/「봐야 할 것 n건」(가장 나쁜 등급 색) + 닿은 기계 · 일하는 기계(`work`가 있는 기계) · 진행 레인(아래 흐름과 같은 수) · 오늘 착지(`landed_today` — `sources[]`의 `landed` 줄에 까닭이 있으면 「모름 (n개 이상 — 까닭)」, 작은 수만 보이지 않게. 장부는 [상태 한 장](state.md) 「오늘 착지」).
  - **봐야 할 것**: 상태 한 장 `attention[]` 그대로, 한 줄에 하나(위험 → 주의 → 모름 — 차례도 서버) — 지금 손댈 것(`hc-fill advise` 항목 그대로)과 기계 항목(SSD·메모리 문턱·대기열 밖 기계 닿지 않음·못 잰 수치). 화면에서 따로 재지 않는다([자동 처리](auto-handle.md), 2026-11-30 ht-auto-handle — 전에는 화면 JS가 문턱·막힌 레인을 따로 재 advise와 다른 목록이었다).
    줄마다 둘째 줄에 처리 상태 꼬리(`handling` — 「자동 처리 중 · …」·「처리됨 n분 전 · …」·「사람이 정해야 함」, 기록 없으면 없음). 기계 줄의 등·SSD·메모리 막대 색도 그 기계 몫의 `attention[]` 등급이다. CPU는 올리지 않는다(일하는 기계는 원래 높다 — 막대 색만, 손잡이 `web_cpu_warn_pct`). 누르면 그 기계 줄을 펴고 그리로(레인이면 흐름의 그 줄).
  - **기계 표**: 한 줄에 한 대 — 등(일함·쉼·주의·위험·모름)·이름·자리(또는 「레인 없음」)·짧은 칩 / 지금 하는 일 첫째(+n) / 걸린 시간 / CPU·메모리 남음·SSD 남음(눈금 막대 + 숫자) / 가동. 줄을 누르면 펼침(하는 일 전부·자원 전체 숫자·사양·자리·잰 때·칩 까닭).
    거르기(전체·일하는·쉬는·봐야 할 — 수 함께)와 정렬(봐야 할 순 기본·이름·SSD 적은 순·메모리 적은 순)은 그 브라우저에 기억한다(localStorage — 못 쓰면 기억만 안 함). 5초 갱신에 펼친 줄·거르기·정렬·단계·스크롤은 그대로.
  - **레인 흐름**: 단계 다섯(대기 → 작업 → 감사 → 병합 → 오늘 착지)의 수와 진행 중 레인(막힌 레인 맨 위·붉게). 단계는 상태 한 장 `lanes[].kind`로 가른다(단계 글의 낱말로 가르지 않는다 — 막힘·모름은 작업 칸). 대기 수에는 아직 안 뜬 대기열 줄(`queue.counts.wait`)도 든다.
    진행 중 = 끝나지 않았고(`kind` ≠ `done`) 터미널이 살아 있거나(`open`) 대기열이 세운 기다림(`wait`)이 있는 것, 또는 막힘. 나머지(끝난 줄, 터미널 없이 「제출됨(줄에서 빠짐)」·「완료」에 멈춘 줄)는 접혀 있고 「끝난 레인 n줄 보기」로만 편다(1판은 휴대폰에서 쪽 높이 6897px·71줄).
  - **병합기·도구 판·NAS**: 옆 칸 한 상자 세 절.
  - **최근 자동 조치**: 옆 칸 둘째 상자 — 운영 일지 마지막 8줄(`recent_acts[]`: 시각·누가·무엇·대상), 누르면 왜·결과·되돌리는 명령(펼친 줄은 갱신 때 그대로). 읽기만 — 조치 단추는 없다.
  - 단위: 메모리·NAS는 2진(1024³ — 16GiB 기계가 「16GB」, NAS는 DSM 화면과 같게), SSD는 10진(macOS 표시와 같음). 1판은 모두 10진이라 16GB 기계가 「17GB」, NAS 「827GB / 2.20TB」(DSM 770GB / 2TB)였다.
- 폰(760px 아래)에서는 기계 한 대가 세 줄(이름·걸린 시간 / 하는 일 / 작은 막대 셋), 가로 넘침 없음.
  실측(2026-11-30 지휘 맥 실제 `/api/state` 15대, headless Chrome): 1440×900에서 기계 표 744px(쪽 1110px), 390 폭에서 가로 넘침 0(scrollWidth 390).
- 카드는 모든 hc 기계다(2026-11-30 ht-web-board-all — 첫 판은 설정 `machine` 줄 기계 9대만 나와 루프 기계·리눅스 서버·Windows가 빠졌다): 설정 `machine` 줄 차례, 그 뒤에 이 기계 + `hc machine ls`에 등록된 기계 가운데 설정에 없는 것([상태 한 장](state.md) `machines[].no_queue`). 그 기계의 자리 칸은 「레인 없음」, 끊겼으면 까닭.
- 역할 칩은 짧은 낱말만이다 — 격리·조정 낱말(`machines[].steer_tags`: 자리 n·멈춤·가벼운 일만·지목만)·병합 검증(병합기 검증이 그 기계에서 도는 중).
  멈춘 기계가 병합기 추측 검증 기계(설정 `merger_verifiers`에 든 기계 — 손잡이 까닭 글은 훑지 않는다)면 「멈춤」 대신 「병합 검증 전용」(2026-11-30 사용자 「병합 검증 전용 유지, 표시만 고침」 — 「멈춤」을 고장으로 봤다), 그때 「병합 검증」 칩은 겹쳐 내지 않는다. 손잡이 까닭 원문은 칩의 `title`(마우스 올림)과 카드를 눌렀을 때 머리 아래 한 줄로만. 칩 글이 카드 폭을 넘으면 줄임표.
- 모름은 「모름」(회색)이다 — 0이나 빈칸으로 적지 않는다. 닿지 않는 기계는 카드에 까닭(`machines[].why`). 못 잰 수치는 `sys_why`.
- 5초마다 다시 받는다. 받기 실패면 머리에 「연결 끊김 · 마지막 갱신 <시각>」(빨강).
- 화면 한 파일(`cmd/hc-fill/web/index.html`, 바이너리에 들어감) — 글꼴·스크립트 모두 안에, 바깥 URL 없음(시험). 밝은·어두운 테마(기기 설정 따름), 휴대폰 폭에서 한 줄로.

## 재기 (새 원격 호출 없음)

- 대기열 바퀴의 `sysTick` 단계가 기계마다 한 번 동시에, 마지막으로 잰 지 2분 넘은 기계만 `hc exec` 조각(부하 한 줄 + `sys <가동 초> <CPU %> <메모리 전체> <메모리 남음> <볼륨 전체> <볼륨 남음>`)을 부른다.
  첫 판은 이 줄을 부하 조각([부하](../hc-fill/load-steer.md) — 실제 변경 조회·부하·격리 점검이 바퀴 안에서 차례로 부른다)에 붙였는데, macOS CPU 표본이 1초가 되자 그 세 단계마다 1초씩 늘어 바퀴 상한 시험(`TestHcFill/k` 55)이 깨졌다 — 그래서 뗐다(ht-board-fix). 잰 수치는 그 기계 기록(`load.tsv`)의 수치 칸에만 얹는다 — 배치 판정이 쓰는 이 바퀴 부하 값과 검증 수(`verifies`·`merge_verifies`)는 건드리지 않는다(감사 atpacy3 중간 1: 처음 고침은 부하 조각이 안 읽은 바퀴에 검증 수를 모름으로 덮었다).
  - 리눅스: `/proc/uptime`, CPU는 `/proc/stat`을 0.2초 사이 두 번, 메모리 남음은 `MemAvailable`.
  - macOS: 가동은 `kern.boottime`, CPU는 `iostat -n 0 -c 2 -w 1`의 둘째 표본(1초 동안)의 100 − `id`(첫 줄은 부팅 뒤 평균이라 버리고, 칸은 머리 줄 「id」 자리로).
    1판의 `ps -A -o %cpu` 합 ÷ 코어 수(프로세스마다 감쇠 평균)는 빌드·시험 중 짧게 사는 프로세스(go test·컴파일)를 못 잡아, 2026-11-30 워커 한 대가 부하 11.4/12일 때 `top` 둘째 표본 93.6%를 15%로 읽었다(ht-board-fix). `top -l 2`도 맞지만 iostat이 더 싸다(1.01초 대 1.24초). 메모리 남음은 전체 − 활성 상태 보기의 「사용된 메모리」(앱 메모리 = 익명 − 제거 가능 + 고정 + 압축, `vm_stat`·`hw.memsize`).
  - 볼륨: `df -kP $HOME`(macOS는 데이터 볼륨) — 전체와 쓸 수 있는 공간. 화면의 「쓴 것」은 전체 − 쓸 수 있는 것(APFS는 같은 컨테이너의 다른 볼륨도 든다).
  - 늘어난 시간: macOS는 CPU 표본 1초(조각 약 1.05초), 리눅스는 `/proc/stat` 사이 0.2초(시험 `TestSysSnipReal`이 2초 넘으면 실패). 기계마다 동시에 부르니 바퀴는 2분에 한 번 가장 느린 기계 몫(약 1초)만 늘고, 나머지 바퀴는 그대로다.
- 설정 `machine` 줄이 없는 연결된 hc 기계(루프 기계·리눅스 서버·Windows — 대기열 바퀴가 다른 일로 부르지 않는다)도 `sysTick`이 같은 `hc exec` 조각으로 2분마다(마지막 시도부터 — 실패해도 바퀴마다 부르지 않는다) 잰다. 새 통로는 없다.
  - 리눅스·macOS: 위 sh 조각 그대로(원격 머리 `X`는 인자가 없으면 shift하지 않는다 — dash는 인자 없는 shift에 셸을 끝낸다, 감사 atpa73i).
  - sh가 없는 기계(Windows): 이름으로 가리지 않고 hc exec 결과로 가린다 — hc가 「sh를 못 띄움(프로그램 없음)」이라 답하면(`hcjson.NoSh`, herdr-sync가 쓰는 판정과 같은 함수) PowerShell 한 조각으로 같은 여섯 값:
    `Win32_OperatingSystem`의 LastBootUpTime(가동)·TotalVisibleMemorySize·FreePhysicalMemory(메모리), `Win32_Processor` LoadPercentage 평균(CPU), 홈 드라이브 `Win32_LogicalDisk`의 Size·FreeSpace(볼륨).
    조각은 따옴표가 바뀌지 않게 `-EncodedCommand`(UTF-16LE base64)로 넘기고, 숫자는 InvariantCulture. 부하(load)는 Windows에 없어 모름.
  - 못 재면 수치는 모름이고 까닭(`machines[].sys_why` — 「재기 실패(hc exec 종료 n)」·「sh 없음 — PowerShell로도 못 잼(종료 n)」 등)을 카드에 보인다.
- 같은 sh 조각 끝에 그 기계 hc-sweep의 SSD 처리 한 줄(`<상태>/hc-sweep/disk-act` — 있으면 `sweepact <초> <auto|done|human> <글>`)을 싣는다 — `attention[]` SSD 항목의 처리 상태([자동 처리](auto-handle.md)). 새 호출 없음.
- 기록은 `load.tsv` 끝 여덟 칸(잰 때·hc-sweep 처리 한 줄 포함). 이번에 못 재면 지난 값과 그 잰 때가 그대로 남는다 — 화면은 잰 때를 같이 보여 묵은 값을 지금 값처럼 보이지 않는다.
  대기열 밖 기계 줄은 자리·바쁨·검증·빈 자리 칸이 모름(「-」·0)이고, 까닭 칸은 마지막 재기 시도의 못 잰 까닭, 치우침 보낸 때 칸은 마지막 재기 시도 때다(`loadNoQueueRows`).
  끊긴 기계 줄은 마지막 잰 때·시도 때부터 하루 동안 남고 그 뒤 빠진다(hc 등록에서 지운 기계가 영원히 남지 않게).

## 지금 하는 일

- 지금 움직이는 것만(2026-11-30 ht-board-fix — 1판은 지휘 맥에 이틀 전 끝난 `sec-daily-…`가 「끝남」으로 나오고 working이던 이름 없는 지휘 세션은 빠졌다). 이번 `hc ls`(상태 한 장이 이미 부름)의 살아 있는 터미널 가운데:
  - 끝나지 않은 대기열 레인(`kind` ≠ `done`이고 착지·정리됨이 아님 — 단계는 레인 표와 같은 글, 터미널 상태와 무관).
  - 병합 검증(병합기 기록이 기다리는 대상 주소 `merge[].waits[].addr` — 단계는 그 역할과 프로젝트, 터미널 이름 꼴로 추측하지 않는다).
  - 그 밖은 상태가 working·blocked인 에이전트(감사 `audit-…`·루프·지휘·손 레인). 끝남·쉼은 뺀다. 이름 없는 에이전트는 「<저장소 이름> (<주소>)」 — 이 기계 hc-lane 지휘 기록(`coord.<주소>`의 지금 pid 줄에 맞는 `coordrepo.<주소>`)이 있으면 그 저장소들(「,」), 없으면 작업 폴더 이름(hc ls의 cwd는 띄운 글자 그대로라 지운 레인 작업 트리 이름으로 지휘를 불렀다, ht-smalls-1130).
  - 상태 없는 셸·env 터미널(HUD·프록시 등)은 안 넣는다.
- 시간은 터미널마다 `hc get` 한 번(이 기계 코어, 한 번에 수 ms — `sources[]`의 `hc` 호출 수에 셈). 대기열 레인·병합 검증은 띄운 뒤 시간(`since`).
  그 밖 에이전트(지휘·사람 세션 등)는 「<지금 상태가 이어진 시간>째 · 연 지 <터미널을 만든 지>」(`since` = 마지막 상태 바뀜 `status_ms`, `opened` = `created_ms`, 상태 시간을 모르면 「모름」) — 며칠 열어 둔 지휘 세션이 「작업 중 8일」로 보여 멈춘 줄 알았다(2026-11-30 ht-board-session-age).
  웹 기계 줄의 시간 칸(넓은 화면 70px)에는 지금 상태 시간(「19초째」)만 두고, 「· 연 지」는 그 칸 `title`(마우스 올림)과 줄을 펼친 하는 일 목록에 보인다 — 붙여 두니 옆 CPU 막대를 덮었다. 기계 줄 고정 폭 칸 글(시간·가동·막대 옆 숫자)은 넘치면 `…`로 잘리고 원문은 `title`로 본다(2026-12-01 ht-board-age-overlap).
  사람용 `hc-fill state`도 기계 줄 아래 「일 <이름> · <단계> · <같은 시간>」으로 같은 값을 보인다(`opsstate.WorkAge`).

## NAS

- NAS 정리 C(`hc-sweep`, 보관 기계에서 하루 한 번 — [NAS](../hc-sweep/nas-lifecycle.md))가 이미 읽는 `rclone lsjson -R` 목록으로 `<XDG_STATE_HOME, 없으면 ~/.local/state>/hc-sweep/nas-usage`를 쓴다:
  시각·걸린 초·전체·`qa`/`archive`/`media`/`tools`/그 밖 크기·할당량·등록된 묶음 수·그날 올림(등록부 옮긴날이 그날인 묶음)·지움·예고.
- 상태 한 장은 보관 기계(손잡이 `nas_retention_host`)가 이 기계일 때만 읽는다. 아니면 `nas`가 모두 `null`과 까닭 — 원격으로 읽지 않는다.

## 여는 법

- 지휘 맥 브라우저 `http://127.0.0.1:8780/`, Tailscale 안 기기(휴대폰 포함)는 `http://<지휘 맥 Tailscale IP>:8780/`.
- 손으로 띄우기·다른 포트로 잠깐: `hc-fill web --port 18780`(설정 파일이 있는 기계에서).

## 늘 돌리기

- 대기열 바퀴(`hc-fill run` — `hc-fill watch`가 1분마다)가 끝에서 이 기계에 `hc-fill-web` 터미널이 없으면 곁의 지킴이로 띄운다:
  `hc-launchd-guard --log <DATA>/web.log hc-fill-web -- hc-fill web`([지킴이](../hc-launchd-guard/guard.md) — 살아 있으면 아무것도 안 함). 새 launchd plist는 없다.
- 새 판이 깔리면 [selfexec](../go/selfexec.md)로 스스로 넘어간다(1분마다 확인 — 상주 표 `hc-fill web`).
- 듣는 곳: `127.0.0.1`과 이 기계 Tailscale IPv4(`tailscale ip -4`). Tailscale을 모르면 127.0.0.1에서만 듣는다(기록 한 줄).

## 막는 법

- 읽기만 한다 — `GET` 말고는 405. 바꾸는 명령은 없다.
- 127.0.0.1은 통과. 그 밖은 `tailscale whois`로 기계 이름(ComputedName)을 보고 손잡이 `web_deny`(쉼표 목록)에 있으면 403. whois를 못 하면 403(모름은 막음). 막을 개인 기계 이름은 개인 `knobs.tsv`에 지휘가 넣는다.
- 비밀(토큰·계정)은 상태 한 장에 없다 — 화면도 없다.

## 손잡이

| 이름 | 기본 | 뜻 |
|---|---|---|
| `web_port` | 8780 | 듣는 포트. 0이면 바퀴가 안 띄운다(떠 있는 것은 그대로 — 끄려면 아래) |
| `web_deny` | `-` | 막을 Tailscale 기계 이름(쉼표) |
| `web_ssd_crit_pct` · `web_ssd_crit_gb` | 10 · 25 | SSD 남은 공간이 이 % 아래거나 이 GB 아래면 빨강(위험) — 화면·`attention[]`·그 기계 hc-sweep(정리 뒤에도 위험이면 `hc-disk-low`)이 같은 값 |
| `web_ssd_warn_pct` | 15 | SSD 남은 공간이 이 % 아래면 노랑(주의) — 주의·위험이면 그 기계 hc-sweep이 있는 정리를 차례로 |
| `web_mem_warn_pct` | 8 | 메모리 남은 것이 이 % 아래면 노랑 — 대기열이 그 기계에 새 레인·감사를 안 띄움(0이면 끔) |
| `web_cpu_warn_pct` | 85 | CPU 막대가 이 %를 넘으면 노랑(봐야 할 것에는 안 올림) |
| `host_only` | `-` | 바탕 운영체제만 있는 기계(쉼표) — 상태 한 장 `machines[]`·요약 수·봐야 할 것에 없고 수치 조각(PowerShell 포함)도 안 부른다. 2026-11-30 사용자 「… 실제 운영체제만 있는곳이라 그냥 안보여도 되고 실제 사용하는곳은 wsl」. 개인 기계 이름은 개인 `knobs.tsv`에 |

- 문턱 기본은 승인된 시안 값이다. 화면 아래 「주의 기준」 줄은 손잡이 값으로 그린다(30초 안에 바뀐 값을 먹는다).

## 되돌리기

- 끄기: `hc-fill knob set web_port 0 --why …` 뒤 `hc kill hc-fill-web`. 다시 켜기는 `hc-fill knob unset web_port`(다음 바퀴에 뜬다).
- 수치 칸·`work`·`nas`는 상태 한 장에 더한 칸이라 다른 읽는 쪽은 그대로다(지문에도 안 든다 — 잰 값은 시간만으로 바뀐다).

## 시험

- `cmd/hc-fill/web_test.go`: 재기 조각(이 기계 실제 sh·가짜 리눅스 `/proc`), `load.tsv` 칸 왕복, 접근(127.0.0.1 통과·`web_deny`·whois 실패 403·GET 말고 405), 화면 바깥 자원 없음·테마·문턱 박기, `/api/state` = `state --json`, 하는 일 고르기, 상태 한 장 싣기.
  2판(ht-board-fix): macOS CPU iostat 꼴(`TestSysSnipMacCPU`), 며칠 전 끝난 레인이 숨음(`TestStateOldDoneHidden`), 단계 종류(`TestStKind`), 오늘 착지(`TestLandedOn`), 화면 꼴(`TestWebPageV2`), 단위(`TestSysNoteUnits`), `host_only`(`TestHostOnly`).
  착지 장부(ht-landed-count): `cmd/hc-fill/state_landed_test.go`(착지 → 정리됨 뒤에도 남음·이 기계 병합기 일지 없이 셈·장부 없음과 병합기 사건 못 읽음은 `landed` 모름·`landed` 모름은 다른 항목을 안 붙잡음·화면 「모름」·dry-run 안 씀), `internal/opsstate/landed_test.go`(사건에서 착지 뽑기·장부 왕복과 이틀 정리·반송 뒤 다시 착지는 한 번 마지막 시각·자정).
  자동 처리(ht-auto-handle): `cmd/hc-fill/attn_test.go`(`attention[]` = advise + 기계 항목·hc-sweep 한 줄·화면이 따로 안 잼) — 나머지는 [자동 처리](auto-handle.md) 「시험」.
  대기열 밖 기계(`TestSysMeasureNoQueue` — sh 조각·sh 없음이면 PowerShell(CRLF 출력 여섯 값)·PowerShell 실패는 모름 + 까닭·그 밖 실패는 PowerShell 안 부름·인코딩 왕복, `TestStateNoQueueMachines` — 설정에 없는 hc 기계 카드·수치·끊김·Windows 까닭·지문과 advise 밖·시도 간격), 짧은 칩(`TestMachAdjTagsShort`).
- `internal/hcjson/nosh_test.go`: sh 없음 판정(herdr-sync와 같이 쓴다).
- `cmd/hc-sweep/nasusage_test.go`: NAS 사용량 한 장(할당량 지킴 뒤 크기·지움·올림), 목록 실패·미리 보기는 안 씀.
- `internal/opsstate/state_test.go` ⑤: json 칸이 [상태 한 장](state.md) 표와 맞음.
