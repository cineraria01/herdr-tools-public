package main

// ht-wait-age-escalate(2026-11-30): 오래 선 것 — 바퀴가 까닭 종류마다 처음 본 때(whysince.tsv)를 적고, 손댈 것이 그 나이로 단계를 올린다.
// advFx(lane-c가 lane-a와 겹침 대기, 주인 m/t1) 위에 가짜 시계로 바퀴를 돈다. 고치기 전 코드로는 whySave·adviseToReps·SELF nudge가 없어
// 컴파일부터 실패한다(①~⑤). 문턱이 0이면 지금과 같다는 것은 stFx가 age_ 손잡이를 모두 0으로 두고 기존 advise·state 시험을 그대로 도는 것

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/opsstate"
)

// ageOff: 오래 선 것 단계 끔 — 문턱 0이면 지금과 같은 출력이라 기존 advise·state 시험(stFx·hwSetup)이 그대로 그 고정이다(새 시험은 ageFx가 켠다)
func ageOff() {
	for _, k := range []string{"age_overlap1", "age_overlap2", "age_early", "age_seat", "age_merge1", "age_merge2", "age_blocked2", "age_blocked3", "age_done"} {
		confLines = append(confLines, k+" 0")
	}
}

// ageFx: advFx + age_ 손잡이 기본(지시문 값) + 저장소 칸을 함께 적는 가짜 hc-lane + nudge를 적는 가짜 SELF
func ageFx(t *testing.T) {
	t.Helper()
	advFx(t)
	var keep []string
	for _, l := range confLines {
		if !strings.HasPrefix(l, "age_") {
			keep = append(keep, l)
		}
	}
	confLines = keep
	akWrite(t, "hc-lane", "#!/bin/sh\nprintf '%s repo=%s\\n' \"$*\" \"$HC_LANE_REPO_ID\" >>'"+DATA+"/report.log'\n")
	akWrite(t, "self", "#!/bin/sh\nprintf '%s\\n' \"$*\" >>'"+DATA+"/self.log'\n[ -f '"+DATA+"/self.fail' ] && exit 1\n"+
		"printf '%s\\tw/t5\\t%s\\n' \"$2\" \"$(date +%s)\" >>'"+DATA+"/nudge.tsv'\n")
	oself := SELF
	t.Cleanup(func() { SELF = oself })
	SELF = DATA + "/self"
}

func ageSince(t *testing.T, kind string, at time.Time) {
	t.Helper()
	akWrite(t, "whysince.tsv", "lane-c\tr3\t"+kind+"\t"+strconv.FormatInt(at.Unix(), 10)+"\n")
}

func ageLaneC(t *testing.T) []string {
	var o []string
	for _, l := range reports(t) {
		if strings.Contains(l, "lane-c") {
			o = append(o, l)
		}
	}
	return o
}

