package main

// ht-defect-decide(2026-12-03): 사람·지휘가 정한 것을 장부에(defect decide keep|noise|fixed <sha>|reopen --why) · 요청 쓰기가 실패하면
// 장부를 「레인」으로 바꾸지 않음 · 이미 그렇게 걸린 「레인」(이름이 받은편지·대기열·사건 어디에도 없고 요청에서 하루 지남)은 scan이 「열림」으로

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// riskSig: 위험 영역 결함 하나를 넣고 dispatch 한 번 — 「결정 필요」와 막힘 한 번. 열쇠를 돌려준다
func riskDefect(r *dRig, sig string) string {
	r.t.Helper()
	s := man(sig)
	s.tool = "cmd/hc-merger/culprit.go"
	r.add(s)
	r.run()
	if st, _ := r.status(sig); st != "결정 필요" || len(r.lane()) != 1 {
		r.t.Fatalf("준비: 결정 필요·막힘 한 번이어야: %s %v", st, r.lane())
	}
	return askJSON(r.t, "SELECT k FROM defects WHERE sig = '"+sig+"'")[0]["k"].(string)
}

// seeMore: 같은 결함을 n번 더 본다(새 봄, 지금)
func seeMore(r *dRig, sig, tool string, n int) {
	r.t.Helper()
	for i := 0; i < n; i++ {
		s := man(sig)
		s.tool, s.obs, s.at = tool, fmt.Sprintf("more-%s-%d-%d", sig, time.Now().UnixNano(), i), time.Now().Unix()
		r.add(s)
	}
}

// keep: 결정 필요 → 둠. 다시 보여도(7일이 지나도) 결정 필요로 안 올리고 막힘·요약도 없다. 결정한 사람·까닭은 show에. 크게 늘면(잡음과 같은
// noiseSurge 기준 — 결정 뒤 noiseSurge번 넘고 앞 횟수 이상) 다시 열림 → 다시 결정 필요
func TestDefectDecideKeep(t *testing.T) {
	r := newDRig(t)
	k := riskDefect(r, "w1")
	t.Setenv("HERDR_TOOLS_BY", "지휘-t3yx")
	o, e, rc := defectCall(t, "decide", k[:8], "keep", "--why", "옛 wt 작업 트리 — 보존(keep 목록에 넣음)")
	if rc != 0 || !strings.Contains(o, "결정 필요 → 둠") {
		t.Fatalf("decide keep: %d %s%s", rc, o, e)
	}
	if st, _ := r.status("w1"); st != "둠" {
		t.Fatalf("상태: %s", st)
	}
	o, _, _ = defectCall(t, "show", k[:8])
	if !strings.Contains(o, "결정") || !strings.Contains(o, "keep → 둠") || !strings.Contains(o, "지휘-t3yx") || !strings.Contains(o, "보존(keep 목록에 넣음)") {
		t.Fatalf("show에 결정 기록 없음:\n%s", o)
	}
	o, _, _ = defectCall(t, "ls")
	if !strings.Contains(o, "둠 1") || !strings.Contains(o, "결정 필요 0") {
		t.Fatalf("ls 첫 줄:\n%s", o)
	}
	seeMore(r, "w1", "cmd/hc-merger/culprit.go", 3)
	r.sql("UPDATE defect_acts SET at = at - 8*86400 WHERE act LIKE 'dec:%'") // 7일이 지나도 keep은 다시 열지 않는다
	seeMore(r, "w1", "cmd/hc-merger/culprit.go", 1)
	r.run()
	if st, _ := r.status("w1"); st != "둠" || len(r.lane()) != 1 || len(r.reqs()) != 0 {
		t.Fatalf("keep 뒤 다시 봐도 둠·알림 없음이어야: %s %v %v", st, r.lane(), r.reqs())
	}
	seeMore(r, "w1", "cmd/hc-merger/culprit.go", noiseSurge)
	out := r.run()
	if st, _ := r.status("w1"); st != "결정 필요" || !strings.Contains(out, "다시") {
		t.Fatalf("크게 늘면 다시 열림 → 결정 필요여야: %s\n%s", st, out)
	}
}

