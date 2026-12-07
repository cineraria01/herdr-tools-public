//go:build !windows

package main

// ht-full-audit-fix 항목 12(번들 수명주기) — hc-fill 쪽 ①~④

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func fabGit(t *testing.T, dir string, a ...string) string {
	t.Helper()
	c := exec.Command("git", append([]string{"-C", dir}, a...)...)
	c.Env = append(os.Environ(), "GIT_AUTHOR_DATE=2030-01-01T00:00:00Z", "GIT_COMMITTER_DATE=2030-01-01T00:00:00Z",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@e", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@e")
	o, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", a, err, o)
	}
	return strings.TrimSpace(string(o))
}

// 항목 18: 접수 전 커밋 시각이어도 레인이 만든 표(제목 머리·레인 착지 표식)가 있으면 바탕(커밋 없는 완료)으로 보지 않는다 — 재접수·시계 차.
// 다른 레인 제목의 옛 커밋(진짜 바탕)은 지금처럼 바탕
func TestDoneBaseLaneMade(t *testing.T) {
	setData(t)
	ol, ocf := LOCAL, confLines
	t.Cleanup(func() { LOCAL, confLines = ol, ocf })
	LOCAL, FETCHED, FETCHBAD = "m", "", ""
	pcRef, pcMarks = map[string]pcRes{}, map[string]pcRes{}
	d := t.TempDir()
	origin, repo := d+"/origin.git", d+"/repo"
	fabGit(t, d, "init", "-q", "--bare", "-b", "main", origin)
	fabGit(t, d, "clone", "-q", origin, repo)
	fabGit(t, repo, "commit", "-q", "--allow-empty", "-m", "other: 바탕") // 2030-01-01(fabGit 날짜)
	base := fabGit(t, repo, "rev-parse", "HEAD")
	fabGit(t, repo, "commit", "-q", "--allow-empty", "-m", "w1: 레인 일")
	own := fabGit(t, repo, "rev-parse", "HEAD")
	fabGit(t, repo, "commit", "-q", "--allow-empty", "-m", "정리 커밋")
	marked := fabGit(t, repo, "rev-parse", "HEAD")
	fabGit(t, repo, "push", "-q", "origin", "HEAD:main", marked+":refs/hc-landed/w1/1893456000")
	fabGit(t, repo, "remote", "set-head", "origin", "main")
	confLines = []string{"local m", "repo app m " + repo}
	// 접수는 커밋 시각(2030-01-01)보다 하루 뒤 — 재접수했거나 레인 기계 시계가 늦은 꼴
	r := Row{"w1", "app", "-", "-", "-", "up", "m", "m/t1", "-", "t", "-", "t0", "normal", "-", "auto", "-", "r1893542400-1-1"}
	for sha, want := range map[string]bool{base: true, own: false, marked: false} {
		if got := doneBase(r, sha, doneBorn); got != want {
			t.Errorf("doneBase(%s) = %v, 바람 %v", sha[:8], got, want)
		}
	}
}

// ① 번들 하위 레인의 먼저 띄움·이어 가기 기준은 origin/bundle/<이름>(없으면 기본 가지), 쌓음과 겹쳐 주입하지 않는다
func TestBundleBaseNoStack(t *testing.T) {
	tcFx(t, nil, "w1: 본 일")
	confLines = append(confLines, "stack app")
	if fetchProj("app") != 0 {
		t.Fatal("fetchProj")
	}
	if err := bundlePut("w1", "bx"); err != nil {
		t.Fatal(err)
	}
	if got := bundleBase("w1", "origin/main"); got != "origin/main" {
		t.Fatalf("번들 브랜치가 아직 없으면 기본 가지: %q", got)
	}
	fabGit(t, FR, "update-ref", "refs/remotes/origin/bundle/bx", "HEAD")
	if got := bundleBase("w1", "origin/main"); got != "origin/bundle/bx" {
		t.Fatalf("번들 하위 레인 기준: %q", got)
	}
	if got := bundleBase("nx", "origin/main"); got != "origin/main" {
		t.Fatalf("번들 밖 레인은 기본 가지: %q", got)
	}
	if stackRowOK(qrow("w1")) {
		t.Fatal("번들 하위 레인은 쌓아 띄움 대상이 아니어야")
	}
	if !stackRowOK(qrow("nx")) {
		t.Fatal("번들 밖 같은 프로젝트 줄은 그대로 쌓음 대상")
	}
	old := STACK
	t.Cleanup(func() { STACK = old })
	STACK = "pre@abc"
	if e := strings.Join(bundleLaunchEnvs("w1"), " "); strings.Contains(e, "HC_LANE_STACK") || !strings.Contains(e, "HC_LANE_BUNDLE=bx") {
		t.Fatalf("번들 레인 환경: %q", e)
	}
	if e := strings.Join(bundleLaunchEnvs("nx"), " "); !strings.Contains(e, "HC_LANE_STACK=pre@abc") {
		t.Fatalf("번들 밖 레인은 쌓음 환경 그대로: %q", e)
	}
}

