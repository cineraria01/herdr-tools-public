package main

// 거짓 죽음 복구 뒤 revive.tsv 정리(결함 aba3fa3e, 2026-12-09 ht-group-lead-hardening D-2.3) — rowEndTick이 「죽음」 끝 칸을 지울 때 그 실행의
// 죽음 일화 기록(죽음·죽음(재시동)·알림·못 띄움)도 「복구」 한 줄로 바꾼다. 남겨 두면 목록이 또 빈 바퀴에 rowEndJudge가 그 기록으로 끝 칸을 바로
// 되살려 깜빡였고, 같은 주소의 실제 죽음은 「알림」이 있어(그리고 같은 사건 키가 이미 있어) 지휘에 가지 않았다

import (
	"strconv"
	"strings"
)

// rvEpisode: 한 번의 죽음 일화에 묶인 기록인가 — 복구하면 지운다(이어 띄움·묶기만·상한은 줄의 이력이라 그대로)
func rvEpisode(what string) bool {
	return strings.HasPrefix(what, "죽음") || what == "알림" || what == "못 띄움"
}

// rvRecover: 그 (레인, 줄 ID, 주소)의 죽음 일화 기록을 지우고 「복구」 한 줄을 남긴다(지울 것이 없으면 그대로). dry-run은 쓰지 않는다
func rvRecover(n, rid, a string) {
	if dry {
		return
	}
	var keep []Row
	hit := false
	for _, r := range readRows(rvFile()) {
		if r.F(rvLane) == n && r.F(rvRID) == dash(rid) && r.F(rvOld) == a && rvEpisode(r.F(rvWhat)) {
			hit = true
			continue
		}
		keep = append(keep, r)
	}
	if !hit {
		return
	}
	keep = append(keep, Row{n, dash(rid), a, "복구", "-", strconv.FormatInt(nowUnix(), 10), "-"})
	if err := writeAtomic(rvFile(), rowsText(keep)); err != nil {
		say("이어 띄움 기록 복구를 못 씀(%s %s): %v", n, a, err)
	}
}

// rvEpoch: 그 주소의 죽음 사건 키 꼬리 — 복구한 적이 없으면 "", k번 복구했으면 ":r<k>"(hc-lane report가 같은 키를 「이미 있음」으로 버리니
// 복구 뒤 실제 죽음은 새 키로)
func rvEpoch(led []Row, n, rid, a string) string {
	k := 0
	for _, r := range led {
		if r.F(rvLane) == n && r.F(rvRID) == dash(rid) && r.F(rvOld) == a && r.F(rvWhat) == "복구" {
			k++
		}
	}
	if k == 0 {
		return ""
	}
	return ":r" + strconv.Itoa(k)
}
