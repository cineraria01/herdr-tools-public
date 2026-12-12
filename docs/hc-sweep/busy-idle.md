# hc-sweep: 정말 쉬는가 (상태는 쉼인데 안에서 일이 도는 터미널)

- 일(2026-11-28): hc 상태 done이 33분 그대로인 Claude 레인 터미널을 R2가 닫아, 그 안에서 1시간 50분째 조용히(출력 0바이트) 돌던 배경 셸 셋이 죽었다(그 출력 파일 끝이 닫힌 그 초에 `[killed]`).
  - 처음에는 제보 문구(「배경 하위 에이전트를 기다리던 중」)로 하위 에이전트 셋이 죽은 것으로 보고 하위 에이전트 기록만 봤다(첫 고침). 세션 기록으로 다시 보니 그 셋을 띄운 하위 에이전트는 이미 끝나 있었다(meta `finished`·끝 줄 end_turn) — 죽은 것은 **끝난 하위 에이전트가 run_in_background로 남긴 배경 셸**이고, 하위 에이전트 기록만으로는 못 본다(ht-sweep-busy-tasks).
  - 화면 무늬(`busyRe` — 화면 끝 6줄의 `· N shell`)도 못 봤다: 배경 에이전트가 있으면 Claude가 모드 줄 아래에 에이전트 목록(`◯ <종류>  waiting on 1 shell · …`, `↓ 1 more`)을 그려, 목록이 다섯 줄을 넘으면 모드 줄이 끝 6줄 밖으로 밀리고 목록 줄은 `·` 없이 `on 1 shell`이라 무늬에 안 걸린다(하위 에이전트 여섯으로 재현). 그래서 화면이 아니라 파일로 본다.
- 뿌리: hc 상태(코어가 화면으로 읽는 에이전트 상태)의 done·idle은 「주 대화의 턴이 끝났다」일 뿐 「안에서 도는 일이 없다」가 아니고, 코어의 판정은 이 저장소 밖이라 닫는 쪽이 스스로 확인한다.
- 실측(Claude Code 2.1.332, 배경 하위 에이전트가 python sleep을 도는 동안 20초 간격):
  - 코어 상태는 판에 따라 done(지휘 기계 사고)이거나 working·turn 0(hc 0.1.22 워커)이었다 — 믿을 수 없다.
  - 세션 파일(`~/.claude/sessions/<pid>.json`)의 status는 주 턴이 끝나면 idle이었다(하위 에이전트가 도는데도).
  - 자식 프로세스는 하위 에이전트가 Bash를 쓰는 동안만 생기고(zsh·python), 도구 사이에는 MCP·caffeinate뿐이라 늘 있는 것과 가르기 어렵다.
  - 화면 끝 줄은 쉬는 세션에서도 계정 사용량 표가 저절로 바뀐다(23% → 24%) — 화면 변화는 신호가 못 된다.
  - 대화 기록: 하위 에이전트는 `~/.claude/projects/<폴더 이름>/<세션 id>/subagents/agent-<id>.jsonl`·`.meta.json`에 쌓이고, 도는 동안 meta에 `finished` 칸이 없다가 끝나면 `"finished":true`가 된다. 도구 한 번(45초)이 도는 동안은 jsonl이 바뀌지 않는다.
