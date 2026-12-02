package main

// 제어 기계가 아닌 곳에서 친 명령을 제어 기계로 넘김(2026-11-30 ht-fill-client — 사용자 「지휘컴 꺼져도 계속 돌게」 → 「제어부를 늘 켜진
// 기계로 옮기기」·「범용적으로」, docs/ops/control-host.md). 제어 기계 = 설정 local. local이 이 기계 hc machine ls의 원격 이름이면 이 기계는
// 클라이언트 — 같은 인자로 `hc exec --json --on <local>`에서 돌려 표준 출력·오류·종료 코드를 그대로 돌려주고, watch·run·web·속 명령은 거절한다
// (두 기계에서 대기열이 돌지 않게). 지시문·.qa 자료는 tar 한 묶음을 -i로 보내 제어 기계 _in이 풀어 그 자리에서 명령을 돈다

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"herdr-tools/internal/hcjson"
	"herdr-tools/internal/journal"
	"herdr-tools/internal/proc"
	"herdr-tools/internal/toolcfg"
	"herdr-tools/internal/tri"
)

func init() { register("_in", inCmd) }

// carryIn: 제어 기계 _in — 클라이언트가 보낸 묶음을 푼 폴더. 지시문의 .qa 자료를 저장소 대신 여기서 찾고(carryRepo) 경로 바꿔 쓰기는
// 클라이언트가 이미 했다(carryPrep). carryAt: .qa 자료를 찾는 기계(클라이언트는 이 기계, 아니면 local)
var carryIn, carryAt string

// ctlFwdSec: 넘긴 명령 상한(hc exec --timeout 최대)
const ctlFwdSec = 600

// thenWait: run 바퀴 잠금 기다림(edit·add --then·revive — HC_FILL_THEN_WAIT 초). 기본은 넘긴 명령 상한보다 1분 짧게 — 클라이언트가 넘긴
// 명령이 기다리다 hc exec 상한에 먼저 끊겨 「결과 모름」(124)이 되지 않고 「다시 부른다」 75로 끝나게(재감사 L30)
func thenWait() time.Duration {
	if v := os.Getenv("HC_FILL_THEN_WAIT"); isDigits(v) {
		return time.Duration(atoi10(v)) * time.Second
	}
	return (ctlFwdSec - 60) * time.Second
}

// 명령 종류(ctlKind) — 결정표의 첫 입력
const (
	ctlUsage    = iota // 사용법: 명령 없음·모르는 명령(--help·help 등)·--version·--skill·인자에 -h|--help — 기계 판정보다 먼저(목록을 읽지 않는다)
	ctlResident        // 상주·속 명령: watch·run·web·_… — 두 기계에서 돌면 안 되는 것
	ctlCmd             // 그 밖(읽기·바꾸기를 가르지 않는다 — 모를 때 읽기를 이 기계에서 돌리면 옛 사본·빈 상태를 진짜 대기열처럼 보인다)
	ctlControl         // control status·handoff — 넘김 표식이 있어도 돈다(표식을 보이고, 되돌려 받는 길이다, control.go)
)

// 판정 결과(ctlRule)
const (
	ctlHere    = iota // 이 기계에서 돈다(지금 그대로)
	ctlFwd            // 제어 기계(local)로 넘긴다
	ctlRefuse         // 「제어 기계 아님 — <local>에서 돈다」 한 줄·종료 0
	ctlUnknown        // 「제어 기계인지 모름」·종료 75(돌지도 넘기지도 않는다)
	ctlHanded         // 「제어 기계를 넘겼다 — <표식 글>」·종료 75(설정 local을 바꾸기 전 묵은 대기열을 읽거나 돌지 않게)
	ctlCrossed        // 「설정 local이 두 기계에서 다르다」·종료 75(넘겨받은 명령을 다시 넘기거나 거절하지 않는다 — 재감사 H2)
)

