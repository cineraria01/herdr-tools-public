# herdr-hooks: 훅

- **훅**(2026-11-21 hooks-go, 셸 훅 파일은 2026-11-22 걷음): `cmd/herdr-hooks`(한 바이너리).
  settings.json의 PreToolUse 훅 명령이 `~/.local/bin/herdr-hooks <훅>`을 바로 부른다(명령 줄 꼴은 `claude/hooks/tests/hooktest_test.go`의 `hookCmds` — 개인 settings에 그 글자 그대로).
  바이너리가 없거나 실행할 수 없으면 안전 장치 `cotenant-guard`만 막고(2, 까닭 한 줄) 나머지 넷은 통과(0).
  실행 파일을 환경 변수로 바꿔 끼우지 못한다.
  keys.json 판별 글자는 훅 이름(`hook:PreToolUse:cotenant-guard` 꼴).
  안전 판정은 모르면 막는다(2026-11-22 gofix-hooks·gofix2-hooks): git·ps·hc는 훅 기한(cotenant 4초·loop-no-question 8초, 로컬 git은 `HERDR_TIMEOUT_GIT`이 더 짧으면 그것) 안에서만 기다리고 넘기면 모름이다.
  그 자식은 감독 무리에서 돈다 — 무리 우두머리는 훅과 관으로 이어진 작은 `/bin/sh`라, 훅이 돌아오거나 기한에 걸리거나 TERM·KILL로 죽으면 손자까지 무리째 끝난다.
  cotenant-guard는 git status·rev-parse 실패·시간 넘김(종료 128 「저장소 아님」이라도 위로 `.git` 표식이 있으면), 온전하지 않은 `status -z` 레코드(이름 바꿈의 짝 빠짐 등), ps 실패(주인은 산 것으로), `hc ls` 실패·2초 넘김·불완전한 목록(동거로), 임대 폴더·owner 쓰기 실패를 통과로 읽지 않고 막으며, 임대 시각을 못 읽으면 종료 1, 따옴표로 지킨 공백이 든 쓰기 대상을 다시 가르지 않고 펼친다.
  hc 에이전트 동거는 `hc ls` cwd(띄운 폴더, 원문 그대로 디스크로)에 더해, 그것으로 아무도 없으면 이 기계의 나머지 에이전트마다 `hc get`의 `foreground.cwd`(지금 폴더)도 본다 — 같은 2초 안에서, 못 얻거나 넘기면 모름 = 동거(2026-11-23 cwd-now-inuse — 띄운 뒤 `cd`로 같은 작업 트리에 들어온 에이전트를 놓쳤다).
  `hc ls`·`hc get` 판독은 `internal/hcjson` 한 곳이다(A5).
  cotenant-guard의 git은 호출자의 `GIT_*` 환경 변수를 모두 뺀 환경으로 돈다(`gitRunE` 한 곳, 2026-12-01 ht-guard-git-ceiling — 형식 검증 도구가 건 `GIT_CEILING_DIRECTORIES`로 git이 저장소를 못 찾아 혼자인 트리의 쓰기를 모두 막았고, `GIT_DIR`·`GIT_WORK_TREE`·`GIT_LITERAL_PATHSPECS`를 걸면 남의 파일이 지나갔다); 표식이 있는데 git이 못 열면 git의 오류 한 줄을 붙여 막는다.
  임대 열쇠는 git이 내는 철자다(뿌리·하위 폴더는 디스크의 대소문자, 이름은 core.precomposeunicode의 NFC) — 적은 철자가 달라도 같은 파일은 같은 임대이고, 옛 판이 적은 철자로 남긴 임대도 함께 본다.
  주인을 적기 전에 멈춘 첫 획득은 넘겨받을 때 첫 획득의 검사를 다시 하고, 막힌 첫 획득·여러 대상 Bash의 앞 임대는 거둔다.
  C·UTF-8 밖의 로캘에서 작업 트리에 닿는 쓰기 글롭은 고를 파일을 정하지 못해 막는다.
  설정·훅 파일(`settings*.json`·`hooks.json` — 상대 경로는 cwd로 풀어서)에서 가드 훅(`cotenant-guard`)을 지우거나 그것 없는 내용으로 통째로 덮어쓰는 편집·Bash 쓰기(지우기·덮어쓰기)는 막는다(2026-12-07 ht-full-audit-fix 30).
  loop-no-question은 `hc get` 시간 넘김·실패·판독할 수 없는 응답이면 질문 창을 막는다.
  hc-lane-wait-guard는 Bash 명령의 `hc send|keys <대상>`마다 `hc get`으로 받는 쪽을 보고, 에이전트가 끝나 대화형 셸만 남았으면(`hcjson.SendTarget` 없음 — hc-lane 지휘 확인·Go 도구의 hc send와 같은 판정) 막는다(2026-11-25 ht-send-shell-guard — 지휘의 `hc send`가 셸 프롬프트에 쳐졌다). 서비스 터미널도 막는다 — 라벨 `hc-lane-watch`·`hc-merger-spec`, 또는 상태 보고가 한 번도 없고 전경 argv가 `… server`인 것(계정 풀 프록시 — `hc keys <프록시> ctrl+c`는 서버를 끊는다). 막 뜬 에이전트(상태 보고 전)는 전경이 서버 꼴이 아니라 통과다(신뢰 질문 `hc keys <주소> Down`). 판정 못 함(hc 없음·실패·4초 넘김·변수 대상)은 막지 않고 additionalContext 경고만, 없는 터미널은 통과다. 명령 찾기는 글자로라 따옴표·heredoc 안의 「… hc send <주소>」도 확인한다(그 주소가 막을 대상일 때만 막힘). 새 훅 항목이 아니라 갈래라 settings 변경 없이 착지 뒤 배포(herdr-sync)로 깔린다.
  Go 도구가 직접 부르는 `hc send`·`hc keys`도 보내기 전에 같은 판정(`hcjson.SendBlocked` — 셸만 남음·서비스 터미널이면 보내지 않음)을 거친다(2026-11-25 ht-send-target-live): hc-fill의 감사 깨움·다시 맞춤·nudge·멈춤 끊기(못 보냄 길 — 일지 `send-skip`에 「받는 쪽 …」), 병합기의 레인 알림(세 번 뒤 사건만)·풀이 터미널 신뢰 질문 키, `hc-lane send`(보류 줄), 띄울 때 질문 넘기기 키, 감시의 지휘 확인(`coordCheck`). `hc get` 실패·판정 모름은 지금처럼 보낸다(막 뜬 레인·옛 hc의 깨움을 끊지 않게), 이미 받은 `hc get`이 있으면 다시 묻지 않는다.
  뜻밖의 패닉은 편의 막 넷 0·cotenant 1. 시험 `claude/hooks/tests/*_test.go`: settings.json과 같은 명령 줄을 밖에서 불러 종료 코드·문구·임대 파일을 본다(HOME마다 `~/.local/bin/herdr-hooks`에 `-tags hookstest` 시험 빌드 — 시험 손잡이 `HERDR_HOOKS_TEST_*`는 그 빌드에만).
