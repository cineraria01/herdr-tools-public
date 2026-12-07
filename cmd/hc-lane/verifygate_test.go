package main

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"herdr-tools/internal/verified"
)

// 검증 부하 관문(ht-verify-load-gate): 가짜 부하·가짜 시계로 높음 → 기다림 → 내려오면 통과 / 상한 넘김 → 통과 + 까닭 /
// 손잡이 0 → 바로(아무것도 안 찍음) / 부하 모름 → 통과. 기다리는 동안 꼬리표를 달고 끝나면 뗀다
func TestVerifyGate(t *testing.T) {
	type run struct {
		out    string
		labels []string
		rc     int
	}
	gate := func(loads []float64, unknown bool, max int, wait time.Duration, cut int) run {
		var r run
		var sb strings.Builder
		now := time.Unix(1_000_000, 0)
		i, sleeps := 0, 0
		e := vgEnv{cpus: 10, w: &sb,
			now: func() time.Time { return now },
			load: func() (float64, bool) {
				if unknown {
					return 0, false
				}
				l := loads[min(i, len(loads)-1)]
				i++
				return l, true
			},
			sleep: func(d time.Duration) int {
				if sleeps++; cut > 0 && sleeps == cut {
					return 143
				}
				now = now.Add(d)
				return 0
			},
			label: func(v string) { r.labels = append(r.labels, v) }}
		r.rc = vgGate(e, max, wait)
		r.out = sb.String()
		return r
	}
	t.Run("낮음 — 0초 기다림", func(t *testing.T) {
		r := gate([]float64{5}, false, 200, 20*time.Minute, 0)
		if r.rc != 0 || !strings.Contains(r.out, "부하 5.0/10코어(50%) < 기준 200% — 0초 기다림") || len(r.labels) != 0 {
			t.Fatalf("rc=%d labels=%v\n%s", r.rc, r.labels, r.out)
		}
	})
	t.Run("높음 → 기다림 → 내려오면 통과", func(t *testing.T) {
		r := gate([]float64{35, 30, 25, 19}, false, 200, 20*time.Minute, 0)
		if r.rc != 0 || !strings.Contains(r.out, "검증 대기(부하 35.0/10코어 — 0분째") || !strings.Contains(r.out, "< 기준 200% — 45초 기다림") {
			t.Fatalf("rc=%d\n%s", r.rc, r.out)
		}
		if len(r.labels) != 4 || !strings.HasPrefix(r.labels[0], "1000000:1000000:35.00:10") || r.labels[3] != "" {
			t.Fatalf("꼬리표는 바퀴마다 달고 끝에 뗀다: %q", r.labels)
		}
		if strings.Count(r.out, "검증 대기") != 1 {
			t.Fatalf("1분 안에는 대기 줄 하나: \n%s", r.out)
		}
	})
	t.Run("상한 넘김 → 통과 + 까닭", func(t *testing.T) {
		r := gate([]float64{40}, false, 200, 2*time.Minute, 0)
		if r.rc != 0 || !strings.Contains(r.out, "2분을 기다려 상한(verify_load_wait)을 넘겼다 — 그대로 시작") {
			t.Fatalf("rc=%d\n%s", r.rc, r.out)
		}
		if strings.Count(r.out, "검증 대기") != 2 || r.labels[len(r.labels)-1] != "" {
			t.Fatalf("1분에 한 줄(0·1분째), 끝에 꼬리표 뗌: %q\n%s", r.labels, r.out)
		}
	})
	t.Run("손잡이 0 → 바로(지금과 같음)", func(t *testing.T) {
		r := gate([]float64{99}, false, 0, 20*time.Minute, 0)
		if r.rc != 0 || r.out != "" || len(r.labels) != 0 {
			t.Fatalf("rc=%d labels=%v out=%q", r.rc, r.labels, r.out)
		}
	})
	t.Run("부하 모름 → 통과", func(t *testing.T) {
		r := gate(nil, true, 200, 20*time.Minute, 0)
		if r.rc != 0 || !strings.Contains(r.out, "부하를 못 읽어 그대로 시작") {
			t.Fatalf("rc=%d\n%s", r.rc, r.out)
		}
	})
	t.Run("기다리다 끊김 → 128+신호, 꼬리표 뗌", func(t *testing.T) {
		r := gate([]float64{40}, false, 200, 20*time.Minute, 2)
		if r.rc != 143 || !strings.Contains(r.out, "끊김") || r.labels[len(r.labels)-1] != "" {
			t.Fatalf("rc=%d labels=%v\n%s", r.rc, r.labels, r.out)
		}
	})
}

