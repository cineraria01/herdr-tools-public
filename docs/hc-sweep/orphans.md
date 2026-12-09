# 고아 프로세스 (레인이 남긴 배경 프로세스)

- **검증에서 막기**: `.claude/herdr-verify.sh`는 단계(go 명령)마다 따로 프로세스 무리(pgid)로 돌린다.
  단계가 끝난 뒤 그 무리에 남은 프로세스, 또는 검증 중 새로 생겨 부모가 1(리눅스는 고아를 넘겨받는 조상도 — [리눅스](../ops/linux.md))이 된 프로세스 가운데 명령 줄·cwd에 이 폴더 경로가 든 것(과 자손)은 고아다.
  목록(pid·cwd·명령)을 찍고 끄고(TERM, 3초 뒤 KILL) 검증 실패. 단 cwd로만 걸리고 명령 줄에 `/.claude/`가 든 것은 뺀다 — 레인은 같은 작업 트리에서 Claude 세션이 돌며 검증을 부르므로, 세션의 훅·플러그인(예: OMC node)이 떼어 띄운 프로세스가 cwd로 걸렸다(2026-11-19).
  명령 줄에 이 폴더 경로가 들면 `/.claude/`가 있어도 잡는다.
  고아 줄의 cwd로 이 폴더의 다른 세션 소속인지 사람이 가린다.
