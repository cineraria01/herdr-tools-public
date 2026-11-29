package main

// nasref.go(등록된 묶음의 문서 참조 지키기) — 대역·도우미(newTestNas·nasTree·reg·putCatalog·putAged)는 nas_test.go·nasretention_test.go

import (
	"strings"
	"testing"
	"time"
)

// 문서가 가리키는 묶음은 지우지 않고, 참조 설정이 없거나 git이 실패한 저장소는 묶음을 하나도 안 지움(알림 한 번)
func TestNasRetentionDocRefs(t *testing.T) {
	c, f, T := newTestNas(t)
	s := nasTree(t, c, T, "#\n")
	putAged(t, s+"qa/s/m1/2020-03-03.tar", "s", 0) // 저장소 s — 참조 설정은 있는데 git 실패
	putAged(t, s+"qa/u/m1/2020-03-03.tar", "u", 0) // 저장소 u — 참조 설정 없음
	putCatalog(t, s, "other.tsv", reg(c, "qa/s/m1/2020-03-03.tar", 100), reg(c, "qa/u/m1/2020-03-03.tar", 100))
	all := append(append([]string{}, treeExpired[:len(treeExpired)-1]...), "qa/s/m1/2020-03-03.tar", "qa/u/m1/2020-03-03.tar")
	putAged(t, s+".retention/pending-2000-01-01.txt", strings.Join(all, "\n")+"\n", 0) // tools v2는 오늘 처음 예고(알림이 나가게)
	f.grep["/clone/r"] = []string{"2020-02-02", "2019-09-09"}
	c.r = func(d time.Duration, env []string, name string, args ...string) result {
		if name == "git" && args[1] == "/clone/s" && args[2] == "fetch" {
			return result{rc: 1, errs: "fatal: unable to access"}
		}
		return f.run(d, env, name, args...)
	}
	c.retention()
	for p, keep := range map[string]bool{"qa/r/m1/2020-01-01.tar": false, "qa/r/m1/2020-02-02/a.log": true, "qa/r/m1/2020-02-02.files.sha256": true,
		"qa/s/m1/2020-03-03.tar": true, "qa/u/m1/2020-03-03.tar": true} {
		if exists(s+p) != keep {
			t.Errorf("문서 참조: %s 남음=%v, 바람 %v", p, exists(s+p), keep)
		}
	}
	refAlerts := 0
	for _, r := range f.reports {
		if strings.HasPrefix(r, "막힘|hc-nas-unknown|hc-nas-unknown:ref:s:") || strings.HasPrefix(r, "막힘|hc-nas-unknown|hc-nas-unknown:ref:u:") {
			refAlerts++
		}
	}
	if refAlerts != 2 || !strings.Contains(strings.Join(f.reports, "\n"), "문서가 가리켜 지킴 1묶음") {
		t.Fatalf("모르는 저장소마다 알림 한 번·예고에 문서가 가리킴 수: %v", f.reports)
	}
	c2, _, T2 := newTestNas(t) // 설정 자체를 못 읽으면 문서 참조를 보는 묶음(qa/·archive/…/.qa/)만 지키고 나머지는 그대로 지운다
	s2 := nasTree(t, c2, T2, "#\n")
	c2.refErr = "개인 설정 sweep.nas_ref_repo를 못 읽음"
	retainAfterNotice(t, c2, s2, treeExpired)
	if !exists(s2+"qa/r/m1/2020-01-01.tar") || exists(s2+"tools/x/v1/darwin-arm64/bin") || exists(s2+"archive/m1/w/old/f") {
		t.Fatal("참조 설정을 못 읽으면 qa만 지키고 나머지는 지운다")
	}
}

// archive/<기계>/<저장소>/.qa/<이름>.tar 묶음(기계 쪽 보관이 올린 날짜 아닌 .qa 폴더)은 archive 기한(옮긴날 180일)에 문서 참조 지키기를 더한다
func TestNasRetentionArchiveQARefs(t *testing.T) {
	c, f, T := newTestNas(t)
	s := T + "/nas/share/"
	putAged(t, s+"KEEP.txt", "#\n", 0)
	var all, lines []string
	for _, base := range []string{"archive/m1/r/.qa/_archive", "archive/m1/r/.qa/old-x", "archive/m1/u/.qa/y", "archive/m1/r/.qa/young"} {
		ago := 200
		if strings.HasSuffix(base, "young") {
			ago = 10
		}
		for _, n := range []string{".tar", ".tar.sha256", ".files.sha256"} {
			putAged(t, s+base+n, "z", 0)
			all = append(all, base+n)
		}
		lines = append(lines, reg(c, base+".tar", ago))
	}
	putCatalog(t, s, "hc-sweep-m1.tsv", lines...)
	f.grep["/clone/r"] = []string{"_archive", "2026-09-04"} // 문서가 .qa/_archive를 가리킴
	retainAfterNotice(t, c, s, all)
	for _, p := range all {
		keep := !strings.Contains(p, "old-x")
		if exists(s+p) != keep {
			t.Errorf("archive .qa 묶음: %s 남음=%v, 바람 %v", p, exists(s+p), keep)
		}
	}
	if !strings.Contains(strings.Join(f.reports, "\n"), "hc-nas-unknown:ref:u:") {
		t.Fatalf("참조를 모르는 저장소 u 알림: %v", f.reports)
	}
}

func TestNasParseRefRepos(t *testing.T) {
	m, err := parseRefRepos("a ~/w/a b /x/b", "/h")
	if err != nil || m["a"] != "/h/w/a" || m["b"] != "/x/b" {
		t.Fatalf("%v %v", m, err)
	}
	if _, err := parseRefRepos("a", "/h"); err == nil {
		t.Fatal("홀수 칸은 오류")
	}
}
