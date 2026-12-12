package main

// 반송 한 건의 상태 기계(ht-bounce-state, 2026-12-01 사용자 결정 「구조 다시 짜기」 — 반송 한 건의 상태가 장부 줄·대기열 줄의 칸·터미널에
// 흩어져 있고 한 바퀴의 여러 걸음이 저마다 그 일부를 읽고 정해, 고칠 때마다 다른 자리가 터졌다: 재감사 H3 → 감사 atpbvjo·atpbxti·atpc11q →
// 운영 12-01 04:02 「주인 없이 닫힘」). 11-30 승인 원칙 「반송 한 건에 주인 하나」를 「상태 하나·전이 한 곳」으로 지킨다(docs/hc-fill/bounce.md):
//   - 상태는 장부 reland.tsv의 그 반송 줄들을 접어 읽은 것 하나(bnLedger — 옛 꼴 줄의 뜻도 여기 한 곳).
//   - 전이는 표 bnTable 하나(상태 × 사건 → 다음 상태 + 할 일). 바퀴(relandTick)가 사실을 모아(bnSee — 읽기만) 반송마다 사건 하나를 고르고 bnStep으로
//     한 번 옮긴 뒤 조치(bnApply)한다. 띄우기가 줄을 새 실행에 묶는 사건(bindRun → bounceBound)도 같은 표로 옮긴다.
//   - 다른 걸음(띄우기 bounceHold·takeover, 받은편지 회신 inbBounce, 화면·끝 칸 stBounce, 쓰기 소유 bounceOver, 멈춤 stall)은 그 상태만 읽는다.
//   - 받는 쪽은 한 곳(bnReceive, 2026-12-01 사용자 결정 「규칙 하나로 한 바퀴 더 — 받는 쪽 한 곳」): 병합기 반송 사건은 처음 본 바퀴에 판정과
//     무관하게 장부에 「옴」을 먼저 적고, 그 뒤 모든 판정은 장부 줄에서 한다 — 사건 창(EV)은 새 반송이 왔다를 알아보는 데만 쓴다.

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"
)

// bnSt: 반송 한 건의 상태
type bnSt string

const (
	bsNone     bnSt = "없음"    // 장부에 아직 없음(이 바퀴에 반송 사건이 옴)
	bsCame     bnSt = "옴"     // 장부에 받아 적음(사건 글·참조와 함께) — 주인을 아직 안 정함
	bsAssigned bnSt = "맡김"    // 원래 실행에 맡김 — 주인 = 그 실행
	bsAwait    bnSt = "띄움 대기" // 같은 이름 다시 띄우기로 정함 — 주인 없음(다음 띄우기가 정한다)
	bsFixing   bnSt = "고치는 중" // 다시 띄우거나 이어 띄운 실행(또는 이어받기 줄)이 주인
	bsResub    bnSt = "다시 냄"  // 그 레인이 새 제출을 냄 — 병합기 결과를 기다림
	bsClosed   bnSt = "닫힘"    // 착지·그만둠·지움·넘어섬 가운데 하나(까닭과 함께)
)

var bnSts = []bnSt{bsNone, bsCame, bsAssigned, bsAwait, bsFixing, bsResub, bsClosed}

// 닫힘 넷
const (
	bcLand  = "착지"  // 그 이름(들)이 반송 뒤 착지했거나 반송 커밋이 이미 기본 가지에
	bcQuit  = "그만둠" // 주인이 다시 내지 않고 끝남·상한 — 지휘 판단(알림 한 번)
	bcDrop  = "지움"  // 줄을 뺌·바꿈·다시 넣음, 반송 참조 없음 — hc-fill이 손대지 않는다
	bcSuper = "넘어섬" // 이 반송 뒤에 낸 같은 레인의 다른 제출이 또 반송됨(뒤 반송이 이어 감)
)

// bnEvent: 바퀴가 모은 사실에서 고른 사건(반송마다 바퀴에 하나)
type bnEvent string

