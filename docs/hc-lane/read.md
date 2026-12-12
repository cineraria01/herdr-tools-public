# hc-lane --read: 버리는 사본에서 띄우기

- 까닭(2026-12-03 ht-defect-triage 감사 M-1): `--read` 레인(지휘의 감사·조사, hc-fill 자동 감사 `audit-<ID>`, 결함 분류 레인)은 승인 생략으로 돌아, 그 폴더를 고치거나 커밋·push해도 막는 것이 지시문 글뿐이었다. 분류 레인은 믿지 않는 글(로그 견본)을 읽고 돈다.
- 방식: 업계 「최소 권한 + 버리는 사본」 — CI가 일마다 새 체크아웃을 주고 끝나면 버리는 것과 같다. 원래 폴더는 읽기만 하고, 쓰기는 사본에 갇힌다.

## 사본
- `--repo` 폴더(레인 작업 트리면 그 HEAD — 자동 감사가 보는 커밋)의 HEAD 커밋을 detach로 꺼낸 로컬 저장소다. 띄우기 전에(hc run 앞) 대상 기계에서 만든다 — 준비 훅이 오래 걸려도 시작 확인(`lane.start_wait`)을 먹지 않는다.
- `git worktree add --detach`가 아니라 새 저장소인 까닭: worktree는 원래 저장소의 설정·참조·객체를 함께 써서, 사본 안 커밋이 원래 저장소에 객체를 쓰고 push 막기(`remote.origin.pushurl`)가 원래 저장소 설정을 바꾼다.
  새 저장소는 객체를 원래 저장소 `objects`를 가리키는 alternates로 **읽기만** 하고(복사 없음 — `git log`·`blame`·`diff origin/<기본>...<sha>` 됨), 새 커밋은 사본 안에만 쓴다.
- 참조: 원래 저장소의 `refs/heads`·`refs/remotes`·`refs/tags`를 그대로 옮긴다(`update-ref --stdin` — 연결 확인 없이 빠르다). `refs/remotes/origin/HEAD` 같은 상징 참조도 같게.
- 원격: `origin` 주소는 원래 것(fetch 됨 — `hc-lane audit-report`가 `refs/hc-audit/`를 읽는다), push 주소는 닿지 않는 `/dev/null/hc-lane-read-copy-no-push`, `core.hooksPath`는 사본 안 `pre-push`(늘 실패 — 주소를 직접 준 push도 막는다).
- `.claude/herdr-setup.sh`가 사본에 있으면 사본에서 돌린다(환경 `LANE_REPO`=메인 폴더, `LANE_WORKTREE`=사본, `LANE_BRANCH` 빈 값). 실패하면 기록 끝 20줄을 보이고 사본을 지우고 띄우지 않는다(종료 1).
- 준비 훅은 쓰기 레인과 같은 함수 `hook("setup")`으로 돈다: 원격(`--on`)·터미널 밖 로컬(launchd hc-fill)이면 로그인 `zsh -l` + `~/.zshrc`(hc 코어 PATH에는 bun 등이 없다), hc 터미널 안 로컬이면 그 터미널 환경 그대로. 사본 셸(`readCopySh`)은 사본만 만들고 훅은 돌리지 않는다.
  까닭(2026-12-03 ht-readcopy-setup-path): 옛 판은 사본 셸 안에서 `bash .claude/herdr-setup.sh`를 바로 돌려 `~/.zshrc` PATH에만 있는 `bun`을 못 찾았다 — 리눅스 워커의 bun 쓰는 저장소 감사가 「`"bun": executable file not found in $PATH`」로 뜨지 못했다.
- 하위 폴더를 주면 사본의 같은 하위 폴더에서 띄운다. 저장소가 아닌 폴더, 커밋에 없는 폴더(추적 안 되는 `.qa/…` — 지킬 커밋 내용이 없다), HEAD가 없는 저장소, Windows 경로는 사본 없이 그 폴더 그대로다(`hc-lane: 읽기 사본 없이 그 폴더에서 띄움 — <까닭>` 한 줄).
- 레인 환경 `HC_LANE_READ_COPY` = 사본 맨 위. `LANE_REPO`는 원래 메인 폴더 그대로. `--print-steps --read`의 판정 알림 절 머리에 「이 터미널의 폴더는 사본 — 원래 폴더는 읽기만」 한 줄이 붙는다(감사·분류·지휘 지시문 모두 이 절을 받는다). 원래 폴더가 도중에 사라져도(착지 뒤 손으로 띄운 감사 — 감사 터미널은 이제 레인 작업 트리를 cwd로 쥐지 않아 hc-sweep·clean이 지울 수 있다) 사본에서 같은 커밋으로 본다(같은 줄에 적힘).
- 사본은 Claude Code에게 새 프로젝트다: 저장소의 프로젝트 기억(MEMORY.md)이 감사에 안 실리고, `~/.claude/projects/`에 사본 경로 항목이 감사마다 하나 쌓인다. 사본에는 `.codegraph`가 없으니 CodeGraph는 `projectPath=<원래 폴더>`로 묻는다(색인은 원래 폴더 기준).
- 사본 밖 쓰기(보고서 `~/.local/share/hc-fill/reports/…`·`~/.claude-tasks/…`)는 막지 않는다. 도구가 원격에 올리는 것(판정 때 감사 보고 `refs/hc-audit/<ID>`)은 사본이 아니라 `LANE_REPO`에서 올린다.

