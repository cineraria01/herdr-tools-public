package main

// 이어 띄우기 --revive(2026-11-28 ht-lane-revive — 업계의 「같은 이름·같은 디스크로 다시 붙이기」: 일(작업 트리·가지·임대)과 실행(터미널)을
// 나눠, 죽은 실행만 새로 띄워 같은 작업 폴더에 붙인다). 작업 트리 만들기·설정 훅·실어 온 자료 풀기를 건너뛰고 작업 트리 파일에 손대지
// 않는다. 차례는 launchMain(reviveGate → 보통 띄우기의 나머지), 문서 docs/hc-lane/revive.md

import (
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"

	"herdr-tools/internal/rest"
	"herdr-tools/internal/workermac"
)

var (
	reviveLease string // 이어 쓸 임대 값(원격 없는 저장소면 빈 값 — 보통 띄우기와 같다)
	revivePhys  string // 대상 기계에서 작업 트리의 실제 경로(pwd -P — Claude가 대화 기록 폴더 이름을 이것으로 만든다)
	reviveSess  string // 이어 갈 레인 세션 id — 레인 환경 HC_LANE_CONTINUE=--resume=<id>(launchMain이 사본을 둔 뒤 reviveSession으로)
)

// reviveGate: 이어 띄워도 되는지 아무것도 쓰기 전에 본다 — 작업 트리·가지(아니면 11), 그 작업 트리를 쓰는 살아 있는 터미널(있으면 10,
// 목록을 모르면 1), 임대(주인이 다르면 10, 없으면 11)
func reviveGate() {
	reviveTree()
	ps, r := termPairs()
	if r != 0 {
		die("--revive: %s — 작업 트리 %s%s 를 쓰는 터미널을 모른다. 띄우지 않았다", termWhy(r), wt, onNote())
	}
	if busy := busyTerms(ps, false); len(busy) > 0 {
		errf("hc-lane: 이미 돎 — 살아 있는 터미널이 작업 트리 %s%s 를 쓴다(%s). 띄우지 않았다\n", wt, onNote(), strings.Join(busy, ", "))
		exit(10)
	}
	reviveLeaseGate()
}

// reviveHeadSh: 대상 기계에서 그 폴더가 작업 트리의 맨 위인지와 그 가지. 진행 중인 rebase는 HEAD가 떨어져 있어 git이 가지를 어느 작업
// 트리에도 걸지 않는다(2026-11-28 실측, git 2.56) — rebase의 head-name에서 읽는다. born: 작업 트리 .git의 수정 시각(초 — git worktree add가
// 만든 때, 리눅스 stat -c·맥 stat -f, 못 읽으면 빈 값)
const reviveHeadSh = `cd "$1" 2>/dev/null || { echo nodir; exit 0; }
t=$(git rev-parse --show-toplevel 2>/dev/null) && [ "$t" = "$(pwd -P)" ] || { echo notwt; exit 0; }
b=$(git symbolic-ref -q HEAD) || for d in rebase-merge rebase-apply; do
  f=$(git rev-parse --git-path "$d/head-name") && [ -f "$f" ] && b=$(cat "$f") && break
done
n=$(stat -c %Y "$t/.git" 2>/dev/null || stat -f %m "$t/.git" 2>/dev/null)
printf 'head %s\ndir %s\nborn %s\n' "$b" "$t" "$n"`

// reviveBorn: 작업 트리를 만든 때(ms, 모르면 0) — 이어 갈 대화는 이 뒤에 활동한 것만(같은 이름 앞 실행의 대화를 잇지 않는다, ht-audit-fix-1212 K4)
var reviveBorn float64

