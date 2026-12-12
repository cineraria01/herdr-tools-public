# herdr-hooks: 훅

- **훅**(2026-11-21 hooks-go, 셸 훅 파일은 2026-11-22 걷음): `cmd/herdr-hooks`(한 바이너리).
  settings.json의 PreToolUse 훅 명령이 `~/.local/bin/herdr-hooks <훅>`을 바로 부른다(명령 줄 꼴은 `claude/hooks/tests/hooktest_test.go`의 `hookCmds` — 개인 settings에 그 글자 그대로).
  바이너리가 없거나 실행할 수 없으면 안전 장치 `cotenant-guard`만 막고(2, 까닭 한 줄) 나머지 다섯은 통과(0).
  `billable-guard`(돈이 나가는 명령에 확인 창)는 `docs/herdr-hooks/billable-guard.md`.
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
  `git add`·`commit`·`checkout`·`rm`의 경로는 git pathspec으로 푼다(2026-12-12 ht-audit-fix-1212): 긴 꼴 `:(top,literal,icase,glob,exclude,…)`·짧은 꼴 `:/`·`:!`·`:^`(이어 쓴 `:/!x`도)·마법 없는 `:x`(= `x`).
  빼기(`exclude`)만 적은 명령은 git이 「트리 전체(하위 폴더에서 불러도 뿌리부터)에서 그것을 뺀 것」으로 읽어 `git add -A`·`commit --all`·트리 되돌리기와 같이 동거면 막는다(`git add -- ':!x'`가 남의 파일까지 stage했다); 다른 경로와 함께면 그 경로만 본다.
  `:(icase)`는 대소문자를 가리지 않는 글롭으로 견주고, 뿌리 자체(`./`·`..`·절대 뿌리·빈 패턴)는 트리 전체로 본다. `--pathspec-from-file`은 고를 경로를 미리 몰라 동거면 막는다.
  쓰기 명령은 git·`sed -i`·cp·mv·rm·tee·unlink·리다이렉트에 더해 `perl -i`(`-pi`·`-lpi`·`-dpi`·`-i.bak` — perl 5.38 실측대로 스위치 묶음을 걸어 `-M`·`-I`·`-e`·`-F`·`-C`·`-D`·`-x` 같은 인자 받는 글자 뒤의 i는 -i가 아니고, `-d`는 뒤가 `:`·`=`일 때만 모듈 인자, `-x`와 `-e`를 함께 쓰면 돌지 않음)·`truncate`·`shred`·`dd of=`·`ln -f`(`-sf`)·`rsync`(값 받는 옵션을 건너뛴 마지막 피연산자 = 받는 쪽, `--read-batch`면 피연산자 하나도 받는 쪽; 원격·`-n`·`--dry-run`·`--list-only`·`--only-write-batch` 빼고)·`find … -delete`(또는 `-exec`·`-execdir`·`-ok` 뒤 rm·rmdir·unlink·mv·truncate·shred — 시작 경로를 폴더로 판정)·`patch`(`-o 파일`이면 그 파일만, 아니면 원래 파일, 없으면 `-d` 폴더나 지금 폴더; `--dry-run`·BSD의 `-C`·`--check`는 읽기)를 본다.
  `git checkout`도 빼기 pathspec만이면(`--` 없이도, 앞에 tree-ish가 있어도 — `git checkout HEAD ':!x'`·`':/글' ':!x'`) `git checkout .`처럼 동거면 막는다.
  첫 피연산자는 tree-ish로 보되, 그 git checkout이 줄의 단독 명령이고(같은 줄에 앞·뒤 명령, 명령 치환, `&&`·`||`·`;`·`|`·`&`·줄바꿈, xargs, `bash -c`·`eval`·`hc exec`의 하위 줄이 아님 — 앞 명령이 그 이름을 지우면 git은 tree-ish로 풀어 트리 전체를 되돌린다, 감사 atpxp4u 중간 1) 지금 폴더에 글자 그대로 있는 경로면 경로로 본다(`git checkout a.txt ':!b.txt'`는 a.txt만 — git 2.43은 rev이면서 파일인 이름을 「ambiguous」로 멈춘다). `--git-dir`·`--work-tree`·`core.worktree`·`GIT_` 환경·글롭·변수가 끼면 git이 그 겹침을 보지 않거나 이름을 몰라 tree-ish 쪽으로 막는다.
  `git apply`(`--check`·`--stat`류만이면 빼고)·`am`(`--show-current-patch` 빼고)·`cherry-pick`·`revert`는 rebase·merge·pull처럼 남의 미커밋 파일이 있는 트리에서 막는다. rm·rmdir·unlink·mv·truncate·shred의 대상이 명령 치환(`rm $(…)`)·xargs 입력이면 동거면 막는다.
  **못 보는 것**(낱말을 글자로 가르는 판정의 한계 — 같은 작업 트리에서 쓰지 말고 자기 워크트리에서 하라): 임의 코드(`python3 -c`·`node -e`·`perl -e`의 `open`·`ruby -e`, 스크립트 파일 실행), 변수로 받은 쓰기 대상(`rm "$f"` — git add의 `$`만 막는다), `make`·빌드·생성 도구가 쓰는 파일, 위에 없는 명령(`install`·`cpio`·`tar -x`·`unzip` 등), `-exec` 뒤 다른 명령, 명령 이름을 변수·별칭으로 부른 것, `GIT_LITERAL_PATHSPECS` 같은 git 환경 변수로 pathspec 뜻을 바꾼 것.
  설정·훅 파일(`settings*.json`·`hooks.json` — 상대 경로는 cwd로 풀어서)에서 가드 훅(`cotenant-guard`)을 지우거나 그것 없는 내용으로 통째로 덮어쓰는 편집·Bash 쓰기(지우기·덮어쓰기)는 막는다(2026-12-07 ht-full-audit-fix 30).
  loop-no-question은 `hc get` 시간 넘김·실패·판독할 수 없는 응답이면 질문 창을 막는다.
  hc-lane-wait-guard는 Bash 명령의 `hc send|keys <대상>`마다 `hc get`으로 받는 쪽을 보고, 에이전트가 끝나 대화형 셸만 남았으면(`hcjson.SendTarget` 없음 — hc-lane 지휘 확인·Go 도구의 hc send와 같은 판정) 막는다(2026-11-25 ht-send-shell-guard — 지휘의 `hc send`가 셸 프롬프트에 쳐졌다). 서비스 터미널도 막는다 — 라벨 `hc-lane-watch`·`hc-merger-spec`, 또는 상태 보고가 한 번도 없고 전경 argv가 `… server`인 것(계정 풀 프록시 — `hc keys <프록시> ctrl+c`는 서버를 끊는다). 막 뜬 에이전트(상태 보고 전)는 전경이 서버 꼴이 아니라 통과다(신뢰 질문 `hc keys <주소> Down`). 판정 못 함(hc 없음·실패·4초 넘김·변수 대상)은 막지 않고 additionalContext 경고만, 없는 터미널은 통과다. 명령 찾기는 글자로라 따옴표·heredoc 안의 「… hc send <주소>」도 확인한다(그 주소가 막을 대상일 때만 막힘). 따옴표 바로 뒤의 hc는 따옴표로 감싼 명령 낱말(`"$HOME/.local/bin/hc" send`·`'hc' send`)과 bash·sh·zsh·dash·ksh `-c`·`eval` 글의 첫 명령(`zsh -lc 'hc send …'`)만 명령으로 보고, 작은따옴표 밖의 줄 잇기(`\`+줄바꿈)는 셸처럼 지운 뒤 찾는다(2026-12-12 ht-audit-fix-1212 — `hc send \⏎ <주소>`의 대상을 줄바꿈 글자로 읽었다). 새 훅 항목이 아니라 갈래라 settings 변경 없이 착지 뒤 배포(herdr-sync)로 깔린다.
  Go 도구가 직접 부르는 `hc send`·`hc keys`도 보내기 전에 같은 판정(`hcjson.SendBlocked` — 셸만 남음·서비스 터미널이면 보내지 않음)을 거친다(2026-11-25 ht-send-target-live): hc-fill의 감사 깨움·다시 맞춤·nudge·멈춤 끊기(못 보냄 길 — 일지 `send-skip`에 「받는 쪽 …」), 병합기의 레인 알림(세 번 뒤 사건만)·풀이 터미널 신뢰 질문 키, `hc-lane send`(보류 줄), 띄울 때 질문 넘기기 키, 감시의 지휘 확인(`coordCheck`), hc-sweep 실물 점검의 전경 명령 지시(2026-12-12 ht-audit-fix-1212 — 셸만 남으면 그 장면을 「못 봄」). `hc get` 실패·판정 모름은 지금처럼 보낸다(막 뜬 레인·옛 hc의 깨움을 끊지 않게), 이미 받은 `hc get`이 있으면 다시 묻지 않는다.
  뜻밖의 패닉은 편의 막 다섯 0·cotenant 1. 시험 `claude/hooks/tests/*_test.go`: settings.json과 같은 명령 줄을 밖에서 불러 종료 코드·문구·임대 파일을 본다(HOME마다 `~/.local/bin/herdr-hooks`에 `-tags hookstest` 시험 빌드 — 시험 손잡이 `HERDR_HOOKS_TEST_*`는 그 빌드에만).
- **동료 위임 임대**(2026-12-09 ht-group-lead-hardening, `cmd/herdr-hooks/cotenant_peer.go`): 임대 줄은 「sid·pid·시작·aid·이름·때·경로」 7칸이고, 쓰기 동료의 줄만 8·9칸에 맡긴 리드의 pid·시작 시각(ps lstart)을 덧붙인다 — 옛 7칸 줄은 그대로 읽고, 위임이 없으면 새 판도 7칸을 쓴다.
  `hc-lane peer ask`·`spawn --allow-write`가 같은 기계의 동료 환경에 `HC_PEER_CALL=1`·`HC_PEER_OWNER_PID`·`HC_PEER_OWNER_START`·`HC_PEER_OWNER_TERM`을 주고(`docs/hc-lane/peer.md`), 동료 안의 cotenant-guard는 그 pid가 살아 있고 lstart가 같을 때만 8·9칸을 적는다(이름 칸은 「<이름> via peer <리드 터미널>」).
  없음·죽은 pid·시작 시각 불일치·ps 모름이면 적지 않는다 — 위임은 동료가 자기 작업물을 리드에게 넘기는 것이라 표식을 위조해도 남의 파일을 가져가지 못한다.
  임대 주인이 살아 있는지와 위임 표식은 모두 시작 값 비교 한 곳(`startIs`)을 지난다: ps lstart 글자는 지금처럼 ps로, 숫자만인 값(리눅스 Claude 등록부의 procStart = `/proc/<pid>/stat` 22번째 칸 시작 틱)은 `/proc`으로 견주고, `/proc`이 없으면(맥) ps 비교 그대로다(2026-12-09 — 그 전에는 리눅스에서 산 Claude 리드의 임대를 끝난 주인으로 읽어 남이 경고만 받고 넘겨받았다).
  리드는 8칸 pid가 자기이고 9칸이 자기 실제 시작(위 비교)일 때만 그 줄을 자기 것으로 읽어 동료의 미커밋 파일을 Edit·`git add`·`commit` 한다. 동료 자신(1칸 pid)도 그대로 자기 것이고, 형제 동료·외부 세션은 남이며, 안티그레비티 데스크톱 상주 서버는 어느 대화가 맡겼는지 몰라 위임을 받지 않는다.
  리드가 위임 줄의 파일을 이어 고치면(편집 도구·Bash 쓰기) 임대 주인을 리드 줄로 다시 쓴다 — 동료가 끝난 뒤에도 외부 세션이 넘겨받지 못한다(감사 H1). 그 뒤 동료는 그 파일을 고치지 못한다.
  리드가 이어 고치지 않고 `git add`·`commit`만 하거나 그대로 둬도, 위임 줄은 동료(1칸)나 맡긴 리드(8·9칸) 가운데 하나라도 살아 있으면 산 임대다(생존 판정 한 곳 `ownerAlive` — 편집·Bash 쓰기·`git add`·`commit` 보호가 모두 따른다). 둘 다 끝나야 외부 세션이 넘겨받는다(2026-12-09 c3d9962a82cd).
  같은 pid의 자기 임대는 시작 값 글자가 달라도(리눅스 등록부 틱 ↔ /clear 뒤 ps lstart) 실제 시작이 같으면 자기 것이다(감사 M2).
  되돌리기: 옛 판 훅은 9칸 줄의 7칸째 뒤를 모두 경로로 읽어, 남아 있는 위임 줄의 파일은 `git add`·`commit` 보호(scanForeign·changedLeases)가 빠진다 — 판을 되돌리면 위임 줄 파일을 커밋하거나 그 임대를 정리한 뒤 되돌린다.
  시험 `cmd/herdr-hooks/cotenant_peer_test.go`(리드 통과·형제·외부·위조 막힘·옛 줄 호환·동료 종료 뒤 리드가 넘겨받음), `cotenant_ticks_test.go`(리눅스 시작 틱·꼴 섞임).
- **안티그레비티 `hooks.json` `PreToolUse` 어댑터**: 입력 JSON에 `tool_name`·`tool_input` 없이 안티그레비티 `toolCall`·`hookEventName`·`conversationId`가 있으면 여섯 훅 판정을 그대로 거친 뒤 종료 `0`과 `{"decision":"allow"|"deny","reason":"…"}` JSON을 내보낸다(안티그레비티는 0 아닌 종료를 오류로 보아 통과시키므로 차단·`cotenant-guard` 입력 오류·패닉 모두 종료 `0` + `"decision":"deny"`로 막는다).
  안티그레비티에는 확인 창이 없어 Claude 꼴 출력의 `permissionDecision` `ask`·`deny`(billable-guard)도 `"decision":"deny"`로 막는다.
  임대 주인은 훅의 부모 프로세스로 가른다(2026-12-09 ht-cotenant-agy-cli-pid — 비공개 대화 기록을 읽어 서브에이전트를 짐작하던 판은 걷었다).
  터미널 CLI(`agy`·`antigravity-cli`)는 터미널 하나에 프로세스 하나이고 그 안의 대화는 리드와 리드가 띄운 서브에이전트뿐이라, Claude처럼 pid·시작 시각이 같으면 대화가 달라도 자기 임대다(리드가 서브에이전트 작업물을 고치고 `git add`·`commit` 한다, 다른 `agy` 프로세스의 미커밋 파일은 막는다).
  데스크톱 상주 서버(`language_server` 등)는 하나가 여러 창·대화의 훅을 띄우므로 pid에 더해 대화(`conversationId`)로도 가른다(Claude는 pid로 — `/clear` 뒤에도 자기 임대).
  부모 이름은 같은 pid·다른 대화의 임대를 처음 만났을 때만 훅 실행당 한 번 `LC_ALL=C /bin/ps -o comm= -p <pid>`의 마지막 경로 조각으로 보고, `ps` 실패·시간 넘김·빈 출력·그 밖의 이름은 대화로 가른다(막는 쪽).
  `notebook_edit`은 NotebookEdit, `manage_task`의 `send_input`은 그 `Input`을 Bash 명령으로 보고, 필수 인자 키가 하나도 없으면(스키마가 바뀜) 판정 못 함으로 막는다(2026-12-07 ht-full-audit-fix 29·30).
