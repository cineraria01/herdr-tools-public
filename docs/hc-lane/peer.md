# hc-lane peer: 타사 에이전트 버스

- 지휘 에이전트(Claude·Codex·Antigravity·Grok·Cursor 어느 것이든)가 다른 회사 에이전트를 불러 묻고·띄우고·양방향으로 주고받는 길이다(2026-12-07 사용자 승인 — 같은 회사 모델에만 갇히지 않게).
- 새 바이너리 없이 모든 기계에 깔린 `hc-lane`의 하위 명령이고, 코드는 `cmd/hc-lane/peer*.go`다.
- 종류는 `claude`·`codex`·`agy`·`grok`·`cursor` 다섯이고, 다른 이름 `claude-code`·`antigravity`·`teambuild`·`cursor-agent`도 받는다(`internal/workermac` `AgentNorm` 한 곳).
- 부르는 길은 계정 풀 래퍼다. 종류마다 어느 래퍼인지는 개인 설정 `peer.pool_<종류>`, 없으면 `worker.proxy` 목록에서 실행 낱말이 그 종류로 읽히는 첫 래퍼다(`workermac.AgentKind` — 풀 이름은 개인 값이라 코드에 적지 않는다). 모르면 `missing`.

## 상태 (`hc-lane peer status [--on <기계>] [--json]`)

- 풀마다 `<풀> status --json`을 함께 재어 `ok`(쓸 계정 있음)·`empty`(쓸 계정 0)·`down`(멈춤·판독 불가·20초 넘김)·`missing`(래퍼 없음)과 쓸 계정 수, CLI가 PATH에 있는지를 보인다.
- 판독은 hc-fill 배치와 같은 `workermac.PoolUsable`이다.
- 떠 있는 동료 터미널(라벨 `hc-peer=1`)을 주소·이름·종류·상태·`turn`·소유 지휘(`hc-peer-owner`)로 함께 보인다(`hc ls --label hc-peer=1`, 연결된 기계 포함).
- `--on <기계>`는 그 기계의 `hc-lane peer status`를 `hc exec --on`으로 부른다.

## 한 번 묻기·이어 묻기 (`hc-lane peer ask`)

