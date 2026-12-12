package main

// 기계마다 맞추기(파일·나무·링크·base·설정·지움), 맥 지움, 표, 공개 내보내기

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"herdr-tools/internal/cksum"
	"herdr-tools/internal/ojson"
	"herdr-tools/internal/proc"
	"herdr-tools/internal/toolcfg"
)

var (
	sinCache string
	sinDone  bool
	machOS   = map[string]string{} // 맞춘 기계의 uname(릴리스 받기에 쓴다)
)

func path(k string) []string { return strings.Split(strings.TrimPrefix(k, "."), ".") }

// sin: herdr-settings-merge의 표준 입력. 기계마다 같다(예외 키·$HOME 바꿔 넣기는 herdr-settings-merge가 한다)
func sin() (string, bool) {
	if sinDone {
		return sinCache, sinCache != ""
	}
	sinDone = true
	keys, err := readJSONFile(KEYS)
	if err != nil {
		return "", false
	}
	sv, serr := readJSONFile(home + "/.claude/settings.json")
	refs := ojson.NewObject()
	for _, k := range strList(objGet(keys, "refs")) {
		c := ""
		if serr == nil {
			if v, err := ojson.GetPath(sv, path(k)); err == nil {
				c = ojson.Canon(v)
			}
		}
		refs.Set(k, cksum.Space([]byte(c+"\n")))
	}
	if serr == nil {
		if _, ok := sv.(*ojson.Object); !ok {
			serr = ojson.ErrIndex
		}
	}
	if serr != nil {
		return "", false
	}
	values := ojson.NewObject()
	for _, p := range strList(objGet(keys, "values")) {
		v, err := ojson.GetPath(sv, path(p))
		if err != nil {
			return "", false
		}
		values.Set(p, v)
	}
	hooks := []any{}
	if kh, ok := objGet(keys, "hooks").(*ojson.Object); ok {
		for _, ev := range kh.Keys {
			marks := strList(kh.M[ev])
			entries, _ := objGet(objGet(sv, "hooks"), ev).([]any)
			for _, e := range entries {
				eo, ok := e.(*ojson.Object)
				if !ok {
					continue
				}
				items, _ := eo.M["hooks"].([]any)
				for _, h := range items {
					ho, ok := h.(*ojson.Object)
					if !ok {
						return "", false
					}
					c, isStr := ho.M["command"].(string)
					hit := false
					for _, mk := range marks {
						if !isStr {
							return "", false
						}
						if strings.Contains(c, mk) {
							hit = true
						}
					}
					if !hit {
						continue
					}
					o := ojson.NewObject()
					o.Set("event", ev)
					mt := eo.M["matcher"]
					if mt == nil || mt == false {
						mt = ""
					}
					o.Set("matcher", mt)
					for _, f := range ho.Keys {
						o.Set(f, ho.M[f])
					}
					hooks = append(hooks, o)
				}
			}
		}
	}
	in := ojson.NewObject()
	in.Set("values", values)
	in.Set("hooks", hooks)
	in.Set("refs", refs)
	in.Set("home", home)
	sinCache = ojson.Compact(in)
	return sinCache, true
}

