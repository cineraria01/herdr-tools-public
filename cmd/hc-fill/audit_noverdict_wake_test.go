//go:build !windows

package main

import (
	"os"
	"strings"
	"sync"
	"testing"
)

// 감사 터미널이 판정 없이 쉴(done·idle) 때 첫 바퀴에 한 번 hc send로 깨우고, 2번째 바퀴엔 중복 깨우지 않으며,
// audit_noverdict_wake=0이면 깨우지 않는다.
func TestAuditNoVerdictWakesOnceOnIdle(t *testing.T) {
	rdKit(t)
	hlog := DATA + "/hc-send.log"
	bin := DATA + "/fakebin"
	os.MkdirAll(bin, 0o755)
	// 가짜 hc: get은 live done JSON, send는 로그에 남기고 0, exec는 restSay와 같게 빈 출력(쉼)
	wr(t, bin+"/hc", "#!/bin/sh\n"+
		"echo \"$*\" >>\""+hlog+"\"\n"+
		"case \"$1\" in\n"+
		"get) printf '{\"address\":\"m/audit-a1\",\"state\":\"live\",\"status\":\"done\",\"agent\":\"claude-code\",\"name\":\"audit-a1\",\"cwd\":\"/\",\"pid\":1,\"created_ms\":1}\\n' ;;\n"+
		"esac\nexit 0\n")
	os.Chmod(bin+"/hc", 0o755)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))

	AT, TERMS, AUNK, EV = DATA+"/audit.tsv", []Term{{"m", "m/audit-a1", "claude-code", "audit-a1", "done", "/"}}, nil, nil
	wr(t, Q, strings.Join([]string{"audit-a1", "app", "b", "-", "m", "up", "m", "m/audit-a1", "-", "t", "-", "-", "urgent", "no-early", "audit=w1", "-", "r1"}, "\t")+"\n")
	wr(t, AT, strings.Join([]string{"a1", "w1", "1", "w1@1700000000000", auTSha, "m", "m/w1", "queued", "0", "-", "0", "0", "-", "-", "0", "-", "-"}, "\t")+"\n")
	restSay(t, DATA, "audit-a1", "")

	runOne := func() string {
		r := arow("a1")
		auAid, auLn, auRnd, auPrun, auSha, auAm, auPa, auAst = r.F(atID), r.F(atLane), r.F(atRound), r.F(atRun), r.F(atSHA), r.F(atMach), r.F(atAddr), r.F(atState)
		auAfx, auAv, auAwk, auAwt, auAlc, auAlw, auAnv, auAfl = r.F(atFixes), r.F(atVerdict), r.F(atWakes), r.F(atWaited), r.F(atChecked), r.F(atWoke), r.F(atNoVerdict), r.F(atFlags)
		return captured(t, aRound)
	}

	out1 := runOne()
	if got := arow("a1").F(atNoVerdict); got != "1" {
		t.Fatalf("1바퀴 판정 없음 수: %q\n%s", got, out1)
	}
	b, _ := os.ReadFile(hlog)
	if n := strings.Count(string(b), "send m/audit-a1 "); n != 1 {
		t.Fatalf("1바퀴에 한 번 깨워야: %d\n%s", n, string(b))
	}

	// 2바퀴: 중복 깨우기 없음
	runOne()
	if got := arow("a1").F(atNoVerdict); got != "2" {
		t.Fatalf("2바퀴 판정 없음 수: %q", got)
	}
	b, _ = os.ReadFile(hlog)
	if n := strings.Count(string(b), "send m/audit-a1 "); n != 1 {
		t.Fatalf("2바퀴에는 다시 깨우지 않아야: %d\n%s", n, string(b))
	}

	// 깨운 뒤 working→idle로 되돌아와 atNoVerdict가 0으로 초기화돼도 nvwake 표식으로 다시 깨우지 않고 3바퀴 뒤 에스컬레이션
	TERMS = []Term{{"m", "m/audit-a1", "claude-code", "audit-a1", "working", "/"}}
	runOne()
	if got := arow("a1").F(atNoVerdict); got != "0" {
		t.Fatalf("working 뒤 초기화: %q", got)
	}
	TERMS = []Term{{"m", "m/audit-a1", "claude-code", "audit-a1", "done", "/"}}
	runOne()
	b, _ = os.ReadFile(hlog)
	if n := strings.Count(string(b), "send m/audit-a1 "); n != 1 {
		t.Fatalf("working→done 뒤에도 다시 깨우지 않아야(무한 깨우기 방지): %d\n%s", n, string(b))
	}

	// audit_noverdict_wake=0(knobs.tsv 설정 파일)이면 첫 바퀴에도 깨우지 않는다
	os.Remove(hlog)
	aupd("a1", cv{atNoVerdict, "0"}, cv{atFlags, "-"})
	cfg := t.TempDir()
	wr(t, cfg+"/knobs.tsv", "audit_noverdict_wake\t0\t# 시험\n")
	t.Setenv("HERDR_TOOLS_CONFIG", cfg)
	knobOnce, knobES = sync.Once{}, nil
	t.Cleanup(func() { knobOnce, knobES = sync.Once{}, nil })
	runOne()
	b, _ = os.ReadFile(hlog)
	if n := strings.Count(string(b), "send m/audit-a1 "); n != 0 {
		t.Fatalf("audit_noverdict_wake=0이면 깨우지 않아야: %d\n%s", n, string(b))
	}
}

