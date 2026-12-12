package main

// 되돌려준 레인 터미널 닫기(ht-return-1213, 2026-12-13 — 변경 없이 반납한 받은편지 레인 7건이 8시간 넘게 Herdr에 남았다). 받은편지 레인이
// 「막힘」(중복·이미 해결·다른 곳 인계 — 결과: 넘김)으로 끝나면 대기열이 결과를 요청자에게 되돌려 주고 줄 끝 칸을 「되돌려줌」으로 적는다
// (rowend.go — 그 이름은 다시 띄우지 않는다: inbox.go 「이미 끝난 이름」, edit.go). 그 반납 확정은 대기열 기계(장부 inbox.tsv sent·끝 칸)에만
// 있고 레인 기계에는 표식이 없어, 레인 기계 hc-sweep은 착지 증거(사건·refs/hc-landed)가 없는 그 작업 트리를 「착지 증거 없음」(모름)으로 보고
// 터미널을 R2·R3 모두 남긴다(judge.go wtKept). 그래서 반납을 아는 대기열이 주차·반송과 같은 길(endLater — 같은 실행·마지막 보고·쉼·조용함 →
// kill → 그 기계 hc-sweep --later → hc-lane clean)로 닫는다. 닫기 전 문(sentGate): hc-sweep 작업 트리 길과 같은 30분 쉼(status_ms), 지금 쉼이
// 막힘 보고 뒤에 시작돼 결과를 되돌려 주기 전에 끝난 그 턴인가(되돌려 준 뒤 상태가 바뀌었으면 다시 쓴 터미널 — 남김), 레인 기계의 지켜 둠
// 목록·커밋 안 된 변경·멈춘 git 작업·HEAD가 원격 기본 가지에 듦. kill 직전 터미널을 다시 읽는다(endCloseIf). 작업 트리를 지우는 것은 그 뒤
// clean이 따로 다시 본다(변경·미병합이면 멈춤). 모르면 닫지 않는다 — 다음 바퀴에 다시 본다

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/hcjson"
)

// sentRestMin: 닫기 전 쉼 — hc-sweep이 작업 트리 레인을 착지 정리 길로 보는 쉼(cmd/hc-sweep terminals.go의 30분)과 같다
const sentRestMin = 30

// sentAtRes: 되돌려 준 시각(끝 칸 At — 장부 inbox.tsv 바꾼 시각 「2006-01-02T15:04」, stSentAt)의 정밀도(초). 분 아래를 버린 값이라 실제로
// 되돌려 준 때는 [At, At+60) — 그 끝 뒤에 상태가 바뀌었을 때만 「되돌려 준 뒤 다시 씀」이 확실하다(지휘 실측 7건: status_ms 15:32:43 → 장부 15:32 등)
const sentAtRes = 60

// sentGateSh: 레인 기계에서($d 작업 트리) 지켜 둠 목록 원문을 KEEP·ENDKEEP 줄 사이에(파일이 없으면 NOKEEP 한 줄 — 못 읽으면 종료 3), 마지막
// 줄에 「OK」 또는 남길 까닭. 멈춘 git 작업·.qa 보관물은 hc-sweep keepScript(detached.go)와 같은 물음, 기본 가지는 origin/HEAD(없으면
// origin/main) — clean의 「기준에 들었나」와 같은 물음
const sentGateSh = `k=$HOME/.claude-tasks/keep
if [ -e "$k" ] || [ -L "$k" ]; then echo KEEP; cat "$k" || exit 3; echo; echo ENDKEEP; else echo NOKEEP; fi
cd "$d" 2>/dev/null || { echo "모름(작업 트리에 못 들어감)"; exit 0; }
s=$(git status --porcelain --untracked-files=all) || { echo "모름(git status)"; exit 0; }
[ -z "$s" ] || { echo "커밋 안 된 변경·새 파일"; exit 0; }
g=$(git rev-parse --absolute-git-dir) || { echo "모름(git rev-parse)"; exit 0; }
for f in rebase-merge rebase-apply MERGE_HEAD CHERRY_PICK_HEAD REVERT_HEAD BISECT_LOG sequencer; do
  if [ -e "$g/$f" ] || [ -L "$g/$f" ]; then echo "멈춘 git 작업($f)"; exit 0; fi
done
q=$(find . -path ./.git -prune -o -type d -name .qa -print -prune) || { echo "모름(find .qa)"; exit 0; }
[ -z "$q" ] || { echo "보관물 .qa 있음"; exit 0; }
b=$(git symbolic-ref -q --short refs/remotes/origin/HEAD) || b=origin/main
git merge-base --is-ancestor HEAD "$b"
case $? in
0) echo OK ;;
1) echo "착지 전 커밋(HEAD가 $b 에 없음)" ;;
*) echo "모름(git merge-base $b)" ;;
esac`