- 고른 신호(공용 꾸러미 `internal/rest` `Of` — 좋음(쉼)·활동·모름, hc-sweep은 `cmd/hc-sweep/rest.go` `quiet`로 부른다):
  - 그 터미널 pid와 자손에서 처음 찾은 세션 파일의 `sessionId`로 그 세션의 기록만 본다(같은 폴더를 함께 쓰는 남의 세션은 치지 않는다). 폴더 이름은 셈하지 않고 `projects/*/<세션 id>`를 찾는다(Claude 판마다 이름 꼴이 달라도 같다).
  - 활동: 기록(meta·jsonl)이 `sweep_r3` 안에 바뀐 하위 에이전트에 끝난 증거가 없다(meta 꼴·종류와 상관없이 — 증거가 없으면 닫지 않는 쪽. r3 넘게 조용하면 죽은 것으로 보고 치지 않는다).
  - 끝난 증거(`agentEnded`)는 그 하위 에이전트 자기 기록 둘뿐이다(하나라도): ① meta `"finished":true`(끝까지 간 배경 에이전트) ② 자기 기록 끝 64KB의 마지막 대화 줄(type user·assistant)이 assistant `"stop_reason":"end_turn"`(그 뒤 훅 결과 줄은 건너뜀 — 도구를 쓰는 중이면 assistant tool_use나 user tool_result). 둘 다 없고 r3 안에 바뀌었으면 활동이다.
  - ②는 「팀원」 때문이다: Agent 도구에 `name`을 준 배경 하위 에이전트는 meta에 `"taskKind":"in_process_teammate","teamName":"session-…"`가 붙고 `finished` 칸이 아예 없으며, 일을 마치고 쉬면 자기 기록 끝이 end_turn이다(감사 atp6tdq M1 — 이 기계 팀원 기록 332개 모두).
  - 주 기록의 끝남 알림(`<task-id><에이전트 id></task-id>`)은 증거로 쓰지 않는다(지휘 결정 2026-11-28, 감사 atp6urq M1): 멈춘 것 3개(기록 644개 가운데)를 위해 넣었다가, 다시 불린 에이전트 69건을 앞 알림 때문에 「끝남」으로 읽었다. 잘못 닫으면 일을 잃고 잘못 남기면 늦게 닫힐 뿐이다(r3 상한).
  - 다시 불린 하위 에이전트(SendMessage)는 활동으로 읽힌다: 다시 부르면 meta의 `finished`가 지워지고 도는 동안 끝 줄이 tool_use다.
  - 활동(배경 작업): 그 세션의 배경 작업 출력 파일 가운데 끝 표시가 없고 `sweep_r3` 안에 생기거나 바뀌었고 **살아 있는 프로세스가 그 파일을 쥔** 것이 있다(`bgTasks` — `배경 작업 N개 도는 중`, 하위 에이전트와 함께면 ` · `로 한 줄).
    - 자리: `<뿌리>/claude-<uid>/<폴더 이름>/<세션 id>/tasks/<작업 id>.output`. 뿌리는 Claude 자신의 규칙대로 `$CLAUDE_CODE_TMPDIR` 또는 `/tmp`(맥은 `/private/tmp`)다 — 맥에서는 레인의 작업별 TMPDIR을 따르지 않는다.
      리눅스는 다르다(2026-12-03 리눅스 워커 실측 — 바이너리 글로 짐작한 「같은 코드」가 틀렸다): 세션 프로세스의 TMPDIR(레인이면 작업 임시 폴더) 아래 `claude-<uid>`에 두고 `/tmp/claude-<uid>`에는 세션 폴더가 없다.
      그래서 뿌리는 `rest.TaskRoots` 한 곳이 정한다 — 위 뿌리와, 세션 파일의 `pid`로 읽은 `/proc/<pid>/environ`의 `CLAUDE_CODE_TMPDIR`·`TMPDIR` 아래 `claude-<uid>`(맥은 `/proc`이 없어 위 뿌리만). 실물 점검도 같은 함수를 쓴다(시험 `internal/rest/taskroot_test.go`·`TestProbeTasksLinuxTMPDIR`).
    - 폴더 이름은 셈하지 않고 `*/<세션 id>/tasks`를 찾는다. 하위 에이전트가 띄운 셸도 주 세션 폴더에 든다.
    - 세는 것: 일반 파일 `*.output` — run_in_background 셸, Monitor, 시간을 넘겨 배경으로 넘어간 전경 명령이 모두 같은 꼴이다. 링크(`a….output` → 하위 에이전트 기록)는 안 센다(하위 에이전트는 위 규칙). 끝난 전경 명령의 파일은 Claude가 지운다.
    - 끝 표시: 파일 끝이 `\n[exited with code N]\n`(끝남, N이 `unknown`일 수도) 또는 `\n[killed]\n`(TaskStop·터미널 닫힘)으로 끝난다(끝 64바이트만 읽는다 — 출력 가운데의 같은 글은 끝이 아님). 모르는 끝 글(다른 Claude 판)은 도는 중으로 읽는다(닫지 않는 쪽, r3까지).
    - 나이로 거르지 않는다(2026-12-03 ht-rest-one-door, 조사 J-12): 끝 표시 없는 파일은 r3 넘게 조용해도 후보이고 아래 쥠 검사가 가른다 — 출력 없이 오래 도는 배경 셸(11-28 사고 꼴)은 수정 시각이 안 바뀌어 옛 판은 r3 뒤 「죽은 것」으로 읽었다. 쥔 프로세스가 없는 미완(Claude가 끝 표시 없이 죽음 등)은 안 센다. 끝 표시가 붙은 파일 수백 개가 쌓인 세션도 쉼이다.
    - 신호 없음: 뿌리나 그 세션 폴더가 없다. 모름: 그 폴더·파일을 못 읽음(`배경 작업 못 읽음` — R3만 닫음).
    - 쥠(ht-rest-task-held, 2026-11-28): 끝 표시가 없는 것은 「끝나지 않았다」의 증거가 못 된다 — 같은 날 4시간에 두 번, 상한(600초)에 걸려 끝난 **전경** `go test`가 끝 표시 없는 파일(44·108바이트, 쥔 프로세스 0)을 남겨 착지한 레인 터미널과 판정을 넘긴 감사 터미널이 「배경 작업 1개 도는 중」으로 6시간 남았다(감사 터미널은 레인 작업 트리를 쥐어 `hc-lane clean`도 막음). 왜 남는지는 Claude 안쪽 일이라 파일 꼴이 아니라 운영체제 사실로 본다.
      - 묻는 법: 끝 표시 없는 후보(r3 안)가 있을 때만 그 세션에 한 번, 디스크 쓸기와 같은 lsof 읽기(`openPaths` — `lsof -n -P -w -b -u <내 uid> -F fn`, 맥·리눅스 같은 인자, 출력 온전함 검사 그대로)로 내 프로세스가 연 경로 집합을 받아 후보 경로(링크를 푼 실제 경로 — 맥 `/tmp` → `/private/tmp`)가 그 안에 있는지 본다. 상한 30초(ps와 같다 — `--rest` 전체가 묻는 쪽 상한 60초 안에. 실측 이 맥 0.05초).
      - 실측: 도는 배경 셸·도는 전경 명령의 파일은 그 셸과 자식이 쥔다(파일마다 프로세스 2 — 크기 0·수정 시각이 오래돼도). Monitor는 이 폴더에 파일을 만들지 않는다.
      - 모름: lsof가 없음·실패·시간 넘김·출력 꼴이 다름(`배경 작업을 쥔 프로세스 못 읽음` — R3만 닫음). 끝 표시가 있는 파일·후보가 없는 세션은 lsof를 부르지 않는다. 세는 사이 사라진 파일은 건너뛴다.
      - 안 쥔 미완도 수정 시각은 지금처럼 마지막 활동에 든다(쉰 시간은 그때부터).
      - 막 생긴 파일(프로세스가 열기 전 찰나)은 따로 두지 않았다: 실측에서 띄운 직후 이미 쥐어 있었고 그 틈은 밀리초다. 그 틈에 걸려도 그 파일의 수정 시각이 마지막 활동이라 hc-sweep의 닫기(`settle`)는 쉰 시간을 지금부터 다시 센다.
  - 받아들인 한계(지휘 결정 2026-11-28):
    - ① TaskStop·끊김으로 멈춘 하위 에이전트가 있으면 그 터미널은 그 기록이 마지막으로 바뀐 뒤 r3까지 남는다(남김 한 줄은 지금대로 한 번).
    - (옛 한계 ② 「SIGKILL·`--resume` 뒤 앞 실행이 끝 표시 없이 남긴 파일은 r3까지 활동」은 쥠 검사로 풀렸다 — 쥔 프로세스가 없으면 안 센다.)
    - ③ Claude를 `CLAUDE_CODE_TMPDIR`로 다른 뿌리에 띄웠는데 hc-sweep에는 그 값이 없으면 그 세션 폴더를 못 찾아 신호 없음(지금 규칙)이다.
  - (옛 한계 「하위 에이전트가 자기 배경 작업을 기다리며 턴을 끝낸 동안」은 배경 작업 신호로 덮였다 — 사고의 꼴이 바로 이것이었다.)
  - 마지막 활동: 주 기록 `<세션 id>.jsonl`·하위 기록·배경 작업 출력 파일의 가장 늦은 수정 시각. 그것이 상태가 바뀐 때보다 1분 넘게 뒤면 쉰 시간을 그때부터 다시 센다(제출 뒤 0분 빠른 닫기도 그때는 R2 문턱부터).
    주 기록만은 수정 시각 대신 마지막 활동 줄의 시각이다(2026-12-12 ht-audit-fix-1212 — 쉰 세션에도 Claude Code가 timestamp 없는 메타 줄을 덧붙여 수정 시각만 새로워져, 판정 보고 뒤 done 11시간인 읽기 감사 터미널이 「대화 기록이 n분 전에 바뀜」으로 R2·R3가 바퀴마다 미뤄졌다): 끝 64KB에서 끝부터 아는 메타 줄(timestamp 없는 `last-prompt`·`ai-title`·`mode`·`permission-mode`·`atis-latch`·`api-request-route`·`cost-state`·`session-owner`·`derived-from` — 마지막 둘은 지휘 맥 기록 실측)과 턴이 끝나고 약 3분 뒤 붙는 요약 `system`·`away_summary`를 건너뛰고 처음 닿은 timestamp 줄의 시각(`internal/rest/lastactive.go`). 모르는 꼴·해석 못 하는 줄·줄바꿈 없는 끝·창 앞 잘린 줄에 닿으면 지금처럼 수정 시각(활동 쪽). 하위 기록·배경 작업 파일은 수정 시각 그대로.
  - 주 기록에는 턴이 끝난 뒤에도 줄이 붙는다(Stop 훅 결과 등) — 훅이 1분 넘게 돌면 닫힘이 그만큼 늦어진다(닫지 않는 쪽).
  - 화면 무늬(`busyRe`·`screenTail`)는 그대로 둔다 — 에이전트 목록이 길면 화면 무늬가 못 본다, 그래서 파일로 본다.
  - 신호 없음(지금 규칙 그대로): 세션 파일이 없고 Claude가 아닌 터미널 — `hc get`의 `status.app`이 Claude·agy가 아닌 CLI(Codex·Grok·Cursor 등)이거나 상태가 없는 셸(hc keep이 남긴 셸 포함). 세션 폴더가 없는 기계는 ps도 안 부른다. agy는 아래 「agy」 절의 판정을 탄다.
  - 모름(닫지 않음): ps 실패, 세션 파일·기록·meta를 못 읽음·JSON 아님, 세션 id 꼴이 아님, 끝 표시 없는 배경 작업이 있는데 쥔 프로세스를 못 읽음(lsof 없음·실패·꼴 다름), **Claude인데 세션 자료 없음**(`status.app`에 `claude`가 들었는데 그 pid 나무에 세션 파일이 없다·세션 폴더가 아예 없다 — 「Claude인데 세션 자료 없음」), **앱 모름**(상태는 있는데 `status.app`이 없거나 꼴이 다르다). 모름이어도 상태가 `sweep_r3`만큼 그대로면(R3) 지금처럼 닫는다 — 끝없이 남지 않게.
    - 까닭(ht-rest-one-gate, 2026-11-28): 옛 판은 세션 파일을 못 찾으면 모두 「Claude가 아님 = 쉼」으로 봐, Claude의 폴더·파일 꼴이 바뀌면 조용히 쉼으로 떨어졌다. Claude 판별은 코어가 화면으로 읽은 앱 이름(`status.app`, 실측 `claude-code`)이고, 이름이 바뀐 판도 `claude`가 들면 Claude로 본다.
    - 세션 자리: Claude 자신의 규칙 `<설정 집>/sessions/<pid>.json`(설정 집 = `CLAUDE_CONFIG_DIR` 또는 `~/.claude`)은 macOS·리눅스 같은 코드다(Claude 2.1.332 바이너리 — `join(<설정 집>, "sessions")`). 리눅스 워커에서 Claude를 띄우면 같은 자리에 생긴다. `CLAUDE_CONFIG_DIR`로 다른 집에 띄운 Claude는 그 자리를 못 찾아 모름이다(닫지 않는 쪽 — R3에 닫힘).