// ① 겹침만 44분 → 없음, 50분 → 주인에게 1단계 한 번, 그 뒤 바퀴에 되풀이 없음, 2시간 31분 넘음 → 2단계(주인 + 프로젝트 대표 — 13칸 저장소)
func TestAgeTickOverlap(t *testing.T) {
	ageFx(t)
	git := t.TempDir()
	if out, err := exec.Command("sh", "-c", "git init -q '"+git+"' && git -C '"+git+"' remote add origin git@github.com:Some/App.git").CombinedOutput(); err != nil {
		t.Fatalf("git: %v %s", err, out)
	}
	confLines = append([]string{"repo app m " + git}, confLines...)
	now := time.Now()
	ageSince(t, "겹침", now.Add(-44*time.Minute))
	adviseTick(now)
	if r := ageLaneC(t); len(r) != 0 {
		t.Fatalf("44분에 사건: %q", r)
	}
	adviseTick(now.Add(6 * time.Minute))
	r := ageLaneC(t)
	if len(r) != 1 || !strings.Contains(r[0], "--to m/t1") || !strings.Contains(r[0], "1단계") || !has(akKeys(t), "free-wait@1:lane-c") {
		t.Fatalf("50분 1단계: %q 열쇠 %q", r, akKeys(t))
	}
	adviseTick(now.Add(12 * time.Minute))
	adviseTick(now.Add(18 * time.Minute))
	if r := ageLaneC(t); len(r) != 1 {
		t.Fatalf("1단계 되풀이: %q", r)
	}
	adviseTick(now.Add(108 * time.Minute)) // 이 까닭으로 2시간 32분
	r = ageLaneC(t)
	if len(r) != 3 || !strings.Contains(r[1], "--to m/t1") || !strings.Contains(r[1], "2단계") ||
		strings.Contains(r[2], "--to") || !strings.Contains(r[2], "repo=github.com/some/app") {
		t.Fatalf("2단계(주인 + 대표): %q", r)
	}
	for _, l := range r {
		t.Logf("사건: %s", l)
	}
	t.Logf("advise.tsv 열쇠: %q", akKeys(t))
	adviseTick(now.Add(114 * time.Minute))
	if r := ageLaneC(t); len(r) != 3 {
		t.Fatalf("2단계 되풀이: %q", r)
	}
	// 상태 한 장(hc-fill state --json과 같은 길): 올린 단계가 attention 맨 위·위험, queue.waits에 이 까닭 나이
	s, f := stateCollectF(now.Add(114 * time.Minute))
	tr := opsstate.Trim(s, knobInt("state_done"))
	stateAttn(&tr, f, stateThresholds(), stateHandle(f))
	var j strings.Builder
	if err := opsstate.JSON(&j, tr); err != nil {
		t.Fatal(err)
	}
	a := tr.Attention
	if len(a) == 0 || a[0].Key != "free-wait@2:lane-c" || !a[0].Up || a[0].Level != opsstate.LvCrit || len(tr.Queue.Waits) == 0 {
		t.Fatalf("attention 맨 위: %+v", a)
	}
	i := strings.Index(j.String(), `"attention":`)
	t.Logf("state --json attention[0]: %.400s", j.String()[i:])
	t.Logf("state --json queue: %+v", tr.Queue.Waits[0])
}

// ①-2 운영 에이전트 「조치」(실제 설정): 사건마다 키가 달라야 한다 — hc-lane report는 같은 키를 「이미 있음」으로 버리고 종료 0이라
// 올린 단계의 대표 사건·둘째 프로젝트 사건이 사라졌다(감사 atpbniy 중간 1). 대역도 같은 키는 안 적는다
func TestAgeAgentKeysDistinct(t *testing.T) {
	ageFx(t)
	oc := CONF
	t.Cleanup(func() { CONF = oc })
	if err := os.MkdirAll(DATA+"/conf", 0o755); err != nil {
		t.Fatal(err)
	}
	CONF = DATA + "/conf/hc-fill.tsv"
	akWrite(t, "conf/ops-agent.md", "# 운영 에이전트 틀\n")
	confLines = append(confLines, "ops_agent 조치", "ops_agent_launch true")
	akWrite(t, "hc-lane", "#!/bin/sh\nk=; p=; for a in \"$@\"; do [ \"$p\" = --key ] && k=$a; p=$a; done\n"+
		"[ -n \"$k\" ] && grep -qF -- \"--key $k \" '"+DATA+"/report.log' 2>/dev/null && { echo \"이미 있음(키 $k)\"; exit 0; }\n"+
		"printf '%s repo=%s\\n' \"$*\" \"$HC_LANE_REPO_ID\" >>'"+DATA+"/report.log'\n")
	now := time.Now()
	ageSince(t, "겹침", now.Add(-151*time.Minute))
	adviseTick(now)
	r := ageLaneC(t)
	if len(r) != 2 || !strings.Contains(r[0], "--key hf:advise:agent:") || !strings.Contains(r[1], "--key hf:advise:agent:") {
		t.Fatalf("올린 단계 주인·대표 두 사건(서로 다른 키): %q", r)
	}
	// 주인 없는 항목이 프로젝트 둘 → 두 사건 모두 적힘
	k := adviseToReps([]opsstate.Item{{Key: "merge-slow:a", Kind: "merge-slow", What: "느림 a", Project: "a"},
		{Key: "merge-slow:b", Kind: "merge-slow", What: "느림 b", Project: "b"}}, now)
	if len(k) != 2 || grepN(reports(t), "느림 a") != 1 || grepN(reports(t), "느림 b") != 1 {
		t.Fatalf("프로젝트 둘: 열쇠 %q 사건 %q", k, reports(t))
	}
}

