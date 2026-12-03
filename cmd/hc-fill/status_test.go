package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/mergerstate"
)

// status 단계: 상태 조합마다 한 줄(go-lane-status)
func TestStatusStage(t *testing.T) {
	last := func(st, sha, msg string) Row { return Row{"l", st, sha, "12:00", msg, "12:01", "fresh", "r1"} }
	cases := []struct {
		in   stIn
		want string
	}{
		{stIn{State: "wait"}, "대기"},
		{stIn{State: "wait", Mode: mParked}, "대기(주차 — 선행 기다림)"},
		{stIn{State: "sent"}, "되돌려줌"},
		{stIn{State: "up", Live: "working"}, "작업 중(working)"},
		{stIn{State: "up", Live: "?연결 안 됨"}, "모름(연결 안 됨)"},
		{stIn{State: "up", Live: "?연결 확인 못 함"}, "모름(연결 확인 못 함)"},
		{stIn{State: "up", Live: "?hc ls 못 읽음"}, "모름(hc ls 못 읽음)"},
		{stIn{State: "up"}, stNoTerm}, // 끝 칸이 없으면 「끝남」이 아니다(ht-row-end-state 감사 중간 1)
		{stIn{State: "up", Last: last("착지", "abcd1234", "x")}, "착지 보고 abcd1234(끝 확인 전)"},
		{stIn{State: "up", End: rowEndV{endCleaned, 1795000000, "-"}}, "끝남"},
		{stIn{State: "up", Live: "idle", Last: last("완료", "abcd1234", "x")}, "완료 abcd1234"},
		{stIn{State: "up", Live: "idle", Last: last("완료", "abcd1234", "x"), Aud: "자동 감사(완료 기다림)"}, "완료 abcd1234"},
		{stIn{State: "up", Live: "idle", Last: last("완료", "abcd1234", "x"), Aud: "감사 중(1번째)"}, "감사 중(1번째)"},
		{stIn{State: "up", Live: "working", Last: last("중간", "-", "x"), Aud: "감사 지적 2번째"}, "감사 지적 2번째"},
		{stIn{State: "up", Live: "idle", Last: last("제출", "abcd1234", "x"), Pos: 1}, "제출됨(병합기 줄 맨 앞)"},
		{stIn{State: "up", Live: "idle", Last: last("제출", "abcd1234", "x"), Pos: 3}, "제출됨(병합기 줄 3번째)"},
		{stIn{State: "up", Last: last("제출", "abcd1234", "x"), Pos: -1}, "제출됨(병합기 줄 모름)"},
		{stIn{State: "up", Last: last("제출", "abcd1234", "x")}, "제출됨(줄에서 빠짐 — 결과 기다림)"},
		{stIn{State: "up", Last: last("착지", "beef0001", "x"), Aud: "감사 통과 받음"}, "착지 보고 beef0001(끝 확인 전)"}, // 끝 칸 전 — 끝 아님
		{stIn{State: "up", Live: "idle", Last: last("막힘", "-", "선행 대기 초과")}, "막힘(지휘 판단): 선행 대기 초과"},
		{stIn{State: "up", Live: "idle", Last: last("기다림", "-", "선행 a 착지")}, "기다림: 선행 a 착지"},
		{stIn{State: "up", Last: last("주차", "abcd1234", "x")}, "주차"},
	}
	for _, c := range cases {
		if got := stStage(c.in); got != c.want {
			t.Errorf("%+v: %q, want %q", c.in, got, c.want)
		}
	}
}

// 병합기 줄은 제출 시각 순, 착지 표식은 <레인>/<초>만(제출 ID 표식은 뺌)
func TestStatusRemote(t *testing.T) {
	out := "s1\trefs/merge-queue/1795000200-b\n" +
		"s2\trefs/merge-queue/1795000100-a\n" +
		"s3\trefs/merge-queue/bad\n" +
		"s4\trefs/hc-landed/a/1795000900\n" +
		"s5\trefs/hc-landed/b/1795000300\n" +
		"s6\trefs/hc-landed/mini-1795000000-123\n"
	q, s := stRemote(out)
	if strings.Join(q, ",") != "a,b" {
		t.Errorf("줄 %v", q)
	}
	if len(s) != 2 || s[0] != 1795000100 || s[1] != 1795000200 {
		t.Errorf("제출 초 %v", s)
	}
}