- 터미널 역할 4갈래(2026-12-09 ht-sweep-peer-role-cleanup, `cmd/hc-sweep/judge.go` `roleOf`): `judge`는 터미널마다 역할을 한 곳에서 서로 배타적으로 가르고, 보호 관문과 규칙이 모두 그 역할만 본다. 옛 판은 동료 규칙(`peerRule`)과 worker 판정(`isWorker` — `parent` 있음·`hc-lane=1`)이 따로 놀아, 동료 규칙 밖으로 넘긴 원격 동료를 실제 hc가 적는 `parent` 칸(`hc run`을 부른 터미널) 때문에 worker로 보고 R3(6시간) 대신 R2(쉰 지 `sweep_r2`)에 닫았다(감사 atps4rc-nii363 — 시험 대역에 `parent` 칸이 없어 놓쳤다).

  | 역할 | 가르는 기준 | 규칙(보호 관문 다음) |
  |---|---|---|
  | `rolePeerLocal` 이 기계 주인 동료 | 라벨 `hc-peer=1` + 주인 칸 있음 + 주인이 이 기계 | 주인이 살았거나 모르면 남김, 고아면 R2 문턱(작업 트리를 보지 않음) |
  | `rolePeerRemote` 원격 동료 | 라벨 `hc-peer=1` + (주인이 다른 기계·`?`·이 기계 이름 모름, 또는 주인 칸 없음) | 작업 트리 → R3만(R1·R2 없음) |
  | `roleWorker` worker·레인 | 동료가 아니고 `parent` 있음 또는 라벨 `hc-lane=1`, 또는 아래 「지휘 옆 worker 입증」 | R1 없음 → 작업 트리 → (입증 못 한 읽기 사본이면 남김) → R2 → R3 |
  | `rolePlain` 일반 | 그 밖 | R1 → 작업 트리 → 분리·깨끗한 작업 트리면 R2 → R3 |

  - 동료는 `parent`·`hc-lane` 라벨과 상관없이 동료 갈래다. 사람이 연 칸(`where`) 보호는 일반 갈래에만 먹는다 — worker·동료의 `where` 라벨은 herdr-balance가 붙인 자리일 뿐이다. 끝난 keep 셸(착지한 레인의 대체 셸)은 worker 갈래에만 있다.
  - 쓸기 한 바퀴(`terminals.go`)가 레인 착지 정리(`landedClean` → 닫은 뒤 `hc-lane clean`)와 R2 재료(`git cherry`·화면 끝)를 모으는 것도 같은 판정(`isWorker` = worker 갈래)이라, 동료의 작업 트리(리드 것)는 레인 착지 정리 길을 타지 않는다.
