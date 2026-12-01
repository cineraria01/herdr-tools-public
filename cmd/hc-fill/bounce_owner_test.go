package main

// ht-bounce-one-owner C(2026-11-30, 사용자 결정 「주인 하나」): 반송 한 건을 고치는 실행은 hc-fill이 하나만 정한다 — 살아 있는 원래 실행에 맡김,
// 아니면 같은 이름·같은 줄 ID 다시 띄움. -reland 새 줄은 없다. 장면 번호는 지시문 「합격 기준」. 장면마다 「한 반송 ID에 동시에 떠 있는 고치는
// 실행은 0~1개」(fixers)와 -reland 줄 0(noReland)을 단언한다. 장면 4·6은 reland_test.go TestRelandTick, 장면 5의 일함·쉼은 reland_live_test.go
// TestRelandLiveLane, 장면 9의 옛 넣음 사슬은 TestRelandLongChain·bounce_end_test.go TestBounceEndRelandLands.

import (
	"os"
	"strings"
	"testing"
	"time"
)

// owLedger: 장부 줄에서 시각 칸을 뺀 꼴(바퀴 순서가 달라도 같은 장부인지 견준다)
func owLedger(t *testing.T) string {
	t.Helper()
	var o []string
	for _, r := range readRows(DATA + "/reland.tsv") {
		if r.F(rlFailed) == "#since" {
			continue
		}
		o = append(o, strings.Join([]string{r.F(rlFailed), r.F(rlLane), r.F(rlBase), r.F(rlWhat), r.F(rlArg), r.F(rlOwner), r.F(rlKey)}, "|"))
	}
	return strings.Join(o, "\n")
}

// 장면 1·2(사건 1·2): 자동 제출 뒤 clean이 작업 트리를 지움 → 쌓인 제출 충돌 반송. hc-fill 바퀴가 레인보다 먼저(작업 트리 없음)든 나중(레인이 병합기
// 알림을 보고 작업 트리를 다시 만듦)이든 원래 실행에 맡김 1번·새 줄 0이고 장부가 같다. 원래가 다시 내면 「다시 냄」, 착지하면 같은 바퀴에 장부 끝·쓰기
// 소유 풂(뒤 레인의 겹침 대기가 풀림), 스스로 다시 낸 실행에는 「끝」을 보내지 않는다
func TestOwnerScene12(t *testing.T) {
	var ledgers []string
	for _, wt := range []bool{false, true} {
		name := map[bool]string{false: "바퀴가-먼저-작업트리-없음", true: "레인이-먼저-작업트리-다시-만듦"}[wt] // 이름이 DATA 경로에 든다 — 셸 대역이 읽게 괄호·빈칸 없이
		t.Run(name, func(t *testing.T) {
			w, _, n := beFix(t, "l-o")
			TERMS[0].Status = "idle" // clean을 끝내고 쉼
			if wt {
				if err := os.MkdirAll(w+".wt/l-o", 0o755); err != nil {
					t.Fatal(err)
				}
			}
			now := time.Now().UTC()
			at := func(d time.Duration) string { return now.Add(d).Format("2006-01-02T15:04:05Z") }
			EV = []string{rlEv(at(0), "l-o", n, "착지 실패(종료 3, 충돌 a.go) — 쌓인 제출 — 선행 l-p 위에 자기 커밋을 얹다 충돌: a.go. 다시 맞추기: git rebase --onto origin/main 1234abcd 로 자기 커밋만 옮겨 풀고 --verdict 없이 다시 낸다", "t9")}
			MQP, MQS, MQBAD = "", nil, ""
			relandTick()
			if m := sendsTo("here/t5"); len(m) != 1 || !strings.Contains(m[0], "이 반송은 네가 고친다") || !strings.Contains(m[0], "refs/merge-failed/"+n+" 에서 다시 만든다") {
				t.Fatalf("원래 실행에 맡김 한 번: %q", m)
			}
			if r := qrow("l-o"); r.F(qState) != "up" || len(qRows()) != 1 || fixers(t, n, "l-o") != 1 {
				t.Fatalf("새 줄·다시 띄움 없음, 고치는 실행 1: %v", qRows())
			}
			noReland(t)
			ledgers = append(ledgers, strings.ReplaceAll(owLedger(t), n, "N"))
			MQP, MQS, MQBAD = "", nil, ""
			relandTick() // 같은 반송은 다시 안 봄
			if len(sendsTo("here/t5")) != 1 {
				t.Fatalf("두 번 맡김: %q", sendsTo("here/t5"))
			}

			// 원래가 다시 냄 → 다시 냄, 착지 → 같은 바퀴에 끝·소유 풂
			EV = append(EV, beEv(at(time.Minute), "here/t5", "l-o", "제출", "병합기에 제출"))
			MQP, MQS, MQBAD = "", nil, ""
			relandTick()
			if !strings.Contains(ledger(t), n+"\tl-o\tl-o\t다시 냄\there/t5\t") {
				t.Fatalf("다시 냄: %s", ledger(t))
			}
			if owners("l-y", "app") == nil {
				t.Fatalf("착지 전에는 뒤 레인이 원래 줄 소유를 본다")
			}
			EV = append(EV, beEv(at(2*time.Minute), "-", "l-o", "착지", "병합기 착지"))
			out := beTick(t)
			if len(OREC) != 0 || owners("l-y", "app") != nil {
				t.Fatalf("착지 → 같은 바퀴에 쓰기 소유 풂: %v\n%s", OREC, out)
			}
			if !strings.Contains(ledger(t), n+"\tl-o\tl-o\t끝\t착지 l-o\t") || fixers(t, n, "l-o") != 0 {
				t.Fatalf("장부 끝: %s", ledger(t))
			}
			if len(sendsTo("here/t5")) != 1 {
				t.Fatalf("스스로 다시 낸 실행에 끝을 보냄: %q", sendsTo("here/t5"))
			}
		})
	}
	if len(ledgers) == 2 && ledgers[0] != ledgers[1] {
		t.Fatalf("바퀴 순서에 따라 장부가 다르다:\n%s\n---\n%s", ledgers[0], ledgers[1])
	}
}