// settings: 대상 기계의 herdr-settings-merge에 넘기고 판정 줄을 옮긴다. 충돌 수를 더하고 다름 묶음(설정·도구문제:설정)을 돌려준다
func settings(m string, conf *int) string {
	if !isFile(KEYS) {
		return ""
	}
	in, ok := sin()
	if !ok {
		warn("설정 입력을 만들지 못했다 (%s·~/.claude/settings.json)", KEYS)
		return "도구문제:설정"
	}
	var opts []string
	if check {
		opts = append(opts, "--check")
	}
	for _, s := range takes {
		if s == m+":*" {
			opts = append(opts, "--take", "*")
		} else if strings.HasPrefix(s, m+":") {
			if k := s[len(m)+1:]; !unitKey(k) && !treespec(k) {
				opts = append(opts, "--take", k)
			}
		}
	}
	args := append([]string{"exec", "-i", "--on", m, "--", "env", "HERDR_MACHINE=" + m,
		"sh", "-c", `x=$HOME/.local/bin/herdr-settings-merge; [ -x "$x" ] || exit 127; exec "$x" "$@"`, "_"}, opts...)
	c := exec.Command("hc", args...)
	var serr bytes.Buffer
	c.Stdin, c.Stderr = strings.NewReader(in+"\n"), &serr
	out, r := output(c)
	c0, wrote, sdiff := *conf, false, ""
	for _, l := range splitLines(out) {
		l = strings.TrimLeft(l, " \t")
		s, rest := l, ""
		if i := strings.IndexAny(l, " \t"); i >= 0 {
			s, rest = l[:i], strings.TrimLeft(l[i:], " \t")
		}
		switch s {
		case "충돌":
			say("충돌 %s %s", m, rest)
			*conf++
		case "씀":
			if check {
				say("%s 다름 %s", m, rest)
			} else {
				say("%s 씀 %s", m, rest)
			}
			wrote = true
		case "예외", "참고":
			say("%s %s %s", m, s, rest)
		}
	}
	if check && wrote {
		sdiff = "설정"
	}
	realErr := strings.TrimSpace(serr.String()) != ""
	bad := false
	switch r {
	case 0:
	case 1: // 충돌이 아니고, --check의 다름(표준 오류 없음)도 아니면 도구 문제
		if *conf > c0 || (check && wrote && !realErr) {
			break
		}
		bad = true
	case 127:
		warn("%s에 ~/.local/bin/herdr-settings-merge가 없다 (설정을 맞추지 않음)", m)
		sdiff = "도구문제:설정"
	default:
		bad = true
	}
	if bad {
		sdiff = "도구문제:설정"
	}
	for _, l := range splitLines(serr.String()) {
		fmt.Fprintf(os.Stderr, "herdr-sync: %s: %s\n", m, l)
	}
	return sdiff
}

// queryLive: 1. 기계마다 조회(쓰기 전) — 릴리스가 리눅스 기계에 갈 도구를 알게(machOS).
// 연결 실패·sh 없음·Darwin·Linux 아닌 기계는 줄만 남기고 빼며, 맞출 기계(live)와 그 조회(qs)를 돌려준다
func queryLive(machines []string) (map[string]*qres, []string) {
	qs := map[string]*qres{}
	var live []string
	for _, m := range machines {
		q, ok := query(m)
		if !ok {
			if q.nosh { // 종료 코드에 넣지 않는다
				rows += m + ": 건너뜀 (sh 없음 — Windows 등)\n"
				result(m, "건너뜀")
				continue
			}
			warn("%s 연결 실패", m)
			row(m, []string{"연결"}, 0)
			continue
		}
		// Darwin·Linux가 아니면 쓰기·지움·링크·base·설정을 하나도 하지 않는다 (--take로 집어도)
		if q.O != "Darwin" && q.O != "Linux" {
			rows += m + ": 건너뜀 (OS " + orUnknown(q.O) + ")\n"
			result(m, "건너뜀")
			continue
		}
		machOS[m] = q.O
		qs[m] = q
		live = append(live, m)
	}
	return qs, live
}

