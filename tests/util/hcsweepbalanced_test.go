package util_test

// ht-done-sweep-1212 ①: 지휘가 `hc run --bg --name … -- <에이전트>`로 띄우고 herdr-balance로 옆에 붙인 worker는 parent·hc-lane 라벨이
// 없고 where가 있어 「사람이 연 칸」으로 영영 남았다. herdr-balance 상태 파일(~/.local/state/herdr-balance/<탭>.json)·지금 탭 목록·
// 열린 자식으로 worker가 입증되면 worker R2(30분)로 닫는다 — CLI 실제 경로(hc ls → hc get → balancedWorker → judge → closeTerm)

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// balCase: 탭 tbA에 지휘 t1(에이전트, 일하는 중)과 끝난 worker t7. state는 상태 파일 내용(빈 글이면 파일 없음)
type balCase struct {
	state     string
	stale     bool   // 상태 파일 시각이 t7이 뜨기 전
	tabLabel  string // t7의 herdr.tab(빈 글이면 tbA)
	noLead    bool   // 탭에 지휘가 없음
	childOf7  bool   // 다른 터미널 t8의 parent가 t7
	extraGetT string // t7 get에 더할 칸
	busy      bool   // t7 화면 끝에 배경 실행 흔적
	keepName  bool   // ~/.claude-tasks/keep에 w-task
	selfGone  bool   // 탭 목록(hc ls --label)에 t7이 없음 — 그사이 탭을 옮김
	argv      string // t7 argv JSON(빈 글이면 첫 지시를 받은 에이전트 명령)
	leadRun   bool   // hc-lane 사건에 이 실행(t7@created)이 레인 지휘로 적힘
	second    bool   // 같은 탭에 끝난 worker t9가 하나 더(바퀴 안 조회 재사용을 본다)
}

