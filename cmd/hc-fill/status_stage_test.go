package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// ht-status-one-stage(11-30 다른 프로젝트 지휘가 넘긴 사례 셋): status와 ls가 같은 순간 같은 단계를 말한다(stViews 한 곳).
//   - 반송 뒤 같은 이름으로 다시 띄운 새 실행이 고치는 동안 옛 실행의 「감사 통과 — 대기열이 제출함」이 단계로 남았다 → 「작업 중 · 반송 고치는 중」
//   - 반송됨 대기 줄·반송 직후(바퀴가 처리 전) 줄은 「반송됨 — 곧 다시 띄움(<까닭>)」(「이어 받은 줄 기록 없음」·「끝남」으로 읽혀 지휘가 이어받기
//     레인을 넣어 같은 일이 둘 떴다), 횟수 상한은 그 까닭
//   - ls 상태 칸이 status 단계와 따로 정해져 「대기 … 선행」·「작업 중」으로 갈렸다
func stageFixture(t *testing.T) (status, ls func() string) {
	t.Helper()
	setData(t)
	HOME, LOCAL = t.TempDir(), "here"
	bin := t.TempDir()
	lsr := filepath.Join(bin, "ls-remote.txt")
	for n, body := range map[string]string{
		"git": "#!/bin/sh\nfor a; do [ \"$a\" = ls-remote ] && exec cat '" + lsr + "'; done\nexit 1\n",
		"hc": "#!/bin/sh\n[ \"$1\" = ls ] && echo '{\"terminals\":[" +
			"{\"address\":\"t-fx2\",\"name\":\"fx\",\"status\":\"working\"},{\"address\":\"t-wk\",\"name\":\"wk\",\"status\":\"working\"}]}' && exit 0\nexit 1\n",
	} {
		if err := os.WriteFile(filepath.Join(bin, n), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	confLines = []string{"repo app here " + bin, "merger app here"} // 자동 다시 맞춤 켬(relandOn)
	t.Cleanup(func() { confLines = nil })

	now := time.Now().Truncate(time.Minute)
	at := func(m int) time.Time { return now.Add(time.Duration(-m) * time.Minute) }
	fs := func(m int, lane string) string { return fmt.Sprintf("%d-%s", at(m).Unix(), lane) }
	utc := func(m int) string { return at(m).UTC().Format("2006-01-02T15:04:05Z") }
	row := func(name, state, addr string) Row {
		r := make(Row, qNF)
		for i := range r {
			r[i] = "-"
		}
		return r.Set(qName, name).Set(qProj, "app").Set(qMach, "here").Set(qAddr, addr).Set(qState, state).Set(qOwner, "t9").
			Set(qAdded, at(300).Format("2006-01-02T15:04")).Set(qRID, fmt.Sprintf("r%d-1-1", at(300).Unix())).Set(qAudit, "auto")
	}
	rows := []Row{
		row("fx", "up", "t-fx2"),                                       // 반송 → 같은 이름 다시 띄움 → 새 실행이 고치는 중
		row("soon", "wait", "-").Set(qEarly, "bounced"),                // 반송됨 대기(바퀴가 다시 띄움으로 돌림, 아직 안 뜸)
		row("pre", "up", "t-pre"),                                      // 반송 직후 — 장부 처리 전, 실행 없음
		row("cap", "up", "t-cap"),                                      // 반송 직후 — 그 바탕이 이미 상한만큼 다시 띄움
		row("wk", "up", "t-wk").Set(qEarly, "early").Set(qAfter, "pa"), // 먼저 띄운 레인 — 일하는 중
	}
	var q, au strings.Builder
	for _, r := range rows {
		q.WriteString(r.Line() + "\n")
	}
	// 옛 실행(t-fx@100·t-soon@100)의 감사 통과·대기열이 제출함 차수
	for _, n := range []string{"fx", "soon"} {
		au.WriteString(strings.Join([]string{"a-" + n, n, "1", "t-" + n + "@100", "s", "here", "t-" + n, "taken", "0", "pass", "0", "0", "-", "-", "0", "asub,asubok", "-"}, "\t") + "\n")
	}
	last := strings.Join([]string{"pre", "정리됨", "-", "10:00", "-", "-", "fresh", "-"}, "\t") + "\n" +
		strings.Join([]string{"cap", "정리됨", "-", "10:00", "-", "-", "fresh", "-"}, "\t") + "\n"
	try := strings.Join([]string{"fx", rows[0].F(qRID), "here", "-", "auto", "t-fx2", "t-fx2@200"}, "\t") + "\n" // 다시 띄운 새 실행
	ledger := "#since\t" + utc(10000) + "\n" +
		strings.Join([]string{fs(50, "fx"), "fx", "fx", "다시 띄움", "fx", utc(45), "t9", "반송 다시 띄움 fx"}, "\t") + "\n" +
		strings.Join([]string{fs(400, "cap"), "cap", "cap", "다시 띄움", "cap", utc(390)}, "\t") + "\n" +
		strings.Join([]string{fs(350, "cap"), "cap", "cap", "다시 띄움", "cap", utc(340)}, "\t") + "\n"
	remote := fmt.Sprintf("aaaaaaaaaa11\trefs/merge-failed/%s\nbbbbbbbbbb22\trefs/merge-failed/%s\ncccccccccc33\trefs/merge-failed/%s\n",
		fs(50, "fx"), fs(5, "pre"), fs(5, "cap"))
	sec := "## 반송 — 병합기가 이 레인의 제출을 돌려보냈다 (hc-fill, x)\n- 병합기 사건: 병합기: 착지 실패(종료 1, 검증 실패) — 원본 abc\n"
	if err := os.MkdirAll(DATA+"/bounce", 0o755); err != nil {
		t.Fatal(err)
	}
	for p, s := range map[string]string{Q: q.String(), AT: au.String(), DATA + "/last.tsv": last, DATA + "/try.tsv": try,
		DATA + "/reland.tsv": ledger, DATA + "/bounce/soon.md": sec, lsr: remote} {
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run := func(f func()) string {
		return captured(t, func() {
			qHeld = true
			defer func() {
				qHeld = false
				if e, ok := recover().(lockExit); !ok || e.code != 0 {
					t.Fatalf("종료 0이어야: %v", e)
				}
			}()
			f()
		})
	}
	return func() string { return run(func() { statusCmd(nil) }) }, func() string { return run(func() { lsCmd(nil) }) }
}

func stageLine(out, name string) string {
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, name+" ") {
			return l
		}
	}
	return ""
}

func TestStatusLsOneStage(t *testing.T) {
	status, ls := stageFixture(t)
	st, lo := status(), ls()
	t.Logf("status:\n%s\nls:\n%s", st, lo)
	for name, want := range map[string]string{
		"fx":   "작업 중(working) · 반송 고치는 중(refs/merge-failed/", // 반송 이름의 초는 자료를 만든 분에서 — 다시 재면 분이 바뀌는 순간 어긋난다
		"fx ":  "-fx)",
		"soon": "반송됨 — 곧 다시 띄움(착지 실패(종료 1, 검증 실패))",
		"pre":  "반송됨 — 곧 다시 띄움(병합기가 돌려보냄 — 다음 바퀴가 같은 이름으로)",
		"cap":  "반송됨 — 자동 다시 맞춤 상한 넘음(지휘 판단 기다림)",
		"wk":   "작업 중(working)",
	} {
		for cmd, out := range map[string]string{"status": st, "ls": lo} {
			if l := stageLine(out, name); !strings.Contains(l, want) || strings.Contains(l, "제출함") || strings.Contains(l, "이어 받은 줄 기록 없음") {
				t.Errorf("%s %s: %q, 바람 %q", cmd, name, l, want)
			}
		}
	}
	if again := status(); again != st { // 두 번째 — 같은 답(읽기만)
		t.Errorf("두 번째 status가 다르다:\n%s", again)
	}
}

// 감사 atpc6jh 중간 1: 장부 #since 앞의 반송은 relandTick이 보지 않는다(다시 안 뜬다) — status·ls·--pr-of도 「곧 다시 띄움」이라 하지 않는다
// (판정은 relandTick과 같은 장부 읽기 rlRead). 낮음 1: 다시 띄운 새 실행의 실행 키가 확정 전이어도 옛 실행의 감사 통과는 안 보인다
func TestStatusSoonSinceAndUnsure(t *testing.T) {
	status, ls := stageFixture(t)
	led, _ := readFile(DATA + "/reland.tsv")
	since := time.Now().Add(-time.Minute).UTC().Format("2006-01-02T15:04:05Z") // pre·cap 반송(5분 전 제출)보다 뒤
	for p, s := range map[string]string{DATA + "/reland.tsv": "#since\t" + since + "\n" + led[strings.Index(led, "\n")+1:], DATA + "/try.tsv": ""} {
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	st, lo := status(), ls()
	t.Logf("status:\n%s\nls:\n%s", st, lo)
	for cmd, out := range map[string]string{"status": st, "ls": lo} {
		for _, n := range []string{"pre", "cap"} {
			if l := stageLine(out, n); !strings.Contains(l, "반송됨(이어 받은 줄 기록 없음)") {
				t.Errorf("%s %s: #since 앞 반송 — %q", cmd, n, l)
			}
		}
		if l := stageLine(out, "fx"); !strings.Contains(l, "작업 중(working) · 반송 고치는 중") || strings.Contains(l, "제출함") {
			t.Errorf("%s fx: 실행 키 확정 전 — %q", cmd, l)
		}
	}
	if got := ctlStderr(t, func() { prOfSoon("pre") }); got != "" {
		t.Errorf("#since 앞 반송에 --pr-of 알림: %q", got)
	}
}

func TestPrOfSoon(t *testing.T) {
	stageFixture(t)
	for name, want := range map[string]bool{"soon": true, "pre": true, "cap": false, "fx": false, "wk": false, "없는줄": false} {
		got := ctlStderr(t, func() { prOfSoon(name) })
		if strings.Contains(got, "같은 일이 둘 뜬다") != want {
			t.Errorf("--pr-of %s 알림 %v 바람 %v: %q", name, got != "", want, got)
		}
	}
}
