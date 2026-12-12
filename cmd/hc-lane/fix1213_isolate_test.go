package main

// ht-isolate-1213 — 다른 프로젝트 소식·판단 필요를 다른 프로젝트 지휘 세션에 넣지 않는다(사용자 확정 2026-12-13).
// 현장 사례: 03:18·03:19·03:36 KST, 다른 프로젝트 폴더의 Codex 지휘(전역 대표)에 프로젝트 R 제출·R 착지·프로젝트 S 완료가
// 「hc-lane watch: 못 보낸 소식 1건(… · 받는 쪽 지휘가 없던 프로젝트 R) … 목록은 hc-lane events --since …」 120분 만료 알림으로 세 번
// 입력되어 자동응답이 났다. 옛 길: route가 받는 쪽 없는 프로젝트 소식에 v.note=전역 대표, gate의 nobody 길이 묵음 때 e.lost에 세고 lostSend가
// 전역 대표에게 보냄. 판단 필요(brNow)도 프로젝트 지휘가 없으면 전역 대표 차례에 원문, 남김(held) 판단 필요는 noteSend가 「판단 필요 n건」,
// 대표 모름이면 v.all로 모든 지휘. 재시작하면 lostTold가 여섯째 칸(저장소) #lost 줄까지 이어 셌다.
// 시험은 가짜 hc(newCwdKit의 cwdFake + send 기록)만 쓴다 — 실제 주소·다른 기계로 보내지 않는다. 주소·저장소는 중립 값(tx = 전역 대표 지휘,
// ty = 그 프로젝트 지휘, fR = 받는 쪽 없는 프로젝트, fQ = 전역 대표가 선 다른 프로젝트).

import (
	"os"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/events"
	"herdr-tools/internal/tri"
)

