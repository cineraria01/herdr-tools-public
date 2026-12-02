# launchd 작업: 지킴이(`hc-launchd-guard`)로 Herdr 터미널에서

launchd가 바로 띄운 새 Go 바이너리는 `~/Documents`에 처음 닿을 때 macOS 개인 정보 보호 창(「'hc-fill'이(가) 문서 폴더의 파일에 접근하려고 합니다」)을 띄우고 사람이 누를 때까지 잠든다.
Go 바이너리는 빌드마다 서명이 바뀌어 한 번 허용해도 새 판마다 다시 묻는다(2026-11-21 맥 hc-fill 37분 멈춤).
Herdr 터미널(herdr-core가 띄움)과 `hc exec`에서는 창이 안 뜬다.
그래서 지킴이로 옮긴다.

- **지킴이**: launchd는 `hc-launchd-guard [--log <파일>] <이름> -- <도구> [인자…]`만 띄운다.
  이 기계에 `<이름>` 터미널이 살아 있으면 아무것도 안 하고, 없으면 `hc run --bg --no-parent --outlive-parent --rm --name <이름> --cwd $HOME -- /usr/bin/env -u HC_TERMINAL_ID -u HC_SCOPE -u HC_TERMINAL_SOCKET <도구 절대 경로> …`로 Herdr 터미널에서 돌린다.
  터미널 표식을 지워 도구는 launchd에서처럼 「터미널 밖」으로 돈다(도구가 띄우는 레인이 그 터미널의 자식이 되어 같이 끝나지 않게).
  `hc ls`(20초)·`hc run`(60초)에는 상한이 있다.
  모르면(hc ls 실패·시간 넘김·목록 아님·같은 이름 행의 주소·상태 빠짐·모름)과 `hc run` 실패 뒤 터미널이 없으면 늘 75로 끝나 launchd가 다시 부르게 한다 — 그 자리에서 도구를 돌리는 길은 없다.
  지킴이 자신은 cwd를 `$HOME`으로 옮기고 `~/Documents`에 닿지 않아 launchd에서 돌아도 창이 안 뜬다(시험 `TestTCC`).
  옛 plist처럼 `python3 <파일>`로 넘겨도 그 파일이 파이썬이 아니면 해석기를 빼고 그 파일을 직접 돌린다.
  상주 작업은 `KeepAlive`+`ThrottleInterval 60`으로 60초마다 지킴이가 다시 불려 죽은 터미널을 다시 띄우고, 주기 작업(`StartInterval`)은 앞 판이 돌면 건너뛴다.
  `--log` 파일은 띄우기 직전 `HC_LAUNCHD_GUARD_LOG_MAX` 바이트(기본 8MB, 0이면 안 돌림)를 넘으면 `<파일>.1`로 옮기고(있던 `.1`은 덮음, 한 세대) 새로 열어 머리에 돌렸다는 한 줄만 적는다(2026-11-23 guard-log-rotate — 지우는 규칙이 없어 hc-fill watch.log가 일주일에 14MB까지 자랐다).
  도구 출력에는 끼어들지 않고, 크기 조회·옮기기가 실패하면 그대로 잇는다.
  터미널이 살아 있으면 돌리지 않는다. 그 파일을 열고 도는 상주 도구(`hc-fill watch` 등)는 새 판이 깔려도 같은 터미널에서 이어 돌아 다시 뜨지 않으니, 지킴이가 도구 환경에 `HC_LAUNCHD_GUARD_LOG=<파일>`·`HC_LAUNCHD_GUARD_LOG_MAX=<상한>`을 주고 도구가 새 판으로 넘어가기 직전에 같은 상한으로 돌린다([새 판으로 이어 돌기](../go/selfexec.md), 2026-11-30 ht-smalls-1130 — watch.log가 26MB). 새 판이 안 깔리는 동안은 상한을 넘어 자랄 수 있다.
  그 두 값이 없는 상주(이 판 지킴이 전에 뜬 것 — 넘겨줌은 환경을 그대로 물려준다)도 표준 출력이 보통 파일이면 그 이름을 스스로 찾아 같은 기본 상한(같은 함수 `selfexec.LogMax`)으로 돌린다(2026-12-01 ht-recheck-smalls-b). 확인 순서: 다음 넘겨줌 기록 한 줄 → 기록 크기·`<파일>.1`.
  예시 plist `launchd/`(hc-fill·hc-sweep·herdr-balance).
- **멈춘 상주 알림** (2026-12-03 ht-pid-start-check, 보고서 J-9): 터미널이 live면 지킴이는 다시 띄우지 않으니, 그 안에서 상주가 멎어도 아무도 몰랐다.
  `--beat <초>:<파일>`을 주면 터미널이 live일 때 그 상주가 바퀴마다 고치는 기존 기록 `<파일>`의 수정 시각을 보고, `<초>`(바퀴 간격)의 3배를 넘게 묵었으면 운영 사건 [`hc-resident-stall`](../ops/events.md)(「멈춘 상주 — <이름> 기록 n분 전」)을 알린다.
  **알리기만 한다** — 다시 띄우지 않는다. 같은 멈춤(같은 기록 시각)은 같은 키라 한 번, 기록이 없거나 못 읽으면 모름(알리지 않음), 알림이 실패하면 `--log` 파일에 한 줄 남기고 다음 부름에 같은 키로.
  맥박 자리: hc-sweep은 `~/.local/state/hc-sweep/health`(macOS 건강 점검이 바퀴마다 `checked`를 고쳐 씀, `HC_SWEEP_HEALTH=off`면 안 씀 — 그때는 `--beat`를 빼라. 한 바퀴의 점검이 모두 「알림 보냄 → 실패」면 그 바퀴는 안 고쳐 쓴다 — 드물고 다음 바퀴에 풀림), hc-fill watch는 `~/.local/share/hc-fill/tick.tsv`(바퀴 **끝**마다). herdr-balance `--watch`는 바퀴마다 남는 기록이 없어 `--beat`를 주지 않는다.
  `<초>`는 「정상인 가장 긴 간격」의 1/3 이상이어야 한다: hc-sweep은 바퀴가 짧아 launchd 주기 300초, hc-fill watch는 tick.tsv를 두 번 쓰는 사이가 「바퀴 길이 + 쉼」이고 바퀴는 상한(`HC_FILL_ROUND_TIMEOUT`, 기본 20분)까지 정상일 수 있어 480초(3배 24분 > 20분 + 쉼 60초 — 감사 atpfm0u 중간 1, 시험 `TestBeatPlistCoversRound`). 상한을 바꾸면 이 값도 같이.
  예시 plist의 hc-sweep·hc-fill 줄에 넣었다. 이미 깐 plist에는 손으로 같은 인자를 더한다(지킴이는 plist를 고치지 않는다).
  시험 `cmd/hc-launchd-guard/guard_test.go`.
- 지킴이 없이 도구를 바로 띄우는 launchd 작업은 창에 멈출 수 있다.
  모두 지킴이로 옮긴다.
