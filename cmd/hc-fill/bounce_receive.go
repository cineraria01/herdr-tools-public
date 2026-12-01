package main

// 받는 쪽 한 곳(ht-bounce-state, 2026-12-01 사용자 결정 「규칙 하나로 한 바퀴 더 — 받는 쪽 한 곳」): 병합기 반송 사건은 처음 본 바퀴에 판정과
// 무관하게 장부 reland.tsv에 「옴」을 먼저 적는다(bnReceive). 그 뒤의 모든 판정(맡김·띄움 대기·보류·닫힘)은 장부 줄에서만 한다 — 사건 창(EV)은
// 새 반송이 왔다를 알아보는 데만 쓴다(창 밖으로 밀려도 장부에 남는다 — 감사 atpcgr1 중간 1). 2차부터 차수마다 앞 고침이 새 길을 열어
// (받기 전 보류·말없이 건너뜀이 사건 창에 기댔다) 받는 쪽을 한 곳으로 바꿨다.

import (
	"fmt"
	"os"
	"strings"
	"time"

	"herdr-tools/internal/tri"
)

// bnArr: 사건 창의 반송 하나 — 옛 꼴 장부(「옴」 줄 없이 적힌 반송)의 사건 글을 찾을 때만(bnEvByRef)
type bnArr struct {
	N, Lane, Files string
	R              Row
}

// bnIsBounceEv <사건 줄> <병합기 기계들> <#since>: hc-fill이 받는 병합기 반송 사건인가(받는 꼴 — bnAccepts, 장부 기준 시각 뒤)
func bnIsBounceEv(r Row, mg map[string]bool, since string) bool {
	if r.F(evState) != "막힘" || !bounceFrom(mg, r.F(evMach), r.F(evMsg)) || r.F(evTime) < since {
		return false
	}
	_, ok := bnAccepts(r.F(evMsg))
	return ok
}

// bnReceive <장부> <장부 읽기>: 받는 쪽 — 이 바퀴 사건의 받는 꼴 병합기 반송마다, 장부에 아직 없으면 「옴」을 적는다(표 「없음 × 반송 옴」).
// 참조는 사건 글에서, 글에 없으면(병합기 글이 잘림 — 운영 12-01 10:35 반송 하나가 말없이 사라졌다) 원격 refs/merge-failed/*-<레인>에서 사건 시각에
// 가장 가까운 것, 그래도 모르면 이름 <사건 초>-<레인>으로 「참조 모름」 표시와 함께(판정은 장부에서 — bnCameEv). 참조 모름으로 받은 열린 반송은
// 원격을 다시 읽어 참조를 찾으면 그 참조로 받는다(같은 사건 글 — 그 반송은 다음 걸음에 넘어섬으로 닫힌다)
func bnReceive(rf string, bk rlBook) {
	mg := mgSet() // 이름 바꾼 기계의 옛 이름도(rename.go)
	seen := map[string]bool{}
	for _, e := range EV {
		r := splitRow(e)
		if !bnIsBounceEv(r, mg, bk.since) {
			continue
		}
		if _, ok := bnOfEvent(bk.bs, r); ok {
			continue
		}
		n, ref := "", "글"
		if qm := relandQRe.FindStringSubmatch(r.F(evMsg)); qm != nil {
			n = qm[1]
		} else if n2, st := bnRefFind(r.F(evLane), bnEvSec(r)); st == tri.Yes {
			n, ref = n2, "원격"
		} else {
			n, ref = fmt.Sprintf("%d-%s", bnEvSec(r), r.F(evLane)), "모름"
		}
		if _, ok := bnOf(bk.bs, n); ok || seen[n] {
			continue
		}
		seen[n] = true
		bnTake(rf, n, bk.base(r.F(evLane)), r, ref)
	}
	for _, b := range bk.bs {
		if b.St != bsCame || !b.NoRef {
			continue
		}
		if n2, st := bnRefFind(b.Lane, b.Sec); st == tri.Yes && !seen[n2] {
			if _, ok := bnOf(bk.bs, n2); !ok {
				seen[n2] = true
				bnTake(rf, n2, b.Base, bnEvRow(b), "원격")
			}
		}
	}
}