// ② 바퀴 기록: 앞 레인이 바뀌어도(같은 까닭) 처음 본 때를 잇고, 까닭이 바뀌면(겹침 → 자리) 새로 센다
func TestAgeWhySaveChain(t *testing.T) {
	ageFx(t)
	now := time.Now()
	since := func() (string, string) {
		for _, r := range readRows(DATA + "/whysince.tsv") {
			if r.F(wsLane) == "lane-c" {
				return r.F(wsKind), r.F(wsSince)
			}
		}
		return "", ""
	}
	whySave(now)
	k0, s0 := since()
	if k0 != "겹침" || s0 != strconv.FormatInt(now.Unix(), 10) {
		t.Fatalf("처음: %q %q", k0, s0)
	}
	akWrite(t, "overlap.tsv", "lane-c\tlane-x\tdocs/x.md\t-\tapp\n")
	whySave(now.Add(10 * time.Minute))
	if k, s := since(); k != "겹침" || s != s0 {
		t.Fatalf("앞 레인 바뀜: %q %q (처음 %q)", k, s, s0)
	}
	if w := adviseWait(qrowW("lane-c"), now.Add(10*time.Minute)); w.WhyS == nil || *w.WhyS != 600 {
		t.Fatalf("이어 센 나이: %v", w.WhyS)
	}
	akWrite(t, "overlap.tsv", "")
	whySave(now.Add(20 * time.Minute))
	if k, s := since(); k != "자리" || s != strconv.FormatInt(now.Add(20*time.Minute).Unix(), 10) {
		t.Fatalf("까닭 바뀜: %q %q", k, s)
	}
	// 상태 한 장: 대기 줄마다 이 까닭으로 n분째
	s, _ := stateCollectF(now.Add(30 * time.Minute))
	var got *opsstate.Waiting
	for i := range s.Queue.Waits {
		if s.Queue.Waits[i].Lane == "lane-c" {
			got = &s.Queue.Waits[i]
		}
	}
	if got == nil || got.WhyKind != "자리" || got.WhyS == nil || *got.WhyS != 600 {
		t.Fatalf("queue.waits: %+v", s.Queue.Waits)
	}
}

// ③ done·보고 없음·배경 실행 없음 → 대기열이 한 번 깨움(지휘에 안 감), 깨운 뒤 문턱 넘어 그대로 → 주인. 배경 실행이면 안 깨움
func TestAgeTickDoneNudge(t *testing.T) {
	ageFx(t)
	w := []string{"w/t5", "lane-a", "done", "t2", watchName("m/t1"), "idle"}
	akLs(t, false, w...)
	now := time.Now()
	adviseTick(now)
	nd, _ := os.ReadFile(DATA + "/self.log")
	// 깨우는 글은 「완료 보고가 없다」(nudge 기본 글 「일시 오류로 턴이 끊겼다」가 아니다 — ht-age-alert-route 1-사)
	if !strings.HasPrefix(string(nd), "nudge lane-a "+nudgeDoneMsg+" --why") || grepN(reports(t), "끝났는데 보고 없음: lane-a") != 0 {
		t.Fatalf("깨움: %q 사건 %q", nd, reports(t))
	}
	adviseTick(now.Add(6 * time.Minute))
	if grepN(reports(t), "끝났는데 보고 없음: lane-a") != 0 {
		t.Fatalf("깨운 뒤 6분에 사건: %q", reports(t))
	}
	adviseTick(now.Add(12 * time.Minute))
	if n := grepN(reports(t), "끝났는데 보고 없음: lane-a"); n != 1 || grepN(reports(t), "--to m/t1") == 0 {
		t.Fatalf("깨운 뒤 12분: %q", reports(t))
	}
	if b, _ := os.ReadFile(DATA + "/self.log"); strings.Count(string(b), "nudge") != 1 {
		t.Fatalf("깨움 횟수: %q", b)
	}
}

