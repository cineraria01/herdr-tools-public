package main

import (
	"os"
	"testing"
	"time"

	"herdr-tools/internal/hcjson"
	"herdr-tools/internal/opsstate"
)

// 검증 부하 관문 기다림(ht-verify-load-gate): hc-lane verify-gate가 레인 터미널에 단 꼬리표 verify_wait를 hc get으로 읽어(hc ls는 원격
// 터미널의 꼬리표를 싣지 않는다) status 단계 글 뒤에 「검증 대기(부하 x/코어 — n분째)」. 묵은·꼴 틀린 꼬리표, 남의 터미널, 끝난 줄은 안 보인다
func TestVerifyWaitStage(t *testing.T) {
	now := time.Unix(1_000_600, 0)
	for _, c := range []struct{ v, want string }{
		{"1000000:1000590:35.20:10", "검증 대기(부하 35.2/10코어 — 10분째)"},
		{"1000000:1000000:35.20:10", ""}, // 잰 때가 10분 전 — 관문이 죽어 남은 꼬리표
		{"x:y", ""},
		{"", ""},
	} {
		if got := vwText(c.v, now); got != c.want {
			t.Errorf("%q: %q, 바람 %q", c.v, got, c.want)
		}
	}
	// 가짜 hc get: t1은 레인 a(꼬리표 있음), 그 밖은 꼬리표 없음
	d := t.TempDir()
	// 잰 때는 HC_FAKE_AT(없으면 지금 — 상황판은 time.Now로 묵음을 본다)
	sc := "#!/bin/sh\n[ \"$1\" = get ] || exit 2\nif [ \"$2\" = t1 ]; then at=${HC_FAKE_AT:-$(date +%s)}\n" +
		`echo '{"address":"t1","created_ms":1,"cwd":"/","name":"a","state":"live","status":"working","labels":{"verify_wait":"'$((at-600))':'$at':35.20:10"}}'` +
		"\nelif [ \"$2\" = t3 ]; then at=${HC_FAKE_AT:-$(date +%s)}\n" +
		`echo '{"address":"t3","created_ms":1,"cwd":"/","name":"c","state":"live","status":"working","labels":{"verify_lock":"'$((at-1200))':'$at'"}}'` +
		"\nelse echo \"{\\\"address\\\":\\\"$2\\\",\\\"created_ms\\\":1,\\\"cwd\\\":\\\"/\\\",\\\"name\\\":\\\"b\\\",\\\"state\\\":\\\"live\\\",\\\"status\\\":\\\"working\\\"}\"; fi\n"
	if err := os.WriteFile(d+"/hc", []byte(sc), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", d+":"+os.Getenv("PATH"))
	t.Setenv("HC_FAKE_AT", "1000590")
	vw := "검증 대기(부하 35.2/10코어 — 10분째)"
	for _, c := range []struct{ addr, name, live, want string }{
		{"t1", "a", "working", vw},
		{"t1", "a", "idle", vw},    // 대기열이 대신 돌린 착지 — 에이전트는 쉬어도 관문은 그 터미널에 단다
		{"t1", "z", "working", ""}, // 주소 재사용 — 남의 터미널
		{"t1", "a", "", ""},        // 끝난 레인은 묻지 않는다
		{"t1", "a", "?연결 안 됨", ""},
		{"t2", "b", "working", ""}, // 꼬리표 없음
		// 검증 잠금(같은 기계의 다른 검증이 쥠)을 기다림 — 검증 본문이 단 꼬리표 verify_lock(감사 atpg2s5 낮음 1, 조사 J-7)
		{"t3", "c", "working", "검증 잠금 대기(20분째)"},
	} {
		if got := stVWait(c.addr, c.name, c.live, now); got != c.want {
			t.Errorf("%+v: %q", c, got)
		}
	}
	// 「같은 단계에 오래」의 정상 기다림 — 부하 관문과 잠금 기다림이 같은 한 곳(laneWaitVerify)
	age := 24 * 3600 // state_stage 기본보다 오래
	if w := laneWaitVerify("t3", "c", "working", &age, now); w == nil || w.Kind != opsstate.WaitVerify || w.On != "검증 잠금 대기(20분째)" {
		t.Fatalf("잠금 기다림이 정상 기다림이 아님: %+v", w)
	}
	// 상황판 「지금 하는 일」: 띄운 때를 읽는 같은 hc get에서 꼬리표도(호출이 늘지 않는다)
	ol := LOCAL
	defer func() { LOCAL = ol }()
	LOCAL = "here"
	t.Setenv("HC_FAKE_AT", "")
	s := opsstate.State{Machines: []opsstate.Machine{{Name: "here", Reach: "ok"}}, Lanes: []opsstate.Lane{{Name: "a", Stage: "작업 중(working)"}}}
	var src opsstate.Source
	stateSys(&s, map[string]loadRec{}, []hcjson.Terminal{{Address: "t1", Name: "a", State: "live", Status: "working"}}, true, &src)
	if w := s.Machines[0].Work; len(w) != 1 || w[0].Stage != "작업 중(working) · "+vw || src.Calls != 1 {
		t.Fatalf("상황판 하는 일: %+v (hc 호출 %d)", w, src.Calls)
	}
	if s := stStage(stIn{State: "up", Live: "working", VWait: vw}); s != "작업 중(working) · "+vw {
		t.Fatalf("작업 중 레인: %q", s)
	}
	if s := stStage(stIn{State: "up", Live: "working", Aud: "감사 통과 받음", VWait: vw}); s != "감사 통과 받음 · "+vw {
		t.Fatalf("감사 통과 뒤 착지 검증: %q", s)
	}
	land, _ := time.ParseInLocation("2006-01-02T15:04", "2026-11-30T10:00", time.Local)
	if s := stStage(stIn{State: "up", Live: "working", End: rowEndV{endLanded, land.Unix(), "abcd1234"}, VWait: vw}); s != "착지 abcd1234 11-30 10:00" {
		t.Fatalf("끝난 줄에는 안 붙인다: %q", s)
	}
}
