package main

// ht-advise-flap(2026-11-29): 손댈 것 항목이 사라졌다 금방 다시 생기면 같은 알림이 또 갔다(같은 열쇠가 70분 사이 세 번).
// 알린 열쇠가 사라지면 사라진 때를 적어 두고 advise_flap분 안에 다시 생기면 새 항목이 아니다(flap damping). advFx 위에 가짜 hc ls로
// lane-a 터미널을 error ↔ 없음으로 오르내린다(없으면 lane-a 항목 없음). 고치기 전 코드: ①④⑤⑦과 운영 장면 일부가 실패

import (
	"os"
	"strings"
	"testing"
	"time"
)

var flWatch = []string{"t2", "", "idle"} // 지휘 m/t1의 감시 — 이름은 watchName이라 시험 안에서 채운다

// flUp <있음>: lane-a 멈춤(error) 있음/없음
func flUp(t *testing.T, up bool) {
	t.Helper()
	w := append([]string(nil), flWatch...)
	w[1] = watchName("m/t1")
	if up {
		w = append([]string{"w/t5", "lane-a", "error"}, w...)
	}
	akLs(t, false, w...)
}

func flErr(t *testing.T) int { return grepN(reports(t), "멈춘 레인(터미널 error): lane-a") }

// flRun: 분 차례대로 있음/없음을 바꿔 바퀴를 돈다
func flRun(t *testing.T, now time.Time, steps []int, ups []bool) {
	t.Helper()
	for i, m := range steps {
		flUp(t, ups[i])
		adviseTick(now.Add(time.Duration(m) * time.Minute))
	}
}

// flStart: 첫 바퀴는 free-wait 둘만(lane-a 없음) — 그다음 바퀴부터 lane-a 사건이 홀로 나가 글로 셀 수 있다
func flStart(t *testing.T, now time.Time) {
	t.Helper()
	flUp(t, false)
	adviseTick(now)
	if r := reports(t); len(r) != 1 {
		t.Fatalf("첫 사건: %q", r)
	}
}

// ① 일어난 일: 있음 → 한 바퀴 없음 → 다시 있음을 세 번(시간 안) → 사건 한 번
func TestAdviseFlapOnce(t *testing.T) {
	advFx(t)
	now := time.Now()
	flStart(t, now)
	flRun(t, now, []int{6, 12, 18, 24, 30, 36, 42}, []bool{true, false, true, false, true, false, true})
	if n := flErr(t); n != 1 {
		t.Fatalf("다시 생길 때마다 사건: %d번 — %q", n, reports(t))
	}
	if r := reports(t); len(r) != 2 {
		t.Fatalf("사건 수: %q", r)
	}
	for _, l := range reports(t) {
		t.Logf("사건: %s", l)
	}
	t.Logf("advise.tsv 열쇠: %q", akKeys(t))
}

// ② 정한 시간(기본 60분)보다 오래 사라졌다 생기면 지금처럼 다시 한 번
func TestAdviseFlapExpired(t *testing.T) {
	advFx(t)
	now := time.Now()
	flStart(t, now)
	flRun(t, now, []int{6, 12, 73}, []bool{true, false, true})
	if n := flErr(t); n != 2 {
		t.Fatalf("시간 지난 뒤 다시: %d번 — %q", n, reports(t))
	}
}

// ③ 사라진 열쇠가 기억되는 동안에도 처음 생긴 다른 열쇠는 같은 바퀴에 바로
func TestAdviseFlapOtherKeyNow(t *testing.T) {
	advFx(t)
	now := time.Now()
	flStart(t, now)
	akWrite(t, "advise.tsv", itoa(now.Unix())+"\nfree-wait:lane-b\nfree-wait:lane-c\nlane-error:lane-z\t"+itoa(now.Unix())+"\n")
	flRun(t, now, []int{6}, []bool{true})
	if n := flErr(t); n != 1 {
		t.Fatalf("새 열쇠가 늦음: %q", reports(t))
	}
	if k := akKeys(t); !has(k, "lane-error:lane-a") || !has(k, "lane-error:lane-z\t"+itoa(now.Unix())) {
		t.Fatalf("열쇠: %q", k)
	}
}

