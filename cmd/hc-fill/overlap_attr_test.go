package main

// ht-overlap-attr 시험: 저장소 .gitattributes에 합칠 수 있다고 적힌 경로(merge=union·merge=ours·linguist-generated)는 overlap_ignore와
// 같은 길(ovDropped)로 겹침에서 빠진다 — 예약(lkeys)·실제 변경(actTick) 둘 다. 못 읽으면 빼지 않고, 손잡이 overlap_attr 0이면 안 읽는다

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

// oaRepo: 기본 가지 main에 .gitattributes(세 가지 표시 + glob·폴더·부정 꼴)와 코드 파일을 올린 저장소(원격 없음). ofSetup 위에 얹는다
func oaRepo(t *testing.T) string {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	tickReset()
	ovAttrReset()
	repo := t.TempDir() + "/app"
	actGitT(t, t.TempDir(), "init", "-q", "-b", "main", repo)
	writeT(t, repo+"/.gitattributes", "CHANGES.md merge=union\ngen/** merge=ours\n*.pb.go linguist-generated\n"+
		"gen/keep.go -merge\nnotes/*.txt merge=union\nnotes/hand.txt !merge\nlog.md linguist-generated=false\n")
	for _, f := range []string{"CHANGES.md", "gen/a.ts", "gen/sub/b.ts", "gen/keep.go", "api/x.pb.go", "notes/n.txt", "notes/hand.txt", "log.md", "cmd/x.go", "cmd/y.go"} {
		writeT(t, repo+"/"+f, "x\n")
	}
	actGitT(t, repo, "add", "-A")
	actGitT(t, repo, "commit", "-q", "-m", "init")
	confLines = append(lines("local here\nrepo app here "+repo+"\n"), confLines[2:]...) // ecSetup의 「repo app here …」를 이 저장소로
	return repo
}

func TestOvAttrDropped(t *testing.T) {
	ecSetup(t)
	setData(t)
	oaRepo(t)
	xs := []string{"CHANGES.md", "gen/a.ts", "gen/sub/b.ts", "gen/keep.go", "api/x.pb.go", "notes/n.txt", "notes/hand.txt", "log.md", "cmd/x.go", "gen/", "new/z.pb.go"}
	got := ovDropped("app", xs)
	// 폴더 키(gen/)는 그 아래가 다 합칠 수 있는지 몰라 안 뺀다 · 아직 없는 새 파일도 패턴대로(git과 같게) · 부정 꼴(-merge·!merge·=false)은 안 뺌
	want := map[string]string{"CHANGES.md": "merge=union", "gen/a.ts": "merge=ours", "gen/sub/b.ts": "merge=ours",
		"api/x.pb.go": "linguist-generated", "notes/n.txt": "merge=union", "new/z.pb.go": "linguist-generated"}
	for x, w := range want {
		want[x] = ".gitattributes " + w
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ovDropped\n got %v\nwant %v", got, want)
	}
	// 두 번째 프로세스(바퀴): 기본 가지가 그대로면 git check-attr를 다시 부르지 않는다(데이터 폴더 기억)
	ovAttrReset()
	tickReset()
	calls := ovAttrCalls
	if got2 := ovDropped("app", xs); !reflect.DeepEqual(got2, want) || ovAttrCalls != calls {
		t.Errorf("다음 바퀴: 같은 결과·check-attr 안 부름이어야 (got %v, 부름 %d→%d)", got2, calls, ovAttrCalls)
	}
}

// 두 레인이 표시된 경로만 겹치면 둘 다 뜨고, 코드 파일이 함께 겹치면 지금처럼 기다린다(까닭에는 코드 파일만)
func TestOvAttrRound(t *testing.T) {
	bf := ofSetup(t)
	repo := oaRepo(t)
	_ = repo
	OREC, OWN = nil, nil
	ofQueue(t,
		ofLane{name: "A", prio: "normal", brief: bf("A", "파일: gen/a.ts, CHANGES.md, api/x.pb.go\n")},
		ofLane{name: "B", prio: "normal", brief: bf("B", "파일: gen/a.ts, CHANGES.md, api/x.pb.go, notes/n.txt\n")},
		ofLane{name: "C", prio: "normal", brief: bf("C", "파일: CHANGES.md, cmd/x.go\n")},
		ofLane{name: "D", prio: "normal", brief: bf("D", "파일: CHANGES.md, cmd/x.go, notes/hand.txt\n")},
	)
	if got := ofRound(false); got != "A up, B up, C up, D wait" {
		t.Fatalf("바퀴: %s (고치기 전은 B wait — 표시된 경로도 겹침으로 셈)", got)
	}
	if got := rowsBar(OVWAIT); got != "D\tC\tcmd/x.go\t-\tapp|" {
		t.Errorf("겹침 대기 기록(코드 파일만): %q", got)
	}
}

