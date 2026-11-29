package main

// nasretention.go·nascatalog.go — 등록부에 있는 묶음만, 나이는 옮긴날(파일 mtime은 일부러 반대로 둔다). 대역·도우미(newTestNas·putAged)는 nas_test.go

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/lockx"
)

// reg: 등록부 한 줄 — 공유 폴더 기준 p(폴더면 끝 /), 옮긴날 ago일 전, 체크섬목록은 <p에서 .tar·/ 뗀 것>.files.sha256
func reg(c *nasCtx, p string, ago int) string {
	sum := strings.TrimSuffix(strings.TrimSuffix(p, "/"), ".tar") + ".files.sha256"
	return strings.Join([]string{"m1", "-", "/orig/" + p, c.share + "/" + p, "0", c.share + "/" + sum, c.now.AddDate(0, 0, -ago).Format("2006-01-02")}, "\t")
}

func putCatalog(t *testing.T, s, name string, lines ...string) {
	t.Helper()
	putAged(t, s+".catalog/"+name, catalogHead+"\n"+strings.Join(lines, "\n")+"\n", 0)
}

// nasTree: 기한 시험의 NAS(두 등록부). 파일 mtime은 옮긴날과 반대 — 나이는 등록부로만 센다. 등록 안 된 것도 둔다(안 지워야)
func nasTree(t *testing.T, c *nasCtx, T, keep string) string {
	s := T + "/nas/share/"
	for _, n := range []string{".tar", ".tar.sha256", ".files.sha256"} {
		putAged(t, s+"qa/r/m1/2020-01-01"+n, "old", 0)          // 옮긴날 100일 전 → 지움
		putAged(t, s+"qa/r/m1/2020-03-03"+n, "new", 4000*day)   // 옮긴날 10일 전 → 안 지움(이름 날짜·mtime 무시)
		putAged(t, s+"qa/r/m1/2019-01-01"+n, "stray", 4000*day) // 등록 안 됨 → 안 지움
	}
	putAged(t, s+"qa/r/m1/2020-02-02/a.log", "fold", 0) // 폴더 묶음, 옮긴날 100일 전
	putAged(t, s+"qa/r/m1/2020-02-02/sub/b", "fold", 0)
	putAged(t, s+"qa/r/m1/2020-02-02.files.sha256", sumList("a.log", "sub/b"), 0)
	putAged(t, s+"archive/m1/w/old/f", "f", 0) // 옮긴날 200일 전
	putAged(t, s+"archive/m1/w/old.files.sha256", sumList("f"), 0)
	putAged(t, s+"archive/m1/w/young/f", "f", 400*day) // 옮긴날 10일 전
	putAged(t, s+"archive/m1/w/young.files.sha256", sumList("f"), 400*day)
	putAged(t, s+"archive/m1/w/stray/f", "f", 400*day) // 등록 안 됨
	putAged(t, s+"archive/m1/w/stray.sha256", "h", 400*day)
	var tools []string
	for i := 1; i <= 5; i++ {
		putAged(t, fmt.Sprintf("%stools/x/v%d/darwin-arm64/bin", s, i), "b", 0)
		putAged(t, fmt.Sprintf("%stools/x/v%d/darwin-arm64.files.sha256", s, i), sumList("bin"), 0)
		tools = append(tools, reg(c, fmt.Sprintf("tools/x/v%d/darwin-arm64/", i), 10-i)) // v5가 가장 새것
	}
	putAged(t, s+"tools/y/v1/bin", "b", 4000*day) // 등록 안 된 도구
	putAged(t, s+"media/clip.mp4", "m", 3000*day)
	if keep != "" {
		putAged(t, s+"KEEP.txt", keep, 0)
	}
	putCatalog(t, s, "manual.tsv", reg(c, "qa/r/m1/2020-01-01.tar", 100), reg(c, "qa/r/m1/2020-03-03.tar", 10), reg(c, "qa/r/m1/2020-02-02/", 100),
		reg(c, "archive/m1/w/old/", 200), reg(c, "archive/m1/w/young/", 10), reg(c, "media/clip.mp4", 3000))
	putCatalog(t, s, "nas-move.tsv", tools...)
	return s
}

// sumList: 폴더 묶음의 체크섬목록 본문(sha256sum 꼴, 폴더 기준 상대 경로)
func sumList(rels ...string) string {
	var b strings.Builder
	for _, r := range rels {
		b.WriteString(strings.Repeat("ab", 32) + "  " + r + "\n")
	}
	return b.String()
}

