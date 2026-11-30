package opsstate

// 받기 상태(ht-machine-out, 2026-12-01 — 손잡이 pause@<기계>, hc-fill machine --pause·--out·--resume, docs/hc-fill/load-steer.md 「받기 상태」).
// Machine 칸: Accept(아래 낱말, 대기열 밖 기계는 빈 글) · AcceptUntil(기한 유닉스 초, 0 = 계속) · AcceptFrom(「실행 중 조정」·「설정 파일」,
// 받는 중의 기본이면 빈 글) · OutPending(뺌인데 병합기 검증 목록 표식에 아직 안 닿음 — 올리기 전·실패, 다음 바퀴에 다시)

// 받기 상태 낱말(Machine.Accept)
const (
	AcceptOn    = "받는 중"
	AcceptDrain = "이번 일까지만" // 새 레인을 안 받음(떠 있는 레인·그 감사는 그대로)
	AcceptOut   = "뺌"       // 새 레인에 더해 병합 검증·착지 실행도 안 받음(도는 것은 그대로)
)

// AcceptWord: 손잡이 pause@ 값 → 받기 상태 낱말(0·모름 = 받는 중)
func AcceptWord(level int) string {
	switch level {
	case 1:
		return AcceptDrain
	case 2:
		return AcceptOut
	}
	return AcceptOn
}