// ④ 보내기를 실패한 열쇠는 「알린 것」이 아니다 — 사라졌다 다시 생기면 다시 보낸다(사라진 때도 안 적음)
func TestAdviseFlapSendFail(t *testing.T) {
	advFx(t)
	now := time.Now()
	flStart(t, now)
	ok, _ := os.ReadFile(DATA + "/hc-lane")
	akWrite(t, "hc-lane", "#!/bin/sh\nexit 1\n")
	flRun(t, now, []int{6}, []bool{true})
	akWrite(t, "hc-lane", string(ok))
	flRun(t, now, []int{12}, []bool{false})
	if k := akKeys(t); strings.Contains(strings.Join(k, "\n"), "lane-error:lane-a") {
		t.Fatalf("보내지 못한 열쇠가 적힘: %q", k)
	}
	flRun(t, now, []int{18}, []bool{true})
	if n := flErr(t); n != 1 {
		t.Fatalf("실패 뒤 다시 보냄: %q", reports(t))
	}
}

// ⑤ 재료(hc ls)를 못 읽은 바퀴가 사이에 끼어도 같다 — 알린 것은 알린 것, 사라진 때는 그대로
func TestAdviseFlapHeld(t *testing.T) {
	advFx(t)
	now := time.Now()
	flStart(t, now)
	flRun(t, now, []int{6, 12}, []bool{true, false})
	k12 := akKeys(t)
	akLs(t, true)
	adviseTick(now.Add(18 * time.Minute))
	if k := akKeys(t); strings.Join(k, "\n") != strings.Join(k12, "\n") {
		t.Fatalf("모름 바퀴에 열쇠가 바뀜: %q → %q", k12, k)
	}
	flRun(t, now, []int{24}, []bool{true})
	if n := flErr(t); n != 1 {
		t.Fatalf("모름 바퀴 뒤 다시 생김에 사건: %q", reports(t))
	}
}

// ⑥ advise_flap 0이면 지금 동작 그대로 — 사라지면 바로 잊고 다시 생기면 새 항목
func TestAdviseFlapOff(t *testing.T) {
	advFx(t)
	confLines = append(confLines, "advise_flap 0")
	now := time.Now()
	flStart(t, now)
	flRun(t, now, []int{6, 12, 18}, []bool{true, false, true})
	if n := flErr(t); n != 2 {
		t.Fatalf("끔인데: %d번", n)
	}
	// 끔일 때 옛 기억 줄(사라진 때가 있는 줄)은 알린 것으로 안 본다
	akWrite(t, "advise.tsv", itoa(now.Unix())+"\nfree-wait:lane-b\nfree-wait:lane-c\nlane-error:lane-a\t"+itoa(now.Add(17*time.Minute).Unix())+"\n")
	flRun(t, now, []int{24}, []bool{true})
	if n := flErr(t); n != 3 {
		t.Fatalf("끔인데 기억 줄로 막힘: %d번", n)
	}
}

