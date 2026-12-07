package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

const poolExhaustedText = "RESOURCE_EXHAUSTED (code 429): TeamAgy pool exhausted: no account can serve this model now. Retry in 5247s."

func poolAuditHC(d string) string {
	return "#!/bin/sh\n" +
		"d='" + d + "'\n" +
		"printf '%s\\n' \"$*\" >>\"$d/hc.log\"\n" +
		"case \"$1\" in\n" +
		"get)\n" +
		"  msg=$(cat \"$d/status.msg\" 2>/dev/null || true)\n" +
		"  awk -F'\\t' -v a=\"$2\" -v msg=\"$msg\" '$1==a{printf \"{\\\"address\\\":\\\"%s\\\",\\\"name\\\":\\\"%s\\\",\\\"created_ms\\\":%s,\\\"state\\\":\\\"live\\\",\\\"cwd\\\":\\\"%s\\\",\\\"status\\\":{\\\"app\\\":\\\"claude-code\\\",\\\"state\\\":\\\"%s\\\",\\\"msg\\\":\\\"%s\\\"}}\\n\",$1,$2,$3,$5,$4,msg; f=1} END{exit !f}' \"$d/terms.tsv\" && exit 0\n" +
		"  echo '{\"error\":{\"kind\":\"not_found\",\"message\":\"없음\"}}'; exit 3;;\n" +
		"kill) [ ! -e \"$d/killfail\" ] || exit 1; awk -F'\\t' -v a=\"$2\" '$1!=a' \"$d/terms.tsv\" >\"$d/terms.new\" && mv \"$d/terms.new\" \"$d/terms.tsv\";;\n" +
		"send) exit 0;;\n" +
		"ls) exit 0;;\n" +
		"*) exit 2;;\n" +
		"esac\n"
}

func poolAuditSetup(t *testing.T, msg, poolLine string) *clsT {
	t.Helper()
	k := clsSetup(t, "error")
	k.setRound("queued", "-")
	EV = EV[:1]
	k.setAudit("error", "audit-a1")
	k.wr("status.msg", msg)
	k.wr("hc", poolAuditHC(k.d))
	k.wr("hc-lane", "#!/bin/sh\nprintf '%s\\n' \"$*\" >>'"+k.d+"/lane.log'\nexit 0\n")
	confLines = append(confLines, "audit_agent agy,grok")
	cfg := t.TempDir()
	if err := os.WriteFile(filepath.Join(cfg, "config"), []byte("agent.agy teamagy run -- {brief}\nagent.grok teamgrok run -- {brief}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HERDR_TOOLS_CONFIG", cfg)
	knobOnce, knobES = sync.Once{}, nil
	oldPool, oldProbe, oldStat, oldPSD := poolCmd, PROBE, POOLSTAT, poolStatData
	poolCmd = func() string { return "teamagy teamgrok" }
	t.Cleanup(func() {
		poolCmd, PROBE, POOLSTAT, poolStatData = oldPool, oldProbe, oldStat, oldPSD
		knobOnce, knobES = sync.Once{}, nil
	})
	PROBE = map[string]map[string]string{"m": {"pool": poolLine}}
	poolStatSave(1700000000)
	return k
}

func captureOut(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	fn()
	_ = w.Close()
	os.Stdout = old
	b, err := io.ReadAll(r)
	_ = r.Close()
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// 풀 소진 error + 다음 프로필 ok → 같은 차수를 닫고 wait로 되돌려 다음 프로필(grok)을 고른다. 판정 없음·차수 번호는 그대로
func TestAuditPoolExhaustedRelaunchesSameRound(t *testing.T) {
	k := poolAuditSetup(t, poolExhaustedText, "ok 쓸 계정 1 (teamagy 0·teamgrok 1)")
	out := captureOut(t, func() { k.round() })
	if k.kills() != 1 {
		t.Fatalf("닫기 %d번, 바람 1\n%s\n%s", k.kills(), k.read("hc.log"), out)
	}
	if alive("m/audit-a1") != "gone" {
		t.Fatalf("닫은 주소를 표에 남김: %s", alive("m/audit-a1"))
	}
	q := qrow("audit-a1")
	if q == nil || q.F(qState) != "wait" || q.F(qAddr) != "-" || q.F(qOnly) != "m" || q.F(qAudit) != "audit=w1" {
		t.Fatalf("대기열: %v", q)
	}
	ar := arow("a1")
	if ar.F(atState) != "queued" || ar.F(atRound) != "1" || ar.F(atFixes) != "0" || ar.F(atNoVerdict) != "0" {
		t.Fatalf("차수: %v\n%s", ar, out)
	}
	if !strings.Contains(out, "프로필 grok") || strings.Contains(out, "판정 없음") {
		t.Fatalf("출력: %s", out)
	}
}

// 폴백이 모두 0이면 판정 없음이 아니라 「감사 에이전트 풀 모두 소진」으로 지휘에 넘긴다. 차수 번호·판정 없음 수는 그대로
func TestAuditPoolExhaustedAllDownEscalates(t *testing.T) {
	k := poolAuditSetup(t, poolExhaustedText, "bad 쓸 계정 0 (teamagy 0·teamgrok 0)")
	out := captureOut(t, func() { k.round() })
	ar := arow("a1")
	if ar.F(atRound) != "1" || ar.F(atNoVerdict) != "0" || ar.F(atFixes) != "0" {
		t.Fatalf("차수 수를 늘렸다: %v", ar)
	}
	if ar.F(atState) != "coord" {
		t.Fatalf("상태 %s, 바람 coord\n%s", ar.F(atState), out)
	}
	if !strings.Contains(ar.F(atNote), "감사 에이전트 풀 모두 소진(agy,grok)") || strings.Contains(ar.F(atState), "noverdict") {
		t.Fatalf("비고 %q 상태 %s\n%s", ar.F(atNote), ar.F(atState), out)
	}
	if k.kills() != 1 {
		t.Fatalf("닫기 %d번, 바람 1", k.kills())
	}
}

// error여도 풀 소진 메시지가 아니면 닫지 않고 기존 길(일함)을 둔다
func TestAuditErrorOtherMessageStays(t *testing.T) {
	k := poolAuditSetup(t, "compile failed", "ok 쓸 계정 1 (teamagy 0·teamgrok 1)")
	k.round()
	if k.kills() != 0 {
		t.Fatalf("다른 오류를 닫음\n%s", k.read("hc.log"))
	}
	q := qrow("audit-a1")
	if q == nil || q.F(qState) != "up" || q.F(qAddr) != "m/audit-a1" {
		t.Fatalf("줄이 바뀜: %v", q)
	}
	if got := arow("a1").F(atState); got != "queued" {
		t.Fatalf("상태 %s", got)
	}
}

// 주소는 같아도 이름이 이 차수가 아니면 닫지 않는다
func TestAuditPoolExhaustedNameMismatch(t *testing.T) {
	k := poolAuditSetup(t, poolExhaustedText, "ok 쓸 계정 1 (teamagy 0·teamgrok 1)")
	k.setAudit("error", "someone-else")
	k.round()
	if k.kills() != 0 {
		t.Fatalf("다른 이름을 닫음\n%s", k.read("hc.log"))
	}
	if got := arow("a1").F(atState); got != "queued" {
		t.Fatalf("상태 %s", got)
	}
}