- **늘 쓸기**: `hc-sweep`(launchd 5분마다)이 끝난 터미널을 닫은 뒤, 이 사용자의 PPID 1(리눅스는 `systemd --user` 등 고아를 넘겨받는 조상도, `proc.Adopters`) 프로세스 가운데 명령 줄의 절대 경로나 cwd가 레인 작업 트리(`<저장소><접미사>/<레인>`) 아래이고 `--min-age`분(기본 10) 넘은 것을 본다.
  - 남김: 그 작업 트리 아래를 cwd로 쓰는 이 기계의 live hc 터미널이 있음(실제 경로로 견줌). 다른 기계 터미널(`<기계>/<ID>`)의 cwd는 그 기계 폴더라 안 친다(2026-12-03 ht-smalls-truth — 맥끼리는 경로가 같아 진짜 고아를 「쓰는 중」으로 뺐다, 시험 `TestOrphanRemoteCwdNotUser`).
  - 보류(찍기만): 작업 트리가 있는데 본 저장소 아래를 쓰는 터미널이 있음(감사 스냅숏 꼴), 작업 트리가 있는데 cwd로만 걸림, 자손에 live 터미널 프로세스가 있음.
  - 터미널 pid 모음(끌 후보가 있을 때 이 기계 live 터미널마다 `hc get`): `hc ls` 뒤 끝난 터미널(`not_found`·`state: finished` — 터미널 쓸기가 같은 바퀴에 닫은 것)은 빼고, 그 cwd의 작업 트리에 걸린 후보만 「보류: 이번 바퀴에 끝난 터미널의 작업 트리」(다음 바퀴에 원래 판정).
    그 밖의 실패(hc 실패·시간 넘김·pid 없음)는 모든 후보가 「보류: 터미널 pid를 못 읽음」이고 까닭은 바퀴에 한 줄 「고아 쓸기: 터미널 pid를 못 읽음 — <주소>: <hc 오류 첫 줄 | pid 없음>」(2026-11-24 sweep-pid-read — 닫은 터미널의 not_found로 보류 375줄이 쌓였다).
  - 끔: 그 밖(작업 트리가 지워졌거나 쓰는 터미널 없음).
    그것과 자손에 TERM, 5초 뒤 KILL. pid·나이·명령 앞 80자를 `~/.claude-tasks/closed.log`에.
  - 터미널 닫기 R2(일 끝난 worker)는 parent가 있거나 라벨 `hc-lane=1`인 것 — hc-fill이 띄운 레인은 parent가 없다.
  - 터미널을 닫는 규칙은 모두 닫기 전에 「정말 쉬는가」(배경 하위 에이전트·대화 기록)를 거친다 — [정말 쉬는가](busy-idle.md).
    받은편지 레인도 다른 hc-fill 레인과 같다 — 결과를 아직 되돌려 주지 않았다고 따로 남기지 않는다(2026-11-30 ht-ctl-smalls가 그 보호를 지움).
    되돌려 주기는 레인 기계의 보고 파일을 읽어서 터미널이 닫혀도 다 쓴 보고는 간다([받은편지](../hc-fill/inbox.md)). 보호는 이 기계 대기열만 봐서 대기열 기계의 레인에만 먹었다.
  - 착지한 레인의 교착 풀기(2026-11-21 mini-m6-1 land-metrics 16시간 — hc-sweep은 남은 작업 트리 때문에 터미널을, `hc-lane gc`는 그 폴더를 쓰는 터미널 때문에 작업 트리를 남겨 서로 기다렸다): worker가 링크된 작업 트리에서 쉰 지 30분(또는 제출 뒤)이고, 그 레인이 착지했고(`git cherry origin/main HEAD`에 `+` 없음 + 착지 증거 — 이 레인 이름·이 실행의 hc-lane 사건 착지·제출·완료·판정(실행 키 칸 `<주소>@<created_ms>`가 같은 것, 키 없는 옛 줄은 같은 주소이고 이 터미널이 생긴 뒤 것), 없으면 이 터미널이 생긴 뒤의 원격 `refs/hc-landed/<가지>/<초>` — 같은 이름의 옛 레인 증거는 안 친다) 작업 트리가 깨끗하면(`status --porcelain --untracked-files=all` 빔) 보호를 풀고 R2로 닫은 뒤 `hc-lane clean --repo <메인 저장소> --branch <가지>`를 hc exec로 부른다(결과는 closed.log 「작업 트리 정리」).
    git은 모두 hc exec(TCC), 모름이면 남김.
    - 제출·주차도(2026-12-02 ht-lane-stop-first, 사용자 결정 「쓰는 쪽 먼저 멈추기」): 레인은 제출·주차·착지 뒤 턴만 끝내고 스스로 정리하지 않는다(레인 안 clean은 지우지 않음 — [gc](../hc-lane/gc.md)).
      `git cherry`에 `+`가 있어도 이 레인 자신의 원격 표식(큐 `refs/merge-queue/<초>-<레인>`·주차 `refs/park/<레인>`이 HEAD를 그대로 쥠, 또는 완료 기록 `refs/merge-done/<레인>`의 「%P %s」가 「<HEAD> merge-queue lane=<레인> … orig=<HEAD> …」 — 병합기가 rebase해 먼저 넣고 큐 표식을 거둔 꼴, 감사 atpdt1b 중간 1. 레인 이름은 터미널 이름·가지·`branch.<가지>.hcLane`)이 쥐면 착지와 같이 보고, 마지막 사건이 「주차」여도 30분을 기다리지 않는다. hc-lane clean `kept`와 같은 표식이다.
      반송돼 큐에서 빠졌거나 표식이 다른 커밋을 쥐면 닫지 않는다(그 터미널은 hc-fill 반송 맡김이 깨운다).
      커밋 안 된 변경이 hc-fill이 실어 보낸 자료(`--carry`, 작업 트리 git 폴더의 `hc-carry` 목록)의 새 파일뿐이면 깨끗함으로 본다 — 바깥 clean이 그대로인 것을 거두고, 레인이 바꾼 것이 있으면 멈춘다.
    - 닫은 뒤 순서는 하나다: `closeTerm`(kill → finished 확인) → `hc exec … env -u HC_TERMINAL_ID HC_LANE=<레인> HC_LANE_JOB=<그 실행 열쇠> hc-lane clean --repo <메인 저장소> --branch <가지>`.
      실행 열쇠는 레인 환경의 `HC_LANE_JOB`(hc get argv), 없으면 `<주소>@<created_ms>` — clean이 그 실행의 판정을 수거한 끝난 감사 터미널을 닫는다(`auditDone`).
      그 폴더를 쓰는 터미널·쥔 프로세스 0은 clean이 지우기 직전 본다(termGate·holdGate — 쥔 프로세스 판정은 `internal/holders` 하나: 이 쓸기의 임시 찌꺼기·쉼 판정과 같은 lsof 한 번, 닫힌 세션의 자식이 끝나는 사이를 2초 간격으로 두 번 더, 정확한 pid를 죽이지 않고 누가 쥐었는지만 — 그 앞에 그 작업 트리 전용 CodeGraph 데몬만 소켓 경로·명령 줄로 확인해 SIGTERM, 다른 기계면 `hc-sweep --quiesce-cg <작업 트리>`, docs/hc-lane/gc.md). 남거나 모르면 clean은 지우지 않고 종료 75·`{"clean":"held"}`.
      clean이 종료 75거나 일시 오류(결과 줄 `{"clean":…}`이 없음 — 못 띄움·시간 넘김·hc 연결·코어 재시작)로 끝나면 closed.log에 「작업 트리 정리 다음 바퀴(hc-lane clean <가지>) — <clean 첫 줄>[ — 그 폴더를 쥔 프로세스 n개: pid <pid> <명령 이름> <경로>, …]」(쥔 프로세스로 멈췄으면 누가 쥐었는지 — 인자 없이 명령 이름만, 2026-12-03 ht-stop-first-gaps), clean이 스스로 멈춘 것(종료 1 — 남길 변경·표식 없음)은 지금처럼 「작업 트리 정리(hc-lane clean <가지>) 실패」 한 줄로 다시 하지 않는다.
      다음 바퀴는 터미널 쓸기 앞에 closed.log에서 저장소·가지마다 마지막 정리 줄이 「다음 바퀴」인 것을 터미널 없이 다시 하고, 잇달아 12번(5분 바퀴로 한 시간)이면 「작업 트리 정리 그만둠(…)」 한 줄로 그친다(hc-lane gc·지휘가 본다).
      「다음 바퀴」 줄의 세션 칸은 「<실행 열쇠|-> <작업 트리 표식>」(표식 = 그 폴더 `.git` 파일의 수정 시각) — 다시 할 때 같은 자리에 새 작업 트리(같은 이름 새 실행)가 생겼으면 clean을 부르지 않고 「그만둠 — 같은 자리에 새 작업 트리」(감사 atpdw11 낮음 1).
      같은 이름 다시 띄우기 앞 clean(hc-lane `leftClean`)이 쓰는 쪽에 막히면 `hc-sweep --later <저장소> <가지> <폴더>`로 같은 「다음 바퀴」 줄을 적는다 — 띄우기가 다른 기계로 가도 원래 기계 폴더를 이 쓸기가 거둔다.
      대기열이 주차·반송된 옛 실행 터미널을 닫으면(hc-fill `endLater`) 그 자리에서 그 기계에 같은 `--later` 한 줄을 적는다(2026-12-03 ht-stop-first-gaps — 이 쓸기가 닫지 않은 터미널의 폴더는 다시 볼 길이 없어, 같은 이름이 다른 기계에서 이어 뜨면 gc 24시간까지 남았다). 같은 기계에 이어 뜨면 띄우기 앞 clean이 먼저 거두고 그 줄은 「같은 자리에 새 작업 트리」로 그친다. 같은 작업 트리에 이어 띄우는 다시 쌓기는 넘기지 않는다.
      바깥 clean에는 몇 번째 시도인지 `HC_LANE_CLEAN_TRY`(닫은 직후 1, 「다음 바퀴」 n번째 뒤 n+1)를 넘긴다 — 1에서 쥔 프로세스에 막히면 정상 흐름이라 clean이 운영 기록에 `info`로, 2부터와 쥔 프로세스를 확인하지 못함(lsof 실패)·쓰는 터미널 남음은 지금처럼 `warn`(닫힌 세션의 자식이 몇 초~1분 더 살아 12-02 56번 가운데 48번이 첫 확인에 걸렸다). `--later`로 넘긴 폴더(대기열이 닫음·띄우기 앞 clean이 막힘)는 그 줄이 「다음 바퀴」 한 번으로 세어 첫 clean이 2라 막히면 `warn`이다 — 닫힌 뒤 길어야 5분이 지난 때라 걸릴 일이 적고, 판정·정리에는 영향이 없다. 닫은 직후 기다림(2초 간격 두 번)은 그대로 — 쥔 프로세스 기록을 며칠 모은 뒤 정한다.
      까닭(지휘 덧붙임 12-02): 03:07 지휘 맥에서 레인 터미널을 닫은 뒤 clean이 코어 재시작으로 실패했는데, 터미널이 닫혀 이 쓸기가 그 작업 트리를 다시 볼 길이 없었다. 새 목록 파일 대신 이미 쓰는 closed.log 한 곳에서 찾는다.
  - 분리·깨끗한 읽기 전용 작업 트리(2026-11-23 seat-clean-detached — 감사 스크립트가 `git worktree add --detach`로 직접 만든 작업 트리의 done 터미널 여섯이 다섯 시간 자리를 붙잡았다): 링크된 작업 트리가 분리 HEAD이고 변경 0(`status --porcelain --untracked-files=all` 빔)이고 HEAD가 어느 가지(로컬·원격)에든 들었으면(`rev-list -n 1 HEAD --not --branches --remotes` 빔) 쉰 지 30분 뒤 worker가 아니어도 R2(keep 목록·배경 실행 흔적 보호 그대로)로 닫고, 다시 확인한 뒤 작업 트리 맨 위(`rev-parse --show-toplevel` — cwd가 그 아래여도)를 `git worktree remove`(--force 없이 — 그사이 변경이 생겼으면 git이 거절)로 지운다(closed.log 「작업 트리 정리(분리·깨끗…)」, git이 거절하면 종료 코드에 센다). 가지 위·git 실패는 위 규칙.
    - 분리는 종료 0의 출력으로만 본다(`rev-parse --symbolic-full-name HEAD`가 `HEAD` — 2026-11-23 gofix5 R-4M02: hc exec가 스스로 실패해도 종료 1이라 「가지 아님」으로 읽으면 가지 위 레인을 닫았다).
    - 어느 깊이든 `.qa` 폴더(무시된 보관물은 status에도 `worktree remove`에도 안 걸린다 — R-4M01)나 멈춘 git 작업(git 폴더의 rebase-merge·rebase-apply·MERGE_HEAD·CHERRY_PICK_HEAD·REVERT_HEAD·BISECT_LOG·sequencer — autostash 기록이 거기 있다)이 있거나 그 확인이 실패하면 닫지도 지우지도 않는다(「작업 트리 남음 — 분리지만 …」).
    - 지우기는 기본 켬(2026-11-23 gofix5 — sweep-detached-off가 4바퀴 감사 R-4A02·03·04를 고칠 때까지 껐다가 고친 뒤 다시 켬). `HC_SWEEP_DETACHED_REMOVE=0`이면 터미널은 그대로 닫고 「작업 트리 남김(분리 지우기 꺼짐)」 한 줄만 낸다.
    - 닫기 전과 지우기 바로 앞(git 검사 뒤)에 `hc ls`로 그 폴더(또는 그 아래 — 경계까지, `/a/wt`가 `/a/wt2`에 안 걸림)를 cwd로 쓰는 이 기계의 live 터미널이 있거나, `hc ls`가 실패하거나 이 기계 모름 항목이 있으면 닫지도 지우지도 않는다(「작업 트리 남음 — …」. 2026-11-23 seat-clean-fix — 끝난 감사 터미널 여섯을 닫으며 같은 폴더를 쓰던 확인 세션들의 작업 트리를 지웠다). 닫은 뒤 다시 볼 때는 닫은 주소도 빼지 않는다(다시 쓰였을 수 있다).
    - 같은 폴더는 글자가 아니라 디스크로 본다(`hcjson.Uses` — 그 폴더를 stat하고 cwd에서 위로 올라가며 `os.SameFile`, 아니면 cwd의 가장 깊은 있는 조상을 `filepath.EvalSymlinks`로 푼 실제 경로에서도 같은 걷기, hc-lane busyTerms와 같은 함수. gofix5 R-4A03: macOS 기본 파일 시스템은 대소문자·한글 정규화를 가리지 않아 다른 철자가 같은 폴더이고, hc는 띄울 때 준 글자 그대로 돌려준다. S5-01: 작업 트리 아래 폴더를 가리키는 링크로 들어간 터미널도 쓰는 중). stat·링크 풀기가 「없음」 말고 다른 오류면 쓰는 중으로 본다.
    - 띄운 폴더(`hc ls` cwd)로 아무도 안 쓰면 이 기계의 나머지 live 터미널마다 `hc get`(상한 30초) 한 번으로 지금 폴더(`foreground.cwd`)도 보고, 그것이 그 폴더(아래)면 쓰는 중, 못 얻으면(get 실패·칸 없음) 모름이라 닫지도 지우지도 않는다(2026-11-23 cwd-now-inuse — `hc ls` cwd는 띄울 때 폴더라 띄운 뒤 `cd`로 들어온 지휘·셸을 놓쳤다).
    - cwd 원문의 `..`는 글자로 접지 않고 디스크로 푼다(A3 — 링크 너머 `..`는 다른 폴더다).
    - 터미널 쓸기는 `--only-under`를 받지 않는다(그 인자는 고아 프로세스 쓸기 시험용).
    - hc-sweep이 닫은 뒤 남은 분리 작업 트리(=0, 다른 터미널이 쓰던 것 등)는 `hc-lane gc`(hc-fill이 60분마다)가 자기 규칙(`.qa`·멈춘 rebase는 남김, 그 밖의 무시된 파일은 `--force`로 함께 지움)으로 지울 수 있다.
  - 끝난 keep 셸 레인(2026-11-22 sweep-landed-keep — mini-m4 land-claim-net이 착지·정리 뒤 13시간 자리를 붙잡았다): Herdr 창에 붙인 터미널은 `hc keep`이 켜져 에이전트가 끝나면 셸로 바뀌고 status 없이 live로 남는다.
    상태 없는 셸 칸도 목록에 넣어 `hc get`으로 보고, keep이 켜졌고 전경이 셸이며 hc-lane 레인(R2와 같은 worker 판정)이고 작업 트리가 없고 이 실행의 마지막 hc-lane 사건(정리됨 빼고)이 제출·착지면 「에이전트 상태 없음」 보호를 풀어 R2로 닫는다.
    실제 hc(0.1.21)는 대체 셸로 위 `argv`·`pid`도 바꾸니(`["/bin/zsh","-l"]` — 셸 칸 꼴) 이 경우는 「셸 칸」 보호도 푼다(2026-11-23 gofix5 R-4C01). 전경이 터미널 자신(`foreground.pid == pid` — 쉬는 셸)일 때만이다 — 그 셸에서 스크립트·`bash -c`가 돌면 pid가 달라 남긴다(R-4A09, 닫기 직전 다시 볼 때도).
    사람 keep 목록(`~/.claude-tasks/keep`의 이름·주소)·이름 보호·착지 전 커밋은 그대로 막고, 작업 트리가 남았거나 모르면 위 규칙을 따른다.
    레인 자신도 마지막 `hc-lane clean`(자기 레인 — `HC_LANE`이 그 가지·이름)에서 자기 터미널(`HC_TERMINAL_ID`)의 keep을 끈다(`hc keep <주소> --off`, 정리할 것 없음이어도 — 다른 레인 정리·dry-run은 안 건드림, 실패는 알리기만).
  - `hc-sweep --dry-run`은 찾기만 — 남기는 터미널마다 「남김: <주소> <이름> — <까닭>」 한 줄. hc ls 실패·terminals 목록 아님·설정 읽기 실패·cwd 모르는 이 기계 터미널이면 아무것도 끄지 않는다.
  - **구현**: `cmd/hc-sweep`. 외부 명령(hc·git·ps·lsof·sqlite3)은 쓸기와 같은 프로세스 무리로 띄우고(쓸기 무리를 끄면 함께 끝난다) 상한 시간에 그 자식을 끈다.
    잠금 `<상태>/hc-sweep/sweep.lock`(flock — 남이 쥐면 75, `--dry-run`은 안 잡음).
    모름은 닫지 않는다(2026-11-21 Go 전환 감사): 닫기 직전 `hc get`으로 같은 실행·같은 상태인지 다시 보고, kill 뒤 `hc get`이 not_found가 아닌 실패면 「모름」(작업 트리 정리 안 함), keep을 못 읽으면 그 바퀴 닫지 않음, 빈 화면·폴더가 있는데 실패한 `git cherry`는 모름, 고아는 시작 시각까지 견주고 기록에 명령 인자를 남기지 않음, lsof·ps 출력이 온전하지 않으면 그 정리를 건너뜀, 고아 판정 실패는 종료 1.
    계약 시험 `tests/util/hcsweep*_test.go`.
