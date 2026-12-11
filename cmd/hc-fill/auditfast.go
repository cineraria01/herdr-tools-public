package main

// 감사 속도 개선 도우미(2026-12-06):
// - audit_block=high: 높음(High)만 착지 차단, 중간(Medium)은 낮음처럼 후속(lowsTick·결함 장부)으로 넘김
// - audit_carry_fix=same: 판정 전달 전 새 커밋의 코드가 이미 바뀌었으면 옛 fix를 덮어씌우지 않고 새 감사로
// - pr_human_skip_auto=1: 자동 감사가 켜진 레인에서 외부 PR 자동 리뷰 형식(리뷰(헤드 …)) 댓글을 사람 리뷰로 중복 전달하지 않음

import (
	"strconv"
	"strings"
)

// auditBlockHigh <프로젝트>: 높음만 차단하는 모드인가(audit_block@<프로젝트> 우선, 없으면 audit_block).
// 중간 지적을 후속(lowsTick)으로 회수할 수 있는 프로젝트(lowsOn)에만 적용한다 — 후속이 꺼져 있으면 기본(med)처럼 중간에서 막는다.
func auditBlockHigh(proj string) bool {
	if !lowsOn(proj) {
		return false
	}
	v := conf("audit_block@" + proj)
	if v == "" {
		v = conf("audit_block")
	}
	return v == "high"
}

// auditPassed <프로젝트> <높음> <중간>: 통과 판정 조건
func auditPassed(proj, h, md string) bool {
	if auditBlockHigh(proj) {
		return strings.Trim(h, "0") == ""
	}
	return strings.Trim(h+md, "0") == ""
}

// auditFollowupFlag: 통과 차수에 남길 후속 플래그(audit_block=high이면 중간+낮음을 함께 lows=에 싣고 meds= 표시)
func auditFollowupFlag(proj, afl, md, lw string) string {
	mn, ln := atoi10(md), atoi10(lw)
	if auditBlockHigh(proj) {
		if mn+ln > 0 {
			afl = addFlag(afl, "lows="+strconv.Itoa(mn+ln))
			if mn > 0 {
				afl = addFlag(afl, "meds="+strconv.Itoa(mn))
			}
		}
		return afl
	}
	if ln > 0 {
		afl = addFlag(afl, "lows="+strconv.Itoa(ln))
	}
	return afl
}

// auditCarryFixSame: fix 이어 쓰기를 레인 몫이 같을 때만 할지
func auditCarryFixSame() bool { return conf("audit_carry_fix") == "same" }

// prHumanSkipAuto <레인> <댓글 본문>: 자동 감사 레인에서 외부 PR 자동 리뷰 형식 댓글을 건너뛸지
func prHumanSkipAuto(lane, body string) bool {
	if conf("pr_human_skip_auto") != "1" {
		return false
	}
	q := qrow(lane)
	if q == nil || q.F(qAudit) != "auto" {
		return false
	}
	s := strings.TrimSpace(body)
	if strings.HasPrefix(s, "리뷰(헤드 ") {
		return true
	}
	return strings.HasPrefix(strings.ToLower(s), "review(head ")
}
