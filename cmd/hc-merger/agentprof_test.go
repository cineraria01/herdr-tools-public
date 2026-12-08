//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"herdr-tools/internal/workermac"
)

func TestMergerResolveAgentProfile(t *testing.T) {
	cfgDir := t.TempDir()
	os.WriteFile(filepath.Join(cfgDir, "config"), []byte("agent.alpha alpha-cli --prompt {brief}\nagent.beta beta-cli {brief}\n"), 0o644)
	t.Setenv("HERDR_TOOLS_CONFIG", cfgDir)
	t.Setenv("HC_LANE_MERGER_RESOLVE_AGENT", "alpha")
	t.Setenv("HC_LANE_MERGER_RESOLVE_AUDIT_AGENT", "beta")

	m := &M{mj: t.TempDir()}
	args, used, why := m.rlaunchProfile("resolve", "merge-x", "/wt", "/dir/brief.md")
	if !used || why != "" || strings.Join(args, "|") != "run|--bg|--name|merge-x|--cwd|/wt|--|alpha-cli|--prompt|/dir/brief.md" {
		t.Fatalf("resolve 프로필: used=%v why=%q args=%v", used, why, args)
	}
	args, used, why = m.rlaunchProfile("audit", "audit-merge-x", "/wt", "/dir/audit-brief.md")
	if !used || why != "" || strings.Join(args, "|") != "run|--bg|--name|audit-merge-x|--cwd|/wt|--|beta-cli|/dir/audit-brief.md" {
		t.Fatalf("audit 프로필: used=%v why=%q args=%v", used, why, args)
	}
}

// 따옴표로 감싼 자리({task}·{brief})도 지시문 경로·작업 글 그대로 한 인자 — 옛 판은 틀에 "$task"를 끼운 뒤 eval해 '{task}'는 글자 "$task",
// "{task}"는 빈칸에서 여러 인자로 쪼개졌다(hc-lane shellWords처럼 먼저 단어로 나누고 자리를 바꾼다)
func TestMergerResolveAgentQuotedSlot(t *testing.T) {
	cfgDir := t.TempDir()
	os.WriteFile(filepath.Join(cfgDir, "config"), []byte("agent.sq sq-cli --prompt '{task}' --brief={brief}\nagent.dq dq-cli \"{task}\" '$HOME'\n"), 0o644)
	t.Setenv("HERDR_TOOLS_CONFIG", cfgDir)
	m := &M{mj: t.TempDir()}
	for prof, want := range map[string]string{
		"sq": "sq-cli|--prompt|/d d/b.md 지시문을 읽고 진행하라.|--brief=/d d/b.md",
		"dq": "dq-cli|/d d/b.md 지시문을 읽고 진행하라.|$HOME",
	} {
		t.Setenv("HC_LANE_MERGER_RESOLVE_AGENT", prof)
		args, used, why := m.rlaunchProfile("resolve", "merge-x", "/wt", "/d d/b.md")
		if got := strings.Join(args, "|"); !used || why != "" || got != "run|--bg|--name|merge-x|--cwd|/wt|--|"+want {
			t.Errorf("%s: used=%v why=%q args=%q", prof, used, why, got)
		}
	}
}