const (
	bvArrive     bnEvent = "반송 옴"
	bvPick       bnEvent = "고름" // 받아 적은 반송의 주인 고르기(장부의 사건 글로)
	bvUnknown    bnEvent = "못 읽음"
	bvLanded     bnEvent = "착지"
	bvSuper      bnEvent = "다시 반송"
	bvSuperOther bnEvent = "꼴 밖 다시 반송" // 뒤 반송이 hc-fill이 받지 않는 꼴(bnAccepts 거짓 — 주인 지휘가 정한다)
	bvRowGone    bnEvent = "줄 지움"
	bvNoRef      bnEvent = "참조 모름" // 사건 글에 반송 참조가 없고(잘림) 원격 refs/merge-failed/*-<레인>에도 없음
	bvRowEdit    bnEvent = "줄 고침"
	bvResub      bnEvent = "다시 냄"
	bvBound      bnEvent = "주인 묶임"
	bvLaunchFail bnEvent = "띄움 실패"
	bvWork       bnEvent = "일함"
	bvIdle       bnEvent = "쉼"
	bvBlock      bnEvent = "막힘"
	bvGone       bnEvent = "닫힘"
)

var bnEvents = []bnEvent{bvArrive, bvPick, bvUnknown, bvLanded, bvSuper, bvSuperOther, bvRowGone, bvNoRef, bvRowEdit, bvResub, bvBound, bvLaunchFail, bvWork, bvIdle, bvBlock, bvGone}

// bnDo: 전이의 할 일
type bnDo int

const (
	bdKeep     bnDo = iota // 그대로(장부에 안 적음)
	bdTake                 // 받아 적기 — 장부 「옴」(받는 쪽 한 곳 bnReceive)
	bdIntake               // 받아 적은 반송의 주인 고르기(relandOne)
	bdWait                 // 맡김 그대로 + 주인 지휘에 「기다림」 한 번
	bdRelaunch             // 띄움 대기로 — 절·줄 반송됨 대기, 다른 이름 주인에 거둠 한 줄
	bdQuit                 // 닫힘 그만둠 — 주인 지휘에 막힘 한 번, 반송됨 대기 줄은 끝난 줄로
	bdLand                 // 닫힘 착지 — 장부 끝, 반송됨 대기 줄은 끝난 줄로, 살아 있는 실행에 「끝」 한 번
	bdSuper                // 닫힘 넘어섬 — 장부만(줄은 뒤 반송이 다룬다)
	bdSuperEnd             // 닫힘 넘어섬(꼴 밖) — 장부 「넘어섬 꼴 밖 <뒤 반송>」, 반송됨 대기 줄은 끝난 줄로(뒤 반송을 맡을 이가 hc-fill이 아니다)
	bdDrop                 // 닫힘 지움 — 장부만
	bdResub                // 다시 냄 — 장부만
	bdOwner                // 주인 바꿈 — 장부 「주인 <주소>」(이어받기 줄이면 「넣음 <줄>」)
	bdRemark               // 띄움 대기 그대로 — 줄의 14칸을 반송됨으로 되돌림
)

// bnCell: 표 한 칸 — 다음 상태·할 일, 문서 글(다음 상태로 시작)·그것을 보이는 시험
type bnCell struct {
	Next  bnSt
	Do    bnDo
	Text  string
	Tests []string
}

func bnC(next bnSt, do bnDo, text string, tests ...string) bnCell {
	return bnCell{Next: next, Do: do, Text: text, Tests: tests}
}