// reviveTree: 작업 트리가 있고 그 가지가 레인 가지여야 한다(아니면 11 — 다시 해도 같다). 실제 경로는 전역 revivePhys, 만든 때는 reviveBorn
func reviveTree() {
	o, r := xoutQ("sh", "-c", reviveHeadSh, "hc-lane", wt)
	o, tl, _ := strings.Cut(strings.TrimSpace(o), "\n")
	d, bn, _ := strings.Cut(tl, "\n")
	revivePhys = strings.TrimPrefix(d, "dir ")
	reviveBorn = 0
	if s, err := strconv.ParseInt(strings.TrimPrefix(bn, "born "), 10, 64); err == nil && s > 0 {
		reviveBorn = float64(s) * 1000
	}
	switch {
	case r != 0:
		die("--revive: 작업 트리 %s%s 를 확인하지 못했다(종료 %d) — 띄우지 않았다", wt, onNote(), r)
	case o == "nodir":
		refuse("--revive: 작업 트리가 없다: %s%s — 이어 띄울 것이 없다(새로 띄우려면 --revive 없이)", wt, onNote())
	case o == "notwt":
		refuse("--revive: %s%s 는 git 작업 트리(맨 위)가 아니다", wt, onNote())
	case o != "head refs/heads/"+branch:
		now := strings.TrimPrefix(strings.TrimPrefix(o, "head"), " refs/heads/")
		if strings.TrimSpace(now) == "" {
			now = "떨어진 HEAD"
		}
		refuse("--revive: 작업 트리 %s%s 의 가지가 %s 가 아니다(지금 %s)", wt, onNote(), branch, now)
	}
}

// reviveLeaseGate: 임대는 새로 잡지 않는다 — 지금 값의 주인이 같은 레인·같은 기계일 때만 그 값을 이어 쓴다(전역 reviveLease)
func reviveLeaseGate() {
	leaseBranch = branch
	lo, r := leaseX("show", name, "")
	switch {
	case r == 4 && lo == "no-origin":
		return
	case r != 0:
		die("--revive: 임대 refs/hc-lanes/%s 를 읽지 못했다(종료 %d) — 띄우지 않았다", name, r)
	case lo == "-":
		refuse("--revive: 임대 refs/hc-lanes/%s 가 없다 — 착지·clean으로 끝났거나 손으로 놓은 레인이다(이어 띄우지 않는다)", name)
	}
	sha, sub, _ := strings.Cut(lo, " ")
	if !sha40.MatchString(sha) || sub == "?" {
		die("--revive: 임대 refs/hc-lanes/%s 의 값을 읽지 못했다(%q) — 띄우지 않았다", name, cut(lo, 80))
	}
	if who := leaseWho(); !leaseOwnerOK(sub, name, who) {
		errf("hc-lane: 이미 돎 — 임대 refs/hc-lanes/%s 의 주인이 이 레인·기계(%s %s)가 아니다(%s). 띄우지 않았다\n", name, name, who, sub)
		exit(10)
	}
	reviveLease = sha
}

// leaseOwnerOK: 임대 제목 「hc-lane lease <레인> <기계> <UTC>」의 레인·기계가 같은가
func leaseOwnerOK(sub, lane, who string) bool {
	f := strings.Fields(sub)
	return len(f) == 5 && f[0] == "hc-lane" && f[1] == "lease" && f[2] == lane && f[3] == who
}