func TestProbePoolMultiProxy(t *testing.T) {
	bin := t.TempDir()
	mk := func(name string, usable int) {
		body := "#!/bin/sh\necho 'Proxy running'\necho 'Usable now: " + string(rune('0'+usable)) + "'\n"
		os.WriteFile(filepath.Join(bin, name), []byte(body), 0o755)
	}
	mk("pxa", 0)
	mk("pxb", 3)
	mk("pxc", 0)
	// 미구성 로컬 풀(running:false·원격 아님·계정 0)과 원격 오류(모름) 풀
	os.WriteFile(filepath.Join(bin, "pxd"), []byte("#!/bin/sh\necho '{\"accounts\":[],\"ok\":true,\"pool\":\"pxd\",\"running\":false,\"totalCount\":0,\"usableCount\":0}'\n"), 0o755)
	os.WriteFile(filepath.Join(bin, "pxe"), []byte("#!/bin/sh\necho '{\"ok\":false,\"error\":\"remote_error\"}'\nexit 1\n"), 0o755)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))

	// 정상 풀 + 미구성 풀 → ok, 미구성 풀은 0
	if got := probePool("pxb pxd"); !strings.HasPrefix(got, "probe pool ok 쓸 계정 3") || !strings.Contains(got, "pxb 3·pxd 0") {
		t.Fatalf("정상+미구성은 ok: %q", got)
	}
	// 모두 미구성 → bad
	if got := probePool("pxd pxc"); !strings.HasPrefix(got, "probe pool bad 쓸 계정 0") || !strings.Contains(got, "pxd 0·pxc 0") {
		t.Fatalf("모두 미구성이면 bad: %q", got)
	}
	// 모름 풀 + 미구성 풀 → 기계 전체는 모름(격리 안 함), 괄호 요약은 풀별 상태 그대로
	got := probePool("pxe pxd pxc")
	if !strings.HasPrefix(got, "probe pool unknown 풀 확인 못 함") || !strings.Contains(got, "pxe 모름(") || !strings.Contains(got, "pxd 0") {
		t.Fatalf("모름이 섞이면 unknown: %q", got)
	}
	ps := workermac.ParsePoolSummary(got)
	if ps["pxe"].State != "unknown" || ps["pxd"].State != "zero" || ps["pxc"].State != "zero" {
		t.Fatalf("요약 파싱: %+v", ps)
	}

	// 하나라도 쓸 계정이 있으면 ok (총합 + 풀별 수)
	if got := probePool("pxa pxb"); !strings.HasPrefix(got, "probe pool ok 쓸 계정 3") || !strings.Contains(got, "pxa 0·pxb 3") {
		t.Fatalf("하나라도 살아 있으면 ok: %q", got)
	}
	// 모든 풀이 0일 때만 bad
	if got := probePool("pxa pxc"); !strings.HasPrefix(got, "probe pool bad 쓸 계정 0") || !strings.Contains(got, "pxa 0·pxc 0") {
		t.Fatalf("모두 0이면 bad: %q", got)
	}
	// 단일 풀은 기존 꼴 그대로
	if got := probePool("pxb"); got != "probe pool ok 쓸 계정 3" {
		t.Fatalf("단일 풀 꼴 유지: %q", got)
	}
}

func TestMergerResolveAgentFallback(t *testing.T) {
	cfgDir := t.TempDir()
	os.WriteFile(filepath.Join(cfgDir, "config"), []byte(
		"worker.proxy pxa pxb pxc\n"+
			"agent.a1 pxa run -- {brief}\n"+
			"agent.b2 pxb run -- {task}\n"+
			"agent.c3 pxc run -- {brief}\n"), 0o644)
	t.Setenv("HERDR_TOOLS_CONFIG", cfgDir)
	t.Setenv("HC_LANE_MERGER_RESOLVE_AGENT", "a1,b2,c3")

	oldFn := probePoolStatFn
	t.Cleanup(func() { probePoolStatFn = oldFn })
	probePoolStatFn = func(cmd string) (int, string, string) {
		switch cmd {
		case "pxa":
			return 0, "bad", "쓸 계정 0"
		case "pxb":
			return 2, "ok", ""
		default:
			return 0, "missing", "명령 없음"
		}
	}

	m := &M{mj: t.TempDir()}
	args, used, why := m.rlaunchProfile("resolve", "merge-x", "/wt", "/dir/b.md")
	if !used || why != "" || !strings.Contains(strings.Join(args, "|"), "pxb|run|--|/dir/b.md 지시문을 읽고 진행하라.") {
		t.Fatalf("pxa=0 → pxb 폴백 실패: used=%v why=%q args=%v", used, why, args)
	}

	// 모두 0/missing이면 명확한 사유 반환
	probePoolStatFn = func(cmd string) (int, string, string) { return 0, "bad", "쓸 계정 0" }
	_, used, why = m.rlaunchProfile("resolve", "merge-x", "/wt", "/dir/b.md")
	if !used || !strings.Contains(why, "쓸 수 있는 에이전트 풀이 없다") {
		t.Fatalf("모두 소진 시 오류: used=%v why=%q", used, why)
	}
}
