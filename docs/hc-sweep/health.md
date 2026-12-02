# hc-sweep: 건강 점검 (잠자기 끔·키체인)

- **건강 점검**(2026-11-24 worker-health-sweep): `hc-sweep`은 매 바퀴(hc ls 실패와 상관없이, 이 두 점검은 macOS만) 이 기계의 잠자기 끔 설정과, 이 문맥(hc-sweep이 도는 hc 터미널 = 코어가 띄운 프로그램)에서 로그인 키체인이 열리는가를 본다.
  보는 방식은 `worker-mac-check`와 같다: `pmset -g`의 `SleepDisabled 1`이면 좋음, 아니어도 `sleep 0`이면 좋음(덮개를 닫으면 잠듦), 그 밖은 나쁨 · `security show-keychain-info <로그인 키체인>` 종료 0 열림, 36 막힘(User interaction is not allowed — 코어가 SSH 문맥으로 떴을 수 있다).
- **상태가 바뀔 때만** 사건 `hc-health` 한 줄(기계 이름 포함): 나빠짐(처음 본 상태가 나쁨이어도) · 회복. 같은 상태가 이어지는 동안은 다시 안 보낸다.
  알림이 실패하면 상태를 안 바꿔 다음 바퀴에 같은 키(`hc-health:<기계>:<점검>:<상태>:<앞 상태를 적은 때>`)로 다시 보낸다 — hc-lane이 같은 키는 한 번만 적는다.
- **모름은 나쁨이 아니다**: 명령을 못 띄움·시간 넘김(pmset 15초·security 20초)·모르는 종료 코드·읽을 수 없는 출력은 사건 없이 한 줄만 찍고 앞 상태를 지우지 않는다(다음 바퀴에 다시).
- **알리기만 한다**: 설정을 바꾸거나 다른 앱을 건드리지 않고, 키체인 암호·항목은 다루지 않는다(열려 있는지만 묻는다). 고치는 것은 지휘·사람이다(잠자기 끔은 그 기계에서, 키체인은 `hc-core-relaunch <기계>`).
- **마지막 결과 보기**: `hc-sweep --health` — 재지 않고 기록(`~/.local/state/hc-sweep/health`, JSON)만 읽어 점검마다 한 줄(좋음·나쁨·모름, 자세히, 확인한 지 얼마, 마지막 바퀴가 모름이면 그 까닭). 종료 0 모두 좋음 · 1 나쁨이 있음 · 3 기록 없음·모름.
  다른 기계는 `hc exec --on <기계> -- hc-sweep --health`. 기계가 아예 닿지 않는 것(잠듦·꺼짐)은 그 기계가 알릴 수 없으니 지휘 쪽 hc-fill이 본다([기계 닿지 않음](../hc-fill/unreach.md)).
- 같은 바퀴에 이 기계의 Claude·hc 판 묶음도 적는다 — 바뀌면 소식 한 번·실물 점검 전까지 그 판 터미널 닫기 보류([상대 판 확인](upstream.md)). 이어서 [상주 판 점검](resident.md)·[시험 고아 점검](test-orphans.md).
- OS(ht-sweep-linux-health, 2026-12-03): 잠자기·키체인(`pmset`·`security`)만 macOS이고, 판 기록·상주 판·시험 고아는 리눅스에서도 돈다(`ps`·세션 파일 — procps-ng 4.0.4에서 같은 꼴 실측, 도는 코어 판 `hc server status`는 macOS에서만 실측 — 리눅스도 같은 hc 바이너리, 못 읽으면 모름·기록 그대로). Windows는 아무것도 안 한다. 판정은 `health.go`의 `healthOS` 한 곳.
  까닭: WSL 두 대가 1순위 워커가 된 뒤(11-30) 이 길 전체가 macOS만이라, 시험 고아(`herdr-test-bin…/hc-fill watch --every 1`)가 42시간 알림 없이 돌고 Claude 새 판이 실물 점검 없이 닫혔다(12-02, 닫은 77건 가운데 56건).
- 끄기: 환경 변수 `HC_SWEEP_HEALTH=off`(시험 격리가 쓴다).
- 왜: 11/23 워커 맥이 잠들어 레인이 끊겼고(다른 앱이 잠자기 끔 설정을 되돌림), 코어가 SSH 문맥으로 떠 키체인이 막혀 레인이 52분 멈춘 일이 있었다 — 주기적으로 보는 것이 없었다.
- 시험 `cmd/hc-sweep/health_test.go`(가짜 pmset·security: 나빠짐 한 번·되풀이 없음·회복·키체인 막힘·점검 실패는 모름·처음부터 나쁨·알림 실패 뒤 같은 키), `cmd/hc-sweep/health_print_test.go`, `cmd/hc-sweep/healthlinux_test.go`(리눅스 판정: 시험 고아 사건 한 번·판 보류와 점검 뒤 풀림·죽은 상주 표시 치움, macOS 그대로·Windows 아무것도 안 함).
