package main

// codegraph.go: 레인 작업 트리 코드 색인(CodeGraph, 2026-11-30 ht-codegraph-lane — 문서 docs/hc-lane/launch.md 「코드 색인 복제」). 보조 도구라
// 없으면 조용히 건너뛰고, 실패·시간 넘김이어도 한 줄 경고만 하고 레인은 그대로 띄운다·착지한다.
//   (가) 메인 폴더를 실제로 앞당긴 뒤(ffmain 「앞당김」) codegraph sync <메인 폴더>
//   (나) 쓰기 레인 작업 트리를 만든 직후(makeWorktree) 메인 폴더 .codegraph를 복제(맥 cp -c -R·리눅스 cp --reflink=auto -R)하고
//        codegraph sync <작업 트리>. 실패하면 작업 트리의 .codegraph를 지운다
// 조건: 메인 폴더에 .codegraph가 있고 그 기계 셸 환경에 codegraph가 있을 때만. codegraph init은 부르지 않는다 — 작업 트리마다 새로
// 색인하면 큰 저장소는 최고 3.9GB라 16GB 워커가 찬다(16GB 워커 시험: 같은 커밋이면 복제+sync 1.17초·223MB).
// --read 레인(작업 트리 없음)·--revive(있는 작업 트리)는 makeWorktree를 타지 않고, 병합기·hc-fill 다시 쌓기의 작업 트리는 저마다
// git worktree add라 이 단계가 없다.

import (
	"bytes"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/proc"
	"herdr-tools/internal/shx"
)

// cgSecDef: 한 단계(복제+sync)의 상한(초). HC_LANE_CODEGRAPH_SEC로 바꾼다
const cgSecDef = 60

// cgScript의 종료 코드 — 0 됨, cgSkip 조용히 건너뜀, cgThere 작업 트리에 이미 .codegraph(저장소가 추적 — 손대지 않음), 그 밖 실패
const (
	cgSkip  = 90
	cgThere = 91
)

// cgStage: 실패한 단계(cgScript 종료 코드 → 이름). 까닭은 그 도구가 낸 마지막 줄
var cgStage = map[int]string{3: "복제(cp)", 4: "사본 .gitignore 쓰기", 5: "codegraph sync", 6: "공용 git 폴더 찾기", 75: "색인 잠금(기다림 넘김)"}

// cgScript: sh -c cgScript hc-lane <main|wt> <메인 폴더> <sync할 폴더> <잠금 기다림 초>.
//   - 잠금: 메인 폴더 색인을 쓰는 (가) sync와 읽는 (나) 복제를 그 저장소 공용 git 폴더의 hc-lane-codegraph.lock 파일 잠금으로 줄
//     세운다 — 원격 셸 잠금 꼴은 hc-fill inbox.go inbLock 그대로(맥 lockf -k -t, 리눅스 flock -w; 커널 잠금이라 주인이 KILL·재부팅으로
//     죽어도 저절로 풀리고 넘겨받기 경쟁이 없다). 못 잡으면 둘 다 종료 75(flock -E 75). 잡힌 동안 할 일만 자식 sh로 — (가)는 sync
//     전체, (나)는 복제만(sync는 밖에서). 감사 atpbdfe-uwjiah 중간 2·atpbeva-f62xsc 중간 1(앞 판의 mkdir·pid 잠금을 걷음).
//     메인 데몬 감시기의 자동 sync와 겹치는 것은 막지 못한다 — 사본이 깨지면 sync 실패로 드러나 지운다
//   - 복제는 항목마다 — 실행 중 파일(daemon.pid·daemon.sock·daemon.log·writer.pid·rebuild.pid·codegraph.lock·*.tmp)·소켓·
//     -shm(SQLite가 다시 만든다)은 베끼지 않는다. 메인 데몬의 pid·소켓을 베끼면 작업 트리 MCP가 그것을 제 데몬으로 알아 「자동 sync
//     없는 읽기 전용」으로 떨어져 레인이 고친 것이 질의에 안 나타난다(감사 atpbdfe-uwjiah 중간 1, 1.6.4 mcp/daemon.js 실측)
//   - 사본의 .gitignore는 「*」 한 줄(CodeGraph init --local-only 꼴 — 기본 꼴 「* · !.gitignore」는 그 파일이 무시되지 않아
//     hc-lane clean이 「무시되지 않은 untracked」로 멈춘다)
const cgScript = `[ -d "$2/.codegraph" ] || exit 90
command -v codegraph >/dev/null 2>&1 || exit 90
G=$(git -C "$2" rev-parse --path-format=absolute --git-common-dir 2>/dev/null) || { echo "공용 git 폴더를 모름" >&2; exit 6; }
if command -v lockf >/dev/null 2>&1; then L="lockf -k -t $4"; else L="flock -E 75 -w $4"; fi
if [ "$1" = wt ]; then
  { [ ! -e "$3/.codegraph" ] && [ ! -L "$3/.codegraph" ]; } || exit 91
  c="--reflink=auto"; [ "$(uname -s)" != Darwin ] || c=-c
  $L "$G/hc-lane-codegraph.lock" sh -c 'mkdir "$3/.codegraph" || exit 3
for f in "$2"/.codegraph/* "$2"/.codegraph/.[!.]*; do
  { [ -e "$f" ] || [ -L "$f" ]; } && [ ! -S "$f" ] || continue
  case ${f##*/} in .gitignore|daemon.*|writer.pid|rebuild.pid|codegraph.lock|*.tmp|*-shm) continue ;; esac
  cp $1 -R "$f" "$3/.codegraph/" || exit 3
done' hc-lane "$c" "$2" "$3" || exit $?
  printf '*\n' >"$3/.codegraph/.gitignore" || exit 4
  CODEGRAPH_TELEMETRY=0 DO_NOT_TRACK=1 codegraph sync "$3" || exit 5
else
  $L "$G/hc-lane-codegraph.lock" env CODEGRAPH_TELEMETRY=0 DO_NOT_TRACK=1 codegraph sync "$3"; r=$?
  [ $r = 0 ] || [ $r = 75 ] || r=5; exit $r
fi`