// stackRelaunch(endCloseAny): 쌓은 레인이 「기다림」 보고 뒤 쉬고 있을 때도 닫을 수 있어야(92분 교착 수정)
func TestEndCloseAnyAcceptsWaitReport(t *testing.T) {
	rdKit(t)
	bin := DATA + "/fakebin"
	os.MkdirAll(bin, 0o755)
	killed := DATA + "/killed"
	wr(t, bin+"/hc", "#!/bin/sh\n"+
		"case \"$1\" in\n"+
		"get) if [ -f \""+killed+"\" ]; then printf '{\"address\":\"m/t1\",\"state\":\"finished\",\"status\":\"done\",\"name\":\"w1\",\"created_ms\":1700000000000}\\n'; else printf '{\"address\":\"m/t1\",\"state\":\"live\",\"status\":\"done\",\"agent\":\"claude-code\",\"name\":\"w1\",\"cwd\":\"/\",\"pid\":1,\"created_ms\":1700000000000}\\n'; fi ;;\n"+
		"kill) touch \""+killed+"\" ;;\n"+
		"esac\nexit 0\n")
	os.Chmod(bin+"/hc", 0o755)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	LOCAL, EVBAD = "m", false
	EV = []string{"2026-12-03T05:00:00Z\tm\tm/t1\tw1\t기다림\t-\t앞 레인 대기\t-\t-\tt1@1700000000000"}
	restSay(t, DATA, "t1", "")

	// 기존 완료만 허용하면 거절, 완료·기다림 허용(stackRelaunch)이면 닫힘
	if gone, why := endClose("w1", "m/t1", "m", "완료"); gone || !strings.Contains(why, "기다림") {
		t.Fatalf("완료만 허용 시 거절돼야: gone=%v why=%q", gone, why)
	}
	if gone, why := endCloseAny("w1", "m/t1", "m", "완료", "기다림"); !gone {
		t.Fatalf("기다림 보고 레인을 닫아야: gone=%v why=%q", gone, why)
	}
}

// laneWait: 쌓아 띄운 레인이 「기다림」 보고를 내고 앞 레인을 기다리는 동안도 정상 기다림(WaitPred)으로 본다
func TestLaneWaitStackedAcceptsWaitReport(t *testing.T) {
	rdKit(t)
	wr(t, Q, strings.Join([]string{"w2", "app", "b", "-", "m", "up", "m", "m/t2", "-", "t", "-", "-", "normal", "stacked", "auto", "-", "r2"}, "\t")+"\n")
	wr(t, DATA+"/stack.tsv", "w2\tr2\tw1\t"+strings.Repeat("a", 40)+"\t-\tdone\t2026-12-03T05:00:00Z\n")
	EV = []string{"2026-12-03T05:01:00Z\tm\tm/t2\tw2\t기다림\t-\t앞 레인 대기\t-\t-\tt2@1700000000000"}
	w := laneWait(qrow("w2"), nil, "t2@1700000000000", maRow{}, false, "")
	if w == nil || w.Kind != "pred" || w.On != "w1" {
		t.Fatalf("쌓아 띄운 기다림 레인은 WaitPred(w1)여야: %+v", w)
	}
}
