package main

import (
	"os"
	"strings"
	"testing"

	"herdr-tools/internal/opsstate"
)

// 바퀴 차례: 쉼 한 문(restTick — 턴 끝 터미널의 쉼 판정)이 그것을 읽는 감사·멈춤(손댈 것·운영 에이전트 포함)·반송·자리 셈보다 먼저
// (ht-rest-one-door — 거꾸로면 그 판정들이 바퀴마다 터미널 하나씩 따로 묻는다. 옛 판은 hang.tsv b-live를 적는 hangTick이 먼저여야 했다,
// 감사 atp2gk8-mt7ny8 중간)
func TestRunRestBeforeJudges(t *testing.T) {
	b, err := os.ReadFile("run.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	r := strings.Index(src, "\trestTick()")
	for _, f := range []string{"\tauditTick()", "\tstallTick()", "\trelandTick()", "\tcountSeats()"} {
		if i := strings.Index(src, f); r < 0 || i < 0 || r > i {
			t.Fatalf("run 차례: restTick %d · %s %d — restTick이 먼저여야", r, strings.TrimSpace(f), i)
		}
	}
}

// 「끝났는데 보고 없음」 오경보 두 꼴(2026-11-25~26 ht-advise-done-noreport):
// d1a-r1430-frame-memory — 병합기에 제출한 뒤 「착지 안 됨」 중간 메모를 하나 더 남겨 마지막 보고가 중간이었다(착지·반송 결과를 기다리는 중).
// d1a-r1434-tiktok-cdn-refused — 턴은 끝났지만(done) 「1 shell still running」, 배경 셸로 마지막 검증을 기다리는 중이었다.
// 턴 끝이고 쉼 한 문이 쉼(배경이 끝남)인데 보고가 없으면 지금처럼 알린다. 쉼 모름·바퀴 확인 전(턴이 지난 바퀴 뒤에 끝남 — 조사 S-1)이면
// 알리지 않는다(ht-rest-one-door — 옛 판은 화면 글의 hang.tsv b-live로 봤다)
func TestAdviseDoneNoReportWaits(t *testing.T) {
	sid := "box-20261125T231400-4242"
	sub := isEv("2026-11-25T14:14:00Z", "box", "제출", "990dea01aaaabbbb", sid+" → refs/merge-queue/1-l-x (병합기 mg 가 main 에 넣는다)", "submit:"+sid)
	memo := isEv("2026-11-25T14:15:00Z", "box", "중간", "990dea01aaaabbbb", "착지 안 됨 — 병합기 결과 기다림", "-")
	memoNoSHA := isEv("2026-11-25T14:15:00Z", "box", "중간", "-", "착지 안 됨", "-")
	newWork := isEv("2026-11-25T14:20:00Z", "box", "중간", "1234567800000000", "다른 커밋으로 이어 감", "-")
	work := isEv("2026-11-25T14:10:00Z", "box", "중간", "abcdef12", "검증 돌림", "-")
	land := isEv("2026-11-25T14:30:00Z", "mg", "착지", "0123456789abcdef", "병합기: 착지 — 제출 ID "+sid+", 묶음 1", "-")
	for _, c := range []struct {
		name  string
		ev    []string
		rest  string // rest.tsv 판정(빈 값 = 줄 없음 — 바퀴 확인 전)
		stage string // 단계 머리
		alert bool   // lane-done 알림
	}{
		{"제출 뒤 중간 메모 — 착지 기다림", []string{sub, memo}, "quiet", "제출됨", false},
		{"제출 뒤 sha 없는 중간 메모 — 착지 기다림", []string{sub, memoNoSHA}, "quiet", "제출됨", false},
		{"제출 뒤 결과가 옴 — 그 결과", []string{sub, memo, land}, "quiet", "착지", false},
		{"제출 뒤 다른 커밋으로 중간 — 제출을 기다리는 것이 아니다", []string{sub, newWork}, "quiet", "턴 끝(done) — 보고 없음", true},
		{"배경 일 도는 중 — 배경 일 기다림", []string{work}, "busy", "배경 일 기다림(done · 배경 작업 1개 도는 중)", false},
		{"쉼 모름 — 미룸", []string{work}, "unknown", "턴 끝(done) — 쉼 모름(", false},
		{"바퀴 확인 전(턴이 지난 바퀴 뒤에 끝남) — 미룸", []string{work}, "", "턴 끝(done) — 쉼 모름(바퀴 확인 전)", false},
		{"배경 끝 + 보고 없음 — 알림", []string{work}, "quiet", "턴 끝(done) — 보고 없음", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			setData(t)
			oMGM, oEV := MGM, EV
			t.Cleanup(func() { MGM, EV = oMGM, oEV })
			MGM, EV = " mg", c.ev
			if err := os.WriteFile(DATA+"/try.tsv", []byte("l-x\t-\t-\t-\t-\tt1\tt1@1000\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			sig := map[string]string{"busy": "배경 작업 1개 도는 중", "unknown": "ps 실패"}[c.rest]
			if err := os.WriteFile(DATA+"/rest.tsv", []byte(restRow("t1", "l-y", "done", "busy", "x")), 0o644); err != nil { // 남의 줄만 — 바퀴 확인 전
				t.Fatal(err)
			}
			if c.rest != "" {
				if err := os.WriteFile(DATA+"/rest.tsv", []byte(restRow("t1", "l-x", "done", c.rest, sig)), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			l := evLast("l-x", "t1")
			last := Row{"l-x", evF(l, evState), head(evF(l, evSHA), 8), "14:15", "-", "14:40", "fresh", "r1"}
			stage := stStage(stIn{State: "up", Live: "done", Last: last, Pos: -1, Rest: restLast("t1", "l-x")})
			if !strings.HasPrefix(stage, c.stage) {
				t.Fatalf("단계 %q — 바람 머리 %q", stage, c.stage)
			}
			s := opsstate.State{Lanes: []opsstate.Lane{{Name: "l-x", Machine: "box", Stage: stage, Open: true}}}
			it := opsstate.Advise(s, opsstate.Facts{Addr: map[string]string{"l-x": "t1"}}, opsstate.Thresholds{StageMin: 90})
			got := false
			for _, x := range it {
				got = got || x.Kind == "lane-done"
			}
			if got != c.alert {
				t.Fatalf("lane-done %v — 바람 %v (%v)", got, c.alert, opsstate.Summaries(it))
			}
		})
	}
}
