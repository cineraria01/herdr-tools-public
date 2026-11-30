//go:build !windows

package main

import (
	"os"
	"strings"
	"testing"
	"time"
)

// ht-seat-flex(2026-12-01): 부하 여유 — 켠 기계는 바닥(레인상한)이 차도 한가함이 이어지면 천장까지 하나씩 더 받고, 넘침이 이어지면 바닥 아래여도
// 새 보통 레인을 안 받는다. 차림: seatwork 틀(기계 here) + 가짜 시계(flexNow) + 이번 바퀴 잰 값(SYSONLY·LOADS) → 바퀴 끝 loadEnd가 load.tsv·seatflex.tsv에

type sfT struct {
	*swT
	clk int64
}

// sfSetup: 기계 here(상한 cap·레인상한 lcap)·손잡이 「이름=값」 목록. more는 더 붙일 설정 줄
func sfSetup(t *testing.T, cap, lcap string, knobs []string, more ...string) *sfT {
	reround := knobFix(t)
	x := swSetup(t, cap, lcap)
	confLines = append(confLines, more...)
	for _, kv := range knobs {
		k, v, _ := strings.Cut(kv, "=")
		if err := knobSet([]string{k, v, "--why", "시험"}, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	reround()
	s := &sfT{swT: x, clk: time.Date(2026, 12, 1, 1, 0, 0, 0, time.Local).Unix()}
	of, ol, oy := flexNow, LOADS, SYSONLY
	flexNow = func() int64 { return s.clk }
	t.Cleanup(func() { flexNow, LOADS, SYSONLY, FLEXOFFER, MWHY, PADDED = of, ol, oy, nil, nil, "" })
	LOADS, SYSONLY, FLEXOFFER, MWHY = map[string]mLoad{}, map[string]sysM{}, nil, map[string]string{}
	return s
}

// at: 가짜 시계를 첫 시각에서 min분 뒤로
func (s *sfT) at(min int) { s.clk = time.Date(2026, 12, 1, 1, min, 0, 0, time.Local).Unix() }

// measure: 이번 바퀴 sysTick이 잰 수치(CPU %·메모리 남음 GB, 전체 24GB)와 부하 조각의 코어당 부하(코어 10)
func (s *sfT) measure(m string, cpu, per float64, freeGB int64) {
	SYSONLY[m] = sysM{Got: true, Up: 100, CPU: cpu, MemT: 24 * gib, MemF: freeGB * gib, DiskT: 100, DiskF: 50}
	LOADS[m] = mLoad{L1: per * 10, Cores: 10, OK: true}
}

// load: 이번 바퀴엔 수치를 안 잼(2분 간격) — 부하 조각만
func (s *sfT) load(m string, per float64) {
	LOADS[m] = mLoad{L1: per * 10, Cores: 10, OK: true}
}

// turn: 한 바퀴(자리 셈·놓기·바퀴 끝) — 놓인 줄은 다음 바퀴에 일하는 레인으로. 돌려줌: 놓인 줄과 바퀴 로그
func (s *sfT) turn() ([]string, string) {
	s.t.Helper()
	var got []string
	MWHY = map[string]string{}
	out := dupCapture(s.t, func() {
		got = s.round()
		dry = false // 바퀴 끝은 실제처럼 load.tsv·seatflex.tsv를 쓴다(놓기만 dry — 실제로 안 띄움)
		loadEnd(time.Unix(s.clk, 0))
		dry = true
	})
	for _, n := range got {
		var q []string
		for _, r := range s.q {
			if !strings.HasPrefix(r, n+"\t") {
				q = append(q, r)
			}
		}
		s.q = q
		if !strings.HasPrefix(n, "audit-") {
			s.lane(n, "working")
		}
	}
	LOADS, SYSONLY = map[string]mLoad{}, map[string]sysM{}
	return got, out
}

func sfLanes(s *sfT, n int) {
	for i := 0; i < n; i++ {
		s.lane("l"+itoa(int64(i)), "working")
	}
}

var sfW int

func sfWaits(s *sfT, n int) {
	for i := 0; i < n; i++ {
		sfW++
		s.waitLane("w"+itoa(int64(sfW)), "normal")
	}
}

// ① 손잡이 0이면 지금과 같다 — 레인상한 참, 한가해도 안 받음
func TestSeatFlexOffSame(t *testing.T) {
	s := sfSetup(t, "5", "4", nil)
	sfLanes(s, 4)
	sfWaits(s, 3)
	for i := 0; i <= 12; i += 2 {
		s.at(i)
		s.measure("here", 5, 0.1, 20)
		if got, _ := s.turn(); len(got) != 0 {
			t.Fatalf("%d분: 끈 기계가 더 받음 %v", i, got)
		}
	}
	countSeats()
	if n, why := room(); n != 0 || why != "레인상한 참" {
		t.Fatalf("끈 기계 자리: %d %q", n, why)
	}
	if adj := machAdj("here"); adj != "" {
		t.Fatalf("끈 기계 조정 칸: %q", adj)
	}
}

// ② 한가함 3분 → 하나, 식힘 5분 안 → 안 받음, 5분 뒤 → 또 하나 … 천장(4 × 200% = 8)에서 멈춤. 2분만 이어짐은 안 받음
func TestSeatFlexAdmitCoolCeil(t *testing.T) {
	s := sfSetup(t, "5", "4", []string{"seat_flex@here=1"})
	sfLanes(s, 4)
	sfWaits(s, 8)
	var log string
	step := func(min int, sample bool, want int) {
		t.Helper()
		s.at(min)
		if sample {
			s.measure("here", 5, 0.1, 20)
		} else {
			s.load("here", 0.1)
		}
		got, out := s.turn()
		log += out
		if len(got) != want {
			t.Fatalf("%d분: 놓인 줄 %v, 바람 %d개\n%s", min, got, want, out)
		}
	}
	step(0, true, 0) // 첫 한가함
	step(2, true, 0) // 2분만 이어짐
	step(3, false, 1)
	if !strings.Contains(log, "부하 여유 +1 here: CPU 5%·코어당 0.10·메모리 남음 20GB — 레인 5/8") {
		t.Fatalf("바퀴 로그에 더 받기 줄 없음:\n%s", log)
	}
	countSeats()
	if adj := machAdj("here"); !strings.Contains(adj, "자리 6(바닥 5 + 부하 여유 1 · CPU 5%)") {
		t.Fatalf("조정 칸: %q", adj)
	}
	step(4, true, 0) // 식힘 5분 안
	step(7, false, 0)
	step(8, true, 1) // 3분에 띄우고 5분 뒤
	step(10, true, 0)
	step(13, false, 1)
	step(18, true, 1) // 레인 8 = 천장
	step(23, true, 0)
	step(40, true, 0)
	countSeats()
	if n := lanesOn("here"); n != 8 {
		t.Fatalf("천장 8에서 멈춰야: 레인 %d", n)
	}
}

// ③ CPU 60%(한가함 아님)·코어당 0.6·메모리 남음 문턱 아래·잰 값 없음·묵음(10분 넘음) → 바닥을 안 넘는다
func TestSeatFlexNotIdle(t *testing.T) {
	for _, c := range []struct {
		name   string
		sample func(s *sfT)
	}{
		{"CPU 60%", func(s *sfT) { s.measure("here", 60, 0.1, 20) }},
		{"코어당 0.6", func(s *sfT) { s.measure("here", 5, 0.6, 20) }},
		{"메모리 남음 7GB(문턱 4+4)", func(s *sfT) { s.measure("here", 5, 0.1, 7) }},
		{"잰 값 없음", func(s *sfT) { s.load("here", 0.1) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := sfSetup(t, "5", "4", []string{"seat_flex@here=1"})
			sfLanes(s, 4)
			sfWaits(s, 2)
			for i := 0; i <= 10; i += 2 {
				s.at(i)
				c.sample(s)
				if got, out := s.turn(); len(got) != 0 {
					t.Fatalf("%d분: 더 받음 %v\n%s", i, got, out)
				}
			}
		})
	}
	// 묵음: 한가한 값이 셋 이어진 뒤 수치가 끊김(부하만) — 마지막 잰 때에서 10분 넘으면 안 받음
	s := sfSetup(t, "5", "4", []string{"seat_flex@here=1"})
	sfLanes(s, 4)
	for i := 0; i <= 4; i += 2 {
		s.at(i)
		s.measure("here", 5, 0.1, 20)
		s.turn()
	}
	sfWaits(s, 1)
	s.at(15)
	s.load("here", 0.1)
	if got, _ := s.turn(); len(got) != 0 {
		t.Fatalf("11분 묵은 수치로 더 받음 %v", got)
	}
}

// ④ CPU 93%가 3분 → 바닥 아래여도 새 레인 0(까닭 글), 80%로 내려가면 다시 받음. 그동안 떠 있는 레인에 아무것도 안 감
// (기계 b는 자리 참 — 남은 후보가 모두 바쁨 → 모두 바쁨 관문, 막 넣은 줄이라 기다림)
func TestSeatFlexHotGate(t *testing.T) {
	s := sfSetup(t, "5", "4", []string{"seat_flex@here=1"}, "machine b 1 1", "repo p b /r/b")
	CONN = []string{"b"}
	sfLanes(s, 1) // 바닥 4 아래
	s.q = append(s.q, swRow("bl", s.d+"/brief.md", "-", "up", "b", "b/bl", "normal", "auto", "q-bl"))
	TERMS = append(TERMS, Term{"b", "b/bl", "claude-code", "bl", "working", "/r/b.wt/bl"})
	for _, i := range []int{0, 2} {
		s.at(i)
		s.measure("here", 93, 0.4, 20)
		s.turn()
	}
	sfWaits(s, 2)
	s.at(3)
	s.load("here", 0.4)
	PADDED = time.Now().Format("2006-01-02T15:04") // 막 넣은 줄
	before := strings.Join(s.q, "\n")
	got, out := s.turn()
	if len(got) != 0 || MWHY["here"] != "부하 높음 CPU 93%" || !strings.Contains(out, "부하 높음 here: CPU 93%·코어당 0.40 · 3분째 — 새 레인 안 받음") {
		t.Fatalf("3분 넘침: 놓임 %v 까닭 %q\n%s", got, MWHY["here"], out)
	}
	if after := strings.Join(s.q, "\n"); after != before {
		t.Fatalf("떠 있는 줄이 바뀌었다:\n%s\n→\n%s", before, after)
	}
	s.at(4)
	s.measure("here", 80, 0.4, 20)
	if got, _ := s.turn(); len(got) != 2 {
		t.Fatalf("80%%로 내려감 → 다시 받아야: %v", got)
	}
}

// ⑤ 켠 기계 넘침 + 다른 후보(b) 한가 → b에. 모든 후보 넘침 → 모두 바쁨(막 넣은 줄은 기다림, load_starve 넘게 기다린 줄은 가장 덜 바쁜 곳에)
func TestSeatFlexHotOtherCand(t *testing.T) {
	s := sfSetup(t, "5", "4", []string{"seat_flex@here=1", "seat_flex@b=1"}, "machine b 5 4", "repo p b /r/b")
	CONN = []string{"b"}
	for _, i := range []int{0, 2} {
		s.at(i)
		s.measure("here", 95, 0.3, 20)
		s.measure("b", 10, 0.1, 20)
		s.turn()
	}
	sfWaits(s, 1)
	s.at(3)
	s.load("here", 0.3)
	s.load("b", 0.1)
	PADDED = time.Now().Format("2006-01-02T15:04")
	got, _ := s.turn()
	if len(got) != 1 || strings.Join(NOW, ",") != "b" || MWHY["here"] != "부하 높음 CPU 95%" {
		t.Fatalf("here 넘침·b 한가 → b: 놓임 %v NOW %v 까닭 %q", got, NOW, MWHY["here"])
	}
	for _, i := range []int{10, 12} { // 둘 다 넘침
		s.at(i)
		s.measure("here", 95, 0.3, 20)
		s.measure("b", 97, 0.5, 20)
		s.turn()
	}
	sfWaits(s, 1)
	s.at(13)
	s.load("here", 0.3)
	s.load("b", 0.5)
	PADDED = time.Now().Format("2006-01-02T15:04")
	if got, _ := s.turn(); len(got) != 0 || MWHY["b"] != "부하 높음 CPU 97%" || MWHY["here"] != "부하 높음 CPU 95%" {
		t.Fatalf("모두 넘침·막 넣은 줄 → 기다림: %v 까닭 %q", got, MWHY)
	}
	s.load("here", 0.3)
	s.load("b", 0.5)
	PADDED = time.Now().Add(-40 * time.Minute).Format("2006-01-02T15:04") // load_starve 30분 넘게 기다린 줄(넣은 때는 진짜 시계로 잰다 — steer)
	if got, _ := s.turn(); len(got) != 1 || strings.Join(NOW, ",") != "here" {
		t.Fatalf("굶음 막기 → 가장 덜 바쁜 here: %v NOW %v", got, NOW)
	}
}

// ⑥ 더 받은 레인의 자동 감사가 자리 때문에 굶지 않음 — 바닥 4(상한 5)에 레인 6(더 받은 2), 일하는 5 + 감사 기다리는 done 1
func TestSeatFlexAuditRoom(t *testing.T) {
	s := sfSetup(t, "5", "4", []string{"seat_flex@here=1"})
	sfLanes(s, 5)
	s.lane("ld", "done")
	s.auditWait("a-ld", "ld")
	s.at(0)
	s.measure("here", 70, 0.6, 20) // 한가하지 않음 — 감사 여유는 한가함과 상관없다
	if got, _ := s.turn(); strings.Join(got, ",") != "audit-a-ld" {
		t.Fatalf("더 받은 레인의 감사가 떠야: %v", got)
	}
}

// ⑧ 여러 바퀴(마지막 확인): 한가한 here(CPU 5%, 바닥 4 찬 채)·바쁜 b(CPU 93%, 바닥 4에 레인 1), 대기 레인 10, 가짜 시계 1분마다 한 바퀴·수치는 2분마다.
// here는 5분마다 하나씩 천장 8까지, b는 0개. go test -run TestSeatFlexSimRounds -v 로 바퀴 로그를 본다
func TestSeatFlexSimRounds(t *testing.T) {
	s := sfSetup(t, "5", "4", []string{"seat_flex@here=1", "seat_flex@b=1"}, "machine b 5 4", "repo p b /r/b")
	CONN = []string{"b"}
	sfLanes(s, 4)
	s.q = append(s.q, swRow("bl", s.d+"/brief.md", "-", "up", "b", "b/bl", "normal", "auto", "q-bl"))
	TERMS = append(TERMS, Term{"b", "b/bl", "claude-code", "bl", "working", "/r/b.wt/bl"})
	put := map[string]int{}
	for min := 0; min <= 40; min++ {
		if min == 3 {
			sfWaits(s, 10)
		}
		s.at(min)
		if min%2 == 0 {
			s.measure("here", 5, 0.1, 20)
			s.measure("b", 93, 0.9, 6)
		} else {
			s.load("here", 0.1)
			s.load("b", 0.9)
		}
		PADDED = time.Now().Format("2006-01-02T15:04") // 막 넣은 줄 — 굶음 막기는 안 탄다
		got, out := s.turn()
		var keep []string
		for _, l := range strings.Split(out, "\n") {
			if strings.HasPrefix(l, "부하 여유") || strings.HasPrefix(l, "부하 높음") || strings.Contains(l, "띄울 ") {
				keep = append(keep, l)
			}
		}
		for range got {
			put[NOW[0]]++
		}
		countSeats()
		t.Logf("%02d분 놓임 %v · 레인 here %d · b %d · 까닭 here %q b %q\n\t%s", min, got, lanesOn("here"), lanesOn("b"), MWHY["here"], MWHY["b"], strings.Join(keep, "\n\t"))
	}
	if put["here"] != 4 || put["b"] != 0 || lanesOn("here") != 8 {
		t.Fatalf("here 4개(천장 8)·b 0개여야: %v · here 레인 %d", put, lanesOn("here"))
	}
}

// ⑦ 등급: 켠 앞 등급 기계(here, 등급 1)가 한가·자리 참 → 뒤 등급(b, 5)으로 넘기기 전에 더 받음
func TestSeatFlexTierFirst(t *testing.T) {
	s := sfSetup(t, "5", "4", []string{"seat_flex@here=1", "tier@here=1"}, "machine b 5 4", "repo p b /r/b")
	CONN = []string{"b"}
	sfLanes(s, 4)
	for _, i := range []int{0, 2} {
		s.at(i)
		s.measure("here", 5, 0.1, 20)
		s.measure("b", 5, 0.1, 20)
		s.turn()
	}
	sfWaits(s, 1)
	s.at(3)
	s.load("here", 0.1)
	s.load("b", 0.1)
	if got, _ := s.turn(); len(got) != 1 || strings.Join(NOW, ",") != "here" {
		t.Fatalf("한가한 앞 등급 here가 더 받아야: %v NOW %v", got, NOW)
	}
}

// ⑨ 쓰기·읽기 왕복(ht-seatflex-write-names): 켠 기계 둘의 상태를 칸마다 다른 값으로 적어 두고, 잰 값 없는 바퀴 끝(flexEnd — 상태 그대로)이
// 다시 쓴 파일이 옛 꼴과 바이트로 같고(탭·10진·줄 끝 \n — 옛 판과 서로 읽힘) flexLoad가 같은 값으로 읽는다. 칸 이름 순서가 쓰기와 읽기에서
// 어긋나면 바이트가 달라진다
func TestSeatFlexWriteReadRoundTrip(t *testing.T) {
	sfSetup(t, "5", "4", []string{"seat_flex@here=1", "seat_flex@b=1"}, "machine b 5 4", "repo p b /r/b")
	want := "here\t101\t202\t303\t404\nb\t5\t6\t7\t8\n"
	if err := os.WriteFile(DATA+"/seatflex.tsv", []byte(want), 0o644); err != nil {
		t.Fatal(err)
	}
	dry = false
	dupCapture(t, func() { flexEnd(time.Unix(1000, 0)) })
	dry = true
	got, err := os.ReadFile(DATA + "/seatflex.tsv")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("flexEnd가 쓴 꼴이 옛 꼴과 다름:\n got %q\nwant %q", got, want)
	}
	st := flexLoad()
	if st["here"] != (flexSt{idle: 101, hot: 202, at: 303, last: 404}) || st["b"] != (flexSt{idle: 5, hot: 6, at: 7, last: 8}) || len(st) != 2 {
		t.Fatalf("flexLoad 왕복: %+v", st)
	}
}