// sentGate <기계> <레인> <되돌려 준 초>: endCloseIf의 문 — 빈 값이면 닫아도 됨
func sentGate(m, n string, sentAt int64) func(hcjson.Terminal, string) string {
	return func(t hcjson.Terminal, last string) string {
		if !strings.HasSuffix(t.Cwd, ".wt/"+n) || !strings.HasPrefix(t.Cwd, "/") {
			return "작업 트리 모름(cwd " + dash(t.Cwd) + ")"
		}
		var sm float64
		if json.Unmarshal(t.Raw["status_ms"], &sm) != nil || sm <= 0 {
			return "모름(status_ms 없음)"
		}
		if idle := time.Since(time.UnixMilli(int64(sm))); idle < sentRestMin*time.Minute {
			return fmt.Sprintf("쉰 지 %d분(%d분 전)", int(idle.Minutes()), sentRestMin)
		}
		rep, err := time.Parse(time.RFC3339, evF(last, evTime))
		switch {
		case err != nil || sentAt <= 0:
			return "모름(막힘 보고·되돌려 준 시각)"
		case int64(sm) < rep.UnixMilli():
			return "모름(지금 쉼이 막힘 보고보다 앞섬)"
		case int64(sm) >= (sentAt+sentAtRes)*1000:
			return "보고 뒤 다시 씀(결과를 되돌려 준 뒤 상태가 바뀜)"
		}
		out, rc := onm(nil, m, sentGateSh, t.Cwd)
		if rc != 0 {
			return fmt.Sprintf("모름(레인 기계 확인 종료 %d)", rc)
		}
		v := strings.TrimSpace(out)
		if i := strings.LastIndexByte(v, '\n'); i >= 0 {
			v = v[i+1:]
		}
		switch hit, known := keepHas(out, n, t.Address[strings.LastIndexByte(t.Address, '/')+1:]); {
		case !known:
			return "모름(지켜 둠 목록 판독)"
		case hit:
			return "보호: keep 목록"
		}
		if v != "OK" {
			return dash(v)
		}
		return ""
	}
}

// keepHas: sentGateSh 출력의 KEEP·ENDKEEP 사이(지켜 둠 목록 원문)에 이름·주소가 있나 — hc-sweep keepList와 같은 꼴(# 줄 빼고 앞뒤 빈칸 뺀 줄).
// 첫 표식 줄이 NOKEEP이면 목록 없음, 표식이 없거나 끝(ENDKEEP)을 못 보면 known=false(모름 — 닫지 않는다). 줄 끝 CR은 뺀다(rest.Parse와 같음)
func keepHas(out, name, addr string) (hit, known bool) {
	ls := strings.Split(out, "\n")
	for i := range ls {
		ls[i] = strings.TrimSuffix(ls[i], "\r")
	}
	from, no := slices.Index(ls, "KEEP"), slices.Index(ls, "NOKEEP")
	if no >= 0 && (from < 0 || no < from) {
		return false, true
	}
	to := -1
	for i := len(ls) - 1; i > from && from >= 0; i-- {
		if ls[i] == "ENDKEEP" {
			to = i
			break
		}
	}
	if from < 0 || to < 0 {
		return false, false
	}
	for _, l := range ls[from+1 : to] {
		if !strings.HasPrefix(l, "#") && (strings.TrimSpace(l) == name || strings.TrimSpace(l) == addr) {
			return true, true
		}
	}
	return false, true
}

