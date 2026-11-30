package hcfill_test

// 2026-11-30 ht-fill-client(제어부 옮기기 L2): 설정 local이 이 기계가 아니면(이 기계 hc machine ls에 그 이름이 있으면) 이 기계는 클라이언트 —
// 명령을 같은 인자로 제어 기계에서 돌려 표준 출력·오류·종료 코드를 그대로 돌려주고, watch·run·web·속 명령은 「제어 기계 아님」으로 거절한다.
// 두 기계는 가짜 hc의 HC_FAKE_ONENV_<기계>(그 기계 몫 HOME·설정·기계 목록)로 흉내 낸다 — 클라이언트 here, 제어 기계 box-2.

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

func init() { reg(107, "client", secClient) }

// cl: 클라이언트·제어 기계 한 쌍
type cl struct {
	k              *K
	CH, CC, CDATA  string // 제어 기계 HOME · 설정 폴더 · 데이터 폴더
	R              string // 클라이언트 저장소(.qa 자료가 있는 곳 — 제어 기계에서는 못 읽는다)
	ctlEnv         []string
	stdout, stderr string
	rc             int
}

const ctlMachines = `{"machines":[{"name":"here","state":"connected"},{"name":"box-1","state":"connected"},{"name":"shared","state":"connected"},{"name":"slow","state":"connected"}]}`

func newCl(k *K) *cl {
	c := &cl{k: k, CH: k.T + "/ctl", CC: k.T + "/ctlconf", R: k.T + "/coordrepo"}
	c.CDATA = c.CH + "/.local/share/hc-fill"
	rm(c.CH, c.CC)
	mkdirs(k.t, c.CH+"/.local/bin", c.CC)
	if err := os.Symlink(k.FILL, c.CH+"/.local/bin/hc-fill"); err != nil { // 제어 기계에 깔린 hc-fill(넘긴 명령이 $HOME/.local/bin에서 찾는다)
		k.t.Fatal(err)
	}
	// 제어 기계 설정: local box-2, 그 기계 저장소는 없는 곳(클라이언트 .qa를 몰래 읽지 못하게)
	copyFile(k.t, k.EX, c.CC+"/hc-fill.tsv")
	sedFile(k.t, c.CC+"/hc-fill.tsv", `^local .*`, "local    box-2")
	sedFile(k.t, c.CC+"/hc-fill.tsv", `^repo +app +here .*`, "repo     app    here     "+k.T+"/없는-저장소")
	c.ctlEnv = []string{"HOME=" + c.CH, "HERDR_TOOLS_CONFIG=" + c.CC, "HC_FAKE_MACHINES=" + ctlMachines, "HC_LANE_MACHINE=box-2"}
	ef := k.T + "/ctl.env"
	var b strings.Builder
	for _, kv := range c.ctlEnv {
		kk, v, _ := strings.Cut(kv, "=")
		b.WriteString("export " + kk + "='" + v + "'\n")
	}
	write(k.t, ef, b.String())
	// 클라이언트 설정: local box-2(이 기계 기계 목록에 있음), 이 기계 이름 here, 저장소 R
	k.confSed(`^local .*`, "local    box-2")
	k.confSed(`^repo +app +here .*`, "repo     app    here     "+c.R)
	k.set("HC_FAKE_ONENV_box_2="+ef, "HC_LANE_MACHINE=here", "HC_TERMINAL_ID=t0")
	return c
}

// x: hc-fill을 표준 출력·오류를 나눠 돌린다(extra 환경을 덧씌워)
func (c *cl) x(extra []string, args ...string) {
	ctx, stop := context.WithTimeout(context.Background(), 60*time.Second) // 클라이언트 거절이 없는 판의 watch가 끝없이 돌지 않게
	defer stop()
	cmd := exec.CommandContext(ctx, c.k.FILL, args...)
	cmd.Dir, cmd.Env = c.k.T, c.k.environ(extra)
	cmd.WaitDelay = 30 * time.Second
	var o, e bytes.Buffer
	cmd.Stdout, cmd.Stderr = &o, &e
	c.rc = exitCode(cmd.Run())
	c.stdout, c.stderr = o.String(), e.String()
}