func TestAgeTickDoneBgNoNudge(t *testing.T) {
	ageFx(t)
	akLs(t, false, "w/t5", "lane-a", "done", "t2", watchName("m/t1"), "idle")
	akWrite(t, "rest.tsv", restRow("w/t5", "lane-a", "done", "busy", "배경 작업 1개 도는 중")) // 바퀴의 쉼 한 문: 턴 끝 + 안에서 일이 돎
	adviseTick(time.Now())
	if _, err := os.Stat(DATA + "/self.log"); err == nil || grepN(reports(t), "끝났는데 보고 없음: lane-a") != 0 {
		t.Fatalf("배경 실행인데 깨움·사건: %q", reports(t))
	}
}

// ④ 깨우기를 못 하면(받는 쪽 막힘 등) 지금처럼 주인에게 바로
func TestAgeTickDoneNudgeFails(t *testing.T) {
	ageFx(t)
	akLs(t, false, "w/t5", "lane-a", "done", "t2", watchName("m/t1"), "idle")
	akWrite(t, "self.fail", "")
	adviseTick(time.Now())
	if grepN(reports(t), "끝났는데 보고 없음: lane-a") != 1 {
		t.Fatalf("깨움 실패인데 주인에게 안 감: %q", reports(t))
	}
}

// ⑤ 레인 없는 프로젝트 항목 → 사건 13칸 저장소가 그 프로젝트(watch가 alert_coord@<프로젝트>로), 프로젝트 모름은 지금처럼 저장소 없이
func TestAgeProjectItemRepo(t *testing.T) {
	ageFx(t)
	git := t.TempDir()
	if out, err := exec.Command("sh", "-c", "git init -q '"+git+"' && git -C '"+git+"' remote add origin https://github.com/o/Sel.git").CombinedOutput(); err != nil {
		t.Fatalf("git: %v %s", err, out)
	}
	confLines = append(confLines, "repo sel m "+git)
	k := adviseToReps([]opsstate.Item{{Key: "merge-slow:sel", Kind: "merge-slow", What: "병합 줄이 느림: sel", Project: "sel"},
		{Key: "deploy:w", Kind: "deploy", What: "배포 w"}}, time.Now())
	r := reports(t)
	if len(k) != 2 || len(r) != 2 || !strings.HasSuffix(r[0], "repo=github.com/o/sel") || !strings.HasSuffix(r[1], "repo=") {
		t.Fatalf("사건 %q 열쇠 %q", r, k)
	}
}

// ht-age-alert-route(2026-12-01 재감사): 올린 단계 알림이 받는 쪽에 맞게 가도록. 재감사의 재현 시험(recheck)을 이름을 고쳐 넣었다

// agentFx: ageFx + 운영 에이전트 「조치」(실제 설정). 가짜 hc-lane은 같은 --key를 실제 hc-lane report처럼 「<이름> <상태>: 이미 있음(키 …)」·종료 0
func agentFx(t *testing.T) {
	t.Helper()
	ageFx(t)
	oc := CONF
	t.Cleanup(func() { CONF = oc })
	if err := os.MkdirAll(DATA+"/conf", 0o755); err != nil {
		t.Fatal(err)
	}
	CONF = DATA + "/conf/hc-fill.tsv"
	akWrite(t, "conf/ops-agent.md", "# 운영 에이전트 틀\n")
	confLines = append(confLines, "ops_agent 조치", "ops_agent_launch true")
	akWrite(t, "hc-lane", "#!/bin/sh\nk=; p=; for a in \"$@\"; do [ \"$p\" = --key ] && k=$a; p=$a; done\n"+
		"[ -n \"$k\" ] && grep -qF -- \"--key $k \" '"+DATA+"/report.log' 2>/dev/null && { echo \"hc-fill-advise 중간: 이미 있음(키 $k)\"; exit 0; }\n"+
		"printf '%s repo=%s\\n' \"$*\" \"$HC_LANE_REPO_ID\" >>'"+DATA+"/report.log'\n")
}