- **안티그레비티 `hooks.json` `PreToolUse` 어댑터**: 입력 JSON에 `tool_name`·`tool_input` 없이 안티그레비티 `toolCall`·`hookEventName`·`conversationId`가 있으면 다섯 훅 판정을 그대로 거친 뒤 종료 `0`과 `{"decision":"allow"|"deny","reason":"…"}` JSON을 내보낸다(안티그레비티는 0 아닌 종료를 오류로 보아 통과시키므로 차단·`cotenant-guard` 입력 오류·패닉 모두 종료 `0` + `"decision":"deny"`로 막는다).
  임대 주인은 훅의 부모 프로세스로 가른다(2026-12-09 ht-cotenant-agy-cli-pid — 비공개 대화 기록을 읽어 서브에이전트를 짐작하던 판은 걷었다).
  터미널 CLI(`agy`·`antigravity-cli`)는 터미널 하나에 프로세스 하나이고 그 안의 대화는 리드와 리드가 띄운 서브에이전트뿐이라, Claude처럼 pid·시작 시각이 같으면 대화가 달라도 자기 임대다(리드가 서브에이전트 작업물을 고치고 `git add`·`commit` 한다, 다른 `agy` 프로세스의 미커밋 파일은 막는다).
  데스크톱 상주 서버(`language_server` 등)는 하나가 여러 창·대화의 훅을 띄우므로 pid에 더해 대화(`conversationId`)로도 가른다(Claude는 pid로 — `/clear` 뒤에도 자기 임대).
  부모 이름은 같은 pid·다른 대화의 임대를 처음 만났을 때만 훅 실행당 한 번 `LC_ALL=C /bin/ps -o comm= -p <pid>`의 마지막 경로 조각으로 보고, `ps` 실패·시간 넘김·빈 출력·그 밖의 이름은 대화로 가른다(막는 쪽).
  `notebook_edit`은 NotebookEdit, `manage_task`의 `send_input`은 그 `Input`을 Bash 명령으로 보고, 필수 인자 키가 하나도 없으면(스키마가 바뀜) 판정 못 함으로 막는다(2026-12-07 ht-full-audit-fix 29·30).