// ctlFwdEnv: 넘긴 명령에 싣는 표식 — 값은 보낸 기계 이름. 받은 쪽이 다시 넘기려 하면(두 기계 설정 local이 서로를 가리킴) 끝없이 오가지 않게 75
const ctlFwdEnv = "HC_FILL_FWD"

// ctlKind <명령> <인자>: 결정표의 명령 종류
func ctlKind(cmd string, args []string) int {
	if strings.HasPrefix(cmd, "_") { // 속 명령은 등록표 밖 이름이어도(_watch-child 등) 상주 — 클라이언트에서 사용법으로 흘러가지 않게
		return ctlResident
	}
	if _, ok := cmds[cmd]; !ok || cmd == "--version" || cmd == "--skill" {
		return ctlUsage
	}
	if len(args) > 0 && (args[0] == "-h" || args[0] == "--help") { // 하위 명령 바로 뒤만 — 글 인자의 「-h」(tell x -h)를 사용법으로 읽어 판정 없이 이 기계에서 돌았다(재감사 L25)
		return ctlUsage
	}
	if cmd == "watch" || cmd == "run" || cmd == "web" {
		return ctlResident
	}
	if cmd == "control" {
		return ctlControl
	}
	return ctlCmd
}

// ctlRule — 제어 기계 판정의 결정표 한 곳(2026-11-30 지휘 결정: 세 번째 고침이라 덧대지 않고 표로, docs/ops/control-host.md 「판정」).
// 입력: kind(ctlKind) · read(이 기계 hc machine ls를 읽었나) · listed(local이 그 원격 목록에 있나 — read일 때만 뜻이 있다) ·
// selfLocal(이 기계 이름 toolcfg.Self가 local과 같나 — !read일 때만 본다: 목록을 읽었으면 Self는 목록 이름을 버리니 listed가 이미 답이다) ·
// marked(이 기계 대기열 폴더에 넘김 표식이 있나 — control handoff가 둔다, ctlMark) · fwd(다른 기계가 넘긴 명령인가 — ctlFwdEnv).
// 차례대로 첫 칸이 이긴다:
//
//	kind=사용법                       → 여기서(목록을 읽지 않는다)
//	kind=control                       → 여기서(친 기계의 사실을 보이고, 넘겨받은 기계가 설정을 바꾸기 전에 되돌려 보내는 길 — 재감사 M14·L24.
//	                                     제어 기계인지는 control.go가 판정한다: 모르면 75, 아니면 거절)
//	fwd · read · listed                → 75(설정 local 엇갈림 — 보낸 기계도 이 기계도 서로를 제어 기계로 본다)
//	read · listed · kind=상주          → 거절
//	read · listed                      → 넘김(클라이언트 — 표식은 보지 않는다)
//	!read · !selfLocal(다른 이름·모름) → 75(두 곳에서 돌지 않게)
//	marked · kind≠control              → 넘김 표식 75(아직 제어 기계로 판정되지만 넘겼다 — 설정 local을 바꿀 때까지)
//	그 밖(read · !listed, !read · selfLocal) → 여기서(기본 설치·한 대 설치·hc 없는 환경)
func ctlRule(kind int, read, listed, selfLocal, marked, fwd bool) int {
	switch {
	case kind == ctlUsage || kind == ctlControl:
		return ctlHere
	case fwd && read && listed:
		return ctlCrossed
	case read && listed && kind == ctlResident:
		return ctlRefuse
	case read && listed:
		return ctlFwd
	case !read && !selfLocal:
		return ctlUnknown
	case marked:
		return ctlHanded
	}
	return ctlHere
}