func balSweep(t *testing.T, c balCase, args ...string) (T, out string, rc int) {
	T, e := j2Sweep(t)
	now := time.Now()
	created := now.Add(-90 * time.Minute)
	tab := c.tabLabel
	if tab == "" {
		tab = "tbA"
	}
	argv := `["agent-cli","run","--","--model","m","지시문을 읽고 진행하라"]` // hc run --bg --name … -- <에이전트> … "<첫 지시>"
	if c.argv != "" {
		argv = c.argv
	}
	if c.leadRun {
		write(t, T+"/home/.local/state/hc-lane/events.tsv", strings.Join([]string{"2026-12-12T10:00:00Z", "m", "t20", "lane-x", "완료", "-", "끝", "2",
			"-", "t20@5", fmt.Sprintf("t7@%d", created.UnixMilli()), "-", "repo"}, "\t")+"\n")
	}
	write(t, T+"/get-t7.json", fmt.Sprintf(`{"address":"t7","name":"w-task","state":"live","pid":4343,"parent":null,"keep":false,"argv":`+argv+`,`+
		`"labels":{"herdr.space":"sp1","herdr.tab":"%s","where":"proj / 1"},"where":"proj / 1","status":{"app":"claude-code","state":"done"},`+
		`"created_ms":%d,"status_ms":%d,"turn":3,"cwd":"/nonexistent-bal/w-task"%s}`+"\n",
		tab, created.UnixMilli(), now.Add(-40*time.Minute).UnixMilli(), c.extraGetT))
	write(t, T+"/get-t1.json", `{"address":"t1","name":"lead","state":"live","parent":null,"status":{"app":"claude-code","state":"working"},"cwd":"/"}`+"\n")
	p8 := "null"
	if c.childOf7 {
		p8 = `"t7"`
	}
	write(t, T+"/get-t8.json", `{"address":"t8","name":"sub","state":"live","parent":`+p8+`,"status":{"app":"claude-code","state":"working"},"cwd":"/"}`+"\n")
	lead := `{"address":"t1","name":"lead","agent":"claude-code","state":"live","status":"working","cwd":"/"},`
	if c.noLead {
		lead = ""
	}
	self := `{"address":"t7","name":"w-task","agent":"claude-code","state":"live","status":"done","cwd":"/nonexistent-bal/w-task","where":"proj / 1"}`
	if c.second { // 같은 꼴의 끝난 worker t9(w-two)를 하나 더
		g := strings.NewReplacer(`"t7"`, `"t9"`, "w-task", "w-two")
		write(t, T+"/get-t9.json", g.Replace(read(T+"/get-t7.json")))
		self += "," + g.Replace(self)
	}
	tabList := lead + self
	if c.selfGone {
		tabList = strings.TrimSuffix(lead, ",")
	}
	write(t, T+"/ls-tbA.json", `{"terminals":[`+tabList+`]}`+"\n")
	write(t, T+"/ls.json", `{"terminals":[`+lead+self+`,{"address":"t8","name":"sub","agent":"claude-code","state":"live","status":"working","cwd":"/"}]}`+"\n")
	if c.busy {
		write(t, T+"/screen-t7", "작업 중\n· 1 shell still running\n")
	}
	if c.keepName {
		write(t, T+"/home/.claude-tasks/keep", "w-task\n")
	}
	if c.state != "" {
		p := T + "/home/.local/state/herdr-balance/tbA.json"
		write(t, p, c.state)
		if c.stale {
			old := created.Add(-time.Hour)
			os.Chtimes(p, old, old)
		}
	}
	script(t, T+"/bin/hc", T, `#!/bin/bash
echo "$*" >>"@T@/hc.log"
case $1 in
  ls) a="$*"; case "$a" in *"--label herdr.tab="*) t=${a##*herdr.tab=}; t=${t%% *}; [ -f "@T@/ls-$t.json" ] && exec cat "@T@/ls-$t.json"; echo '{"terminals":[]}'; exit 0 ;; esac
      exec cat "@T@/ls.json" ;;
  get) [ -e "@T@/killed-$2" ] && exec sed 's/"state":"live"/"state":"finished"/' "@T@/get-$2.json"
       [ -f "@T@/get-$2.json" ] && exec cat "@T@/get-$2.json"; exit 1 ;;
  read) [ -f "@T@/screen-$2" ] && exec cat "@T@/screen-$2"; echo "% " ;;
  kill) touch "@T@/killed-$2" ;;
  rm) ;;
  *) exit 1 ;;
esac
`)
	out, rc = run(T, e, tool(t, "hc-sweep"), append([]string{"--only-under", T}, args...)...)
	return T, out, rc
}

// [①] 상태 파일 배열에 있고(뜬 뒤 기록) 지금 탭에 지휘가 있고 자식이 없는 끝난 worker → R2로 닫는다. 고치기 전에는 where 보호로 남았다
func TestSweepBalancedWorkerClosed(t *testing.T) {
	T, out, rc := balSweep(t, balCase{state: `["t7"]`})
	c := checker{t: t, out: &out, rc: &rc}
	c.ok("닫힘: R2 t7", strings.Contains(out, "닫힘: R2 t7 w-task") && exists(T+"/killed-t7"))
	c.ok("지휘 t1은 그대로", !exists(T+"/killed-t1"))
	c.ok("종료 0", rc == 0)
}

// [①] 끝난 worker 둘: 둘 다 닫고, 입증용 hc ls --label·hc ls·지휘·자식 hc get은 바퀴에 한 번씩(큰 화면에서 worker 수 × 터미널 수로 늘지 않게)
func TestSweepBalancedWorkerRoundReuse(t *testing.T) {
	T, out, rc := balSweep(t, balCase{state: `["t7","t9"]`, second: true})
	c := checker{t: t, out: &out, rc: &rc}
	c.ok("둘 다 닫힘", strings.Contains(out, "닫힘: R2 t7") && strings.Contains(out, "닫힘: R2 t9"))
	n := map[string]int{}
	for _, l := range j2Calls(T) {
		n[l]++
	}
	c.ok("지휘 t1·자식 후보 t8 get은 한 번씩", n["get t1 --json"] == 1 && n["get t8 --json"] == 1)
	c.ok("탭 목록은 한 번", n["ls --json --label herdr.tab=tbA"] == 1)
}

