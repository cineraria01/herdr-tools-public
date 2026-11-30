package main

// ops-advise(2026-11-24): 모으기(대기 줄 까닭·주소)·사건(새 항목에 한 번, 되풀이 없음)·state의 눈에 띄는 것이 같은 목록.
// 가짜 hc·hc-lane과 가짜 대기열(stFx). 고치기 전 코드로는 adviseNow·adviseTick·stateCollectF가 없어 컴파일부터 실패한다

import (
	"os"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/events"
	"herdr-tools/internal/opsstate"
)

// advFx: stFx + 저장소 줄(app이 m·w에 있음) + 사건을 적는 가짜 hc-lane. lane-b는 lane-a 뒤 선행 대기, lane-c는 lane-a와 문서 한 파일 겹침 대기
func advFx(t *testing.T) {
	t.Helper()
	stFx(t, `{"machines":[{"name":"w","state":"connected"},{"name":"x","state":"connected"}]}`)
	confLines = append(confLines, "repo app m /r", "repo app w /r")
	wr := func(f, s string) {
		if err := os.WriteFile(DATA+"/"+f, []byte(s), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	wr("hc-lane", "#!/bin/sh\nprintf '%s\\n' \"$*\" >>'"+DATA+"/report.log'\n")
	add := time.Now().Add(-3 * time.Hour).Format("2006-01-02T15:04")
	q, _ := os.ReadFile(DATA + "/queue.tsv")
	wr("queue.tsv", string(q)+strings.Join([]string{"lane-c", "app", DATA + "/briefs/added/lane-c.md", "-", "-", "wait", "-", "-", "-", add, "-", "m/t1", "normal", "-", "-", "-", "r3"}, "\t")+"\n")
	wr("overlap.tsv", "lane-c\tlane-a\tdocs/x.md\t-\tapp\n")
	// 마지막 칸: 그 바퀴 띄우기가 판정한 빈 자리(machRoom — m 자리 3·에이전트 1·레인상한 2·레인 0 → 2). advise는 이것만 읽는다
	wr("load.tsv", "m\t1.20\t12\t"+itoa(time.Now().Unix()-30)+"\t1\t3\t-\t0\t0\t-\t2\n")
}

// reports: 가짜 hc-lane이 받은 사건 — 레인 주인에게 보낸 손댈 것의 참고(키 hf:advise:ref:, ht-advise-claim)는 뺀다(refReports)
func reports(t *testing.T) []string { return reportsRef(t, false) }

func refReports(t *testing.T) []string { return reportsRef(t, true) }

func reportsRef(t *testing.T, ref bool) []string {
	b, _ := os.ReadFile(DATA + "/report.log")
	var o []string
	for _, l := range strings.Split(string(b), "\n") {
		if l != "" && strings.Contains(l, "--key "+events.AdviseRefKey) == ref {
			o = append(o, l)
		}
	}
	return o
}

// 모으기: 대기 줄의 겹침·선행·띄울 수 있는 기계·다시 넣는 줄, 떠 있는 레인 주소 → 풀 수 있는 대기 둘(겹침은 확실·선행은 판단 필요)
func TestAdviseCollect(t *testing.T) {
	advFx(t)
	a := adviseNow(time.Now())
	by := map[string]opsstate.Item{}
	for _, it := range a.Items {
		by[it.Key] = it
	}
	c, ok := by["free-wait:lane-c"]
	if !ok || c.Sure != opsstate.SureYes || len(c.Next) != 1 ||
		c.Next[0] != "hc-fill edit lane-c --overlap-ok --why '겹침 풀기(hc-fill advise)'" {
		t.Errorf("겹침 대기: %+v\n전체 %+v", c, a.Items)
	}
	if !strings.Contains(c.Evidence, "빈 자리 2(m 2)") || !strings.Contains(c.Evidence, "lane-a 작업 중(working)") {
		t.Errorf("근거(m 자리 3·에이전트 1·레인 상한 2 → 2, w는 에이전트 기록 없음): %s", c.Evidence)
	}
	// 선행(lane-a)만으로 기다리는 lane-b는 빈 자리가 있어도 항목이 아니다(ht-advise-drop-after — 선행은 지휘가 일부러 건다)
	for k, it := range by {
		if strings.HasSuffix(k, ":lane-b") {
			t.Errorf("선행 대기에 항목: %+v", it)
		}
	}
	if a.Fingerprint == "" {
		t.Error("지문 없음")
	}
}

// advPredFx: advFx의 대기열을 갈아 끼운다 — 줄마다 {이름, 선행(-면 w에 떠 있는 lane-a 자리), 지시문 본문, 먼저 띄움 칸}
func advPredFx(t *testing.T, rows ...[4]string) map[string]opsstate.Item {
	t.Helper()
	advFx(t)
	add := time.Now().Add(-3 * time.Hour).Format("2006-01-02T15:04")
	var q []string
	for i, r := range rows {
		b := DATA + "/" + r[0] + ".md"
		if err := os.WriteFile(b, []byte(r[2]), 0o644); err != nil {
			t.Fatal(err)
		}
		st, m, addr := "wait", "-", "-"
		if r[1] == "-" {
			st, m, addr = "up", "w", "w/t5"
		}
		q = append(q, strings.Join([]string{r[0], "app", b, r[1], "-", st, m, addr, "-", add, "-", "m/t1", "normal", r[3], "-", "-", "r" + itoa(int64(i+1))}, "\t"))
	}
	if err := os.WriteFile(Q, []byte(strings.Join(q, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	by := map[string]opsstate.Item{}
	for _, it := range adviseNow(time.Now()).Items {
		by[it.Key] = it
	}
	return by
}

// ht-advise-drop-after(2026-11-30 사용자 결정 「선행·사슬 권고를 없애기」): 11-30 ht-advise-chain-overlap이 예약 겹침·--no-early만
// 걸렀는데 미리 준비하고 주차한 실측 레인 lf-e2e5(다른 파일)에 또 「풀 수 있는 대기(선행)」가 나왔다 — 선행·사슬은 파일·옵션과
// 상관없이 항목이 아니다. 빈 자리는 있다(advFx m 2)
func TestAdviseNoPredOrChain(t *testing.T) {
	head := [4]string{"lane-a", "-", "파일: cmd/x.go\n", "-"}
	for name, rows := range map[string][][4]string{
		"선행 다른 파일":    {head, {"lane-b", "lane-a", "파일: cmd/y.go\n", "-"}},
		"선행 예약 모름":    {head, {"lane-b", "lane-a", "그냥 일\n", "-"}},
		"사슬 서로 다른 파일": {head, {"lane-h", "lane-a", "파일: cmd/h.go\n", "-"}, {"lane-i", "lane-h", "파일: cmd/i.go\n", "-"}, {"lane-j", "lane-i", "파일: cmd/j.go\n", "-"}},
	} {
		for k, it := range advPredFx(t, rows...) {
			if it.Kind == "chain" || strings.HasPrefix(k, "free-wait:") {
				t.Errorf("%s: 선행·사슬에 항목 %s %+v", name, k, it)
			}
		}
	}
	// 파일 겹침만으로 기다리는 줄(lane-c, advFx)은 그대로 free-wait(겹침)
	advFx(t)
	var got []string
	for _, it := range adviseNow(time.Now()).Items {
		if it.Kind == "free-wait" {
			got = append(got, it.Key+" "+it.What)
		}
	}
	if len(got) != 1 || got[0] != "free-wait:lane-c 풀 수 있는 대기: lane-c(겹침 lane-a)" {
		t.Errorf("겹침 대기: %q", got)
	}
}

// ht-advise-one-why(2026-11-30 — 선행이 아직 작업 중인 줄에 「겹침 풀기」가 나가 운영 에이전트가 「조치 없음」으로 끝났다): 대기 줄 lane-d는
// 선행 lane-a(w에서 작업 중)가 아직이고, 바퀴가 먼저 띄우려다(turn.tsv 「먼저」) 다른 레인 lane-x와 파일 겹침에 걸렸다(overlap.tsv). 빈 자리 2 →
// 그 줄 항목 없음. 같은 줄이 선행이 다 들어간 보통 차례(turn.tsv 2칸)거나 선행 판정이 세운 줄(turn.tsv에 없음)이면 각각 항목 있음·없음
func TestAdviseEarlyOverlapNoItem(t *testing.T) {
	advFx(t)
	add := time.Now().Add(-3 * time.Hour).Format("2006-01-02T15:04")
	q, _ := os.ReadFile(Q)
	os.WriteFile(Q, append(q, strings.Join([]string{"lane-d", "app", DATA + "/briefs/added/lane-d.md", "lane-a", "-", "wait", "-", "-", "-", add, "-", "m/t1", "normal", "-", "-", "-", "r4"}, "\t")+"\n"...), 0o644)
	os.WriteFile(DATA+"/overlap.tsv", []byte("lane-d\tlane-x\tcmd/x.go\t-\tapp\n"), 0o644)
	for _, c := range []struct{ turn, want string }{
		{"lane-d\tr4\t먼저\n", ""},   // 먼저 띄울 차례 — 선행이 아직
		{"", ""},                   // 선행 판정이 세움
		{"lane-d\tr4\n", "lane-d"}, // 선행 다 들어감 — 겹침만 남음
	} {
		os.WriteFile(DATA+"/turn.tsv", []byte(c.turn), 0o644)
		a := adviseNow(time.Now())
		got := ""
		for _, it := range a.Items {
			if it.Key == "free-wait:lane-d" {
				got = "lane-d"
			}
		}
		var b strings.Builder
		opsstate.AdviseHuman(&b, a)
		t.Logf("turn.tsv %q → hc-fill advise:\n%s", c.turn, b.String())
		if got != c.want {
			t.Errorf("turn.tsv %q: free-wait:lane-d %q, 바람 %q", c.turn, got, c.want)
		}
	}
}

// ⑧ 새 항목에 사건 한 번, 간격 안·같은 항목이면 되풀이 없음, 새 항목이 또 생기면 그것만 한 번. 판정 못 함은 사건이 아니다
func TestAdviseTickEvents(t *testing.T) {
	advFx(t)
	now := time.Now()
	adviseTick(now)
	r := reports(t)
	if len(r) != 1 || !strings.Contains(r[0], "--name hc-fill-advise") || !strings.Contains(r[0], "중간 - 손댈 것: ") || !strings.Contains(r[0], " 외 ") {
		t.Fatalf("첫 사건: %q", r)
	}
	if strings.Contains(r[0], "판정 못 함") {
		t.Errorf("판정 못 함이 사건에: %s", r[0])
	}
	adviseTick(now.Add(time.Minute)) // 간격(advise_every 5분) 안
	adviseTick(now.Add(10 * time.Minute))
	if r := reports(t); len(r) != 1 {
		t.Fatalf("같은 항목에 되풀이: %q", r)
	}
	// 새 항목: lane-a 터미널이 error가 됨
	os.WriteFile(DATA+"/lsjson", []byte(`{"terminals":[{"address":"w/t5","name":"lane-a","status":"error"},{"address":"t2","name":"`+watchName("m/t1")+`","status":"idle"}]}`), 0o644)
	adviseTick(now.Add(20 * time.Minute))
	r = reports(t)
	if len(r) != 2 || !strings.Contains(r[1], "손댈 것: 멈춘 레인(터미널 error): lane-a") || strings.Contains(r[1], " 외 ") {
		t.Fatalf("새 항목 사건: %q", r)
	}
	// 끔(advise_every 0)이면 사건 없음
	confLines = append(confLines, "advise_every 0")
	os.WriteFile(DATA+"/lsjson", []byte(`{"terminals":[{"address":"w/t5","name":"lane-a","status":"blocked"}]}`), 0o644)
	adviseTick(now.Add(40 * time.Minute))
	if r := reports(t); len(r) != 2 {
		t.Fatalf("끈 뒤 사건: %q", r)
	}
}

// 보내기를 실패하면 열쇠를 적지 않아 다음에 다시
func TestAdviseTickRetry(t *testing.T) {
	advFx(t)
	os.WriteFile(DATA+"/hc-lane", []byte("#!/bin/sh\nexit 1\n"), 0o755)
	now := time.Now()
	adviseTick(now)
	os.WriteFile(DATA+"/hc-lane", []byte("#!/bin/sh\nprintf '%s\\n' \"$*\" >>'"+DATA+"/report.log'\n"), 0o755)
	adviseTick(now.Add(6 * time.Minute))
	if r := reports(t); len(r) != 1 {
		t.Fatalf("실패 뒤 다시 보냄: %q", r)
	}
}

// ⑨ state의 눈에 띄는 것 = 손댈 것의 요약(같은 모으기, 같은 지문)
func TestStateNotableIsAdvise(t *testing.T) {
	advFx(t)
	now := time.Now()
	a := adviseNow(now)
	s, f := stateCollectF(now)
	tr := opsstate.Trim(s, knobInt("state_done"))
	got := stateNotable(tr, f, stateThresholds())
	if strings.Join(got, "\n") != strings.Join(opsstate.Summaries(a.Items), "\n") || len(got) == 0 {
		t.Errorf("눈에 띄는 것:\n%q\n손댈 것:\n%q", got, opsstate.Summaries(a.Items))
	}
	tr.Notable = got
	if opsstate.Fingerprint(tr) != a.Fingerprint {
		t.Errorf("지문이 state와 다름")
	}
}