// ctlGate <명령> <인자>: main — 결정표(ctlRule)가 「여기서」면 그대로 돌아온다. 아니면 넘기거나 거절·75로 끝낸다(돌아오지 않는다)
func ctlGate(cmd string, args []string) {
	kind := ctlKind(cmd, args)
	if kind == ctlUsage {
		return
	}
	out, err := proc.OutputMax(exec.Command("hc", "machine", "ls", "--json"), proc.Limit([]string{"hc", "machine"}))
	var rem []string
	if err == nil {
		rem, err = toolcfg.Remotes(out)
	}
	st := toolcfg.IsControl(LOCAL, rem, err)
	read := st != tri.Unknown
	selfLocal := !read && toolcfg.Self(LOCAL, nil, err, toolcfg.TailscaleSelf) == LOCAL // Tailscale은 목록을 못 읽었을 때만 묻는다
	mark := ctlMark()
	from := os.Getenv(ctlFwdEnv)
	os.Unsetenv(ctlFwdEnv) // 이 명령이 띄우는 자식(hc-lane·속 명령)은 넘겨받은 것이 아니다
	switch ctlRule(kind, read, st == tri.No, selfLocal, mark != "", from != "") {
	case ctlHere:
		return
	case ctlCrossed:
		fmt.Fprintf(os.Stderr, "hc-fill: 설정 local이 두 기계에서 다르다 — %s가 이 기계를 제어 기계로 보고 %s 를 넘겼는데, 이 기계 설정은 local %s다. 돌리지도 다시 넘기지도 않았다: 두 기계의 hc-fill.tsv local 줄을 맞춘 뒤 다시 부른다\n", from, cmd, LOCAL)
		exit(75)
	case ctlHanded:
		fmt.Fprintf(os.Stderr, "hc-fill: 이 기계는 제어 기계를 넘겼다 — %s 를 돌리지 않았다. %s\n", cmd, mark)
		exit(75)
	case ctlUnknown:
		fmt.Fprintf(os.Stderr, "hc-fill: 제어 기계(local %s)인지 모름 — hc machine ls를 읽지 못했다(%v). 이 기계에서 돌지도 넘기지도 않았다, 다시 부른다\n", LOCAL, err)
		exit(75)
	case ctlRefuse:
		fmt.Fprintf(os.Stderr, "hc-fill: 제어 기계 아님 — %s에서 돈다(설정 local). 이 기계에서는 %s 를 돌리지 않는다\n", LOCAL, cmd)
		exit(0)
	}
	carryAt = ctlSelf(rem)
	var in []byte
	switch cmd {
	case "add":
		args = ctlOwnerArg(args, "--coord")
		in, args = ctlBrief(args, "", argOf(args, "--name"), argOf(args, "--project"))
	case "status":
		args = ctlOwnerArg(args, "--owner") // 재감사 L26 — 접두 없이 넘기면 제어 기계 터미널로 읽혀 빈 표
	case "edit":
		if rest, _ := takeWhy(args); len(rest) > 0 && argOf(args, "--brief") != "" { // 레인은 --why를 뗀 첫 인자(editCmd와 같게 — 재감사 L27)
			in, args = ctlBrief(args, rest[0], rest[0], ctlProject(rest[0]))
		}
	case "note":
		if len(args) == 2 && isFile(args[1]) { // 셋째 인자가 이 기계 파일이면 그 내용을(제어 기계에는 그 파일이 없다)
			b, err := os.ReadFile(args[1])
			if err != nil {
				die("지시 파일을 못 읽음: %v", err)
			}
			args = []string{args[0], string(b)}
		}
	}
	if in != nil {
		args = append([]string{"_in", cmd}, args...)
	} else {
		args = append([]string{cmd}, args...)
	}
	r := ctlExec(args, in)
	os.Stdout.Write(r.Stdout)
	os.Stderr.Write(r.Stderr)
	switch {
	case r.TimedOut:
		fmt.Fprintf(os.Stderr, "hc-fill: 제어 기계 %s에서 %d초 안에 끝나지 않았다 — 결과 모름(hc-fill status로 확인)\n", LOCAL, ctlFwdSec)
		exit(proc.TimeoutCode)
	case r.Signal != 0:
		exit(128 + r.Signal)
	}
	if r.Truncated {
		fmt.Fprintf(os.Stderr, "hc-fill: 제어 기계 %s의 출력이 hc exec에서 잘렸다 — 위는 앞부분뿐\n", LOCAL)
	}
	exit(r.Code)
}