// bnTable: 상태 × 사건(없는 칸 = 「—」, 그 상태에서 일어나지 않는 사건). docs/hc-fill/bounce.md 「상태 × 사건」 표와 글자까지 같다(TestBounceStateTable)
var bnTable = map[bnSt]map[bnEvent]bnCell{
	bsNone: {
		bvArrive: bnC(bsCame, bdTake, "옴 — 판정 없이 장부에 먼저 적음(사건 글·보낸 병합기·받는 지휘·열쇠, 참조는 글에서 · 글에 없으면 원격에서 레인 이름으로 · 그래도 없으면 참조 모름)", "TestBsReceiveFirst", "TestBsCutRef"),
	},
	bsCame: {
		bvPick: bnC(bsCame, bdIntake, "주인 고르기(장부의 사건 글로) — 참조 없음·줄 없음·줄 바뀜·접수 앞 반송이면 닫힘 지움, 그 레인의 다른 제출이 병합기에 있으면 다시 냄, 이미 main이면 닫힘 착지, 이어받기 줄이 가리키면 고치는 중(그 줄), 상한이면 닫힘 그만둠, 원래 실행이 살아 있으면 맡김, 살아 있는지·원격·큐를 모르면 옴 그대로, 아니면 띄움 대기",
			"TestRelandTick", "TestBounceSkip", "TestRelandLiveLane", "TestBsSelfLanding", "TestBounceTakerRowOwns", "TestBsBeforeAccept", "TestCapWhileBouncedWaitHolds", "TestRelandFindStrict", "TestBsIntakeOwnerUnknown"),
		bvUnknown:    bnC(bsCame, bdKeep, "옴 그대로 — 장부에 남아 다음 바퀴에(사건 창 밖으로 밀려도)", "TestBsCutRef", "TestBsIntakeWindowLost"),
		bvSuper:      bnC(bsClosed, bdSuper, "닫힘 넘어섬 — 뒤 반송(참조 모름이면 원격에서 찾은 참조의 반송)이 이어 간다", "TestBsCameSuper", "TestBsCutRef"),
		bvSuperOther: bnC(bsClosed, bdSuperEnd, "닫힘 넘어섬(꼴 밖)", "TestBsCameSuper"),
		bvRowGone:    bnC(bsClosed, bdDrop, "닫힘 지움 — 참조 모름인데 그 줄이 빠짐·다시 넣음·바뀜·끝남", "TestBsCutRef"),
		bvNoRef:      bnC(bsClosed, bdQuit, "닫힘 그만둠 — 지휘에 막힘 한 번(참조 모름)", "TestBsCutRef"),
	},
	bsAssigned: {
		bvUnknown:    bnC(bsAssigned, bdKeep, "맡김 그대로", "TestPendEventsUnknownNoJudge", "TestBsUnknownNoStep", "TestBsOwnerUnknownHolds"),
		bvLanded:     bnC(bsClosed, bdLand, "닫힘 착지", "TestBsLanded"),
		bvSuper:      bnC(bsClosed, bdSuper, "닫힘 넘어섬", "TestBsSuperseded"),
		bvSuperOther: bnC(bsClosed, bdSuperEnd, "닫힘 넘어섬(꼴 밖)", "TestBsSuperOtherForm"),
		bvRowGone:    bnC(bsClosed, bdDrop, "닫힘 지움", "TestBsRowGone", "TestBsRefGone"),
		bvResub:      bnC(bsResub, bdResub, "다시 냄", "TestOwnerScene12", "TestBsMergerBlockNotResub", "TestBsRequeueKeepsResub"),
		bvBound:      bnC(bsAssigned, bdOwner, "맡김 — 주인 = 묶인 실행", "TestPendRevivedSeesCurrentRun"),
		bvWork:       bnC(bsAssigned, bdWait, "맡김 — 기다림 알림 한 번", "TestOwnerTimeoutIdleReports", "TestPendRenamedSubmitOrigAlive"),
		bvIdle:       bnC(bsAwait, bdRelaunch, "띄움 대기 — 다른 이름 주인에 거둠 한 줄", "TestOwnerTimeoutUnknownAndOldSent", "TestPendRevivedIdleTakenOver"),
		bvBlock:      bnC(bsClosed, bdQuit, "닫힘 그만둠 — 지휘에 막힘 한 번", "TestOwnerTimeoutIdleReports"),
		bvGone:       bnC(bsAwait, bdRelaunch, "띄움 대기", "TestTimeoutRelaunchThenBind"),
	},
	bsAwait: {
		bvUnknown:    bnC(bsAwait, bdKeep, "띄움 대기 그대로", "TestBsUnknownNoStep"),
		bvLanded:     bnC(bsClosed, bdLand, "닫힘 착지 — 줄을 끝난 줄로", "TestBsLanded"),
		bvSuper:      bnC(bsClosed, bdSuper, "닫힘 넘어섬 — 줄은 뒤 반송이 다룬다", "TestBsSuperseded", "TestBouncedOverLastHanded"),
		bvSuperOther: bnC(bsClosed, bdSuperEnd, "닫힘 넘어섬(꼴 밖) — 줄을 끝난 줄로", "TestBsSuperOtherForm"),
		bvRowGone:    bnC(bsClosed, bdDrop, "닫힘 지움", "TestBsRowGone"),
		bvRowEdit:    bnC(bsAwait, bdRemark, "띄움 대기 — 14칸을 반송됨으로 되돌림", "TestBsRowEdit"),
		bvResub:      bnC(bsResub, bdResub, "다시 냄 — 띄우지 않음", "TestBsResubWhileAwait"),
		bvBound:      bnC(bsFixing, bdOwner, "고치는 중 — 주인 = 묶인 실행(이어받기 줄이면 그 줄, 반송됨 대기 줄은 끝난 줄로)", "TestTimeoutRelaunchThenBind", "TestBsOldLedgerFirstRun", "TestBsTakerAfter"),
		bvLaunchFail: bnC(bsAwait, bdKeep, "띄움 대기 그대로 — 거절 알림은 띄우기 몫", "TestBsLaunchFailStays"),
	},
	bsFixing: {
		bvUnknown:    bnC(bsFixing, bdKeep, "고치는 중 그대로", "TestBsUnknownNoStep", "TestBsOwnerUnknownHolds"),
		bvLanded:     bnC(bsClosed, bdLand, "닫힘 착지", "TestBsLanded"),
		bvSuper:      bnC(bsClosed, bdSuper, "닫힘 넘어섬", "TestBsSuperseded", "TestBsTakerBounced"),
		bvSuperOther: bnC(bsClosed, bdSuperEnd, "닫힘 넘어섬(꼴 밖)", "TestBsSuperOtherForm"),
		bvRowGone:    bnC(bsClosed, bdDrop, "닫힘 지움", "TestBsRowGone"),
		bvResub:      bnC(bsResub, bdResub, "다시 냄", "TestBsFixingLife"),
		bvBound:      bnC(bsFixing, bdOwner, "고치는 중 — 주인 = 묶인 실행", "TestBsFixingLife"),
		bvWork:       bnC(bsFixing, bdKeep, "고치는 중 그대로", "TestBounceQuitOwnerGaveUp"),
		bvIdle:       bnC(bsFixing, bdKeep, "고치는 중 그대로 — 멈춤 알림은 멈춤 판정 몫", "TestBounceQuitOwnerGaveUp"),
		bvBlock:      bnC(bsClosed, bdQuit, "닫힘 그만둠 — 지휘에 막힘 한 번", "TestBounceQuitOwnerGaveUp", "TestInboxRelaunchGivesUp"),
		bvGone:       bnC(bsClosed, bdQuit, "닫힘 그만둠 — 지휘에 막힘 한 번", "TestBounceQuitOwnerGaveUp"),
	},
	bsResub: {
		bvUnknown:    bnC(bsResub, bdKeep, "다시 냄 그대로", "TestBsUnknownNoStep", "TestBsRequeueKeepsResub"),
		bvLanded:     bnC(bsClosed, bdLand, "닫힘 착지", "TestOwnerScene12", "TestBsLanded", "TestBsRequeueKeepsResub"),
		bvSuper:      bnC(bsClosed, bdSuper, "닫힘 넘어섬", "TestBsSuperseded"),
		bvSuperOther: bnC(bsClosed, bdSuperEnd, "닫힘 넘어섬(꼴 밖) — 반송됨 대기 줄을 끝난 줄로", "TestBsResubBouncedOtherForm", "TestBsSuperOtherForm"),
		bvRowGone:    bnC(bsClosed, bdDrop, "닫힘 지움 — 줄을 뺐을 때만(반송 참조가 없어도 다시 넣은 제출은 병합기 결과로 닫힌다)", "TestBsRowGone", "TestBsRequeueKeepsResub"),
		bvBound:      bnC(bsResub, bdKeep, "다시 냄 그대로", "TestBsFixingLife"),
	},
	bsClosed: {},
}

