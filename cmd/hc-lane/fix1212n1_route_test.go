package main

// ht-audit-fix-1212 N1 — 프로젝트가 확인된 주인 없는 소식의 받는 쪽(B): 지휘가 「맡는다」고 적힌 저장소(coordrepo)는 쌓이기만 하고, 대표 차례는
// 먼저 뜬 순이라, 다른 프로젝트로 옮긴 오래된 지휘가 그 프로젝트 소식을 받았다(실측: 주인 * 소식 7건). 지금 그 저장소 폴더에 선 지휘가 먼저,
// 과거 등록만 있는 지휘는 지금 선 지휘가 없을 때만, 프로젝트가 확인된 소식은 전역(다른 프로젝트) 대표로 넘기지 않는다. 판단 필요도 넘기지
// 않는다(ht-isolate-1213 사용자 확정 — 옛 판은 전역 대표 계약), 명시 주인·--to·alert_coord@<프로젝트>는 그대로.

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/events"
	"herdr-tools/internal/knob"
)

const n1P, n1X = "example.com/team/proj", "example.com/team/other"

// n1Coord: 살아 있는 지휘 a — 뜬 시각 created, 전경 폴더 now(에이전트가 선 폴더), shell이면 에이전트가 끝나 대화형 셸만 남음, regs는 이미
// 적힌 저장소 기록(레인을 띄운 저장소 — 옛 판이 쌓은 작업 폴더 저장소도 같은 꼴)
func (k *cwdKit) n1Coord(a string, created int, now string, shell bool, regs ...string) {
	pid := strconv.Itoa(1000 + created)
	fg := `{"name":"node","pid":7,"argv":["node","agent"],"cwd":"` + now + `"},"status":{"app":"x","state":"idle"}`
	if shell {
		fg = `{"name":"zsh","pid":` + pid + `,"argv":["zsh","-l"],"cwd":"` + now + `"},"status":null`
	}
	k.write("get."+a, `{"address":"`+a+`","cwd":"/","created_ms":`+strconv.Itoa(created)+`,"foreground":`+fg+`,"name":"`+a+`","pid":`+pid+`,"state":"live"}`)
	k.write("st/hc-lane/coord."+a, a+tab+pid+tab+a+tab+"0\n")
	var b strings.Builder
	for _, r := range regs {
		b.WriteString(pid + tab + r + "\n")
	}
	if len(regs) > 0 {
		k.write("st/hc-lane/coordrepo."+a, b.String())
	}
}

// n1Watch: 그 지휘들만 watch가 돈다(나머지는 없음)
func n1Watch(t *testing.T, up ...string) {
	old, ow := watchUp, heldWatch
	watchUp = func(_, a string) bool { return has(up, a) }
	heldWatch = func(string) int { return 0 } // 남긴 지휘 watch 띄우기는 장면 시험(fix1212n1_scene_test.go)이 본다 — 실제 hc run 없이
	t.Cleanup(func() { watchUp, heldWatch = old, ow })
}

// n1Who: 사건 줄 l을 지휘들의 watch로 한 문에 넣어 보낸 지휘(쉼표) — 커서는 지휘마다 따로
func n1Who(k *cwdKit, l string, cs ...string) string {
	var o []string
	for _, c := range cs {
		e := &ev{ed: k.d + "/st/hc-lane", wto: c, cur: k.d + "/cur." + c, win: []string{l}, lrepo: laneRepos([]string{l})}
		if len(e.gate([]string{l})) == 1 {
			o = append(o, c)
		}
	}
	return strings.Join(o, ",")
}

// n1Ev: 주인 없는(*) 저장소 r 레인 사건(상태 st — 완료는 소식, 막힘은 판단 필요)
func n1Ev(r, st, msg string) string {
	return gl(time.Now().Add(-time.Minute), "t8", "inbox-n1", st, msg, "-", "*", "-", r)
}