// 손잡이 읽기: 저장 파일(지휘 기계) 값, 범위 밖이면 기본, 환경 변수가 앞섬
func TestVerifyGateKnobs(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("HERDR_TOOLS_CONFIG", t.TempDir())
	t.Setenv("HERDR_VERIFY_LOAD_MAX", "")
	t.Chdir(t.TempDir()) // 원격 참조 길: 저장소가 아닌 폴더라 모름 → 설정 파일·기본(진짜 origin을 읽지 않게)
	if m, w := vgKnobs(os.Stderr); m != 200 || w != 20 {
		t.Fatalf("기본 200·20이어야: %d %d", m, w)
	}
	p := filepath.Join(h, ".local/state/herdr-ops/knobs.tsv")
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, []byte("verify_load_max\t150\tt\tx\t1\t-\t0\nverify_load_wait\t99999\tt\tx\t1\t-\t0\n"), 0o644)
	if m, w := vgKnobs(os.Stderr); m != 150 || w != 20 {
		t.Fatalf("저장 파일 150, 범위 밖 기다림은 기본: %d %d", m, w)
	}
	t.Setenv("HERDR_VERIFY_LOAD_MAX", "120")
	if m, _ := vgKnobs(os.Stderr); m != 120 {
		t.Fatalf("환경 변수가 앞선다: %d", m)
	}
	t.Setenv("HERDR_VERIFY_LOAD_MAX", "0")
	os.WriteFile(p, []byte("깨진 줄\n"), 0o644) // 끔이면 저장 파일(·원격 참조)을 읽지 않는다 — 깨졌어도 알림 없이 0
	var sb strings.Builder
	if m, _ := vgKnobs(&sb); m != 0 || sb.Len() != 0 {
		t.Fatalf("끔: %d %q", m, sb.String())
	}
}

// ① 부하가 아직 낮아도(시차 구간) 다른 본문 검증이 도는 동안 기다렸다가 끝나면 통과 · ps 모름이면 막지 않음
func TestVerifyGateWaitsActiveVerify(t *testing.T) {
	t.Run("다른 본문 검증 대기 후 통과", func(t *testing.T) {
		var sb strings.Builder
		var labels []string
		now := time.Unix(2_000_000, 0)
		counts := []int{1, 1, 0}
		i := 0
		e := vgEnv{
			cpus: 10,
			w:    &sb,
			now:  func() time.Time { return now },
			load: func() (float64, bool) { return 2.0, true }, // 20% < 200% (부하 시차 구간)
			verifies: func() (int, bool) {
				v := counts[min(i, len(counts)-1)]
				i++
				return v, true
			},
			sleep: func(d time.Duration) int { now = now.Add(d); return 0 },
			label: func(v string) { labels = append(labels, v) },
		}
		rc := vgGate(e, 200, 20*time.Minute)
		out := sb.String()
		if rc != 0 || !strings.Contains(out, "다른 검증 1개 실행 중") || !strings.Contains(out, "< 기준 200% — 30초 기다림") {
			t.Fatalf("rc=%d\n%s", rc, out)
		}
		if len(labels) != 3 || labels[len(labels)-1] != "" {
			t.Fatalf("대기 중 꼬리표를 달고 끝에 떼야: %q", labels)
		}
	})
	t.Run("ps 모름은 막지 않음", func(t *testing.T) {
		var sb strings.Builder
		now := time.Unix(2_000_000, 0)
		e := vgEnv{
			cpus:     10,
			w:        &sb,
			now:      func() time.Time { return now },
			load:     func() (float64, bool) { return 2.0, true },
			verifies: func() (int, bool) { return 0, false },
			sleep:    func(d time.Duration) int { now = now.Add(d); return 0 },
			label:    func(string) {},
		}
		if rc := vgGate(e, 200, 20*time.Minute); rc != 0 || !strings.Contains(sb.String(), "0초 기다림") {
			t.Fatalf("rc=%d\n%s", rc, sb.String())
		}
	})
}