// sentCloseTick: run 바퀴 — 끝 칸이 「되돌려줌」인 줄(rowEnd — 끝을 정하는 곳은 rowEndJudge 하나)의 그 주소에 같은 이름 터미널이 쉬고 있으면
// 마지막 보고 「막힘」인 그 실행을 닫는다. 표(TERMS)에서 일하는 터미널·다른 이름은 원격을 부르지 않고 건너뛴다
func sentCloseTick() {
	if EVBAD {
		return
	}
	now := time.Now()
	old := map[string][2]string{} // 줄 열쇠 → (본 초, 남긴 까닭)
	for _, l := range readLines(sentMemoFile()) {
		if f := strings.Split(l, "\t"); len(f) == 5 {
			old[strings.Join(f[:3], "\t")] = [2]string{f[3], f[4]}
		}
	}
	var memo []string
	for _, r := range qRows() {
		e, ok := rowEnd(r)
		n, a, m := r.F(qName), r.F(qAddr), r.F(qMach)
		if !ok || e.Kind != endSent || n == "" || a == "" || a == "-" || m == "" || m == "-" || !sentIdle(a, n) {
			continue
		}
		key := strings.Join([]string{n, dash(r.F(qRID)), a}, "\t")
		if p, seen := old[key]; seen && !dry {
			if at, err := strconv.ParseInt(p[0], 10, 64); err == nil && at <= now.Unix() && now.Sub(time.Unix(at, 0)) < sentRecheck {
				memo = append(memo, key+"\t"+p[0]+"\t"+p[1]) // 그 사이 다시 묻지 않는다(hc get·원격 0)
				continue
			}
		}
		gone, why := endLaterIf(n, a, m, sentGate(m, n, e.At), "막힘")
		switch {
		case gone:
			if why == "" {
				say("되돌려준 레인 터미널 닫음 %s (%s) — 작업 트리는 그 기계 hc-sweep 다음 바퀴", a, n)
			}
		case why != "dry-run":
			why = strings.NewReplacer("\t", " ", "\n", " ").Replace(why)
			if p, seen := old[key]; dry || !seen || sentWhyKind(p[1]) != sentWhyKind(why) { // 남김은 까닭이 바뀔 때 한 번(조용히 남지 않게, 쌓이지도 않게)
				say("%s되돌려준 레인 터미널 남김 %s (%s): %s — %d분마다 다시 본다", P, a, n, why, int(sentRecheck.Minutes()))
			}
			memo = append(memo, key+"\t"+strconv.FormatInt(now.Unix(), 10)+"\t"+why)
		}
	}
	if !dry && (len(memo) > 0 || len(old) > 0) {
		text := ""
		if len(memo) > 0 {
			text = strings.Join(memo, "\n") + "\n"
		}
		if err := writeAtomic(sentMemoFile(), text); err != nil {
			fmt.Fprintf(os.Stderr, "hc-fill: %v\n", err)
		}
	}
}

// sentRecheck: 남긴 반납 줄을 다시 볼 사이 — 레인 기계 hc-sweep 바퀴(5분)와 같다. 보호가 풀리면(지켜 둠에서 뺌·변경 정리) 이만큼 안에 다시 판정해
// 닫는다(영구 차단 없음). 그 사이 바퀴는 그 줄에 hc get·원격을 부르지 않는다(감사 atpxwmn-bbi2z1 중간 1 — 1분 바퀴마다 원격 git·find)
const sentRecheck = 5 * time.Minute

// sentMemoFile: 남긴 반납 줄 기억 「레인 줄ID 주소 본초 까닭」 — 지금 반납 후보만 다시 쓴다(닫힌·사라진 줄은 빠진다). 주소 칸(scAddr)은
// 기계 이름 바꾸기가 고친다(renametable.go)
func sentMemoFile() string { return DATA + "/sentclose.tsv" }

// scAddr: sentclose.tsv의 주소 칸(1부터)
const scAddr = 3

// sentWhyKind: 남김 까닭의 종류(숫자를 뺀 글) — 「쉰 지 12분」→「쉰 지 13분」처럼 숫자만 바뀐 것은 같은 까닭
func sentWhyKind(why string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return -1
		}
		return r
	}, why)
}

// sentIdle: 이번 바퀴 표에 그 주소·이름의 터미널이 쉬고 있나(done·idle, 또는 hc keep이 셸만 남겨 상태 없음 — endCloseIf가 다시 가른다)
func sentIdle(a, n string) bool {
	for _, t := range TERMS {
		if t.Addr == a {
			return t.Name == n && (t.Status == "done" || t.Status == "idle" || t.Status == "" || t.Status == "-")
		}
	}
	return false
}