// ① 실측 꼴: 먼저 뜬 to1(지금 다른 프로젝트 폴더, 그 프로젝트는 과거 등록만)·뒤에 뜬 tc2(지금 그 프로젝트 폴더) → 소식은 tc2 한 명.
// tc2의 저장소 기록이 아예 없어도(띄운 레인 없음) 지금 폴더로 그 프로젝트 지휘다
func TestN1RouteCurrentBeatsPast(t *testing.T) {
	for _, reg := range []bool{true, false} {
		k := newCwdKit(t)
		p, x := k.repo("p", "git@example.com:team/proj.git"), k.repo("x", "https://example.com/team/other")
		k.n1Coord("to1", 100, x, false, n1P, n1X)
		if reg {
			k.n1Coord("tc2", 300, p, false, n1P)
		} else {
			k.n1Coord("tc2", 300, p, false)
		}
		n1Watch(t, "to1", "tc2")
		if got := n1Who(k, n1Ev(n1P, "완료", "끝"), "to1", "tc2"); got != "tc2" {
			t.Errorf("기록 %v: 그 프로젝트 소식은 지금 그 폴더 지휘 tc2 한 명 — 보낸 지휘 %q", reg, got)
		}
		if got := n1Who(k, n1Ev(n1X, "완료", "끝"), "to1", "tc2"); got != "to1" {
			t.Errorf("기록 %v: 다른 프로젝트 소식은 그 폴더 지휘 to1 — %q", reg, got)
		}
	}
}

// ② 지금 그 폴더 지휘가 살아 있으나 받을 수 없음(watch 없음·셸만 남음) → 과거 등록 지휘로 새지 않고 그 지휘 몫으로 남는다(돌아오면 그 지휘가
// 보낸다 — 2시간 넘으면 그 지휘의 「못 보낸 소식」 셈). 판단 필요는 전역 대표 계약 그대로(바로 다른 지휘에게)
func TestN1RouteHoldForCurrent(t *testing.T) {
	k := newCwdKit(t)
	p, x := k.repo("p", "git@example.com:team/proj.git"), k.repo("x", "https://example.com/team/other")
	k.n1Coord("to1", 100, x, false, n1P)
	k.n1Coord("tc2", 300, p, false, n1P)
	n1Watch(t, "to1")
	news := n1Ev(n1P, "완료", "끝")
	// 보내는 쪽은 도는 watch뿐(tc2는 watch가 없다 — 셸만 남은 동안은 tc2 watch가 바퀴 앞 지휘 확인 wcheck에서 쉰다)
	if got := n1Who(k, news, "to1"); got != "" {
		t.Errorf("watch 없는 지금 폴더 지휘 몫 소식이 %q 에게 감(과거 등록 누출)", got)
	}
	e := &ev{ed: k.d + "/st/hc-lane", wto: "to1", cur: k.d + "/cur.x", win: []string{news}, lrepo: laneRepos([]string{news})}
	e.gate([]string{news})
	if v := e.vd[lineKey(news)]; v.to != "tc2" {
		t.Errorf("받는 쪽은 tc2(돌아오면 보냄) — %+v", v)
	}
	// 판단 필요도 그 프로젝트 지휘 몫(감사 1차 현장 사례 — 리드 지시): 원문도 수도 to1에게 안 가고 to1 watch는 운영 기록(watch.log)에만 한 번
	// 적는다(ht-isolate-1213 사용자 확정 — 옛 판은 to1 세션에 「판단 필요 n건」을 보냈다)
	blk := n1Ev(n1P, "막힘", "사람 손")
	if got := n1Who(k, blk, "to1"); got != "" {
		t.Errorf("판단 필요 원문이 다른 프로젝트 지휘 %q 에게 감", got)
	}
	old := gl(time.Now().Add(-40*time.Minute), "t8", "inbox-n1", "막힘", "옛 사람 손", "-", "*", "-", n1P)
	ed := k.d + "/st/hc-lane"
	for range 2 {
		eo := &ev{ed: ed, wto: "to1", cur: k.d + "/cur.esc", wsf: ed + "/sent", win: []string{old}, lrepo: laneRepos([]string{old})}
		if out := eo.gate([]string{old}); len(out) != 0 {
			t.Errorf("넘김도 원문은 안 보낸다: %v", out)
		}
		if v := eo.vd[lineKey(old)]; v.to != "tc2" || v.note != "to1" {
			t.Errorf("받는 쪽 tc2·수 알림 to1: %+v", v)
		}
	}
	if s, _ := os.ReadFile(ed + "/sent"); strings.Count(string(s), heldNoteMark) != 1 {
		t.Errorf("기록은 한 번(#heldnote 한 줄): %q", s)
	}
	if l, _ := os.ReadFile(ed + "/watch.log"); !strings.Contains(string(l), "기록만(다른 프로젝트 지휘에게 안 보냄): 판단 필요 1건 — 프로젝트 proj 받을 지휘 tc2") || strings.Contains(string(l), "옛 사람 손") {
		t.Errorf("운영 기록 글(원문 없이): %q", l)
	}
	n1Watch(t, "to1", "tc2") // watch가 다시 뜸 → tc2가 받는다
	if got := n1Who(k, n1Ev(n1P, "완료", "다시"), "to1", "tc2"); got != "tc2" {
		t.Errorf("watch가 돌아온 tc2가 받아야 — %q", got)
	}
	// 셸만 남음(에이전트가 끝남 — 같은 실행): 받을 수 없지만 그 폴더 지휘다 — 소식도 판단 필요도 남김(to1에게는 기록만)
	k.n1Coord("tc2", 300, p, true, n1P)
	if got := n1Who(k, n1Ev(n1P, "완료", "셸"), "to1"); got != "" {
		t.Errorf("셸만 남은 지금 폴더 지휘 몫 소식이 %q 에게 감", got)
	}
	if got := n1Who(k, n1Ev(n1P, "막힘", "셸막"), "to1"); got != "" {
		t.Errorf("셸만 남은 동안 판단 필요 원문도 tc2 몫(to1은 넘김 때 수만) — %q", got)
	}
}