// cli: 클라이언트에서 · ctl: 제어 기계에서 바로(넘기지 않고)
func (c *cl) cli(args ...string) { c.x(nil, args...) }
func (c *cl) ctl(args ...string) {
	c.x(append([]string{"HC_FAKE_ONENV_box_2=", "HC_TERMINAL_ID="}, c.ctlEnv...), args...)
}

// ctlQcol: 제어 기계 대기열에서 그 레인 줄의 n칸
func (c *cl) ctlQcol(name string, n int) string {
	for _, r := range rows(c.CDATA + "/queue.tsv") {
		if col(r, 1) == name {
			return col(r, n)
		}
	}
	return ""
}

func secClient(k *K) {
	in := strings.Contains
	forwarded := func() bool { return in(read(k.T+"/hc.log"), "hc-fill") } // 넘긴 명령은 hc exec … hc-fill 로 hc.log에 남는다

	// ① local = 이 기계(기본) → 넘기지 않음(출력 바이트 같음은 나머지 계약 절 전체가 지킨다)
	k.fresh()
	k.set("HC_TERMINAL_ID=t0")
	k.add("one")
	k.check("① 기본(local = 이 기계): 이 기계 대기열에 넣음·넘기지 않음", k.rc == 0 && k.state("one") == "wait" && !forwarded(), k.out, read(k.T+"/hc.log"))
	k.run("run")
	k.check("① 기본: run은 이 기계에서 돈다(「제어 기계 아님」 없음)", !in(k.out, "제어 기계 아님"), k.out)
	k.runE([]string{"HC_FAKE_MACHINE_FAIL=1"}, "ls")
	k.check("① 기본: local = 이 기계 이름(가짜 tailscale here)이면 목록을 못 읽어도 이 기계에서(지금 그대로)", k.rc != 75 && in(k.out, "one"), k.out)
	k.runE([]string{"HC_FAKE_MACHINE_FAIL=1", "HC_FAKE_TS_SELF=other"}, "--help")
	k.check("① 사용법은 판정보다 먼저: 목록 모름·이 기계 이름 ≠ local이어도 종료 2·사용법", k.rc == 2 && in(k.out, "사용법"), "rc="+itoa(k.rc)+" "+k.out)

	// ② local = 원격 → 같은 인자로 제어 기계에서, 표준 출력·오류·종료 코드 그대로, 주인 주소 앞에 이 기계 이름
	k.fresh()
	c := newCl(k)
	mkdirs(k.t, c.R)
	bp := k.T + "/b1.md"
	write(k.t, bp, "# 지시문 b1\n그냥 일\n")
	c.cli("add", "--name", "b1", "--project", "app", "--brief", bp)
	k.check("② add: 제어 기계 대기열에 듦·이 기계 대기열은 그대로 없음", c.rc == 0 && c.ctlQcol("b1", 6) == "wait" && !exists(k.Q), c.stdout+c.stderr)
	k.check("② add: 주인 지휘 = <이 기계>/<터미널>", c.ctlQcol("b1", 12) == "here/t0", c.ctlQcol("b1", 12))
	k.check("② add: hc exec --on box-2 로 넘김(--json으로 종료 코드를 가름)", in(read(k.T+"/hc.log"), "--on box-2") && in(read(k.T+"/hc.log"), "--json"), read(k.T+"/hc.log"))
	k.check("② add: 이 기계 데이터 폴더를 만들지 않음", !exists(k.DATA), k.DATA)
	c.cli("add", "--name", "b2", "--project", "app", "--brief", bp, "--coord", "t7") // 감사 atpamv8 중간 2
	k.check("② add --coord tN: 주인 = <이 기계>/tN(제어 기계의 같은 ID 터미널이 아니라)", c.rc == 0 && c.ctlQcol("b2", 12) == "here/t7", c.ctlQcol("b2", 12), c.stdout+c.stderr)

	for _, a := range [][]string{{"status"}, {"edit", "없는레인", "--priority", "high"}} {
		c.ctl(a...)
		wo, we, wr := c.stdout, c.stderr, c.rc
		c.cli(a...)
		k.check("② "+a[0]+": 표준 출력·오류·종료 코드가 제어 기계에서 바로 친 것과 같다", c.stdout == wo && c.stderr == we && c.rc == wr,
			"cli rc="+itoa(c.rc)+" out="+c.stdout+" err="+c.stderr, "ctl rc="+itoa(wr)+" out="+wo+" err="+we)
	}
	c.cli("edit", "없는레인", "--priority", "high")
	k.check("② 넘긴 명령의 0 아닌 종료 코드 그대로(없는 레인 edit = 2)", c.rc == 2, c.stderr)

	// note: 셋째 인자가 이 기계 파일이면 그 내용을 보낸다(제어 기계에는 그 파일이 없다)
	nf := k.T + "/note.md"
	write(k.t, nf, "이 기계에만 있는 메모 내용\n")
	c.cli("note", "b1", nf)
	k.check("② note <파일>: 이 기계에서 읽은 내용이 넘어감(경로가 아님)", in(read(k.T+"/hc.log"), "이 기계에만 있는 메모 내용") && !in(read(k.T+"/hc.log"), nf), c.stdout+c.stderr, read(k.T+"/hc.log"))

	// ③ add --brief·edit --brief: 지시문과 .qa 자료가 제어 기계 쪽에 든다 — 띄울 때 레인 작업 트리에 실린다(클라이언트 저장소를 치운 뒤에도)
	k.fresh()
	c = newCl(k)
	mkdirs(k.t, c.R+"/.qa/d", k.T+"/scratch")
	write(k.t, c.R+"/.qa/d/sea.mp4", "영상")
	X := k.T + "/scratch/DESIGN.md"
	write(k.t, X, "설계\n")
	bq := k.T + "/cq.md"
	write(k.t, bq, "# 지시문 cq\n시안 .qa/d/sea.mp4 와 설계 "+X+" 를 본다.\n")
	c.cli("add", "--name", "cq", "--project", "app", "--brief", bq, "--only", "box-1")
	cp := read(c.CDATA + "/briefs/added/cq.md")
	k.check("③ add: 제어 기계 지시문 사본(경로는 .qa 상대·.qa/carry/<이름>으로 바꿔 씀)", c.rc == 0 && in(cp, "시안 .qa/d/sea.mp4 와") && in(cp, "설계 .qa/carry/DESIGN.md 를"), c.stdout+c.stderr, cp)
	k.check("③ add: 경고는 이 기계에서 본 그대로(저장소 밖 파일 → 사본)", in(c.stdout+c.stderr, X+" — 다른 기계 레인은 이 파일을 못 읽는다 — .qa로 옮겨라"), c.stdout+c.stderr)
	k.check("③ add: 주인 지휘 = here/t0", c.ctlQcol("cq", 12) == "here/t0", c.ctlQcol("cq", 12))
	os.Rename(c.R, c.R+".hide") // 이제 제어 기계는 클라이언트 파일을 못 읽는다
	os.Rename(X, X+".hide")
	c.ctl("run")
	cw := k.T + "/carried-cq"
	k.check("③ 제어 기계 run: .qa 자료와 저장소 밖 사본이 레인 작업 트리에 실림", read(cw+"/.qa/d/sea.mp4") == "영상" && read(cw+"/.qa/carry/DESIGN.md") == "설계\n", c.stdout+c.stderr)
	os.Rename(c.R+".hide", c.R)
	os.Rename(X+".hide", X)

	write(k.t, c.R+"/.qa/e/new.txt", "새 자료")
	bq2 := k.T + "/ce.md"
	write(k.t, bq2, "# 지시문 ce\n첫 판\n")
	c.cli("add", "--name", "ce", "--project", "app", "--brief", bq2, "--only", "box-1", "--after", "cq")
	write(k.t, bq2, "# 지시문 ce\n고친 판 .qa/e/new.txt 를 본다\n")
	c.cli("edit", "ce", "--brief", bq2, "--why", "시험")
	k.check("③ edit --brief: 제어 기계 사본이 새 지시문", c.rc == 0 && in(read(c.CDATA+"/briefs/added/ce.md"), "고친 판 .qa/e/new.txt"), c.stdout+c.stderr)

	// ④ 클라이언트에서 watch·run·web·속 명령은 거절 — 넘기지도 이 기계에서 돌지도 않는다
	for _, a := range [][]string{{"watch"}, {"run"}, {"web"}, {"_watch-child"}} {
		rm(k.T + "/hc.log")
		c.cli(a...)
		k.check("④ "+a[0]+": 「제어 기계 아님 — box-2에서 돈다」·넘기지 않음·이 기계 데이터 없음", in(c.stdout+c.stderr, "제어 기계 아님") && in(c.stdout+c.stderr, "box-2") && !forwarded() && !exists(k.DATA+"/run.lock"),
			"rc="+itoa(c.rc)+" "+c.stdout+c.stderr)
	}

	// ⑤ hc machine ls 실패 → 75, 아무것도 안 함(넘기지도 이 기계에서 돌지도 않는다)
	rm(k.T+"/hc.log", k.T+"/lane.log")
	before := read(c.CDATA + "/queue.tsv")
	for _, a := range [][]string{{"add", "--name", "m5", "--project", "app", "--brief", bq2}, {"run"}, {"status"}} {
		c.x([]string{"HC_FAKE_MACHINE_FAIL=1"}, a...)
		k.check("⑤ "+a[0]+": 기계 목록을 못 읽음 → 75·넘기지 않음·띄우지 않음", c.rc == 75 && !forwarded() && read(k.T+"/lane.log") == "" && read(c.CDATA+"/queue.tsv") == before && !exists(k.DATA),
			"rc="+itoa(c.rc)+" "+c.stdout+c.stderr)
	}

	// ⑤ 지휘 터미널·launchd watch에는 HC_LANE_MACHINE이 없다 — 이 기계에 대기열이 없으면 그래도 75(감사 atpamv8 중간 1: 이 기계 데이터로 조용히 돌았다).
	// 이 기계 이름은 Tailscale로 묻는다 — 가짜 tailscale(testdata)이 here를 내니 local box-2가 아니다. 자기 이름이 local이면 그대로(아래)
	for _, a := range [][]string{{"add", "--name", "m7", "--project", "app", "--brief", bq2}, {"status"}, {"knob", "set", "idle", "5", "--why", "시험"}} {
		c.x([]string{"HC_FAKE_MACHINE_FAIL=1", "HC_LANE_MACHINE="}, a...)
		k.check("⑤ "+a[0]+"(HC_LANE_MACHINE 없음): 75·넘기지 않음·이 기계 데이터·손잡이 없음", c.rc == 75 && !forwarded() && !exists(k.DATA) && !exists(k.HOME+"/.local/state/herdr-ops"),
			"rc="+itoa(c.rc)+" "+c.stdout+c.stderr)
	}
	// ⑥ 제어 기계에 닿지 않음 → 분명한 오류(이 기계에서 조용히 돌지 않는다)
	for _, a := range [][]string{{"status"}, {"add", "--name", "m6", "--project", "app", "--brief", bq2}} {
		c.x([]string{"HC_FAKE_EXEC_DOWN=box-2"}, a...)
		k.check("⑥ "+a[0]+": 닿지 않음 → 0 아님·box-2와 「닿지 않」·이 기계 데이터 없음", c.rc != 0 && in(c.stderr, "box-2") && in(c.stderr, "닿지 않") && !exists(k.DATA) && c.ctlQcol("m6", 6) == "",
			"rc="+itoa(c.rc)+" "+c.stdout+c.stderr)
	}

	// ⑤ 목록 모름·대기열 없음이어도 이 기계 이름(Tailscale)이 local이면 제어 기계 — 75 없이 이 기계에서(대기열 없는 첫 설치)
	rm(k.T + "/hc.log")
	c.x([]string{"HC_FAKE_MACHINE_FAIL=1", "HC_LANE_MACHINE=", "HC_FAKE_TS_SELF=box-2"}, "status")
	k.check("⑤ 이 기계 이름 = local: 목록을 못 읽어도 이 기계에서·넘기지 않음", c.rc != 75 && !in(c.stderr, "제어 기계(local") && !forwarded(), "rc="+itoa(c.rc)+" "+c.stdout+c.stderr)
}

func itoa(n int) string { return strconv.Itoa(n) }