- 지휘 옆 worker 입증(2026-12-12 ht-done-sweep-1212, `cmd/hc-sweep/balanced.go`): 지휘가 `hc run --bg --name <이름> -- <에이전트> … "<첫 지시>"`로 띄우고 `herdr-balance --add`로 옆에 붙인 worker는 `parent`도 `hc-lane` 라벨도 없고 `where`가 있어 「사람이 연 칸」으로 영영 남았다(맥 실측: done 30분 넘은 명명 worker 여섯이 같은 까닭으로 남음).
  `where` 있는 일반 칸이 아래를 모두 갖추면 worker 갈래로 보고 worker 규칙·보호(작업 트리·착지 전 커밋·화면 배경 실행·쉼 판정·keep 목록·닫기 직전 재확인 `sameRun`)를 그대로 받는다. 하나라도 아니거나 모르면 지금처럼 `보호: 사람이 연 칸(where) — worker 입증 못 함: <까닭>`으로 남는다.
  - 명령으로 띄운 에이전트: 이름 있음, 셸 칸 아님, `status.app` 있음, 상태 `done`, `turn` ≥ 1, 그리고 argv가 셸 칸이 아니고 마지막 인자가 첫 작업 글(옵션 아님·빈칸 든 글 — `hc get`이 주는 argv에서 hc-sweep이 버리기 전에 본다, `taskArg`). 사람이 인자 없이 연 에이전트 창(`hc run --name x -- claude`)·셸에서 손으로 띄운 에이전트는 여기서 걸린다.
  - herdr-balance 기록: 그 칸의 지금 탭 라벨 `herdr.tab`의 상태 파일 `~/.local/state/herdr-balance/<탭>.json`(주소 글 배열)에 주소가 있고, 그 파일이 이 터미널이 뜬 뒤 쓰였고(주소 재사용·옛 기록 거름), 맞추는 중(`<탭>.pending.json`)이 아니다. 배열은 그 탭의 이름 있는 칸(지휘 빼고) 모두라 사람이 이름 붙인 칸도 들 수 있어 배열만으로는 입증이 아니다.
  - 지금 탭: `hc ls --label herdr.tab=<탭>`에 이 칸이 live로 있고(탭을 옮겼으면 없음), 배열 밖 이 기계 에이전트(지휘)가 함께 있다.
  - 지휘가 아님: 이 기계 live 터미널 가운데 `parent`가 이 주소인 것(열린 자식)이 없고, hc-lane 사건(`events.tsv`)의 지휘 칸에 이 실행(`<주소>@<created_ms>`)이나 받는 쪽(`--to`)에 이 주소가 없고, 쓸기를 부른 터미널(`HC_TERMINAL_ID`)이 아니다.
  - 바퀴 안 조회 재사용: 이 입증의 `hc ls`·`hc ls --label`·`hc get`은 한 바퀴에 명령마다 한 번만 부른다(`memoRunner` — `--rest` 여러 주소와 같은 실행기). 닫기 직전 재확인은 이것을 쓰지 않는다.
  - 시험: `cmd/hc-sweep/balanced_test.go`(입증·음성 30가지·`taskArg`·judge R2), `tests/util/hcsweepbalanced_test.go`(CLI 경로: 닫힘, 남김 까닭 12가지, 배경 실행·keep 목록, worker 둘일 때 조회 한 번씩).
- 고아 동료(2026-12-09 ht-group-lead-hardening, `cmd/hc-sweep/peer_reap.go` `peerRule`): `hc-lane peer spawn`·MCP `peer_spawn`이 띄운 동료 터미널(라벨 `hc-peer=1`·`hc-peer-owner=<띄운 터미널>`)은 리드의 작업 트리에서 돌아 「작업 트리 남음」으로 끝없이 남았다. 동료 규칙은 보호 관문(live·idle·done·이름·keep 목록·셸 칸) 다음, R1과 작업 트리 검사 앞에서 동료 갈래에만 판정한다.
  - 이 기계 주인 동료: 주인 칸이 이번 `hc ls`에 살아 있으면 — 주소 그대로나 기계 접두(`기계/`)를 뗀 끝 칸, hc가 기록한 `parent`도 같이 본다, 상태 칸이 `finished`가 아니면 살아 있음 — 어떤 규칙으로도 닫지 않는다(`보호: 동료 주인 <주인> 살아 있음`). 목록에 그 동료 자신도 없으면 목록을 못 믿어 모름이고, 이때도 닫지 않는다(`보호: 동료 주인 <주인> 살았는지 모름(hc ls에 자기도 없음)`).
  - 주인이 없으면 쉰 지 R2 문턱(`sweep_r2`, 0 이하면 10분)이 지나야 R2다. 그 전에는 `고아 동료(주인 <주인> 없음), 쉰 지 n분(R2 m분 전)`으로 남긴다. working·blocked는 보호 관문에서 이미 남는다.
  - 다른 기계에서 `--on`으로 띄운 동료의 주인 칸은 `<띄운 기계>/<tN>`이다(감사 atprtzs-bvpvw2 M1 — 접두가 없으면 이 기계 목록에서 주인을 못 찾아 살아 있는 리드의 동료를 고아로 닫았다). 그 기계가 이 기계(`toolcfg.Self` — NAS 단계와 같은 hc 기계 이름)면 접두를 떼고 위처럼 견준다. 접두 없는 주인 칸은 같은 기계 동료로 본다(옛 꼴 그대로).
  - 원격 동료(다른 기계·`?`(띄운 쪽이 자기 이름을 모름)·이 기계 이름 모름, 그리고 주인 칸 없이 띄운 동료): 이 기계 목록으로는 주인 생사를 영영 모르니 R2로 닫지 않는다. 작업 트리 안이면 `작업 트리 남음`으로 남기고, 작업 트리 밖이면 R3(`sweep_r3`, 6시간) 문턱 전에는 `보호: 원격 동료(주인 <주인> 생사 모름), 쉰 지 n분(R3 6시간 전)`(주인 칸이 없으면 주인 `-`)으로 남기다가 지나면 R3로 닫는다(결함 c18edfcc8d15 — 이를 모름 보호로 묶었을 때는 주인이 사라져도 영원히 안 닫혀 옛 판보다 나빴다).
  - 닫기는 다른 규칙처럼 `settle`(쉼 판정) → `closeTerm` 한 길이다. 동료를 닫아도 레인 착지 정리(`hc-lane clean`)는 하지 않는다(그 폴더는 리드 것).
  - 시험: `cmd/hc-sweep/peer_reap_test.go`(`peerGet` 대역은 실제 hc get처럼 `parent` 칸을 싣는다) — `TestPeerRemoteParentRole`(원격 동료 31분 남김·400분 R3·작업 트리 안 남김·주인 칸 없음), `TestPeerRoleIgnoresParentAndWhere`(4갈래·`where`), `TestPeerRemoteOwner`·`TestPeerOrphanReaped`·`TestPeerOwnerAliveKept`·`TestPeerOrphanWorkingOrFreshKept`·`TestPeerUntrustedListKept`.
