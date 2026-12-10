package main

// 띄우기 연속 실패 백오프(2026-12-09 ht-group-lead-hardening C-3 — 확정 실패(hc-lane 「git fetch 실패」 같은 종료 1)는 바퀴(1분)마다
// 기계마다 다시 띄워 같은 실패를 수십 번 되풀이했고, 알림은 launch_fail_warn 30분 뒤 한 번뿐이었다). docs/hc-fill/launch-check.md 「연속 실패 백오프」.
// 기록 launch-fail.tsv 한 줄 = 레인 연속횟수 마지막실패(초) 다음시도(초) 마지막사유 줄ID 처음실패(초) 알림(사건 키, 아직이면 -).
// 셈: place 한 판이 아무 데도 못 띄웠고(주소 없음) 그 판에 확정 실패(launch 1 — 앞 실행 폴더를 쥔 쪽 있어 넘김 heldHC는 빼고)가 있고
// 띄웠을 수 있는 결과(0·3 미확정·5·6)와 입력 거절(4)이 없을 때만 +1. 거절은 거절 멈춤(reject.go)이, 미확정·미룸은 지금처럼 일시 실패(rejFail)가 본다.
// 1·2·3번째 뒤 2·4·8분은 그 레인을 띄우지 않고, 4번째에 주인 지휘에 막힘 한 번(hf:<레인>:launch-fail:<처음 시각>) 뒤 자동 재시도를 멈춘다.
// 지우는 길: 띄움(주소를 받음)·retry·edit(launchFree — 알린 막힘은 :up 한 번)·rm. 다시 넣은 줄(새 줄 ID)은 옛 기록에 묶이지 않는다

import (
	"fmt"
	"strconv"
	"time"
)

// launch-fail.tsv 칸
const (
	lfLane  = 1 // 레인
	lfCount = 2 // 연속 확정 실패 수
	lfLast  = 3 // 마지막 실패(유닉스 초)
	lfNext  = 4 // 다음 시도(유닉스 초) — 이보다 앞 바퀴는 띄우지 않음
	lfWhy   = 5 // 마지막 까닭
	lfRID   = 6 // 대기열 줄 ID
	lfFirst = 7 // 처음 실패(유닉스 초) — 막힘 사건 키
	lfTold  = 8 // 알린 막힘 사건 키(아직이면 -)
)

// lfStop: 이 번째 연속 확정 실패에서 막힘 한 번 뒤 자동 재시도를 멈춘다(그 앞은 2·4·8분 쉼)
const lfStop = 4

// lfRound: place 한 판에서 본 띄우기 결과 — 확정 실패가 있었나 · 세지 않을 결과(띄웠을 수 있음 0·3·5·6, 입력 거절 4 — 거절 멈춤이 본다)가
// 있었나 · 마지막 확정 실패 까닭
type lfRound struct {
	conf, skip bool
	why        string
}

// LFR: 이번 place 판의 lfRound(place가 판 머리에서 비운다) · LFHELD: 이번 launch가 앞 실행 폴더를 쥔 쪽 때문에 넘겼다(heldHC — 1을 돌려주지만 실패 아님)
var (
	LFR    lfRound
	LFHELD bool
)

func lfPath() string { return DATA + "/launch-fail.tsv" }

// lfGapHook: 시험 자리(평소 nil) — 기록을 읽은 뒤·쓰기 전 틈에서 다른 프로세스의 retry(lfDrop·rejDrop — reject.go rejUpdate·rejTell도 이 자리를 쓴다)가 끼는 차례를 만든다
var lfGapHook func()

// lfObserve <launch 결과>: place가 launch마다 부른다
func lfObserve(lr int) {
	switch {
	case lr == 1 && !LFHELD:
		LFR.conf, LFR.why = true, LFWHY
	case lr == 0 || lr == 3 || lr == 4 || lr == 5 || lr == 6:
		LFR.skip = true
	}
}

// tsvEditQ <파일> <줄ID 칸> <이름> <남길 줄> <더할 줄|nil>: 대기열 잠금 안에서 기록 파일을 고쳐 쓴다 — keep이 거짓인 줄은 지우고 add를
// 덧붙인다. 대기열에 없는 줄 ID의 기록은 함께 거둔다(reject.tsv·launch-fail.tsv). 0 됨 · 그 밖은 못 씀
func tsvEditQ(path string, ridCol int, label string, keep func(Row) bool, add Row) int {
	rc := 1
	if w := withQ(func() {
		live := map[string]bool{}
		for _, q := range qRows() {
			live[q.F(qRID)] = true
		}
		var out []Row
		for _, r := range readRows(path) {
			if live[r.F(ridCol)] && keep(r) {
				out = append(out, r)
			}
		}
		if add != nil {
			out = append(out, add)
		}
		if err := writeAtomic(path, rowsText(out)); err != nil {
			say("경고: %s을 쓰지 못함: %v", label, err)
			return
		}
		rc = 0
	}); w != 0 {
		return w
	}
	return rc
}