// bnStep <상태> <사건>: 표 한 칸 — 거짓이면 「—」(일어나지 않는 사건, 그대로)
func bnStep(st bnSt, ev bnEvent) (bnCell, bool) {
	x, ok := bnTable[st][ev]
	return x, ok
}

// bnRec: 장부의 반송 하나 — 그 반송 줄들(알림 줄 빼고)을 차례로 접은 상태
type bnRec struct {
	N, Lane, Base string
	Sec           int64    // 큐 이름 앞 초 — 반송된 제출을 낸 때(줄 접수·실행 시작과 견준다)
	At            string   // 그 반송의 첫 장부 줄 시각(UTC) — 반송 사건이 이 바퀴 사건에 없을 때 반송 시각 대신
	What, Arg     string   // 마지막 장부 줄의 결과·그 칸(옛 판과 같은 글 — 화면 글·옛 읽는 곳)
	LastAt        string   // 마지막 결과 줄 시각(UTC)
	Names         []string // 착지를 볼 이름: 레인 + 이어받기 줄(넣음)
	St            bnSt
	Owner         string // 맡김·고치는 중의 주인: 실행 주소, OwnerRow면 이어받기 줄 이름
	OwnerRow      bool
	OwnerAt       string // 주인이 정해진 시각
	AssignAt      string // 맡김: 보낸 시각 — 기다림 시간(reland_wait)과 맡긴 뒤 보고를 여기서 잰다(이어 띄움으로 주인이 바뀌어도 그대로)
	Prev          string // 띄움 대기: 앞 주인(거둔 실행 — 띄우기의 takeover가 마지막 보고를 가리지 않고 닫는다)
	Waited        bool   // 맡김의 기다림 알림을 이미 보냄
	Close, Why    string // 닫힘의 넷 가운데 하나와 그 까닭
	Cmd           string // 장부에 적힌 주인 지휘(알림을 받는 이 — 줄의 주인 지휘가 먼저, bnCmd)
	Counted       bool   // 자동 다시 맞춤 횟수에 셈(맡김·다시 띄움·이어받기)
	RowEnd        bool   // 닫힘 넘어섬이 꼴 밖(줄을 끝냄 — endsRow)
	Relaunched    bool   // 이 반송으로 줄을 반송됨 대기로 돌림(다시 띄움) — 절에 반송 참조가 없을 때 그 줄이 이 반송의 것인지(bnRowOf)
	// 받아 적은 반송 사건(장부 「옴」 줄 — 옛 꼴 장부엔 없음): 보낸 병합기 주소·사건 글·결과 열쇠, 참조를 어디서 얻었나. 이 반송의 판정은 이것만 읽는다
	EvFrom, Msg, EvKey string
	NoRef              bool // 참조 모름 — 이름은 <사건 초>-<레인>(진짜 큐 이름이 아니다)
}