// bnTake: 장부 「옴」 한 줄 — 「큐 이름 레인 바탕 옴 <보낸 병합기 주소> <사건 시각> <받는 지휘> <사건 글> <결과 열쇠> <참조 얻은 곳>」.
// 장부를 못 쓰면 다음 바퀴(사건이 창에 있는 동안 다시 받는다)
func bnTake(rf, n, base string, r Row, ref string) {
	from := r.F(evTerm)
	if !strings.Contains(from, "/") {
		from = r.F(evMach) + "/" + dash(from)
	}
	msg := strings.NewReplacer("\t", " ", "\n", " ").Replace(r.F(evMsg))
	if err := appendLine(rf, strings.Join([]string{n, r.F(evLane), base, "옴", from, r.F(evTime), dash(r.F(evTo)), dash(msg), dash(r.F(evRKey)), ref}, "\t")); err != nil {
		fmt.Fprintf(os.Stderr, "hc-fill: 반송을 장부에 못 받아 적음(%s %s): %v\n", r.F(evLane), n, err)
		return
	}
	say("반송 옴 %s: 장부에 받아 적음(refs/merge-failed/%s, 참조 %s)", r.F(evLane), n, ref)
}

// bnEvSec <사건 줄>: 사건 시각(유닉스 초, 못 읽으면 0)
func bnEvSec(r Row) int64 {
	t, err := time.Parse("2006-01-02T15:04:05Z", r.F(evTime))
	if err != nil {
		return 0
	}
	return t.Unix()
}

// bnOfEvent <장부의 반송들> <병합기 반송 사건>: 그 사건을 받아 적은 반송 — 글의 참조로, 글에 참조가 없으면 같은 레인·같은 사건 시각으로 받은
// 「옴」(참조 모름으로 받았다가 참조를 찾아 넘겼으면 그 참조의 반송). 받은편지 회신(inbMerge)도 이것으로 사건을 장부에 잇는다
func bnOfEvent(bs []bnRec, r Row) (bnRec, bool) {
	if qm := relandQRe.FindStringSubmatch(r.F(evMsg)); qm != nil {
		return bnOf(bs, qm[1])
	}
	var hit bnRec
	ok := false
	for _, b := range bs {
		if b.Lane != r.F(evLane) || b.At != r.F(evTime) || b.Msg == "" {
			continue
		}
		if !ok || hit.NoRef && hit.St == bsClosed && hit.Close == bcSuper {
			hit, ok = b, true
		}
	}
	return hit, ok
}

// bnEvRow <반송>: 받아 적은 사건 글로 사건 줄(판정이 사건 창 대신 읽는다). 옛 꼴 장부면 빈 값
func bnEvRow(b bnRec) Row {
	if b.Msg == "" {
		return nil
	}
	m, _, _ := strings.Cut(b.EvFrom, "/")
	if !strings.Contains(b.EvFrom, "/") {
		m = LOCAL
	}
	return Row{b.At, m, b.EvFrom, b.Lane, "막힘", "-", b.Msg, "-", b.Cmd, "-", "-", b.EvKey}
}

// bnEvByRef <#since>: 옛 꼴 장부(「옴」 없이 적힌 반송)의 사건 글 — 사건 창에서 참조로(그 밖의 판정은 장부만)
func bnEvByRef(since string) []bnArr {
	mg := mgSet()
	var o []bnArr
	for _, e := range EV {
		r := splitRow(e)
		if qm := relandQRe.FindStringSubmatch(r.F(evMsg)); qm != nil && bnIsBounceEv(r, mg, since) {
			files, _ := bnAccepts(r.F(evMsg))
			o = append(o, bnArr{N: qm[1], Lane: r.F(evLane), Files: files, R: r})
		}
	}
	return o
}