// ctlOwnerArg <인자> <깃발>: 그 깃발의 주인 주소가 접두 없는 터미널 ID면 <이 기계>/ID로(터미널 ID는 기계마다 따로 — HC_TERMINAL_ID와 같은 꼴)
func ctlOwnerArg(args []string, flag string) []string {
	args = append([]string(nil), args...)
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag && args[i+1] != "" && !strings.Contains(args[i+1], "/") {
			args[i+1] = carryAt + "/" + args[i+1]
		}
	}
	return args
}

// ctlSelf: 이 기계 이름(클라이언트 — 주인 주소 앞에 붙이고 .qa 자료를 이 기계 저장소에서 찾는다). 모르면 75
func ctlSelf(rem []string) string {
	s := toolcfg.Self(LOCAL, rem, nil, toolcfg.TailscaleSelf)
	if s == "" {
		fmt.Fprintf(os.Stderr, "hc-fill: 이 기계 이름을 모른다(HC_LANE_MACHINE·Tailscale 자기 이름 모두 없음) — 제어 기계 %s로 넘기지 않았다\n", LOCAL)
		exit(75)
	}
	return s
}

// ctlExec <인자> <표준 입력|nil>: 제어 기계에서 hc-fill <인자>. hc 자신이 실패하면(닿지 않음·결과를 못 읽음) 분명한 오류와 75 — 이 기계에서
// 대신 돌지 않는다. 주인 주소(HC_TERMINAL_ID)는 <이 기계>/<ID>로
func ctlExec(args []string, in []byte) hcjson.Exec {
	a := []string{"exec", "--json", "--timeout", fmt.Sprint(ctlFwdSec), "--on", LOCAL, "--env", ctlFwdEnv + "=" + carryAt}
	if in != nil {
		a = append(a, "-i")
	}
	// 누가(일지·손잡이·주인 — HC_TERMINAL_ID·HERDR_TOOLS_BY)와 레인·운영 에이전트가 부른 것인지(HC_LANE·HC_FILL_AGENT_RUN — withdraw·
	// agentGate가 본다)는 늘 싣는다, 없으면 빈 값으로. hc exec는 부른 쪽 환경을 넘기지 않고 받는 코어가 뜰 때의 환경을 물려주어, 그 코어를
	// 어느 지휘 터미널 안에서 띄웠으면 그 옛 주소가 누가로 적혔다(ht-backlog-fill-1203 ⑨ — 12-02 rm의 누가가 11-19에 끝난 지휘)
	t := os.Getenv("HC_TERMINAL_ID")
	if t != "" && !strings.Contains(t, "/") {
		t = carryAt + "/" + t
	}
	a = append(a, "--env", "HC_TERMINAL_ID="+t)
	for _, k := range []string{journal.ByEnv, "HC_LANE", oaEnvRun} {
		a = append(a, "--env", k+"="+os.Getenv(k))
	}
	// 제어 기계 hc 코어의 PATH에 ~/.local/bin(도구 자리)이 없을 수 있다
	a = append(append(a, "--", "sh", "-c", `PATH="$HOME/.local/bin:$PATH" exec hc-fill "$@"`, "hc-fill"), args...)
	c := exec.Command("hc", a...)
	var o, e bytes.Buffer
	c.Stdout, c.Stderr = &o, &e
	if in != nil {
		c.Stdin = bytes.NewReader(in)
	}
	err := proc.RunMax(c, (ctlFwdSec+30)*time.Second)
	var ee *exec.ExitError
	if err != nil && !errors.As(err, &ee) && !errors.Is(err, proc.ErrTimeout) {
		fmt.Fprintf(os.Stderr, "hc-fill: hc를 띄우지 못했다(%v) — 제어 기계 %s로 넘기지 않았다\n", err, LOCAL)
		exit(75)
	}
	r, perr := hcjson.ParseExec(o.Bytes(), e.Bytes(), proc.Code(err))
	var xe *hcjson.ExecError
	switch {
	case errors.As(perr, &xe):
		fmt.Fprintf(os.Stderr, "hc-fill: 제어 기계 %s에 닿지 않는다(%s: %s) — 이 기계에서 돌지 않았다, 다시 부른다\n", LOCAL, xe.Kind, xe.Message)
		exit(75)
	case perr != nil:
		fmt.Fprintf(os.Stderr, "hc-fill: 제어 기계 %s로 넘긴 명령의 결과를 모른다(%v) — 돌았을 수 있다, hc-fill status로 확인\n", LOCAL, perr)
		exit(75)
	}
	return r
}