- 닫는 길은 하나다: 모든 규칙(R1·R2·R3, 고아 동료, 착지·제출·주차한 레인 교착 풀기, 분리·깨끗한 작업 트리, 끝난 keep 셸)은 `judge`에서 나오고, `settle`(judge + quiet)이 낸 쉼 판정을 받아야 `closeTerm`이 hc kill을 한다(쉼이 아닌 판정·0값은 거절). `TestEveryCloseGoesThroughSettle`이 hc kill은 closeTerm에만, closeTerm은 settle 뒤에만 있는지 본다.
- 기록: 쉼 판정으로 남긴 터미널은 실제 쓸기에서 `남김: <주소> <이름> — 안에서 일이 도는 중(<신호>)` 또는 `— 쉼 모름(<까닭>)` 한 줄을 찍고 `~/.claude-tasks/closed.log`에 「남김(안에서 일이 도는 중)」·「남김(쉼 모름)」을 적는다 — 같은 주소·이름·세션·종류는 한 번만(바퀴마다 되풀이하지 않음).
- `--dry-run`은 판정과 까닭만 찍고 closed.log에 쓰지 않는다.
- 닫지 않은 터미널의 작업 임시 폴더는 그대로다(작업 임시 지우기는 닫힘을 따른다 — [작업별 임시 폴더](job-tmp.md)).
- 쓸기 순서가 늦어져도(한참 안 돌다 돎) 그 사이를 쉼으로 세지 않는다 — 신호가 파일 수정 시각이라 상태를 들고 다니지 않는다.
- 바퀴 시간: 규칙이 나온 후보에만 본다(ps 한 번·기록 폴더 훑기, r3 안에 바뀐 하위 에이전트마다 자기 기록 끝 64KB, 임시 뿌리 훑기와 r3 안에 바뀐 배경 작업 파일마다 끝 64바이트, 남길 때 closed.log 한 번). 실측(대화 기록 폴더 559개): 후보 하나 있는 dry-run 0.91~0.97초(옛 판) → 0.94~0.96초. 배경 작업 보기(임시 뿌리 폴더 37개·그 세션 파일 12개): 후보 하나에 0.12ms(quiet 전체 17ms), 후보 없는 dry-run 0.25~0.67초 → 0.25~0.60초.
- 끄는 법: 손잡이·스위치는 두지 않았다. 되돌리려면 이 변경 커밋을 되돌린다(`git revert`).
- 대기열의 판정·표시도 이 판정을 쓴다 — 아래 「턴 끝과 쉼」.

## agy(Antigravity CLI) (ht-group-lead-hardening, 2026-12-09)

- 일: 옛 판은 agy 터미널을 Claude가 아닌 CLI로 보고 늘 쉼이라, 턴 끝(done)인데 하위 에이전트(`invoke_subagent`)·배경 명령·타이머가 도는 agy 레인도 R2가 닫을 수 있었다. agy가 주력이 되어 Claude와 같은 「정말 쉬는가」를 agy 자료로 본다(`internal/rest/agy.go` — `status.app`에 `antigravity`나 `agy`가 들면 Claude 길 대신 이 길, 판 확인은 Claude 판 묶음 몫이라 건너뜀).
- 재료(2026-12-09 실측 구조, 자료 폴더 `~/.gemini/antigravity-cli` — 시험은 `rest.AgyDir`로 바꾼다):
  - 그 터미널 pid와 자손(ps 한 번)이 연 파일에서 `presence/<대화 id>.lock`·`conversations/<대화 id>.db`의 대화 id를 찾는다. 연 파일은 그 pid들만 읽는다 — 리눅스 `/proc/<pid>/fd`, 맥 `lsof -p <pid,…>`(상한 30초). 한 기계에 agy 레인이 여럿이라 내 프로세스 전체의 열린 경로로는 어느 대화가 그 터미널 것인지 못 가른다.
  - `conversation_summaries.db`(SQLite WAL)를 시스템 `sqlite3` CLI로 읽기 전용(`-readonly`, `.timeout 1000`, 상한 5초) 한 번: 그 대화와 모든 자손(`WITH RECURSIVE` — `conversation_parents(conversation_id, parent_id)`·`conversation_summaries.parent_conversation_id` 두 길, 깊이 32까지)의 `status`·`not_fully_idle`·`killed`·`last_modified_time`.
- 판정 순서:
  1. 그 대화가 `CASCADE_RUN_STATUS_RUNNING` → 활동 「agy 대화 진행 중」, `not_fully_idle` 1 → 「agy 배경 작업·타이머 진행 중」(둘 다면 둘 다 적는다).
  2. 자손 대화 가운데 RUNNING이거나 `not_fully_idle` 1인 것(`killed` 1은 빼고) → 「agy 하위 에이전트 N개 도는 중」.
  3. 그 대화·자손의 `brain/<id>/.system_generated/tasks/*.log` 가운데 살아 있는 프로세스가 쥔 것(Claude 배경 작업과 같은 쥠 검사 — 후보가 있을 때만 lsof 한 번) → 「agy 배경 명령 N개 도는 중」. 1·2로 이미 활동이어도 센다(멈춤 감지가 「진행만」인지 가른다 — `rest.AgyBackground`).
  4. 활동이 없고 그 대화가 `CASCADE_RUN_STATUS_IDLE`·`not_fully_idle` 0 → 쉼. 마지막 활동은 그 대화·자손의 `last_modified_time`(초·ms·µs·ns는 크기로, 날짜 글은 RFC 3339 — 맥 실측 꼴 `2026-12-09 09:21:22.598464+00:00`처럼 날짜와 시각 사이가 공백이어도)·`conversations/<id>.db`와 `<id>.db-wal`(WAL은 체크포인트 전까지 `-wal`만 바뀐다)·배경 로그의 가장 늦은 시각.
  5. 모름(모두 곧 풀리는 모름 `WhyUnread` 계열 — 닫지 않고 미룬다, R3 상한은 그대로): 자료 폴더·DB 없음, 그 터미널이 연 대화 없음(agy가 끝났거나 아직 안 뜸), 연 파일을 못 읽음, sqlite3 없음·실패·시간 넘김·스키마 다름(칸·표 없음), 요약에 그 대화 없음, 모르는 상태 값(「agy 대화 상태 못 읽음(<값>)」), 배경 로그를 쥔 프로세스를 못 읽음.
