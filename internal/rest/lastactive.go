package rest

// 주 대화 기록의 마지막 활동 시각(2026-12-12 ht-audit-fix-1212 R): 쉰 세션에도 Claude Code가 timestamp 없는 메타 줄을 덧붙여 파일 수정 시각만
// 새로워진다(두 워커의 읽기 감사 터미널이 판정 보고 뒤 11시간 넘게 「대화 기록이 n분 전에 바뀜」으로 남았다 — 마지막 timestamp 줄은 몇 시간 전
// system, 그 뒤 last-prompt·ai-title·mode·permission-mode·atis-latch·api-request-route만). 그래서 수정 시각 대신 끝에서부터 아는 메타 줄을
// 건너뛴 첫 timestamp 줄의 시각을 쓴다. 확실히 아는 꼴만 건너뛰고, 모르는 꼴·해석 못 하는 줄·줄바꿈 없는 끝·창 앞 잘린 줄에 닿으면 수정 시각
// (지금처럼 — 활동 쪽)

import (
	"encoding/json"
	"io"
	"os"
	"time"
)

// metaTypes: timestamp 없이 붙는 Claude Code 기록 메타 줄의 type(2026-12-12 리눅스 워커 기록에서 턴 끝 뒤에 붙는 꼴 — 실측 2.1.x).
// session-owner·derived-from은 지휘 맥 기록 실측(같은 날 — 기록 40개 가운데 15개가 이 두 꼴로 수정 시각에 떨어졌다).
// file-history-snapshot·api-request-blob처럼 일하는 중에도 붙는 꼴은 넣지 않는다(모르면 활동)
var metaTypes = map[string]bool{"last-prompt": true, "ai-title": true, "mode": true, "permission-mode": true, "atis-latch": true,
	"api-request-route": true, "cost-state": true, "session-owner": true, "derived-from": true}

// lastActive: 주 대화 기록 path(수정 정보 fi)의 마지막 활동 시각(ms). 끝 64KB에서 끝부터: 아는 메타 줄(metaTypes, timestamp 없음)과
// system away_summary(isMeta — 턴이 끝나고 약 3분 뒤 붙는 요약, 2026-12-12 실측 기록 35개 모두 앞 줄 뒤 0.3~4.4분)는 건너뛰고, 처음 닿은
// timestamp 줄의 시각(수정 시각보다 늦으면 수정 시각). 그 밖(모르는 꼴·깨진 줄·줄바꿈 없는 끝·창 앞 잘린 줄·못 읽음)은 수정 시각
func lastActive(path string, fi os.FileInfo) float64 {
	mt := msOf(fi)
	f, err := os.Open(path)
	if err != nil {
		return mt
	}
	defer f.Close()
	size := fi.Size()
	off := max(size-TailWindow, 0)
	b := make([]byte, size-off)
	if n, err := f.ReadAt(b, off); err != nil && err != io.EOF || int64(n) != size-off {
		return mt
	}
	if at, ok := TailActive(b, off > 0); ok {
		return min(at, mt)
	}
	return mt
}

// TailActive: 주 대화 기록의 끝 창 b(파일 끝까지 — cut이면 창 앞에 더 있다)에서 lastActive와 같은 규칙으로 마지막 활동 줄의 시각(ms). 모르는 꼴
// (깨진 줄·모르는 메타·줄바꿈 없는 끝·창 앞 잘린 줄·창에 활동 줄 없음)이면 ok가 거짓 — 부르는 쪽이 수정 시각으로. 규칙은 이 한 곳이다:
// 쓸기 판정(lastActive)과 다른 기계 파일 끝을 받아 보는 hc-lane --revive(대화 고르기)가 함께 쓴다(ht-audit-fix-1212 K4 보완)
func TailActive(b []byte, cut bool) (float64, bool) {
	if len(b) == 0 || b[len(b)-1] != '\n' {
		return 0, false
	}
	end := len(b) - 1
	for end > 0 {
		start := end - 1
		for start >= 0 && b[start] != '\n' {
			start--
		}
		if start < 0 && cut { // 창 앞에서 잘린 줄
			return 0, false
		}
		line := b[start+1 : end]
		end = start
		var l struct {
			Type      string `json:"type"`
			Subtype   string `json:"subtype"`
			Timestamp *string
		}
		if json.Unmarshal(line, &l) != nil {
			return 0, false
		}
		switch {
		case l.Timestamp == nil && metaTypes[l.Type]:
			continue
		case l.Timestamp == nil:
			return 0, false
		case l.Type == "system" && l.Subtype == "away_summary":
			continue
		}
		at, err := time.Parse(time.RFC3339Nano, *l.Timestamp)
		if err != nil {
			return 0, false
		}
		return float64(at.UnixNano()) / 1e6, true
	}
	return 0, false
}

// TailWindow: lastActive가 보는 끝 창의 크기(바이트) — 다른 기계에서 끝을 받아 TailActive에 넣는 쪽이 같은 창을 쓰게
const TailWindow = 64 << 10
