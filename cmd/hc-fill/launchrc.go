package main

// 띄우기 결과 가르기: hc-lane 종료 코드의 뜻(launch가 이 값만 본다 — docs/hc-lane/launch.md 「실패 종류」)과, 띄운 실행을 대기열 줄에
// 묶지 못했을 때의 알림(launch2.go에서 옮김 — 2026-12-03 ht-rm-mid-launch, 600줄 한도)

import (
	"fmt"
	"strings"
)

// heldHC: hc-lane 띄우기 앞 정리(leftClean)가 그 폴더를 쥔 쪽에 막혀 아무것도 안 만들고 끝남 — 다음 기계로(cmd/hc-lane rcHeld).
// 옛 hc-fill은 이 값을 미확정으로 읽어 그 기계를 다시 본다(안전 쪽)
const heldHC = 75

// launchUnsure: hc-lane 띄우기의 실패 종료 가운데 발사가 나갔을 수 있는 것(참). 확정 실패는 hc run 전의 거절·실패
// (종료 1·2·10, 못 띄움 127)뿐이고, hc-lane이 hc run 뒤 결과를 모른다고 한 1(「hc run 결과를 확인하지 못했다」)·바깥 상한(「결과 모름」)·
// 갑작스런 끝(panic·신호·그 밖의 종료)은 미확정이다
func launchUnsure(rc int, out string) bool {
	switch rc {
	case 1, 2, 10, 127:
	default:
		return true
	}
	return strings.Contains(out, "hc run 결과를 확인하지 못했다") || strings.Contains(out, "결과 모름") || strings.Contains(out, "panic:")
}

// offQueueTell <레인> <기계> <주소> <주인> <되돌릴곳> <qset 종료>: 띄운 실행을 대기열 줄에 묶지 못했다 — 그 실행은 대기열 밖에서 돌아
// 감사도 PR 거울도 없다. 로그 한 줄만 남기던 것을 그 줄 주인 지휘에 막힘 사건으로 한 번(키 = 줄 ID·주소 — 같은 실행으로 두 번 나가지
// 않는다). 2026-12-02 web-updates-0138-label이 이 꼴로 79분 뒤 감사 없이 착지했다(ht-rm-mid-launch)
func offQueueTell(lane, m, addr, owner, reply string, qc int) {
	why := "띄우는 동안 대기열 줄이 빠지거나 다시 들어왔다"
	if qc != 1 {
		why = fmt.Sprintf("대기열 줄을 고치지 못했다(종료 %d)", qc)
	}
	msg := fmt.Sprintf("%s 띄운 실행 %s(@%s)을 대기열 줄에 묶지 못함 — %s. 이 실행은 대기열 밖 — 감사·PR 거울 없음, "+
		"착지시키려면 hc-fill add로 다시 넣거나 그 터미널을 닫는다", lane, addr, m, why)
	if aesc(lane, rejOwner(owner, reply), msg, "hf:offq:"+lane+":"+RID+":"+addr) != 0 {
		say("경고 %s: 대기열 밖 실행 %s 을 주인에게 알리지 못함", lane, addr)
	}
}