// noise → 잡음(분류 없이 정해도 결정 때가 7일 기준), reopen → 열림, fixed <sha> → 닫힘(sha) — 그 뒤 다시 보이면 구조 필요. 인자 틀림은 종료 2
func TestDefectDecideNoiseReopenFixed(t *testing.T) {
	r := newDRig(t)
	k := riskDefect(r, "n1")
	if _, e, rc := defectCall(t, "decide", k[:8], "noise", "--why", "바깥 원인"); rc != 0 {
		t.Fatalf("noise: %d %s", rc, e)
	}
	if st, _ := r.status("n1"); st != "잡음" {
		t.Fatalf("잡음이어야: %s", st)
	}
	r.run()
	if st, _ := r.status("n1"); st != "잡음" {
		t.Fatalf("다시 안 봤으면 잡음 그대로: %s", st)
	}
	r.sql("UPDATE defect_acts SET at = at - 8*86400 WHERE act LIKE 'dec:%'")
	seeMore(r, "n1", "cmd/hc-merger/culprit.go", 1)
	r.run()
	if st, _ := r.status("n1"); st != "결정 필요" {
		t.Fatalf("잡음으로 정한 뒤 7일 지나 다시 보임 → 다시 열림(위험 영역이라 결정 필요): %s", st)
	}
	if _, _, rc := defectCall(t, "decide", k[:8], "reopen", "--why", "다시 본다"); rc != 0 {
		t.Fatal("reopen 실패")
	}
	if st, _ := r.status("n1"); st != "열림" {
		t.Fatalf("reopen → 열림: %s", st)
	}
	if _, _, rc := defectCall(t, "decide", k[:8], "fixed", "ABCDEF1234", "--why", "손으로 고침"); rc != 0 {
		t.Fatal("fixed 실패")
	}
	x := askJSON(t, "SELECT status, fix_sha, fix_at FROM defects WHERE k = '"+k+"'")[0]
	if x["status"] != "닫힘" || x["fix_sha"] != "abcdef1234" || x["fix_at"].(float64) == 0 {
		t.Fatalf("fixed → 닫힘·sha: %v", x)
	}
	s := man("n1")
	s.tool, s.obs, s.at = "cmd/hc-merger/culprit.go", "after-fix", time.Now().Unix()+5
	r.add(s)
	if st, _ := r.status("n1"); st != "구조 필요" {
		t.Fatalf("고쳤다 한 뒤 다시 보임 → 구조 필요: %s", st)
	}
	for _, a := range [][]string{
		{"decide", k[:8], "drop", "--why", "x"},               // 모르는 결정
		{"decide", k[:8], "keep"},                             // 까닭 없음
		{"decide", k[:8], "keep", "--why", " "},               // 빈 까닭
		{"decide", k[:8], "fixed", "--why", "x"},              // sha 없음
		{"decide", k[:8], "fixed", "zz12345", "--why", "x"},   // sha 꼴 아님
		{"decide", "k'; DROP", "keep", "--why", "x"},          // 열쇠 꼴 아님
		{"decide", k[:8], "keep", "--why", "x", "--who", "y"}, // 모르는 인자
	} {
		if _, _, rc := defectCall(t, a...); rc != 2 {
			t.Errorf("%v: 종료 %d(2여야)", a, rc)
		}
	}
	if _, e, rc := defectCall(t, "decide", "00000000", "keep", "--why", "x"); rc != 1 || !strings.Contains(e, "0개") {
		t.Errorf("없는 열쇠: %d %s", rc, e)
	}
}

// 요청 쓰기 실패(받은편지 .req 못 씀) → 장부는 열림 그대로·종료 1, 다음 부름에 같은 이름으로 다시 놓고 그때 레인
func TestDispatchPostFailStaysOpen(t *testing.T) {
	r := newDRig(t)
	r.add(man("z1"))
	r.run()
	for n := range r.triOpen() {
		r.triDone(n, triNewText)
	}
	ok := putFile
	putFile = func(p string, b []byte) error {
		if strings.HasSuffix(p, ".req") {
			return fmt.Errorf("시험: 디스크 가득")
		}
		return ok(p, b)
	}
	var o, e bytes.Buffer
	if rc := run([]string{"dispatch"}, strings.NewReader(""), &o, &e); rc != 1 || !strings.Contains(o.String(), "요청 못 씀") {
		t.Fatalf("쓰기 실패는 종료 1·한 줄: %d %s%s", rc, o.String(), e.String())
	}
	putFile = ok
	if st, fl := r.status("z1"); st != "열림" || fl != "" || len(r.reqs()) != 0 {
		t.Fatalf("실패면 장부 그대로(열림, 고침 레인 없음): %s %q %v", st, fl, r.reqs())
	}
	r.run()
	st, name := r.status("z1")
	if g := r.reqs(); st != "레인" || len(g) != 1 || g[0] != name || !strings.HasSuffix(name, "-1") {
		t.Fatalf("다음 부름에 같은 이름(-1)으로 놓고 레인: %s %s %v", st, name, g)
	}
	if a := askJSON(t, "SELECT state FROM defect_acts WHERE act = 'req:"+name+"'"); len(a) != 1 || a[0]["state"] != "보냄" {
		t.Errorf("기록 보냄: %v", a)
	}
}