var treeExpired = []string{"archive/m1/w/old.files.sha256", "archive/m1/w/old/f", "qa/r/m1/2020-01-01.files.sha256", "qa/r/m1/2020-01-01.tar",
	"qa/r/m1/2020-01-01.tar.sha256", "qa/r/m1/2020-02-02.files.sha256", "qa/r/m1/2020-02-02/a.log", "qa/r/m1/2020-02-02/sub/b",
	"tools/x/v1/darwin-arm64.files.sha256", "tools/x/v1/darwin-arm64/bin", "tools/x/v2/darwin-arm64.files.sha256", "tools/x/v2/darwin-arm64/bin"}

var treeKept = []string{"qa/r/m1/2020-03-03.tar", "qa/r/m1/2019-01-01.tar", "archive/m1/w/young/f", "archive/m1/w/stray/f", "archive/m1/w/stray.sha256",
	"tools/x/v3/darwin-arm64/bin", "tools/y/v1/bin", "media/clip.mp4", "KEEP.txt", ".catalog/manual.tsv", ".catalog/nas-move.tsv"}

// retainAfterNotice: 예고 하루 뒤(가장 최근 예고에 all이 있음) C 한 실행
func retainAfterNotice(t *testing.T, c *nasCtx, s string, all []string) {
	t.Helper()
	putAged(t, s+".retention/pending-2000-01-01.txt", strings.Join(all, "\n")+"\n", 0)
	if c.retention() {
		t.Fatal("실패로 봄")
	}
}

// 예고 두 단계 — 첫날 안 지움, 다음 날 지움(옮긴날 기준, mtime 무시), 그사이 KEEP에 오르면 안 지움, 지운 묶음은 deleted.tsv에
func TestNasRetentionTwoStep(t *testing.T) {
	c, f, T := newTestNas(t)
	s := nasTree(t, c, T, "# 지킴\n")
	if c.retention() {
		t.Fatal("실패로 봄")
	}
	pend, _ := os.ReadFile(s + ".retention/pending-" + c.today() + ".txt")
	for _, p := range treeExpired {
		if !exists(s+p) || !strings.Contains(string(pend), "\n"+p+"\n") {
			t.Fatalf("첫날: %s 지움=%v 예고에 없음: %s", p, !exists(s+p), pend)
		}
	}
	if len(f.reports) != 1 || !strings.HasPrefix(f.reports[0], fmt.Sprintf("중간|hc-nas-expire|hc-nas-expire:%s|NAS 보관 기한 예고: %d개", c.today(), len(treeExpired))) {
		t.Fatalf("예고 알림: %v", f.reports)
	}
	c.now = c.now.Add(day)
	putAged(t, s+"KEEP.txt", "tools/x/v2\n", 0)
	if c.retention() {
		t.Fatal("실패로 봄")
	}
	for _, p := range treeExpired {
		if gone := !exists(s + p); gone == strings.HasPrefix(p, "tools/x/v2/") {
			t.Errorf("다음 날 %s 지움=%v", p, gone)
		}
	}
	for _, p := range treeKept {
		if !exists(s + p) {
			t.Errorf("지우면 안 되는 것을 지움(등록 안 됨·기한 안·media·등록부): %s", p)
		}
	}
	d, _ := os.ReadFile(s + catalogDeleted)
	for _, want := range []string{deletedHead + "\n", "share/qa/r/m1/2020-01-01.tar\t" + c.today() + "\t기한 qa 60일", "share/qa/r/m1/2020-02-02/\t",
		"share/archive/m1/w/old/\t" + c.today() + "\t기한 archive 180일", "share/tools/x/v1/darwin-arm64/\t" + c.today() + "\ttools 최근 3판 밖"} {
		if !strings.Contains(string(d), want) {
			t.Errorf("deleted.tsv에 %q 없음: %s", want, d)
		}
	}
	if strings.Contains(string(d), "tools/x/v2") {
		t.Errorf("KEEP으로 남긴 묶음을 지운 기록에 적음: %s", d)
	}
	if c.now = c.now.Add(day); c.retention() { // 사흘째: 지운 묶음은 「없음」 — 남은 것도 그대로
		t.Fatal("사흘째 실패로 봄")
	}
	for _, p := range treeKept {
		if !exists(s + p) {
			t.Errorf("사흘째 지움: %s", p)
		}
	}
}

