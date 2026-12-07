package main

// leaseReap: 끝난 실행이 남긴 레인 임대를 놓는 판정 한 곳(ht-lease-leak, gc 끝에서). 병합기 제출(land가 큐에 넣고 끝남)은 반송되면 그 실행이
// 고쳐 다시 내니 임대를 쥔 채 끝나고, 병합기는 임대 값을 모른다 — 착지 뒤 놓을 쪽이 hc-sweep의 hc-lane clean뿐이었는데, 작업 트리 거두기는
// 그 임대를 주인으로 보아 clean을 부르지 않아 임대·작업 트리가 며칠씩 남았다(2026-12-03 실물: go-reaudit 11일, 착지한 넷).
// 놓는 조건(모두): 그 레인의 가장 늦은 착지 표식 refs/hc-landed/<레인>/<초>가 임대 제목의 잡은 시각보다 뒤 · 그 착지 커밋의 작성 시각도 임대 뒤
// (임대 전에 만든 커밋이면 옛 실행의 늦은 착지) · 주인 터미널(leaseTerm)이 끝남 확인.
// 놓기는 본 값으로만(lease drop --expect — 그 사이 다시 잡힌 임대를 빼앗지 않는다), 놓을 때마다 운영 기록 한 줄. 원격을 못 읽으면 아무것도 안 놓는다

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/oplog"
)

func leaseReap() {
	if !remote {
		return
	}
	ls, r := xout("git", "-C", repo, "ls-remote", "origin", "refs/hc-lanes/*", "refs/hc-landed/*")
	if r != 0 {
		gcKeepf("레인 임대 refs/hc-lanes/*", "원격을 읽지 못함 — 아무 임대도 놓지 않음")
		gcErr = true
		return
	}
	var lanes []string
	marks := map[string]int64{} // 레인 → 가장 늦은 착지 표식 초
	for _, ln := range strings.Split(ls, "\n") {
		_, rf, _ := strings.Cut(ln, tab)
		if n, ok := strings.CutPrefix(rf, "refs/hc-lanes/"); ok && lnameOK(n) {
			lanes = append(lanes, n)
		} else if rest, ok := strings.CutPrefix(rf, "refs/hc-landed/"); ok {
			if l, sec, ok := strings.Cut(rest, "/"); ok && isDigits(sec) { // 제출 ID 표식 refs/hc-landed/<ID>는 레인 칸이 없어 빠진다
				s, _ := strconv.ParseInt(sec, 10, 64)
				marks[l] = max(marks[l], s)
			}
		}
	}
	slices.Sort(lanes)
	for _, n := range lanes {
		if marks[n] > 0 { // 착지 표식이 없는 임대는 도는 레인 — 묻지 않는다
			leaseReapOne(n, marks[n])
		}
	}
}

// leaseReapOne <레인> <가장 늦은 착지 표식 초>: 지금 값을 읽어(제목·잡은 시각) 판정하고 놓는다
func leaseReapOne(n string, mark int64) {
	ref := "refs/hc-lanes/" + n
	lo, r := leaseX("show", n, "")
	v, sub, _ := strings.Cut(lo, " ")
	f := strings.Fields(sub)
	switch {
	case r != 0:
		gcKeepf(ref, "임대를 읽지 못함")
		gcErr = true
		return
	case v == "-": // 그 사이 놓임
		return
	case len(f) != 5 || f[0] != "hc-lane" || f[1] != "lease" || f[2] != n:
		gcKeepf(ref, "임대 제목을 못 읽음("+sub+")")
		return
	}
	at, err := time.Parse(time.RFC3339, f[4])
	if err != nil || mark <= at.Unix() { // 옛 착지 — 그 뒤 다시 뜬 실행의 임대
		return
	}
	// 표식은 임대 뒤라도 착지한 커밋을 임대 전에 만들었으면 옛 실행의 늦은 착지(병합기가 늦게 넣음) — 새 실행의 임대를 놓지 않는다
	C := gcLandedMark(n)
	if C == "" {
		gcKeepf(ref, "착지 표식 커밋을 읽지 못함")
		return
	}
	if ad, r := xout("git", "-C", repo, "show", "-s", "--format=%at", C); r != 0 || !isDigits(ad) {
		gcKeepf(ref, "착지 커밋 시각을 읽지 못함")
		return
	} else if s, _ := strconv.ParseInt(ad, 10, 64); s < at.Unix() {
		gcKeepf(ref, "옛 실행의 늦은 착지(착지 커밋 "+short12(C)+"이 임대 "+f[4]+" 전에 만든 것) — 지금 임대는 그 뒤 뜬 실행")
		return
	}
	a, ended, known := leaseTerm(n, f[3])
	switch {
	case !known:
		gcKeepf(ref, "착지 뒤 임대지만 주인 터미널 "+a+" 모름")
		return
	case !ended:
		gcKeepf(ref, "착지 뒤 임대지만 주인 터미널 "+a+" 살아 있음")
		return
	}
	why := "(" + short12(v) + ") 임대 놓음 — 착지 표식 " + strconv.FormatInt(mark, 10) + "이 임대(" + f[3] + " " + f[4] + ") 뒤, 터미널 " + a + " 끝남"
	if dry {
		gcGone(ref, why)
		return
	}
	switch _, r := leaseX("drop", n, v); r {
	case 0:
		gcGone(ref, why)
		oplog.Log("hc-lane", "gc", oplog.Info, -1, ref+" "+why)
	case 3:
		gcKeepf(ref, "그 사이 다른 실행이 잡음")
	default:
		gcKeepf(ref, "임대 놓기 실패")
		gcErr = true
	}
}
