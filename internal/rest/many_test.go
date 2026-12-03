package rest

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"herdr-tools/internal/upstream"
)

// 여럿 묻기(ht-rest-one-door): 기계마다 hc exec 한 번, 터미널 하나인 기계는 옛 꼴(Ask) — 옛 판 hc-sweep이 받는 꼴, 답은 주소마다.
// 옛 판(인자 둘 이상이면 사용 오류)·잘림·빠진 터미널은 모름
func TestAskMany(t *testing.T) {
	var mu sync.Mutex
	var calls []string
	run := func(a []string) (string, int) {
		mu.Lock()
		calls = append(calls, strings.Join(a, " "))
		mu.Unlock()
		i := 0
		for i < len(a) && a[i] != "--rest" {
			i++
		}
		terms := a[i+1:]
		if strings.Contains(strings.Join(a, " "), "--on old") {
			return "flag provided but not defined: -rest\n", 2
		}
		if len(terms) == 1 {
			return Line(Verdict{State: Busy, Sig: "배경 작업 1개 도는 중"}), 0
		}
		var b strings.Builder
		for _, tm := range terms {
			if tm == "t9" { // 답에서 빠짐(잘림)
				continue
			}
			st := Quiet
			if tm == "t2" {
				st = Busy
			}
			b.WriteString(LineOf(tm, Verdict{State: st, Sig: map[State]string{Busy: "배경 하위 에이전트 1개 안 끝남"}[st]}) + "\n")
		}
		return "경고: 손잡이\n" + b.String(), 0
	}
	vs := AskMany(run, []string{"t1", "m/t2", "w1/t3", "w1/t4", "w1/t9", "w2/t5", "old/t6", "old/t7", "t1"}, "m")
	sort.Strings(calls)
	want := []string{
		"hc exec --on old --timeout 60 -- hc-sweep --rest t6 t7",
		"hc exec --on w1 --timeout 60 -- hc-sweep --rest t3 t4 t9",
		"hc exec --on w2 --timeout 60 -- hc-sweep --rest t5",
		"hc-sweep --rest t1 t2",
	}
	if strings.Join(calls, "\n") != strings.Join(want, "\n") {
		t.Fatalf("기계마다 한 번:\n%s", strings.Join(calls, "\n"))
	}
	for a, w := range map[string]State{"t1": Quiet, "m/t2": Busy, "w1/t3": Quiet, "w1/t4": Quiet, "w1/t9": Unknown, "w2/t5": Busy, "old/t6": Unknown, "old/t7": Unknown} {
		if vs[a].State != w {
			t.Errorf("%s: %+v, 바람 %v", a, vs[a], w)
		}
	}
	if vs["m/t2"].Sig != "배경 하위 에이전트 1개 안 끝남" || !strings.Contains(vs["old/t6"].Sig, "종료 2") || !strings.Contains(vs["w1/t9"].Sig, "그 터미널 없음") {
		t.Fatalf("까닭: %+v %+v %+v", vs["m/t2"], vs["old/t6"], vs["w1/t9"])
	}
	if len(vs) != 8 {
		t.Fatalf("같은 주소 두 번은 한 번: %d", len(vs))
	}
}

// J-12(ht-rest-one-door): 판 확인 전(보류)이어도 파일은 읽어 활동이 보이면 활동 — 쉼·모름이면 지금처럼 판 보류의 모름
func TestOfHoldStillSeesWork(t *testing.T) {
	dirs(t)
	now := float64(time.Now().UnixMilli())
	os.MkdirAll(SessDir, 0o755)
	os.WriteFile(filepath.Join(SessDir, "2.json"), []byte(`{"sessionId":"s2","version":"2.0.2"}`), 0o644)
	if err := upstream.Update(UpFile, func(*upstream.Rec) *upstream.Rec {
		return &upstream.Rec{HC: "0.1.22", Bundles: map[string]*upstream.Bundle{upstream.ID("2.0.2", "0.1.22"): {State: upstream.Pending}}}
	}); err != nil {
		t.Fatal(err)
	}
	of := func(h Held) Verdict { return Of(map[string]any{"pid": 2.0}, now, 3.6e7, noPS, h) }
	if v := of(nil); v.State != Unknown || !v.Pending() {
		t.Fatalf("보류·활동 없음: 판 보류의 모름 %+v", v)
	}
	p := filepath.Join(TaskRoot, "-p", "s2", "tasks", "b1.output")
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, nil, 0o644)
	rp, _ := filepath.EvalSymlinks(p)
	if v := of(func() map[string]bool { return map[string]bool{rp: true} }); v.State != Busy || v.Sig != "배경 작업 1개 도는 중" || v.Sid != "s2" {
		t.Fatalf("보류·배경 작업 도는 중: 활동 %+v", v)
	}
	if v := of(func() map[string]bool { return nil }); v.State != Unknown || !v.Pending() {
		t.Fatalf("보류·쥠 못 읽음: 판 보류의 모름(못 읽음이 보류를 덮지 않음) %+v", v)
	}
}