// 감사 atpgaua 중간 1: 받은편지에 놓은 뒤 장부 적기가 실패하고(DB 못 씀) 그사이 낮음 묶음의 hits 차례가 바뀌어도 — 묶음 이름은 첫 줄 열쇠에서
// 나오니 새로 지으면 다른 이름이 된다 — 다음 부름은 잡아 둔 이름(기록 「쓰는 중」)으로 잇는다: 요청 하나·같은 이름·장부 레인
func TestDispatchPostedThenLedgerFails(t *testing.T) {
	r := newDRig(t)
	txt := "# 감사\n## 지적\n### 낮음 1 — 낮은 것 하나 — `cmd/hc-fill/f1.go`\n### 낮음 2 — 낮은 것 둘 — `cmd/hc-fill/f2.go`\n"
	ss := auditSightings([]report{{aid: "a7", lane: "lane-y", machine: "ctl", round: 1, at: time.Now().Add(-time.Hour).Unix(), text: txt}},
		map[string]bool{"lane-y": true})
	r.add(ss...)
	ok := putFile
	putFile = func(p string, b []byte) error {
		err := ok(p, b)
		if strings.HasSuffix(p, ".req") {
			os.Chmod(r.db, 0o444) // 놓은 뒤 장부 적기 실패
		}
		return err
	}
	var o, e bytes.Buffer
	if rc := run([]string{"dispatch"}, strings.NewReader(""), &o, &e); rc != 1 {
		t.Fatalf("장부 적기 실패는 종료 1: %d %s%s", rc, o.String(), e.String())
	}
	putFile = ok
	if err := os.Chmod(r.db, 0o644); err != nil {
		t.Fatal(err)
	}
	first := r.reqs()
	if len(first) != 1 {
		t.Fatalf("받은편지에 하나 놓였어야: %v", first)
	}
	rows := askJSON(t, "SELECT source, sig, tool, title, evidence FROM defects ORDER BY hits, k")
	last := rows[len(rows)-1] // 지금 첫 줄이 아닌 쪽을 더 보게 해 hits 차례를 뒤집는다
	for i := 0; i < 3; i++ {
		r.add(sighting{source: last["source"].(string), sig: last["sig"].(string), tool: last["tool"].(string), title: last["title"].(string),
			evidence: last["evidence"].(string), obs: fmt.Sprintf("more-%d", i), at: time.Now().Unix()})
	}
	r.run()
	if g := r.reqs(); len(g) != 1 || g[0] != first[0] {
		t.Fatalf("요청은 하나·같은 이름이어야: %v (처음 %v)", g, first)
	}
	if x := askJSON(t, "SELECT DISTINCT status, fix_lane FROM defects"); len(x) != 1 || x[0]["status"] != "레인" || x[0]["fix_lane"] != first[0] {
		t.Fatalf("묶음 둘 다 그 이름으로 레인: %v", x)
	}
}

// 옛 판이 남긴 「쓰는 중」(장부는 이미 레인) — 같은 이름으로 이어 놓는다. 이어 놓기가 실패하면 잡은 기록을 지우고 장부를 열림으로 돌리고
// (걸려 있지 않게) 나머지 단계(요약 줄)는 돈다
func TestDispatchResumeLegacy(t *testing.T) {
	for _, fail := range []bool{false, true} {
		r := newDRig(t)
		r.add(man("y1"))
		k := askJSON(t, "SELECT k FROM defects WHERE sig = 'y1'")[0]["k"].(string)
		name := "ht-dfx-" + k[:6] + "-1"
		r.sql(fmt.Sprintf("CREATE TABLE IF NOT EXISTS defect_acts(k TEXT NOT NULL, act TEXT NOT NULL, at INTEGER NOT NULL, name TEXT NOT NULL DEFAULT '', "+
			"state TEXT NOT NULL DEFAULT '', kind TEXT NOT NULL DEFAULT '', note TEXT NOT NULL DEFAULT '', PRIMARY KEY(k, act)); "+
			"INSERT INTO defect_acts VALUES('%s', 'req:%s', %d, '%s', '쓰는 중', '보통 herdr-tools', ''); "+
			"UPDATE defects SET status = '레인', fix_lane = '%s' WHERE k = '%s';", k, name, time.Now().Unix(), name, name, k))
		if !fail {
			r.run()
			if g := r.reqs(); len(g) != 1 || g[0] != name {
				t.Fatalf("같은 이름으로 마저: %v", g)
			}
			if a := askJSON(t, "SELECT state FROM defect_acts WHERE act = 'req:"+name+"'"); a[0]["state"] != "보냄" {
				t.Errorf("기록 보냄: %v", a)
			}
			continue
		}
		ok := putFile
		putFile = func(p string, b []byte) error {
			if strings.HasSuffix(p, ".req") {
				return fmt.Errorf("시험: 받은편지 못 씀")
			}
			return ok(p, b)
		}
		var o, e bytes.Buffer
		rc := run([]string{"dispatch"}, strings.NewReader(""), &o, &e)
		putFile = ok
		if rc != 1 || !strings.Contains(o.String(), "요청 못 씀 "+name) || !strings.Contains(o.String(), "미룸") {
			t.Fatalf("이어 놓기 실패도 나머지는 돈다(종료 1·요약 줄): %d\n%s%s", rc, o.String(), e.String())
		}
		if st, _ := r.status("y1"); st == "레인" || len(r.reqs()) != 0 || len(askJSON(t, "SELECT 1 AS x FROM defect_acts WHERE act = 'req:"+name+"'")) != 0 {
			t.Fatalf("실패면 레인에 걸려 있지 않고(%s) 잡은 이름도 지움: %v", st, r.reqs())
		}
	}
}

