package main

// 2차 이상 감사가 앞 차수의 지적과 지휘 지시를 알고 시작하게 한다(2026-11-24 prev-findings-recheck — 2차 감사가 앞 판정을 모른 채
// 전체 diff를 처음부터 다시 봤다). 감사 틀 자리 {round} {prev_sha} {prev_report} {prev_verdict} {coord_notes}와 hc-fill note.

import (
	"fmt"
	"os"
	"strings"
)

// coordNotes <레인>: 지휘 지시 파일 — 레인 기계에서 판정 파일 옆.
// ponytail: 레인 정리가 지우지 않는다 — 같은 이름을 다시 쓰면 옛 지시도 보인다(글마다 시각 머리 줄). 잦아지면 clean에서 함께 지운다
func coordNotes(lane string) string {
	return "~/.local/share/hc-fill/verdicts/" + lane + "/coord-notes.md"
}

// hmlText: 감사 기록 16칸의 hml=<높음>.<중간>.<낮음> → 「높음 n·중간 n·낮음 n」(없으면 빈 값)
func hmlText(afl string) string {
	for _, f := range strings.Split(afl, ",") {
		if v, ok := strings.CutPrefix(f, "hml="); ok {
			if p := strings.Split(v, "."); len(p) == 3 && isDigits(p[0]) && isDigits(p[1]) && isDigits(p[2]) {
				return "높음 " + p[0] + "·중간 " + p[1] + "·낮음 " + p[2]
			}
		}
	}
	return ""
}

// aprev <aid>: 그 차수의 몇 차와, 같은 레인·같은 부모 실행에서 그보다 앞서 판정을 받은 마지막 차수(판정 없이 superseded 된 차수는 건너뜀)의
// sha·보고 경로·판정 수. 1차거나 앞 차수가 없으면 앞 값은 빈 값
func aprev(aid string) (rnd, sha, rep, hml string) {
	rows := readRows(AT)
	var cur Row
	for _, r := range rows {
		if r.NF() >= atNF && r.F(atID) == aid {
			cur = r
		}
	}
	if cur == nil {
		return
	}
	rnd = cur.F(atRound)
	for _, r := range rows {
		if r.F(atID) == aid {
			break
		}
		if r.NF() >= atNF && r.F(atLane) == cur.F(atLane) && r.F(atRun) == cur.F(atRun) {
			if h := hmlText(r.F(atFlags)); h != "" {
				sha, rep, hml = r.F(atSHA), "~/.local/share/hc-fill/reports/audit-"+r.F(atID)+".md", h
			}
		}
	}
	return
}

// aprevFill: 틀 t의 앞 차수 자리를 채운다. {coord_notes}는 레인 기계에 그 파일이 있을 때만 경로(못 보면 거짓 — 다음 바퀴에)
func aprevFill(t, aid, lane, m string) (string, bool) {
	rnd, sha, rep, hml := aprev(aid)
	t = strings.ReplaceAll(t, "{round}", rnd)
	t = strings.ReplaceAll(t, "{prev_sha}", sha)
	t = strings.ReplaceAll(t, "{prev_report}", rep)
	t = strings.ReplaceAll(t, "{prev_verdict}", hml)
	if !strings.Contains(t, "{coord_notes}") {
		return t, true
	}
	o, rc := onm(nil, m, `if [ -f "$d" ]; then echo Y; else echo N; fi`, coordNotes(lane))
	switch sub(o) {
	case "Y":
		return strings.ReplaceAll(t, "{coord_notes}", coordNotes(lane)), rc == 0
	case "N":
		return strings.ReplaceAll(t, "{coord_notes}", ""), rc == 0
	}
	return t, false
}

func init() { register("note", noteCmd) }

// hc-fill note <레인> <글|파일>: 지휘 지시를 레인 기계의 coord-notes.md에 덧붙이고(다음 감사가 {coord_notes}로 본다) 레인에도 hc send
func noteCmd(args []string) {
	if len(args) != 2 {
		usage()
	}
	lane, text := args[0], args[1]
	if isFile(text) {
		b, err := os.ReadFile(text)
		if err != nil {
			die("지시 파일을 못 읽음: %v", err)
		}
		text = string(b)
	}
	if text = strings.TrimSpace(text); text == "" {
		die("지시가 비었다")
	}
	r := qrow(lane)
	if r == nil {
		noLane(lane)
	}
	m, addr := r.F(qMach), r.F(qAddr)
	if st := r.F(qState); st == "wait" { // 막 뜨는 줄에 note → edit 헛걸음(재감사 L-3) — 다음 할 일을 정확히
		die("%s: 아직 안 떴다(대기) — 지시문에 넣으려면 hc-fill edit %s --brief <파일>(이어 할 일이면 hc-fill add --then %s), 곧 뜰 줄이면 뜬 뒤(hc-fill ls 상태 떠 있음) 다시 note", lane, lane, lane)
	} else if st != "up" || m == "" || m == "-" || addr == "" || addr == "-" {
		die("떠 있지 않은 레인이다(상태 %s): %s", st, lane)
	}
	if noteDeliver(lane, m, addr, text) != 0 {
		exit(1)
	}
	say("레인에 보냄 %s", addr)
}