// lfRow <레인> <줄ID>: 그 기록(없으면 nil)
func lfRow(lane, rid string) Row {
	for _, r := range readRows(lfPath()) {
		if r.F(lfLane) == lane && r.F(lfRID) == rid {
			return r
		}
	}
	return nil
}

// lfPut: 그 레인 기록을 r로 바꾼다(레인마다 한 줄)
func lfPut(r Row) int {
	return tsvEditQ(lfPath(), lfRID, "띄우기 연속 실패 기록", func(x Row) bool { return x.F(lfLane) != r.F(lfLane) }, r)
}

// lfUpdate <레인> <줄ID> <고칠 일>: 대기열 잠금 하나 안에서 그 기록(없으면 nil)을 읽어 upd가 준 줄로 바꿔 쓴다(nil이면 쓰지 않음) —
// 읽은 뒤·쓰기 전에 retry(lfDrop)가 끼어 지운 기록을 되살리지 않게(결함 41400eea8912). 쓴 줄(안 썼으면 nil)과 0 됨 · 그 밖은 못 씀
func lfUpdate(lane, rid string, upd func(Row) Row) (nr Row, rc int) {
	if w := withQ(func() {
		cur := lfRow(lane, rid)
		if lfGapHook != nil {
			lfGapHook()
		}
		if nr = upd(cur); nr != nil {
			rc = lfPut(nr) // 이미 쥔 잠금 안 — withQ가 그대로 부른다
		}
	}); w != 0 {
		return nil, w
	}
	if rc != 0 {
		return nil, rc
	}
	return nr, 0
}

// lfHeld <레인> <주인> <되돌릴곳>: 이 줄(RID)을 이번 바퀴에 띄우지 않을 까닭(쉼 창 안·멈춤), 아니면 빈 값. 멈춘 줄은 못 알린 막힘을 다시 알린다
func lfHeld(lane, owner, reply string) string {
	r := lfRow(lane, RID)
	if r == nil {
		return ""
	}
	n := int(num(r.F(lfCount)))
	if n >= lfStop {
		lfTell(r, rejOwner(owner, reply))
		return fmt.Sprintf("멈춤 %s: 띄우기 연속 실패 %d회 — 자동 재시도 멈춤(까닭을 고친 뒤 hc-fill retry %s 또는 hc-fill edit %s, 마지막: %s)", lane, n, lane, lane, r.F(lfWhy))
	}
	if left := int64(num(r.F(lfNext))) - time.Now().Unix(); left > 0 {
		return fmt.Sprintf("안 띄움 %s: 띄우기 연속 실패 백오프 (%d회, 남은 %d분)", lane, n, (left+59)/60)
	}
	return ""
}

// lfFail <레인> <주인> <되돌릴곳> <까닭>: 확정 실패 한 판을 센다 — 1·2·3번째는 2·4·8분 쉼, lfStop번째는 막힘 한 번 뒤 멈춤
func lfFail(lane, owner, reply, why string) {
	if dry {
		return
	}
	if why == "" {
		why = "까닭은 hc-fill 바퀴 출력에"
	}
	// 읽기·셈·쓰기를 한 잠금 안에서 — 그 사이에 retry가 지운 기록을 n+1로 되살리지 않는다
	n, wait := 1, int64(0)
	r, rc := lfUpdate(lane, RID, func(old Row) Row {
		now := time.Now().Unix()
		first, told := strconv.FormatInt(now, 10), "-"
		if old != nil {
			n, first, told = int(num(old.F(lfCount)))+1, old.F(lfFirst), old.F(lfTold)
		}
		wait = int64(2<<(min(n, lfStop-1)-1)) * 60 // 1·2·3번째 → 2·4·8분
		return Row{lane, strconv.Itoa(n), strconv.FormatInt(now, 10), strconv.FormatInt(now+wait, 10), runeCut(flat1(why), 200), RID, first, told}
	})
	if rc != 0 {
		return
	}
	if n >= lfStop {
		say("멈춤 %s: 띄우기 연속 실패 %d회 — 자동 재시도 멈춤, 주인 지휘에 알림", lane, n)
		lfTell(r, rejOwner(owner, reply))
		return
	}
	say("백오프 %s: 띄우기 연속 실패 %d회 — %d분 뒤 다시", lane, n, wait/60)
}

