package main

// 받는 기계 준비 점검(docs/ops/control-host.md 「받는 기계 준비」): 대기열을 따라 제어 기계에서 도는 설정 명령 — 착지 뒤 명령(on-land)·
// PR 작성자 토큰(pr_token_cmd)·사람 리뷰의 me(손잡이 pr_human)·운영 에이전트(ops_agent_launch·틀)·NAS 참조 클론(sweep.nas_ref_repo) — 이
// 그 기계에서 돌 수 있는지 sh 한 번으로 본다. 고치지 않고 빠진 것마다 한 줄을 찍을 뿐 넘김을 막지 않는다(넘긴 뒤 처음 착지에서야 드러나던 것).
// 넘긴 뒤 이 기계 launchd에 대기열 지킴이가 남아 있는지도 본다(남으면 60초마다 hc-fill-watch를 띄웠다 닫는다)

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"herdr-tools/internal/knob"
	"herdr-tools/internal/toolcfg"
)

// ctlReadySh: $@ = <종류> <폴더> <값> 셋씩. 한 점검마다 한 줄(ok·no·no <종료>·= <로그인>), 끝에 end. 토큰은 셸 안에서만 본다(찍지 않는다).
// PATH 앞에 ~/.local/bin(대기열이 부르는 도구 자리 — client.go 넘김과 같은 꼴), @cfg/는 그 기계의 설정 폴더. cmd의 낱말은 그 기계 셸로
// 펼친다(eval — "$HOME/bin/x" 꼴, 설정 명령은 어차피 그 기계 sh -c로 돈다)
const ctlReadySh = `PATH="$HOME/.local/bin:$PATH"
cfg=${HERDR_TOOLS_CONFIG:-$HOME/.config/herdr-tools}
ex() { case $1 in "~") printf '%s' "$HOME";; "~/"*) printf '%s' "$HOME/${1#"~/"}";; "@cfg/"*) printf '%s' "$cfg/${1#"@cfg/"}";; *) printf '%s' "$1";; esac; }
while [ $# -ge 3 ]; do
  k=$1; d=$(ex "$2"); v=$3; shift 3
  case $k in
  dir) if [ -d "$(ex "$v")" ]; then r=ok; else r=no; fi;;
  file) if [ -f "$(ex "$v")" ]; then r=ok; else r=no; fi;;
  cmd) if (cd "$d" 2>/dev/null || cd; eval "w=\"$v\"" && command -v "$w") >/dev/null 2>&1; then r=ok; else r=no; fi;;
  run) t=$(cd "$d" 2>/dev/null || cd; sh -c "$v" 2>/dev/null </dev/null); c=$?; if [ $c -eq 0 ] && [ -n "$t" ]; then r=ok; else r="no $c"; fi;;
  login) r="= $(gh api user --jq .login 2>/dev/null </dev/null | head -n 1)";;
  *) r=no;;
  esac
  echo "$r"
done
echo end`

// ctlProbe: 점검 하나 — sh 인자 셋과 빠졌을 때의 글
type ctlProbe struct{ kind, dir, val, miss string }

// ctlAssign: 명령 줄 앞의 환경 넣기(FOO=1)
var ctlAssign = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)

// ctlFirst: sh 명령 줄의 첫 실행 파일. shortcut: 첫 낱말만 본다(&&·| 뒤 명령, hc run -- 안의 CLI는 안 봄) — 빠지는 일이 잦으면 sh 파서로
func ctlFirst(c string) string {
	for _, w := range strings.Fields(c) {
		if !ctlAssign.MatchString(w) {
			return strings.Trim(w, `"'`)
		}
	}
	return ""
}

