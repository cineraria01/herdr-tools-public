package opsstate

// 레인의 정상 기다림 한 칸(Lane.Wait) — 대기열이 스스로 세워 둔 기다림이 무엇을 기다리나. 모으는 쪽 한 곳(hc-fill laneWait)이 정하고
// 「같은 단계 오래」(lane-long)와 hc-fill 「완료 뒤 멈춤」(done_stall)이 이 값만 본다 — 기다리는 대상(병합 줄·선행 레인·수거 뒤 확인)이
// 멈추면 그 대상의 항목이 본다. 새 정상 기다림은 여기 종류 하나와 laneWait 한 갈래로 더한다(멈춤 판정마다 빼는 목록을 따로 두지 않는다 —
// 2026-11-30 ht-stall-one-wait, 「완료 뒤 멈춤」 거짓 알림을 같은 자리에서 다섯 번 고친 뒤)

// Wait 종류: WaitMerge 병합 줄(병합기가 살아 있고 그 제출이 줄에 있거나 도는 묶음의 구성원) · WaitPred 선행 착지(선행이 아직 안 들어가
// 대기열이 감사 통과를 보류했고 그 선행 줄이 대기열에 있다 — On은 지금 선행 목록) · WaitFix 가져간 fix 판정을 고치는 중(대기열 「수거 뒤」
// 확인이 맡은 차수 — 고치지 않고 쉬면 그 확인이 다시 깨우고 「가져간 뒤 멈춤」을 한 번 낸다, On은 감사 차수 ID) · WaitVerify 검증 부하 관문에서
// 기다림(레인 터미널 꼬리표 verify_wait — On은 그 글 「검증 대기(부하 x/코어 — n분째)」, 조사 J-7: 관문 기다림을 「같은 단계에 90분」으로 알렸다)
const (
	WaitMerge  = "merge"
	WaitPred   = "pred"
	WaitFix    = "fix"
	WaitVerify = "verify"
)

type WaitOn struct {
	Kind string `json:"kind"`
	On   string `json:"on,omitempty"`
}