// lfTell: 아직 안 알린 멈춘 기록이면 막힘을 알리고 키를 적는다(넘기기 실패면 다음 바퀴에 같은 키로 다시). 키는 잠금 안에서 그 줄이
// 아직 있고 처음 시각이 같을 때만 적는다 — 알리는 사이 retry가 지운 기록을 되살리지 않는다
func lfTell(r Row, owner string) {
	if r.F(lfTold) != "-" {
		return
	}
	lane := r.F(lfLane)
	key := "hf:" + lane + ":launch-fail:" + r.F(lfFirst)
	msg := fmt.Sprintf("%s 띄우기가 연속 %s번 확정 실패 — 마지막 %s. 자동 재시도를 멈췄다: 까닭을 고친 뒤 hc-fill retry %s(또는 줄을 고치는 hc-fill edit %s), 빼려면 hc-fill rm %s",
		lane, r.F(lfCount), r.F(lfWhy), lane, lane, lane)
	if aesc(lane, owner, msg, key) != 0 || dry {
		return
	}
	if lfGapHook != nil { // 알린 뒤·잠금 잡기 전 틈
		lfGapHook()
	}
	lfUpdate(lane, r.F(lfRID), func(cur Row) Row {
		if cur == nil || cur.F(lfFirst) != r.F(lfFirst) || cur.F(lfTold) != "-" {
			return nil
		}
		return cur.Set(lfTold, key)
	})
}

// lfDrop <레인> <어떻게>: 그 레인 기록을 지운다 — 알린 막힘이면 풀림(:up) 한 번. 지운 수(0 없음 · -1 못 씀)
func lfDrop(lane, how string) int {
	var old Row
	for _, r := range readRows(lfPath()) {
		if r.F(lfLane) == lane {
			old = r
		}
	}
	if old == nil {
		return 0
	}
	if tsvEditQ(lfPath(), lfRID, "띄우기 연속 실패 기록", func(x Row) bool { return x.F(lfLane) != lane }, nil) != 0 {
		return -1
	}
	if q := qrow(lane); q != nil {
		escUp(lane, old.F(lfTold), rejOwner(q.F(qOwner), q.F(qReply)), "띄우기 연속 실패 풀림 — "+how)
	}
	return 1
}

// lfForget <레인>: rm이 대기열 잠금 안에서 그 레인 기록을 지운다(줄이 빠져 이을 일 없음 — 풀림 사건 없음)
func lfForget(lane string) {
	for _, r := range readRows(lfPath()) {
		if r.F(lfLane) == lane {
			tsvEditQ(lfPath(), lfRID, "띄우기 연속 실패 기록", func(x Row) bool { return x.F(lfLane) != lane }, nil)
			return
		}
	}
}

// escUp <레인> <알린 막힘 키|-> <주인|-> <글>: 알린 막힘이 풀렸다 — 같은 열쇠 + :up 중간 한 번(못 적으면 그 레인의 뒤 보고가 풀림 노릇)
func escUp(lane, key, owner, msg string) {
	if key == "-" || key == "" || dry {
		return
	}
	ao := owner
	if ao == "-" {
		ao = ""
	}
	if hcLaneReport("중간", lane+" "+msg, lane, ao, key+":up") != 0 {
		say("경고 %s: 막힘 풀림 사건을 못 적음(그 레인의 뒤 보고가 풀림 노릇)", lane)
	}
}

// placeEnd <레인> <주인> <되돌릴곳> <띄움(주소 받음)> <일시 실패>: place 한 판의 끝 — 띄웠으면 일시 실패·백오프 기록을 지우고, 못 띄웠으면
// 일시 실패(rejFail)를 세고 확정 실패 판이면 백오프(lfFail)를 센다
func placeEnd(lane, owner, reply string, ok, failed bool) {
	switch {
	case ok:
		rejOK(lane)
		if !dry && lfRow(lane, RID) != nil {
			lfDrop(lane, "띄웠다")
		}
		return
	case failed:
		rejFail(lane, LFWHY, owner, reply)
	}
	if LFR.conf && !LFR.skip {
		lfFail(lane, owner, reply, LFR.why)
	}
}

// launchFree <레인>: 지휘가 줄을 고쳤다(edit) — 띄우기 거절 멈춤·연속 실패 백오프를 풀어 다음 바퀴에 다시 띄운다
func launchFree(name string) {
	if rejDrop(name, rejFreed) > 0 {
		say("다시 시도 %s — 띄우기 거절 멈춤을 풀었다", name)
	}
	if lfDrop(name, "지휘가 줄을 고쳤다(edit) — 다음 바퀴에 다시 띄운다") > 0 {
		say("다시 시도 %s — 띄우기 연속 실패 백오프를 풀었다", name)
	}
}
