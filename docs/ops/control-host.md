# 제어 기계 (대기열이 도는 기계)

- 대기열(`hc-fill watch`·`run`·`web`과 데이터 폴더)이 도는 기계를 **제어 기계**라 한다. 설정 `hc-fill.tsv`의 `local <이름>` 한 줄이 그 기계다. 새 설정 키는 없다.
- 왜(2026-11-30): 사용자 「지휘컴 꺼져도 계속 돌게 방식 정리해줘」 → 「제어부를 늘 켜진 기계로 옮기기 (추천)」·「이기능도 범용적으로 작동해야 할듯해」. 지휘가 쓰는 기계를 덮어도 대기열·착지가 멈추지 않게, 대기열을 늘 켜진 기계에 두고 지휘 기계는 명령만 넘긴다.
- 기본(기계 하나, `local` = 이 기계)이면 지금과 바이트까지 같다. 판정에 `hc machine ls` 한 번이 더 들 뿐이다.

## 판정

- 기계는 자기 자신을 `hc machine ls`에 원격으로 올리지 않는다. 그래서 `local`의 이름이 이 기계의 원격 목록에 있으면 이 기계는 제어 기계가 아니고 **클라이언트**다(`toolcfg.IsControl` — herdr-sync가 이 기계 이름을 가리는 규칙과 같다).
- 판정은 결정표 한 곳이다(`cmd/hc-fill/client.go`의 `ctlRule`, 표 시험 `TestCtlRuleTable`). 위 칸부터 보고 처음 맞는 칸이 이긴다.

  | 명령 종류 | 목록을 읽음 | `local`이 목록에 | 이 기계 이름 = `local` | 결과 |
  |---|---|---|---|---|
  | 사용법(명령 없음·모르는 명령·인자에 `--help`·`-h`·`--version`·`--skill`) | 묻지 않음 | — | — | 여기서 |
  | `watch`·`run`·`web`·속 명령(`_…` 모두 — 이것이 사용법 칸보다 먼저) | 예 | 있음 | — | 거절(「제어 기계 아님」·0) |
  | 그 밖 | 예 | 있음 | — | 넘김 |
  | 모두 | 예 | 없음 | — | 여기서 |
  | 모두 | 아니오 | — | 예 | 여기서 |
  | 모두 | 아니오 | — | 아니오·모름 | 75 |

  - 이 기계 이름은 목록을 못 읽었을 때만 묻는다(`HC_LANE_MACHINE` → Tailscale 자기 이름). 목록을 읽었으면 목록이 답이다.
  - 왜 사용법이 먼저인가: 사용법은 기계와 상관없다. 코어에 못 닿는 실행(가짜 HOME, hc 없는 환경)에서도 `--help`가 종료 2로 나와야 한다.
  - 왜 목록을 못 읽으면 이름을 보나: 목록은 코어에 못 닿으면(HOME이 다른 실행, 코어 재시작 중) 흔히 못 읽는다. 한 대 설치는 `local`을 이 기계 이름으로 두면 그때도 돈다. 이름이 다르거나 모르면 75로 멈춘다 — 옛 제어 기계의 launchd watch가 그 틈에 이 기계 데이터로 돌지 않게(감사 atpamv8 중간 1).
  - 읽기 명령(`status`·`ls`)과 바꾸는 명령을 가르지 않는다. 모를 때 읽기를 이 기계에서 돌리면 옛 사본이나 빈 상태를 진짜 대기열처럼 보인다.
  - 한계: 한 대 설치에서 `local`이 망 이름과 다르고(Tailscale이 없거나 이름이 다름) 코어에 못 닿으면 75다. `HC_LANE_MACHINE=<local>`을 주거나 `local`을 망 이름으로 둔다.
- 이 기계 이름(주인 주소 앞에 붙일 이름)은 `toolcfg.Self` 차례(`HC_LANE_MACHINE` → Tailscale 자기 이름)로 구한다. 모르면 넘기지 않고 75.

## 클라이언트에서