// 장면 5(시간 넘김 — 감사 atpb9hq 중간 2): 맡긴 실행이 막힘을 보고하고 쉬면 새 실행 없이 넘김(지휘에 막힘 한 번), 완료(감사 기다림)를 보고하고 쉬면
// 기다림. 그 밖으로 쉬면 다시 띄우고, 띄우기의 takeover는 hc-fill이 맡겼다 거둔 그 실행을 마지막 보고(중간)를 가리지 않고 닫는다 — 줄이 알림 없이 멈추지 않는다
func TestOwnerTimeoutIdleReports(t *testing.T) {
	// 막힘: 맡김 —막힘→ 닫힘 그만둠(옛 판 「넘김」과 같은 뜻 — 장부 「그만둠 <까닭>」, ht-bounce-state)
	for _, c := range []struct{ name, report, want string }{{"막힘", "막힘", "그만둠\t주인 실행(here/t5)이 다시 내지 않고 막힘을 보고하고 쉼"}, {"완료", "완료", "기다림\there/t5"}} {
		t.Run(c.name, func(t *testing.T) {
			_, _, n := beFix(t, "l-b")
			TERMS[0].Status = "idle"
			appendLine(DATA+"/reland.tsv", strings.Join([]string{n, "l-b", "l-b", "보냄", "here/t5", "2026-11-22T00:00:00Z"}, "\t"))
			EV = []string{rlEv(utcnow(), "l-b", n, "착지 실패(종료 1)", "t9"), beEv("2026-11-22T00:05:00Z", "here/t5", "l-b", c.report, "맡김 뒤 보고")}
			for i := 0; i < 2; i++ { // 두 번째 바퀴는 조용하다
				MQP, MQS, MQBAD = "", nil, ""
				relandTick()
			}
			rep, _ := readFile(DATA + "/reports")
			if qrow("l-b").F(qState) != "up" || !strings.Contains(ledger(t), n+"\tl-b\tl-b\t"+c.want+"\t") || strings.Count(rep, "\n") != 1 || len(sendsTo("here/t5")) != 0 {
				t.Fatalf("%s → %s(새 실행·거둠 없음, 알림 한 번): %v %q\n%s", c.report, c.want, qRows(), rep, ledger(t))
			}
			if c.report == "막힘" && !strings.Contains(rep, "report|막힘|-|l-b 반송(refs/merge-failed/"+n+") 그만둠 — 주인 실행(here/t5)이 다시 내지 않고 막힘을 보고하고 쉼. 고칠 실행 없음: 지휘 판단") {
				t.Fatalf("넘김 막힘: %q", rep)
			}
			if k := fixers(t, n, "l-b"); k > 1 {
				t.Fatalf("고치는 실행 %d개", k)
			}
		})
	}
}

