package main

// 감사 atp9u0s 지적을 시험으로 — 폴더 묶음의 파일은 체크섬목록에 적힌 것만(중간 1), 등록부 줄 깊이(중간 1), 묶음끼리 겹친 파일은 젊은 쪽이
// 지킴(중간 2), C의 --dry-run은 아무것도 안 바꿈(중간 3), 같은 NAS경로 여러 줄은 가장 새 옮긴날 줄(낮음 4). 도우미는 nasretention_test.go

import (
	"io"
	"os"
	"strings"
	"testing"
)

// row: 등록부 한 줄 — 체크섬목록을 따로 준다
func row(c *nasCtx, p, sum string, ago int) string {
	return strings.Join([]string{"m1", "-", "/orig/" + p, c.share + "/" + p, "0", c.share + "/" + sum, c.now.AddDate(0, 0, -ago).Format("2006-01-02")}, "\t")
}

// 감사 재현: 옮긴날 뒤에 폴더에 들어온 파일(체크섬목록에 없음)은 등록 안 된 것 — 안 지운다
func TestAuditLaterFileInFolder(t *testing.T) {
	c, _, T := newTestNas(t)
	s := T + "/nas/share/"
	putAged(t, s+"KEEP.txt", "#\n", 0)
	putAged(t, s+"archive/m1/p/w/old.bin", "o", 0)
	putAged(t, s+"archive/m1/p/w.files.sha256", sumList("old.bin"), 0)
	putAged(t, s+"archive/m1/p/w/added-yesterday.bin", "n", 0)
	putCatalog(t, s, "manual.tsv", reg(c, "archive/m1/p/w/", 200))
	retainAfterNotice(t, c, s, []string{"archive/m1/p/w/old.bin", "archive/m1/p/w.files.sha256", "archive/m1/p/w/added-yesterday.bin"})
	if exists(s+"archive/m1/p/w/old.bin") || exists(s+"archive/m1/p/w.files.sha256") || !exists(s+"archive/m1/p/w/added-yesterday.bin") {
		t.Fatalf("목록에 적힌 것만 지워야: old.bin 남음=%v 목록 남음=%v 나중 파일 남음=%v", exists(s+"archive/m1/p/w/old.bin"),
			exists(s+"archive/m1/p/w.files.sha256"), exists(s+"archive/m1/p/w/added-yesterday.bin"))
	}
}

// 체크섬목록이 없거나 비었거나 꼴이 틀리면(위로 벗어난 경로 포함) 그 폴더 묶음은 모름 — 통째 지키고 묶음마다 키 하나로 알림
func TestNasFolderSumUnknown(t *testing.T) {
	for name, body := range map[string]string{"없음": "", "빔": "\n", "꼴": "h\n", "위로": strings.Repeat("ab", 32) + "  ../x\n", "절대": strings.Repeat("ab", 32) + "  /x\n"} {
		c, f, T := newTestNas(t)
		s := T + "/nas/share/"
		putAged(t, s+"KEEP.txt", "#\n", 0)
		putAged(t, s+"archive/m1/p/w/f", "f", 0)
		putAged(t, s+"archive/m1/p/x", "x", 0)
		if name != "없음" {
			putAged(t, s+"archive/m1/p/w.files.sha256", body, 0)
		}
		putCatalog(t, s, "manual.tsv", reg(c, "archive/m1/p/w/", 200))
		retainAfterNotice(t, c, s, []string{"archive/m1/p/w/f", "archive/m1/p/w.files.sha256", "archive/m1/p/x"})
		if !exists(s+"archive/m1/p/w/f") || (name != "없음" && !exists(s+"archive/m1/p/w.files.sha256")) {
			t.Errorf("%s: 모르는 폴더 묶음을 지움", name)
		}
		if len(f.reports) != 1 || !strings.HasPrefix(f.reports[0], "막힘|hc-nas-unknown|hc-nas-unknown:sum:") {
			t.Errorf("%s: 알림 %v", name, f.reports)
		}
		c.retention() // 다음 실행도 같은 키(hc-lane이 키로 한 번만 알림)
		if len(f.reports) != 2 || strings.Split(f.reports[0], "|")[2] != strings.Split(f.reports[1], "|")[2] {
			t.Errorf("%s: 키가 같아야: %v", name, f.reports)
		}
	}
}