- `add`·`edit`·`note`·`status`·`state`·`advise`·`knob`·`journal`·`merger`·`ls` 등은 같은 인자로 제어 기계에서 돈다. 표준 출력·표준 오류·종료 코드는 제어 기계에서 친 것 그대로다.
  - 길: `hc exec --json --timeout 600 --on <local> [-i] --env HC_TERMINAL_ID=<이 기계>/<ID> -- sh -c 'PATH="$HOME/.local/bin:$PATH" exec hc-fill "$@"'`. 새 상주 프로그램·새 프로토콜은 없다.
  - 주인 지휘는 `<이 기계>/<터미널>` 꼴로 적힌다(터미널 ID는 기계마다 따로라서). `--coord tN`도 같은 꼴로 바뀐다.
  - 넘기는 환경은 `HC_TERMINAL_ID`·`HC_LANE`·`HC_FILL_AGENT_RUN`뿐이다. 나머지는 제어 기계 hc 코어의 환경이다.
- 지시문(`add --brief`·`--then`·`edit --brief`)은 이 기계에서 읽는다. [.qa 자료 싣기](../hc-fill/carry.md)의 경로 바꿔 쓰기·경고·상한 거절도 이 기계 저장소(`repo <프로젝트> <이 기계>` 줄)로 하고, 지시문과 실을 자료를 tar 한 묶음(상한 7,340,032바이트)으로 `-i`에 실어 보낸다.
  - 제어 기계는 속 명령 `_in`이 묶음을 데이터 폴더 `inbound/`에 풀고 그 자리에서 `add`·`edit`를 돈다. `.qa` 자료는 `carry/<레인>/.qa/`로 옮겨, 띄울 때 저장소보다 먼저 본다. 클라이언트 저장소를 치워도 레인에 실린다.
  - `edit --brief`는 레인의 프로젝트를 알려고 제어 기계에 `ls --json`을 한 번 더 묻는다.
- `note <레인> <파일>`은 이 기계에서 파일을 읽어 그 내용을 보낸다.
- `watch`·`run`·`web`과 속 명령(`_…`)은 「제어 기계 아님 — <local>에서 돈다」 한 줄과 종료 0으로 끝난다. 옮긴 뒤 옛 기계의 launchd 지킴이가 `hc-fill watch`를 다시 불러도 두 곳에서 돌지 않는다.
- 제어 기계에 닿지 않으면(hc 오류) 「제어 기계 <local>에 닿지 않는다」와 종료 75. 이 기계에서 대신 돌지 않는다. 결과를 못 읽으면(hc 출력 꼴이 틀림) 「돌았을 수 있다」와 75, 600초를 넘기면 124.

## 옮기는 차례

1. 새 판 hc-fill을 **모든 기계에 먼저** 깐다. 옛 판에 새 설정이 들어가면 옛 기계가 자기를 제어 기계로 여기고 자기 데이터로 돈다. 설정을 받는 모든 기계의 `hc machine ls`에 새 제어 기계가 있는지도 본다 — 목록에 없는 기계는 자기를 제어 기계로 본다(판정 규칙).
2. 옛 제어 기계: launchd 작업을 내리고(`launchctl bootout gui/<uid>/com.herdr-tools.hc-fill`), `hc ls`로 본 `hc-fill-watch`·`hc-fill-web`의 **정확한 주소**를 `hc kill`, `run.lock`이 풀렸는지 본다.
3. 접두 없는 주소에 옛 제어 기계 이름을 붙인다. 상태 파일은 「이 기계 터미널은 기계를 뗀다」로 적혀 있어(`recAddr`), 옛 제어 기계에서 띄운 레인·감사·병합기와 그 기계 지휘의 주소가 모두 `tN`이다. 그대로 옮기면 새 제어 기계가 그 `tN`을 자기 터미널로 읽는다 — 살아 있는지 판정이 틀리고 알림·`hc send`가 엉뚱한 곳으로 간다.
   - 고칠 칸은 한 표가 정한다: [기계 이름 바꾸기](../hc-fill/machine-rename.md)가 주소로 고치는 칸 전부(`cmd/hc-fill/rename.go`의 `rnFiles`·`rnConfCols`에서 `rnAddr`·`rnRelandAddr` 칸과 `rnStuck` 안의 주소, 설정 `coord`). 칸을 여기에 따로 늘어놓지 않는다 — 표가 바뀌면 이 차례도 따라간다.
   - 값이 `-`이거나 이미 `<기계>/…`면 그대로, 접두 없는 값만 `<옛 제어 기계>/값`으로.
   - 이 일은 다음 차례 `hc-fill control handoff`(ht-ctl-handoff)가 그 표를 그대로 써서 한다. 그 전에 손으로 옮기면 먼저 옛 제어 기계에서 도는 레인·감사·병합기를 0개로 만든다(`hc-fill ls --json`의 `address`에 `/` 없는 떠 있는 줄 0개, `hc ls`에 `merger-*` 없음) — 그래도 주인 칸(`owner`)은 고쳐야 한다.
   - 확인: `hc-fill ls --json`의 `owner`·`address`에 `/` 없는 값(`-` 빼고) 0개.