// rlRef: 장부 「옴」 줄의 10칸 — 반송 참조를 얻은 곳(글·원격·모름)
const rlRef = 10

// open: 아직 닫히지 않은 반송(장부에 있음)
func (b bnRec) open() bool { return b.St != "" && b.St != bsNone && b.St != bsClosed }

// over: 닫힘 착지(끝남 — 쓰기 소유를 풀고 줄을 끝난 줄로)
func (b bnRec) over() bool { return b.St == bsClosed && b.Close == bcLand }

// endsRow: 줄을 끝내는 닫힘 — 착지·그만둠·꼴 밖 넘어섬(그 반송의 반송됨 대기 줄은 끝난 줄로, 끊긴 바퀴면 bounceEndTick이 잇는다).
// 지움(줄이 이미 바뀜)·넘어섬(뒤 반송이 줄을 다룬다)은 아니다
func (b bnRec) endsRow() bool {
	return b.St == bsClosed && (b.Close == bcLand || b.Close == bcQuit || b.Close == bcSuper && b.RowEnd)
}

// bnSuperOther: 장부 「넘어섬」 칸의 머리 — 뒤 반송이 hc-fill이 받지 않는 꼴(줄을 끝내는 넘어섬)
const bnSuperOther = "꼴 밖 "

// bnFold <반송> <장부 줄>: 장부 줄 하나를 상태에 접는다 — 옛 판 꼴 줄의 뜻도 여기(문서 「장부 줄의 뜻」 표). 닫힌 뒤의 열린 줄은 무시하고, 닫힘 줄은
// 마지막 것이 까닭(옛 판은 상한 뒤 끝을 적기도 했다)
func bnFold(b *bnRec, r Row) {
	w, a := r.F(rlWhat), r.F(rlArg)
	if w == "알림" {
		return
	}
	if b.Cmd == "" && dash(r.F(rlOwner)) != "-" {
		b.Cmd = r.F(rlOwner)
	}
	closeAs := func(kind, why string) { b.St, b.Close, b.Why = bsClosed, kind, why }
	if b.St == bsClosed && !inlist(w, "끝,이미 main,그만둠,넘김,상한,없음,줄 없음,줄 바뀜,지움,넘어섬,착지 중") {
		return // 무시하는 줄은 What·Arg·LastAt도 덮지 않는다 — 닫힌 반송을 「고치는 중」으로 읽혔다(ht-audit-fix-1212 I2)
	}
	b.What, b.Arg, b.LastAt = w, a, r.F(rlAt)
	switch w {
	case "옴": // 받아 적음 — 첫 줄일 때만(그 뒤의 옴은 같은 반송을 두 번 받은 것, 뜻 없음)
		if b.St == bsNone {
			b.St, b.EvFrom, b.Msg, b.EvKey, b.NoRef = bsCame, a, r.F(rlMsg), r.F(rlKey), r.F(rlRef) == "모름"
		}
	case "보냄":
		b.St, b.Owner, b.OwnerRow, b.OwnerAt, b.AssignAt, b.Counted = bsAssigned, a, false, r.F(rlAt), r.F(rlAt), true
	case "기다림":
		b.Waited = true
	case "다시 띄움":
		if b.Owner != "" && !b.OwnerRow {
			b.Prev = b.Owner
		}
		b.St, b.Owner, b.OwnerRow, b.Counted, b.Relaunched = bsAwait, "", false, true, true
	case "주인":
		if b.St != bsAssigned {
			b.St = bsFixing
		}
		b.Owner, b.OwnerRow, b.OwnerAt = a, false, r.F(rlAt)
	case "넣음": // 옛 판 -reland 줄·지휘가 넣은 이어받기 줄 — 그 줄이 주인
		b.St, b.Owner, b.OwnerRow, b.OwnerAt, b.Counted = bsFixing, a, true, r.F(rlAt), true
		if a != "" && a != "-" && !has(b.Names, a) {
			b.Names = append(b.Names, a)
		}
	case "다시 냄":
		b.St = bsResub
	case "끝":
		closeAs(bcLand, a)
	case "이미 main":
		closeAs(bcLand, "이미 main")
	case "그만둠":
		closeAs(bcQuit, a)
	case "넘김": // 옛 판: 맡긴 실행이 막힘을 보고하고 쉼
		closeAs(bcQuit, "맡긴 실행("+a+")이 막힘을 보고하고 쉼")
	case "상한":
		closeAs(bcQuit, "자동 다시 맞춤 횟수 넘음 — 지휘 판단")
	case "없음":
		closeAs(bcDrop, "반송 참조가 원격에 없음")
	case "줄 없음", "줄 바뀜":
		closeAs(bcDrop, w)
	case "지움":
		closeAs(bcDrop, a)
	case "넘어섬":
		closeAs(bcSuper, a)
		b.RowEnd = strings.HasPrefix(a, bnSuperOther)
	case "착지 중": // 옛 판: 그 레인의 새 제출이 병합기에서 착지 중이라 손대지 않음(닫음) — 그 뜻 그대로
		closeAs(bcSuper, "옛 판 착지 중")
	}
}