// ctlProject <레인>: 제어 기계 대기열의 그 레인 프로젝트(edit --brief — .qa 자료를 찾을 저장소). 없으면 ""(넘긴 edit가 거절한다)
func ctlProject(lane string) string {
	r := ctlExec([]string{"ls", "--json"}, nil)
	var v struct {
		Lanes []struct{ Lane, Project string }
	}
	if r.Code != 0 || json.Unmarshal(r.Stdout, &v) != nil {
		os.Stderr.Write(r.Stderr)
		die("제어 기계 %s에서 레인 목록을 읽지 못했다(종료 %d) — 지시문을 넘기지 않았다", LOCAL, r.Code)
	}
	for _, l := range v.Lanes {
		if l.Lane == lane {
			return l.Project
		}
	}
	return ""
}

// argOf <인자> <깃발>: 그 깃발 값(없으면 "")
func argOf(args []string, flag string) string {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag {
			return args[i+1]
		}
	}
	return ""
}

// ctlBrief <인자> <레인|""(add)> <사본 레인> <프로젝트>: 이 기계에서 지시문을 읽어 경로를 바꿔 쓰고(carryPrep — 경고는 이 기계에서 본 그대로)
// 실을 자료와 함께 tar 한 묶음(brief.md·.qa/…)으로. --brief 값은 묶음 안 brief.md로 바꾼 인자. --brief가 없으면 nil(그냥 넘김).
// --then이면 사본 폴더는 선행 레인 것
// shortcut: --then은 제어 기계의 선행 사본 이름을 모른다 — 같은 이름의 저장소 밖 사본이면 나중에 넘긴 것이 앞 것을 덮는다(carryInKeep의
// rename); 잦으면 이름 목록을 물어 taken으로
func ctlBrief(args []string, edit, lane, prj string) ([]byte, []string) {
	brief := argOf(args, "--brief")
	if brief == "" {
		return nil, args
	}
	if t := argOf(args, "--then"); edit == "" && t != "" {
		lane = t
	}
	if !strings.HasPrefix(brief, "/") {
		wd, _ := os.Getwd()
		brief = wd + "/" + brief
	}
	if why, bad := briefBad(brief); bad {
		die("지시문을 읽지 못함(%s): %s", why, brief)
	}
	b, err := os.ReadFile(brief)
	if err != nil {
		die("지시문을 읽지 못함: %s", brief)
	}
	b, ext := carryPrep(lane, prj, b, map[string]bool{}, true)
	carryCheck(lane, prj, b, ext, true) // 상한을 넘으면 보내기 전에 거절
	pend := map[string]string{}
	for real, nm := range ext {
		pend[nm] = real
	}
	files, _, _, _ := carrySet(lane, prj, string(b), pend, true)
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	put := func(name string, data []byte) {
		if tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(data)), Format: tar.FormatPAX}) != nil || func() error { _, e := tw.Write(data); return e }() != nil {
			die("지시문 묶음을 만들지 못했다")
		}
	}
	put("brief.md", b)
	for rel, src := range files {
		d, err := os.ReadFile(src)
		if err != nil {
			say("알림 %s: %s 를 읽지 못해 싣지 않음(%s)", lane, src, errText(err))
			continue
		}
		put(rel, d)
	}
	if tw.Close() != nil || buf.Len() > carryMax {
		die("지시문 묶음이 상한 %d바이트를 넘는다(%d바이트) — .qa 자료를 줄여라", carryMax, buf.Len())
	}
	out := append([]string(nil), args...)
	for i := 0; i+1 < len(out); i++ {
		if out[i] == "--brief" {
			out[i+1] = "brief.md"
		}
	}
	return buf.Bytes(), out
}

