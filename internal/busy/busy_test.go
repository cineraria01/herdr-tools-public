package busy

import (
	"strings"
	"testing"

	"herdr-tools/internal/verified"
)

// 가짜 ps 한 장 — 레인 검증 하나(껍데기와 자식) · 추측 일꾼 하나 · 착지 실행 하나 · 검증 아닌 것
var fakePS = strings.Join([]string{
	"   10     1 /u/.local/bin/hc-merger --spec-verify abc123 main",
	"   11    10 /u/.cache/app-verify",
	"   30     1 /bin/zsh -c eval 'bash " + verified.Script + " > /tmp/o'",
	"   31    30 bash " + verified.Script,
	"   41     1 /u/.local/bin/hc-merger --land-run main c0ffee",
	"   60     1 /u/.local/bin/hc-lane report 완료 HEAD",
}, "\n")

// 같은 입력 → 같은 출력: ps 표로 잰 값을 한 줄로 쓰고(병합기 --spec-idle) 다시 읽으면(병합기·대기열 둘 다 ParseProbe) 같은 값
func TestProbeRoundTrip(t *testing.T) {
	p := FromPS(fakePS, 999, 20.7, 10)
	if p.Ver != 3 || p.Gates != 2 || !p.GatesKnown {
		t.Fatalf("검증 3(레인 1·병합 2): %+v", p)
	}
	line := p.String()
	if line != "load=20.70 cpus=10 verifies=3 gates=2" {
		t.Fatalf("줄 꼴은 옛 판과 같아야 한다: %q", line)
	}
	q, ok := ParseProbe(line)
	if !ok || q != p {
		t.Fatalf("다시 읽기: %+v %v, want %+v", q, ok, p)
	}
	for _, bad := range []string{"", "load=1 cpus=0 verifies=0", "load=1 cpus=8 verifies=1 gates=2", "load=1 cpus=8 verifies=0 lands=0",
		"load=1 cpus=8", "load=x cpus=8 verifies=0", "load=1 cpus=8 verifies=0 gates=0 x=1"} {
		if _, ok := ParseProbe(bad); ok {
			t.Errorf("모름이어야 함: %q", bad)
		}
	}
	if q, ok := ParseProbe("load=1.00 cpus=8 verifies=1"); !ok || q.GatesKnown {
		t.Errorf("옛 판 3칸 꼴 — 검증 수는 앎, 병합 갈래는 모름: %+v %v", q, ok)
	}
}

func TestMeasureHere(t *testing.T) {
	if p, ok := Measure(); !ok || p.Cpus <= 0 || !p.GatesKnown {
		t.Fatalf("이 기계 재기: %+v %v", p, ok)
	}
}

func sheet() Sheet {
	return Sheet{Lanes: 1, L1: 2, Cores: 10, LoadOK: true, LoadAt: 1000, VerOK: true, CPU: 20, SysAt: 1000, HostCPU: -1, HostDiskF: -1}
}

func TestBusyLevels(t *testing.T) {
	th := Th{Load: 3, Stale: 600, Now: 1000}
	cases := []struct {
		name string
		mod  func(*Sheet)
		th   Th
		want Level
		why  string
	}{
		{"한가함", func(*Sheet) {}, th, Idle, ""},
		// 오늘 02:13 mini-m4 — 코어당 2.07 · 레인 검증 1 + 병합 검증 1: 문턱(3.0) 안이어도 한가함이 아니다
		{"검증 중", func(s *Sheet) { s.L1, s.VerLane, s.VerMerge = 20.7, 1, 1 }, th, Verifying, "검증 2(레인 1 · 병합 1)"},
		{"병합 검증만", func(s *Sheet) { s.VerMerge = 1 }, th, Verifying, "검증 1(병합)"},
		{"부하 넘음 — 검증보다 무겁다", func(s *Sheet) { s.L1, s.VerLane = 42.7, 2 }, th, Hot, "코어당 4.27"},
		{"부하 못 잼 — 한가함 아님", func(s *Sheet) { s.LoadOK = false }, th, Unknown, "부하 모름"},
		{"부하 묵음", func(s *Sheet) { s.LoadAt = 1 }, th, Unknown, "부하 모름"},
		{"검증 수 모름(옛 판)", func(s *Sheet) { s.VerOK = false }, th, Unknown, "검증 수 모름"},
		{"문턱 0 = 끔", func(s *Sheet) { s.L1 = 42.7 }, Th{Stale: 600, Now: 1000}, Idle, ""},
	}
	for _, c := range cases {
		s := sheet()
		c.mod(&s)
		lv, why := Busy(s, c.th)
		if lv != c.want || why != c.why {
			t.Errorf("%s: %v %q, want %v %q", c.name, lv, why, c.want, c.why)
		}
	}
}

// 부하 여유를 켠 기계(WSL)의 CPU 판정: 넘침이 Hold 이어져야 바쁨, 바탕 PC CPU도 같은 문턱. 바탕을 모르면 그 기계 값만
func TestBusyHeld(t *testing.T) {
	th := Th{CPU: 90, Hold: 180, Stale: 600, Now: 1000}
	s := sheet()
	s.Host, s.HostCPU = true, 95
	if lv, _ := Busy(s, th); lv != Idle {
		t.Fatalf("넘침이 막 시작(HotSince 0) → 아직 바쁨 아님: %v", lv)
	}
	s.HotSince = 900
	if lv, _ := Busy(s, th); lv != Idle {
		t.Fatalf("100초째 → hold 180초 전: %v", lv)
	}
	s.HotSince = 800
	if lv, why := Busy(s, th); lv != Hot || why != "바탕 PC CPU 95%" {
		t.Fatalf("200초째 바탕 PC CPU 95%% → 바쁨: %v %q", lv, why)
	}
	s.HostCPU = -1 // 바탕 모름 → 이 기계 CPU 20%만
	if lv, _ := Busy(s, th); lv != Idle {
		t.Fatalf("바탕 모름 → 이 기계 값만: %v", lv)
	}
	s.CPU = 93
	if lv, why := Busy(s, th); lv != Hot || why != "CPU 93%" {
		t.Fatalf("이 기계 CPU 93%%: %v %q", lv, why)
	}
	s.SysAt = 100
	if lv, why := Busy(s, th); lv != Unknown || !strings.HasPrefix(why, "CPU 모름(잰 값 15분 전)") {
		t.Fatalf("CPU 잰 값 묵음 → 모름: %v %q", lv, why)
	}
	if w := Over(10, 10, 1.4, Th{CPU: 90, PerHeld: 1}); w != "코어당 1.40" {
		t.Fatalf("seat_flex_load 꼴 넘침: %q", w)
	}
}