// 손잡이 0 · .gitattributes 없음 · 저장소 못 읽음 → 빼지 않음(지금과 같은 키)
func TestOvAttrOff(t *testing.T) {
	bf := ecSetup(t)
	setData(t)
	repo := oaRepo(t)
	b := bf("b", "파일: gen/a.ts, CHANGES.md\n")
	if got := rowsBar(lkeys("app", b)); got != "" {
		t.Errorf("켬: 표시된 경로는 키가 없어야: %q", got)
	}
	confLines = append(confLines, "overlap_attr 0")
	ovAttrReset()
	if got := rowsBar(lkeys("app", b)); got != "R\tgen/a.ts|R\tCHANGES.md|" {
		t.Errorf("손잡이 0: %q", got)
	}
	confLines = confLines[:len(confLines)-1]
	// 기본 가지에서 .gitattributes를 지우면(작업 트리에는 남아도) 빼지 않는다 — 읽는 것은 기본 가지 판
	actGitT(t, repo, "rm", "-q", "--cached", ".gitattributes")
	actGitT(t, repo, "commit", "-q", "-m", "no attr")
	ovAttrReset()
	tickReset()
	if got := rowsBar(lkeys("app", b)); got != "R\tgen/a.ts|R\tCHANGES.md|" {
		t.Errorf(".gitattributes 없음: %q", got)
	}
	// 저장소가 git이 아니면(못 읽음) 빼지 않고 까닭 한 줄(프로젝트마다 한 번)
	if err := os.RemoveAll(repo + "/.git"); err != nil {
		t.Fatal(err)
	}
	ovAttrReset()
	tickReset()
	out := captured(t, func() {
		if got := rowsBar(lkeys("app", b)); got != "R\tgen/a.ts|R\tCHANGES.md|" {
			t.Errorf("못 읽음: %q", got)
		}
		lkeys("app", b)
	})
	if strings.Count(out, "겹침 .gitattributes 못 읽음 app") != 1 || !strings.Contains(out, "빼지 않음") {
		t.Errorf("못 읽음 까닭 한 줄: %q", out)
	}
}

// 실제 변경(키 A)도 같은 거름
func TestOvAttrActual(t *testing.T) {
	ecSetup(t)
	setData(t)
	repo := oaRepo(t)
	actGitT(t, repo, "worktree", "add", "-q", "-b", "live", repo+".wt/live", "main")
	wt := repo + ".wt/live"
	for _, f := range []string{"gen/a.ts", "CHANGES.md", "api/x.pb.go", "cmd/x.go", "gen/keep.go"} {
		writeT(t, wt+"/"+f, "y\n")
	}
	OREC = []Row{{"live", "app", "here", "t1", "s", "b", ",-,", "-"}}
	TERMS = []Term{{M: "here", Addr: "t1", Name: "live"}}
	actTick(nil)
	if got, want := ACT["app\tlive"], []string{"cmd/x.go", "gen/keep.go"}; !reflect.DeepEqual(got, want) {
		t.Errorf("실제 변경\n got %v\nwant %v", got, want)
	}
}