// 감사 재현: 너무 얕은 줄(archive/<기계>/ 하나)·모르는 자리는 칸 틀림 — 그 실행은 아무것도 안 지움
func TestAuditBroadFolder(t *testing.T) {
	for _, p := range []string{"archive/m1/", "archive/m1/p/", "qa/r/m1/", "tools/x/", "media/", "other/a/b/c.tar"} {
		c, f, T := newTestNas(t)
		s := nasTree(t, c, T, "#\n")
		putAged(t, s+"archive/m1/other/x", "x", 0)
		putCatalog(t, s, "broad.tsv", reg(c, p, 200))
		retainAfterNotice(t, c, s, append(append([]string{}, treeExpired...), "archive/m1/other/x"))
		for _, q := range append(append([]string{}, treeExpired...), "archive/m1/other/x") {
			if !exists(s + q) {
				t.Errorf("%s: 칸 틀림인데 지움 %s", p, q)
			}
		}
		if len(f.reports) != 1 || !strings.HasPrefix(f.reports[0], "막힘|hc-nas-unknown|hc-nas-unknown:catalog:") {
			t.Errorf("%s: 알림 %v", p, f.reports)
		}
	}
	c, f, T := newTestNas(t) // archive/<기계>/<파일> 파일 묶음은 받는다(그 파일과 짝만)
	s := T + "/nas/share/"
	putAged(t, s+"KEEP.txt", "#\n", 0)
	all := []string{"archive/m1/x.tar", "archive/m1/x.tar.sha256", "archive/m1/x.files.sha256"}
	for _, p := range append(all, "archive/m1/y") {
		putAged(t, s+p, "x", 0)
	}
	putCatalog(t, s, "manual.tsv", reg(c, "archive/m1/x.tar", 200))
	retainAfterNotice(t, c, s, append(all, "archive/m1/y"))
	for _, p := range all {
		if exists(s + p) {
			t.Errorf("archive/<기계>/<파일> 묶음을 안 지움: %s %v", p, f.reports)
		}
	}
	if !exists(s + "archive/m1/y") {
		t.Error("곁의 등록 안 된 파일을 지움")
	}
}

// 겹친 파일은 지키는 쪽이 이김 — 기한 넘은 폴더 묶음 안의 젊은 등록 tar, 체크섬목록 하나를 함께 쓰는 두 묶음(한쪽만 기한 넘음)
func TestNasAliveOverlap(t *testing.T) {
	c, _, T := newTestNas(t)
	s := T + "/nas/share/"
	putAged(t, s+"KEEP.txt", "#\n", 0)
	putAged(t, s+"archive/m1/p/w/f", "f", 0)
	putAged(t, s+"archive/m1/p/w/inner.tar", "t", 0)
	putAged(t, s+"archive/m1/p/w/inner.tar.sha256", "h", 0)
	putAged(t, s+"archive/m1/p/w.files.sha256", sumList("f", "inner.tar", "inner.tar.sha256"), 0)
	putAged(t, s+"qa/r/m1/a.tar", "a", 0)
	putAged(t, s+"qa/r/m1/b.tar", "b", 0)
	putAged(t, s+"qa/r/m1/shared.files.sha256", "h", 0)
	putCatalog(t, s, "manual.tsv", reg(c, "archive/m1/p/w/", 200), row(c, "archive/m1/p/w/inner.tar", "archive/m1/p/w/inner.tar.sha256", 10),
		row(c, "qa/r/m1/a.tar", "qa/r/m1/shared.files.sha256", 100), row(c, "qa/r/m1/b.tar", "qa/r/m1/shared.files.sha256", 10))
	all := []string{"archive/m1/p/w/f", "archive/m1/p/w/inner.tar", "archive/m1/p/w/inner.tar.sha256", "archive/m1/p/w.files.sha256",
		"qa/r/m1/a.tar", "qa/r/m1/b.tar", "qa/r/m1/shared.files.sha256"}
	retainAfterNotice(t, c, s, all)
	for p, keep := range map[string]bool{"archive/m1/p/w/f": false, "archive/m1/p/w.files.sha256": false, "archive/m1/p/w/inner.tar": true,
		"archive/m1/p/w/inner.tar.sha256": true, "qa/r/m1/a.tar": false, "qa/r/m1/b.tar": true, "qa/r/m1/shared.files.sha256": true} {
		if exists(s+p) != keep {
			t.Errorf("겹침: %s 남음=%v, 바람 %v", p, exists(s+p), keep)
		}
	}
}