func syncMachines(machines []string, mq *qres) {
	MS, MRM := mq.C, mq.RM
	dropSnaps()          // 보낼 본문은 이 조회 뒤에 잰다(저장소 맞추기 때 잰 것은 버림)
	deployReached = true // 배포 기록(deploylog.go)
	qs, live := queryLive(machines)
	// 2. 릴리스(맥에서 짓고 올림 — 공개 내보내기는 pinCommit이 앞서 했다), 3. 맥 바이너리 — 기계 맞추기보다 먼저: 새 본체가 깔린 뒤에 설정(훅 명령)·지움(옛 포장)이 온다
	rel := binsPrepare(func(s string) { fmt.Fprintf(os.Stderr, "!!! herdr-sync: %s !!!\n", s) })
	mbd, macBins := installBins(LOCAL, "Darwin", rel, &rconf)
	rdiff = append(rdiff, mbd...)
	for _, m := range live {
		q := qs[m]
		var diffs, bp, wm, cf, wk []string
		var wi, links []int
		conf := 0
		shown := map[string]bool{}
		for i, u := range U {
			if !targets(u.t, m, q.O) {
				continue
			}
			k, mv, c, b := u.k, MS[i], q.C[i], q.B[i]
			if strings.HasSuffix(k, "@") { // 링크는 쓰기 뒤에 (가리킬 곳을 이번에 쓸 수 있다)
				links = append(links, i)
				continue
			}
			switch mv {
			case "-", "~", "?", "L", "G": // 맥에 없는 것은 맞추지 않는다 (지울 것은 지움 줄로)
				continue
			}
			switch c {
			case "~": // Codex 지침이 없는 기계
				continue
			case "!":
				warn("%s ~/%s에 '<!-- User customizations -->' 줄이 없다", m, strings.SplitN(k, "#", 2)[0])
				diffs = append(diffs, u.b)
				continue
			case "L":
				if !shown[q.L[i]] {
					say("건너뜀 %s %s (링크 — 따라가지 않음)", m, q.L[i])
					shown[q.L[i]] = true
					unCmp[m]++
				}
				continue
			case "G":
				say("건너뜀 %s %s (7MB 넘음)", m, k)
				unCmp[m]++
				continue
			}
			if c == mv {
				if b != mv {
					bp = append(bp, k+"\t"+mv)
				}
				continue
			}
			// 3-way는 내용(crc.크기)으로 본다: 내용이 맥과 같고 실행 권한만 다르면 충돌이 아니라 씀이다
			if sigBody(c) != sigBody(mv) && sigBody(c) != sigBody(b) && !spec(takes, m, k) { // 그 기계가 실행 권한만 바꾼 것도 따로 고침이 아니다
				if u.tree {
					cf = append(cf, k+"\t"+c)
				} else {
					v := macval(i)
					cur := TMP + "/cur"
					if f, err := os.Create(cur); err == nil {
						r := on(m, false, "r", k)
						r.Stdout, r.Stderr = f, nil
						run(r)
						f.Close()
					}
					say("충돌 %s %s (%d줄 다름)", m, k, lines(v, cur))
				}
				conf++
				continue
			}
			wk = append(wk, k)
			if check {
				say("%s 다름 %s", m, k)
				diffs = append(diffs, u.b)
				continue
			}
			if u.tree {
				if s := treeSnap(i, mv); s != "" { // 다섯째 칸 = 조회 때 서명: 그사이 그 기계에서 바뀌었으면 조각이 쓰지 않고 C(충돌)
					wm = append(wm, k+"\t"+sigx(mv)+"\t"+s+"\t"+k+"\t"+c)
					wi = append(wi, i)
				} else {
					warn("%s %s 쓰기 실패 (%s 값을 읽지 못했다)", m, k, LOCAL)
					diffs = append(diffs, u.b)
				}
				continue
			}
			want := macsig(i, mv) // 보내는 스냅샷의 서명(조회 뒤 바뀌었어도 본문과 맞게)
			in, err := os.Open(macval(i))
			wrc := -1
			if want != "" && err == nil { // 끝 인자 = 조회 때 서명: 그사이 그 기계에서 바뀌었으면 조각이 쓰지 않고 7(충돌)
				wrc = runIn(on(m, true, "w", k, sigx(mv), want, STAMP, c), in, nil)
			}
			if wrc == 0 {
				say("%s 씀 %s", m, k)
			} else if wrc == 7 {
				say("충돌 %s %s (조회 뒤 그 기계에서 바뀜 — 덮지 않음)", m, k)
				conf++
			} else {
				warn("%s %s 쓰기 실패", m, k)
				diffs = append(diffs, u.b)
			}
			if in != nil {
				in.Close()
			}
		}
		// 나무 파일: 충돌 내용 읽기와 쓰기는 7MB 아래 묶음마다 hc 한 번 (파일 수가 아니라 바이트에 비례, 평소 한 번)
		if len(cf) > 0 {
			cd := TMP + "/cur.d"
			os.RemoveAll(cd)
			os.Mkdir(cd, 0o700)
			for _, ch := range chunks(cf, 2) {
				var keys []string
				for _, l := range ch {
					keys = append(keys, field(l, 1))
				}
				t := on(m, true, "T")
				t.Stdin = bytes.NewReader(joinLines(keys))
				x := exec.Command("tar", "-xf", "-")
				x.Dir = cd
				pipeline(nil, t, x, nil)
			}
			for _, l := range cf {
				k := field(l, 1)
				say("충돌 %s %s (%d줄 다름)", m, k, lines(home+"/"+k, cd+"/"+k))
			}
		}
		if len(wm) > 0 {
			var wo bytes.Buffer
			for n, ch := range chunks(wm, 3) {
				pre, tar := wpack(TMP+"/ts", ch, fmt.Sprintf("wm%d.src", n)) // 스냅샷(treeSnap)에서
				// 파일마다 W를 찍은 뒤 base 쓰기에서 실패해도 조각은 0이 아니다 — 그 기계를 같음으로 보이지 않는다(gofix-ops B09)
				if p, c := pipeline(pre, tar, on(m, true, "W", STAMP), &wo); p != 0 || c != 0 {
					warn("%s 나무 쓰기 묶음이 실패로 끝났다 (보냄 %d · 받음 %d — base를 못 적었을 수 있다)", m, p, c)
					diffs = append(diffs, "base")
				}
			}
			for j, r := range wres(wm, wo.String()) {
				if r[0] == "ok" {
					say("%s 씀 %s", m, r[1])
				} else if r[0] == "conflict" {
					say("충돌 %s %s (조회 뒤 그 기계에서 바뀜 — 덮지 않음)", m, r[1])
					conf++
				} else {
					warn("%s %s 쓰기 실패 (%s)", m, r[1], r[2])
					diffs = append(diffs, U[wi[j]].b)
				}
			}
		}
		there := func(p string) bool { // 그 기계에 있거나, 이번에 그 아래에 쓸 파일이 있다 (링크 대상)
			if q.Y[p] {
				return true
			}
			for _, k := range wk {
				if k == p || strings.HasPrefix(k, p+"/") {
					return true
				}
			}
			return false
		}
		for _, i := range links {
			u := U[i]
			k, c, want := u.k, q.C[i], q.H+"/"+u.r
			if c == want {
				continue
			}
			if c != "-" && !spec(takes, m, k) {
				say("충돌 %s %s (링크가 아니거나 다른 곳을 가리킨다: %s)", m, k, c)
				conf++
				continue
			}
			if !there(u.r) {
				say("건너뜀 %s %s (가리킬 곳 없음)", m, k)
				continue
			}
			if check {
				say("%s 다름:링크 %s", m, k)
				diffs = append(diffs, u.b)
				continue
			}
			if c == "-" || runIn(on(m, false, "d", k, STAMP), nil, nil) == 0 {
				switch runIn(on(m, false, "l", k, u.r), nil, nil) {
				case 0:
					say("%s 씀 %s", m, k)
				case 3:
					say("건너뜀 %s %s (가리킬 곳 없음)", m, k)
				default:
					warn("%s %s 링크를 만들지 못했다", m, k)
					diffs = append(diffs, u.b)
				}
			} else {
				warn("%s %s 링크를 만들지 못했다", m, k)
				diffs = append(diffs, u.b)
			}
		}
		if !check && len(bp) > 0 && runIn(on(m, true, "B"), bytes.NewReader(joinLines(bp)), nil) != 0 {
			warn("%s base를 쓰지 못했다", m)
			diffs = append(diffs, "base") // 다음 실행이 다시 적는다 — 그때까지 같음이 아니다(B09)
		}
		// 바이너리(파일·Go 소스를 맞춘 뒤 — 그 기계에서 지을 때 그 소스를 쓴다) → 설정 → 지움. 바이너리를 다 못 깔면 설정·지움을 미룬다
		bd, binOK := installBins(m, q.O, rel, &conf)
		diffs = append(diffs, bd...)
		if !binOK && !check {
			row(m, diffs, conf)
			continue
		}
		diffs = append(diffs, settings(m, &conf))
		for j, k := range RMK {
			if !targets(RMT[j], m, q.O) || !q.RM[k] {
				continue
			}
			switch {
			case check:
				say("%s 다름:지움 %s", m, k)
				diffs = append(diffs, "지움")
			case runIn(on(m, false, "d", k, STAMP), nil, nil) == 0:
				say("%s 지움 %s", m, k)
			default:
				warn("%s %s 지우기 실패", m, k)
				diffs = append(diffs, "지움")
			}
		}
		residentNote(m, &diffs) // 바이너리를 다 깐 뒤 — 옛 판으로 도는 상주(resident.go)
		row(m, diffs, conf)
	}
	// 맥에서 지울 것 (지움 줄은 대상이 무엇이든 맥을 포함한다). 맥 바이너리를 다 못 깔았으면 미룬다
	for _, k := range RMK {
		if !MRM[k] || (!macBins && !check) {
			continue
		}
		switch {
		case check:
			say("%s 다름:지움 %s", LOCAL, k)
			rdiff = append(rdiff, "지움")
		case run(mac("d", k, STAMP)) == 0:
			say("%s 지움 %s", LOCAL, k)
		default:
			warn("%s %s 지우기 실패", LOCAL, k)
			rdiff = append(rdiff, "지움")
		}
	}
	if macBins || check {
		residentNote(LOCAL, &rdiff)
	}
	saved := rows
	rows = ""
	if check {
		macrow()
	} else {
		row(LOCAL, rdiff, rconf)
	}
	fmt.Print(rows + saved)
	if rel != nil && macBins && !check { // 맥은 새 판을 깔았는데 바이너리를 못 깐 워커
		var old []string
		for _, m := range live {
			if len(binLost[m]) > 0 {
				old = append(old, m)
			}
		}
		if l := halfLine(rel.c12, old, nil); l != "" {
			fmt.Println(l)
		}
	}
}