// ③ 그 프로젝트 지휘가 아예 없음(지금 폴더도 레인 기록도) → 소식은 다른 프로젝트 지휘·저장소 밖에 선 미등록 지휘(전역 대표)에게 안 감
// (사용자 판단 2026-12-12 — 「프로젝트 밖에 서 있다」만으로 담당이 아니다). 판단 필요도 안 감(ht-isolate-1213 사용자 확정 — 옛 판은 전역 대표)
func TestN1RouteNoGlobalLeak(t *testing.T) {
	k := newCwdKit(t)
	x := k.repo("x", "https://example.com/team/other")
	k.n1Coord("to1", 100, x, false, n1X)
	k.n1Coord("tu3", 200, "/", false) // 기록 없는 지휘, 지금 저장소 밖
	n1Watch(t, "to1", "tu3")
	if got := n1Who(k, n1Ev(n1P, "완료", "끝"), "to1", "tu3"); got != "" {
		t.Errorf("프로젝트가 확인된 소식이 다른 프로젝트·저장소 밖 미등록 지휘 %q 에게 감", got)
	}
	if got := n1Who(k, n1Ev(n1P, "막힘", "막"), "to1", "tu3"); got != "" {
		t.Errorf("프로젝트가 확인된 판단 필요가 다른 프로젝트·저장소 밖 미등록 지휘 %q 에게 감", got)
	}
	// 저장소 모름(13칸 없음)·운영 사건 저장소 없음은 전역 대표 그대로
	if got := n1Who(k, n1Ev("", "완료", "모름"), "to1", "tu3"); got != "to1" {
		t.Errorf("저장소 모르는 소식은 전역 대표 to1 — %q", got)
	}
}