// reviveSessSh: 그 폴더의 대화 기록(<설정 폴더>/projects/<폴더 이름>/*.jsonl)을 새것부터 보고, 첫 사용자 줄의 글이 $2(이 레인 지시문 사본
// 경로, JSON 글 꼴)로 시작하는 첫 세션 id. 같은 폴더에는 같은 기계에서 뜬 감사(--read) 대화도 있어 「가장 새것」(--continue)이 아니라
// 레인 자신의 것을 고른다(감사 atp67l6 중간 1). 이어 간 세션도 첫 글이 그대로다(2026-11-28 실측 — --continue는 앞 대화를 복사한 새
// 파일, --resume은 같은 파일에 덧붙임). 그런 세션을 새것부터 모두 내되 $3(작업 트리의 .git — git worktree add가 만든 때)보다 새 파일만:
// 같은 이름 앞 실행(착지·정리 뒤 같은 경로에 다시 띄움)의 대화도 같은 폴더·같은 사본 경로라, 이번 실행이 대화를 남기기 전에 죽으면 그 옛
// 대화를 이어 붙였다(ht-audit-fix-1212 K4). 수정 시각은 메타 줄만 붙어도 밀리니 마지막 고르기는 활동 시각으로(reviveActive)
const reviveSessSh = `d=${CLAUDE_CONFIG_DIR:-$HOME/.claude}/projects/$1
[ -d "$d" ] || exit 0
[ -e "$3" ] || { echo "작업 트리 표지 $3 이 없다" >&2; exit 1; }
ls -t "$d" | while IFS= read -r f; do
  case $f in *.jsonl) ;; *) continue ;; esac
  [ "$d/$f" -nt "$3" ] || break
  if grep -m1 '"type":"user"' "$d/$f" | grep -qF -- "\"content\":\"$2"; then printf '%s\n' "${f%.jsonl}"; fi
done`

// reviveTailSh: 그 세션 기록의 크기(바이트) 한 줄, 끝 $3바이트, 끝 표지 END(바깥 출력 다듬기가 끝 줄바꿈을 지우지 않게)
const reviveTailSh = `f=${CLAUDE_CONFIG_DIR:-$HOME/.claude}/projects/$1/$2.jsonl
n=$(wc -c <"$f") || exit 1
echo $n
tail -c "$3" "$f" || exit 1
printf END`

// reviveActive: 세션 id가 작업 트리를 만든 뒤(reviveBorn) 활동했나 — 기록 끝을 받아 쓸기 판정과 같은 규칙(rest.TailActive: 끝의 메타 줄·
// away_summary를 건너뛴 마지막 timestamp 줄)으로. 꼴을 모르면(끝 줄 끊김 등) 수정 시각 — reviveSessSh가 이미 작업 트리보다 새 것만 냈으니 참.
// 모름을 「이음」으로 두는 까닭: --revive의 쓰는 때는 전원이 끊겨 레인만 죽은 때라(docs/hc-lane/revive.md) 끝 줄이 반쯤 쓰인 지금 실행 기록이
// 모름의 대부분이고, 앞 실행 기록이 작업 트리 뒤에 바뀌려면 그 세션을 쥔 프로세스가 살아 있어야 하는데 작업 트리는 쥔 프로세스가 없을 때만 지운다
// (clean·gc holdGate). 읽기 실패는 모름이 아니라 띄우지 않음(die)
func reviveActive(proj, id string) bool {
	o, r := xoutQ("sh", "-c", reviveTailSh, "hc-lane", proj, id, strconv.Itoa(rest.TailWindow))
	sz, body, ok := strings.Cut(o, "\n")
	n, err := strconv.ParseInt(strings.TrimSpace(sz), 10, 64)
	if r != 0 || !ok || err != nil || !strings.HasSuffix(body, "END") {
		die("--revive: 대화 기록 %s 의 끝을 읽지 못했다(종료 %d) — 띄우지 않았다", id, r)
	}
	b := []byte(strings.TrimSuffix(body, "END"))
	at, known := rest.TailActive(b, n > int64(len(b)))
	return !known || at >= reviveBorn
}

// reviveUsesClaude: 대화 이어 가기(Claude --resume·agy --conversation — HC_LANE_CONTINUE)를 쓸 명령인가. 에이전트 종류는 reviveKind에
// 둔다(reviveSession·reviveEnv가 그 종류의 길로). 다른 CLI(codex·grok·cursor)로 확인되고 명령에 HC_LANE_CONTINUE가 없으면 건너뛴다.
// (이름은 launch.go가 부르는 옛 이름 그대로 — agy도 참)
func reviveUsesClaude(rest []string) bool {
	reviveKind = workermac.AgentKind(rest)
	for _, a := range rest {
		if strings.Contains(a, "HC_LANE_CONTINUE") {
			return true
		}
	}
	return reviveKind == "" || reviveKind == "claude" || reviveKind == "agy"
}