// isoKit: newCwdKit + 가짜 hc send가 「받는 쪽<탭>글」을 $D/send에 적는다(watchwords_test.go의 가로채기 꼴)
func isoKit(t *testing.T) *cwdKit {
	k := newCwdKit(t)
	fake := cwdFake[:len(cwdFake)-len("esac\nexit 0\n")] + "send) printf '%s\\t%s\\n' \"$2\" \"$3\" >>\"$D/send\"; exit 0 ;;\nesac\nexit 0\n"
	if err := os.WriteFile(k.d+"/bin/hc", []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	return k
}

// sends: 가짜 hc send가 받은 줄(없으면 "")
func (k *cwdKit) sends() string {
	b, _ := os.ReadFile(k.d + "/send")
	return string(b)
}

// isoTwo: 다른 프로젝트(fQ) 폴더에 선 전역 대표 tx(watch 돎) — fR 프로젝트 폴더 r도 만들어 둔다(지휘는 시험마다)
func isoTwo(t *testing.T) (k *cwdKit, r string) {
	k = isoKit(t)
	q := k.repo("q", "https://example.com/team/qproj")
	r = k.repo("r", "git@example.com:team/rproj.git")
	k.n1Coord("tx", 100, q, false, fQ)
	return k, r
}

// isoEv: 지휘 a의 watch 한 바퀴 재료(공용 보냄 기록 sent)
func isoEv(k *cwdKit, a, cur string, win []string) *ev {
	ed := k.d + "/st/hc-lane"
	return &ev{ed: ed, wto: a, cur: k.d + "/" + cur, wsf: ed + "/sent", win: win, lrepo: laneRepos(win)}
}

// isoLog: watch.log에서 s가 든 줄 수와 전문
func isoLog(k *cwdKit, s string) (int, string) {
	b, _ := os.ReadFile(k.d + "/st/hc-lane/watch.log")
	n := 0
	for _, l := range strings.Split(string(b), "\n") {
		if strings.Contains(l, s) {
			n++
		}
	}
	return n, string(b)
}

// 요구 1·2: 받는 쪽이 없는 다른 프로젝트 소식(13칸 저장소, 그리고 13칸이 빈 같은 레인 착지 — 레인 물려받기)이 묵어도 전역 대표 tx의 gate
// 출력·셈·hc send에 0. 기록만 — watch.log에 원문 없는 줄(저장소·상태), sent에 기록용 #lost(여섯째 칸 저장소)는 남되 lostTold는 세지 않는다.
// 재시작(새 판이 sent에서 이어 셈)해도 보내지 않는다
func TestIsolate1213News(t *testing.T) {
	k, _ := isoTwo(t)
	n1Watch(t, "tx")
	now := time.Now()
	fresh := gl(now.Add(-time.Minute), "t5", "r-lane", "완료", "새완료비밀", "-", "*", "-", fR)
	stale := gl(now.Add(-3*time.Hour), "t5", "r-lane", "제출", "옛제출비밀", "-", "*", "-", fR)
	inh := strings.Join([]string{now.Add(-150 * time.Minute).UTC().Format(time.RFC3339), "m", "-", "r-lane", "착지", "abcdef12", "물려착지비밀",
		"-", "-", "-", "*", "-"}, tab) // 12칸(저장소 칸 없음) — 같은 레인 사건에서 fR
	win := []string{fresh, stale, inh}
	for round := range 2 {
		e := isoEv(k, "tx", "cur.tx", win)
		if out := e.gate(win); len(out) != 0 {
			t.Errorf("바퀴 %d: 다른 프로젝트 소식이 전역 대표 gate 출력에: %q", round, out)
		}
		if e.lost.n != 0 {
			t.Errorf("바퀴 %d: 받는 쪽 없는 프로젝트 소식을 전역 대표 셈에 넣음: %+v", round, e.lost)
		}
		e.lostSend()
		if v := e.vd[lineKey(inh)]; v.repo != fR {
			t.Errorf("12칸 착지는 같은 레인에서 저장소 fR을 물려받아야(전제): %+v", v)
		}
	}
	if s := k.sends(); s != "" {
		t.Errorf("hc send 0이어야: %q", s)
	}
	sb, _ := os.ReadFile(k.d + "/st/hc-lane/sent")
	if n := strings.Count(string(sb), lostMark+tab+"tx"+tab); n != 2 || strings.Count(string(sb), tab+fR+"\n") != 2 {
		t.Errorf("sent에 기록용 #lost 두 줄(여섯째 칸 저장소 — 두 바퀴에도 사건마다 한 번): %q", sb)
	}
	if lt := lostTold(k.d+"/st/hc-lane/sent", "tx"); lt.n != 0 || lt.lostText() != "" {
		t.Errorf("lostTold는 여섯째 칸 #lost를 세지 않는다: %+v %q", lt, lt.lostText())
	}
	// 재시작: 새 판 watch가 보냄 기록에서 이어 세고 보낼 수 있는 첫 바퀴에 lostSend
	re := isoEv(k, "tx", "cur.tx2", win)
	re.lost = lostTold(re.wsf, "tx")
	re.lostSend()
	if s := k.sends(); s != "" {
		t.Errorf("재시작 뒤에도 hc send 0: %q", s)
	}
	n, lg := isoLog(k, "rproj")
	if n == 0 || strings.Contains(lg, "비밀") {
		t.Errorf("watch.log에 원문 없는 기록(저장소 rproj) — 원문 낱말 없음: %q", lg)
	}
}

// 요구 2(재시작 전 누적): 옛 판이 sent에 쓴 여섯째 칸 #lost 줄(받는 쪽 없던 프로젝트)은 lostTold가 세지 않는다 — 같은 지휘의 자기 몫(여섯째 칸
// 없음)만 센다(요구 6 회귀 막기). 새 판 watch의 lostSend는 자기 몫 한 줄만 보내고 다른 프로젝트 이름은 없다
func TestIsolate1213LostTold(t *testing.T) {
	k, _ := isoTwo(t)
	n1Watch(t, "tx")
	ed := k.d + "/st/hc-lane"
	at := time.Now().Add(-5 * time.Hour).UTC().Format(time.RFC3339)
	k.write("st/hc-lane/sent", strings.Join([]string{
		lostMark + tab + "tx" + tab + "제출" + tab + at + tab + "aaaa0000aaaa0000" + tab + fR, // 03:18 꼴(R 제출)
		lostMark + tab + "tx" + tab + "착지" + tab + at + tab + "bbbb0000bbbb0000" + tab + fR, // 03:19 꼴(R 착지)
		lostMark + tab + "tx" + tab + "완료" + tab + at + tab + "cccc0000cccc0000" + tab + "example.com/team/sproj",
	}, "\n")+"\n")
	if lt := lostTold(ed+"/sent", "tx"); lt.n != 0 || lt.lostText() != "" {
		t.Fatalf("여섯째 칸 #lost만 있으면 셈 0: %+v", lt)
	}
	if err := appendLines(ed+"/sent", lostMark+tab+"tx"+tab+"막힘"+tab+at+tab+"dddd0000dddd0000"); err != nil {
		t.Fatal(err)
	}
	lt := lostTold(ed+"/sent", "tx")
	if lt.n != 1 || lt.block != 1 || strings.Contains(lt.lostText(), "받는 쪽 지휘가 없던") {
		t.Fatalf("자기 몫(여섯째 칸 없음)만 하나: %+v", lt)
	}
	e := isoEv(k, "tx", "cur.tx", nil)
	e.lost = lt
	e.lostSend()
	s := k.sends()
	if strings.Count(s, "\n") != 1 || !strings.HasPrefix(s, "tx"+tab) || !strings.Contains(s, "못 보낸 소식 1건(착지 0 · 막힘 1)") ||
		strings.Contains(s, "받는 쪽 지휘가 없던") || strings.Contains(s, "rproj") || strings.Contains(s, "sproj") {
		t.Errorf("자기 몫 한 줄만(다른 프로젝트 이름 없이): %q", s)
	}
}

// 요구 3: 받는 쪽 지휘가 아예 없는 프로젝트의 판단 필요(막 생긴 레인 막힘, 13칸 저장소)도 전역 대표 gate 출력에 없고 v.all이 아니며 hc send 0 —
// watch.log에만 한 번(두 바퀴 돌려도 한 줄, #heldnote 열쇠), 원문 없이
func TestIsolate1213NowNobodyLogOnly(t *testing.T) {
	k, _ := isoTwo(t)
	n1Watch(t, "tx")
	blk := gl(time.Now().Add(-time.Minute), "t5", "r-lane", "막힘", "알막힘비밀", "-", "*", "-", fR)
	for round := range 2 {
		e := isoEv(k, "tx", "cur.tx", []string{blk})
		if out := e.gate([]string{blk}); len(out) != 0 {
			t.Errorf("바퀴 %d: 다른 프로젝트 판단 필요 원문이 전역 대표 gate 출력에: %q", round, out)
		}
		if v := e.vd[lineKey(blk)]; v.all || v.br != brNow {
			t.Errorf("바퀴 %d: 판단 필요(brNow)이되 모든 지휘가 아니다: %+v", round, v)
		}
		e.lostSend()
	}
	if s := k.sends(); s != "" {
		t.Errorf("hc send 0이어야: %q", s)
	}
	n, lg := isoLog(k, "rproj")
	if n != 1 || strings.Contains(lg, "알막힘비밀") {
		t.Errorf("watch.log에 원문 없이 한 줄(두 바퀴에도): %d줄 %q", n, lg)
	}
	if sb, _ := os.ReadFile(k.d + "/st/hc-lane/sent"); strings.Count(string(sb), heldNoteMark+tab) != 1 {
		t.Errorf("한 번 기록 열쇠(#heldnote) 한 줄: %q", sb)
	}
}

// 요구 3(남김): 그 프로젝트 폴더 지휘 ty가 살아 있으나 watch 없음 — 30분(alert_escalate_min) 넘은 판단 필요도 전역 대표 tx 세션에 「판단 필요 n건」이
// 가지 않고 watch.log 기록만(한 번). 받는 쪽은 ty 몫으로 남는다
func TestIsolate1213HeldNoteLogOnly(t *testing.T) {
	k, r := isoTwo(t)
	k.n1Coord("ty", 300, r, false)
	n1Watch(t, "tx")
	blk := gl(time.Now().Add(-40*time.Minute), "t5", "r-lane", "막힘", "남김막힘비밀", "-", "*", "-", fR)
	for round := range 2 {
		e := isoEv(k, "tx", "cur.tx", []string{blk})
		if out := e.gate([]string{blk}); len(out) != 0 {
			t.Errorf("바퀴 %d: 남긴 판단 필요 원문이 전역 대표에게: %q", round, out)
		}
		if v := e.vd[lineKey(blk)]; v.to != "ty" || !v.held || v.all {
			t.Errorf("바퀴 %d: ty 몫으로 남김(모든 지휘 아님): %+v", round, v)
		}
		e.lostSend()
	}
	if s := k.sends(); s != "" {
		t.Errorf("전역 대표 세션에 「판단 필요 n건」 등 hc send 0이어야: %q", s)
	}
	n, lg := isoLog(k, "rproj")
	if n != 1 || strings.Contains(lg, "남김막힘비밀") {
		t.Errorf("watch.log에 원문 없이 한 줄(두 바퀴에도): %d줄 %q", n, lg)
	}
}

// 요구 4: 그 프로젝트 지휘 ty가 돌아오면(watch가 뜸) 유효한 것만 자기 몫으로 한 번 — 막 생긴 소식·안 풀린 판단 필요는 ty gate 출력에 원문이 들고,
// 2시간 넘게 묵은 소식의 원문은 없다. 그동안 전역 대표 tx에게는 출력·셈·hc send 모두 0
func TestIsolate1213ReturnOwnShare(t *testing.T) {
	k, r := isoTwo(t)
	k.n1Coord("ty", 300, r, false)
	now := time.Now()
	news := gl(now.Add(-time.Minute), "t5", "r-lane", "완료", "돌아온완료", "-", "*", "-", fR)
	blk := gl(now.Add(-40*time.Minute), "t6", "r-lane2", "막힘", "돌아온막힘", "-", "*", "-", fR)
	old := gl(now.Add(-3*time.Hour), "t7", "r-lane3", "착지", "묵은착지", "-", "*", "-", fR)
	win := []string{news, blk, old}
	n1Watch(t, "tx") // ty는 watch 없음
	x := isoEv(k, "tx", "cur.tx", win)
	if out := x.gate(win); len(out) != 0 {
		t.Errorf("ty가 없는 동안 전역 대표 tx 출력 0: %q", out)
	}
	if x.lost.n != 0 {
		t.Errorf("ty 몫 묵은 소식을 tx 셈에 넣음: %+v", x.lost)
	}
	x.lostSend()
	if s := k.sends(); s != "" {
		t.Errorf("ty가 없는 동안 tx에게 hc send 0: %q", s)
	}
	n1Watch(t, "tx", "ty") // ty의 watch가 뜸
	y := isoEv(k, "ty", "cur.ty", win)
	out := strings.Join(y.gate(win), "\n")
	if !strings.Contains(out, "돌아온완료") || !strings.Contains(out, "돌아온막힘") {
		t.Errorf("돌아온 ty가 막 생긴 소식·안 풀린 판단 필요 원문을 받음: %q", out)
	}
	if strings.Contains(out, "묵은착지") {
		t.Errorf("2시간 넘게 묵은 소식 원문은 ty에게도 안 감: %q", out)
	}
	// 40분 묵은 판단 필요(alert_escalate_min 30분 넘음)라도 놓침 막기(v.next)로 다른 프로젝트 전역 대표 tx에게 원문이 가지 않는다
	if out := isoEv(k, "tx", "cur.tx", win).gate(win); len(out) != 0 {
		t.Errorf("ty가 돌아온 뒤에도 tx 0(놓침 막기 포함): %q", out)
	}
}

// 요구 5: 프로젝트 대표가 모름(tri.Unknown)이어도 저장소가 확인된 판단 필요는 모든 지휘(v.all)가 아니고 전역 대표(다른 프로젝트)가 보내지 않는다.
// 저장소 대표 차례가 비고 전역 대표가 모름인 꼴도 같다 — 순수 판정(stubWorld)
func TestIsolate1213UnknownRepNotAll(t *testing.T) {
	now := time.Now()
	blk := gl(now, "t5", "r-lane", "막힘", "모름막힘", "-", "*", "-", fR)
	for _, c := range []struct {
		name string
		live map[string]tri.State
		reps map[string][]string
	}{
		{"프로젝트 대표 모름", map[string]tri.State{"ca": tri.Yes, "cb": tri.Unknown}, map[string][]string{fR: {"cb"}, "": {"ca", "cb"}}},
		{"프로젝트 대표 없음·전역 대표 모름", map[string]tri.State{"ca": tri.Unknown}, map[string][]string{"": {"ca"}}},
	} {
		v := stubWorld(now, []string{blk}, c.live, c.reps).judge(events.Cols(blk))
		if v.all {
			t.Errorf("%s: 저장소 확인된 판단 필요가 모든 지휘로: %+v", c.name, v)
		}
		if got := senders(v, now, "ca", "cb"); strings.Contains(got, "ca") {
			t.Errorf("%s: 전역 대표(다른 프로젝트) ca가 보냄: %q %+v", c.name, got, v)
		}
	}
}

// 요구 6(회귀 막기): 저장소 없는 운영 막힘은 전역 대표에게 그대로(다른 프로젝트 폴더에 선 전역 대표여도), 저장소 모름 판단 필요에서 받는 쪽
// 모름이면 모든 지휘 그대로, 받는 쪽이던 자기 지휘의 묵은 사건 셈(여섯째 칸 없음)은 그대로 보낸다
func TestIsolate1213KeepGlobal(t *testing.T) {
	now := time.Now()
	ops := gl(now, "-", events.OpsMerger, "막힘", "병합기 멈춤", "-", "*", "-", "")
	if v := stubWorld(now, []string{ops}, three, map[string][]string{"": {"ca", "cb"}}).judge(events.Cols(ops)); v.to != "ca" || senders(v, now, "ca", "cb", "cc") != "ca" {
		t.Errorf("운영 막힘은 전역 대표 ca: %+v", v)
	}
	unk := gl(now, "t8", "lane-b", "막힘", "저장소 모름", "-", "*", "-", "")
	if v := stubWorld(now, []string{unk}, map[string]tri.State{"ca": tri.Unknown, "cb": tri.Yes}, map[string][]string{"": {"ca", "cb"}}).judge(events.Cols(unk)); !v.all ||
		senders(v, now, "ca", "cb") != "ca,cb" {
		t.Errorf("저장소 모름 판단 필요·받는 쪽 모름은 모든 지휘: %+v", v)
	}
	k, _ := isoTwo(t)
	n1Watch(t, "tx")
	if out := isoEv(k, "tx", "cur.ops", []string{ops}).gate([]string{ops}); len(out) != 1 {
		t.Errorf("다른 프로젝트 폴더에 선 전역 대표 tx도 운영 막힘을 받는다: %q", out)
	}
	land := gl(now.Add(-15*time.Hour), "t8", "lane-a", "착지", "자기착지", "-", "*", "-", "")
	e := isoEv(k, "tx", "cur.own", []string{land})
	e.gate([]string{land})
	if e.lost.n != 1 || lostTold(e.wsf, "tx").n != 1 {
		t.Fatalf("받는 쪽이던 자기 몫 묵은 사건은 센다: %+v", e.lost)
	}
	e.lostSend()
	if s := k.sends(); !strings.HasPrefix(s, "tx"+tab) || !strings.Contains(s, "못 보낸 소식 1건(착지 1 · 막힘 0)") {
		t.Errorf("자기 몫 셈은 그대로 보낸다: %q", s)
	}
}

// 명시 주인(11칸)의 같은 실행 · 낡은 주인: 레인을 직접 띄운 실행(tx@100)은 지금 다른 프로젝트 폴더에 서 있어도 자기 레인 소식·판단 필요를 받는다.
// 같은 주소가 새 실행(created 200 — 끝나고 다시 뜬 터미널)이면 옛 실행이 맡던 다른 프로젝트 사건은 그 주소에 안 가고(recvOK 실행 대조) 그 프로젝트
// 받는 쪽이 없으니 기록만(v.note). 한계: 실행 칸이 없는 옛 꼴 11칸(HC_LANE_OWNER_RUN 없이 띄운 레인)은 같은 실행인지 가릴 재료가 없어 지금 그
// 주소의 지휘가 받는다 — 이 시험이 그 한계를 못박는다(바꾸면 이 줄을 고친다)
func TestIsolate1213OwnerRun(t *testing.T) {
	k, _ := isoTwo(t)
	n1Watch(t, "tx")
	at := time.Now().Add(-time.Minute)
	news := gl(at, "t8", "lane-r", "완료", "직접맡음", "-", "tx@100", "-", fR)
	blk := gl(at, "t8", "lane-r", "막힘", "직접막힘", "-", "tx@100", "-", fR)
	if got := n1Who(k, news, "tx"); got != "tx" {
		t.Errorf("같은 실행이 직접 맡은 레인 소식은 tx(지금 다른 프로젝트 폴더여도): %q", got)
	}
	if got := n1Who(k, blk, "tx"); got != "tx" {
		t.Errorf("같은 실행이 직접 맡은 판단 필요는 tx: %q", got)
	}
	k.n1Coord("tx", 200, k.d+"/q", false, fQ) // 같은 주소, 새 실행
	for _, l := range []string{news, blk} {
		e := isoEv(k, "tx", "cur.stale", []string{l})
		if out := e.gate([]string{l}); len(out) != 0 {
			t.Errorf("옛 실행(tx@100)이 맡던 다른 프로젝트 사건이 새 실행 tx에게 감: %q", out)
		}
		if v := e.vd[lineKey(l)]; v.owner != "" || v.to != "" || v.all || v.note != "tx" {
			t.Errorf("낡은 주인은 주인이 아니고 받는 쪽 없음 → 기록만: %+v", v)
		}
	}
	old := gl(at, "t8", "lane-r", "완료", "옛꼴", "-", "tx", "-", fR)
	if got := n1Who(k, old, "tx"); got != "tx" {
		t.Errorf("한계(실행 칸 없는 옛 꼴 11칸은 지금 그 주소 지휘): %q", got)
	}
}

// 한 바퀴에 섞인 사건과 재시작: 다른 프로젝트 폴더에 선 tx에게 자기 레인(tx@100) 새 소식·자기 레인 묵은 착지·받는 쪽 없는 다른 프로젝트 새 소식·
// 묵은 착지·저장소 없는 운영 막힘이 함께 들면 — 나가는 것은 자기 소식과 운영 막힘뿐, 셈은 자기 몫 1건뿐. 재시작(lostTold)·보낸 요약 줄에도
// 다른 프로젝트 이름·수가 섞이지 않는다
func TestIsolate1213Mixed(t *testing.T) {
	k, _ := isoTwo(t)
	n1Watch(t, "tx")
	now := time.Now()
	ownNew := gl(now.Add(-time.Minute), "t8", "lane-o", "완료", "자기새", "-", "tx@100", "-", fR)
	ownOld := gl(now.Add(-3*time.Hour), "t8", "lane-o", "착지", "자기옛", "-", "tx@100", "-", fR)
	othNew := gl(now.Add(-time.Minute), "t9", "lane-z", "완료", "남새", "-", "*", "-", fR)
	othOld := gl(now.Add(-4*time.Hour), "t9", "lane-z", "착지", "남옛", "-", "*", "-", fR)
	ops := gl(now.Add(-time.Minute), "-", events.OpsMerger, "막힘", "병합기 멈춤", "-", "*", "-", "")
	all := []string{ownOld, othOld, ownNew, othNew, ops}
	e := isoEv(k, "tx", "cur.mix", all)
	out := e.gate(all)
	if strings.Join(out, "\n") != ownNew+"\n"+ops {
		t.Errorf("섞인 바퀴에서 나가는 것은 자기 새 소식·운영 막힘뿐: %q", out)
	}
	if e.lost.n != 1 || e.lost.land != 1 {
		t.Errorf("셈은 자기 묵은 착지 1건뿐: %+v", e.lost)
	}
	if lt := lostTold(e.wsf, "tx"); lt.n != 1 {
		t.Errorf("재시작 뒤 셈도 자기 몫 1건뿐: %+v", lt)
	}
	e.lostSend()
	if s := k.sends(); strings.Count(s, "\n") != 1 || !strings.Contains(s, "못 보낸 소식 1건(착지 1 · 막힘 0)") || strings.Contains(s, "rproj") || strings.Contains(s, "남") {
		t.Errorf("요약 줄은 자기 몫만: %q", s)
	}
	if n, l := isoLog(k, "받는 쪽 없는 rproj 착지"); n != 1 || strings.Contains(l, "남옛") {
		t.Errorf("다른 프로젝트 묵은 착지는 운영 기록 한 줄(원문 없음): %d %q", n, l)
	}
}