- 설정 키: `sweep.wt_suffix`(기본 `.wt`), `sweep.orphan_keep`(보지 않을 실행 파일 이름 — `ps comm`(argv[0])으로 견주어 `…/Herdr Core.app/…/herdr-core`처럼 공백 든 경로도 맞음, 기본 `herdr-core` — gortex는 접었고(2026-11-30), CodeGraph 데몬(`codegraph serve --mcp`)은 넣지 않는다: 쓰는 터미널이 있는 동안은 고아로 안 잡히고 세션이 끝나면 30초 뒤 스스로 끝난다, 시험 `TestDefaultKeepCore`), `sweep.orphan_kill`(`on`·`off`, 기본 `off` = 찍고 closed.log에 pid·명령마다 「고아 관찰」 한 줄 — 기록을 며칠 보고 `on`).
  설정 도구(`herdr-tools-config`, sync.list `local`)가 곁에 없는 기계는 늘 기본값이라 off(관찰만)다.
  켜려면 그 기계에 도구가 있어야 한다.
  모든 기계의 hc-sweep에 닿아야 하는 값은 손잡이로 둔다(손잡이 설정 파일 `knobs.tsv`는 모든 기계에 깔린다, [손잡이](../ops/knobs.md)) — 설정 파일 `config`는 지휘·제어 기계에만 있다.