// 등록부에 없는 것은 어떤 모양이든 안 지움 — 감사 재현 둘(atp9pkh: 바깥 X.sha256 + 안쪽 오래된 Y·Y.sha256, atp9s5y: X/ + X.files.sha256 + 안쪽 짝)·.part
func TestNasUnregisteredNeverDeleted(t *testing.T) {
	c, _, T := newTestNas(t)
	s := T + "/nas/share/"
	putAged(t, s+"KEEP.txt", "#\n", 0)
	all := []string{"archive/m1/proj.sha256", "archive/m1/proj/release/app.zip", "archive/m1/proj/release/app.zip.sha256",
		"archive/m1/p2/_workspace.files.sha256", "archive/m1/p2/_workspace/release/app.zip", "archive/m1/p2/_workspace/release/app.zip.sha256",
		"qa/r/m1/2020-01-01.tar.617e23b4.partial", "qa/r/m1/2020-01-01.tar.part"}
	for _, p := range all {
		putAged(t, s+p, "x", 4000*day)
	}
	retainAfterNotice(t, c, s, all)
	for _, p := range all {
		if !exists(s + p) {
			t.Errorf("등록 안 된 것을 지움: %s", p)
		}
	}
}

// 등록부를 못 읽거나 칸이 틀린 줄(·deleted.tsv의 틀린 줄)이 있으면 그 실행은 아무것도 안 지우고 알림
func TestNasCatalogBad(t *testing.T) {
	for _, tc := range []struct{ name, file, body string }{
		{"칸 수", ".catalog/other.tsv", "m1\t-\t/o\tshare/qa/r/m1/2020-05-05.tar\t0\tshare/x.files.sha256\n"},
		{"NAS경로 앞", ".catalog/other.tsv", "m1\t-\t/o\tother/qa/r/m1/2020-05-05.tar\t0\tshare/x.files.sha256\t2020-01-01\n"},
		{"옮긴날", ".catalog/other.tsv", "m1\t-\t/o\tshare/qa/r/m1/2020-05-05.tar\t0\tshare/x.files.sha256\t어제\n"},
		{"지운 기록", catalogDeleted, "share/qa/r/m1/2020-01-01.tar\t2020-01-01\n"},
	} {
		c, f, T := newTestNas(t)
		s := nasTree(t, c, T, "#\n")
		putAged(t, s+tc.file, tc.body, 0)
		retainAfterNotice(t, c, s, treeExpired)
		for _, p := range treeExpired {
			if !exists(s + p) {
				t.Errorf("%s: 등록부가 틀린데 지움 %s", tc.name, p)
			}
		}
		if len(f.reports) != 1 || !strings.HasPrefix(f.reports[0], "막힘|hc-nas-unknown|hc-nas-unknown:catalog:") {
			t.Errorf("%s: 알림 %v", tc.name, f.reports)
		}
	}
	c, f, T := newTestNas(t) // 등록부 하나를 못 읽음(rclone cat 실패) → 실패, 안 지움
	s := nasTree(t, c, T, "#\n")
	putAged(t, s+".retention/pending-2000-01-01.txt", strings.Join(treeExpired, "\n")+"\n", 0)
	c.r = func(d time.Duration, env []string, name string, args ...string) result {
		if len(args) > 1 && args[0] == "cat" && strings.HasSuffix(args[1], "nas-move.tsv") {
			return result{rc: 1, errs: "read error"}
		}
		return f.run(d, env, name, args...)
	}
	if !c.retention() || !exists(s+treeExpired[0]) {
		t.Fatal("등록부를 못 읽으면 실패·안 지움")
	}
}