// 살아 있음: 주소·이름이 함께 맞을 때만, 모르면 「?」(끝남으로 읽지 않음)
func TestStatusLive(t *testing.T) {
	ts := []lsTerm{{"t1", "working", "a"}, {"mini/t2", "idle", "b"}, {"t3", "idle", "남"}}
	cases := []struct {
		termsOK, connKnown bool
		conn               []string
		addr, name, want   string
	}{
		{true, true, nil, "t1", "a", "working"},
		{true, true, nil, "t3", "c", ""}, // 주소 재사용 — 남의 터미널
		{true, true, nil, "t9", "c", ""}, // 이 기계, 목록에 없음 = 끝남
		{false, true, nil, "t1", "a", "?hc ls 못 읽음"},
		{true, true, []string{"mini"}, "mini/t2", "b", "idle"},
		{true, true, nil, "mini/t2", "b", "?연결 안 됨"},
		{true, false, nil, "mini/t2", "b", "idle"},       // 연결 모름이어도 목록에 있으면
		{true, false, nil, "mini/t8", "x", "?연결 확인 못 함"}, // 연결 모름 + 목록에 없음 = 모름(ls와 같은 글)
		{true, false, nil, "t9", "c", ""},
	}
	for _, c := range cases {
		if got := stLive(ts, c.termsOK, c.conn, c.connKnown, c.addr, c.name); got != c.want {
			t.Errorf("%+v: %q, want %q", c, got, c.want)
		}
	}
}

