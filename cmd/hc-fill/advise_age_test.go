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
	if !strings.HasPrefix(string(nd), "nudge lane-a --why") || grepN(reports(t), "끝났는데 보고 없음: lane-a") != 0 {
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
	akWrite(t, "hang.tsv", "lane-a\tw/t5\t"+hangBgLive+"\t1\t-\n")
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
