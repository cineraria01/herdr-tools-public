package main

// ht-alert-sources(2026-11-28): 「감사 터미널 … 정리 필요」는 할 일이 있을 때만 — 이 바퀴 목록(TERMS)에는 쉬는 감사 터미널로 보였지만
// 내기 직전에 다시 보니 이미 끝났으면(finished·없음) 내지 않고 감사 줄을 뺀다(받은 지휘가 가 보니 닫을 것이 없었다). 살아 있는데 못 닫으면 지금처럼 한 번

import (
	"strconv"
	"strings"
	"testing"
)

func cleanupSetup(t *testing.T) *clsT {
	k := clsSetup(t, "done")
	k.setRound("taken", "pass")
	k.wr("hc-lane", "#!/bin/sh\nprintf '%s\\n' \"$*\" >>'"+DATA+"/report.log'\n")
	return k
}

func TestAuditCleanupGoneTerm(t *testing.T) {
	k := cleanupSetup(t)
	k.wr("terms.tsv", "m/w1\tw1\t1700000000000\tidle\t"+k.wt+"\n") // hc get: 감사 터미널은 이미 없음(목록 TERMS는 바퀴 앞에 읽은 것)
	k.round()
	if r := k.read("report.log"); strings.Contains(r, "정리 필요") {
		t.Fatalf("이미 끝난 감사 터미널에 정리 필요: %q", r)
	}
	if qrow("audit-a1") != nil {
		t.Fatalf("끝난 터미널의 감사 줄은 뺀다")
	}
}

// 반대 장면: 살아 있는데 못 닫음 → 정리 필요 한 번(지금처럼)
func TestAuditCleanupLiveKillFails(t *testing.T) {
	k := cleanupSetup(t)
	k.wr("killfail", "")
	k.round()
	if r := k.read("report.log"); strings.Count(r, "정리 필요") != 1 {
		t.Fatalf("살아 있는데 못 닫음 → 정리 필요 한 번: %q", r)
	}
}

// 끝난 감사 차수의 터미널이 working으로 오래 걸리면(예: 배경 셸 무한 루프) auditCleanupBusyMax 뒤 지휘에 「정리 필요」를
// 한 번 넘기고 감사 줄을 뺀다. 유예 안에는 기다리고, 그 안에 턴 끝(idle)이 되면 알림 없이 스스로 닫는다
func TestAuditCleanupBusyStuckHandover(t *testing.T) {
	k := cleanupSetup(t)
	k.setAudit("working", "audit-a1")

	k.round() // 첫 바퀴: cwait 기록만, 알림·닫기·줄 빼기 없음
	if cw := flagVal(arow("a1").F(atFlags), "cwait"); cw == "" {
		t.Fatalf("첫 working 바퀴에 cwait를 남겨야 한다: %q", arow("a1").F(atFlags))
	}
	if k.read("report.log") != "" || k.kills() != 0 || qrow("audit-a1") == nil {
		t.Fatalf("유예 첫 바퀴에 알림·닫기·줄 빼기를 했다: report=%q kills=%d q=%v", k.read("report.log"), k.kills(), qrow("audit-a1"))
	}

	// 유예 전(10분): 여전히 기다림
	aupd("a1", cv{atFlags, flagPut(arow("a1").F(atFlags), "cwait", strconv.FormatInt(nowUnix()-10*60, 10))})
	k.round()
	if k.read("report.log") != "" || k.kills() != 0 || qrow("audit-a1") == nil {
		t.Fatalf("유예 안(10분)에 넘겼다: report=%q kills=%d", k.read("report.log"), k.kills())
	}

	// 유예 넘김(20분): 직전 hc get에서도 working이면 정리 필요 한 번·줄 뺌(hc kill은 안 함)
	aupd("a1", cv{atFlags, flagPut(arow("a1").F(atFlags), "cwait", strconv.FormatInt(nowUnix()-20*60, 10))})
	k.round()
	r := k.read("report.log")
	if strings.Count(r, "정리 필요") != 1 || !strings.Contains(r, "working 20분째") || !strings.Contains(r, "--key hf:a1:cleanup") {
		t.Fatalf("유예 넘김 정리 필요 알림: %q", r)
	}
	if k.kills() != 0 || qrow("audit-a1") != nil {
		t.Fatalf("working 터미널을 직접 닫았거나 줄을 안 뺐다: kills=%d q=%v", k.kills(), qrow("audit-a1"))
	}
	k.round() // 다음 바퀴에 중복 알림 없음
	if strings.Count(k.read("report.log"), "정리 필요") != 1 {
		t.Fatalf("중복 정리 필요 알림: %q", k.read("report.log"))
	}
}

// 유예 안에 턴 끝(idle)이 되면 알림 없이 스스로 닫고 줄을 뺀다
func TestAuditCleanupBusyThenIdleCloses(t *testing.T) {
	k := cleanupSetup(t)
	k.setAudit("working", "audit-a1")
	k.round()
	k.setAudit("idle", "audit-a1")
	k.round()
	if k.kills() != 1 || k.read("report.log") != "" || qrow("audit-a1") != nil {
		t.Fatalf("유예 중 idle 전환은 알림 없이 닫아야: kills=%d report=%q q=%v", k.kills(), k.read("report.log"), qrow("audit-a1"))
	}
}

// 유예 넘김 직전 hc get에서 이미 끝났거나 방금 턴 끝(idle)이 됐으면 「정리 필요」를 내지 않는다
func TestAuditCleanupBusyRecheckBeforeAlert(t *testing.T) {
	t.Run("이미 끝남", func(t *testing.T) {
		k := cleanupSetup(t)
		k.setAudit("working", "audit-a1")
		aupd("a1", cv{atFlags, "cwait=" + strconv.FormatInt(nowUnix()-20*60, 10)})
		k.wr("terms.tsv", "m/w1\tw1\t1700000000000\tidle\t"+k.wt+"\n")
		k.round()
		if k.read("report.log") != "" || qrow("audit-a1") != nil {
			t.Fatalf("이미 끝났는데 알림을 냈거나 줄을 남겼다: report=%q q=%v", k.read("report.log"), qrow("audit-a1"))
		}
	})
	t.Run("방금 idle", func(t *testing.T) {
		k := cleanupSetup(t)
		k.setAudit("working", "audit-a1")
		aupd("a1", cv{atFlags, "cwait=" + strconv.FormatInt(nowUnix()-20*60, 10)})
		k.wr("terms.tsv", "m/w1\tw1\t1700000000000\tidle\t"+k.wt+"\nm/audit-a1\taudit-a1\t1700000000000\tidle\t"+k.wt+"\n")
		k.round()
		if k.read("report.log") != "" || qrow("audit-a1") == nil {
			t.Fatalf("방금 idle이면 넘기지 않고 다음 바퀴에 닫아야: report=%q q=%v", k.read("report.log"), qrow("audit-a1"))
		}
	})
}