// deleted.tsv: 옮긴날 이후에 지운 NAS경로는 「없음」(다시 생긴 파일도 안 지움), 옮긴날 전에 지운 기록이면(다시 올려 새로 등록) 그대로 센다
func TestNasDeletedTsv(t *testing.T) {
	c, _, T := newTestNas(t)
	s := T + "/nas/share/"
	putAged(t, s+"KEEP.txt", "#\n", 0)
	all := []string{"qa/r/m1/2020-01-01.tar", "qa/r/m1/2020-01-02.tar"}
	for _, p := range all {
		putAged(t, s+p, "t", 0)
	}
	putCatalog(t, s, "manual.tsv", reg(c, all[0], 100), reg(c, all[1], 100))
	putAged(t, s+catalogDeleted, deletedHead+"\n"+
		"share/"+all[0]+"\t"+c.now.AddDate(0, 0, -5).Format("2006-01-02")+"\t기한 qa 60일\n"+ // 옮긴날 뒤에 지움 → 없음
		"share/"+all[1]+"\t"+c.now.AddDate(0, 0, -300).Format("2006-01-02")+"\t기한 qa 60일\n", 0) // 옮긴날 전 — 다시 올린 것
	retainAfterNotice(t, c, s, all)
	if !exists(s+all[0]) || exists(s+all[1]) {
		t.Fatalf("deleted.tsv 반영: %s 남음=%v(바람 참) %s 남음=%v(바람 거짓)", all[0], exists(s+all[0]), all[1], exists(s+all[1]))
	}
}

// 쓰는 쪽 파일이 나뉜다 — A는 제 파일(hc-sweep-<기계>.tsv)에만 덧붙이고, 다른 등록부는 안 건드린다. NAS가 안 닿으면 안 씀
func TestNasCatalogWriterFiles(t *testing.T) {
	c, f, T := newTestNas(t)
	s := T + "/nas/share/"
	putCatalog(t, s, "nas-move.tsv", reg(c, "qa/r/m1/2020-01-01.tar", 1))
	before, _ := os.ReadFile(s + ".catalog/nas-move.tsv")
	if err := c.appendNAS(c.catalogFile(), catalogHead, "줄1"); err != nil {
		t.Fatal(err)
	}
	if err := c.appendNAS(c.catalogFile(), catalogHead, "줄2"); err != nil {
		t.Fatal(err)
	}
	c.machine = "m2"
	if err := c.appendNAS(c.catalogFile(), catalogHead, "줄3"); err != nil {
		t.Fatal(err)
	}
	m1, _ := os.ReadFile(s + ".catalog/hc-sweep-m1.tsv")
	m2, _ := os.ReadFile(s + ".catalog/hc-sweep-m2.tsv")
	after, _ := os.ReadFile(s + ".catalog/nas-move.tsv")
	if string(m1) != catalogHead+"\n줄1\n줄2\n" || string(m2) != catalogHead+"\n줄3\n" || string(after) != string(before) {
		t.Fatalf("쓰는 쪽 파일: m1 %q m2 %q 다른 등록부 바뀜=%v", m1, m2, string(after) != string(before))
	}
	f.down = true
	if err := c.appendNAS(c.catalogFile(), catalogHead, "줄4"); err == nil {
		t.Fatal("NAS가 안 닿는데 씀")
	}
	if m2b, _ := os.ReadFile(s + ".catalog/hc-sweep-m2.tsv"); string(m2b) != string(m2) {
		t.Fatal("NAS가 안 닿을 때 등록부가 바뀜")
	}
}

// KEEP은 묶음 경로나 그 파일 하나라도 걸리면 묶음째 — tar 셋·폴더·체크섬목록
func TestNasRetentionKeepUnits(t *testing.T) {
	for keep, held := range map[string][]string{
		"qa/r/*/2020-01-01*\nqa/r/*/2020-02-02*\n": {"qa/r/m1/2020-01-01.tar", "qa/r/m1/2020-01-01.tar.sha256", "qa/r/m1/2020-01-01.files.sha256", "qa/r/m1/2020-02-02/a.log", "qa/r/m1/2020-02-02.files.sha256"},
		"qa/r/m1/2020-01-01.files.sha256\n":        {"qa/r/m1/2020-01-01.tar", "qa/r/m1/2020-01-01.tar.sha256"},
		"archive/m1/w/old\n":                       {"archive/m1/w/old/f", "archive/m1/w/old.files.sha256"},
		"archive/m1/w/old.files.sha256\n":          {"archive/m1/w/old/f"},
	} {
		c, _, T := newTestNas(t)
		s := nasTree(t, c, T, keep)
		retainAfterNotice(t, c, s, treeExpired)
		for _, p := range held {
			if !exists(s + p) {
				t.Errorf("KEEP %q — 묶음째 지켜야: %s", keep, p)
			}
		}
		if exists(s + "tools/x/v1/darwin-arm64/bin") {
			t.Errorf("KEEP %q — 다른 묶음은 지워야", keep)
		}
	}
}

