//go:build !windows

package main

// ht-advise-stale(2026-11-30, 지휘 t3yx가 지난 9시간 운영 사건에서 찾음): ① 막힘을 지휘가 hc-fill note로 답해 레인이 고치는 중인데
// lane-escalated가 또 나갔다 ② 병합기 반송 막힘을 레인·자동 다시 맞춤이 받아 도는 중인데 「막힌 레인(지휘로 넘어옴)」으로 나갔다
// ③ fix 판정을 가져가 고치는 레인이 감사 앞 완료부터 세어 lane-long으로 나갔다. 틀은 stFx + 로컬 레인 bl(작업 트리 진짜 git).
// 고치기 전 코드로는 Moving이 비어 ①②에 항목이 나오고, ③은 완료부터 센 나이라 실패한다

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/opsstate"
)

type bsT struct {
	t      *testing.T
	wt     string
	status string
	now    time.Time
}

// bsFx: 로컬 기계 m의 레인 bl(주소 t7, 저장소 <DATA>/app, 작업 트리 <DATA>/app.wt/bl)이 10분 전 msg로 막힘, 커밋은 그 1시간 전
func bsFx(t *testing.T, msg string) *bsT {
	t.Helper()
	stFx(t, `{"machines":[{"name":"w","state":"connected"},{"name":"x","state":"connected"}]}`)
	t.Setenv("HOME", HOME) // coord-notes.md 「~/」를 셸이 이 HOME으로 푼다
	s := &bsT{t: t, wt: DATA + "/app.wt/bl", status: "idle", now: time.Now()}
	confLines = append(confLines, "repo app m "+DATA+"/app")
	if err := os.MkdirAll(s.wt, 0o755); err != nil {
		t.Fatal(err)
	}
	stGit(t, s.wt, "init", "-q", "-b", "bl")
	s.commit(s.now.Add(-70 * time.Minute))
	add := s.now.Add(-3 * time.Hour).Format("2006-01-02T15:04")
	wr(t, Q, strings.Join([]string{"bl", "app", "b", "-", "-", "up", "m", "t7", "-", add, "-", "m/t1", "normal", "-", "-", "-", "r9"}, "\t")+"\n")
	wr(t, DATA+"/last.tsv", "bl\t막힘\t-\t"+s.now.Add(-10*time.Minute).Format("15:04")+"\t"+msg+"\t-\tfresh\tr9\n")
	s.term()
	return s
}

func (s *bsT) term() {
	wr(s.t, DATA+"/lsjson", `{"terminals":[{"address":"t7","name":"bl","status":"`+s.status+`","state":"live","cwd":"`+s.wt+`"}]}`)
}

func (s *bsT) commit(at time.Time) {
	s.t.Helper()
	c := exec.Command("git", "-C", s.wt, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "--allow-empty", "-m", "c")
	d := strconv.FormatInt(at.Unix(), 10) + " +0000"
	c.Env = append(os.Environ(), "GIT_COMMITTER_DATE="+d, "GIT_AUTHOR_DATE="+d)
	if out, err := c.CombinedOutput(); err != nil {
		s.t.Fatalf("commit: %v %s", err, out)
	}
}

func (s *bsT) note(at time.Time) {
	p := HOME + "/.local/share/hc-fill/verdicts/bl"
	if err := os.MkdirAll(p, 0o755); err != nil {
		s.t.Fatal(err)
	}
	wr(s.t, p+"/coord-notes.md", "## "+at.UTC().Format("2006-01-02T15:04:05Z")+" 지휘\n이렇게 고쳐라\n\n")
}

// escalated: lane-escalated:bl이 손댈 것과 상태 한 장 눈에 띄는 것에 함께 있나(둘이 같은 재료)
func (s *bsT) escalated() bool {
	s.t.Helper()
	a := adviseNow(s.now)
	in := false
	for _, it := range a.Items {
		in = in || it.Key == "lane-escalated:bl"
	}
	st, f := stateCollectF(s.now)
	n := false
	for _, x := range stateNotable(opsstate.Trim(st, knobInt("state_done")), f, stateThresholds()) {
		n = n || strings.HasPrefix(x, "막힌 레인(지휘로 넘어옴): bl")
	}
	if in != n {
		s.t.Fatalf("advise %v · state 눈에 띄는 것 %v — 어긋남", in, n)
	}
	return in
}

