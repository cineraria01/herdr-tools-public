package main

// 떠 있는 것 — 제어 기계 넘기기(control.go)와 기계 이름 바꾸기(rename.go)가 함께 쓰는 한 곳. 판정은 status·state와 같은 stLive와 줄의 끝 칸(rowEnd).
// 대기열 줄 말고도 이 데이터 폴더를 쓰며 도는 것(착지 뒤 명령 실행기·운영 에이전트 실행)과 반송됨 대기 줄의 옛 실행을 센다(2026-12-01
// ht-handoff-transport — 재감사 운영 2-다·2-라·대기열 L28: 넘기는 동안 도는 배포를 받는 기계가 한 번 더 돌렸다)

import (
	"path/filepath"
	"strings"

	"herdr-tools/internal/lockx"
)

// liveOn: 기계 ms에 지금 떠 있는 것 이름과 떠 있는지 모르는 것(「이름(까닭)」). sent는 되돌려준 줄이라 안 보고, up 줄마다
// status·ls와 같은 사실 — 그 주소·이름이 터미널 목록에 살아 있는가(stLive) — 로 본다. 모름은 hc ls를 못 읽음·그 기계 연결 안 됨·연결을
// 모르는데 원격 줄이 목록에 없음. 끝 칸이 적힌 줄(rowEnd, 죽음 포함)은 끝난 줄이라 모름이 없다 — 터미널이 목록에 살아 있을 때(정리 중)만
// 떠 있음(꺼진 기계의 끝난 줄이 「모름」으로 넘기기를 막았다, 11-30). alt가 있으면 바꾼 주소도 본다(기계 이름 바꾸기 — hc가 이미 새 이름을
// 보일 수 있다): 둘 가운데 하나가 살아 있으면 떠 있음, 하나가 「연결된 기계 목록에 없음」이면 끝남. 그리고 liveData·liveBounced. hc는 볼 것이 있을 때만
func liveOn(alt func(string) string, ms ...string) (live, unk []string) {
	var rows, bounced []Row
	for _, r := range readRows(Q) {
		switch {
		case r.F(qState) == "up" && has(ms, r.F(qMach)):
			rows = append(rows, r)
		case r.F(qState) == "wait" && rowMode(r) == mBounced:
			bounced = append(bounced, r)
		}
	}
	live, unk, oa := liveData()
	if len(rows) == 0 && len(bounced) == 0 && oa == "" {
		return live, unk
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
	// 운영 에이전트 실행: 그 주소의 터미널이 목록에 있으면 떠 있음(끝나면 다음 바퀴가 실행을 비운다 — 바퀴가 멈춘 동안 남은 실행은 터미널로 본다)
	if oa != "" {
		switch _, a, _ := strings.Cut(oa, " "); {
		case !termsOK:
			unk = append(unk, "운영 에이전트("+a+" — hc ls 못 읽음)")
		case liveAt(terms, a):
			live = append(live, "운영 에이전트("+a+")")
		}
	}
	// 반송됨 대기 줄: 줄 주소는 「-」로 비웠지만 반송 전 실행(시도 기록의 마지막 주소)이 아직 살아 있을 수 있다 — 끝났거나 연결 모름이면 안 센다
	for _, r := range bounced {
		a, m := liveTry(r)
		if a == "" || !has(ms, m) {
			continue
		}
		switch v := stLive(terms, termsOK, conn, connKnown, a, r.F(qName)); {
		case !termsOK:
			unk = append(unk, r.F(qName)+"(반송 전 실행 — hc ls 못 읽음)")
		case v != "" && !strings.HasPrefix(v, "?"):
			live = append(live, r.F(qName)+"(반송 전 실행)")
		}
	}
	return live, unk
}

// liveData: 이 데이터 폴더를 쓰며 도는 것 — 착지 뒤 명령(실행기가 잠금을 쥠·걷은 묶음 .running이 남음 — 받는 기계가 그 묶음을 다시
// 돌린다)은 떠 있음, 운영 에이전트 실행은 「<ID> <주소>」로 돌려준다(터미널은 liveOn이 본다). 상태를 못 읽으면 모름
func liveData() (live, unk []string, oa string) {
	seen := map[string]bool{}
	for _, ext := range []string{".lock", ".running"} {
		ps, _ := filepath.Glob(onlandDir() + "/*" + ext)
		for _, p := range ps {
			n := strings.TrimSuffix(filepath.Base(p), ext)
			if seen[n] {
				continue
			}
			if ext == ".lock" {
				f, busy, err := lockx.TryLock(p)
				if err == nil && !busy {
					f.Close()
					continue
				}
			}
			seen[n] = true
			live = append(live, "착지 뒤 "+n+map[string]string{".lock": "(실행기 돎)", ".running": "(걷은 묶음 .running)"}[ext])
		}
	}
	st, err := oaLoad()
	switch {
	case err != nil:
		unk = append(unk, "운영 에이전트(상태 못 읽음)")
	case st.Run != nil && st.Run.Addr == "":
		unk = append(unk, "운영 에이전트 "+st.Run.ID+"(주소 모름)")
	case st.Run != nil:
		oa = st.Run.ID + " " + st.Run.Addr
	}
	return live, unk, oa
}

// liveAt: 그 주소의 터미널이 목록에 있나(이름은 안 본다 — 운영 에이전트 터미널 이름은 띄울 명령이 정한다)
func liveAt(terms []lsTerm, addr string) bool {
	for _, t := range terms {
		if t.Addr == addr {
			return true
		}
	}
	return false
}

// liveTry: 그 줄(이름·줄 ID)의 마지막 시도 주소·기계(?·- 빼고). 없으면 빈 값
func liveTry(q Row) (addr, mach string) {
	for _, r := range readRows(DATA + "/try.tsv") {
		if a := r.F(trAddr); r.F(trName) == q.F(qName) && r.F(trRID) == q.F(qRID) && a != "" && a != "-" && a != "?" {
			addr, mach = a, r.F(trMach)
		}
	}
	return addr, mach
}
