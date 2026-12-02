package main

import (
	"os"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/upstream"
)

// ht-smalls-1203 ①: 착지 뒤 배포 실패 알림의 까닭은 「충돌·실패·다름」이 든 줄(여럿이면 첫 줄 + 「외 n」) — 끝 줄 「<기계>: 같음」이 아니다
// (12-02 09:27 「deploy 실패(종료 1): <기계>: 같음」, 진짜 까닭은 「충돌 <다른 기계> .modelSettings」)
func TestOnlandFailWhyLine(t *testing.T) {
	d := t.TempDir()
	rec := onlandEnv(t, d, `echo "w0: 같음"; echo "충돌 w1 .modelSettings"; echo "w1: 충돌 1건"; echo "w2: 같음"; exit 1`)
	if err := onlandPend("dev", "a", "-", "s1"); err != nil {
		t.Fatal(err)
	}
	if rc := onlandRun("dev"); rc != 0 {
		t.Fatalf("rc %d", rc)
	}
	got, _ := readFile(rec)
	if !strings.Contains(got, "착지 뒤 dev 실패(종료 1): 충돌 w1 .modelSettings 외 1 — a 착지(s1)") {
		t.Fatalf("까닭 줄: %s", got)
	}
	// 그 낱말이 든 줄이 없으면 끝 줄 그대로
	if w := onlandWhy([]byte("--- 종료 75(일시 실패) — 다시\n하나\n배포 오류\n--- 종료 3\n")); w != "배포 오류" {
		t.Fatalf("없을 때 끝 줄: %q", w)
	}
}

// ht-smalls-1203 ④: 11-18 13칸 옛 줄(줄 ID·터미널 없음) — 마지막 보고가 「정리 끝 — 워크트리·브랜치 지움」(정리됨 사건이 없던 옛 꼴)이면 끝남.
// status 맨 위에 「347h 완료」로 2주 남았다(land-turn-short·travel-ux-review)
func TestRowEndOldCleanedReport(t *testing.T) {
	setData(t)
	now := time.Now().Truncate(time.Second)
	add := now.Add(-347 * time.Hour)
	r := Row(reRow("old", "up", "w", "-", "", add)[:13])
	f := reFacts()
	f.Last["old"] = Row{"old", "완료", "abcd1234", "10:00", "정리 끝 — 워크트리·브랜치 지움", "-", "fresh", "-", itoa(add.Unix() + 3600)}
	if e, ok := rowEndJudge(r, f); !ok || e.Kind != endCleaned {
		t.Fatalf("옛 꼴 정리 끝 보고: %+v %v", e, ok)
	}
	f.Last["old"] = Row{"old", "완료", "abcd1234", "10:00", "일 끝", "-", "fresh", "-", itoa(add.Unix() + 3600)}
	if _, ok := rowEndJudge(r, f); ok {
		t.Fatal("그냥 완료는 끝 아님(감사 기다림일 수 있다)")
	}
}

// ht-smalls-1203 ⑥: 끝난 감사 터미널을 못 닫은 까닭이 「이 판은 아직 확인 안 됨」(실물 점검 중)이면 지휘에 「정리 필요」로 넘기지 않고 다음
// 바퀴에 다시 본다(12-02 14:59 한 워커 — 점검은 75초 뒤 통과). 점검이 틀림으로 끝나면 그때 넘긴다
func TestAuditCleanupWaitsPendingVersion(t *testing.T) {
	k := cleanupSetup(t)
	restSay(t, DATA, "audit-a1", "REST\tunknown\tsid-1\t이 판은 아직 확인 안 됨(claude-2-2_hc-1)\tend")
	k.round()
	if r := k.read("report.log"); strings.Contains(r, "정리 필요") || qrow("audit-a1") == nil {
		t.Fatalf("판 확인 중: 넘기지 않고 줄을 둔다: %q", r)
	}
	restSay(t, DATA, "audit-a1", "REST\tunknown\tsid-1\t이 판은 실물 점검에서 틀림(claude-2-2_hc-1)\tend")
	k.round()
	if r := k.read("report.log"); strings.Count(r, "정리 필요") != 1 {
		t.Fatalf("점검 틀림: 그때 넘긴다: %q", r)
	}
}

// 감사 atpfhcc 중간 1: 잴 수 없는 옛 판(Skip 보류)은 점검이 안 와 영영 안 풀린다 — 「확인 안 됨」이 아닌 까닭이라 기다리지 않고 넘긴다
func TestAuditCleanupSkipVersionHandsOver(t *testing.T) {
	rec := &upstream.Rec{HC: "1", Bundles: map[string]*upstream.Bundle{"claude-2-1_hc-1": {State: upstream.Pending}}}
	rec.Measured("claude-2-2_hc-1", []string{"claude-2-1_hc-1"}) // 점검 띄울 때 살아 있던 옛 판 → 잴 수 없음
	why := rec.Hold("2-1")
	if strings.HasPrefix(why, upstream.PendingWhy) {
		t.Fatalf("Skip 보류가 확인 중 글: %q", why)
	}
	k := cleanupSetup(t)
	restSay(t, DATA, "audit-a1", "REST\tunknown\tsid-1\t"+why+"\tend")
	k.round()
	if r := k.read("report.log"); strings.Count(r, "정리 필요") != 1 {
		t.Fatalf("잴 수 없는 판: 바로 넘긴다: %q", r)
	}
}

// ht-smalls-1203 ②: 반송 그만둠(반송끝) 뒤 requeue로 착지한 줄 — 그 뒤 그 레인의 착지 사건(줄 접수 뒤)이 보이면 착지로 고친다(12-02 lf-e2e10).
// 접수 전 착지는 그대로 반송끝
func TestRowEndBounceThenLanded(t *testing.T) {
	stFx(t, `{"machines":[{"name":"w","state":"connected"}]}`)
	oev, obad := EV, EVBAD
	t.Cleanup(func() { EV, EVBAD = oev, obad })
	now := time.Now()
	add := now.Add(-3 * time.Hour)
	ev := func(n string, at time.Time) string {
		return strings.Join([]string{at.UTC().Format("2006-01-02T15:04:05Z"), "w", "w/t1", n, "착지", "1a55e4e7ff", "병합기 착지"}, "\t")
	}
	bn := rowEndV{endBounce, now.Add(-2 * time.Hour).Unix(), "반송됨 — 그만둠"}
	q := rowEndSet(reRow("lf", "up", "w", "w/t1", "rlf", add), bn).Line() + "\n" + rowEndSet(reRow("old", "up", "w", "w/t2", "rold", add), bn).Line() + "\n"
	EV, EVBAD = []string{ev("lf", now.Add(-time.Hour)), ev("old", now.Add(-4*time.Hour))}, false
	if err := os.WriteFile(Q, []byte(q), 0o644); err != nil {
		t.Fatal(err)
	}
	TERMS, LSSNAP, CONN = nil, true, []string{"w"}
	t.Cleanup(func() { TERMS, LSSNAP, CONN = nil, false, nil })
	rowEndRun(t)
	rs := qRows()
	if e, ok := rowEnd(rs[0]); !ok || e.Kind != endLanded || e.Ref != "1a55e4e7" {
		t.Fatalf("반송끝 뒤 착지 사건: %q", rs[0].Line())
	}
	if e, _ := rowEnd(rs[1]); e.Kind != endBounce {
		t.Fatalf("접수 전 착지는 그대로 반송끝: %q", rs[1].Line())
	}
}
