package main

// 받는 쪽 한 곳(bnReceive — 2026-12-01 사용자 결정 「규칙 하나로 한 바퀴 더 — 받는 쪽 한 곳」): 병합기 반송 사건은 처음 본 바퀴에 판정과 무관하게
// 장부에 「옴」을 먼저 적고, 판정은 장부 줄에서만. 글이 잘려 참조가 없으면 원격에서 레인 이름으로, 그래도 없으면 참조 모름 + 알림 한 번

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// bsCutEv <시각> <레인>: 반송 참조가 잘려 나간 병합기 반송 사건(실제 꼴 — 「착지 실패(종료 3, 충돌 …) — 쌓인 제출 — …」가 854자에서 끊김)
func bsCutEv(tm, lane string) string {
	msg := "병합기: 착지 실패(종료 3, 충돌 a.go) — 쌓인 제출 — " + strings.Repeat("선행 제출 위에 얹은 결과 ", 40)
	return strings.Join([]string{tm, "box", "-", lane, "막힘", "-", msg, "-", "t9", "-", "-", "-"}, "\t")
}

// bsRows <결과 낱말> <큐 이름>: 장부에서 그 반송의 그 결과 줄 수
func bsRows(t *testing.T, what, n string) int {
	t.Helper()
	k := 0
	for _, r := range readRows(DATA + "/reland.tsv") {
		if r.F(rlFailed) == n && r.F(rlWhat) == what {
			k++
		}
	}
	return k
}

// 표 칸 「없음 × 반송 옴」: 받는 꼴 반송은 판정과 무관하게 먼저 「옴」 한 줄(보낸 병합기·사건 시각·받는 지휘·사건 글·열쇠·참조 얻은 곳), 같은 사건이
// 두 번·두 바퀴 와도 한 번. 깔리는 순간: 옛 꼴 장부에 이미 있는 반송·#since 앞 사건·받지 않는 꼴은 받지 않는다(거짓 알림 0)
func TestBsReceiveFirst(t *testing.T) {
	_, _, n := beFix(t, "l-rf")
	OREC, TERMS, CONN = []Row{{"l-rf", "app", "far", "far/t3", utcnow(), "-", ",-,", "-"}}, nil, nil // 원래 실행 모름 — 판정은 옴 그대로
	ev := rlEv(bsAt(-time.Minute), "l-rf", n, "착지 실패(종료 1)", "t9")
	old := "99-l-old"
	bsLed(old, "l-old", "보냄", "here/t7", bsAt(-2*time.Hour)) // 옛 꼴 장부(옴 줄 없음)
	EV = []string{ev, ev, rlEv(bsAt(-90*time.Minute), "l-old", old, "착지 실패(종료 1)", "t9"),
		rlEv("2026-11-21T00:00:00Z", "l-pre", "50-l-pre", "착지 실패(종료 1)", "t9"),
		rlEv(bsAt(-time.Minute), "l-of", "60-l-of", "기본 브랜치에 없는 전용 착지 스크립트를 들이는 제출", "t9")}
	beTick(t)
	beTick(t)
	b, _ := bnOf(bnNow(), n)
	r := readRows(DATA + "/reland.tsv")
	var first Row
	for _, x := range r {
		if x.F(rlFailed) == n {
			first = x
			break
		}
	}
	if b.St != bsCame || bsRows(t, "옴", n) != 1 || first.F(rlWhat) != "옴" || first.F(rlArg) != "box/-" || first.F(rlAt) != splitRow(ev).F(evTime) ||
		first.F(rlOwner) != "t9" || !strings.Contains(first.F(rlMsg), "refs/merge-failed/"+n+" ") || first.F(rlRef) != "글" {
		t.Fatalf("옴 한 줄(먼저, 사건 글과 함께): %+v\n%s", b, ledger(t))
	}
	for _, x := range []string{old, "50-l-pre", "60-l-of"} {
		if bsRows(t, "옴", x) != 0 {
			t.Fatalf("%s 는 받지 않는다: %s", x, ledger(t))
		}
	}
	if rep, _ := readFile(DATA + "/reports"); rep != "" {
		t.Fatalf("받기만 한 바퀴에 알림: %q", rep)
	}
}