// twoOwners: lane-c(주인 m/t1)와 lane-d(주인 m/t2)가 같은 프로젝트 app에서 겹침으로 2시간 31분 — 둘 다 올린 단계(2단계)
func twoOwners(t *testing.T, now time.Time) {
	t.Helper()
	add := now.Add(-3 * time.Hour).Format("2006-01-02T15:04")
	q, _ := os.ReadFile(DATA + "/queue.tsv")
	akWrite(t, "queue.tsv", string(q)+strings.Join([]string{"lane-d", "app", DATA + "/briefs/added/lane-d.md", "-", "-", "wait", "-", "-", "-", add, "-", "m/t2", "normal", "-", "-", "-", "r4"}, "\t")+"\n")
	akWrite(t, "overlap.tsv", "lane-c\tlane-a\tdocs/x.md\t-\tapp\nlane-d\tlane-a\tdocs/x.md\t-\tapp\n")
	at := strconv.FormatInt(now.Add(-151*time.Minute).Unix(), 10)
	akWrite(t, "whysince.tsv", "lane-c\tr3\t겹침\t"+at+"\nlane-d\tr4\t겹침\t"+at+"\n")
}

// 1-나: 한 바퀴에 같은 프로젝트의 올린 단계가 주인 둘에서 나오면 대표 사건은 프로젝트마다 하나(둘 다 담음) — 주인마다 부르면 둘째가
// 같은 키로 버려지고 열쇠는 보낸 것으로 남았다. 같은 키가 「이미 있음」으로 버려지면 그 열쇠를 남기지 않는다
func TestAgeRepOnePerProject(t *testing.T) {
	agentFx(t)
	now := time.Now()
	twoOwners(t, now)
	adviseTick(now)
	r := reports(t)
	var rep []string
	for _, l := range r {
		t.Logf("사건: %s", l)
		if !strings.Contains(l, "--to") {
			rep = append(rep, l)
		}
	}
	if grepN(r, "--to m/t1") != 1 || grepN(r, "--to m/t2") != 1 || len(rep) != 1 || !strings.Contains(rep[0], "외 1") ||
		!has(akKeys(t), "free-wait@2:lane-c") || !has(akKeys(t), "free-wait@2:lane-d") {
		t.Fatalf("주인 둘 + 프로젝트 대표 하나(둘 다 담음): 대표 %q 열쇠 %q", rep, akKeys(t))
	}
	// 같은 초·같은 프로젝트를 또 보내면 hc-lane이 「이미 있음」으로 버린다 — 보낸 것으로 치지 않는다(다음 바퀴에 다시)
	it := []opsstate.Item{{Key: "merge-slow:app", Kind: "merge-slow", What: "병합 줄이 느림: app", Project: "app"}}
	if k := adviseToReps(it, now.Add(time.Minute)); len(k) != 1 {
		t.Fatalf("첫 보냄 열쇠: %q", k)
	}
	if k := adviseToReps(it, now.Add(time.Minute)); len(k) != 0 {
		t.Fatalf("「이미 있음」으로 버려졌는데 보낸 것으로 남김: %q", k)
	}
}

// 1-가: 운영 에이전트가 끔이어도 대표 사건에는 늘 키(주인 사건과 다름) — 키가 없으면 watch의 뜻 열쇠가 같은 초의 주인 사건과 같아 대표 몫이 버려졌다
func TestAgeRepAlwaysKeyed(t *testing.T) {
	ageFx(t)
	now := time.Now()
	ageSince(t, "겹침", now.Add(-151*time.Minute))
	adviseTick(now)
	r := ageLaneC(t)
	for _, l := range r {
		t.Logf("사건: %s", l)
	}
	if len(r) != 2 || strings.Contains(r[0], "--key") || strings.Contains(r[1], "--to") || !strings.Contains(r[1], "--key hf:advise:rep:") {
		t.Fatalf("주인 사건(키 없음)·대표 사건(키 hf:advise:rep:): %q", r)
	}
}

// laneAItems: 손댈 것(oa면 운영 에이전트가 맡을 것만) 가운데 lane-a 열쇠
func laneAItems(oa bool) []string {
	its := adviseNow(time.Now()).Items
	if oa {
		its = oaScoped(its)
	}
	var o []string
	for _, it := range its {
		if strings.HasSuffix(it.Key, ":lane-a") {
			o = append(o, it.Key)
		}
	}
	return o
}