- `hc-lane peer ask --agent <종류> [--model] [--effort] [--cwd] [--session <이름>] [--on <기계>] [--timeout <초, 기본 300>] [--allow-write] [--file <파일>] [<질문…>]` — 인자·`--file`이 없으면 표준 입력이 질문이다.
- 질문 앞에 동료 머리말(한국어로 핵심·근거만, `hc-lane peer`를 다시 부르지 않음)을 붙이고, `--allow-write`가 없으면 「파일을 수정하거나 커밋하지 말고 읽기·분석만」도 붙인다.
- 표준 출력에는 답 본문만 찍는다.
- 실행 꼴(풀 래퍼 `run --` 뒤): claude `-p --output-format json --dangerously-skip-permissions [--model] [--effort] [--resume <ID>]`(결과 JSON의 `result`·`session_id`).
- codex `[-c model_reasoning_effort=<추론>] exec --skip-git-repo-check [-s read-only] [-m] [-C] --json -`(질문은 표준 입력, 사건 줄의 `thread_id`와 마지막 `agent_message`), 이어 묻기는 `exec resume … <ID> -`(샌드박스는 `-c sandbox_mode="read-only"`).
- agy `--dangerously-skip-permissions --disable-slash-commands -p <질문> [--model] [--effort] [--conversation <ID>]`, grok `--always-approve -p <질문> [--cwd] [-r <ID>]`, cursor `-p <질문> --output-format text --yolo --trust [--model]`.
- 개인 설정 `peer.<종류>` 틀이 있으면 그것을 쓴다(`{prompt}`·`{model}`·`{effort}`·`{cwd}` 자리, `{prompt}`가 없으면 끝에 붙인다).
- `--session <이름>`은 `${XDG_STATE_HOME:-~/.local/state}/herdr-tools/peers/<이름>.json`(0600, 원자 쓰기)에 종류·네이티브 세션 ID·최근 6턴을 적는다.
- 다음 질문은 같은 종류의 네이티브 ID가 있으면 그것으로 재개하고, 없거나 다른 회사로 넘어가면 최근 3턴 요약을 질문 앞에 붙인다 — 어느 회사로든 토론을 이어 간다.
- 그 기계에서 요청한 풀이 `ok`가 아니면 실행하지 않고 까닭과 지금 `ok`인 다른 회사 목록을 오류로 알리고 종료 1이다.
- 재귀 막기: `HC_PEER_DEPTH`가 2 이상이면 거절하고, 자식에는 `HC_PEER_CALL=1`·`HC_PEER_DEPTH=<d+1>`을 준다.
- 자식 환경에서 부른 지휘 세션의 표식(이름이 `_SESSION_SUPERVISED`로 끝나는 풀 감독 표식·`CLAUDECODE`·`CLAUDE_PID`·`CLAUDE_CODE_*`)은 뺀다 — 동료는 다른 터미널에서 띄운 별개 실행이다(2026-12-07 실측: Claude 지휘 안에서 Claude 풀 래퍼 `run`이 「nested supervised Claude launch」 종료 75).
- `--on <기계>`는 그 기계의 `hc-lane peer ask`에 질문을 표준 입력으로 넘긴다(세션 파일도 그 기계에 남는다).
- 위임 임대(2026-12-09 ht-group-lead-hardening, `peerowner.go`): `--allow-write` 자식에만 리드 표식 `HC_PEER_OWNER_PID`·`HC_PEER_OWNER_START`(`LC_ALL=C TZ=UTC ps -o lstart=`)·`HC_PEER_OWNER_TERM`(`HC_TERMINAL_ID`)을 준다. 편집 가드가 그 동료의 임대에 리드를 적어, 리드만 동료의 미커밋 작업물을 고치고 커밋한다(`docs/herdr-hooks/hooks.md` 「동료 위임 임대」).
  부른 쪽에 이미 표식이 있으면(동료 안에서 다시 부름) 덮지 않고 최상위 리드를 넘긴다. 없으면 이 프로세스의 조상을 16단까지 거슬러 처음 만나는 에이전트 — `CLAUDE_PID`, Claude 세션 등록부(`<설정>/sessions/<pid>.json`, MCP 서버에는 `CLAUDE_PID`가 없다), 실행 이름이 `claude`·`codex`·`agy`·`antigravity-cli`·`grok`·`cursor-agent`인 것 — 이고, 못 찾으면 주지 않는다(위임 없음 — 리드가 막힐 뿐 남의 파일이 풀리지는 않는다).
  읽기 전용 자식과 다른 기계(`--on`)에는 주지 않고, 부른 쪽 환경의 표식은 `peerChildEnv`가 뺀 뒤 쓰기 자식에만 다시 붙인다.

## 배경 동료 터미널 (`spawn`·`send`·`read`·`list`·`close`)