// noteDeliver <레인> <기계> <주소> <글>: 지휘 지시를 레인 기계의 coord-notes.md에 덧붙이고(다음 감사가 {coord_notes}로 본다) 레인에 hc send —
// note와 add --then <떠 있는 레인>(thenUpPlan)이 같이 쓴다. 0 보냄 · 1 못 보냄(파일에는 남음, 까닭은 표준 오류). 파일을 못 쓰면 die(종료 1)
func noteDeliver(lane, m, addr, text string) int {
	nf := coordNotes(lane)
	if !coordNoteAdd(m, lane, text) {
		DRC = 1 // 검사 거절(2)이 아니라 쓰기 실패
		die("%s 에 지휘 지시를 쓰지 못함: %s", m, nf)
	}
	say("지휘 지시 남김 %s @%s %s", lane, m, nf)
	if !auSend(addr, "hc-fill 지휘 지시(다음 감사도 "+nf+" 로 본다): "+text) {
		fmt.Fprintf(os.Stderr, "hc-fill: 레인 %s 에 보내지 못함 — 파일에는 남았다\n", addr)
		return 1
	}
	return 0
}

// thenUp: add --then이 떠 있는 선행에 이어 보낼 지휘 지시(기계·주소·글)
type thenUp struct{ m, addr, text string }

// thenUpPlan <선행 줄> <이을 이름> <선행> <지시문>: add --then의 선행이 이미 떴다(대기열 잠금 안 — 확인만, 보내기는 잠금 밖 thenAdd).
// 아직 구현 중이면(그 줄의 마지막 보고 last.tsv가 제출·착지·정리됨·완료·주차가 아님 — 감사·병합으로 넘어가기 전, 주차는 이어 할 실행이
// 없다) note와 같은 길로 보낼 글을 돌려준다. 이미 넘어갔으면 거절(종료 2) — 같은 작업 트리에서 이어 할 수 없으니 --after로 새 레인.
// reviveEnded(revive.go)는 커밋 있는 완료를 끝으로 보지 않아(이어 띄울 일이 남음) 그대로 못 쓴다 — 여기는 완료면 감사가 시작된다
func thenUpPlan(row Row, tl, pre, brief string) *thenUp {
	m, addr := row.F(qMach), row.F(qAddr)
	for _, x := range readRows(DATA + "/last.tsv") {
		if x.F(lsName) != pre || (x.F(lsRID) != "" && x.F(lsRID) != row.F(qRID)) {
			continue
		}
		switch st := x.F(lsState); st {
		case "제출", "착지", "정리됨", "완료", "주차":
			refuse("%s: 이미 %s을 보고했다(감사·병합·주차로 넘어감 — 보낸 지시를 이어 할 실행이 없다) — 이어 할 일은 --after %s으로 새 레인", pre, st, pre)
		}
		break
	}
	if dash(m) == "-" || dash(addr) == "-" { // note도 주소가 없으면 못 보낸다 — 막다른 안내가 아니게(감사 L13)
		refuse("%s: 떠 있는데 기계·주소를 모른다(%s/%s) — hc-fill ls로 그 레인 터미널 주소를 본 뒤 hc send <주소> <글>, 또는 --after %s으로 새 레인", pre, m, addr, pre)
	}
	b, err := os.ReadFile(brief)
	body := strings.TrimSpace(string(b))
	if err != nil || body == "" {
		refuse("지시문을 읽지 못함(빈 파일이거나 못 읽음): %s", brief)
	}
	return &thenUp{m: m, addr: addr, text: "## 이어서: " + tl + "\n" + body}
}

// coordNoteAdd <기계> <레인> <글>: 레인 기계의 coord-notes.md에 「## <UTC 시각> 지휘」 머리 줄과 글을 덧붙인다(note·tell — 단계 글이 지휘 답을
// 이 머리 줄 시각으로 안다, movedAfter)
func coordNoteAdd(m, lane, text string) bool {
	in := "## " + utcnow() + " 지휘\n" + strings.TrimSpace(text) + "\n\n"
	_, rc := onm(strings.NewReader(in), m, `mkdir -p "${d%/*}" && cat >>"$d"`, coordNotes(lane))
	return rc == 0
}