// bnLedger <장부 줄>: 반송마다 접은 상태(장부 차례)
func bnLedger(rows []Row) []bnRec {
	var out []bnRec
	at := map[string]int{}
	for _, r := range rows {
		n := r.F(rlFailed)
		sec, _, _ := strings.Cut(n, "-")
		if n == "" || n == "#since" || !isDigits(sec) {
			continue
		}
		i, ok := at[n]
		if !ok {
			i, at[n] = len(out), len(out)
			out = append(out, bnRec{N: n, Lane: r.F(rlLane), Base: r.F(rlBase), Sec: int64(num(sec)), At: r.F(rlAt), Names: []string{r.F(rlLane)}, St: bsNone})
		}
		bnFold(&out[i], r)
	}
	return out
}

// bnNow: 지금 장부 파일의 반송들(바퀴 밖에서 읽는 걸음 — 같은 바퀴에 띄우기가 적은 주인도 보인다)
func bnNow() []bnRec { return bnLedger(readRows(DATA + "/reland.tsv")) }

// bnLast <반송들> <레인> <초>: 그 레인의 그 초(줄 접수·실행 시작) 뒤 가장 늦은 반송(큐 이름 초) — 없으면 거짓
func bnLast(bs []bnRec, lane string, since int64) (bnRec, bool) {
	var l bnRec
	ok := false
	for _, b := range bs {
		if b.NoRef && b.St == bsClosed && b.Close == bcSuper { // 참조 모름으로 받았다가 참조를 찾아 넘긴 것 — 이름 초가 사건 시각이라 더 늦어 보인다
			continue
		}
		if b.Lane == lane && b.Sec >= since && (!ok || b.Sec >= l.Sec) {
			l, ok = b, true
		}
	}
	return l, ok
}