// 감사 atpcgr1 중간 1 재현(TestZZIntakeUnknownWindowLost) — 표 칸 「옴 × 못 읽음」: 원래 실행 모름 → 사건 창 밖으로 밀림 → 그 기계가 다시 붙음(원래
// 실행 없음). 받아 적은 장부 줄로 판정이 이어져 같은 이름 다시 띄움. 고치기 전(e5196d70): 모름 보류가 장부에 안 남아 아무도 받지 않음(줄 up)
func TestBsIntakeWindowLost(t *testing.T) {
	_, _, n := beFix(t, "l-wl")
	OREC, TERMS, CONN = []Row{{"l-wl", "app", "far", "far/t3", utcnow(), "-", ",-,", "-"}}, nil, nil
	EV = []string{rlEv(bsAt(-time.Minute), "l-wl", n, "착지 실패(종료 3, 충돌 a.go)", "t9")}
	beTick(t)
	EV, CONN = nil, []string{"far"}
	var out string
	for i := 0; i < 3; i++ {
		out = beTick(t)
	}
	b, ok := bnOf(bnNow(), n)
	if r := qrow("l-wl"); !ok || b.St != bsAwait || r.F(qState) != "wait" || rowMode(r) != mBounced || !strings.Contains(bounceSec("l-wl"), "충돌 a.go") {
		t.Fatalf("장부에서 이어 다시 띄움(절에 받아 적은 사건 글): %+v %v\n%s\n%s", b, qrow("l-wl"), ledger(t), out)
	}
}

// 글이 잘려 반송 참조가 빠진 사건 — 원격 refs/merge-failed/*-<레인>에서 찾으면 그 참조로 받아 판정이 이어지고, 없으면 참조 모름(그만둠 + 지휘에 한 번,
// 되풀이 없음), 원격을 못 읽으면 옴 그대로 두었다가 찾으면 그 참조로 받고 참조 모름 이름은 넘어섬, 그 줄이 빠졌으면 조용히 지움.
// 고치기 전: relandQRe가 안 맞으면 말없이 건너뜀(운영 12-01 10:35 반송 하나가 사라짐)
func TestBsCutRef(t *testing.T) {
	t.Run("원격에서-찾음", func(t *testing.T) {
		_, _, n := beFix(t, "l-cr")
		EV = []string{bsCutEv(bsAt(-time.Minute), "l-cr")}
		out := beTick(t)
		b, _ := bnOf(bnNow(), n)
		if b.St != bsAssigned || bsRows(t, "옴", n) != 1 || !strings.Contains(ledger(t), "\t원격\n") {
			t.Fatalf("원격 참조로 받아 맡김: %+v\n%s\n%s", b, ledger(t), out)
		}
	})
	noRef := func(t *testing.T, lane string) (string, string, func(string, ...string), string) {
		w, git, n := beFix(t, lane)
		git(w, "push", "-q", "origin", ":refs/merge-failed/"+n)
		tm := bsAt(-time.Minute)
		EV = []string{bsCutEv(tm, lane)}
		at, _ := time.Parse("2006-01-02T15:04:05Z", tm)
		return n, fmt.Sprintf("%d-%s", at.Unix(), lane), git, w
	}
	t.Run("원격에도-없음", func(t *testing.T) {
		_, syn, _, _ := noRef(t, "l-cn")
		beTick(t)
		beTick(t)
		b, _ := bnOf(bnNow(), syn)
		rep, _ := readFile(DATA + "/reports")
		if b.St != bsClosed || b.Close != bcQuit || !b.NoRef || strings.Count(rep, "hf:reland:"+syn+":quit") != 1 || !strings.Contains(rep, "참조 모름") {
			t.Fatalf("참조 모름 그만둠 + 알림 한 번: %+v\n%q\n%s", b, rep, ledger(t))
		}
	})
	t.Run("못-읽음-뒤에-찾음", func(t *testing.T) {
		n, syn, git, w := noRef(t, "l-cu")
		rlFakeGit(t)
		os.WriteFile(DATA+"/lsmode", []byte("fail"), 0o644)
		beTick(t)
		if b, _ := bnOf(bnNow(), syn); b.St != bsCame || !b.NoRef {
			t.Fatalf("원격 못 읽음 — 참조 모름 이름으로 받고 옴 그대로: %+v\n%s", b, ledger(t))
		}
		os.WriteFile(DATA+"/lsmode", []byte("real"), 0o644)
		rlPush(t, w, git, n)
		out := beTick(t)
		s, _ := bnOf(bnNow(), syn)
		b, _ := bnOf(bnNow(), n)
		f, _ := bnFor("l-cu")
		if s.St != bsClosed || s.Close != bcSuper || s.Why != n || b.St != bsAssigned || f.N != n {
			t.Fatalf("찾은 참조로 받아 이어 감·참조 모름 이름은 넘어섬: %+v %+v %s\n%s\n%s", s, b, f.N, ledger(t), out)
		}
		if rep, _ := readFile(DATA + "/reports"); strings.Contains(rep, ":quit") {
			t.Fatalf("거짓 그만둠 알림: %q", rep)
		}
	})
	t.Run("줄-빠짐", func(t *testing.T) {
		_, syn, _, _ := noRef(t, "l-cg")
		rmLane(t, "l-cg")
		beTick(t)
		b, _ := bnOf(bnNow(), syn)
		if rep, _ := readFile(DATA + "/reports"); b.St != bsClosed || b.Close != bcDrop || rep != "" {
			t.Fatalf("줄이 빠졌으면 조용히 지움: %+v %q\n%s", b, rep, ledger(t))
		}
	})
	t.Run("끝난-줄", func(t *testing.T) { // 깔리는 순간 사건 창에 남은 잘린 옛 반송 — 그 줄은 이미 끝 칸이 적힘: 거짓 알림 0
		_, syn, _, _ := noRef(t, "l-ce")
		var txt strings.Builder
		for _, r := range qRows() {
			if r.F(qName) == "l-ce" {
				r = rowEndSet(r, rowEndV{endLanded, time.Now().Unix(), "beef0001"})
			}
			txt.WriteString(r.Line() + "\n")
		}
		os.WriteFile(Q, []byte(txt.String()), 0o644)
		beTick(t)
		b, _ := bnOf(bnNow(), syn)
		if rep, _ := readFile(DATA + "/reports"); b.St != bsClosed || b.Close != bcDrop || rep != "" {
			t.Fatalf("끝난 줄이면 조용히 지움: %+v %q\n%s", b, rep, ledger(t))
		}
	})
}

