package main

// 착지 실패의 실패 줄을 반송 글에(ht-land-fail-logs, 2026-12-01 — 한 저장소 착지가 go-test 묶음 둘에서 실패했는데 반송 글에는 로그
// 경로뿐이고, 그 로그의 실패 줄에는 묶음 하나의 시험만 있어 다른 묶음의 실패를 「전체 시험을 다시 돌려 보라」로 넘겨야 했다).
// 실패 줄을 모으는 곳은 하나 — 착지(hc-lane land, cmd/hc-lane/landlog.go lfail)가 출력 끝에 찍는 「실패 줄」 묶음(검증 로그 묶음마다
// 「[<묶음>] 」, 통과한 작업 로그는 뺌)과 「검증 로그 폴더」 줄(실패 때 상태 폴더에 남긴 로그 — 착지 작업 트리를 치워도 남는다)이다.
// 병합기는 그것을 착지 로그(병합기 기계 착지는 그 출력 전부, 워커 착지는 그 로그 끝 — 묶음이 끝에 있어 늘 든다)에서 읽기만 한다.

import (
	"bufio"
	"fmt"
	"os"
	"regexp"
	"strings"
)

const (
	lfHead  = "hc-lane land: 실패 줄("       // 착지의 실패 줄 묶음 머리
	lfDir   = "hc-lane land: 검증 로그 폴더 "   // 그 묶음 뒤 남긴 검증 로그 폴더(「 (」 앞까지가 경로)
	lfOther = "hc-lane land: "            // 묶음 끝(그 밖의 착지 줄)
	lfWork  = "hc-lane merger: 워커 착지 로그 " // landLogTail이 워커 로그 끝 뒤에 적는 줄 — 「<기계>:<경로>」
)

// landFails: 착지 로그 path의 마지막 「실패 줄」 묶음의 줄들과 남긴 검증 로그 폴더들(워커 착지면 「<기계>:<경로>」). 없거나 못 읽으면 빈 값
func landFails(path string) ([]string, []string) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil
	}
	defer f.Close()
	var fails, dirs []string
	in, mach := false, false
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		l := sc.Text()
		switch {
		case strings.HasPrefix(l, lfHead):
			fails, dirs, in, mach = nil, nil, true, false
		case strings.HasPrefix(l, lfDir):
			in = false
			if d, _, _ := strings.Cut(strings.TrimPrefix(l, lfDir), " ("); d != "" { // 경로 뒤 「 (로그만 남김 …)」
				dirs = append(dirs, d)
			}
		case strings.HasPrefix(l, lfOther):
			in = false
		case strings.HasPrefix(l, lfWork) && !mach: // 이 묶음은 워커 출력 — 폴더는 그 기계에 있다
			mach = true
			if m, _, ok := strings.Cut(strings.TrimPrefix(l, lfWork), ":"); ok && m != "" {
				for i := range dirs {
					dirs[i] = m + ":" + dirs[i]
				}
			}
		case in && strings.TrimSpace(l) != "":
			fails = append(fails, l)
		}
	}
	return fails, dirs
}

var (
	goFailRe  = regexp.MustCompile(`--- FAIL: (\S+)`)
	pkgFailRe = regexp.MustCompile(`^FAIL\s+(\S+)`)
)

// failItem: 실패 줄 한 줄 → 묶음 이름(「[<묶음>] 」 머리, 없으면 빈 값)과 짧은 글(go 시험 이름 · 「FAIL <꾸러미>」 · 그 밖은 60바이트)
func failItem(l string) (string, string) {
	tag := ""
	if r, ok := strings.CutPrefix(l, "["); ok {
		if t, rest, ok := strings.Cut(r, "] "); ok {
			tag, l = t, rest
		}
	}
	l = strings.TrimSpace(l)
	if m := goFailRe.FindStringSubmatch(l); m != nil {
		return tag, m[1]
	}
	if m := pkgFailRe.FindStringSubmatch(l); m != nil {
		return tag, "FAIL " + m[1]
	}
	return tag, bcut(60, flat(l))
}

// failNote: 반송 글에 붙일 실패 줄 요약(앞 「 · 」 포함, room 바이트 안쪽) — 「 · 실패 줄 N개(묶음 a·b): a 시험·시험·+k / b 시험 / 외 k줄,
// 검증 로그 폴더 <폴더>」. 묶음 이름을 먼저(잘려도 남게), 시험은 묶음마다 돌아가며 들어가는 만큼, 폴더는 남은 자리가 있을 때만(로그에도
// 있다). 실패 줄 묶음이 없거나 비었으면 빈 값
func failNote(lg string, room int) string {
	fails, dirs := landFails(lg)
	if len(fails) == 0 {
		return ""
	}
	var tags []string
	items := map[string][]string{}
	for _, l := range fails {
		t, it := failItem(l)
		if _, ok := items[t]; !ok {
			tags = append(tags, t)
		}
		items[t] = append(items[t], it)
	}
	var named []string
	for _, t := range tags {
		if t != "" {
			named = append(named, t)
		}
	}
	s := fmt.Sprintf(" · 실패 줄 %d개", len(fails))
	if len(named) > 0 {
		s += "(묶음 " + strings.Join(named, "·") + ")"
	}
	s += ":"
	// 묶음마다 돌아가며 한 줄씩 자리에 넣는다(한 묶음의 실패가 많아도 다른 묶음의 시험이 보이게). 「·+<k>」·「 / 외 <k>줄」 자리를 남긴다
	show, cost := make([]int, len(tags)), len(s)+8*len(tags)
fill:
	for round := 0; ; round++ {
		more := false
		for gi, t := range tags {
			if show[gi] != round || round >= len(items[t]) {
				continue
			}
			add := len(items[t][round]) + len("·")
			if round == 0 {
				add += len(" / ") + len(t)
			}
			if cost+add > room {
				break fill
			}
			cost += add
			show[gi]++
			more = true
		}
		if !more {
			break
		}
	}
	hidden, first := 0, true
	for gi, t := range tags {
		if show[gi] == 0 {
			hidden += len(items[t])
			continue
		}
		if !first {
			s += " /"
		}
		first = false
		if t != "" {
			s += " " + t
		}
		s += " " + strings.Join(items[t][:show[gi]], "·")
		if k := len(items[t]) - show[gi]; k > 0 {
			s += fmt.Sprintf("·+%d", k)
		}
	}
	if hidden > 0 {
		s += fmt.Sprintf(" / 외 %d줄", hidden)
	}
	if len(dirs) > 0 && len(s)+len(dirs[0])+len(", 검증 로그 폴더 ") <= room {
		s += ", 검증 로그 폴더 " + dirs[0]
	}
	return s
}