// ① 막힘 뒤 지휘 지시 · 터미널 working · 막힘 뒤 커밋 → 없음. 셋 다 아님(옛 지시·막힘 앞 커밋) → 있음. 작업 트리 모름 → 있음
func TestAdviseEscalatedAnswered(t *testing.T) {
	s := bsFx(t, "정할 것")
	if !s.escalated() {
		t.Fatal("아무 움직임 없는 막힘은 지금처럼 나와야")
	}
	s.note(s.now.Add(-30 * time.Minute)) // 막힘 앞 옛 지시
	if !s.escalated() {
		t.Fatal("막힘 앞 지시로는 빼지 않는다")
	}
	s.note(s.now.Add(-5 * time.Minute))
	if s.escalated() {
		t.Fatal("막힘 뒤 지휘 지시가 갔는데 나옴")
	}

	s = bsFx(t, "정할 것")
	s.status = "working"
	s.term()
	if s.escalated() {
		t.Fatal("터미널 working인데 나옴")
	}

	s = bsFx(t, "정할 것")
	s.commit(s.now.Add(-5 * time.Minute))
	if s.escalated() {
		t.Fatal("막힘 뒤 커밋이 있는데 나옴")
	}

	s = bsFx(t, "정할 것")
	if err := os.RemoveAll(s.wt); err != nil {
		t.Fatal(err)
	}
	if !s.escalated() {
		t.Fatal("작업 트리 모름은 지금처럼 나와야")
	}
}

// ② 병합기 반송 막힘: 레인 working 또는 자동 다시 맞춤 줄(막힘 뒤 넣음·보냄) → 없음. 레인 쉼·다시 맞춤 줄 없음(또는 막힘 앞 줄) → 있음
func TestAdviseEscalatedBounce(t *testing.T) {
	msg := "병합기: 착지 실패(종료 3, 충돌 PRD.md)"
	s := bsFx(t, msg)
	if !s.escalated() {
		t.Fatal("반송 뒤 쉼·다시 맞춤 없음은 나와야")
	}
	at := func(d time.Duration) string { return s.now.Add(d).UTC().Format("2006-01-02T15:04:05Z") }
	led := strings.Join([]string{"1-bl", "bl", "main", "보냄", "t7", at(-2 * time.Hour), "m/t1", "글"}, "\t") + "\n"
	wr(t, DATA+"/reland.tsv", "#since\t2026-11-01T00:00:00Z\n"+led)
	if !s.escalated() {
		t.Fatal("막힘 앞 다시 맞춤 줄로는 빼지 않는다")
	}
	led += strings.Join([]string{"2-bl", "bl", "main", "보냄", "t7", at(-5 * time.Minute), "m/t1", "글"}, "\t") + "\n"
	wr(t, DATA+"/reland.tsv", "#since\t2026-11-01T00:00:00Z\n"+led)
	if s.escalated() {
		t.Fatal("자동 다시 맞춤이 받았는데 나옴")
	}

	s = bsFx(t, msg)
	s.status = "working"
	s.term()
	if s.escalated() {
		t.Fatal("반송을 레인이 받아 working인데 나옴")
	}
}

// ③ 가져간 fix 판정을 고치는 중(tk= 있음·fixgo 아님)이면 단계 나이는 수거 시각부터 · fixgo(그 뒤 새 보고)·tk 없음이면 마지막 사건부터
func TestStageAgeFromTaken(t *testing.T) {
	stFx(t, `{"machines":[{"name":"w","state":"connected"}]}`)
	now := time.Now()
	add := now.Add(-3 * time.Hour).Format("2006-01-02T15:04")
	wr(t, Q, strings.Join([]string{"fx", "app", "b", "-", "-", "up", "w", "w/t5", "-", add, "-", "m/t1", "normal", "-", "auto", "-", "r8"}, "\t")+"\n")
	wr(t, DATA+"/last.tsv", "fx\t완료\tabcdef12\t"+now.Add(-2*time.Hour).Format("15:04")+"\t글\t-\tfresh\tr8\n")
	age := func(fl string) int {
		t.Helper()
		at := []string{"a1", "fx", "1", "run", "abcdef12", "w", "w/t5", "taken", "1", "fix", "1", "60", "-", "-", "0", fl, "rep"}
		wr(t, AT, strings.Join(at, "\t")+"\n")
		for _, l := range stateCollect(now).Lanes {
			if l.Name == "fx" && l.StageAgeS != nil {
				return *l.StageAgeS / 60
			}
		}
		t.Fatal("레인 fx 단계 나이 없음")
		return 0
	}
	tk := "tk=" + strconv.FormatInt(now.Add(-10*time.Minute).Unix(), 10)
	if a := age("hml=0.1.0," + tk); a != 10 {
		t.Errorf("고치는 중 단계 나이 %d분 — 수거 뒤 10분이어야", a)
	}
	if a := age("hml=0.1.0," + tk + ",fixgo"); a < 119 {
		t.Errorf("fixgo는 마지막 사건부터: %d분", a)
	}
	if a := age("hml=0.1.0"); a < 119 {
		t.Errorf("tk 없음은 마지막 사건부터: %d분", a)
	}
}