// rowSince <대기열 줄>: 접수 초(모르면 0)
func rowSince(q Row) int64 {
	if q == nil {
		return 0
	}
	if s, ok := sinceOf(q); ok {
		return int64(num(s))
	}
	return 0
}

// bnFor <레인>: 그 레인 줄 접수 뒤 마지막 반송(지금 장부)
func bnFor(lane string) (bnRec, bool) { return bnLast(bnNow(), lane, rowSince(qrow(lane))) }

// bnOf <큐 이름>: 장부의 그 반송
func bnOf(bs []bnRec, n string) (bnRec, bool) {
	for _, b := range bs {
		if b.N == n {
			return b, true
		}
	}
	return bnRec{}, false
}

var bnSecRe = regexp.MustCompile(`refs/merge-failed/([0-9]+-[a-z0-9_-]+) `)

// bnSecRef <레인>: 반송 절이 옮겨 갈 반송(큐 이름) — 절이 없거나 반송 절이 아니면(다시 쌓기 절) ""
func bnSecRef(lane string) string {
	if m := bnSecRe.FindStringSubmatch(bounceSec(lane)); m != nil {
		return m[1]
	}
	return ""
}

// bnRowOf <반송들> <레인>: 그 레인의 반송됨 대기 줄이 기다리는 반송 — 절의 반송 참조, 절에 참조가 없으면(적기 전 끊긴 바퀴) 줄 접수 뒤 마지막
// 반송이 그 줄을 돌렸을 때(장부 다시 띄움) 그 반송. 다시 쌓기 절(장부에 다시 띄움 없음)은 없음
func bnRowOf(bs []bnRec, lane string) (bnRec, bool) {
	if sn := bnSecRef(lane); sn != "" {
		return bnOf(bs, sn)
	}
	// 절이 있는데 반송 절이 아니면(다시 쌓기 절 — 감사 atpc9ga 중간 1: 앞 반송이 열린 채 다시 쌓기가 돌린 줄을 그 반송으로 묶었다) 반송의 줄이 아니다
	if s := bounceSec(lane); s != "" && !strings.HasPrefix(strings.TrimSpace(s), "## 반송") {
		return bnRec{}, false
	}
	if b, ok := bnLast(bs, lane, rowSince(qrow(lane))); ok && b.Relaunched {
		return b, true
	}
	return bnRec{}, false
}