- 레인 지시문(`hc-lane --print-steps`) 끝 단계에 「끝내기 전 `pgrep -fl <작업 트리>/`로 확인, 자기 셸·에이전트는 빼고 정확한 pid로 kill」 줄이 붙는다.
- 쓰기·읽기 레인 지시문(`--print-steps`, `--read` 포함 — hc-fill run 지시문도 이것을 쓴다) 머리에 「임시 파일은 `mktemp -d` 새 폴더, `rm -rf`·`rm -f`에 변수·와일드카드 경로 금지(꼭 지우면 글자 그대로나 `"${X:?}"`)」 줄이 붙는다.
  그런 rm은 Claude Code가 권한 창을 띄워 무인 레인을 멈춘다.

## 메모리 새는 보조 프로세스

- 2026-11-30 ht-sweep-leak — 워커 맥 한 대의 스왑이 18GB까지 찼다. macOS 영상 디코더 보조 프로세스(XPC 서비스) 하나가 메모리 45GB(`top` MEM — `ps` rss는 작게 보였다, 대부분 스왑)를 쥐었고, 그 pid 하나를 끄자 몇 분 뒤 스왑이 0.3GB로 풀렸다. 사용자 결정 「정해 둔 프로세스만 자동으로 끄기 (추천)」.
- 「프로세스 강제 종료는 자동으로 하지 않는다」([자동 처리](../ops/auto-handle.md))의 단 하나의 예외라 좁다.
- 값은 손잡이([손잡이](../ops/knobs.md)): `sweep_leak_procs`(프로세스 이름 쉼표 목록 — `A-Za-z0-9._-` 낱말만, 기본 `-` = 끔), 기계 줄 `sweep_leak_procs@<기계>`(있으면 그 기계에서는 이것이 앞선다, `-`면 그 기계만 끔 — 기계 이름은 다른 도구와 같은 「이 기계」 판정 `toolcfg.Self`: `HC_LANE_MACHINE`, 없으면 Tailscale 자기 이름. 호스트 이름은 쓰지 않는다), `sweep_leak_gb`(그 프로세스 하나의 메모리 문턱 GB, 0 초과 소수, 기본 8 — GB는 10^9바이트로 디스크 쪽과 한 뜻, top `45G`는 48.32GB로 적힌다). 공통 줄의 범위 밖 값은 버리고 기본이다.
- 이 기계 줄이 있는데 못 읽으면 공통 값으로 떨어지지 않고 **그 기계는 끄지 않는다**(2026-12-01 ht-recheck-smalls-b — 꼴 틀린 줄이 버려져 공통 값이 먹어 빼려던 기계에서 끄기가 돌 수 있었다): 값 꼴 틀림(예 `끔` — 설정 파일이 읽을 때 버린 줄도 그 글을 따로 본다), 대소문자 다른 기계 이름(`@BOX-1`), 이 기계 이름을 모르는데 기계 줄이 있음. 그때 쓸기 출력에 `새는 프로세스 끄기 손잡이: <까닭> — 이 기계는 끄지 않음` 한 줄과 사건(`hc-lane report 중간`, 이름 `hc-leak`, 키 `hc-leak-knob:<기계>:<날짜>` — 하루 한 번). 살아 있는 맞는 줄(`sweep_leak_procs@<기계> <값>`)이 있으면 그 줄이 이긴다.
  - 2026-11-30 ht-leak-knob: 처음에는 설정 파일 `config`의 `sweep.leak_procs`·`sweep.leak_gb`였는데, 이 기능이 필요한 워커 맥에는 그 파일이 없어(손잡이 설정 파일만 깔린다) 손잡이로 옮겼다. 옛 설정 키는 읽지 않는다.
