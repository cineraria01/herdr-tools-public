package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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
