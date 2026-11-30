package main

// 떠 있는 대기열 줄 — 제어 기계 넘기기(control.go)와 기계 이름 바꾸기(rename.go)가 함께 쓴다. 판정은 status·state와 같은 stLive와 줄의 끝 칸(rowEnd)

import "strings"

// liveOn: 기계 ms에 지금 떠 있는 대기열 줄(레인·감사) 이름과 떠 있는지 모르는 줄(「이름(까닭)」). sent는 되돌려준 줄이라 안 보고, up 줄마다
// status·ls와 같은 사실 — 그 주소·이름이 터미널 목록에 살아 있는가(stLive) — 로 본다. 모름은 hc ls를 못 읽음·그 기계 연결 안 됨·연결을
// 모르는데 원격 줄이 목록에 없음. 끝 칸이 적힌 줄(rowEnd, 죽음 포함)은 끝난 줄이라 모름이 없다 — 터미널이 목록에 살아 있을 때(정리 중)만
// 떠 있음(꺼진 기계의 끝난 줄이 「모름」으로 넘기기를 막았다, 11-30). alt가 있으면 바꾼 주소도 본다(기계 이름 바꾸기 — hc가 이미 새 이름을
// 보일 수 있다): 둘 가운데 하나가 살아 있으면 떠 있음, 하나가 「연결된 기계 목록에 없음」이면 끝남. hc는 볼 줄이 있을 때만
func liveOn(alt func(string) string, ms ...string) (live, unk []string) {
	var rows []Row
	for _, r := range readRows(Q) {
		if r.F(qState) == "up" && has(ms, r.F(qMach)) {
			rows = append(rows, r)
		}
	}
	if len(rows) == 0 {
		return nil, nil
	}
	var terms []lsTerm
	termsOK := false
	if out, rc := run("hc", "ls", "--json"); rc == 0 && sub(out) != "" { // 빈 응답은 빈 목록이 아니다(status와 같음)
		terms, termsOK = lsTerms(sub(out))
	}
	var conn []string
	connKnown := false
	if raw, rc := run("hc", "machine", "ls", "--json"); rc == 0 {
		conn, connKnown = jsonList(raw, "machines", "name", isConnected)
	}
	for _, r := range rows {
		name, addr := r.F(qName), r.F(qAddr)
		v := stLive(terms, termsOK, conn, connKnown, addr, name)
		if alt != nil && (v == "" || strings.HasPrefix(v, "?")) {
			if a := alt(addr); a != addr {
				switch w := stLive(terms, termsOK, conn, connKnown, a, name); {
				case w != "" && !strings.HasPrefix(w, "?"):
					v = w
				case w == "":
					v = ""
				}
			}
		}
		_, ended := rowEnd(r)
		switch {
		case strings.HasPrefix(v, "?") && !ended:
			unk = append(unk, name+"("+v[1:]+")")
		case v != "" && !strings.HasPrefix(v, "?"):
			live = append(live, name)
		}
	}
	return live, unk
}