- 켜는 법: 모든 기계면 개인 설정 저장소의 손잡이 설정 파일 `knobs.tsv`에 `sweep_leak_procs <이름>` 한 줄(herdr-sync가 모든 기계에 깐다), 한 기계만이면 `sweep_leak_procs@<기계> <이름>`. 잠깐이면 지휘 기계에서 `hc-fill knob set sweep_leak_procs <이름> --why …`(원격 참조로 읽는 기계 — `sweep.knobs_repo`를 둔 기계 — 에 닿는다).
- 대상: `ps -A -o pid=,uid=,comm=`의 이름(경로의 끝 마디)이 목록의 한 이름과 글자 그대로 같고(무늬·부분 일치 없음) 이 사용자 것.
  리눅스 comm은 15자로 잘리니 더 긴 이름은 잘린 그대로 적는다.
- 메모리: macOS는 `top -l 1 -stats pid,mem -pid …`의 MEM(스왑·압축분까지), 리눅스는 `/proc/<pid>/status`의 VmRSS+VmSwap(스왑 없는 커널은 VmSwap 줄이 없어 0). 못 재면 모름이라 끄지 않는다.
- 끄기: 문턱을 넘은 것이 있으면 이 기계의 도는 검증 수를 병합기와 같은 셈(`hc-lane merger --spec-idle`의 `verifies=`)으로 본다.
  - 0이면 이름마다 가장 큰 pid 하나에 SIGTERM — 끄기 직전 `ps -p <pid>`로 이름·주인을 다시 보고(pid 재사용), 다르거나 없으면 끄지 않는다.
  - 1 이상이면 이번 바퀴는 건너뛴다(다음 바퀴에 다시 본다). 셈을 못 하면(실패·꼴 모름) 끄지 않는다.
  - 하지 않는 것: 목록에 없는 이름, 다른 사용자 프로세스, sudo, SIGKILL, 한 바퀴에 같은 이름 둘 이상.