4. 상태를 복사한다: `~/.local/share/hc-fill`·`~/.local/state/hc-fill`·`~/.local/state/herdr-ops/knobs.tsv`·`~/.local/state/herdr-tools/journal.jsonl*`를 tar로 묶어 `hc exec --on <새 기계> -i`로 풀고, 양쪽 `queue.tsv`를 `shasum`으로 대조한다. 옛 사본(`~/.local/share/hc-fill` 폴더)은 **꼭** 이름을 바꿔 둔다 — 옛 기계의 다른 도구가 묵은 손잡이·대기열을 읽지 않게.
5. 설정 `local <옛 기계>` → `local <새 기계>` 한 줄을 바꿔 모든 기계에 맞춘다. 주인 없는 줄의 `coord tN`은 `coord <지휘 기계>/tN`으로 고친다.
6. 새 기계에 `launchd/com.herdr-tools.hc-fill.plist`를 깔고 bootstrap한다([늘 돌리기](../hc-fill/service.md)).

## 확인

- 클라이언트 `hc-fill status` → 제어 기계의 대기열(대기 수가 옮기기 전과 같음).
- 클라이언트 `hc-fill watch` → 「제어 기계 아님 — ctl1에서 돈다」, 종료 0.
- `hc ls --all | grep hc-fill-watch` → 새 기계 것 하나.
- 클라이언트에서 작은 레인을 `hc-fill add` → 제어 기계 `queue.tsv`의 주인 칸이 `<클라이언트>/<터미널>`.

## 되돌리기

- 옮기는 차례를 거꾸로 한다: 새 기계 launchd를 내리고 상태를 옛 기계로 복사한 뒤 `local`을 옛 이름으로, 옛 기계에서 bootstrap.

## 지휘 기계에 남는 것

- 지휘 터미널, 지휘 정보(`hc-lane coord`)와 지휘 알림 감시(`hc-lane watch`), 화면(Herdr 창·herdr-balance).
- 클라이언트는 `hc-lane coord --set`을 따로 부르지 않는다. 제어 기계의 `add`가 원격 주인 주소(`<지휘 기계>/tN`)로 부르는 것을 hc-lane이 그 기계로 넘긴다(ht-lane-remote-coord). 그 전 판 hc-lane은 지휘 정보·감시를 제어 기계에 만든다 — 옮기기는 그 판이 깔린 뒤에 한다.

## 한계

- 받는 쪽 알림은 주소 끝 마디(터미널 ID)로 견준다. 지휘 기계가 둘 이상이고 터미널 ID가 겹치면 잘못 받을 수 있다.
- 클라이언트 `add --then`은 제어 기계에 이미 둔 선행 레인의 저장소 밖 사본 이름을 모른다. 같은 이름이면 먼저 둔 사본이 실린다.
