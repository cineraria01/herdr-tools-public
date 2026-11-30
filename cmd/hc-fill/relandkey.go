package main

import (
	"fmt"
	"os"
	"strings"
)

// relandKey: 주인 알림 키 — 반송의 첫 결정(맡김 보냄·다시 띄움, 옛 판 넣음)은 up(반송 막힘 열쇠 + :up — relandUp)이 있으면 그것.
// 없으면(열쇠 없는 옛 반송·맡긴 뒤 시간이 넘은 다시 띄움) 보냄은 hf:reland:<큐 이름>:sent, 나머지는 hf:reland:<큐 이름>. 기다림은 늘 :wait
// (같은 반송의 뒤 알림이 앞 알림과 같은 키면 hc-lane report --key가 이미 있다고 보고 삼킨다 — 작업 중 발견해 함께 고침)
func relandKey(n, res, up string) string {
	switch {
	case res == "기다림":
		return "hf:reland:" + n + ":wait"
	case up != "" && up != "-":
		return up
	case res == "보냄":
		return "hf:reland:" + n + ":sent"
	}
	return "hf:reland:" + n
}

// relandUp: 반송 사건(병합기 fail()) 열쇠 + :up — hc-fill이 그 반송의 주인을 정했다는 풀림 열쇠(ht-reland-quiet: 한 문이 그 「충돌
// 반송」 막힘을 풀림으로, 맡김·다시 띄움 사건을 소식으로 읽는다 — docs/hc-lane/watch.md 「종류별 풀림」). 열쇠 없는 옛 반송은 빈 값
func relandUp(r Row) string {
	if k := r.F(evRKey); k != "" && k != "-" {
		return k + ":up"
	}
	return ""
}

// relandTell: 주인 지휘에 알림(중간) — 되면 장부에 「알림 <결과>」 줄, 안 되면 그대로 두어 다음 바퀴가 같은 키로 다시(R-19)
func relandTell(rf, n, lane, base, res, owner, msg, up string) {
	if hcLaneReport("중간", msg, lane, owner, relandKey(n, res, up)) != 0 {
		say("알림 실패(hc-lane report) — 다음 바퀴에 다시: %s", msg)
		return
	}
	if err := appendLine(rf, strings.Join([]string{n, lane, base, "알림", res, utcnow()}, "\t")); err != nil {
		fmt.Fprintf(os.Stderr, "hc-fill: %v\n", err)
	}
	say("%s", msg)
}
