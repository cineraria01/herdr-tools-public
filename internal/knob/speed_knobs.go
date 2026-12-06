package knob

// 속도 개선 손잡이(2026-12-06 사용자 요청 「기능을 변경해서라도 빠르게만 된다면 다하고 싶은대」):
// 틱 주기 단축(watch_every), 감사 차단 기준(audit_block)·이어 쓰기(audit_carry_fix), PR 자동 리뷰 중복 방지(pr_human_skip_auto),
// --no-early에서 쌓아 띄움 허용(stack_over_no_early), 워커 검증 증명 재사용(merger_trust_worker_verify).
func init() {
	Defs = append(Defs,
		Def{Name: "watch_every", Tool: "hc-fill", Default: "60", Min: 5, Max: 3600, Unit: "초", Desc: "hc-fill watch 바퀴 주기 덮어쓰기(설정 시 launchd --every보다 앞선다 — 기본 60)"},
		Def{Name: "audit_block", Tool: "hc-fill", Default: "med", Enum: []string{"med", "high"}, Proj: true, Desc: "자동 감사 착지 차단 기준 — med(높음·중간 차단, 기본) · high(높음만 차단, 중간은 낮음처럼 후속으로 넘김)"},
		Def{Name: "audit_carry_fix", Tool: "hc-fill", Default: "always", Enum: []string{"always", "same"}, Desc: "판정 전달 전 새 완료에 앞 fix 이어 쓰기 — always(기존, 늘 이어 씀) · same(코드가 안 바뀐 경우만 이어 쓰고, 코드가 바뀌면 새 감사)"},
		Def{Name: "pr_human_skip_auto", Tool: "hc-fill", Default: "0", Enum: []string{"0", "1"}, Desc: "1이면 자동 감사가 켜진 레인의 PR에서 외부 자동 리뷰 형식(리뷰(헤드 …)) 댓글을 사람 리뷰로 중복 전달하지 않음"},
		Def{Name: "stack_over_no_early", Tool: "hc-fill", Default: "0", Enum: []string{"0", "1"}, Desc: "1이면 --no-early는 선행 완료 전 준비(먼저 띄움)만 끄고, 선행 완료·제출 뒤 쌓아 띄움(stack)은 허용(--no-stack만 쌓아 띄움 끔)"},
		Def{Name: "merger_trust_worker_verify", Tool: "hc-merger", Default: "1", Enum: []string{"0", "1"}, Remote: true, Desc: "1이면 워커가 깨끗한 트리에서 통과한 검증 증명(refs/herdr/verified/<트리>)을 병합기가 그대로 재사용해 중복 검증을 건너뜀(0이면 끔)"},
		Def{Name: "deploy_auto_catchup", Tool: "hc-fill", Default: "0", Enum: []string{"0", "1"}, Desc: "1이면 배포 기록상 밀린 기계가 deploy_grace분 넘게 남을 때 hc-fill이 자동으로 herdr-sync를 돌려 복구(실패·충돌은 15분 쿨다운)"},
	)
}