- 받아들인 한계: 씨앗 대화끼리 부모·자식이면 부모 쪽을 그 터미널 대화로 본다(agy 안에서 다른 agy를 띄운 꼴). 대화 요약은 agy가 적는 값이라 agy가 RUNNING인 채 죽으면 그 대화가 남은 동안 활동으로 읽힌다(R3 상한).
- 시험 `internal/rest/agy_test.go`(가짜 DB를 시험 안에서 sqlite3로 만든다 — 없으면 건너뜀), `cmd/hc-sweep/multiagent_test.go`(agy DB 없음 = 모름이라 R2로 안 닫음).

## 한 문: 닫거나 손을 뗀 것으로 치는 길 모두 (ht-rest-one-gate, 2026-11-28)

- 일: hc-sweep을 두 번 고친 뒤에도 같은 믿음(「hc 상태 done·idle = 끝났다」)으로 터미널을 닫거나 레인이 손을 뗀 것으로 치는 곳이 여섯 더 있었다(아래 표). 곳마다 검사를 복사하지 않고 판정을 공용 꾸러미 `internal/rest` 한 곳으로 옮겨 모두가 그것을 거친다(단일 관문 + 모르면 하지 않음).
- 이 실측은 판 하나(위)의 것이다 — 세션의 판 묶음이 실물 점검을 통과하지 않았으면 이 판정은 모름이다(판이 바뀌면 같은 대조를 진짜 세션에 다시 돌린다, [상대 판 확인](upstream.md)). 다만 판 확인 전에도 파일은 읽어 활동이 보이면 활동이다(2026-12-03 ht-rest-one-door, 조사 J-12 — 모르는 것은 그 판의 「쉼」 쪽 관례뿐이고, 활동 증거를 버리면 R3·대기열 자리 셈이 일하는 터미널을 쉼으로 쳤다). 쉼·모름이면 지금처럼 판 보류의 모름이다.
- 판정은 그 터미널이 있는 기계에서만 된다(그 기계의 `~/.claude`·임시 뿌리). 그래서 다른 도구·다른 기계는 **묻는다**: `hc-sweep --rest <주소>`(읽기만, 쓸기 잠금과 따로)가 이 기계 터미널 하나의 판정을 한 줄로 찍는다 — `REST<탭>quiet|busy|unknown<탭><세션 id|-><탭><까닭|-><탭>end`(종료 0, `hc get` 실패도 모름 줄). r3은 그 기계의 `sweep_r3`.
  - 부르는 쪽은 `rest.Ask`: 주소에 다른 기계 접두(`기계/tN`)가 있으면 `hc exec --on <기계> --timeout 60 -- hc-sweep --rest tN`, 없거나 이 기계면 바로 `hc-sweep --rest tN`(hc-job-server는 `HC_JOB_HC` 곁의 hc-sweep — launchd PATH에 기대지 않는다).
  - 마지막 REST 줄 하나만 읽는다(경고 줄이 섞여도 된다). 종료 ≠ 0(옛 판 hc-sweep은 `--rest`를 몰라 종료 2·연결 안 됨·시간 넘김)·줄 없음·칸 수가 다름·끝 칸 `end` 없음(잘림)·모르는 상태는 모두 **모름**이다 — 배포 사이(지휘 기계가 먼저 새 판, 워커가 몇 분 뒤) 옛 판 워커는 늘 모름으로 읽혀 기다렸다가, 새 판이 되면 다음 바퀴에 그대로 닫힌다.
  - 묻기는 닫거나 제출하려는 그 터미널 하나에만, 앞의 싼 검사(이름·실행·상태·마지막 보고)를 다 지난 뒤에만 한다 — 바퀴마다 다 묻지 않는다.
- 조치별 규칙:

  | 자리 | 조치 | 활동 | 모름 | 모름의 상한 |
  |---|---|---|---|---|
  | hc-sweep `settle` | R1·R2·R3 닫기 | 안 닫음 | R3만 닫음 | `sweep_r3`(지금 그대로) |
  | hc-fill `endClose`(주차·반송 닫기 — 닫으면 `endLater`가 그 작업 트리를 그 기계 `hc-sweep --later`로 넘긴다, 2026-12-03 ht-stop-first-gaps) | 레인 터미널 닫기 | 안 닫음, 「… 남김: 안에서 일이 도는 중(…)」, 다음 바퀴 | 안 닫음, 다음 바퀴 | 그 기계의 hc-sweep이 나중에 닫는다 |
  | hc-fill `aCloseTerm`(감사 터미널, 수거 뒤·판정 넘긴 뒤) | 감사 터미널 닫기 | 안 닫음, 「감사 터미널 남김 …」 | 같음 | 지금 상한 그대로: `audit_close`바퀴 · 수거 뒤 「정리 필요」 한 번 |
  | hc-lane clean `auditCloseBusy`(hc-sweep이 레인 터미널을 닫은 뒤 그 실행을 넘겨 부른 바깥 clean — 2026-12-02부터) | 끝난 감사 터미널 닫기 | 안 닫음, 「끝난 감사 터미널 <주소> 남김 — …」, termGate가 지금처럼 멈춤 | 같음 | 지금처럼 clean 멈춤 → hc-fill 바퀴·hc-sweep |
  | hc-fill `oaFinish`·`oaClose`(운영 에이전트) | 턴 끝남으로 치기 · 닫기 | 끝으로 안 침 · 안 닫고 다음 띄우기 직전에 다시 | 같음 | `ops_agent_timeout`(시간 넘김이면 끝 — 그래도 닫기는 쉼일 때만) |
  | hc-job-server `step` | 멈춘 루프 끄고 다시 띄움 | 안 끔(까닭은 바뀔 때만 한 줄) | `HC_JOB_STALE`의 네 배(기본 6시간 — hc-sweep R3 기본과 같다) 넘게 그대로일 때만 끔 | 그 네 배 |
  | hc-fill `aAutoSubmit` | 대기열이 레인 대신 제출 | 안 제출, 판정은 턴 중일 때처럼 전달(깨우기 간격 그대로 — 레인이 스스로 받는다), 글 끝에 「대기열이 대신 제출하지 않았다: 레인 터미널 안에서 일이 도는 중(…)」 | 같음(까닭 「쉼 모름(…)」) | 깨우기(지금 흐름) |

  - 쉼이면 모두 지금 동작 그대로다. 활동이 r3 넘게 그대로면 판정이 쉼으로 바꾼다(끝없이 남지 않는다).
  - 자동 제출만 활동을 모름과 같게 친다(2026-11-28 ht-autosubmit-busy-wake — 감사를 통과한 done 레인에 잊힌 기다림 셸 넷이 돌아 「제출 미룸」만 18바퀴, 지휘가 손으로 깨웠다): 닫기와 달리 전달은 레인에서 아무것도 거두지 않고, 배경 작업이 아직 필요한지는 그 레인만 안다. 전달 뒤 쉼이 되면 레인이 아직 받지 않았을 때만 대기열이 제출한다(수거 표시는 먼저 만든 쪽만 이긴다).
  - `hc-sweep --rest`에 다른 기계 주소(`기계/tN`)를 주면 이 기계 자료로 판정하지 않고 모름(「다른 기계 주소 — …」)이다 — 사람이 손으로 물을 때는 그 기계에서 `hc exec --on <기계> -- hc-sweep --rest <tN>`.
  - hc-job-server는 묻기 자식의 PATH 앞에 `HC_JOB_HC` 폴더를 둔다 — `--rest`가 안에서 `hc`를 PATH 이름으로 부르는데 launchd PATH에는 `~/.local/bin`이 없을 수 있다(감사 atp7a3w M1, 없으면 늘 「hc get 실패」 모름이라 멈춘 루프가 6시간 뒤에야 꺼졌다).