// [①] 입증 못 하면 지금 그대로 사람 칸 보호(dry-run 남김 줄에 까닭): 상태 파일 없음·배열에 없음·낡은 기록·탭 옮김·지휘 없음·열린 자식·이름 없음
func TestSweepBalancedWorkerKept(t *testing.T) {
	for name, c := range map[string]struct {
		c   balCase
		why string
	}{
		"상태 파일 없음":     {balCase{}, "상태 파일 없음"},
		"배열에 없음":       {balCase{state: `["t9"]`}, "(탭 tbA)에 없음"},
		"판독 실패":        {balCase{state: `{"workers":["t7"]}`}, "판독 실패"},
		"뜨기 전 기록(재사용)": {balCase{state: `["t7"]`, stale: true}, "뜨기 전"},
		"다른 탭 라벨":      {balCase{state: `["t7"]`, tabLabel: "tbB"}, "상태 파일 없음"},
		"탭 목록에서 빠짐":    {balCase{state: `["t7"]`, selfGone: true}, "탭 옮김"},
		"지휘 없음":        {balCase{state: `["t7"]`, noLead: true}, "지휘"},
		"열린 자식(지휘)":    {balCase{state: `["t7"]`, childOf7: true}, "열린 자식 t8"},
		"이름 없음":        {balCase{state: `["t7"]`, extraGetT: `,"name":null`}, "이름 없음"},
		"turn 0":       {balCase{state: `["t7"]`, extraGetT: `,"turn":0`}, "turn 0"},
		"사람이 연 에이전트 창(첫 지시 인자 없음)": {balCase{state: `["t7"]`, argv: `["agent-cli"]`}, "첫 작업을 인자로 받은 명령 실행 아님"},
		"지휘로 등록된 실행":               {balCase{state: `["t7"]`, leadRun: true}, "지휘로 등록됨"},
	} {
		T, out, rc := balSweep(t, c.c, "--dry-run")
		k := checker{t: t, out: &out, rc: &rc}
		k.ok(name+": 닫을 것 아님·사람 칸 보호·까닭", !strings.Contains(out, "닫을 것: R2 t7") &&
			strings.Contains(out, "보호: 사람이 연 칸(where) — worker 입증 못 함: ") && strings.Contains(out, c.why))
		T, out, rc = balSweep(t, c.c)
		k = checker{t: t, out: &out, rc: &rc}
		k.ok(name+": hc kill 없음", !exists(T+"/killed-t7"))
	}
}

// [①] worker로 입증돼도 worker·공통 보호는 그대로: 화면에 배경 실행이 남음·keep 목록에 이름이 있음 → 닫지 않는다
func TestSweepBalancedWorkerGuardsKept(t *testing.T) {
	for name, c := range map[string]struct {
		c    balCase
		want string
	}{
		"배경 실행":   {balCase{state: `["t7"]`, busy: true}, "배경 실행 흔적"},
		"keep 목록": {balCase{state: `["t7"]`, keepName: true}, "보호: keep 목록"},
	} {
		T, out, rc := balSweep(t, c.c, "--dry-run")
		k := checker{t: t, out: &out, rc: &rc}
		k.ok(name+": 남김 까닭", !strings.Contains(out, "닫을 것: R2 t7") && strings.Contains(out, c.want))
		T, out, rc = balSweep(t, c.c)
		k = checker{t: t, out: &out, rc: &rc}
		k.ok(name+": hc kill 없음", !exists(T+"/killed-t7"))
	}
}