// 1-마: advise_every 0(사건 끔)이면 대기열이 깨우는 틱이 안 돈다 — 대기열 몫(1단계)이 없고 단계 없는 항목으로 운영 에이전트가 맡는다.
// 상황판 처리 칸도 「hc-fill 대기열이 nudge로 깨움」이라고 하지 않는다
func TestAgeDoneEveryZeroAgentTakes(t *testing.T) {
	ageFx(t) // age_done 기본 10
	confLines = append([]string{"advise_every 0"}, confLines...)
	akLs(t, false, "w/t5", "lane-a", "done", "t2", watchName("m/t1"), "idle")
	a := laneAItems(true)
	t.Logf("advise_every 0 · age_done 10 — 운영 에이전트가 맡을 lane-a 항목: %q", a)
	if len(a) != 1 || a[0] != "lane-done:lane-a" {
		t.Fatalf("끝났는데 보고 없는 레인을 아무도 안 본다: %q", a)
	}
	now := time.Now()
	s, f := stateCollectF(now)
	tr := opsstate.Trim(s, knobInt("state_done"))
	stateAttn(&tr, f, stateThresholds(), stateHandle(f))
	seen := false
	for _, x := range tr.Attention {
		if x.Key == "lane-done:lane-a" {
			seen = true
			t.Logf("상황판 처리 칸: %+v", x.Handling)
			if x.Handling.By == "hc-fill 대기열" {
				t.Fatalf("틱이 꺼졌는데 상황판은 대기열이 깨운다고: %+v", x.Handling)
			}
		}
	}
	if !seen {
		t.Fatalf("상황판에 lane-done:lane-a 없음: %+v", tr.Attention)
	}
	confLines = confLines[1:] // 대조: 틱이 돌면(advise_every 기본) 대기열 몫 — 운영 에이전트 목록에서 빠진다
	if a := laneAItems(true); len(a) != 0 || len(laneAItems(false)) != 1 {
		t.Fatalf("틱이 도는데 운영 에이전트에게도: %q", a)
	}
}

// 대조: age_done 0(옛 동작)이면 같은 설정에서 운영 에이전트가 단계 없는 항목을 맡는다
func TestAgeDoneOffAgentTakes(t *testing.T) {
	ageFx(t)
	confLines = append([]string{"advise_every 0", "age_done 0"}, confLines...)
	akLs(t, false, "w/t5", "lane-a", "done", "t2", watchName("m/t1"), "idle")
	if a := laneAItems(true); len(a) != 1 || a[0] != "lane-done:lane-a" {
		t.Fatalf("대조: %q", a)
	}
}

// 1-바: 병합기 모름 바퀴에는 그 프로젝트의 병합 줄 항목 열쇠를 모두 붙든다 — merge-wait는 이름이 레인이라 프로젝트(대기열 줄)로 본다
func TestAgeMergeWaitHeld(t *testing.T) {
	ageFx(t)
	held := adviseHeld([]opsstate.Item{{Key: "unknown:merger:app", Kind: "unknown"}})
	got := map[string]bool{}
	for _, k := range []string{"merge-slow:app", "merge-stall:app", "merge-wait@1:lane-c", "merge-wait@1:lane-zz", "lane-error:lane-c"} {
		got[k] = held(k)
		got["oa "+k] = oaHidden([]string{"merger:app"}, k)
	}
	t.Logf("붙듦: %v", got)
	if !got["merge-slow:app"] || !got["merge-stall:app"] || !got["merge-wait@1:lane-c"] || !got["oa merge-wait@1:lane-c"] || !got["oa merge-slow:app"] ||
		got["merge-wait@1:lane-zz"] || got["lane-error:lane-c"] || got["oa lane-error:lane-c"] {
		t.Fatalf("병합기 모름 바퀴의 붙듦: %v", got)
	}
}

