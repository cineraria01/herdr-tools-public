package main

// 운영 에이전트 「끝」 사건의 받는 쪽(ht-age-alert-route 지휘 범위 추가 — 재감사 실물 M-2): 맡은 항목의 주인마다 한 건, 요약 글 무관

import (
	"os"
	"strings"
	"testing"
	"time"
)

// 주인이 다른 레인 둘(lane-c m/t1 · lane-d m/t2)을 맡은 실행의 끝 → 두 주인에게 한 건씩(서로 다른 키). 요약 글에 남의 레인 이름(lane-b)이
// 있어도 받는 쪽이 안 바뀐다 — 전에는 글에서 이름을 찾아 주인이 둘이면 빈 값(대표 한 명에게만)이었다
func TestOpsAgentEndPerOwner(t *testing.T) {
	oaFx(t, "ops_agent 조치")
	alertKnob(t, "one")
	add := time.Now().Add(-3 * time.Hour).Format("2006-01-02T15:04")
	q, _ := os.ReadFile(DATA + "/queue.tsv")
	akWrite(t, "queue.tsv", string(q)+strings.Join([]string{"lane-d", "app", DATA + "/briefs/added/lane-d.md", "-", "-", "wait", "-", "-", "-", add, "-", "m/t2", "normal", "-", "-", "-", "r4"}, "\t")+"\n")
	akWrite(t, "overlap.tsv", "lane-c\tlane-a\tdocs/x.md\t-\tapp\nlane-d\tlane-a\tdocs/x.md\t-\tapp\n")
	now := time.Now()
	opsAgentTick(now)
	r := oaRunNow(t)
	t.Logf("실행이 맡은 항목: %q", r.Keys)
	if !has(r.Keys, "free-wait:lane-c") || !has(r.Keys, "free-wait:lane-d") {
		t.Fatalf("맡은 항목: %q", r.Keys)
	}
	if err := os.WriteFile(r.Dir+"/result", []byte("lane-c·lane-d 겹침을 풀었다 — lane-b 선행은 그대로\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	opsAgentTick(now.Add(time.Minute))
	var end []string
	for _, l := range reports(t) {
		if strings.Contains(l, "운영 에이전트 끝:") {
			end = append(end, l)
			t.Logf("끝 사건: %s", l)
		}
	}
	if len(end) != 2 || grepN(end, "--to m/t1 --key "+oaEndKeyPre+r.ID+":m/t1") != 1 || grepN(end, "--to m/t2 --key "+oaEndKeyPre+r.ID+":m/t2") != 1 {
		t.Fatalf("주인 둘에게 한 건씩(서로 다른 키): %q", end)
	}
}

// 맡은 항목에 주인이 없으면(레인 아닌 항목만) --to 없이 한 건 — watch가 대표를 고른다
func TestOpsAgentEndNoOwner(t *testing.T) {
	oaFx(t)
	r := &oaRun{ID: "x1", Keys: []string{"deploy:w", "skew"}}
	if !oaEndReport(r, "운영 에이전트 끝: 시험") {
		t.Fatal("보내기 실패")
	}
	rep := reports(t)
	if len(rep) != 1 || strings.Contains(rep[0], "--to") || !strings.Contains(rep[0], "--key "+oaEndKeyPre+"x1:-") {
		t.Fatalf("주인 없는 끝: %q", rep)
	}
}
