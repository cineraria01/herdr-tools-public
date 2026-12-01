package main

// 감사 atpcen3 중간 1 「모름을 전이에 씀」과 같은 꼴: 주인·원래 실행이 다른 기계에 있어 지금을 모르면(그 기계 연결 안 됨 · 그 기계 사건 모름 ·
// 터미널 목록 못 읽음) 반송을 닫지도(줄 지움·참조 사라짐·끝 칸 그만둠) 다시 띄우지도(반송 옴) 않는다 — 모름은 전이하지 않는다

import (
	"testing"
	"time"
)

// 표 칸 「맡김 × 못 읽음」·「고치는 중 × 못 읽음」: 줄 지움·반송 참조 사라짐 갈래가 주인 판정 한 곳(bnOwnerLets)을 본다 — 모름이면 그대로, 그 기계를
// 다시 읽어 주인이 쉬면 그때 닫힘 지움. 고치기 전(537262cd): 참조 사라짐·줄 지움 둘 다 「일함이 아니면」으로 모름을 닫음으로 읽었다
func TestBsOwnerUnknownHolds(t *testing.T) {
	for _, st := range []bnSt{bsAssigned, bsFixing} {
		for _, gone := range []string{"참조", "줄"} {
			for _, why := range []string{"연결 안 됨", "사건 모름"} {
				t.Run(string(st)+"/"+gone+"/"+why, func(t *testing.T) {
					w, git, n := beFix(t, "l-ou")
					TERMS, CONN = nil, nil
					o := "far/t5"
					switch st {
					case bsAssigned:
						bsLed(n, "l-ou", "보냄", o, utcnow())
					case bsFixing:
						o = "far/t6"
						bsLed(n, "l-ou", "다시 띄움", "l-ou", utcnow())
						bsLed(n, "l-ou", "주인", o, utcnow())
						qset(true, qrow("l-ou").F(qRID), "l-ou", "up", "far", o, "-", "-", "")
					}
					bev := rlEv(bsAt(-time.Minute), "l-ou", n, "착지 실패(종료 1)", "t9")
					EV = []string{bev}
					if why == "사건 모름" {
						CONN, EV = []string{"far"}, []string{bev, "모름 far"}
					}
					if gone == "참조" {
						git(w, "push", "-q", "origin", ":refs/merge-failed/"+n)
					} else {
						rmLane(t, "l-ou")
					}
					out := beTick(t)
					if b, _ := bnOf(bnNow(), n); b.St != st {
						t.Fatalf("주인 모름이면 %s 그대로: %+v\n%s\n%s", st, b, ledger(t), out)
					}
					CONN, EV = []string{"far"}, []string{bev}
					TERMS = []Term{{"far", o, "claude", "l-ou", "idle", "-"}}
					out = beTick(t)
					if b, _ := bnOf(bnNow(), n); b.St != bsClosed || b.Close != bcDrop {
						t.Fatalf("그 기계를 읽어 주인이 쉬면 닫힘 지움: %+v\n%s\n%s", b, ledger(t), out)
					}
				})
			}
		}
	}
}

// 표 칸 「옴 × 고름」의 모름: 원래 실행(far/t3)이 살아 있는지 모르면(그 기계 연결 안 됨) 받아 적기만 하고(옴) 맡기지도 같은 이름을 다시 띄우지도
// 않는다 — 그 기계를 읽어 살아 있으면 맡김. 고치기 전: 모름을 닫힘으로 읽어 같은 이름을 다시 띄웠다(살아 있는 원래 실행 옆에 같은 일이 하나 더)
func TestBsIntakeOwnerUnknown(t *testing.T) {
	_, _, n := beFix(t, "l-iu")
	OREC = []Row{{"l-iu", "app", "far", "far/t3", utcnow(), "-", ",-,", "-"}}
	TERMS, CONN = nil, nil
	EV = []string{rlEv(bsAt(-time.Minute), "l-iu", n, "착지 실패(종료 1)", "t9")}
	out := beTick(t)
	if b, _ := bnOf(bnNow(), n); b.St != bsCame || qrow("l-iu").F(qState) != "up" {
		t.Fatalf("모름이면 옴 그대로·줄 그대로: %+v %v\n%s\n%s", b, qrow("l-iu"), ledger(t), out)
	}
	CONN, TERMS = []string{"far"}, []Term{{"far", "far/t3", "claude", "l-iu", "working", "-"}}
	out = beTick(t)
	if b, _ := bnOf(bnNow(), n); b.St != bsAssigned || b.Owner != "far/t3" {
		t.Fatalf("그 기계를 읽어 살아 있으면 맡김: %+v\n%s\n%s", b, ledger(t), out)
	}
}

// 끝 칸 「반송됨 — 그만둠」: 그만둔 반송의 줄 실행이 없음·쉼이면 끝, 일함·막힘·모름(「?…」 — 연결 안 됨·목록 못 읽음)이면 끝으로 적지 않는다.
// 고치기 전: 「working·blocked가 아니면」이라 모름을 끝으로 적었다
func TestBsQuitEndLiveUnknown(t *testing.T) {
	n := bsState(t, "l-qe", bsAssigned)
	bsLed(n, "l-qe", "그만둠", "주인이 다시 내지 않고 끝남", utcnow())
	for live, want := range map[string]bool{"": true, "idle": true, "done": true, "working": false, "blocked": false, "?연결 안 됨": false, "?hc ls 못 읽음": false, "?표에 없음": false} {
		if txt, _, end := stBounce(qrow("l-qe"), 0, readRows(DATA+"/reland.tsv"), nil, nil, live, stSee{}); end != want {
			t.Errorf("실행 %q → 끝 %v(%q), 바람 %v", live, end, txt, want)
		}
	}
}
