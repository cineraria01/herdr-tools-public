// reportaudit.go: 감사 레인의 report 판정 관문(ht-group-lead-hardening C-2). 감사 보고서 맨 끝 기계 읽기 목록(「```hc-findings」)이
// 판정 줄의 「높음 n·중간 n·낮음 n」과 맞을 때만 판정 사건을 쓴다 — 결함 장부(hc-history)는 그 목록만 믿으니, 목록이 없거나 수가 다른
// 보고서는 사람 글 머리를 짐작해 읽다 못 읽거나 잘못 셌다(결함 a5a8c34d). 꼴의 정의는 internal/findings 한 곳
package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"herdr-tools/internal/findings"
)

// auditGateReport: 관문이 볼 보고 파일 — 올리는 보고(auditPublish)와 같은 audit-<글의 차수 ID>.md가 있으면 그것, 글의 토큰이 40자 sha
// (실제 감사 틀의 옛 꼴 「감사 완료 <sha> 높음 n·…」)이거나 그 ID의 파일이 없으면 레인 이름 audit-<레인 접미>.md(감사 atprtzs L10 —
// sha를 ID로 읽어 없는 파일을 보고 통과시켰다). hc-fill 감사 레인은 audit-<ID>라 둘이 같다
func auditGateReport(lane, msg string) string {
	byLane := auditReportPath(strings.TrimPrefix(lane, "audit-"))
	aid, ok := auditMsgID(msg)
	if !ok || len(aid) == 40 && onlyChars(aid, "0123456789abcdefABCDEF") {
		return byLane
	}
	p := auditReportPath(aid)
	if _, err := os.Stat(p); os.IsNotExist(err) {
		return byLane
	}
	return p
}

// auditGate: 상태가 판정이고 레인이 audit-로 시작하고 글에 판정 수(hc-fill이 받는 꼴)가 있으면 보고서를 검사한다.
// 보고서 = HC_AUDIT_REPORT(있으면), 없으면 이 기계 ~/.local/share/hc-fill/reports/audit-<글의 차수 ID>.md(auditReportPath — 감사 틀의
// {report}이자 판정이 원격에 올리는 그 파일, ID가 sha이거나 그 파일이 없으면 레인 이름 — auditGateReport).
// 0 통과(검사 밖·보고서 없음·맞음), 2 거절(사건을 쓰지 않는다 — 기대와 실제를 errw에). HC_AUDIT_REPORT를 적었는데 없으면 거절
func auditGate(st, lane, msg string, errw io.Writer) int {
	if st != "판정" || !strings.HasPrefix(lane, "audit-") {
		return 0
	}
	want, ok := findings.MsgVerdict(msg)
	if !ok {
		return 0 // 판정 수가 없는 글은 hc-fill도 판정으로 받지 않는다
	}
	p, named := os.Getenv("HC_AUDIT_REPORT"), true
	if p == "" {
		p, named = auditGateReport(lane, msg), false
	}
	b, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) && !named {
			return 0 // 보고서를 쓰지 않은 감사(손·단위 시험) — 지금 동작
		}
		fmt.Fprintf(errw, "hc-lane report: 감사 보고서 %s 를 못 읽었다(%v) — 판정 사건을 적지 않았다. 보고서를 쓰고 같은 줄을 다시 부른다\n", p, err)
		return 2
	}
	if err := findings.Check(string(b), want); err != nil {
		fmt.Fprintf(errw, "hc-lane report: 감사 보고서 %s 의 기계 읽기 목록이 판정과 맞지 않는다 — 기대: %s / 실제 hc-findings: %v\n"+
			"  보고서 맨 끝에 %s 울타리(줄마다 %s, 지적이 없으면 빈 울타리, 줄 수 = 판정 수)를 고치고 같은 줄을 다시 부른다 — 판정 사건을 적지 않았다\n",
			p, want, err, findings.Fence, findings.LineForm)
		return 2
	}
	return 0
}
