//go:build !windows

package main

import (
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"herdr-tools/internal/journal"
	"herdr-tools/internal/knob"
	"herdr-tools/internal/opsstate"
	"herdr-tools/internal/verified"
)

// ht-machine-out: 받기 상태(pause@ 0·1·2)·machineAct 한 함수·병합 검증 목록에서 「뺌」 빼기

func maAct(t *testing.T, r machReq) {
	t.Helper()
	if err := machineAct(r, time.Now()); err != nil {
		t.Fatal(err)
	}
}

// maRemote: 가짜 원격(o.git)과 이 기계 클론(r) — 기계 here(이 기계)·box-1·box-2, 프로젝트 app의 merger_verifiers box-1,box-2.
// 손잡이·설정 파일·일지는 시험 폴더(knobFix). 돌려줌: 원격 폴더, 표식의 기계 목록 읽기
func maRemote(t *testing.T) (string, func() string) {
	t.Helper()
	knobFix(t)
	d := t.TempDir()
	t.Setenv("HERDR_TOOLS_CONFIG", d+"/cfg")
	t.Setenv(journal.Env, d+"/journal.jsonl")
	for k, v := range map[string]string{"GIT_CONFIG_NOSYSTEM": "1", "GIT_CONFIG_GLOBAL": "/dev/null"} {
		t.Setenv(k, v)
	}
	g := func(args ...string) string {
		o, err := exec.Command("git", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, o)
		}
		return strings.TrimSpace(string(o))
	}
	g("init", "-q", "--bare", d+"/o.git")
	g("clone", "-q", d+"/o.git", d+"/r")
	confLines = []string{"local here", "machine here 3 -", "machine box-1 3 -", "machine box-2 3 -",
		"repo app here " + d + "/r", "repo app box-1 /srv/app", "repo app box-2 /srv/app2", "merger_verifiers app box-1,box-2"}
	list := func() string {
		o, err := exec.Command("git", "--git-dir="+d+"/o.git", "log", "-1", "--format=%B", verified.VerifiersRef).CombinedOutput()
		if err != nil {
			return "(표식 없음)"
		}
		var ms []string
		for _, v := range verified.ParseVerifiers(string(o)) {
			ms = append(ms, v.Machine)
		}
		return strings.Join(ms, ",")
	}
	return d, list
}

// 「뺌」(2) → 표식에서 빠짐, 「이번 일까지만」(1) → 지금처럼 들어 있음, --resume → 돌아옴.
// 운영 장면 ③: 빼기를 넣은 뒤 다음 바퀴가 올리기 전에는 표식에 그대로(그 사이 병합기 바퀴 한 번은 고를 수 있다) — 「병합기에 아직 안 닿음」
func TestMachineOutSpecVerifiers(t *testing.T) {
	_, list := maRemote(t)
	specVerifiersTick()
	if got := list(); got != "box-1,box-2" {
		t.Fatalf("처음 목록: %q", got)
	}
	maAct(t, machReq{M: "box-1", Act: maOut, Why: "급히 뺌"})
	if machHold("box-1") != holdOut || !machPaused("box-1") {
		t.Fatalf("뺌 판정: %d", machHold("box-1"))
	}
	if got := list(); got != "box-1,box-2" || outReached("box-1") || !strings.Contains(machAdj("box-1"), "뺌 · "+outPendingWord) {
		t.Fatalf("바퀴 전(장면 ③): 목록 %q 닿음 %v 조정 %q", got, outReached("box-1"), machAdj("box-1"))
	}
	specVerifiersTick()
	if got := list(); got != "box-2" || !outReached("box-1") || strings.Contains(machAdj("box-1"), outPendingWord) {
		t.Fatalf("다음 바퀴: 목록 %q 닿음 %v 조정 %q", got, outReached("box-1"), machAdj("box-1"))
	}
	maAct(t, machReq{M: "box-2", Act: maDrain, Why: "이번 일까지만"})
	specVerifiersTick()
	if got := list(); got != "box-2" || machHold("box-2") != 1 || !machPaused("box-2") {
		t.Fatalf("이번 일까지만은 목록에 그대로: %q (%d)", got, machHold("box-2"))
	}
	maAct(t, machReq{M: "box-1", Act: maAccept})
	maAct(t, machReq{M: "box-2", Act: maAccept})
	specVerifiersTick()
	if got := list(); got != "box-1,box-2" || machHold("box-1") != 0 || machHold("box-2") != 0 {
		t.Fatalf("--resume은 1·2 모두 풂: %q (%d·%d)", got, machHold("box-1"), machHold("box-2"))
	}
}