- 문을 건너뛰지 못하게: `internal/rest` `TestEveryKillGoesThroughGate`가 저장소 모든 도구(`cmd/*/*.go`)에서 `hc kill`과 대기열 제출(`asubRun`)이 같은 함수 안에서 `rest.Ask` 뒤에만 있는지 본다. 판정 없이 닫아도 되는 것은 그 시험의 목록뿐이다(까닭 한 줄씩): hc-sweep `closeTerm`(settle이 낸 쉼만 받음 — `TestEveryCloseGoesThroughSettle`), hc-fill `reviveShellClose`(재시동 뒤 셸만 남은 빈 셸), 병합기 `termKill`(추측 검증 일꾼 터미널 — 에이전트 아님), 실물 점검 `probeKill`(점검이 스스로 띄운 점검용 세션 — 본 세션과 폴더 믿음 장면 세션, [상대 판 확인](upstream.md)).
- 되돌리기: 이 변경 커밋을 되돌린다(`git revert`). 손잡이·스위치는 두지 않았다.

## 턴 끝과 쉼: 대기열의 판정도 한 문 (ht-rest-one-door, 2026-12-03)

- 일: 닫기는 위 문을 거치는데 대기열의 판정 여럿은 hc 상태(done·idle) 하나로 「쉼」이라 믿었다(조사 2026-12-03 「뿌리 나」 — J-2·J-7·J-8·J-12·S-1·S-9). 쉼 판정을 세 번 고친 뒤라(busy-idle·busy-tasks·리눅스 뿌리) 곳마다 덧대지 않고 낱말과 문을 하나로 했다(사용자 승인 「진행 (추천)」).
- 낱말: hc 상태 done·idle은 **턴 끝**(주 대화의 턴이 끝남)이다. **쉼**은 이 문서의 판정(`internal/rest`)이 「안에서 도는 일 없음」이라 답했을 때만 쓴다. 판정은 셋 — 일함 / 쉼 / 모름.
- 바퀴의 문(`cmd/hc-fill/restdoor.go`): `hc-fill run` 바퀴가 감사보다 먼저(`restTick`) 대기열 주소의 턴 끝 터미널을 **기계마다 hc exec 한 번**에 묻는다(`rest.AskMany` → `hc-sweep --rest t1 t2 …`, 답은 터미널마다 `RESTOF<탭>tN<탭>` + 위 한 줄 꼴. 터미널이 하나인 기계는 옛 꼴 그대로라 옛 판 hc-sweep도 답한다 — 둘 이상이면 옛 판은 사용 오류라 모두 모름). 그 기계 hc-sweep은 ps·열린 경로 읽기를 그 실행에 한 번만 한다. 같은 바퀴의 판정은 모두 그 값(`restOf`·`lull`·`moving`)을 읽고, 바퀴가 안 물은 터미널만 그 자리에서 하나 묻는다(한 실행에 한 터미널 한 번).
- 바퀴 밖(상태 한 장·status·웹)은 묻지 않고 바퀴가 적은 `<DATA>/rest.tsv`(주소·이름·턴 끝 상태·판정·까닭·때)를 읽는다(`restLast`). 그 주소·이름 줄이 없으면 「쉼 모름(바퀴 확인 전)」(턴이 지난 바퀴 뒤에 끝남 — 조사 S-1의 완료 직후 거짓 「끝났는데 보고 없음」), 기록이 10분 넘게 묵었으면 모름.
- 모름은 둘로 가른다(`restSettle` — 감사 atpg0ux 중간 1: 기한 없는 미룸은 옛 판·틀린 판 세션의 턴 끝 레인이 자리를 영구히 쥐고 멈춤 알림을 영구히 껐다):
  - 곧 풀리는 모름 — 판 실물 점검 전(`PendingWhy`)·바퀴 확인 전·묻기 실패·답 없음·잘림(옛 판 hc-sweep 포함)·연결 안 됨·hc get·ps·파일 읽기 실패: 아래 표의 「모름」대로 미룬다. 갈래는 판정 꾸러미가 정한다(`rest.Verdict.Passing` — 까닭 글은 `internal/rest`의 상수 `WhyAsk`·`WhyHcGet`·`WhyPS`·`WhyUnread`로 짓고 같은 상수로 가른다, 감사 atpg2s5 낮음 2). hc-fill은 그것에 자기가 지은 모름(바퀴 확인 전·연결 안 됨·기록 묵음)만 더하고, hc-lane 「멈춤 쉼」(`resting`)도 같은 갈래로 곧 풀리는 모름을 `wait_busy_max`까지 미룬다. 다만 그 모름이 60분(`restUnknownMax`) 넘게 이어지면 판정은 옛 동작(턴 끝 = 쉼)으로 친다 — 시작 때는 `rest.tsv` 7칸(`since`)에 바퀴마다 이어 적고, 모름이 풀리면 지운다. 끊긴 기계의 턴 끝도 묻지 않고 「연결 안 됨」 모름으로 줄을 적어(`restOffline`), 한 바퀴 끊겼다 이어져도 시계가 처음부터 다시 가지 않는다(감사 atpg2s5 낮음 3).
  - 안 풀리는 모름 — 설치본과 다른 옛 판 「이 판은 잴 수 없음」·「이 판은 실물 점검에서 틀림」·판 모름·Claude인데 세션 자료 없음·앱 모름 등(그 세션이 끝나거나 새 판이 올 때까지 안 풀림): 판정은 바로 옛 동작(턴 끝 = 쉼).
  - 쉼으로 친 모름은 까닭을 남긴다 — 단계 글 「턴 끝(done) — 보고 없음 · 쉼 모름(<까닭>) — 턴 끝을 쉼으로 침」, 자리 셈 줄 「…, 쉼 → 안 셈 (쉼 모름(…) …)」.
  - 바퀴 안에서 연결 안 된 기계의 터미널은 묻지 않고 「연결 안 됨(<기계>) — 묻지 않음」(곧 풀리는 모름, 감사 atpg0ux 낮음 2).