// hc-fill _in <add|edit> <인자…>: 클라이언트가 넘긴 묶음(표준 입력 tar)을 데이터 폴더 inbound/에 풀고 그 폴더에서 명령을 돈다
// (--brief brief.md가 그 사본). .qa 자료는 carryKeep이 carry/<레인>/.qa/로 옮긴다. 끝나면 묶음 폴더를 지운다
func inCmd(args []string) {
	if len(args) < 1 || args[0] != "add" && args[0] != "edit" {
		usage()
	}
	d := DATA + "/inbound"
	if err := os.MkdirAll(d, 0o755); err != nil {
		die("묶음 폴더를 만들지 못했다: %v", err)
	}
	d, err := os.MkdirTemp(d, "in.")
	if err != nil {
		die("묶음 폴더를 만들지 못했다: %v", err)
	}
	exitHooks = append(exitHooks, func() { os.RemoveAll(d) })
	if err := untarIn(os.Stdin, d); err != nil {
		die("넘겨받은 지시문 묶음을 풀지 못했다: %v", err)
	}
	if err := os.Chdir(d); err != nil {
		die("묶음 폴더로 가지 못했다: %v", err)
	}
	carryIn = d
	cmds[args[0]](args[1:])
	exit(0)
}

// untarIn <tar> <폴더>: brief.md와 .qa/… 보통 파일만 푼다(상한 carryMax). 다른 이름·꼴이면 오류
func untarIn(r io.Reader, d string) error {
	b, err := io.ReadAll(io.LimitReader(r, carryMax+1))
	if err != nil {
		return err
	}
	if len(b) > carryMax {
		return fmt.Errorf("상한 %d바이트를 넘음", carryMax)
	}
	tr := tar.NewReader(bytes.NewReader(b))
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if h.Typeflag != tar.TypeReg || h.Name != "brief.md" && carryRel(h.Name) != h.Name {
			return fmt.Errorf("묶음에 받지 않는 항목: %s", h.Name)
		}
		p := d + "/" + h.Name
		data, err := io.ReadAll(tr)
		if err == nil {
			err = os.MkdirAll(filepath.Dir(p), 0o755)
		}
		if err == nil {
			err = os.WriteFile(p, data, 0o644)
		}
		if err != nil {
			return err
		}
	}
}

// carryInKeep <레인>: _in이 푼 .qa 자료를 데이터 폴더 carry/<레인>/.qa/로(띄울 때 carrySet이 저장소보다 먼저 본다). _in 밖에서는 할 일 없음
func carryInKeep(lane string) {
	if carryIn == "" {
		return
	}
	filepath.WalkDir(carryIn+"/.qa", func(p string, e fs.DirEntry, err error) error {
		if err != nil || !e.Type().IsRegular() {
			return nil
		}
		dst := DATA + "/carry/" + lane + "/" + strings.TrimPrefix(p, carryIn+"/")
		if err = os.MkdirAll(filepath.Dir(dst), 0o755); err == nil {
			err = os.Rename(p, dst)
		}
		if err != nil {
			say("경고: %s 사본을 두지 못했다(%s) — 레인 작업 트리에 실리지 않는다", strings.TrimPrefix(p, carryIn+"/"), errText(err))
		}
		return nil
	})
}
