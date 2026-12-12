package main

// 「고쳐라」 판정을 가져간 뒤(ht-fix-taken-idle — 레인이 fix 판정을 수거하고 그대로 쉬어 done_stall분 뒤 「완료 뒤 멈춤」에서야 알았다):
// 수거(taken)된 fix 차수의 레인이 고치고 있는가를 wake_every분마다 한 번 묻고, 멈춤이면 같은 깨우기 길로 다시 깨우고, 수거 뒤 ack_max분을
// 넘기면 깨우기를 멈추고 주인 지휘에 한 번(16칸 fixidle — stallTick은 그 커밋으로 「완료 뒤 멈춤」을 또 내지 않는다). docs/hc-fill/audit.md 「수거 뒤」

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/rest"
)

// auTaken <표시 시각>: 수거로 닫으며 수거 시각을 16칸 tk=<초>로 남긴다(옛 줄엔 없다 — 그 줄은 수거 뒤를 보지 않는다). 시각은 판정을 전한
// 마지막 깨움(14칸, 없으면 지금) — 이 바퀴가 수거를 알아채기 전에 레인이 적은 막힘·중간도 「수거 뒤 새 보고」로 세게(감사 atp8obo 중간).
// 분은 조금 일찍 셈. 레인이 표시를 만든 시각은 따로 seen=(auSeen — 새 차수 문)
func auTaken(at string) {
	tk := nowUnix()
	if w := int64(atoi10(auAlw)); isDigits(auAlw) && w > 0 && w <= tk {
		tk = w
	}
	auAfl = auSeen(addFlag(auAfl, "tk="+strconv.FormatInt(tk, 10)), at)
	aupd(auAid, cv{atState, "taken"}, cv{atFlags, auAfl})
}

// auSeen <표시> <표시 시각>: 레인이 수거 표시를 만든 때(표시 둘째 칸, 레인 기계 UTC — 사건 시각과 같은 시계)를 16칸 seen=<초>로. 못 읽으면
// 그대로 — seen=이 없는 줄은 새 차수 문이 가리지 않는다(auditcarry.go aBeforeSeen·auUnaudited는 seen=만 본다)
func auSeen(fl, at string) string {
	t, err := time.Parse("2006-01-02T15:04:05Z", at)
	if err != nil || t.Unix() <= 0 {
		return fl
	}
	return flagPut(fl, "seen", strconv.FormatInt(t.Unix(), 10))
}

// aEnded: 끝난 차수 — 수거된 fix면 수거 뒤를 보고, 감사 줄을 정리한다
func aEnded() {
	if auAst == "taken" && auAv == "fix" {
		aFixIdle()
	}
	aCleanup()
}

// flagVal <표시> <키>: 16칸의 <키>=<값>(없으면 "")
func flagVal(afl, k string) string {
	for _, x := range words(afl) {
		if v, ok := strings.CutPrefix(x, k+"="); ok {
			return v
		}
	}
	return ""
}

// flagPut <표시> <키> <값>: <키>= 를 하나만 두고 바꾼다
func flagPut(afl, k, v string) string {
	var fl []string
	for _, x := range words(afl) {
		if x != "-" && !strings.HasPrefix(x, k+"=") {
			fl = append(fl, x)
		}
	}
	return strings.Join(append(fl, k+"="+v), ",")
}

