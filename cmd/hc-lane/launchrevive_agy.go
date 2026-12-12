package main

// agy 레인 이어 띄우기(ht-group-lead-hardening A-3, docs/hc-lane/revive.md 「agy」): Claude 레인은 대화 기록 파일에서 레인 세션을 골라
// --resume=<id>로 잇는다(launchrevive.go). agy 레인은 대상 기계의 agy 대화 요약 DB(~/.gemini/antigravity-cli/conversation_summaries.db)에서
// 그 작업 트리(실제 경로)를 workspace_uris에 담고 그 작업 트리를 만든 뒤(reviveBorn) 바뀐 가장 새 최상위 대화를 골라 같은 환경 계약
// HC_LANE_CONTINUE=--conversation=<id>로 잇는다.
// SQL·고르기·sqlite3 인자는 쉼 판정과 같은 꾸러미(internal/rest agy.go) 한 곳 — 여기는 대상 기계(--on이면 hc exec)에서 셸로 돌릴 뿐이다.
// 못 찾거나 조회가 실패하면 경고 한 줄만 찍고 새 대화로 띄운다(Claude 쪽은 확인 실패면 띄우지 않는다 — agy 쪽은 지시문 사본의 「재시동 뒤
// 이어 가기」 절이 작업 트리에서 일을 잇게 한다)

import (
	"net/url"
	"slices"
	"strconv"
	"strings"

	"herdr-tools/internal/rest"
)

// reviveKind: 이어 띄울 실행 명령의 에이전트 종류(workermac.AgentKind — reviveUsesClaude가 정한다)
var reviveKind string

// reviveAgySh: 대상 기계에서 agy 대화 요약 DB를 읽기 전용으로 조회 — 첫 줄 ok(그 뒤 sqlite3 출력)·nodb·nosqlite. $1 SQL, 나머지는 sqlite3 인자.
// 체크포인트 완료 후 -wal/-shm이 없는 WAL DB는 일반 -readonly를 거치지 않고 바로 immutable=1 URI로 읽는다 — macOS Apple sqlite3 3.54.0은
// 일반 경로로 열지 못하고(RC=1), 리눅스 sqlite3 3.45는 열면서 -wal/-shm을 새로 만든다. 조회 도중 -wal/-shm이 생기면 일반 -readonly로 1회 재시도.
// 처음에 -wal/-shm이 있으면 일반 -readonly, 실패했는데 그사이 둘 다 사라졌으면(체크포인트) immutable=1로 같은 차례(rest.AgyQuery와 같은 꼴)
const reviveAgySh = `db=$HOME/` + rest.AgyRel + `/conversation_summaries.db
[ -f "$db" ] || { echo nodb; exit 0; }
command -v sqlite3 >/dev/null 2>&1 || { echo nosqlite; exit 0; }
q=$1; shift
nows() { [ ! -e "$db-wal" ] && [ ! -e "$db-shm" ]; }
imm() {
  uri=$(printf '%s\n' "$db" | sed 's/%/%25/g; s/?/%3F/g; s/#/%23/g')
  out=$(sqlite3 "$@" "file:${uri}?mode=ro&immutable=1" "$q"); rc=$?
  if [ "$rc" -eq 0 ] && ! nows; then out=$(sqlite3 "$@" "$db" "$q"); rc=$?; fi
}
if nows; then imm "$@"
else
  out=$(sqlite3 "$@" "$db" "$q"); rc=$?
  if [ "$rc" -ne 0 ] && nows; then imm "$@"; fi
fi
[ "$rc" -eq 0 ] || exit "$rc"
echo ok
if [ -n "$out" ]; then printf '%s\n' "$out"; fi`

// reviveAgySession: 대상 기계에서 이어 갈 agy 대화 id(없으면 빈 값 — 경고 한 줄 뒤 새 대화로)
func reviveAgySession() string {
	// 실제 경로(revivePhys — 대상 기계의 pwd -P, 여기서 EvalSymlinks로 풀 수 없다)와 레인 경로(wt — 심볼릭 링크를 낄 수 있다) 둘 다:
	// agy가 어느 꼴로 적었든 찾는다(결함 3eb94a742cf6)
	var paths []string
	for _, p := range []string{revivePhys, wt} {
		if p == "" || slices.Contains(paths, p) {
			continue
		}
		paths = append(paths, p)
		if u := (&url.URL{Path: p}).EscapedPath(); u != p { // workspace_uris는 file:// 꼴 — 경로의 빈칸·비-ASCII 등은 %로 적힌다
			paths = append(paths, u)
		}
	}
	o, r := xoutQ(append([]string{"sh", "-c", reviveAgySh, "hc-lane", rest.AgyTopSQL(paths...)}, rest.AgyFlags()...)...)
	head, body, _ := strings.Cut(o, "\n")
	why := ""
	switch {
	case r != 0:
		why = "대화 요약 DB 조회 실패(종료 " + strconv.Itoa(r) + ")"
	case head == "nodb":
		why = "대화 요약 DB 없음"
	case head == "nosqlite":
		why = "sqlite3 없음"
	case head != "ok":
		why = "조회 답 꼴이 다름"
	case reviveBorn <= 0:
		why = "작업 트리를 만든 때(.git 수정 시각)를 모름"
	}
	id := ""
	if why == "" {
		// 작업 트리를 만든 뒤 바뀐 대화만 — 같은 이름 앞 실행(같은 작업 트리 경로)의 대화를 잇지 않는다(ht-audit-fix-1212 K4 보완)
		if id = rest.AgyPick(rest.AgySince(rest.AgyRows(body), reviveBorn), paths...); id == "" {
			why = "이 작업 트리의 최상위 대화 없음(작업 트리를 만든 뒤 바뀐 것)"
		}
	}
	if why != "" {
		errf("hc-lane: --revive: agy 대화를 잇지 못함(%s%s) — 새 대화로 띄운다\n", why, onNote())
	}
	return id
}

// reviveEnv: 레인 환경의 이어 가기 한 낱말(laneEnvs) — agy는 --conversation=<id>, 그 밖은 Claude --resume=<id>. 이을 대화가 없으면 빈 값.
// agy 등호 꼴 실측(2026-12-09, 지휘 맥): `agy --conversation=nonexistent-conv-id-check -p "hi" --mode plan`이
// `error: conversation "nonexistent-conv-id-check" not found`를 냈다 — 등호 꼴 --conversation=<id>를 대화 id로 읽는다(결함 243e7b1d5b8b)
func reviveEnv() string {
	switch {
	case reviveSess == "":
		return ""
	case reviveKind == "agy":
		return "HC_LANE_CONTINUE=--conversation=" + reviveSess
	}
	return "HC_LANE_CONTINUE=--resume=" + reviveSess
}