// 지휘 범위 추가(대기열 재감사 M4): 까닭 「줄」(앞선 겹침 대기 줄 뒤)은 「겹침」과 한 종류로 나이를 센다 — 겹침 60분 → 줄 60분 → 겹침 40분
// = 160분째. 겹침 → 줄 → 겹침마다 0부터 세어 40분째로 나왔다. 차례 규칙(줄인 동안 항목 없음)은 그대로
func TestAgeQueueBehindKeepsOverlapAge(t *testing.T) {
	ageFx(t)
	t0 := time.Now().Add(-160 * time.Minute)
	kind := func() (string, string) {
		for _, r := range readRows(DATA + "/whysince.tsv") {
			if r.F(wsLane) == "lane-c" {
				return r.F(wsKind), r.F(wsSince)
			}
		}
		return "", ""
	}
	whySave(t0) // 겹침(앞 lane-a 떠 있음)
	akWrite(t, "overlap.tsv", "lane-c\tlane-x\tdocs/x.md\t-\tapp\t줄\n")
	whySave(t0.Add(60 * time.Minute)) // 줄(앞선 겹침 대기 줄 lane-x 뒤)
	k1, s1 := kind()
	behind := adviseWait(qrowW("lane-c"), t0.Add(90*time.Minute))
	akWrite(t, "overlap.tsv", "lane-c\tlane-a\tdocs/x.md\t-\tapp\n")
	whySave(t0.Add(120 * time.Minute)) // 다시 겹침
	k2, s2 := kind()
	now := t0.Add(160 * time.Minute)
	w := adviseWait(qrowW("lane-c"), now)
	var keys []string
	for _, it := range adviseNow(now).Items {
		if strings.HasSuffix(it.Key, ":lane-c") {
			keys = append(keys, it.Key+" — "+it.What)
		}
	}
	t.Logf("줄일 때 종류 %s(까닭 %s) 처음 본 초 %s · 다시 겹침 %s %s · 나이 %v · 항목 %q", k1, behind.Why(), s1, k2, s2, *w.WhyS/60, keys)
	at := strconv.FormatInt(t0.Unix(), 10)
	if behind.Why() != "줄" || k1 != "겹침" || s1 != at || k2 != "겹침" || s2 != at || w.WhyS == nil || *w.WhyS/60 != 160 ||
		len(keys) != 1 || !strings.HasPrefix(keys[0], "free-wait@2:lane-c") || !strings.Contains(keys[0], "2시간40분째") {
		t.Fatalf("줄을 지나도 겹침 나이를 잇고 문턱대로 단계(age_overlap2 150분 → 2단계): %q", keys)
	}
}

// 1-라: 바퀴가 일부러 세운 줄(반송됨 대기 — 다시 낸 제출이 병합 줄에, 선행 없는 주차)은 까닭 종류 「반송」·「주차」 — 「자리 없어 오래 선 줄」로 안 나간다
func TestAgeHeldRowsNotSeatWait(t *testing.T) {
	ageFx(t)
	now := time.Now()
	add := now.Add(-3 * time.Hour).Format("2006-01-02T15:04")
	q, _ := os.ReadFile(DATA + "/queue.tsv")
	for _, m := range []string{"bounced", "parked"} {
		q = append(q, []byte(strings.Join([]string{"lane-" + m, "app", DATA + "/briefs/added/x.md", "-", "-", "wait", "-", "-", "-", add, "-", "m/t1", "normal", m, "-", "-", "r-" + m}, "\t")+"\n")...)
	}
	akWrite(t, "queue.tsv", string(q))
	whySave(now.Add(-61 * time.Minute)) // 바퀴가 61분 전에 처음 봄
	kinds := map[string]string{}
	for _, r := range readRows(DATA + "/whysince.tsv") {
		kinds[r.F(wsLane)] = r.F(wsKind)
	}
	t.Logf("whysince 종류: %v", kinds)
	for _, it := range adviseNow(now).Items {
		if strings.Contains(it.Key, "lane-bounced") || strings.Contains(it.Key, "lane-parked") {
			t.Errorf("일부러 세워 둔 줄이 손댈 것으로: %s — %s", it.Key, it.What)
		}
	}
	if kinds["lane-bounced"] != "반송" || kinds["lane-parked"] != "주차" {
		t.Fatalf("까닭 종류: %v", kinds)
	}
}