// 「레인」인데 그 고침 레인 이름이 받은편지·대기열·사건 어디에도 없고 요청에서 하루 지남 → scan이 열림(고침 레인 지움). 하나라도 있거나 하루 안이면 그대로
func TestDefectScanStaleLane(t *testing.T) {
	r := newDRig(t)
	old := time.Now().Add(-25 * time.Hour).Unix()
	var sqls []string
	for _, c := range []struct{ sig string }{{"s-gone"}, {"s-inbox"}, {"s-queue"}, {"s-event"}, {"s-young"}} {
		r.add(man(c.sig))
		k := askJSON(t, "SELECT k FROM defects WHERE sig = '"+c.sig+"'")[0]["k"].(string)
		name := "ht-dfx-" + k[:6] + "-1"
		at := old
		if c.sig == "s-young" {
			at = time.Now().Add(-time.Hour).Unix()
		}
		sqls = append(sqls, fmt.Sprintf("INSERT INTO defect_acts VALUES('%s', 'req:%s', %d, '%s', '보냄', '낮음:hc-fill herdr-tools', '');"+
			"UPDATE defects SET status = '레인', fix_lane = '%s' WHERE k = '%s';", k, name, at, name, name, k))
		switch c.sig {
		case "s-inbox":
			writeFile(t, r.inbox+"/taken/"+name+".r1.req", "project\therdr-tools\n")
		case "s-queue":
			sqls = append(sqls, "INSERT INTO queue(k, src, seen, name) VALUES('q1', 'ctl', 0, '"+name+"');")
		case "s-event":
			sqls = append(sqls, "INSERT INTO events(k, src, seen, lane, state) VALUES('e1', 'ctl', 0, '"+name+"', '완료');")
		}
	}
	r.run() // 표 만들기(defect_acts)
	r.sql(strings.Join(sqls, "\n"))
	if _, e, rc := defectCall(t, "scan"); rc != 0 {
		t.Fatalf("scan: %d %s", rc, e)
	}
	for sig, want := range map[string]string{"s-gone": "열림", "s-inbox": "레인", "s-queue": "레인", "s-event": "레인", "s-young": "레인"} {
		st, fl := r.status(sig)
		if st != want || (want == "열림") != (fl == "") {
			t.Errorf("%s: %s %q (바람 %s)", sig, st, fl, want)
		}
	}
	// 받은편지 설정이 없는 기계의 scan은 받은편지를 볼 수 없으니 아무것도 되돌리지 않는다
	r.sql("UPDATE defects SET status = '레인', fix_lane = 'ht-dfx-000000-9' WHERE sig = 's-gone';")
	writeFile(t, os.Getenv("HERDR_TOOLS_CONFIG")+"/hc-fill.tsv", "local other\n")
	if _, _, rc := defectCall(t, "scan"); rc != 0 {
		t.Fatal("scan 실패")
	}
	if st, _ := r.status("s-gone"); st != "레인" {
		t.Errorf("받은편지를 모르면 그대로여야: %s", st)
	}
}

// 받은편지 폴더 칸에 #(꼬리 주석) — hc-fill처럼 받지 않는다(그대로 쓰면 「폴더   # …」로 파일을 만들다 실패, 12-03 실물)
func TestInboxDirRejectsHash(t *testing.T) {
	setup(t)
	writeFile(t, os.Getenv("HERDR_TOOLS_CONFIG")+"/hc-fill.tsv", "inbox ctl /tmp/inbox   # 지휘 받은편지\n")
	if d, err := inboxDir(); err == nil || !strings.Contains(err.Error(), "#") {
		t.Fatalf("#가 든 폴더 칸은 오류여야: %q %v", d, err)
	}
}