- 판정별(쉼이면 모두 지금 동작 그대로):

  | 자리 | 일함(턴 끝 + 안에서 일이 돎) | 모름 |
  |---|---|---|
  | 자리 셈 `countSeats`(`run.go`) | 셈(사용자 결정 12-03 — 11-27 「일하는 것만 센다」의 「일」에 배경 일) | 셈(비우기 미룸) |
  | 쉬기 시작한 때 `held.tsv`(쉰 앞 레인 「쉰 지 n분」 — `overlap2.go predState`) | 안 셈 | 안 셈 |
  | 감사 「판정 없음」 세기(`audit2.go aQueued`) | 아직 감사 중 — 세지 않음(수를 0으로) | 그 바퀴 미룸(수 그대로) |
  | 새 완료의 지난 감사 「아직 돈다」(`aOpen`) | 아직 돈다(미룸) | 미룸 |
  | 판정 미수거(`audit2.go`, ACKMAX분) | 움직이는 레인 — 지휘로 안 넘김(새 커밋이면 「다시 감사 기다림」) | 그 바퀴 미룸 |
  | 완료 뒤 멈춤(`stall.go`, 조사 J-8) | 알리지 않음(working도 움직임) | 미룸 |
  | 반송 주인 「손 놓음」(`reland_wait.go relandRun`) | 일함 | 모름(거두지 않음) |
  | 끝났는데 보고 없음(상태 단계 글·손댈 것 `lane-done`·`nudge`) | 단계 「배경 일 기다림(done · 까닭)」, 깨우지 않음 | 단계 「턴 끝(done) — 쉼 모름(…)」, 깨우지 않음 |
  | hc-lane watch 「멈춤 쉼」(`cmd/hc-lane/stopped.go`, 조사 S-9) | 알리지 않음(`wait_busy_max` 30분과 상관없이) | 옛 화면·프로세스 검사로 `wait_busy_max`까지 미룸 |

  - 단계 글: 턴 끝 레인을 「작업 중(done)」이라 부르지 않는다 — 쉼이면 「턴 끝(done) — 보고 없음」(손댈 것 `lane-done`은 이 글만 본다), 활동이면 「배경 일 기다림(done · <까닭>)」, 모름이면 「턴 끝(done) — 쉼 모름(<까닭>)」. 막힘에 답한 뒤 턴 끝이면 「턴 끝 · 막힘에 … — 레인이 아직 안 움직임」. 끝난 줄 터미널의 `bg_cmd`는 활동의 까닭이다.
  - 화면 글 「N shell still running」(`hang.tsv` `b-live`)은 판정에 쓰지 않는다 — 에이전트 목록이 길면 화면에서 밀려 못 보고(위 실측), 배경 하위 에이전트·Monitor는 그 글이 없다. 멈춘 레인의 (b) 알림(셸이 소리 없이 죽음)은 [멈춘 레인](../hc-fill/hang.md) 그대로다.
  - 「같은 단계에 오래」(`lane-long`)는 검증 부하 관문에서 기다리는 레인(꼬리표 `verify_wait`)을 정상 기다림 `verify`로 본다(조사 J-7 — `stall.go laneWaitVerify`, 같은 단계가 `state_stage`분 넘은 일하는 레인에만 hc get 한 번). 검증 잠금(같은 기계의 다른 검증이 쥔 `verify.lock`)을 기다리는 레인도 같다 — 이 저장소 검증 본문(`tests/repo/verify` `verifyLock`)이 기다리는 동안 15초마다 꼬리표 `verify_lock=<시작>:<잰 때>`를 달고 끝나면 떼며, 단계 글은 「검증 잠금 대기(n분째)」(감사 atpg2s5 낮음 1). 다른 저장소의 검증 잠금은 그 저장소가 같은 꼬리표를 달아야 보인다.
- 쓸기 쉼 판정의 남은 한계(조사 J-12)를 같은 문 안에서: 판 확인 전에도 활동은 활동(위 판 확인 줄), 끝 표시 없는 배경 작업은 나이가 아니라 쥔 프로세스로(위 세는 것). 그대로 둔 것: R3의 모름은 닫는다(끝없이 남지 않게 — 판 보류는 점검이 안 돌면 안 풀린다), r3 넘게 조용한 하위 에이전트는 죽은 것(쥠처럼 물을 운영체제 사실이 없다), Claude가 아닌 CLI·셸은 신호 없음(쉼 — 세션 자료가 없다, 화면은 신호가 못 된다), 끝난 keep 셸 판정(`judge.go keepShellIdle` — 전경이 셸이고 자신).
- 시험: `cmd/hc-fill/restdoor_test.go`(`TestRestDoor*` — 바퀴당 기계마다 한 번·자리 셈·판정 없음·미수거·반송 주인·완료 뒤 멈춤·nudge·단계 글), `restdoor_settle_test.go`(모름 가르기·60분 상한·안 풀리는 모름에서 다섯 판정이 옛 동작·끊긴 기계 안 물음), `cmd/hc-lane/stoppedrest_test.go`, `internal/rest/many_test.go`(여럿 묻기·판 보류 중 활동), `rest_test.go`·`cmd/hc-sweep/rest_test.go`(r3 넘은 쥔 미완).
- 되돌리기: 이 변경 커밋을 되돌린다(`git revert`). 손잡이·스위치는 두지 않았다.