// ⑦ 운영 에이전트: 끝까지 본 항목이 사라졌다 금방 다시 생기면 다시 안 뜬다(기록을 같은 시간 동안 남긴다)
func TestAdviseFlapOpsAgent(t *testing.T) {
	oaFx(t, "ops_agent 조치")
	now := time.Now()
	flUp(t, true)
	opsAgentTick(now)
	r := oaRunNow(t)
	if err := os.WriteFile(r.Dir+"/result", []byte("봤다\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	opsAgentTick(now.Add(time.Minute))
	for i, up := range []bool{false, true, false, true} {
		flUp(t, up)
		opsAgentTick(now.Add(time.Duration(2+i) * time.Minute))
	}
	if l := oaLaunched(t); len(l) != 1 {
		t.Fatalf("다시 생긴 항목으로 다시 띄움: %q", l)
	}
	// 대조: 정한 시간 넘게 사라졌다 생기면 새 항목 — 다시 뜬다
	flUp(t, false)
	opsAgentTick(now.Add(10 * time.Minute))
	flUp(t, true)
	opsAgentTick(now.Add(75 * time.Minute))
	if l := oaLaunched(t); len(l) != 2 {
		t.Fatalf("시간 지난 뒤 안 뜸: %q", l)
	}
}

// 운영 장면 — 이미 쌓인 상태에 처음: 옛 꼴(첫 줄 초 + 열쇠 줄) 파일의 열쇠는 그대로 「알린 것」, 사라지면 기억으로 넘어간다
func TestAdviseFlapOldFile(t *testing.T) {
	advFx(t)
	now := time.Now()
	flUp(t, true)
	akWrite(t, "advise.tsv", itoa(now.Unix()-3600)+"\nfree-wait:lane-b\nfree-wait:lane-c\nlane-error:lane-a\n")
	adviseTick(now)
	if r := reports(t); len(r) != 0 {
		t.Fatalf("옛 꼴 첫 바퀴 사건: %q", r)
	}
	flRun(t, now, []int{6, 12}, []bool{false, true})
	if r := reports(t); len(r) != 0 {
		t.Fatalf("옛 꼴 열쇠가 다시 생김에 사건: %q", r)
	}
	if !adviseKnown()["lane-error:lane-a"] {
		t.Fatal("다시 생긴 열쇠가 알린 것이 아님")
	}
}

// 운영 장면 — 두 번째 실행: 같은 상황으로 바퀴를 두 번 → 사건 0, 열쇠 줄 같음(사라진 때를 새로 덮지 않음)
func TestAdviseFlapSecondRun(t *testing.T) {
	advFx(t)
	now := time.Now()
	flStart(t, now)
	flRun(t, now, []int{6, 12}, []bool{true, false})
	n, k := len(reports(t)), akKeys(t)
	flRun(t, now, []int{18}, []bool{false})
	if len(reports(t)) != n || strings.Join(akKeys(t), "\n") != strings.Join(k, "\n") {
		t.Fatalf("두 번째 바퀴: 사건 %d→%d, 열쇠 %q → %q", n, len(reports(t)), k, akKeys(t))
	}
	if adviseKnown()["lane-error:lane-a"] {
		t.Fatal("사라진 열쇠를 알린 것으로 봄(상태 한 장의 Known은 지금 떠 있는 것만)")
	}
}

// 운영 장면 — 바퀴 순서 반대: 사라진 때가 미래(시계가 뒤로 감)면 그 기억은 믿지 않는다 — 다시 생기면 한 번(영영 조용히 하지 않음)
func TestAdviseFlapClockBack(t *testing.T) {
	advFx(t)
	now := time.Now()
	flStart(t, now)
	akWrite(t, "advise.tsv", itoa(now.Add(time.Hour).Unix())+"\nfree-wait:lane-b\nfree-wait:lane-c\nlane-error:lane-a\t"+itoa(now.Add(time.Hour).Unix())+"\n")
	flRun(t, now, []int{6}, []bool{true})
	if n := flErr(t); n != 1 {
		t.Fatalf("미래 기억으로 막힘: %q", reports(t))
	}
}

// 바깥 가정 — 반쯤 쓰인 파일·칸이 모자란 줄: 그 줄만 버리고 나머지는 그대로
func TestAdviseFlapBrokenLines(t *testing.T) {
	advFx(t)
	now := time.Now()
	flUp(t, true)
	akWrite(t, "advise.tsv", itoa(now.Unix()-3600)+"\nfree-wait:lane-b\nlane-error:lane-a\tx\n\t123\n\nfree-wait:lane-c\nlane-blocked:lane-a\t1\t2\nlane-err")
	adviseTick(now)
	if n, r := flErr(t), reports(t); n != 1 || len(r) != 1 {
		t.Fatalf("깨진 줄의 열쇠만 새 항목이어야: %q", r)
	}
	// 옛 판이 적은 선행 열쇠 free-wait:lane-b(ht-advise-drop-after가 걷은 항목)는 사건 없이 사라진 것으로 적힌다
	k := strings.Join(akKeys(t), "\n")
	if k != "free-wait:lane-c\nfree-wait:lane-b\t"+itoa(now.Unix())+"\nlane-err\t"+itoa(now.Unix())+"\nlane-error:lane-a" {
		t.Fatalf("남은 줄: %q", k)
	}
}