// ctlProbes: 기계 m이 제어 기계가 되면 그 기계에서 도는 설정 명령의 점검들(설정은 모든 기계가 같다 — 이 기계 설정으로 짠다)과
// sh 없이 아는 빠진 줄(설정 줄 자체가 없음)
func ctlProbes(m string) (ps []ctlProbe, miss []string) {
	for _, l := range confLines {
		f := fields(l)
		if len(f) < 4 || f[0] != "on-land" {
			continue
		}
		name, p, c := f[1], f[2], restAfter(l, 3)
		repo := repoOf(p, m)
		if repo == "" {
			miss = append(miss, fmt.Sprintf("on-land %s — 설정에 「repo %s %s <폴더>」 줄이 없다(착지 뒤 명령을 그 폴더에서 돌린다)", name, p, m))
			continue
		}
		ps = append(ps,
			ctlProbe{"dir", "~", repo, fmt.Sprintf("on-land %s — 폴더(%s)가 %s에 없다", name, repo, m)},
			ctlProbe{"cmd", repo, ctlFirst(c), fmt.Sprintf("on-land %s — 명령(%s)이 %s에 없다(설정 on-land 줄을 고치거나 그 기계에 깐다. 아니면 착지마다 「착지 뒤 %s 실패」 막힘)", name, ctlFirst(c), m, name)})
	}
	if c := conf("pr_token_cmd"); c != "" {
		ps = append(ps, ctlProbe{"run", "~", c, fmt.Sprintf("pr_token_cmd가 %s에서 토큰을 내놓지 못한다 — PR 거울이 「토큰을 내놓지 못했다」 알림을 내고 그 기계 기본 gh 로그인으로 연다", m)})
	}
	if c := confRaw(oaLaunchK); c != "" {
		ps = append(ps, ctlProbe{"cmd", "~", ctlFirst(c), fmt.Sprintf("%s의 명령(%s)이 %s에 없다 — 운영 에이전트를 못 띄운다", oaLaunchK, ctlFirst(c), m)})
	}
	for _, p := range oaProfiles() { // 손잡이 ops_agent_profile — 프로필 틀(agent.<이름>)의 명령
		if v, _, _ := toolcfg.Get(toolcfg.Dir(), "agent."+p); ctlFirst(v) != "" {
			ps = append(ps, ctlProbe{"cmd", "~", ctlFirst(v), fmt.Sprintf("ops_agent_profile %s의 명령(%s)이 %s에 없다 — 그 프로필로 운영 에이전트를 못 띄운다", p, ctlFirst(v), m)})
		}
	}
	if confRaw(oaLaunchK) != "" || len(oaProfiles()) > 0 {
		ps = append(ps, ctlProbe{"file", "~", "@cfg/" + oaTmpl, fmt.Sprintf("운영 에이전트 틀(%s)이 %s의 설정 폴더에 없다(틀이 시키는 명령도 그 기계에 있어야 한다)", oaTmpl, m)})
	}
	// NAS 보관 기계가 옮겨 가는 쪽(옛 제어 기계)이거나 이미 받는 기계면 참조 클론이 받는 기계에 있어야 한다 — 없으면 날마다 hc-nas-unknown 막힘(지우지는 않음)
	if h := knobAny("nas_retention_host"); h == m || h == LOCAL {
		v, _, _ := toolcfg.Get(toolcfg.Dir(), "sweep.nas_ref_repo")
		f := strings.Fields(v)
		for i := 0; i+1 < len(f); i += 2 {
			ps = append(ps, ctlProbe{"dir", "~", f[i+1], fmt.Sprintf("sweep.nas_ref_repo %s의 클론(%s)이 %s에 없다 — NAS 보관 기계(nas_retention_host %s)를 %s로 두면 날마다 hc-nas-unknown 막힘", f[i], f[i+1], m, h, m)})
		}
	}
	return ps, miss
}

// ctlProbeRun: 점검들을 m에서(here면 이 기계 sh) — 점검마다 결과 줄. 못 돌리면 nil과 종료 코드
func ctlProbeRun(m string, here bool, ps []ctlProbe) ([]string, int) {
	a := []string{"-c", ctlReadySh, "_"}
	for _, p := range ps {
		a = append(a, p.kind, p.dir, p.val)
	}
	c := Cmd{Name: "sh", Args: a, Max: 120 * time.Second}
	if !here {
		c = Cmd{Name: "hc", Args: append([]string{"exec", "--timeout", "120", "--on", m, "--", "sh"}, a...)}
	}
	out, rc := c.Run()
	ls := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if rc != 0 || len(ls) != len(ps)+1 || ls[len(ps)] != "end" {
		if rc == 0 {
			rc = 1
		}
		return nil, rc
	}
	return ls[:len(ps)], 0
}