// bnCmd <반송>: 알림을 받는 주인 지휘 하나 — 그 레인 대기열 줄의 주인 지휘, 줄이 없거나 비었으면 장부에 적힌 것(반송 사건의 받는 지휘)
func bnCmd(b bnRec) string {
	if q := qrow(b.Lane); q != nil && dash(q.F(qOwner)) != "-" {
		return q.F(qOwner)
	}
	return b.Cmd
}

// bnRevoked <레인> <주소>: 그 주소가 띄움 대기 반송의 앞 주인(hc-fill이 거둔 실행)인가 — 띄우기의 takeover가 마지막 보고를 가리지 않고 닫는다
func bnRevoked(lane, addr string) bool {
	b, ok := bnFor(lane)
	return ok && b.St == bsAwait && b.Prev != "" && b.Prev == addr
}

// bnStText: 화면 글 — 상태(닫힘이면 까닭)
func bnStText(b bnRec) string {
	if b.St == bsClosed {
		return "닫힘 " + b.Close + "(" + b.Why + ")"
	}
	return string(b.St)
}

// bounceBound <레인> <앞 주소> <새 주소>: 줄이 새 실행에 묶였다(bindRun — 띄움·이어 띄움·채택) — 그 레인의 열린 반송에 「주인 묶임」. 띄움 대기는
// 늘, 맡김·고치는 중은 주인이 그 줄의 앞 실행일 때만(이름 바꿔 낸 고침 실행에 맡긴 반송은 줄의 이어 띄움이 주인을 바꾸지 않는다)
func bounceBound(lane, old, addr string) {
	b, ok := bnFor(lane)
	if dry || !ok || !b.open() || addr == "" || addr == "-" || b.Owner == addr {
		return
	}
	if b.St != bsAwait && (b.OwnerRow || b.Owner != old) {
		return
	}
	x, ok := bnStep(b.St, bvBound)
	if !ok || x.Do != bdOwner {
		return
	}
	if err := appendLine(DATA+"/reland.tsv", strings.Join([]string{b.N, lane, b.Base, "주인", addr, utcnow()}, "\t")); err != nil {
		fmt.Fprintf(os.Stderr, "hc-fill: 반송 주인을 장부에 못 씀(%s %s): %v\n", lane, addr, err)
		return
	}
	say("반송 %s: %s → %s (주인 %s, refs/merge-failed/%s)", lane, b.St, x.Next, addr, b.N)
}

// bnWaitOver <반송>: 맡김의 기다림 시간(reland_wait분)이 지났나 — 보낸 시각을 못 읽으면 지났다
func bnWaitOver(b bnRec) bool {
	t, err := time.Parse("2006-01-02T15:04:05Z", b.AssignAt)
	return err != nil || time.Since(t) >= time.Duration(relandWait())*time.Minute
}
