//go:build !windows

package main

// ht-blocked-answered(2026-12-01, 사용자가 같은 것을 두 번 물음 — 상황판 빨간 「막힘」 셋 가운데 둘은 지휘가 이미 hc-fill note로 답해
// 레인이 working): 막힘 단계 줄에 막힘 뒤 답(coord-notes.md 지휘 머리 줄·다시 맞춤 장부 줄 — adviseMoving과 같은 읽기 blockedAfter)이
// 있으면 status·ls(stViews)·상태 한 장(state — 웹 상황판이 읽는 것)이 같은 글로 「레인 고치는 중(지휘 답 HH:MM)」, 쉬면
// 「막힘(지휘 판단): 지휘 답 HH:MM 뒤 레인이 아직 안 움직임 — …」(ht-stage-who-acts 글). 틀은 advise_stale_test.go의 bsFx(로컬 기계 m의 레인 bl이 10분 전 막힘)

import (
	"strings"
	"testing"
	"time"
)

// blkSeen: 레인 bl의 stViews 단계(status·ls) · 상태 한 장의 단계·종류·단계 나이 — 단계 글은 둘이 같아야 한다
func (s *bsT) blkSeen() (string, string, *int) {
	s.t.Helper()
	var rows []Row
	for _, l := range readLines(Q) {
		rows = append(rows, splitRow(l))
	}
	v := stViews(rows, stReadSrc(), s.now)[0].Stage
	for _, l := range stateCollect(s.now).Lanes {
		if l.Name == "bl" {
			if l.Stage != v {
				s.t.Fatalf("status·ls 「%s」 · state 「%s」 — 어긋남", v, l.Stage)
			}
			return v, l.Kind, l.StageAgeS
		}
	}
	s.t.Fatal("상태 한 장에 레인 bl 없음")
	return "", "", nil
}

func (s *bsT) want(stage, kind string) {
	s.t.Helper()
	if st, k, _ := s.blkSeen(); st != stage || k != kind {
		s.t.Fatalf("단계 「%s」(%s) — 「%s」(%s)이어야", st, k, stage, kind)
	}
}

func hm(t time.Time) string { return t.Local().Format("15:04") }

// 막힘 → 막힘 뒤 지휘 note → working: 레인 고치는 중(작업), 단계 나이는 답부터. idle·done: 지휘 판단(답 뒤 안 움직임)
func TestStageBlockedAnswered(t *testing.T) {
	s := bsFx(t, "정할 것")
	s.want("막힘(지휘 판단): 정할 것", kBlocked)
	at := s.now.Add(-5 * time.Minute)
	s.note(at)
	idle := "막힘(지휘 판단): 지휘 답 " + hm(at) + " 뒤 레인이 아직 안 움직임 — 정할 것"
	for _, c := range []struct{ live, stage, kind string }{
		{"working", "레인 고치는 중(지휘 답 " + hm(at) + ")", kWork},
		{"idle", idle, kBlocked},
		{"done", idle, kBlocked},
	} {
		s.status = c.live
		s.term()
		s.want(c.stage, c.kind)
		if _, _, a := s.blkSeen(); a == nil || *a/60 != 5 {
			t.Errorf("%s: 단계 나이 %v — 답한 뒤 5분이어야", c.live, a)
		}
	}
	// 같은 바퀴 두 번(읽기만 — 두 번째도 같은 글)
	s.want(idle, kBlocked)
}