// ctlReady: 기계 m의 준비 점검 줄들 — 빠진 것마다 「<head> 준비 안 됨: …」, 다 있으면 한 줄, 점검할 설정이 없으면 없음. here면 이 기계(status),
// 아니면 받는 기계(hc exec)이고 손잡이 pr_human의 me(대기열 기계의 gh 로그인)가 두 기계에서 같은지도 본다
func ctlReady(head, m string, here bool) []string {
	ps, out := ctlProbes(m)
	me := !here && has(phAllow(), "me")
	if me {
		ps = append(ps, ctlProbe{"login", "~", "-", ""})
	}
	n := len(ps) + len(out)
	if n == 0 {
		return nil
	}
	for i := range out {
		out[i] = head + " 준비 안 됨: " + out[i]
	}
	if len(ps) > 0 {
		rs, rc := ctlProbeRun(m, here, ps)
		if rs == nil {
			return append(out, fmt.Sprintf("%s 준비: 모름(%s에서 점검을 못 돌림, 종료 %d) — 넘기기 전에 다시 본다", head, m, rc))
		}
		for i, p := range ps {
			if p.kind == "login" {
				if l := ctlLoginDiff(rs[i], m); l != "" {
					out = append(out, head+" 준비 안 됨: "+l)
				}
			} else if rs[i] != "ok" {
				out = append(out, head+" 준비 안 됨: "+p.miss)
			}
		}
	}
	if len(out) == 0 {
		return []string{fmt.Sprintf("%s 준비: 점검 %d개 모두 있음", head, n)}
	}
	return out
}

// ctlLoginDiff: 받는 기계 gh 로그인 줄(= <로그인>)이 이 기계와 다르면 바꿀 손잡이 글(같으면 빈 글)
func ctlLoginDiff(there, m string) string {
	rs, _ := ctlProbeRun("", true, []ctlProbe{{"login", "~", "-", ""}})
	here := ""
	if rs != nil {
		here = strings.TrimSpace(strings.TrimPrefix(rs[0], "="))
	}
	there = strings.TrimSpace(strings.TrimPrefix(there, "="))
	if here == there && here != "" {
		return ""
	}
	if here == "" {
		return fmt.Sprintf("손잡이 pr_human의 me — 이 기계 gh 로그인을 몰라 %s(%s)와 견주지 못한다. me를 로그인 이름으로 바꿔 둔다", m, dash(there))
	}
	v := strings.Split(strings.ReplaceAll(conf("pr_human"), " ", ""), ",")
	for i := range v {
		if v[i] == "me" {
			v[i] = here
		}
	}
	return fmt.Sprintf("손잡이 pr_human의 me — %s의 gh 로그인은 %s, 이 기계는 %s라 사람 리뷰를 다른 계정으로 읽는다. 바꿀 값: pr_human %s", m, dash(there), here, strings.Join(v, ","))
}

// ctlProto: 넘겨받기 약속의 판 — 받는 기계 hc-fill --version handoff가 이 글을 찍어야 넘긴다(재감사 2-바: 옛 판 기계로 넘기면 「준비: 모두
// 있음」으로 끝난 뒤 add·control·_jot가 종료 2). 묻는 길은 --version — 어느 판에서나 그 기계가 답한다(control 하위 명령은 클라이언트 모드 판이
// 보낸 기계로 되넘겨 새 판 답이 왔다, 감사 atpc7w1 중간 1). 받는 쪽이 지킬 것(넘김 표식 HC_FILL_FWD·control은 친 기계에서·_in·_jot·
// 조각 받기)이 바뀌면 올린다
const ctlProto = "hc-fill-handoff 1"

// ctlPeerSh: 받는 기계에서 — 집 경로(묶음 안 지시문 경로를 그 기계 DATA로 고친다)와 그 기계 hc-fill의 넘겨받기 판. 끝에 end
const ctlPeerSh = `PATH="$HOME/.local/bin:$PATH"
printf 'home %s\n' "$HOME"
p=$(hc-fill --version handoff 2>/dev/null </dev/null | head -n 1)
printf 'proto %s\n' "${p:--}"
echo end`

// ctlPeer: 받는 기계 m의 집 경로와 넘겨받기 판(hc exec 한 번). 못 물으면 빈 값과 종료 코드
func ctlPeer(m string) (home, proto string, rc int) {
	out, rc := (Cmd{Name: "hc", Args: []string{"exec", "--timeout", "120", "--on", m, "--", "sh", "-c", ctlPeerSh}}).Run()
	ls := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if rc != 0 || len(ls) != 3 || ls[2] != "end" || !strings.HasPrefix(ls[0], "home /") || !strings.HasPrefix(ls[1], "proto ") {
		if rc == 0 {
			rc = 1
		}
		return "", "", rc
	}
	return strings.TrimPrefix(ls[0], "home "), strings.TrimPrefix(ls[1], "proto "), 0
}

