package main

// 다음에 움직일 쪽(ht-stage-who-acts, 2026-12-03 사용자 「또 막힘 문제」 — 같은 지적 세 번째): 단계 글 「막힘」 하나가 사람 할 일·지휘 판단·
// 레인 고치는 중·기다림 넷에 쓰였다. 사람은 「막힘」을 「내가 뭘 해야 하나」로 읽는데 실제 사람 몫은 그 가운데 하나다. 막힘·지휘로 넘김 줄의
// 단계 글은 여기 한 곳(stWho — stStep이 부른다)에서 정하고 status·ls·상태 한 장·웹·advise가 그 글을 쓴다. 「막힘」 낱말은 사람 할 일·지휘
// 판단에만(머리 stBlk). 기다림은 레인 보고 「기다림」(stStep)이 따로 낸다

import (
	"strings"

	"herdr-tools/internal/events"
)

// stBlk: 막힘 단계 글 머리 — 「막힘(사람 할 일): 」·「막힘(지휘 판단): 」. 손댈 것(opsstate advise)이 이 머리로 lane-escalated를 낸다
const stBlk = "막힘("

// stWho <재료> <까닭>: 막힘 보고·지휘로 넘김 줄의 다음에 움직일 쪽.
//
//	사람 표지(events.HumanMark)가 든 막힘 · 지휘가 사람 표지 note로 넘김     → 막힘(사람 할 일)        kHuman
//	지휘·자동 다시 맞춤이 답했고 레인이 움직임(working·답 뒤 커밋)           → 레인 고치는 중(<답> HH:MM)  kWork
//	답했는데 레인이 쉼                                                → 막힘(지휘 판단): <답> 뒤 안 움직임  kBlocked
//	그 밖                                                            → 막힘(지휘 판단): <까닭>      kBlocked
func stWho(in stIn, why string) (string, string) {
	human := strings.HasPrefix(strings.TrimSpace(why), events.HumanMark) // 막힘 글이 표지로 시작할 때만(docs/hc-fill/queue.md)
	if human {
		why = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(why), events.HumanMark+":"))
	}
	switch {
	case in.Ans.Human:
		return "막힘(사람 할 일): 지휘가 넘김(" + in.Ans.At.Local().Format("15:04") + ") — " + why, kHuman
	case in.Ans.moving(in.Live):
		return "레인 고치는 중(" + in.Ans.text() + ")", kWork
	case in.Ans.Who != "" && (in.Live == "idle" || in.Live == "done"):
		return "막힘(지휘 판단): " + in.Ans.text() + " 뒤 레인이 아직 안 움직임 — " + why, kBlocked
	case human:
		return "막힘(사람 할 일): " + why, kHuman
	}
	return "막힘(지휘 판단): " + why, kBlocked
}

// stCoordAud <감사 비고>: 감사가 지휘에 넘긴 줄(상한·판정 못 읽음·완료 sha 없음 — anote 「지휘로 넘김」)
func stCoordAud(aud string) bool { return strings.HasPrefix(aud, "지휘로 넘김") }

// text: 답 한 구절 「지휘 답 HH:MM」·「제출 충돌 풀이 HH:MM」·「자동 다시 맞춤 <낱말> HH:MM」. 답 시각은 이 기계 시계(last.tsv 시각과 같은
// 꼴). 상태 한 장은 단계 글에 이것이 있으면 단계 나이를 답부터 센다
func (b laneMove) text() string {
	w := b.Who
	switch b.Who {
	case lmCoord:
		w = "지휘 답"
	case lmAsub:
		w = "제출 충돌 풀이"
	}
	return w + " " + b.At.Local().Format("15:04")
}

// tellRecord <대기열 줄> <글>: hc-fill tell이 레인에 보낸 글을 지휘 답으로 남긴다(note와 같은 coord-notes.md 머리 줄) — 단계 글이 답을
// 알게(ht-history-notes: 감사 상한 뒤 지휘가 tell로 답해 레인이 고치는데 「지휘로 넘김」이 남았다). 다음 감사도 {coord_notes}로 본다
func tellRecord(r Row, text string) bool { return coordNoteAdd(r.F(qMach), r.F(qName), text) }