- `hc-lane peer spawn --agent <종류> [--name] [--cwd] [--on] [--allow-write] [-- <첫 지시>]`: `hc run --bg`로 띄우고 「주소<탭>이름」을 찍는다.
- 라벨은 `hc-peer=1`·`hc-peer-agent=<종류>`·`hc-peer-owner=$HC_TERMINAL_ID`(`--on`·MCP `machine`으로 다른 기계에 띄우면 `<이 기계>/$HC_TERMINAL_ID`, 이 기계 이름을 모르면 `?/$HC_TERMINAL_ID` — 그 기계의 hc-sweep이 고아로 오판하지 않게, [정말 쉬는가 「고아 동료」](../hc-sweep/busy-idle.md))이고, 실행은 개인 설정 `agent.<종류>`(`{task}`·`{brief}` 자리에 첫 지시)가 있으면 그것, 없으면 `<풀> run -- <첫 지시>`다.
- 첫 지시 앞에 ask와 같은 머리말(읽기 전용 안내 포함)을 붙인다.
- `--allow-write`이고 `--on`이 없으면 `env` 인자에 ask와 같은 리드 표식을 붙인다(`hc run`은 이 프로세스 환경을 물려주지 않는다).
- `send <주소|이름> [--file] [<글…>]`: `hc get`으로 받는 쪽이 살아 있고 에이전트가 있을 때만(`hcjson.SendTarget`) `hc send`.
- `read <주소|이름> [--lines 80] [--wait <초>] [--json]`: `--wait`면 `working`이 끝나거나 상한까지 기다린 뒤 상태(`state`·`status`·`turn`)와 화면 끝 줄.
  `send`·`spawn`으로 맡긴 일은 그 일이 끝날 때까지 기다린다(2026-12-12 ht-audit-fix-1212 L7 — 옛 판은 보낸 직후 아직 idle인 동료의 맡기기 전 화면을 답으로 줬다): `send`는 보내기 직전의 `turn`, `spawn`은 0(첫 지시는 띄울 때 인자로 넘어가 새 터미널의 turn 0에 맡긴 것 — 띄운 뒤 조회 때 이미 첫 턴이 끝났어도 그 값을 쓰지 않는다, 감사 1차)과 그 터미널 `created_ms`를 `…/herdr-tools/peers/pending/<주소>`에 기억하고, `read --wait`는 `turn`이 그보다 오르거나 `blocked`·`error`·끝남이 될 때까지 기다린 뒤 기억을 지운다. `turn`은 hc 스키마 `Terminal.turn` 「Goes up each time the status leaves `working`」(`hc schema`)이라, 맡긴 일로 working이 됐다가 떠나면 오른다. 한계: 일하는 중인 동료에게 `send`하면 그 앞 일이 working을 떠날 때도 올라 앞 일의 끝 화면을 줄 수 있다. 상한까지 idle·`turn` 그대로면 화면을 주지 않고 종료 1(「아직 시작하지 않았다 … 다시 read --wait」). 근거는 hc 문서 `hc --skill`의 `hc wait --children` 규칙(「A child with a sent launch task counts as working until its turn advances past delivery, or it reports done, blocked, error, or exits … Startup idle does not complete that task」)을 send에도 같은 판정으로 쓴 것이다 — `hc wait <t>`(한 터미널)는 문서상 「it stops working or exits」에 돌아오니 보낸 직후 idle이면 같은 경쟁이라 쓰지 않는다. `created_ms`가 다른 터미널(주소 재사용)·`turn`을 모르는 동료·`--wait` 없는 read는 옛 동작. MCP `peer_read`(`wait_sec`)도 같다.
- `list [--all] [--json]`: 기본은 이 지휘가 띄운 동료(지휘 밖이면 전체).
- `close <주소|이름>`: 라벨 `hc-peer=1`이 있는 살아 있는 터미널만 `hc kill` — 지휘·레인·서비스 터미널은 거절한다.

## MCP 서버 (`hc-lane peer mcp`)

- 표준 입출력 MCP 서버(JSON-RPC 2.0)이고, 다섯 회사 CLI 어느 것에든 MCP 서버 명령 `hc-lane peer mcp`로 붙인다.
- 들어오는 틀은 줄 하나에 JSON 하나(NDJSON)와 `Content-Length: N` 머리 둘 다 읽고, 요청마다 받은 틀 그대로 답한다.
- 표준 출력에는 응답만 쓴다.
- 메서드: `initialize`(`protocolVersion` 2025-06-18·2025-03-26·2024-11-05 가운데 받은 값, 아니면 첫 값), `notifications/initialized`(답 없음), `ping`, `tools/list`, `tools/call`.
- 도구 여섯: `peer_status`(`machine`), `peer_ask`(`agent`·`prompt` 필수, `session`·`cwd`·`model`·`effort`·`machine`·`timeout_sec`·`allow_write`), `peer_spawn`(`agent` 필수, `prompt`·`name`·`cwd`·`machine`·`allow_write`), `peer_send`(`target`·`message`), `peer_read`(`target`, `lines`·`wait_sec`), `peer_close`(`target` — `hc-peer=1` 확인).
- 도구 실패는 JSON-RPC 오류가 아니라 `isError: true` 결과로 까닭 글을 돌려준다(에이전트가 읽고 다른 회사를 고른다).

## 시험

- `cmd/hc-lane/peer_test.go`: 가짜 풀 래퍼 다섯과 가짜 `hc`로 status 판정, 다섯 어댑터 인자·응답 판독, `--session` 이어 묻기(claude 재개·회사 바꿈 맥락 첨부·codex `exec resume`), 깊이·풀 없음 거절, spawn·send·read·list·close 수명(라벨 없는 터미널 close 거절), MCP 두 틀 왕복.