// 모두 뺌 → 표식은 지우고(병합기는 직접 검증) 뺀 기계는 닿음으로 남긴다. 사람이 merger_land_on에 적어 둔 기계도 뺌이 이김(바퀴 로그 한 줄)
func TestMachineOutAllAndLandOn(t *testing.T) {
	_, list := maRemote(t)
	if err := knobSet([]string{"merger_land_on@app", "box-1", "--why", "손으로 고정"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	specVerifiersTick()
	maAct(t, machReq{M: "box-1", Act: maOut, Why: "x"})
	out := captured(t, specVerifiersTick)
	if !strings.Contains(out, "merger_land_on에 적힌 box-1도 뺌이 이김") || list() != "box-2" {
		t.Fatalf("land_on 줄: %q 목록 %q", out, list())
	}
	maAct(t, machReq{M: "box-2", Act: maOut, Why: "x"})
	specVerifiersTick()
	if got := list(); got != "(표식 없음)" || !outReached("box-1") || !outReached("box-2") {
		t.Fatalf("모두 뺌: 목록 %q 닿음 %v·%v", got, outReached("box-1"), outReached("box-2"))
	}
}

// 운영 장면 ④: 표식 올리기가 실패하면 상태에 「병합기에 아직 안 닿음」, 다음 바퀴에 다시
func TestMachineOutPushFails(t *testing.T) {
	d, list := maRemote(t)
	specVerifiersTick()
	maAct(t, machReq{M: "box-2", Act: maOut, Why: "x"})
	if err := os.Rename(d+"/o.git", d+"/o.away"); err != nil {
		t.Fatal(err)
	}
	specVerifiersTick()
	if outReached("box-2") {
		t.Fatal("못 올렸는데 닿음")
	}
	if err := os.Rename(d+"/o.away", d+"/o.git"); err != nil {
		t.Fatal(err)
	}
	if got := list(); got != "box-1,box-2" {
		t.Fatalf("실패한 바퀴는 표식 그대로: %q", got)
	}
	specVerifiersTick()
	if got := list(); got != "box-1" || !outReached("box-2") {
		t.Fatalf("다음 바퀴에 다시: %q 닿음 %v", got, outReached("box-2"))
	}
}

// 「뺌」·「이번 일까지만」 둘 다 새 레인 0, 그 기계에 떠 있는 레인의 자동 감사는 뜸(0은 대조 — 같은 차림에 새 레인이 뜬다)
func TestMachineHoldLanesAudit(t *testing.T) {
	for _, act := range []string{"", maDrain, maOut} {
		t.Run("act="+act, func(t *testing.T) {
			x := asSetup(t, "4", true)
			t.Setenv("HERDR_TOOLS_CONFIG", x.d+"/cfg")
			t.Setenv(journal.Env, x.d+"/journal.jsonl")
			knobOnce, knobES = sync.Once{}, nil
			t.Cleanup(func() { knobOnce, knobES = sync.Once{}, nil })
			if act != "" {
				maAct(t, machReq{M: "here", Act: act, Why: "점검"})
			}
			lc, au := x.round()
			if lc != (act == "") || !au {
				t.Fatalf("새 레인 놓임 %v·감사 놓임 %v", lc, au)
			}
			if n, why := machRoom(machines()[0], false); act != "" && (n != 0 || why != "멈춤(조정)") {
				t.Fatalf("빈 자리 셈: %d %q", n, why)
			}
		})
	}
}

// --for 30 뒤 저절로 전 상태(설정 파일의 이번 일까지만으로), 운영 장면 ①: 설정 파일에 쌓인 pause@ 1로 처음 돌 때 뜻 그대로,
// --resume은 설정 파일 값도 덮어 풂(0)
func TestMachineOutForAndConfFile(t *testing.T) {
	d, list := maRemote(t)
	if err := os.MkdirAll(d+"/cfg", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(d+"/cfg/"+knob.ConfName, []byte("pause@box-1 1 # 정해 둔 이번 일까지만\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	knobOnce, knobES = sync.Once{}, nil
	specVerifiersTick()
	if lv, _, from := machHoldAt("box-1", time.Now()); lv != 1 || from != "설정 파일" || list() != "box-1,box-2" {
		t.Fatalf("장면 ①: %d %q 목록 %q", lv, from, list())
	}
	now := time.Now()
	maAct(t, machReq{M: "box-1", Act: maOut, For: "30", Why: "잠깐 뺌"})
	if lv, until, from := machHoldAt("box-1", now); lv != 2 || from != "실행 중 조정" || until < now.Add(29*time.Minute).Unix() {
		t.Fatalf("--out --for 30: %d %d %q", lv, until, from)
	}
	e := knobEntries()["pause@box-1"]
	e.Until = now.Unix() - 1
	if err := knob.Set(knob.Path(HOME), e, true, now); err != nil {
		t.Fatal(err)
	}
	knobOnce, knobES = sync.Once{}, nil
	if lv, _, from := machHoldAt("box-1", time.Now()); lv != 1 || from != "설정 파일" {
		t.Fatalf("기한 뒤 전 상태(설정 파일 1): %d %q", lv, from)
	}
	maAct(t, machReq{M: "box-1", Act: maAccept})
	if lv := machHold("box-1"); lv != 0 || knobEntries()["pause@box-1"].Value != "0" {
		t.Fatalf("--resume은 설정 파일의 멈춤도 덮어 풂: %d %+v", lv, knobEntries()["pause@box-1"])
	}
	if err := machineAct(machReq{M: "box-1", Act: maAccept, For: "30"}, time.Now()); err == nil {
		t.Fatal("받기에 --for를 받았다")
	}
}

// 운영 장면 ②: 같은 명령 두 번 — 같은 결과, 일지는 사실대로(전 값 -·2), 누가는 부른 쪽(웹은 web:<기기>)
func TestMachineActTwiceJournal(t *testing.T) {
	maRemote(t)
	for i := 0; i < 2; i++ {
		maAct(t, machReq{M: "box-1", Act: maOut, Why: "급히", By: "web:phone"})
	}
	if machHold("box-1") != holdOut || knobEntries()["pause@box-1"].By != "web:phone" {
		t.Fatalf("두 번 뒤: %d %+v", machHold("box-1"), knobEntries()["pause@box-1"])
	}
	es, _, err := journal.Read(journal.Filter{})
	if err != nil {
		t.Fatal(err)
	}
	var st []string
	for _, e := range es {
		if e.Target == "pause@box-1" && e.By == "web:phone" && e.Action == "knob set" {
			st = append(st, e.State)
		}
	}
	if len(st) != 2 || !strings.HasPrefix(st[0], "전 -(") || !strings.HasPrefix(st[1], "전 2(손잡이) → 2") {
		t.Fatalf("일지 전 값: %q", st)
	}
	b, _ := os.ReadFile(DATA + "/machine.log")
	if strings.Count(string(b), "\tweb:phone\tbox-1\tout\t") != 2 {
		t.Fatalf("조정 기록: %q", b)
	}
}

// --tier는 knob set tier@와 같은 값·같은 검사, -면 지움
func TestMachineTier(t *testing.T) {
	maRemote(t)
	maAct(t, machReq{M: "box-1", Act: maTier, Val: "2", Why: "앞으로"})
	if err := knobSet([]string{"tier@box-2", "2", "--why", "앞으로"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	knobOnce, knobES = sync.Once{}, nil
	a, b := knobEntries()["tier@box-1"], knobEntries()["tier@box-2"]
	if a.Value != "2" || a.Value != b.Value || a.Why != b.Why || !strings.Contains(machAdj("box-1"), "등급 2") {
		t.Fatalf("같은 값: %+v · %+v", a, b)
	}
	for _, v := range []string{"10", "x", "-1"} {
		e1 := machineAct(machReq{M: "box-1", Act: maTier, Val: v, Why: "x"}, time.Now())
		e2 := knobSet([]string{"tier@box-1", v, "--why", "x"}, time.Now())
		if e1 == nil || e2 == nil || e1.Error() != e2.Error() {
			t.Fatalf("같은 검사 %q: %v · %v", v, e1, e2)
		}
	}
	maAct(t, machReq{M: "box-1", Act: maTier, Val: "-"})
	if _, ok := knobEntries()["tier@box-1"]; ok {
		t.Fatal("--tier - 가 안 지움")
	}
	if err := machineAct(machReq{M: "nobox", Act: maOut, Why: "x"}, time.Now()); err == nil {
		t.Fatal("설정에 없는 기계를 받았다")
	}
}

// 상태 한 장의 받기 상태 칸(json) — 받는 중·이번 일까지만·뺌, 기한·출처, 표식에 아직 안 닿음
func TestStateAcceptFields(t *testing.T) {
	stFx(t, `{"machines":[{"name":"w","state":"connected"},{"name":"x","state":"connected"}]}`)
	t.Setenv("HERDR_TOOLS_CONFIG", DATA+"/cfg")
	confLines = append(confLines, "merger_verifiers app x")
	maAct(t, machReq{M: "w", Act: maDrain, Why: "이번 일까지만", For: "30"})
	maAct(t, machReq{M: "x", Act: maOut, Why: "뺌"})
	by := map[string]opsstate.Machine{}
	for _, m := range stateCollect(time.Now()).Machines {
		by[m.Name] = m
	}
	if m := by["m"]; m.Accept != opsstate.AcceptOn || m.AcceptFrom != "" || m.OutPending {
		t.Fatalf("받는 중: %+v", m)
	}
	if w := by["w"]; w.Accept != opsstate.AcceptDrain || w.AcceptUntil == 0 || w.AcceptFrom != "실행 중 조정" || w.OutPending {
		t.Fatalf("이번 일까지만: %q %d %q %v", w.Accept, w.AcceptUntil, w.AcceptFrom, w.OutPending)
	}
	if x := by["x"]; x.Accept != opsstate.AcceptOut || x.AcceptUntil != 0 || !x.OutPending || !strings.Contains(x.Steer, "뺌 · "+outPendingWord) {
		t.Fatalf("뺌(표식 전): %q %d %v %q", x.Accept, x.AcceptUntil, x.OutPending, x.Steer)
	}
}

// 운영 에이전트는 기계 빼기·순위를 바꾸지 않는다(knob으로 같은 손잡이를 바꾸는 길도) — 지금 허락된 조정은 그대로
func TestOpsAgentNoOutTier(t *testing.T) {
	for _, a := range [][]string{
		{"machine", "box", "--out", "--why", "x"},
		{"machine", "box", "--tier", "1", "--why", "x"},
		{"knob", "set", "tier@box", "1", "--why", "x"},
		{"knob", "unset", "tier@box"},
		{"knob", "set", "pause@box", "2", "--why", "x"},
		{"knob", "set", "--why", "x", "tier@box", "3"}, // 인자 순서를 바꿔도(감사 atpbxzd 중간 1)
		{"knob", "set", "pause@box", "--why", "x", "2"},
		{"knob", "set", "--dry-run", "pause@box", "2", "--why", "x"},
		{"knob", "unset", "--why", "x", "tier@box"},
	} {
		if w := oaHandoff(a[0], a[1:]); w != "기계 빼기·순위는 사람이 정한다" {
			t.Errorf("%v: %q", a, w)
		}
	}
	for _, a := range [][]string{
		{"machine", "box", "--pause", "--why", "x"},
		{"machine", "box", "--seats", "2", "--for", "30", "--why", "--out"},
		{"knob", "set", "pause@box", "1", "--why", "x"},
		{"knob", "set", "seats@box", "2", "--why", "tier@box"},
		{"knob", "set", "--why", "2", "pause@box", "1"},
	} {
		if w := oaHandoff(a[0], a[1:]); w != "" {
			t.Errorf("%v는 허락: %q", a, w)
		}
	}
}