// ③-2(리드 보완 1): 그 프로젝트 지휘 0명 + 지금 다른 프로젝트 폴더에 선, 과거에 그 프로젝트를 맡았던(레인 기록) 지휘 1명 → 소식은 그 지휘에게
// 안 간다(과거 이력만으로 다른 프로젝트 지휘에게 전달하지 않음). 판단 필요도 안 간다(ht-isolate-1213). 지금 어느 저장소에도 서 있지 않은(폴더가
// 저장소 아님) 과거 등록 지휘는 다른 프로젝트 지휘가 아니라 그대로 받는다
func TestN1RoutePastOnlyOtherProject(t *testing.T) {
	k := newCwdKit(t)
	x := k.repo("x", "https://example.com/team/other")
	k.n1Coord("to1", 100, x, false, n1P, n1X)
	n1Watch(t, "to1")
	if got := n1Who(k, n1Ev(n1P, "완료", "과거"), "to1"); got != "" {
		t.Errorf("과거 등록만 있는 다른 프로젝트 지휘에게 소식이 감: %q", got)
	}
	e := &ev{ed: k.d + "/st/hc-lane", wto: "to1", cur: k.d + "/cur.p2", win: []string{n1Ev(n1P, "완료", "과거2")}}
	l := e.win[0]
	e.lrepo = laneRepos(e.win)
	e.gate([]string{l})
	if b, _ := os.ReadFile(e.cur); strings.Contains(string(b), "과거2") {
		t.Errorf("받는 쪽이 없는 소식을 커서에 적었다(다시 볼 길이 막힘): %q", b)
	}
	if got := n1Who(k, n1Ev(n1P, "막힘", "과거막"), "to1"); got != "" {
		t.Errorf("과거 등록만 있는 다른 프로젝트 지휘에게 판단 필요가 감: %q", got)
	}
	k.n1Coord("to1", 100, "/", false, n1P) // 지금 저장소 밖(홈 등)
	if got := n1Who(k, n1Ev(n1P, "완료", "중립"), "to1"); got != "to1" {
		t.Errorf("저장소 밖에 선 과거 등록 지휘는 다른 프로젝트 지휘가 아니다 — 받아야: %q", got)
	}
}

// ④ 재사용 주소: 지휘 정보의 pid와 지금 그 주소의 pid가 다름(남의 터미널) → 지금 폴더가 그 저장소여도 그 지휘가 아니다 — 과거 등록 지휘가 받는다.
// 명시 주인(11칸)·--to·alert_coord@<프로젝트>는 그대로 앞선다
func TestN1RouteReusedAndExplicit(t *testing.T) {
	k := newCwdKit(t)
	p, x := k.repo("p", "git@example.com:team/proj.git"), k.repo("x", "https://example.com/team/other")
	k.n1Coord("to1", 100, x, false, n1P)
	k.n1Coord("tc2", 300, p, false, n1P)
	k.write("st/hc-lane/coord.tc2", "tc2"+tab+"9999"+tab+"tc2"+tab+"0\n") // 지휘 정보는 옛 실행(다른 pid)
	n1Watch(t, "to1", "tc2")
	// tc2 주소의 터미널은 남의 것이라 tc2 watch는 지휘 확인에서 끝난다 — 보내는 쪽은 to1뿐. to1은 지금 다른 프로젝트라 소식도 판단 필요도 안 받음
	e := &ev{ed: k.d + "/st/hc-lane", wto: "to1", cur: k.d + "/cur.r", win: []string{n1Ev(n1P, "완료", "재사용")}}
	e.lrepo = laneRepos(e.win)
	if out := e.gate(e.win); len(out) != 0 || e.vd[lineKey(e.win[0])].to != "" {
		t.Errorf("재사용 주소의 남의 터미널은 그 프로젝트 지휘가 아니다(남김 대상도 아님): %v %+v", out, e.vd[lineKey(e.win[0])])
	}
	if got := n1Who(k, n1Ev(n1P, "막힘", "재사용막"), "to1"); got != "" {
		t.Errorf("판단 필요가 다른 프로젝트 지휘 %q 에게 감(ht-isolate-1213)", got)
	}
	k.n1Coord("tc2", 300, p, false, n1P)
	own := gl(time.Now().Add(-time.Minute), "t8", "lane-o", "완료", "주인", "-", "to1@100", "-", n1P)
	if got := n1Who(k, own, "to1", "tc2"); got != "to1" {
		t.Errorf("명시 주인(11칸) 소식은 주인 to1 — %q", got)
	}
	to := gl(time.Now().Add(-time.Minute), "t8", "lane-t", "완료", "지정", "to1", "-", "-", n1P)
	if got := n1Who(k, to, "to1", "tc2"); got != "to1" {
		t.Errorf("--to 지정 소식은 to1 — %q", got)
	}
	now := time.Now()
	if err := knob.Set(knob.Path(os.Getenv("HOME")), knob.Entry{Name: "alert_coord@proj", Value: "to1", By: "시험", Why: "-", At: now.Unix()}, true, now); err != nil {
		t.Fatal(err)
	}
	if got := n1Who(k, n1Ev(n1P, "완료", "손잡이"), "to1", "tc2"); got != "to1" {
		t.Errorf("alert_coord@proj 지정이 앞선다 — %q", got)
	}
}

