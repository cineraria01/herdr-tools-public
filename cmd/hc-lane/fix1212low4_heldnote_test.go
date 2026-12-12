package main

import (
	"os"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/tri"
)

// 감사 atpxmah 낮음 1: 보류된 판단 필요(그 프로젝트 지휘가 지금 받을 수 없음)의 수 알림·받는 쪽 없는 소식의 「못 보낸 소식」 셈을 전역 대표
// 차례 맨 앞(g[0]) 한 명에게만 맡겨, g[0]이 모름(hc get 실패)이고 실제로 watch가 없으면 아무도 알리지 않았다.
// 확인된(받을 수 있음) 다음 사람이 먼저 맡고, 모두 모름이면 맨 앞 그대로(바퀴마다 다시 판정)

// TestLow4HeldNotePick: 판정 — 맨 앞이 모름이면 다음 받을 수 있는 지휘, 모두 모름이면 맨 앞, 회복하면 다시 맨 앞
func TestLow4HeldNotePick(t *testing.T) {
	now := time.Now()
	blk := gl(now.Add(-time.Minute), "t5", "r-lane", "막힘", "원문", "-", "*", "-", fR)
	done := gl(now.Add(-time.Minute), "t5", "r-lane", "완료", "원문", "-", "*", "-", fR)
	for _, c := range []struct {
		name string
		live map[string]tri.State
		want string
	}{
		{"맨 앞 모름·다음 받음", map[string]tri.State{"ta": tri.Unknown, "tb": tri.Yes}, "tb"},
		{"모두 모름", map[string]tri.State{"ta": tri.Unknown, "tb": tri.Unknown}, "ta"},
		{"회복", map[string]tri.State{"ta": tri.Yes, "tb": tri.Yes}, "ta"},
	} {
		for _, l := range []string{blk, done} {
			w := stubWorld(now, []string{l}, c.live, map[string][]string{"": {"ta", "tb"}})
			w.here = func(r string) string {
				if r == fR {
					return "ty"
				}
				return ""
			}
			v := w.judge(w.hist[0])
			if !v.held || v.to != "ty" || v.note != c.want {
				t.Errorf("%s(%s): held %v to %q note %q, 바람 note %q", c.name, w.hist[0].State, v.held, v.to, v.note, c.want)
			}
		}
		// 같은 규칙 이웃: 그 프로젝트 지휘가 아예 없는 소식(남길 곳 없음)의 「못 보낸 소식」 셈 몫도 같은 차례 고르기
		w := stubWorld(now, []string{done}, c.live, map[string][]string{"": {"ta", "tb"}})
		if v := w.judge(w.hist[0]); v.held || v.to != "" || v.note != c.want {
			t.Errorf("%s(받는 쪽 없는 소식): held %v to %q note %q, 바람 note %q", c.name, v.held, v.to, v.note, c.want)
		}
	}
}

// TestLow4HeldNoteUnknownFirst: 장면 — 전역 대표 맨 앞(tz)이 hc get을 못 읽어 모름이면 다음 지휘(tx) watch가 수를 한 번 알린다(원문 없이).
// tz가 돌아와 맨 앞이 되어도 공용 보냄 기록(#heldnote) 때문에 다시 보내지 않는다
func TestLow4HeldNoteUnknownFirst(t *testing.T) {
	k := newCwdKit(t)
	q, r := k.repo("q", "https://example.com/team/qproj"), k.repo("r", "git@example.com:team/rproj.git")
	k.n1Coord("tx", 100, q, false, fQ)
	k.n1Coord("ty", 300, r, true) // R 폴더, 셸만 남음
	// tz: 가장 먼저 뜬 지휘(전역 대표 맨 앞)인데 hc get의 전경 pid를 못 읽어 에이전트 확인이 모름(hcjson.AgentState). 손잡이
	// alert_coord는 두지 않는다 — 저장소 차례(alert_coord@r)가 그 값으로 물러나 모름 지휘가 그 프로젝트 차례에 들어가면 일반 갈래(모두에게)다
	k.write("get.tz", `{"address":"tz","cwd":"/","created_ms":50,"foreground":{"name":"node","pid":0,"argv":["node","agent"],"cwd":"/"},`+
		`"status":{"app":"x","state":"idle"},"name":"tz","pid":1050,"state":"live"}`)
	k.write("st/hc-lane/coord.tz", "tz"+tab+"1050"+tab+"tz"+tab+"0\n")
	n1Watch(t, "tx")
	n1Knob(t, "alert_escalate_min", "0")
	ed := k.d + "/st/hc-lane"
	blk := gl(time.Now().Add(-time.Minute), "t5", "r-lane", "막힘", "판단필요원문", "-", "*", "-", fR)
	x := &ev{ed: ed, wto: "tx", cur: k.d + "/cur.tx", wsf: ed + "/sent", win: []string{blk}, lrepo: laneRepos([]string{blk})}
	if out := x.gate([]string{blk}); len(out) != 0 {
		t.Fatalf("원문이 다른 프로젝트 지휘에게 감: %v", out)
	}
	if v := x.vd[lineKey(blk)]; !v.held || v.note != "tx" {
		t.Fatalf("맨 앞 모름이면 다음 받을 수 있는 tx가 맡아야: held %v note %q", v.held, v.note)
	}
	// tz가 돌아옴(맨 앞·받을 수 있음) — 같은 사건을 다시 알리지 않는다
	k.n1Coord("tz", 50, q, false, fQ)
	n1Watch(t, "tx", "tz")
	z := &ev{ed: ed, wto: "tz", cur: k.d + "/cur.tz", wsf: ed + "/sent", win: []string{blk}, lrepo: laneRepos([]string{blk})}
	z.gate([]string{blk})
	if v := z.vd[lineKey(blk)]; v.note != "tz" {
		t.Errorf("회복한 맨 앞 tz가 맡아야: note %q", v.note)
	}
	s, _ := os.ReadFile(ed + "/sent")
	l, _ := os.ReadFile(ed + "/watch.log")
	if strings.Count(string(s), heldNoteMark) != 1 || strings.Count(string(l), "판단 필요 1건") != 1 || strings.Contains(string(l), "판단필요원문") {
		t.Errorf("수 알림은 한 번·원문 없이: sent %q log %q", s, l)
	}
}