// 표 칸 「옴 × 다시 반송」·「옴 × 꼴 밖 다시 반송」: 받아 적고 아직 주인을 못 정한 반송(원래 실행 모름) 뒤에 그 레인의 다른 제출이 또 반송되면 넘어섬
func TestBsCameSuper(t *testing.T) {
	for _, c := range []struct{ name, why, want string }{
		{"받는-꼴", "착지 실패(종료 1)", "넘어섬\t"},
		{"꼴-밖", "기본 브랜치에 없는 전용 착지 스크립트를 들이는 제출", "넘어섬\t꼴 밖 "},
	} {
		t.Run(c.name, func(t *testing.T) {
			w, git, n := beFix(t, "l-cs")
			OREC, TERMS, CONN = []Row{{"l-cs", "app", "far", "far/t3", utcnow(), "-", ",-,", "-"}}, nil, nil
			EV = []string{rlEv(bsAt(-2*time.Minute), "l-cs", n, "착지 실패(종료 1)", "t9")}
			beTick(t)
			m := fmt.Sprintf("%d-l-cs", time.Now().Unix()+30)
			rlPush(t, w, git, m)
			EV = append(EV, rlEv(bsAt(-time.Minute), "l-cs", m, c.why, "t9"))
			out := beTick(t)
			if b, _ := bnOf(bnNow(), n); b.St != bsClosed || b.Close != bcSuper || !strings.Contains(ledger(t), n+"\tl-cs\tl-cs\t"+c.want+m+"\t") {
				t.Fatalf("옴이 넘어섬: %+v\n%s\n%s", b, ledger(t), out)
			}
		})
	}
}