// ② 관문 대기 중인 다른 verify-gate 나무는 도는 검증으로 세지 않음(라이브락 없음), 본문 검증만 센다
func TestVerifyGateActiveCountSkipsWaitingGates(t *testing.T) {
	ps := strings.Join([]string{
		"  100     1 /u/.local/bin/claude",
		// 자기 자신 나무(self=103)
		"  101   100 /u/.local/bin/hc-lane land main",
		"  102   101 bash " + verified.Script,
		"  103   102 /u/.local/bin/hc-lane verify-gate",
		// 다른 관문 대기 중 나무(라이브락 금지 — 세지 않아야)
		"  201   100 /u/.local/bin/hc-lane land main",
		"  202   201 bash " + verified.Script,
		"  203   202 /u/.local/bin/hc-lane verify-gate",
		// 같은 부모(100) 아래 또 다른 관문 대기(스크립트 직접 실행)
		"  210   100 bash " + verified.Script,
		"  211   210 hc-lane verify-gate",
	}, "\n")
	if got := vgActiveVerifies(ps, 103); got != 0 {
		t.Fatalf("관문 대기 중인 다른 나무만 있으면 0이어야: %d", got)
	}
	// 같은 부모(100) 아래 본문 검증이 하나 추가되면 1
	psWithActive := ps + "\n" + strings.Join([]string{
		"  301   100 bash " + verified.Script,
		"  302   301 go test -race ./...",
	}, "\n")
	if got := vgActiveVerifies(psWithActive, 103); got != 1 {
		t.Fatalf("본문 검증 1개만 세야: %d", got)
	}
	// 병합기 추측 검증까지 추가되면 2
	psWithMerge := psWithActive + "\n" + strings.Join([]string{
		"  401     1 /u/.local/bin/hc-merger --spec-verify x",
		"  402   401 bash " + verified.Script,
	}, "\n")
	if got := vgActiveVerifies(psWithMerge, 103); got != 2 {
		t.Fatalf("본문 검증 2개여야: %d", got)
	}
}

