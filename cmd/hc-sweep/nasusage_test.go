package main

// noteUsage(웹 상황판 NAS 사용량 한 장 — docs/ops/web.md): 크기는 이번에 지운 것(할당량 지킴 포함)을 뺀 남은 것, 맨 위 폴더별, 묶음 수·그날 올림은 등록부로.
// 대역은 nas_test.go(newTestNas·putAged)·nasretention_test.go(reg·putCatalog)

import (
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func readUsage(t *testing.T, c *nasCtx) map[string]string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(c.state, "nas-usage"))
	if err != nil {
		t.Fatalf("사용량 한 장이 없다: %v", err)
	}
	m := map[string]string{}
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		k, v, _ := strings.Cut(l, "\t")
		m[k] = v
	}
	return m
}

// 남은 파일 크기를 실제 폴더에서 다시 세어 견준다(맨 위 폴더별) — 할당량 지킴이 지운 것도 빠지고 지움 칸에 든다
func TestNasUsageAfterQuota(t *testing.T) {
	c, _, T := newTestNas(t)
	s := T + "/nas/share/"
	putAged(t, s+"KEEP.txt", "# 없음\n", 0)
	var lines []string
	for i, d := range []string{"2099-01-01", "2099-02-01", "2099-03-01"} {
		putAged(t, s+"qa/r/m1/"+d+".tar", strings.Repeat("q", 300), 0)
		putAged(t, s+"qa/r/m1/"+d+".tar.sha256", "h", 0)
		lines = append(lines, reg(c, "qa/r/m1/"+d+".tar", 40-i))
	}
	putAged(t, s+"qa/r/m1/2099-09-09.tar", strings.Repeat("n", 50), 0) // 오늘 올림
	lines = append(lines, reg(c, "qa/r/m1/2099-09-09.tar", 0))
	putCatalog(t, s, "manual.tsv", lines...)
	putAged(t, s+"media/big", strings.Repeat("m", 100), 0)
	defer func(q func(int) int64) { quotaFull = q }(quotaFull)
	quotaFull = func(int) int64 { return 1000 }
	before := time.Now().Unix()
	if c.retention() {
		t.Fatal("실패로 봄")
	}
	u := readUsage(t, c)
	left := map[string]int64{}
	var total int64
	filepath.WalkDir(s, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		st, _ := d.Info()
		rel, _ := filepath.Rel(s, p)
		if rel == catalogDeleted { // 목록을 읽은 뒤 이번 실행이 처음 쓴 것 — 한 장은 그 목록 기준
			return nil
		}
		k, _, _ := strings.Cut(rel, "/")
		if k != "qa" && k != "media" || !strings.Contains(rel, "/") {
			k = "other"
		}
		left[k] += st.Size()
		total += st.Size()
		return nil
	})
	num := func(k string) int64 {
		v, err := strconv.ParseInt(u[k], 10, 64)
		if err != nil {
			t.Fatalf("%s 칸이 숫자가 아님: %q (%v)", k, u[k], u)
		}
		return v
	}
	if num("total") != total || num("qa") != left["qa"] || num("media") != 100 || num("other") != left["other"] || num("archive") != 0 {
		t.Fatalf("크기: 한 장 %v, 실제 남음 %v 합 %d", u, left, total)
	}
	if num("deleted") == 0 || num("deleted_bytes") < 300 {
		t.Fatalf("할당량 지킴이 지운 것이 지움 칸에 없다: %v", u)
	}
	if num("units") != 4 || num("up") != 1 || num("up_bytes") != 50 || num("quota") != 1000 || num("at") < before {
		t.Fatalf("묶음·올림·할당량·시각: %v", u)
	}
}

// 목록을 못 읽으면(실행 실패) 한 장을 안 쓴다 — 지난 한 장이 그대로 남아 화면은 그 시각을 보인다. 미리 보기도 안 쓴다
func TestNasUsageNotOnFailOrDry(t *testing.T) {
	c, f, _ := newTestNas(t)
	f.down = true
	if !c.retention() {
		t.Fatal("NAS 안 닿음을 실패로 안 봄")
	}
	if _, err := os.Stat(filepath.Join(c.state, "nas-usage")); err == nil {
		t.Fatal("목록 실패인데 한 장을 씀")
	}
	f.down, c.dry = false, true
	c.retention()
	if _, err := os.Stat(filepath.Join(c.state, "nas-usage")); err == nil {
		t.Fatal("미리 보기인데 한 장을 씀")
	}
}

// deleteAll이 실패하면 지우려던 파일을 사용량 한 장에서 빼지 않는다(지움 0)
func TestNasUsageKeepsFilesOnDeleteFail(t *testing.T) {
	c, _, T := newTestNas(t)
	s := nasTree(t, c, T, "# 지킴\n")
	putAged(t, s+".retention/pending-2000-01-01.txt", strings.Join(treeExpired, "\n")+"\n", 0)
	orig := c.r
	c.r = func(d time.Duration, env []string, name string, args ...string) result {
		if filepath.Base(name) == "rclone" && len(args) > 0 && args[0] == "delete" {
			return result{rc: 1}
		}
		return orig(d, env, name, args...)
	}
	if !c.retention() {
		t.Fatal("delete 실패를 실패로 봐야")
	}
	u := readUsage(t, c)
	if u["deleted"] != "0" || u["deleted_bytes"] != "0" {
		t.Fatalf("지우기 실패인데 사용량에서 뺐다: %v", u)
	}
}