// ⑤ 폴더를 옮긴 지휘: 작업 폴더 저장소는 쌓지 않고 바퀴마다 지금 폴더로 본다 — 지휘 확인(coordCheck)·지휘 정보 적기(coordSet)가 저장소
// 기록을 늘리지 않는다. 옮긴 뒤에는 옛 폴더 프로젝트의 소식을 받지 않는다
func TestN1RouteMovedFolder(t *testing.T) {
	k := newCwdKit(t)
	p, x := k.repo("p", "git@example.com:team/proj.git"), k.repo("x", "https://example.com/team/other")
	k.n1Coord("tm1", 100, p, false, n1X)
	k.n1Coord("tc2", 300, x, false, n1X)
	n1Watch(t, "tm1", "tc2")
	if got := n1Who(k, n1Ev(n1P, "완료", "앞"), "tm1", "tc2"); got != "tm1" {
		t.Fatalf("지금 그 폴더 지휘 tm1 — %q", got)
	}
	coordSet("tm1", false)
	k.n1Coord("tm1", 100, x, false) // 다른 프로젝트 폴더로 옮김(같은 실행 — 기록 파일은 그대로 둠)
	coordCheck("tm1")
	if b, _ := os.ReadFile(k.d + "/st/hc-lane/coordrepo.tm1"); strings.Contains(string(b), n1P) {
		t.Errorf("작업 폴더 저장소가 기록에 쌓였다: %q", b)
	}
	if got := n1Who(k, n1Ev(n1P, "완료", "뒤"), "tm1", "tc2"); got != "" {
		t.Errorf("옮긴 지휘·다른 프로젝트 지휘에게 감: %q", got)
	}
}

// ⑥ 묶음(coord_digest>0)도 같은 받는 쪽: 모아 두는 동안에도 남의 프로젝트 지휘 watch는 그 소식을 모으지 않는다
func TestN1RouteDigest(t *testing.T) {
	k := newCwdKit(t)
	p, x := k.repo("p", "git@example.com:team/proj.git"), k.repo("x", "https://example.com/team/other")
	k.n1Coord("to1", 100, x, false, n1P)
	k.n1Coord("tc2", 300, p, false)
	n1Watch(t, "to1", "tc2")
	t.Setenv("HC_LANE_COORD_DIGEST_SEC", "3600")
	l := n1Ev(n1P, "완료", "묶음")
	for _, c := range []string{"to1", "tc2"} {
		e := &ev{ec: "watch", ed: k.d + "/st/hc-lane", wto: c, cur: k.d + "/cur." + c, win: []string{l}, lrepo: laneRepos([]string{l})}
		out := e.gate([]string{l})
		v := e.vd[lineKey(l)]
		if (c == "tc2") != (len(out) == 1) || v.br != brNews {
			t.Errorf("%s: 한 문 결과 %d줄 %v(기대 tc2만 소식)", c, len(out), v.br)
		}
	}
	_ = events.Cols
}
