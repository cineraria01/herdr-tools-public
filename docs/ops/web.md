# 웹 상황판 (hc-fill web)

- 지휘 맥에서 모든 기계의 지금 상태를 브라우저 한 화면으로 본다 — 기계마다 지금 하는 일·가동 시간·CPU·메모리·SSD, 레인·병합기·도구 판·NAS(2026-11-30 ht-web-board).
- 사용자 결정: 「허더 툴스를 설치해두면 지휘컴에서는 전체 서버들 상태를 웹페이지에서 볼수 있으면 좋겠는데」 → 방식 「Go 내장 웹 화면 (추천)」, 보는 곳 「Tailscale 안 기기도 (휴대폰 포함)」, 첫 판 범위 「디스크·NAS 넣기 (추천)」.
  「현재 무슨일들을 하고 있는지, 그리고 얼마동안 구동중인지, 그리고 서버의 용량, cpu 사용량, 메모리 남은것, ssd 용량 등을 데시보드에서 볼수 있으면 좋겠고」.
  모으는 길 「있는 hc 통로로 가서 읽기 (추천)」(새 상주 에이전트·새 프로토콜 없음), 화면 「이 시안대로 만들기 (추천)」.
- 왜: 전체를 보려면 `hc-fill state`를 터미널에서 읽거나 기계마다 원격 호출을 손으로 맞춰야 했다. 휴대폰에서는 볼 길이 없었다.

## 무엇을 보이나

- 화면은 [상태 한 장](state.md)(`hc-fill state --json`)을 그대로 그린다 — 같은 사실, 새 판정 없음. `GET /api/state`는 이 실행 파일의 `state --json` 출력 그대로다(요청마다 새로 띄워 손잡이·설정을 그때 읽는다, 보는 사람이 여럿이어도 3초 안에는 한 번만).
- 요약 줄(닿은 기계·도는 일·대기·병합 줄·눈에 띄는 것·NAS %) → 눈에 띄는 것(아래 문턱 + 상태 한 장 `notable`) → 기계 카드 → 레인 표와 옆 칸(병합기·도구 판·NAS).
- 기계 카드: CPU·메모리·SSD 막대와 값, 가동 시간, **잰 때**(「n분 전에 잼」), 자리(에이전트/상한), 지금 하는 일(이름·단계·띄운 뒤 시간). 카드를 누르면 레인 표가 그 기계 것만.
- 카드는 모든 hc 기계다(2026-11-30 ht-web-board-all — 첫 판은 설정 `machine` 줄 기계 9대만 나와 루프 기계·리눅스 서버·Windows가 빠졌다): 설정 `machine` 줄 차례, 그 뒤에 이 기계 + `hc machine ls`에 등록된 기계 가운데 설정에 없는 것([상태 한 장](state.md) `machines[].no_queue`). 그 기계의 자리 칸은 「레인 없음」, 끊겼으면 까닭.
- 역할 칩은 짧은 낱말만이다 — 격리·조정 낱말(`machines[].steer_tags`: 자리 n·멈춤·가벼운 일만·지목만)·병합 검증(병합기 검증이 그 기계에서 도는 중).
  멈춘 기계가 병합기 추측 검증 기계(설정 `merger_verifiers`에 든 기계 — 손잡이 까닭 글은 훑지 않는다)면 「멈춤」 대신 「병합 검증 전용」(2026-11-30 사용자 「병합 검증 전용 유지, 표시만 고침」 — 「멈춤」을 고장으로 봤다), 그때 「병합 검증」 칩은 겹쳐 내지 않는다. 손잡이 까닭 원문은 칩의 `title`(마우스 올림)과 카드를 눌렀을 때 머리 아래 한 줄로만. 칩 글이 카드 폭을 넘으면 줄임표.
