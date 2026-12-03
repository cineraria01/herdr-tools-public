package main

import (
	"fmt"
	"strconv"
	"strings"
)

// fill-audit-close(2026-11-24): 판정을 레인에 넘긴(판정 파일을 둔) 바퀴부터, 대기열이 띄운 그 감사 터미널이 끝남(done·idle)이면 닫는다 —
// 레인이 판정을 받자마자 착지·hc-lane clean으로 가도 끝난 감사 터미널이 작업 트리를 쥐고 있지 않게(하루 네 번 「clean 멈춤」).
// 닫는 것은 aCloseTerm과 같다: try.tsv에 확정한 실행·지금 이름이 둘 다 맞는 그 정확한 주소만. 일하는 중·닫기 실패·안 닿음이면
// 다음 바퀴에 다시, audit_close바퀴(기본 5)를 넘으면 그만두고 지금처럼 수거 뒤 정리(aCleanup)·정리 도구에 맡긴다. audit_close 0이면 끔.
// 진행은 차수 16칸 표시에: aclose=<센 바퀴>, 끝나면(닫음·그만둠) aclosed.
func aCloseDelivered() {
	lim := 5
	if v := conf("audit_close"); v != "" {
		if !isDigits(v) {
			say("알림: 설정 audit_close는 바퀴 수(숫자, 0이면 끔)다, 5로: %s", v)
		} else {
			lim = atoi10(v)
		}
	}
	if lim == 0 || dry || inlist("aclosed", dash(auAfl)) {
		return
	}
	qr := qrow(auAn)
	if qr == nil || qr.F(qState) != "up" || qr.F(qAudit) != "audit="+auLn {
		return // 안 뜬 줄·빠진 줄은 닫을 터미널이 없다(대기열 줄 정리는 aCleanup)
	}
	qm, qa := qr.F(qMach), qr.F(qAddr)
	n := 0
	var rest []string
	for _, f := range strings.Split(dash(auAfl), ",") {
		if strings.HasPrefix(f, "aclose=") {
			n = atoi10(f[7:])
		} else if f != "" && f != "-" {
			rest = append(rest, f)
		}
	}
	done := false
	if auOK(qm) {
		switch alive(qa) {
		case "done", "idle":
			done, _ = aCloseTerm(auAn, qa)
		}
	}
	if n++; done || n > lim {
		rest = append(rest, "aclosed")
	} else {
		rest = append(rest, "aclose="+strconv.Itoa(n))
	}
	auAfl = strings.Join(rest, ",")
	aupd(auAid, cv{atFlags, auAfl})
}

// auditCleanupBusyMax: 끝난 감사 차수의 터미널이 턴 끝(done·idle)이 아닌 상태(working·blocked 등)로 이 시간을 넘기면
// 지휘에 「정리 필요」를 한 번 넘기고 대기열 줄을 뺀다(2026-12-04: 배경 셸 무한 루프로 20시간 넘게 working에 걸린 끝난 감사가
// 알림도 줄 빼기도 없이 기계 자리를 계속 쥐었다).
const auditCleanupBusyMax = 15 * 60

// aCleanupBusyHandover: 끝난 감사 차수의 터미널이 턴 끝이 아닐 때 — 처음 본 시각을 차수 16칸 cwait=<초>에 남기고
// auditCleanupBusyMax 동안은 턴 끝을 기다린다. 넘기면 직전 hc get으로 다시 본다:
//   - 조회 오류·name 없음(모름) → false(다음 바퀴)
//   - 이미 끝남·다른 이름이 씀 → 알림 없이 true(대기열 줄 뺌)
//   - 방금 턴 끝(done·idle)이 됨 → false(다음 바퀴에 aCloseTerm이 스스로 닫는다)
//   - 여전히 일하는 중 → 지휘에 「정리 필요」 한 번 넘기고 성공이면 true
func aCleanupBusyHandover(cn, qa, st string) bool {
	fl := auAfl
	if r := arow(auAid); r != nil {
		fl = r.F(atFlags)
	}
	now := nowUnix()
	cw := int64(atoi10(flagVal(fl, "cwait")))
	if cw <= 0 {
		auAfl = flagPut(fl, "cwait", strconv.FormatInt(now, 10))
		aupd(auAid, cv{atFlags, auAfl})
		return false
	}
	if now-cw < auditCleanupBusyMax {
		return false
	}
	t, found, err := hcGet(qa)
	if err != nil {
		return false
	}
	if !found || t.State == "finished" {
		fmt.Println("감사 터미널 이미 끝남 " + qa + " (" + cn + ") — 정리 알림 없이 줄을 뺀다")
		return true
	}
	if _, ok := t.Raw["name"]; !ok || t.Created <= 0 {
		return false
	}
	if orDash(t.Name) != cn {
		fmt.Println("감사 터미널 이미 끝남 " + qa + " (" + cn + ") — 정리 알림 없이 줄을 뺀다")
		return true
	}
	if turnEnd(t.Status) {
		return false
	}
	if t.Status != "" {
		st = t.Status
	}
	if st == "" || st == "-" {
		st = "일하는 중"
	}
	msg := fmt.Sprintf("감사 터미널 %s 정리 필요(%s, 차수 %s %s, %s %d분째) — 정리할 때 이름과 차수를 다시 확인한다", qa, cn, auAid, auAst, st, (now-cw)/60)
	return aesc(auLn, qown(auLn), msg, "hf:"+auAid+":cleanup") == 0
}
