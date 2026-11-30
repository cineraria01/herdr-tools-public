package mergerstate

// RequeueMark: 병합기 반송 사건 글에 붙는 다시 넣기 표시(ht-requeue-env, 2026-11-30). 반송 까닭이 제출 탓이 아닌 반송(검증 실패 —
// 거짓일 수 있음, 도구·환경 탓)에만 병합기가 붙이고(분류는 cmd/hc-merger result.go bounceCause 한 곳), hc-fill requeue는 그 반송의
// 막힘 사건에 이 표시가 있을 때만 다시 넣는다 — 반송 까닭 글을 다시 읽어 가르지 않는다.
func RequeueMark(lane string) string {
	return "주인 지휘가 hc-fill requeue " + lane + " --why <까닭>"
}