- 모름은 「모름」(회색)이다 — 0이나 빈칸으로 적지 않는다. 닿지 않는 기계는 카드에 까닭(`machines[].why`). 못 잰 수치는 `sys_why`.
- 5초마다 다시 받는다. 받기 실패면 머리에 「연결 끊김 · 마지막 갱신 <시각>」(빨강).
- 화면 한 파일(`cmd/hc-fill/web/index.html`, 바이너리에 들어감) — 글꼴·스크립트 모두 안에, 바깥 URL 없음(시험). 밝은·어두운 테마(기기 설정 따름), 휴대폰 폭에서 한 줄로.

## 재기 (새 원격 호출 없음)

- 부하를 읽는 그 `hc exec` 조각([부하](../hc-fill/load-steer.md) — 바퀴마다 또는 격리 점검 2분마다)에 한 줄 `sys <가동 초> <CPU %> <메모리 전체> <메모리 남음> <볼륨 전체> <볼륨 남음>`을 더했다.
  - 리눅스: `/proc/uptime`, CPU는 `/proc/stat`을 0.2초 사이 두 번, 메모리 남음은 `MemAvailable`.
  - macOS: 가동은 `kern.boottime`, CPU는 `ps -A -o %cpu`(프로세스마다 최근 감쇠 평균) 합 ÷ 코어 수 — 워커 넷 실측에서 `top` 1초 표본과 1~2%p 안이고, `top -l 1` 한 표본은 top 자신 몫으로 5~10%p 부풀고 0.2초 더 들어 안 쓴다. 메모리 남음은 전체 − 활성 상태 보기의 「사용된 메모리」(앱 메모리 = 익명 − 제거 가능 + 고정 + 압축, `vm_stat`·`hw.memsize`).
  - 볼륨: `df -kP $HOME`(macOS는 데이터 볼륨) — 전체와 쓸 수 있는 공간. 화면의 「쓴 것」은 전체 − 쓸 수 있는 것(APFS는 같은 컨테이너의 다른 볼륨도 든다).
  - 늘어난 시간: 2026-11-30 실측 macOS 워커 여섯 대 0.04~0.05초(부하 30 넘는 기계 포함), 리눅스는 `/proc/stat` 사이 0.2초를 더한다(시험 `TestSysSnipReal`이 1초 넘으면 실패).
- `repo` 줄이 없어 위 조각을 안 부르는 기계(병합 검증 전용 등)는 부하·수치 조각을 2분마다 따로 부른다(`sysTick`).
- 설정 `machine` 줄이 없는 연결된 hc 기계(루프 기계·리눅스 서버·Windows — 대기열 바퀴가 다른 일로 부르지 않는다)도 `sysTick`이 같은 `hc exec` 조각으로 2분마다(마지막 시도부터 — 실패해도 바퀴마다 부르지 않는다) 잰다. 새 통로는 없다.
  - 리눅스·macOS: 위 sh 조각 그대로(원격 머리 `X`는 인자가 없으면 shift하지 않는다 — dash는 인자 없는 shift에 셸을 끝낸다, 감사 atpa73i).
  - sh가 없는 기계(Windows): 이름으로 가리지 않고 hc exec 결과로 가린다 — hc가 「sh를 못 띄움(프로그램 없음)」이라 답하면(`hcjson.NoSh`, herdr-sync가 쓰는 판정과 같은 함수) PowerShell 한 조각으로 같은 여섯 값:
    `Win32_OperatingSystem`의 LastBootUpTime(가동)·TotalVisibleMemorySize·FreePhysicalMemory(메모리), `Win32_Processor` LoadPercentage 평균(CPU), 홈 드라이브 `Win32_LogicalDisk`의 Size·FreeSpace(볼륨).
    조각은 따옴표가 바뀌지 않게 `-EncodedCommand`(UTF-16LE base64)로 넘기고, 숫자는 InvariantCulture. 부하(load)는 Windows에 없어 모름.
  - 못 재면 수치는 모름이고 까닭(`machines[].sys_why` — 「재기 실패(hc exec 종료 n)」·「sh 없음 — PowerShell로도 못 잼(종료 n)」 등)을 카드에 보인다.