// 재감사 M3: add의 「비슷한 레인」이 끝난 줄까지 지시문마다 check-attr를 따로 띄우고 기억 파일을 매번 다시 썼다(405개 → 291번·12~25초).
// 지시문 여럿의 키를 모아 check-attr 한 번·기억 파일 한 번 — 판정(뺀 키)은 하나씩 부른 것과 같다
func TestOvAttrDupWarnBatch(t *testing.T) {
	bf := ofSetup(t)
	oaRepo(t)
	var ls []ofLane
	for i := range 12 {
		ls = append(ls, ofLane{name: "L" + itoa(int64(i)), prio: "normal", brief: bf("L"+itoa(int64(i)), "파일: gen/a.ts, cmd/x.go, notes/f"+itoa(int64(i))+".txt\n")})
	}
	ofQueue(t, ls...)
	nb := bf("new", "파일: gen/a.ts, cmd/x.go, CHANGES.md\n")
	c, w := ovAttrCalls, ovAttrWrites
	out := captured(t, func() { dupWarn("new", "app", nb) })
	if ovAttrCalls-c != 1 || ovAttrWrites-w != 1 {
		t.Fatalf("지시문 13개: check-attr %d번·기억 파일 %d번 (바람 1·1)", ovAttrCalls-c, ovAttrWrites-w)
	}
	if !strings.Contains(out, "비슷한 레인") || !strings.Contains(out, "cmd/x.go") || strings.Contains(out, "gen/a.ts") {
		t.Errorf("알림은 코드 파일로만(표시된 gen/a.ts는 빠짐): %q", out)
	}
	// 같은 판정: 묶어 부른 키 = 하나씩 부른 키
	ovAttrReset()
	if got := rowsBar(lkeys("app", nb)); got != "R\tcmd/x.go|" {
		t.Errorf("하나씩: %q", got)
	}
}

// 재감사 L3: check-attr 실패를 기억해 바퀴에 한 번만 띄우고 알림도 프로젝트마다 한 번
func TestOvAttrCheckFailOnce(t *testing.T) {
	bf := ecSetup(t)
	setData(t)
	oaRepo(t)
	ovAttrReset()
	m := ovAttrLoad(strings.TrimSuffix(repoOf("app", LOCAL), "/"))
	m.sha = "deadbeef" // 없는 판 — check-attr --source 종료 128(0만 40자는 git이 빈 판으로 받는다)
	c := ovAttrCalls
	out := captured(t, func() {
		lkeys("app", bf("a", "파일: gen/a.ts\n"))
		lkeys("app", bf("b", "파일: CHANGES.md\n"))
	})
	if ovAttrCalls-c != 1 {
		t.Errorf("check-attr 실패 뒤 다시 부름: %d번", ovAttrCalls-c)
	}
	if strings.Count(out, "겹침 .gitattributes 못 읽음") != 1 || !strings.Contains(out, "check-attr") {
		t.Errorf("못 읽음 알림 한 번(까닭 check-attr): %q", out)
	}
}

// 재감사 L4: 손잡이 0이면 dry-run 출력도 그 전과 같다(overlap_ignore 뺌 줄도 안 찍음)
func TestOvAttrOffDryQuiet(t *testing.T) {
	bf := ecSetup(t)
	setData(t)
	oaRepo(t)
	confLines = append(confLines, "overlap_attr 0", "overlap_ignore app docs/*")
	od, op := dry, P
	defer func() { dry, P = od, op }()
	dry, P = true, "[dry-run] "
	b := bf("b", "파일: docs/a.md, cmd/x.go\n")
	out := captured(t, func() {
		if got := rowsBar(lkeys("app", b)); got != "R\tcmd/x.go|" {
			t.Errorf("overlap_ignore는 그대로 뺀다: %q", got)
		}
	})
	if strings.Contains(out, "겹침 뺌") {
		t.Errorf("손잡이 0: 뺌 줄이 없어야: %q", out)
	}
}

// dry-run은 뺀 경로와 까닭을 보인다
func TestOvAttrDryShows(t *testing.T) {
	bf := ecSetup(t)
	setData(t)
	oaRepo(t)
	od, op := dry, P
	defer func() { dry, P = od, op }()
	dry, P = true, "[dry-run] "
	b := bf("b", "파일: gen/a.ts, cmd/x.go\n")
	out := captured(t, func() { lkeys("app", b); lkeys("app", b) })
	if strings.Count(out, "[dry-run] 겹침 뺌 app: gen/a.ts (.gitattributes merge=ours)") != 1 {
		t.Errorf("dry-run 뺌 표시(한 번): %q", out)
	}
}