// publish: 설정 publish.repo가 있으면 범용 저장소(저장소 맞추기는 끝남)를 공개 저장소로 내보낸다(herdr-tools-publish, 기록 없이·검사 뒤).
// 돌려주는 것: 게시기가 검사·내보낸 커밋(성공 때만)과 publish.repo — 릴리스는 그 커밋으로 짓는다(release.go).
// 기계 맞추기와 별개라, 실패해도 크게 경고만 하고 종료 코드는 바꾸지 않는다.
// 게시기는 이 바이너리 곁(~/.local/bin)의 herdr-tools-publish, 없으면 PATH
func publish(pubwarn func(string)) (checked, pub string) {
	pub, err := toolcfg.Lookup(CONF, "publish.repo", "", os.Stderr)
	if err != nil {
		pubwarn(fmt.Sprintf("개인 설정을 읽지 못해 공개 저장소 내보내기를 건너뜀 (%s/config)", CONF))
		return "", ""
	}
	if pub == "" {
		return "", ""
	}
	tool := "herdr-tools-publish"
	if self, err := os.Executable(); err == nil {
		if p := filepath.Join(filepath.Dir(self), tool); isFile(p) {
			tool = p
		}
	}
	res := TMP + "/published"
	c := exec.Command(tool)
	c.Env = append(os.Environ(), "HERDR_TOOLS_CONFIG="+CONF, "HERDR_TOOLS_REPO="+REPO, "HERDR_TOOLS_PUBLISH_RESULT="+res)
	c.Stdout, c.Stderr = os.Stdout, os.Stderr
	// 게시기의 수명도 sync가 쥔다(재감사 ops R-09): 따로 무리로 기다려 sync가 신호를 받으면 StopCurrent가 게시기에 TERM을 보내고 끝날
	// 때까지 기다린다(옛 판: 상한 없는 bash라 무리 밖 — sync가 -15로 끝난 뒤에도 게시기 push가 돌았다). 게시기는 띄우기 전에 고아
	// 기록(pid·시작 시각·이 실행)에 오른다 — sync가 SIGKILL로 죽으면 다음 실행의 orphansLeft가 그 게시기를 거두거나, 소유를 모르면
	// 끝날 때까지 75로 미룬다(재감사 2바퀴 ops R-204, proc P3)
	if proc.WaitMax(c, "", 0) != 0 {
		pubwarn("공개 저장소 내보내기 실패 — herdr-tools-publish 출력을 보고 고친 뒤 herdr-tools-publish를 다시. 바이너리는 기계마다 짓는다")
		return "", pub
	}
	if b, err := os.ReadFile(res); err == nil {
		checked = strings.TrimSpace(string(b))
	}
	return checked, pub
}