// ctlPeerWhy: 받는 기계로 넘기면 안 되는 까닭(없으면 빈 글)과 종료 코드(모름 75·옛 판 1)
func ctlPeerWhy(m, proto string, rc int) (string, int) {
	switch {
	case rc != 0:
		return fmt.Sprintf("받는 기계 %s에 집 경로·hc-fill 판을 묻지 못했다(종료 %d)", m, rc), 75
	case proto != ctlProto:
		return fmt.Sprintf("받는 기계 %s의 hc-fill이 넘겨받기를 모르는 판이다(--version handoff → %q, 이 판은 %q) — 새 판을 그 기계에 먼저 깐다(docs/ops/control-host.md 차례 1)", m, proto, ctlProto), 1
	}
	return "", 0
}

// ctlKnobLoss: 넘기면 이 기계 도구(hc-lane watch의 대표 지휘·알림 갈래 등)가 잃는 손잡이 — 저장 파일은 받는 기계로 옮겨 가고, 이 기계는
// 개인 설정 sweep.knobs_repo 클론의 원격 참조로 읽는다(knob.Local). 그 키가 없는데 저장 파일에만 있는 원격 손잡이가 있으면 까닭 글(없으면 빈 글).
// 넘긴 뒤 이 기계에서 지휘 watch가 돌 때만 본다 — 이 기계에 hc-lane 지휘 기록(coord.*)이 없으면(받았던 제어 기계가 되돌려 보냄 등) 잃는 값이
// 없다(감사 atpc7w1 중간 3: 되돌리기를 거짓으로 거절했다)
func ctlKnobLoss() string {
	if cs, _ := filepath.Glob(hcLaneDir() + "/coord.*"); len(cs) == 0 {
		return ""
	}
	if v, ok, err := toolcfg.Get(toolcfg.Dir(), "sweep.knobs_repo"); err == nil && ok && v != "" {
		return ""
	}
	es, err := knob.Load(knob.Path(HOME))
	if err != nil {
		return "" // 깨진 저장 파일은 지금도 안 먹는다(도구가 설정 파일·기본으로 돈다) — 넘겨도 잃는 값이 없다
	}
	ns := knob.StoredOnly(es, knob.LoadConf(knob.ConfPath(), nil), time.Now())
	if len(ns) == 0 {
		return ""
	}
	return fmt.Sprintf("이 기계에 sweep.knobs_repo 없음 — 저장 파일에만 있는 원격 손잡이 %d개(%s)가 넘긴 뒤 이 기계 도구(hc-lane watch의 대표 지휘·알림, hc-sweep 등)에서 설정 파일·기본 값으로 돌아간다. "+
		"넘기기 전에 hc-fill knob save <이름>으로 개인 설정에 두거나 개인 설정 config에 sweep.knobs_repo <저장소 클론>(docs/ops/control-host.md)", len(ns), strings.Join(ns, ", "))
}

// ctlAfterSay: 넘김(과 dry-run) 끝의 받는 기계 준비 줄과 이 기계 launchd 경고
func ctlAfterSay(to string) {
	for _, l := range ctlReady("받는 기계", to, false) {
		say("%s", l)
	}
	if w := ctlLaunchd(); w != "" {
		say("%s", w)
	}
}

const ctlJob = "com.herdr-tools.hc-fill" // launchd/com.herdr-tools.hc-fill.plist의 Label

// ctlLaunchd: 이 기계 launchd에 대기열 지킴이 작업이 실려 있으면 경고 한 줄(launchctl이 없는 기계·안 실림은 빈 글)
func ctlLaunchd() string {
	if _, err := exec.LookPath("launchctl"); err != nil {
		return ""
	}
	t := fmt.Sprintf("gui/%d/%s", os.Getuid(), ctlJob)
	if _, rc := (Cmd{Name: "launchctl", Args: []string{"print", t}, Max: 10 * time.Second}).Run(); rc != 0 {
		return ""
	}
	return fmt.Sprintf("이 기계 launchd에 대기열 지킴이가 실려 있다 — 넘긴 뒤 남으면 60초마다 hc-fill-watch를 띄웠다 닫는다. 내린다: launchctl bootout %s", t)
}
