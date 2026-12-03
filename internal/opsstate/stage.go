package opsstate

// 다음에 움직일 쪽(ht-stage-who-acts, 2026-12-03 사용자 「또 막힘 문제」): 단계 글은 hc-fill stWho 한 곳에서 「사람 할 일」·「지휘 판단」·
// 「레인 고치는 중」·「기다림」으로 갈린다. 여기는 그 가운데 손댈 것 쪽 둘 — 막힘 단계의 항목 글(escWhat)과, 운영 에이전트가 끝까지 보고
// 그대로 두기로 한 항목을 기다림으로 내리기(Holds). 06:50 운영 에이전트가 겹침 대기 셋을 「조치 없음」으로 판정했는데 상황판·advise가
// 계속 「주의 · 풀 수 있는 대기」로 사람에게 보였다

import (
	"regexp"
	"strings"
)

// KindHuman: 사람 할 일 단계 종류(Lane.Kind — 사용자만 풀 수 있는 막힘. 지휘 판단 막힘은 blocked)
const KindHuman = "human"

// HoldAct: 운영 에이전트가 「그대로 둠: <항목 열쇠> — <까닭>」으로 끝낸 항목의 일지 동작. 대상 = 항목 열쇠(단계 @n 포함), 까닭 = Why,
// 그때의 사정 = State(HoldSig)
const HoldAct = "그대로 둠"

// LvWait: 내린 항목의 상황판 등급(위험·주의·모름 아래 — 봐야 할 것 수에 들지 않는다)
const LvWait = "wait"

// HoldSig: 내림이 서 있는 사정 — 항목 글(레인·앞 레인·까닭)과 글에 없는 사정(Sig, 없으면 근거에서 숫자·나이를 뺀 글 — 단계 글·마지막
// 사건이 바뀌면 바뀐다). 단계 문턱을 넘으면 열쇠가, 앞 레인이 감사·병합으로 가면 Sig가 바뀌어 다시 올라간다
func (i Item) HoldSig() string {
	s := i.Sig
	if s == "" {
		s = holdNum.ReplaceAllString(i.Evidence, "")
	}
	return i.What + " · " + s
}

// holdNum: 근거 글에서 지나가는 숫자(나이 「1h05m」·「12m」, 자리 수, 시각)
var holdNum = regexp.MustCompile(`[0-9]+[hms]?`)

// Holds <항목들> <재료>: 일지(f.Acts, 시각 순)에서 항목 열쇠마다 마지막 그대로 둠이 지금 사정(HoldSig)과 같으면 Hold를 채운다
func Holds(items []Item, f Facts) []Item {
	for k := range items {
		for j := len(f.Acts) - 1; j >= 0; j-- {
			e := f.Acts[j]
			if e.Action != HoldAct || e.Target != items[k].Key {
				continue
			}
			if e.State == items[k].HoldSig() {
				items[k].Hold = "운영 판단 " + e.Time.Local().Format("15:04") + ": " + e.Why
			}
			break // 그 열쇠의 마지막 판정만
		}
	}
	return items
}

// escWhat: 막힘 단계 레인 항목 글 — 사람 할 일은 지휘가 사용자에게 전할 것, 그 밖은 지휘 판단
func escWhat(l Lane) string {
	if l.Kind == KindHuman {
		return "사람 할 일(지휘가 사용자에게 전함)"
	}
	return "막힌 레인(지휘로 넘어옴)"
}

// predKind: 앞 레인의 단계 종류(predStage와 같은 찾기), 모르면 「모름」
func predKind(s State, f Facts, a, proj string) string {
	if f.Pred == nil {
		for _, l := range s.Lanes {
			if l.Name == afterName(a) {
				return l.Kind
			}
		}
		return "모름"
	}
	if l, ok := f.Pred[PredKey(a, proj)]; ok {
		return l.Kind
	}
	return "대기열에 없음"
}

// holdText: 상황판 글 머리 — 「기다림(운영 판단 HH:MM: <까닭>)」
func holdText(it Item) string {
	if it.Hold == "" {
		return it.Summary()
	}
	return "기다림(" + it.Hold + ") — " + strings.TrimSpace(it.Summary())
}