## 거두기 (새 정리 길 없음)
- 자리는 작업 임시 뿌리(`jobtmp.root`, 기본 `~/.hctmp.noindex`) 아래 `<6글자>/rc`다. hc run 뒤 그 `<6글자>`에 작업 표식 `.hc-job`(터미널 주소·레인 이름·시각)을 써서, hc-sweep이 그 터미널이 닫히거나 끝나면 지운다([작업별 임시 폴더](../hc-sweep/job-tmp.md) 「끝나면 지운다」 2·3).
  끝난 감사 터미널은 사본에만 있는 것이 없음이 입증되면 R2(쉰 지 `sweep_r2`)에 닫히고, 입증 못 하면 R3에도 닫히지 않는다(같은 문서 2). push 막는 주소는 hc-sweep과 함께 `jobtmp.ReadNoPush` 한 곳이다.
- 표식을 못 쓰면(hc run 실패·주소 못 읽음) 표식 없는 작업 폴더로 남아 같은 문서 4(고아 — `sweep.tmp_hours` 동안 그대로·쓰는 프로세스 없음)가 거둔다.
- `jobtmp.root off`면 `${TMPDIR}/hc-read.XXXXXX`에 만들고 거두는 길이 없다(손으로 지운다).

## 원래 폴더 확인 (사본을 우회한 경우의 그물)
- 사본을 만들 때 원래 폴더의 「가지 HEAD」 한 줄과 추적 파일 상태(`git --no-optional-locks status --porcelain --untracked-files=no` — 원래 색인을 고쳐 쓰지 않는다)를 사본 `.git/hc-read-orig`에 적는다.
- HEAD가 원격 추적 참조(`refs/remotes/*`)에 든 커밋이면 sha 대신 `remote`로 적는다 — 메인 폴더 앞당김(다른 레인 착지·띄우기의 `merge --ff-only origin/<기본>`)은 레인이 바꾼 것이 아니고, 레인이 만든 커밋은 원격에 없다.
- 레인이 `hc-lane report`(판정·막힘·중간 모두)를 부를 때 다시 재서 다르면 지휘에 `중간` 사건 한 번: `읽기 레인이 원래 폴더를 바꿈 — 손으로 확인: <폴더> (띄울 때 …, 추적 변경 n줄 → 지금 …, m줄)`(「손으로」라 바로 간다). 사본 `.git/hc-read-orig.told`로 한 번만.
- 원격 쓰기는 이 그물 밖이다: 사본의 push 막기는 사본 안 push만 막는다 — 원래 폴더에서의 push(`git -C "$LANE_REPO" push …`)나 사본에서 주소를 직접 주고 훅을 건너뛴 push(`--no-verify`)는 막지도 알리지도 않는다.
- 추적 안 되는 새 파일·무시된 파일은 보지 않는다. 같은 폴더에서 사람·다른 에이전트가 고친 것도 같은 알림이 된다(누가 바꿨는지는 모른다 — 손으로 확인).

## 시험
- `cmd/hc-lane/readcopy_test.go`(출력 꼴·원래 폴더 상태: 원격 커밋 앞당김은 같음, 새 커밋·추적 변경은 다름).
- `tests/hclane/readcopy_test.go`: 사본 cwd·HEAD·표식, 사본 커밋 뒤 원래 HEAD·파일·가지·참조 그대로, push 두 길 실패, fetch 됨, 보고서 쓰기, 원래 폴더를 바꾸면 알림 한 번·앞당김은 알림 없음, 감사 보고 올리기, 하위 폴더·커밋에 없는 폴더, 준비 훅 성공·실패·`~/.zshrc` PATH에만 있는 도구(로컬·`--on`, 가짜 zsh), 쓰기 레인은 그대로.
