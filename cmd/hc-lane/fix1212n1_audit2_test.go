package main

// ht-audit-fix-1212 N1 감사 2차(atpxkcs) 보완 — A1: 그 프로젝트 지휘 몫으로 남긴 판단 필요는 alert_escalate_min과 무관하게 처음 보는 바퀴에 전역 대표가
// 원문 없이 수·저장소·가리킴을 한 번(리드 결정). B1: 터미널 폴더 저장소 유추는 사건의 실행과 지금 터미널 실행이 같을 때만. B2: 다른 기계 터미널은
// hc get도 안 부른다. B3: 끝내 안 돌아오는 지휘 몫으로 남긴 소식도 묵음 때 원문 없이 셈. B4: 묵은 남김 사건으로는 그 지휘 watch를 다시 안 띄움

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/knob"
)

func n1Knob(t *testing.T, name, v string) {
	t.Helper()
	now := time.Now()
	if err := knob.Set(knob.Path(os.Getenv("HOME")), knob.Entry{Name: name, Value: v, By: "시험", Why: "-", At: now.Unix()}, true, now); err != nil {
		t.Fatal(err)
	}
}

// A1: 손잡이 0(끔)·30 모두 — 방금 난 판단 필요(1분 전)도 처음 보는 바퀴에 전역 대표 tx가 수 한 줄을 한 번(원문 없음), 원문은 ty 몫
func TestNOneHeldBlockNoteNow(t *testing.T) {
	for _, esc := range []string{"0", "30"} {
		k := newCwdKit(t)
		q, r := k.repo("q", "https://example.com/team/qproj"), k.repo("r", "git@example.com:team/rproj.git")
		k.n1Coord("tx", 100, q, false, fQ)
		k.n1Coord("ty", 300, r, true) // R 폴더, 셸만 남음
		n1Watch(t, "tx")
		n1Knob(t, "alert_escalate_min", esc)
		ed := k.d + "/st/hc-lane"
		blk := gl(time.Now().Add(-time.Minute), "t5", "r-lane", "막힘", "판단필요원문", "-", "*", "-", fR)
		for range 2 {
			x := &ev{ed: ed, wto: "tx", cur: k.d + "/cur.tx", wsf: ed + "/sent", win: []string{blk}, lrepo: laneRepos([]string{blk})}
			if out := x.gate([]string{blk}); len(out) != 0 {
				t.Errorf("esc=%s: 원문이 다른 프로젝트 지휘에게 감: %v", esc, out)
			}
		}
		s, _ := os.ReadFile(ed + "/sent")
		l, _ := os.ReadFile(ed + "/watch.log")
		if strings.Count(string(s), heldNoteMark) != 1 || !strings.Contains(string(l), "판단 필요 1건") || !strings.Contains(string(l), "rproj") ||
			!strings.Contains(string(l), "r-lane") || strings.Contains(string(l), "판단필요원문") {
			t.Errorf("esc=%s: 바로 한 번 수·저장소·레인 이름만: sent %q log %q", esc, s, l)
		}
	}
}

// B1: 사건의 실행(t9@1)과 지금 터미널 실행(created 777)이 다르면 그 터미널 폴더로 저장소를 정하지 않는다. 실행 칸이 없는 사건은 사건 시각이
// 지금 터미널이 뜬 때보다 앞서면 정하지 않는다
func TestNOneTermRepoRunCheck(t *testing.T) {
	k := newCwdKit(t)
	q := k.repo("q", "https://example.com/team/qproj")
	now := time.Now()
	created := now.Add(-time.Hour).UnixMilli()
	k.write("get.t9", `{"address":"t9","cwd":"`+q+`","created_ms":`+itoaN(created)+`,"foreground":{"name":"node","pid":7,"argv":["node","x"],"cwd":"`+q+
		`"},"status":{"app":"x","state":"idle"},"name":"t9","pid":5,"state":"live"}`)
	at := func(d time.Duration) string { return now.Add(d).UTC().Format(time.RFC3339) }
	cases := map[string]string{
		strings.Join([]string{at(-time.Minute), "m", "t9", "zz-lane", "판정", "-", "통과", "2", "-", "t9@1", "*", "-"}, tab):                 "",
		strings.Join([]string{at(-time.Minute), "m", "t9", "zz-lane", "판정", "-", "통과", "2", "-", "t9@" + itoaN(created), "*", "-"}, tab): fQ,
		strings.Join([]string{at(-2 * time.Hour), "m", "t9", "zz-lane", "멈춤", "-", "done turn 2", "-"}, tab):                             "",
		strings.Join([]string{at(-time.Minute), "m", "t9", "zz-lane", "멈춤", "-", "done turn 2"}, tab):                                    fQ,
	}
	for l, want := range cases {
		e := &ev{ed: k.d + "/st/hc-lane", wto: "tx", win: []string{l}, lrepo: laneRepos([]string{l})}
		w := e.world([]string{l})
		if got := w.repoOf(w.hist[0]); got != want {
			t.Errorf("%q → %q, 바람 %q", l, got, want)
		}
	}
}