// bnRefMemo: 바퀴마다 레인 → 원격 반송 참조 찾기 결과(같은 바퀴에 원격을 두 번 읽지 않는다 — relandTick이 비운다)
var bnRefMemo = map[string]bnRefHit{}

type bnRefHit struct {
	n  string
	st tri.State
}

// bnRefFind <레인> <사건 초>: 병합기 설정 프로젝트의 원격 refs/merge-failed/<초>-<레인> 가운데 사건 시각에 가장 가까운 것(초가 같은 거리면 앞 것).
// 있음·없음(모든 원격을 읽었고 그 레인 참조가 없음)·모름(못 읽은 원격이 있고 못 찾음)
func bnRefFind(lane string, sec int64) (string, tri.State) {
	k := fmt.Sprintf("%s@%d", lane, sec)
	if h, ok := bnRefMemo[k]; ok {
		return h.n, h.st
	}
	var ps []string
	for _, f := range confRows("merger") {
		if len(f) >= 2 {
			ps = append(ps, f[1])
		}
	}
	best, bd, unk := "", int64(-1), false
	for _, p := range uniq(ps) {
		r := repoOf(p, LOCAL)
		if r == "" {
			unk = true
			continue
		}
		o, rc := run("git", "-C", r, "ls-remote", "--exit-code", "origin", "refs/merge-failed/*")
		if rc == 2 && o == "" {
			continue
		}
		if rc != 0 || !strings.HasSuffix(o, "\n") {
			unk = true
			continue
		}
		for _, l := range strings.Split(strings.TrimSuffix(o, "\n"), "\n") {
			m := relandLsLine.FindStringSubmatch(l)
			if m == nil {
				unk = true
				break
			}
			n := strings.TrimPrefix(m[2], "refs/merge-failed/")
			s, ln, _ := strings.Cut(n, "-")
			if ln != lane || !isDigits(s) {
				continue
			}
			d := int64(num(s)) - sec
			if d < 0 {
				d = -d
			}
			if bd < 0 || d < bd {
				best, bd = n, d
			}
		}
	}
	h := bnRefHit{best, tri.Yes}
	switch {
	case best != "":
	case unk:
		h.st = tri.Unknown
	default:
		h.st = tri.No
	}
	bnRefMemo[k] = h
	return h.n, h.st
}

// bnCameEv <반송> <장부의 반송들>: 받아 적은 반송(옴)의 사건 — 참조가 있으면 주인 고르기(relandOne — 줄·큐·main도 거기서). 참조 모름이면 그 줄이
// 이미 다룰 줄이 아니면(빠짐·다시 넣음·바뀜·끝 칸) 조용히 지움, 아니면 원격에서 다시 찾아 찾은 참조의 반송이 장부에 있으면 넘어섬(그 반송이 이어
// 감), 원격에도 없으면 참조 모름(지휘에 한 번), 못 읽으면 못 읽음
func bnCameEv(b bnRec, bs []bnRec) (bnEvent, string) {
	if !b.NoRef {
		return bvPick, ""
	}
	q := qrow(b.Lane)
	if gone, why := bnRowGone(b, q); gone {
		return bvRowGone, why
	}
	if _, ended := rowEnd(q); ended {
		return bvRowGone, "줄 끝남"
	}
	n2, st := bnRefFind(b.Lane, b.Sec)
	switch st {
	case tri.Yes:
		if _, ok := bnOf(bs, n2); ok {
			return bvSuper, n2
		}
		return bvUnknown, "참조 " + n2 + " 를 찾음 — 받는 쪽이 그 참조로 받는다"
	case tri.No:
		return bvNoRef, "반송 참조 모름 — 사건 글에 없고(잘림) 원격 refs/merge-failed/*-" + b.Lane + " 에도 없음"
	case tri.Unknown:
	}
	return bvUnknown, "반송 참조 모름 — 원격을 못 읽음"
}
