package main

// agy 레인 이어 띄우기(ht-group-lead-hardening A-3, docs/hc-lane/revive.md 「agy」): Claude 레인은 대화 기록 파일에서 레인 세션을 골라
// --resume=<id>로 잇는다(launchrevive.go). agy 레인은 대상 기계의 agy 대화 요약 DB(~/.gemini/antigravity-cli/conversation_summaries.db)에서
// 그 작업 트리(실제 경로)를 workspace_uris에 담은 가장 새 최상위 대화를 골라 같은 환경 계약 HC_LANE_CONTINUE=--conversation=<id>로 잇는다.
// SQL·고르기·sqlite3 인자는 쉼 판정과 같은 꾸러미(internal/rest agy.go) 한 곳 — 여기는 대상 기계(--on이면 hc exec)에서 셸로 돌릴 뿐이다.
// 못 찾거나 조회가 실패하면 경고 한 줄만 찍고 새 대화로 띄운다(Claude 쪽은 확인 실패면 띄우지 않는다 — agy 쪽은 지시문 사본의 「재시동 뒤
// 이어 가기」 절이 작업 트리에서 일을 잇게 한다)

import (
	"net/url"
	"strconv"
	"strings"

	"herdr-tools/internal/rest"
)

// reviveKind: 이어 띄울 실행 명령의 에이전트 종류(workermac.AgentKind — reviveUsesClaude가 정한다)
var reviveKind string

// reviveAgySh: 대상 기계에서 agy 대화 요약 DB를 읽기 전용으로 조회 — 첫 줄 ok(그 뒤 sqlite3 출력)·nodb·nosqlite. $1 SQL, 나머지는 sqlite3 인자.
// 체크포인트 완료 후 -wal/-shm이 없는 WAL DB는 macOS Apple sqlite3 3.54.0에서 -readonly 일반 경로로 열리지 않아(RC=1),
// -wal/-shm 부재 확인 시에만 immutable=1 URI로 폴백하고 조회 도중 -wal/-shm이 생기면 일반 -readonly로 1회 재시도한다.
const reviveAgySh = `db=$HOME/` + rest.AgyRel + `/conversation_summaries.db
[ -f "$db" ] || { echo nodb; exit 0; }
command -v sqlite3 >/dev/null 2>&1 || { echo nosqlite; exit 0; }
q=$1; shift
out=$(sqlite3 "$@" "$db" "$q"); rc=$?
if [ "$rc" -ne 0 ] && [ ! -e "$db-wal" ] && [ ! -e "$db-shm" ]; then
  uri=$(printf '%s\n' "$db" | sed 's/%/%25/g; s/?/%3F/g; s/#/%23/g')
  out=$(sqlite3 "$@" "file:${uri}?mode=ro&immutable=1" "$q"); rc=$?
  if [ "$rc" -eq 0 ] && { [ -e "$db-wal" ] || [ -e "$db-shm" ]; }; then
    out=$(sqlite3 "$@" "$db" "$q"); rc=$?
  fi
fi
[ "$rc" -eq 0 ] || exit "$rc"
echo ok
if [ -n "$out" ]; then printf '%s\n' "$out"; fi`

// reviveAgySession: 대상 기계에서 이어 갈 agy 대화 id(없으면 빈 값 — 경고 한 줄 뒤 새 대화로)
func reviveAgySession() string {
	p := revivePhys
	if p == "" {
		p = wt
	}
	paths := []string{p}
	if u := (&url.URL{Path: p}).EscapedPath(); u != p { // workspace_uris는 file:// 꼴 — 경로의 빈칸 등은 %로 적힌다
		paths = append(paths, u)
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
	}
	id := ""
	if why == "" {
		if id = rest.AgyPick(rest.AgyRows(body), paths...); id == "" {
			why = "이 작업 트리의 최상위 대화 없음"
		}
	}
	if why != "" {
		errf("hc-lane: --revive: agy 대화를 잇지 못함(%s%s) — 새 대화로 띄운다\n", why, onNote())
	}
	return id
}

// reviveEnv: 레인 환경의 이어 가기 한 낱말(laneEnvs) — agy는 --conversation=<id>, 그 밖은 Claude --resume=<id>. 이을 대화가 없으면 빈 값
func reviveEnv() string {
	switch {
	case reviveSess == "":
		return ""
	case reviveKind == "agy":
		return "HC_LANE_CONTINUE=--conversation=" + reviveSess
	}
	return "HC_LANE_CONTINUE=--resume=" + reviveSess
}