func TestNasRetentionKeepMissing(t *testing.T) {
	c, f, T := newTestNas(t)
	s := nasTree(t, c, T, "")
	putAged(t, s+".retention/pending-2000-01-01.txt", "qa/r/m1/2020-01-01.tar\n", 0)
	c.retention()
	if !exists(s+"qa/r/m1/2020-01-01.tar") || len(f.reports) != 1 || !strings.HasPrefix(f.reports[0], "막힘|hc-nas-unknown|hc-nas-unknown:keep:") {
		t.Fatalf("KEEP.txt가 없는데 지우거나 알림 없음: %v", f.reports)
	}
	putAged(t, s+"KEEP.txt", "[bad\n", 0) // 틀린 무늬도 모름
	c.retention()
	if !exists(s + "qa/r/m1/2020-01-01.tar") {
		t.Fatal("틀린 KEEP인데 지움")
	}
	f.down = true
	putAged(t, s+"KEEP.txt", "#\n", 0)
	if !c.retention() || !exists(s+"qa/r/m1/2020-01-01.tar") {
		t.Fatal("NAS가 안 닿는데 실패로 안 보거나 지움")
	}
}

// 할당량 지킴: 등록된 qa/ 묶음만 옮긴날 오래된 것부터 80% 아래까지 — KEEP·문서 참조·등록 안 된 것·media·archive는 안 지움
func TestNasQuota(t *testing.T) {
	c, f, T := newTestNas(t)
	s := T + "/nas/share/"
	putAged(t, s+"KEEP.txt", "qa/r/*/2099-01-01*\n", 0)
	var lines []string
	for i, d := range []string{"2099-01-01", "2099-02-01", "2099-03-01", "2099-04-01"} {
		putAged(t, s+"qa/r/m1/"+d+".tar", strings.Repeat("q", 200), 0)
		putAged(t, s+"qa/r/m1/"+d+".tar.sha256", "h", 0)
		lines = append(lines, reg(c, "qa/r/m1/"+d+".tar", 40-i)) // 옮긴날 순 = 이름 순
	}
	putAged(t, s+"qa/r/m1/1999-01-01.tar", strings.Repeat("u", 200), 4000*day) // 등록 안 됨 — 가장 오래돼 보여도 안 지움
	putCatalog(t, s, "manual.tsv", lines...)
	putAged(t, s+"media/big", strings.Repeat("m", 400), 3000*day)
	f.grep["/clone/r"] = []string{"2099-02-01"} // 문서가 가리킴
	defer func(q func(int) int64) { quotaFull = q }(quotaFull)
	quotaFull = func(int) int64 { return 1000 }
	c.retention()
	for p, keep := range map[string]bool{"qa/r/m1/2099-01-01.tar": true, "qa/r/m1/2099-02-01.tar": true, "qa/r/m1/2099-03-01.tar": false,
		"qa/r/m1/2099-03-01.tar.sha256": false, "qa/r/m1/2099-04-01.tar": false, "qa/r/m1/1999-01-01.tar": true, "media/big": true} {
		if exists(s+p) != keep {
			t.Errorf("할당량: %s 남음=%v, 바람 %v", p, exists(s+p), keep)
		}
	}
	all := strings.Join(f.reports, "\n")
	if !strings.Contains(all, "중간|hc-nas-quota|") || !strings.Contains(all, "qa/r/m1/2099-03-01") || !strings.Contains(all, "막힘|hc-nas-quota|hc-nas-quota:over:") {
		t.Fatalf("할당량 알림(지움 + 그래도 넘음): %v", f.reports)
	}
	if d, _ := os.ReadFile(s + catalogDeleted); !strings.Contains(string(d), "share/qa/r/m1/2099-03-01.tar\t"+c.today()+"\t할당량") {
		t.Fatalf("할당량으로 지운 묶음 기록: %s", d)
	}
}

// --nas는 NAS 잠금을 남이 쥐면 75(쓸기 잠금과는 따로)
func TestNasMainLockBusy(t *testing.T) {
	d := filepath.Join(stateHome(), "hc-sweep")
	os.MkdirAll(d, 0o755)
	lk, busy, err := lockx.TryLock(filepath.Join(d, "nas.lock"))
	if busy || err != nil {
		t.Fatal(busy, err)
	}
	defer lk.Close()
	if rc := nasMain(func(_ time.Duration, _ []string, _ string, _ ...string) result { return result{rc: 1} }); rc != 75 {
		t.Fatalf("잠금을 남이 쥐면 75: %d", rc)
	}
}