// ③ 동시에 부른 두 관문이 admitLock + 유예(5초)로 같은 순간에 함께 통과하지 않음(순서·오래된/깨진 파일 포함)
func TestVerifyGateAdmitSerializationAndGrace(t *testing.T) {
	lock := filepath.Join(t.TempDir(), "herdr-tools", "verify-gate-admit.lock")
	// 오래된(유예 지난) 잠금 파일이나 깨진 파일이 남아 있어도 첫 통과는 즉시 통과한다
	if err := os.MkdirAll(filepath.Dir(lock), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lock, []byte("corrupt-data\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	base := time.Unix(3_000_000, 0)
	start := make(chan struct{})
	type res struct {
		rc     int
		waited bool
		out    string
	}
	results := make([]res, 2)
	var wg sync.WaitGroup
	for idx := 0; idx < 2; idx++ {
		wg.Add(1)
		go func(k int) {
			defer wg.Done()
			var sb strings.Builder
			now := base
			waited := false
			e := vgEnv{
				cpus:      10,
				w:         &sb,
				admitLock: lock,
				grace:     vgAdmitGrace,
				now:       func() time.Time { return now },
				load:      func() (float64, bool) { return 1.0, true },
				verifies:  func() (int, bool) { return 0, true },
				sleep: func(d time.Duration) int {
					waited = true
					now = now.Add(d)
					return 0
				},
				label: func(string) {},
			}
			<-start
			rc := vgGate(e, 200, 20*time.Minute)
			results[k] = res{rc: rc, waited: waited, out: sb.String()}
		}(idx)
	}
	close(start)
	wg.Wait()

	immediate, delayed := 0, 0
	for _, r := range results {
		if r.rc != 0 {
			t.Fatalf("둘 다 통과해야 rc=%d\n%s", r.rc, r.out)
		}
		if r.waited {
			delayed++
			if !strings.Contains(r.out, "직전 통과 유예") || !strings.Contains(r.out, "15초 기다림") {
				t.Errorf("기다린 쪽 출력에 유예·15초 기다림이 있어야\n%s", r.out)
			}
		} else {
			immediate++
			if !strings.Contains(r.out, "0초 기다림") {
				t.Errorf("먼저 통과한 쪽은 0초 기다림이어야\n%s", r.out)
			}
		}
	}
	if immediate != 1 || delayed != 1 {
		t.Fatalf("동시 호출 둘 중 정확히 하나만 즉시 통과하고 하나는 유예 대기해야: immediate=%d delayed=%d\n[0]%s\n[1]%s",
			immediate, delayed, results[0].out, results[1].out)
	}
}

// ④ 관문이 기다리는 것은 저장소 전체 검증 나무뿐이다 — 옆 레인이 스크립트 밖에서 단발로 돌리는 단일 패키지 go test(heavyMark)는 부하로만
// 보고 기다리지 않는다(부하 8%인데 단발 go test 한 줄로 전체 검증이 13분 넘게 굶었다). 검증 스크립트·병합 검증·hc-lane land·스크립트가
// exec로 바뀐 전체 검증 실행기(실행 파일 이름이 -verify로 끝남)는 부하가 낮아도 기다린다
func TestVerifyGateFullVerifyRootsOnly(t *testing.T) {
	base := []string{
		"  100     1 /u/.local/bin/claude",
		"  101   100 zsh -c hc-lane verify-gate",
		"  102   101 hc-lane verify-gate",
	}
	gate := func(extra ...string) (int, string) {
		ps := strings.Join(append(append([]string(nil), base...), extra...), "\n")
		var sb strings.Builder
		now := time.Unix(4_000_000, 0)
		e := vgEnv{
			cpus:     16,
			w:        &sb,
			now:      func() time.Time { return now },
			load:     func() (float64, bool) { return 1.4, true }, // 8% — 한가함
			verifies: func() (int, bool) { return vgActiveVerifies(ps, 102), true },
			sleep:    func(d time.Duration) int { now = now.Add(d); return 130 }, // 한 번 기다리면 끊어 본다
			label:    func(string) {},
		}
		return vgGate(e, 200, 20*time.Minute), sb.String()
	}
	for _, c := range []struct {
		name  string
		extra []string
		wait  bool
	}{
		{"단발 go test", []string{"  200     1 go test -count=1 ./cmd/x"}, false},
		{"단발 go test(경로 붙은 실행 파일)", []string{"  210     1 /usr/local/go/bin/go test -race -count=1 ./internal/y"}, false},
		{"단발 pytest", []string{"  220     1 pytest -q tests/a_test.py"}, false},
		{"검증 스크립트", []string{"  300     1 bash " + verified.Script, "  301   300 go test -race ./..."}, true},
		{"exec로 바뀐 전체 검증 실행기", []string{"  400     1 /cache/tools/foo-verify", "  401   400 go test ./..."}, true},
		{"exec로 바뀐 전체 검증 실행기(자식이 잠깐 쉼)", []string{"  410     1 /cache/tools/foo-verify"}, true},
		{"병합 검증", []string{"  500     1 /u/.local/bin/hc-merger --spec-verify x"}, true},
		{"hc-lane land", []string{"  600     1 /u/.local/bin/hc-lane land main"}, true},
	} {
		rc, out := gate(c.extra...)
		if c.wait {
			if rc != 130 || !strings.Contains(out, "다른 검증 1개 실행 중") {
				t.Errorf("%s: 부하가 낮아도 기다려야: rc=%d\n%s", c.name, rc, out)
			}
		} else if rc != 0 || !strings.Contains(out, "< 기준 200% — 0초 기다림") {
			t.Errorf("%s: 기다리지 않고 바로 통과해야: rc=%d\n%s", c.name, rc, out)
		}
	}
}