// 띄우기 쪽(takeover): 반송됨 대기 줄의 같은 이름 옛 실행 — hc-fill이 맡겼다 시간이 넘어 거둔 실행(장부 보냄 그 주소 → 다시 띄움)이면 마지막 보고가 「중간」이어도
// 닫고 띄운다. 맡긴 적 없는 주소면 지금처럼 「제출」로 끝낸 실행만 닫는다(남음 — 띄우지 않음)
func TestOwnerTakeoverAssigned(t *testing.T) {
	for _, c := range []struct {
		name, sent string
		kind, kill int
	}{{"맡긴-실행", "m/t1", 1, 1}, {"다른-주소", "m/t9", 2, 0}} {
		t.Run(c.name, func(t *testing.T) {
			k := pcSetup(t, "idle", "중간", "wait", "bounced")
			os.WriteFile(DATA+"/reland.tsv", []byte("#since\t2026-11-22T00:00:00Z\n1-pk\tpk\tpk\t보냄\t"+c.sent+"\t2026-11-26T00:00:00Z\n1-pk\tpk\tpk\t다시 띄움\tpk\t2026-11-26T00:40:00Z\n"), 0o644)
			BNS = bnLedger(readRows(DATA + "/reland.tsv"))
			t.Cleanup(func() { BNS = nil })
			if got, why := takeover("pk", "r1", mBounced, &TERMS[0]); got != c.kind || k.pcKills() != c.kill {
				t.Fatalf("takeover %d(%s) kill %d, 바람 %d·%d", got, why, k.pcKills(), c.kind, c.kill)
			}
		})
	}
}

// 장면 5(시간 넘김 — 모름): 맡긴 실행의 기계가 끊김 → 전이하지 않고 기다린다(다시 닿으면 그때 판정).
// 장면 9(옛 판과 섞임): 옛 판이 적은 열쇠 없는 「보냄」(6칸)이 기다리는 중이어도 끝까지 간다 — 쉼이면 같은 이름 다시 띄움, 열쇠는 맡김과 다른 hf:reland:<n>
func TestOwnerTimeoutUnknownAndOldSent(t *testing.T) {
	// 모름(맡긴 실행의 기계가 끊김): 전이하지 않고 기다린다(ht-bounce-state — 모름을 쉼·닫힘으로 읽지 않는다, 다시 닿으면 그때 판정)
	t.Run("모름", func(t *testing.T) {
		_, _, n := beFix(t, "l-u")
		OREC, TERMS = []Row{{"l-u", "app", "far", "far/t3", utcnow(), "-", ",-,", "-"}}, nil
		appendLine(DATA+"/reland.tsv", strings.Join([]string{n, "l-u", "l-u", "보냄", "far/t3", "2026-11-22T00:00:00Z"}, "\t"))
		EV = []string{rlEv(utcnow(), "l-u", n, "착지 실패(종료 3, 충돌 a.go)", "t9")}
		before := ledger(t)
		MQP, MQS, MQBAD = "", nil, ""
		out := dupCapture(t, relandTick)
		if r := qrow("l-u"); r.F(qState) != "up" || ledger(t) != before || !strings.Contains(out, "반송 보류 l-u: 주인 far/t3 모름") || len(sendsTo("far/t3")) != 0 {
			t.Fatalf("모름은 그대로: %v\n%s\n%s", r, out, ledger(t))
		}
	})
	for _, c := range []struct {
		name, addr, why string
		terms           []Term
	}{
		{"옛-보냄-쉼", "here/t5", "here/t5 쉼(마지막 보고 -)", []Term{{"here", "here/t5", "claude", "l-u", "idle", "-"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, _, n := beFix(t, "l-u")
			OREC, TERMS = []Row{{"l-u", "app", strings.Split(c.addr, "/")[0], c.addr, utcnow(), "-", ",-,", "-"}}, c.terms
			appendLine(DATA+"/reland.tsv", strings.Join([]string{n, "l-u", "l-u", "보냄", c.addr, "2026-11-22T00:00:00Z"}, "\t"))
			EV = []string{rlEv(utcnow(), "l-u", n, "착지 실패(종료 3, 충돌 a.go)", "t9")}
			MQP, MQS, MQBAD = "", nil, ""
			out := dupCapture(t, relandTick)
			if r := qrow("l-u"); r.F(qState) != "wait" || rowMode(r) != mBounced || len(qRows()) != 1 || !strings.Contains(out, c.why+", 같은 이름으로 다시 띄움") {
				t.Fatalf("같은 이름 다시 띄움: %v\n%s", qRows(), out)
			}
			noReland(t)
			if k := fixers(t, n, "l-u"); k != 1 {
				t.Fatalf("고치는 실행 %d개", k)
			}
			if rep, _ := readFile(DATA + "/reports"); !strings.Contains(rep, "--key|hf:reland:"+n+"|") || strings.Contains(rep, ":sent") {
				t.Fatalf("맡김 뒤 다시 띄움 열쇠: %q", rep)
			}
			// 맡김을 다시 보내지 않음 — 같은 이름 쉬는 실행은 takeover가 받고(거둠 글 없음), 모르는 기계에는 보내지 않음
			if m := sendsTo(c.addr); len(m) != 0 {
				t.Fatalf("시간 넘김에 보낸 글: %q", m)
			}
		})
	}
}