func itoaN(n int64) string { return strconv.FormatInt(n, 10) }

// B2: 다른 기계 터미널(<기계>/tN)의 사건은 터미널 폴더 유추에 hc get을 부르지 않는다
func TestNOneTermRepoRemote(t *testing.T) {
	k := newCwdKit(t)
	log := k.d + "/getlog"
	k.write("bin/hc", "#!/bin/sh\n[ \"$1\" = get ] && echo \"$2\" >>'"+log+"'\nexit 3\n")
	if err := os.Chmod(k.d+"/bin/hc", 0o755); err != nil {
		t.Fatal(err)
	}
	l := strings.Join([]string{time.Now().UTC().Format(time.RFC3339), "m2", "m2/t7", "zz-lane", "판정", "-", "통과", "2", "-", "m2/t7@5", "*", "-"}, tab)
	e := &ev{ed: k.d + "/st/hc-lane", wto: "tx", win: []string{l}, lrepo: laneRepos([]string{l})}
	w := e.world([]string{l})
	if got := w.repoOf(w.hist[0]); got != "" {
		t.Errorf("원격 터미널은 모름: %q", got)
	}
	if b, _ := os.ReadFile(log); strings.Contains(string(b), "t7") {
		t.Errorf("원격 터미널에 hc get을 불렀다: %q", b)
	}
}

// B3: 끝내 안 돌아오는(셸만 남음) 지휘 몫으로 남긴 소식 — 2시간 묵으면 전역 대표 tx가 원문 없이 셈(#lost 여섯째 칸 저장소·watch.log·커서)
func TestNOneHeldNewsStaleCount(t *testing.T) {
	k := newCwdKit(t)
	q, r := k.repo("q", "https://example.com/team/qproj"), k.repo("r", "git@example.com:team/rproj.git")
	k.n1Coord("tx", 10, q, false, fQ)
	k.n1Coord("ty", 20, r, true)
	n1Watch(t, "tx")
	ed := k.d + "/st/hc-lane"
	old := gl(time.Now().Add(-3*time.Hour), "t5", "r-lane", "착지", "옛착지 비밀글", "-", "*", "-", fR)
	x := &ev{ed: ed, wto: "tx", cur: k.d + "/cur.tx", wsf: ed + "/sent", win: []string{old}, lrepo: laneRepos([]string{old})}
	if out := x.gate([]string{old}); len(out) != 0 {
		t.Errorf("원문을 보냄: %v", out)
	}
	s, _ := os.ReadFile(ed + "/sent")
	l, _ := os.ReadFile(ed + "/watch.log")
	if !strings.Contains(string(s), lostMark+tab+"tx"+tab+"착지") || !strings.HasSuffix(strings.TrimSpace(string(s)), tab+fR) ||
		strings.Contains(string(l), "비밀글") || !strings.Contains(string(l), "rproj") {
		t.Errorf("남긴 소식도 묵음 때 원문 없이 셈: sent %q log %q", s, l)
	}
}

// B4: 묵은(2시간 넘은) 남김 소식으로는 그 지휘 watch를 띄우지 않는다(돌아와 한가로 끝난 뒤 되풀이 막기). 새 남김 소식은 띄운다
func TestNOneHeldWakeFreshOnly(t *testing.T) {
	k := newCwdKit(t)
	q, r := k.repo("q", "https://example.com/team/qproj"), k.repo("r", "git@example.com:team/rproj.git")
	k.n1Coord("tx", 10, q, false, fQ)
	k.n1Coord("ty", 20, r, false) // 에이전트 있음·watch 없음
	n1Watch(t, "tx")
	var woke []string
	heldWatch = func(a string) int { woke = append(woke, a); return 0 }
	heldWoke = map[string]time.Time{}
	t.Cleanup(func() { heldWoke = map[string]time.Time{} })
	ed := k.d + "/st/hc-lane"
	old := gl(time.Now().Add(-3*time.Hour), "t5", "r-lane", "완료", "옛끝", "-", "*", "-", fR)
	x := &ev{ed: ed, wto: "tx", cur: k.d + "/cur.tx", wsf: ed + "/sent", win: []string{old}, lrepo: laneRepos([]string{old})}
	x.gate([]string{old})
	if len(woke) != 0 {
		t.Errorf("묵은 남김 소식으로 watch를 띄움: %v", woke)
	}
	fresh := gl(time.Now().Add(-time.Minute), "t5", "r-lane", "완료", "새끝", "-", "*", "-", fR)
	x = &ev{ed: ed, wto: "tx", cur: k.d + "/cur.tx", wsf: ed + "/sent", win: []string{fresh}, lrepo: laneRepos([]string{fresh})}
	x.gate([]string{fresh})
	if strings.Join(woke, ",") != "ty" {
		t.Errorf("새 남김 소식은 띄워야: %v", woke)
	}
}