// reviveSession: 대상 기계에서 이어 갈 레인 세션 id(없으면 빈 값 — 같은 지시문으로 새로). 모르면 띄우지 않는다. runBrief가 정해진 뒤에 부른다.
// agy는 그 대화 요약 DB에서(launchrevive_agy.go — 못 찾으면 경고 뒤 새로).
// shortcut: Claude는 아주 긴 폴더 이름(약 200자 넘음)을 잘라 해시를 붙인다 — 그 꼴은 찾지 못해 새로 시작한다(레인 경로가 그만큼 길어지면 고친다)
func reviveSession() string {
	if reviveKind == "agy" {
		return reviveAgySession()
	}
	p := revivePhys
	if p == "" {
		p = wt
	}
	var jb strings.Builder // Claude(JSON.stringify)처럼 <>&는 그대로
	enc := json.NewEncoder(&jb)
	enc.SetEscapeHTML(false)
	key := runBrief
	if contFrom != "" { // 대기열(hc-fill revive)은 사본을 스스로 두고 그 경로로 첫 지시를 준다 — 그 경로로 고른다
		key = contFrom
	}
	if err := enc.Encode(key); err != nil {
		die("--revive: 지시문 사본 경로를 JSON 글로 바꾸지 못했다: %v", err)
	}
	jr := strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(jb.String()), `"`), `"`)
	if reviveBorn <= 0 {
		die("--revive: 작업 트리 %s%s 를 만든 때(.git 수정 시각)를 읽지 못했다 — 이을 대화를 고르지 못해 띄우지 않았다", p, onNote())
	}
	o, r := xoutQ("sh", "-c", reviveSessSh, "hc-lane", claudeProj(p), jr, p+"/.git")
	if r != 0 {
		die("--revive: 대화 기록을 확인하지 못했다(종료 %d) — 띄우지 않았다", r)
	}
	for _, id := range lines(strings.TrimSpace(o)) {
		if reviveActive(claudeProj(p), id) {
			return id
		}
	}
	return ""
}

// claudeProj: Claude가 폴더 p의 대화 기록을 두는 projects 아래 이름 — 영숫자 밖의 글자마다 「-」(UTF-16 둘로 적는 글자는 둘, 2026-11-28 실측)
func claudeProj(p string) string {
	var b strings.Builder
	for _, r := range p {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r > 0xFFFF:
			b.WriteString("--")
		default:
			b.WriteByte('-')
		}
	}
	return b.String()
}

// reviveSteps: 지시문 사본 끝에 붙는 「재시동 뒤 이어 가기」 절
func reviveSteps(w io.Writer) {
	fmt.Fprint(w, "### 재시동 뒤 이어 가기 (hc-lane --revive가 채움)\n")
	fmt.Fprint(w, "- 앞 실행(터미널)이 죽은 뒤 같은 작업 트리·가지·임대로 다시 떴다. 일을 잇기 전에 차례대로:\n")
	fmt.Fprint(w, "1. git status와 진행 중인 rebase·merge(git status 첫 줄)를 먼저 본다 — 진행 중이면 그것부터 마저 푼다\n")
	fmt.Fprint(w, "2. 반쯤 쓴 파일을 확인한다(git diff · git diff --cached · 추적 안 된 파일). 되돌리거나 stash·reset·checkout·clean 하지 않는다\n")
	fmt.Fprintf(w, "3. 이 레인의 마지막 보고(hc-lane events --lane %s 의 끝 줄)가 「완료」이고 그 sha가 지금 HEAD와 같으면 같은 줄(hc-lane report 완료 HEAD \"<한 줄>\")을 이 실행으로 한 번 더 부르고 턴을 끝내 판정을 기다린다(감사는 실행마다 열려 앞 실행의 판정은 이 실행에 오지 않는다) — 아니면 위 지시문대로 이어서 일한다\n", name)
}