// 같은 NAS경로가 여러 줄이면 가장 새 옮긴날 줄의 칸을 통째로(체크섬목록도), 폴더·파일이 줄마다 다르면 칸 틀림
func TestNasCatalogDupRows(t *testing.T) {
	for _, newerFirst := range []bool{false, true} {
		c, _, T := newTestNas(t)
		s := T + "/nas/share/"
		putAged(t, s+"KEEP.txt", "#\n", 0)
		putAged(t, s+"archive/m1/p/w/f1", "1", 0)
		putAged(t, s+"archive/m1/p/w/f2", "2", 0)
		putAged(t, s+"archive/m1/p/A.files.sha256", sumList("f1"), 0)
		putAged(t, s+"archive/m1/p/B.files.sha256", sumList("f2"), 0)
		old, nw := row(c, "archive/m1/p/w/", "archive/m1/p/A.files.sha256", 400), row(c, "archive/m1/p/w/", "archive/m1/p/B.files.sha256", 200)
		if newerFirst {
			putCatalog(t, s, "manual.tsv", nw, old)
		} else {
			putCatalog(t, s, "manual.tsv", old, nw)
		}
		retainAfterNotice(t, c, s, []string{"archive/m1/p/w/f1", "archive/m1/p/w/f2", "archive/m1/p/A.files.sha256", "archive/m1/p/B.files.sha256"})
		if !exists(s+"archive/m1/p/w/f1") || !exists(s+"archive/m1/p/A.files.sha256") || exists(s+"archive/m1/p/w/f2") || exists(s+"archive/m1/p/B.files.sha256") {
			t.Errorf("새 줄 먼저=%v: 새 줄의 체크섬목록(B·f2)만 지워야", newerFirst)
		}
	}
	c, f, T := newTestNas(t)
	s := nasTree(t, c, T, "#\n")
	putCatalog(t, s, "mix.tsv", reg(c, "qa/r/m1/2020-01-01.tar/", 300))
	retainAfterNotice(t, c, s, treeExpired)
	if !exists(s+"qa/r/m1/2020-01-01.tar") || len(f.reports) != 1 || !strings.HasPrefix(f.reports[0], "막힘|hc-nas-unknown|hc-nas-unknown:catalog:") {
		t.Fatalf("폴더·파일이 다른 두 줄은 칸 틀림: %v", f.reports)
	}
}

// C의 --dry-run: 어제 예고·할당량 넘음이 있어도 파일·예고·지운 기록 그대로, rclone delete·copyto 없음, 알림 없음, 「지울 것」 줄만
func TestNasRetentionDry(t *testing.T) {
	c, f, T := newTestNas(t)
	s := nasTree(t, c, T, "#\n")
	putAged(t, s+".retention/pending-2000-01-01.txt", strings.Join(treeExpired, "\n")+"\n", 0)
	defer func(q func(int) int64) { quotaFull = q }(quotaFull)
	quotaFull = func(int) int64 { return 10 }
	c.dry = true
	rd, w, _ := os.Pipe()
	o := os.Stdout
	os.Stdout = w
	got := make(chan []byte)
	go func() { b, _ := io.ReadAll(rd); got <- b }()
	failed := c.retention()
	os.Stdout = o
	w.Close()
	out := string(<-got)
	if failed {
		t.Fatal("실패로 봄")
	}
	for _, p := range append(append([]string{}, treeExpired...), treeKept...) {
		if !exists(s + p) {
			t.Errorf("dry인데 지움: %s", p)
		}
	}
	if exists(s+".retention/pending-"+c.today()+".txt") || exists(s+catalogDeleted) {
		t.Error("dry인데 예고·지운 기록을 씀")
	}
	for _, call := range f.calls {
		if strings.HasPrefix(call, "delete") || strings.HasPrefix(call, "copyto") {
			t.Errorf("dry인데 바꾸는 rclone: %s", call)
		}
	}
	if len(f.reports) != 0 {
		t.Errorf("dry인데 알림: %v", f.reports)
	}
	if !strings.Contains(out, "NAS 기한 (지울 것): "+treeExpired[0]) || !strings.Contains(out, "NAS 할당량 (지울 것):") {
		t.Errorf("dry 출력에 지울 것 줄이 없음:\n%s", out)
	}
}