// 손댈 것(감사 atpcb6c 중간 1): 답한 막힘은 lane-escalated가 아니고, 답부터 state_stage분 안이면 아무 항목도 없고 넘으면 lane-long
// 하나(working·idle 모두 — 쉬는 줄은 「답 받고도 안 움직임」, 옛 코드는 Moving으로 영영 안 냈다)
func TestStageBlockedAnsweredAdvise(t *testing.T) {
	for _, live := range []string{"working", "idle"} {
		s := bsFx(t, "정할 것")
		m := time.Duration(knobInt("state_stage")) * time.Minute
		wr(t, DATA+"/last.tsv", "bl\t막힘\t-\t"+s.now.Add(-m-20*time.Minute).Format("15:04")+"\t정할 것\t-\tfresh\tr9\n")
		s.status = live
		s.term()
		items := func() string {
			var k []string
			for _, it := range adviseNow(s.now).Items {
				if strings.HasSuffix(it.Key, ":bl") {
					k = append(k, it.Key)
				}
			}
			return strings.Join(k, ",")
		}
		s.note(s.now.Add(-m + 10*time.Minute))
		if k := items(); k != "" {
			t.Errorf("%s: 답 뒤 state_stage분 안인데 %q", live, k)
		}
		s.note(s.now.Add(-m - 10*time.Minute))
		if k := items(); k != "lane-long:bl" {
			t.Errorf("%s: 답 뒤 state_stage분 넘음 — lane-long:bl 하나여야, %q", live, k)
		}
	}
}

// 답하지 않은 막힘은 레인이 working이어도 빨간 막힘(손댈 것은 지금처럼 working으로 빠진다 — 묻는 것이 다르다).
// 막힘 앞 옛 쪽지 · 답 뒤 새 막힘 보고 → 막힘
func TestStageBlockedNotAnswered(t *testing.T) {
	s := bsFx(t, "정할 것")
	s.status = "working"
	s.term()
	s.want("막힘(지휘 판단): 정할 것", kBlocked)

	s = bsFx(t, "정할 것")
	s.note(s.now.Add(-30 * time.Minute))
	s.want("막힘(지휘 판단): 정할 것", kBlocked)

	s = bsFx(t, "정할 것")
	s.note(s.now.Add(-8 * time.Minute))
	s.status = "working"
	s.term()
	s.want("레인 고치는 중(지휘 답 "+hm(s.now.Add(-8*time.Minute))+")", kWork)
	wr(t, DATA+"/last.tsv", "bl\t막힘\t-\t"+s.now.Add(-2*time.Minute).Format("15:04")+"\t또 정할 것\t-\tfresh\tr9\n")
	s.want("막힘(지휘 판단): 또 정할 것", kBlocked)
}

// 병합기 반송 막힘을 자동 다시 맞춤이 받음(막힘 뒤 장부 줄) — adviseMoving과 같은 답. 막힘 앞 장부 줄은 아님
func TestStageBlockedReland(t *testing.T) {
	s := bsFx(t, "병합기: 착지 실패(종료 3, 충돌 PRD.md)")
	z := func(d time.Duration) string { return s.now.Add(d).UTC().Format("2006-01-02T15:04:05Z") }
	led := "#since\t2026-11-01T00:00:00Z\n" + strings.Join([]string{"1-bl", "bl", "main", "보냄", "t7", z(-2 * time.Hour), "m/t1", "글"}, "\t") + "\n"
	wr(t, DATA+"/reland.tsv", led)
	s.want("막힘(지휘 판단): 병합기: 착지 실패(종료 3, 충돌 PRD.md)", kBlocked)
	wr(t, DATA+"/reland.tsv", led+strings.Join([]string{"2-bl", "bl", "main", "보냄", "t7", z(-4 * time.Minute), "m/t1", "글"}, "\t")+"\n")
	s.status = "working"
	s.term()
	s.want("레인 고치는 중(자동 다시 맞춤 보냄 "+hm(s.now.Add(-4*time.Minute))+")", kWork)
}

// coord-notes.md를 못 읽음(원격 실패 — 기계 w의 가짜 hc exec는 아무것도 안 냄) → 지금 그대로 막힘(모름은 막힘 쪽)
func TestStageBlockedNotesUnread(t *testing.T) {
	s := bsFx(t, "정할 것")
	s.note(s.now.Add(-5 * time.Minute))
	add := s.now.Add(-3 * time.Hour).Format("2006-01-02T15:04")
	wr(t, Q, strings.Join([]string{"bl", "app", "b", "-", "-", "up", "w", "w/t7", "-", add, "-", "m/t1", "normal", "-", "-", "-", "r9"}, "\t")+"\n")
	wr(t, DATA+"/lsjson", `{"terminals":[{"address":"w/t7","name":"bl","status":"working","state":"live"}]}`)
	s.want("막힘(지휘 판단): 정할 것", kBlocked)
}