// ② --bundle과 --then: 이어 붙인 단계가 번들 브랜치에 착지했으면 거짓 막힘 없음
func TestBundleThenLandedOnBundle(t *testing.T) {
	ev := tcFx(t, []string{"w1-a"}, "w1: 본 일")
	if err := bundlePut("w1", "bx"); err != nil {
		t.Fatal(err)
	}
	repo := DATA + "/repo"
	c := fabGit(t, repo, "commit-tree", "HEAD^{tree}", "-p", "HEAD", "-m", "w1-a: 둘째 단계")
	fabGit(t, repo, "update-ref", "refs/remotes/origin/bundle/bx", c)
	thenCheckTick()
	if e := ev(); e != "" {
		t.Fatalf("번들 브랜치에 착지한 단계로 막힘: %q", e)
	}
}

// ③ rm이 번들 기록을 걷는다 — 하위 레인은 그 줄, 통합 레인 bundle-<이름>은 그 번들 전부(다시 넣기 되풀이 막기)
func TestBundleRmCleans(t *testing.T) {
	x := rejSetup(t)
	q, _ := os.ReadFile(Q)
	line := strings.Join([]string{"bundle-bx", "p", x.d + "/brief.md", "-", "-", "wait", "-", "-", "-", "t", "-", "t9", "high", "-", "-", "-", "r2"}, "\t")
	rejW(t, Q, string(q)+line+"\n")
	for _, ln := range []string{"l1", "l2"} {
		if err := bundlePut(ln, "bx"); err != nil {
			t.Fatal(err)
		}
	}
	dupCapture(t, func() { rmCmd([]string{"l1", "--why", "필요 없어짐"}) })
	if got := strings.Join(bundleMembers()["bx"], ","); got != "l2" {
		t.Fatalf("하위 레인 rm 뒤 번들 하위: %q, 바람 l2", got)
	}
	dupCapture(t, func() { rmCmd([]string{"bundle-bx", "--why", "다시 짬"}) })
	if got := bundleMembers()["bx"]; len(got) != 0 {
		t.Fatalf("통합 레인 rm 뒤 번들 기록이 남음: %q", got)
	}
}

// ④ 통합 레인 지시문은 번들 브랜치를 지우라 하지 않고, hc-fill이 main 착지가 확인된 뒤에만 지운다(반송·떠 있음이면 남김)
func TestBundleFinishAfterLanded(t *testing.T) {
	setData(t)
	ol, od, ocf := LOCAL, dry, confLines
	t.Cleanup(func() { LOCAL, dry, confLines = ol, od, ocf })
	LOCAL, dry, FETCHED, FETCHBAD = "m", false, "", ""
	pcRef = map[string]pcRes{}
	d := t.TempDir()
	origin, repo := d+"/origin.git", d+"/repo"
	fabGit(t, d, "init", "-q", "--bare", "-b", "main", origin)
	fabGit(t, d, "clone", "-q", origin, repo)
	fabGit(t, repo, "commit", "-q", "--allow-empty", "-m", "seed")
	fabGit(t, repo, "push", "-q", "origin", "HEAD:main", "HEAD:refs/heads/bundle/bx")
	confLines = []string{"local m", "repo app m " + repo}
	if err := bundlePut("s1", "bx"); err != nil {
		t.Fatal(err)
	}
	row := Row{"bundle-bx", "app", DATA + "/b.md", "-", "-", "up", "m", "m/t1", "-", "t", "-", "t0", "high", "-", "auto", "-", "r9"}
	rejW(t, Q, row.Line()+"\n")
	bundleTick()
	if !strings.Contains(fabGit(t, origin, "for-each-ref", "refs/heads/bundle/"), "bundle/bx") || bundleOf("s1") != "bx" {
		t.Fatal("착지 전(떠 있음)에 번들 브랜치·기록을 지움")
	}
	rejW(t, Q, rowEndSet(row, rowEndV{endLanded, time.Now().Unix(), "abcd1234"}).Line()+"\n")
	FETCHED = ""
	bundleTick()
	if o := fabGit(t, origin, "for-each-ref", "refs/heads/bundle/"); o != "" {
		t.Fatalf("main 착지 뒤 번들 브랜치가 남음: %q", o)
	}
	if bundleOf("s1") != "" {
		t.Fatal("main 착지 뒤 번들 기록이 남음")
	}
	body := ""
	dry = false
	bundleEnqueueFinal("by", "bundle-by", "app", "-", []string{"s9"})
	if b, err := os.ReadFile(DATA + "/briefs/bundle/bundle-by.md"); err == nil {
		body = string(b)
	}
	if body == "" || strings.Contains(body, "git push origin :refs/heads/bundle/") {
		t.Fatalf("통합 레인 지시문이 착지 확인 전 번들 브랜치를 지우라 함: %q", body)
	}
}