- 기록: 사건 `hc-leak` 한 줄(「<이름> pid <n> <크기>GB 끔 — 스왑 <끄기 전> (…)」, [운영 사건](../ops/events.md))과 `~/.claude-tasks/closed.log`(`leak:<이름>:<pid>`).
  끈 기록 `<상태>/hc-sweep/leak-kills`로 같은 이름을 24시간에 세 번 넘게 끄면 「되풀이 — 사람이 본다」 사건을 그날 한 번 더 낸다(끄기는 계속).
- `hc-sweep --dry-run`은 「새는 프로세스 끌 것: …」(검증이 돌면 「검증 n 도는 중 — 이번 바퀴는 건너뜀」)만 찍고 아무것도 끄거나 쓰지 않는다.
- 끄는 법: `knobs.tsv`의 `sweep_leak_procs` 줄을 지우거나 `-`로(모든 기계), 한 기계만이면 `sweep_leak_procs@<기계> -`. 잠깐 켠 손잡이는 `hc-fill knob unset sweep_leak_procs`.
- 시험 `cmd/hc-sweep/leak_test.go`: 문턱 넘음+검증 0이면 그 pid 하나만, 안 끔 갈래(검증 1·셈 실패·꼴 모름·목록 밖·부분 일치·다른 사용자·문턱 아래·못 잼·pid의 이름·주인이 바뀜·사라짐), 기본 끔은 아무 호출도 없음(범위 밖 이름도), 손잡이 기계 줄 앞섬·다른 기계 줄 영향 없음·gb 범위 밖은 8(`TestLeakKnobs`), 설정 파일 없이 손잡이 설정 파일만으로 돎(`TestLeakKnobFileOnly`), dry-run, 이름마다 하나, 되풀이 셈, 리눅스 재기.