func TestStatusEstimate(t *testing.T) {
	// 일지 줄(jrec 12칸): 적은 · 큐 · 레인 · 제출 ID · 작업 · 제출 · 묶음 · 시작 · 끝 · 결과 · 후보 · 까닭
	j := func(lane, sub, n, t0, t1, res, cand, why string) string {
		return strings.Join([]string{t1, "q-" + lane, lane, "id", "-", sub, n, t0, t1, res, cand, why}, "\t")
	}
	// 2시간 간격으로 하나씩 들어와 10분 만에 착지(2026-11-30 — 간격으로 재서 「~2h20m」였는데 실제 15분). 앞 레인을 기다린 시간은 뺀다:
	// d는 c가 끝나기 전에 제출 → 맡은 때는 c의 끝. 돌려보냄(e)은 착지가 아니지만 다음(f)이 맡은 때를 정한다
	ls := []string{
		j("a", "2026-11-30T00:00:00Z", "1", "2026-11-30T00:00:30Z", "2026-11-30T00:10:00Z", "착지", "s1", "병합기 착지"),
		j("b", "2026-11-30T02:00:00Z", "1", "2026-11-30T02:00:30Z", "2026-11-30T02:10:00Z", "착지", "s2", "병합기 착지"),
		j("x", "2026-11-30T03:00:00Z", "1", "2026-11-30T03:00:30Z", "2026-11-30T03:00:40Z", "착지", "s0", "이미 abc 에 있음"),
		j("c", "2026-11-30T04:00:00Z", "1", "2026-11-30T04:00:30Z", "2026-11-30T04:10:00Z", "착지", "s3", "병합기 착지"),
		j("d", "2026-11-30T04:05:00Z", "1", "2026-11-30T04:10:30Z", "2026-11-30T04:20:00Z", "착지", "s4", "병합기 착지"),
		j("e", "2026-11-30T05:00:00Z", "1", "2026-11-30T05:00:30Z", "2026-11-30T05:30:00Z", "돌려보냄", "-", "검증 실패"),
		j("f", "2026-11-30T05:10:00Z", "1", "2026-11-30T05:30:30Z", "2026-11-30T05:40:00Z", "착지", "s5", "병합기 착지"),
		j("z", "2026-11-30T05:50:00Z", "1", "-", "-", "추측 기다림", "-", "…"),
		j("g", "2026-11-30T05:45:00Z", "2", "2026-11-30T06:00:00Z", "2026-11-30T06:40:00Z", "착지", "s6", "병합기 착지(묶음 2)"),
		j("h", "2026-11-30T05:46:00Z", "2", "2026-11-30T06:00:00Z", "2026-11-30T06:40:00Z", "착지", "s6", "병합기 착지(묶음 2)"),
	}
	// 착지마다 걸린 시간은 병합기가 자기 일지 줄로 센다(mergerstate.Runs — 병합기 기록의 일지 요약, ht-merger-record-one)
	runs, last := mergerstate.Runs(ls)
	r := func(sec, n int64) mergerstate.Run { return mergerstate.Run{Sec: sec, N: n} }
	want := []mergerstate.Run{r(600, 1), r(600, 1), r(600, 1), r(600, 1), r(600, 1), r(3300, 2)}
	if fmt.Sprint(runs) != fmt.Sprint(want) || last != 1796020800 {
		t.Fatalf("Runs %v %d, want %v", runs, last, want)
	}
	// 2시간 간격·10분 착지 → 2번째는 착지 2번 × 10m(묶음 2를 보면 한 번에 2개라 착지 1번)
	if s, w := stEstimate(2, runs[:5], 0, ""), "~20m (줄 2번째 → 착지 2번 × 최근 착지 걸린 시간 중앙값 10m, 최근 착지 5번·한 번에 최대 1개)"; s != w {
		t.Errorf("%q, want %q", s, w)
	}
	if s, w := stEstimate(3, runs, 0, ""), "~20m (줄 3번째 → 착지 2번 × 최근 착지 걸린 시간 중앙값 10m, 최근 착지 6번·한 번에 최대 2개)"; s != w {
		t.Errorf("묶음 %q, want %q", s, w)
	}
	// 맨 앞이 도는 중이면 지난 시간을 뺀다, 0 아래로는 안 감
	if s, w := stEstimate(1, runs[:5], 240, ""), "~6m (줄 1번째 → 착지 1번 × 최근 착지 걸린 시간 중앙값 10m − 맨 앞 지난 4m, 최근 착지 5번·한 번에 최대 1개)"; s != w {
		t.Errorf("%q, want %q", s, w)
	}
	if s := stEstimate(1, runs[:5], 3600, ""); !strings.HasPrefix(s, "~0m (줄 1번째") {
		t.Errorf("0 아래 %q", s)
	}
	if s, w := stEstimate(1, runs[:2], 0, ""), "모름(병합기 일지의 착지 2번 — 3번부터 셈)"; s != w {
		t.Errorf("표본 둘 %q", s)
	}
	if s, w := stEstimate(1, runs, 0, "병합기 기록 못 읽음 — 종료 1"), "모름(병합기 기록 못 읽음 — 종료 1)"; s != w {
		t.Errorf("일지 모름 %q", s)
	}
	if s := stEstimate(0, runs, 0, ""); s != "" {
		t.Errorf("줄에 없으면 빈 값: %q", s)
	}
	if a, b := stPad("레인", 6), stPad("ab", 6); a != "레인  " || b != "ab    " || stPad("긴이름이다", 4) != "긴이름이다" {
		t.Errorf("stPad %q %q", a, b)
	}
	if stDur(3900) != "1h05m" || stDur(59) != "1m" {
		t.Errorf("stDur %s %s", stDur(3900), stDur(59))
	}
	now := time.Date(2026, 11, 22, 3, 0, 0, 0, time.Local)
	if a := stAge("2026-11-22T01:45", now); a != "1h15m" {
		t.Errorf("stAge %s", a)
	}
	if a := stAge("t", now); a != "-" {
		t.Errorf("stAge 못 읽음 %s", a)
	}
}