- 기록은 `load.tsv` 끝 일곱 칸(잰 때 포함). 이번에 못 재면 지난 값과 그 잰 때가 그대로 남는다 — 화면은 잰 때를 같이 보여 묵은 값을 지금 값처럼 보이지 않는다.
  대기열 밖 기계 줄은 자리·바쁨·검증·빈 자리 칸이 모름(「-」·0)이고, 까닭 칸은 마지막 재기 시도의 못 잰 까닭, 치우침 보낸 때 칸은 마지막 재기 시도 때다(`loadNoQueueRows`).
  끊긴 기계 줄은 마지막 잰 때·시도 때부터 하루 동안 남고 그 뒤 빠진다(hc 등록에서 지운 기계가 영원히 남지 않게).

## 지금 하는 일

- 이번 `hc ls`(상태 한 장이 이미 부름)의 이름 붙은 에이전트 터미널: 대기열 레인(단계는 레인 표와 같은 글)·감사(`audit-…`)·병합 검증(병합기 기록이 기다리는 대상 주소 `merge[].waits[].addr` — 단계는 그 역할과 프로젝트, 터미널 이름 꼴로 추측하지 않는다)·그 밖 상태를 보내는 에이전트(루프·지휘·손 레인). 상태 없는 셸·env 터미널(프록시 등)은 안 넣는다.
- 띄운 때는 터미널마다 `hc get` 한 번(이 기계 코어, 한 번에 수 ms — `sources[]`의 `hc` 호출 수에 셈).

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
| `web_ssd_crit_pct` · `web_ssd_crit_gb` | 10 · 25 | SSD 남은 공간이 이 % 아래거나 이 GB 아래면 빨강 |
| `web_ssd_warn_pct` | 15 | SSD 남은 공간이 이 % 아래면 노랑 |
| `web_mem_warn_pct` | 8 | 메모리 남은 것이 이 % 아래면 노랑 |
| `web_cpu_warn_pct` | 85 | CPU가 이 %를 넘으면 노랑 |

- 문턱 기본은 승인된 시안 값이다. 화면 아래 「주의 기준」 줄은 손잡이 값으로 그린다(30초 안에 바뀐 값을 먹는다).

## 되돌리기

- 끄기: `hc-fill knob set web_port 0 --why …` 뒤 `hc kill hc-fill-web`. 다시 켜기는 `hc-fill knob unset web_port`(다음 바퀴에 뜬다).
- 수치 칸·`work`·`nas`는 상태 한 장에 더한 칸이라 다른 읽는 쪽은 그대로다(지문에도 안 든다 — 잰 값은 시간만으로 바뀐다).

## 시험

- `cmd/hc-fill/web_test.go`: 재기 조각(이 기계 실제 sh·가짜 리눅스 `/proc`), `load.tsv` 칸 왕복, 접근(127.0.0.1 통과·`web_deny`·whois 실패 403·GET 말고 405), 화면 바깥 자원 없음·테마·문턱 박기, `/api/state` = `state --json`, 하는 일 고르기, 상태 한 장 싣기.
  대기열 밖 기계(`TestSysMeasureNoQueue` — sh 조각·sh 없음이면 PowerShell(CRLF 출력 여섯 값)·PowerShell 실패는 모름 + 까닭·그 밖 실패는 PowerShell 안 부름·인코딩 왕복, `TestStateNoQueueMachines` — 설정에 없는 hc 기계 카드·수치·끊김·Windows 까닭·지문과 advise 밖·시도 간격), 짧은 칩(`TestMachAdjTagsShort`).
- `internal/hcjson/nosh_test.go`: sh 없음 판정(herdr-sync와 같이 쓴다).
- `cmd/hc-sweep/nasusage_test.go`: NAS 사용량 한 장(할당량 지킴 뒤 크기·지움·올림), 목록 실패·미리 보기는 안 씀.
- `internal/opsstate/state_test.go` ⑤: json 칸이 [상태 한 장](state.md) 표와 맞음.