// aFixIdle: 고치는 중 = (다) 수거 뒤 그 실행의 새 보고(완료·막힘·중간·주차 — 그 뒤로 다시 보지 않음, 16칸 fixgo) · (가) 턴 중이거나 쉼 판정 활동 ·
// (나) 작업 트리(HEAD·바뀐 것)가 지난 확인과 다름. 셋 다 아니고 쉼이면 멈춤, 못 읽으면 모름(이 바퀴 아무것도 안 함). 확인은 수거·지난 확인·지난
// 다시 깨움 가운데 늦은 것에서 wake_every분 뒤에만 한다(16칸 fq=<초>/<지난 작업 트리> — 처음은 감사한 커밋·깨끗함)
func aFixIdle() {
	tk := int64(atoi10(flagVal(auAfl, "tk")))
	if tk == 0 || inlist("fixgo", auAfl) || inlist("fixidle", auAfl) || dry || !auOK(auAm) {
		return
	}
	since := time.Unix(tk, 0).UTC().Format("2006-01-02T15:04:05Z")
	for _, s := range []string{"완료", "막힘", "중간", "주차", "기다림"} {
		if evF(runlast(auLn, auPa, auPrun, s), evTime) >= since {
			aupd(auAid, cv{atFlags, addFlag(auAfl, "fixgo")})
			return
		}
	}
	fqs, fp, _ := strings.Cut(flagVal(auAfl, "fq"), "/")
	woke := int64(atoi10(auAlw))
	now, last := nowUnix(), max(tk, int64(atoi10(fqs)), woke)
	if now-last < int64(WAKE*60) || !lalive(auPa, auLn) {
		return
	}
	switch alive(auPa) {
	case "working":
		aupd(auAid, cv{atFlags, flagPut(auAfl, "fq", strconv.FormatInt(now, 10)+"/"+fp)})
		return
	case "done", "idle":
	default: // 질문 창(blocked)·오류·모름 — 보내지 않는다
		return
	}
	switch p := pget(auPa); {
	case p == pUnknown:
		return
	case p == pDone || PRUN != auPrun: // 다른 실행·끝남은 deadTick·새 차수가 본다 — 이 차수는 다시 묻지 않는다
		aupd(auAid, cv{atFlags, addFlag(auAfl, "fixgo")})
		return
	}
	switch v := rest.Ask(restRun, auPa, LOCAL); v.State {
	case rest.Busy:
		aupd(auAid, cv{atFlags, flagPut(auAfl, "fq", strconv.FormatInt(now, 10)+"/"+fp)})
		return
	case rest.Unknown:
		fmt.Println("수거 뒤 확인 미룸 " + auLn + " (판정 " + auAid + "): " + rest.Why(v))
		return
	}
	h, dirty, ok := auLaneTree()
	if !ok {
		fmt.Println("수거 뒤 확인 미룸 " + auLn + " (판정 " + auAid + "): 작업 트리를 못 읽었다")
		return
	}
	cur := head(h, 12)
	if dirty {
		cur += "*"
	}
	if fp == "" {
		fp = head(auSha, 12)
	}
	if cur != fp {
		aupd(auAid, cv{atFlags, flagPut(auAfl, "fq", strconv.FormatInt(now, 10)+"/"+cur)})
		return
	}
	mins := (now - tk) / 60
	if woke > tk && mins >= int64(ACKMAX) { // 한 번은 다시 깨운 뒤에만(이미 쌓인 줄도 먼저 깨움)
		if aesc(auLn, qown(auLn), fmt.Sprintf("%s fix 판정을 가져간 뒤 멈춤 — %d분째 고침 없음 (%s, 판정 %s)", auLn, mins, auPa, auAid), "hf:"+auAid+":fixidle") == 0 {
			aupd(auAid, cv{atFlags, addFlag(auAfl, "fixidle")})
		}
		return
	}
	msg := "hc-fill: 판정 " + auAid + " 를 가져간 뒤 움직임이 없다 — 지적을 고치고 다시 완료 보고하라. 고칠 수 없으면 hc-lane report 막힘 - \"<까닭>\" 으로"
	if h != auSha {
		msg = "hc-fill: 판정 " + auAid + " 를 가져간 뒤 새 커밋 " + head(h, 8) + " 이 있는데 보고가 없다 — 완료 또는 막힘을 보고하라(hc-lane report 완료 HEAD \"<한 줄>\" · hc-lane report 막힘 - \"<까닭>\")"
	}
	if !auSend(auPa, msg+". 일부러 기다리는 중이면 hc-lane report 중간 으로 까닭과 언제까지를 적으면 된다") {
		fmt.Println("다시 깨우기 실패 " + auLn + " " + auPa + " — 다음 간격에")
		if mins >= int64(ACKMAX) { // 보내기가 이어 실패하면 woke가 안 늘어 위 알림 문이 영영 안 열린다(ht-audit-fix-1212 F4) — 못 깨운 채 ack_max분이면 알린다
			if aesc(auLn, qown(auLn), fmt.Sprintf("%s fix 판정을 가져간 뒤 멈춤 — %d분째 고침 없음, 다시 깨우기도 보내지 못함 (%s, 판정 %s)", auLn, mins, auPa, auAid), "hf:"+auAid+":fixidle") == 0 {
				aupd(auAid, cv{atFlags, addFlag(auAfl, "fixidle")})
				return
			}
		}
		aupd(auAid, cv{atFlags, flagPut(auAfl, "fq", strconv.FormatInt(now, 10)+"/"+cur)}) // 간격을 지킨다(바퀴마다 다시 묻지 않게)
		return
	}
	k := strconv.Itoa(atoi10(auAwk) + 1)
	aupd(auAid, cv{atWakes, k}, cv{atWoke, strconv.FormatInt(now, 10)})
	fmt.Printf("다시 깨움 %s %s — 판정 %s 가져간 뒤 %d분째 멈춤 (%s번째)\n", auLn, auPa, auAid, mins, k)
}