// cgSec: 상한(초) — HC_LANE_CODEGRAPH_SEC가 양의 정수면 그 값
func cgSec() int {
	if v := os.Getenv("HC_LANE_CODEGRAPH_SEC"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return cgSecDef
}

// cgMain: (가) 앞당긴 메인 폴더 dir의 색인을 따라잡게
func cgMain(dir string) { cgStep("main", dir, dir) }

// cgWorktree: (나) 방금 만든 작업 트리 wt에 메인 폴더 repo의 색인을 복제하고 따라잡게
func cgWorktree(repo, wt string) { cgStep("wt", repo, wt) }

// cgStep: 그 기계의 셸 환경(zx — hc 터미널 밖 로컬은 코어 문맥, herdr-setup.sh와 같은 길)에서 cgScript를 상한 안에서 돌린다
func cgStep(kind, mdir, target string) {
	// 색인이 없으면 hc exec도 부르지 않는다(설정 훅의 xtest -f와 같은 꼴 — --on 없는 로컬은 hc exec를 안 쓴다는 계약)
	if !xtest("-d", mdir+"/.codegraph") {
		return
	}
	old := core
	if on == "" && os.Getenv("HC_TERMINAL_ID") == "" {
		core = "1"
	}
	defer func() { core = old }()
	sec := cgSec()
	// 잠금 기다림은 상한의 절반(나머지는 복제·sync 몫) — 못 잡으면 「시간 넘김」이 아니라 「색인 잠금」으로 드러난다
	a := xArgsT(sec, "sh", "-c", shx.ZX, "hc-lane", mdir, on+core, "sh", "-c", cgScript, "hc-lane", kind, mdir, target, strconv.Itoa(max(1, sec/2)))
	var b bytes.Buffer
	t0 := time.Now()
	var r int
	if a[0] == "hc" {
		r = xjsonA(&b, &b, a)
	} else {
		c := command(a)
		c.Stdout, c.Stderr = &b, &b
		r = code(proc.RunMax(c, time.Duration(sec)*time.Second))
	}
	where := target
	if on != "" {
		where = on + ":" + target
	}
	what := "메인 폴더 sync"
	if kind == "wt" {
		what = "작업 트리에 복제·sync"
	}
	switch r {
	case 0:
		fmt.Printf("hc-lane: 코드 색인 %s %.1f초 (%s)\n", what, time.Since(t0).Seconds(), where)
		return
	case cgSkip:
		return
	case cgThere:
		errf("hc-lane: 경고 — 코드 색인 건너뜀: 작업 트리에 .codegraph가 이미 있다(저장소가 추적?) — 그대로 둠 (%s)\n", where)
		return
	}
	why := fmt.Sprintf("종료 %d", r)
	if s, ok := cgStage[r]; ok {
		why = s + " 실패"
	} else if r == proc.TimeoutCode {
		why = fmt.Sprintf("시간 넘김 %d초", sec)
	}
	if l := cgLast(b.String()); l != "" {
		why += " — " + l
	}
	tail := "그대로 둠"
	if kind == "wt" {
		tail = "작업 트리 .codegraph 지움"
		if xrun(nil, os.Stderr, "rm", "-rf", target+"/.codegraph") != 0 {
			tail = "작업 트리 .codegraph를 못 지움 — 손으로 지운다"
		}
	}
	errf("hc-lane: 경고 — 코드 색인 %s 안 됨(%s) — %s, 레인은 그대로 (%s)\n", what, why, tail, where)
}

// cgLast: 출력의 마지막 빈 줄 아닌 줄(200바이트까지)
func cgLast(s string) string {
	ls := strings.Split(strings.TrimRight(s, "\n"), "\n")
	for i := len(ls) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(ls[i]); l != "" {
			return bcut(200, l)
		}
	}
	return ""
}
