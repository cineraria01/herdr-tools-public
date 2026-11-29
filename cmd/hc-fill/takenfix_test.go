//go:build !windows

package main

// 「고쳐라」 판정을 가져간 뒤(ht-fix-taken-idle, takenfix.go): 수거(taken)된 fix 판정의 레인이 쉬고 바뀐 것도 새 보고도 없으면
// wake_every분마다 같은 깨우기 길로 다시 깨우고, 수거 뒤 ack_max분을 넘기면 주인 지휘에 한 번 — 그 뒤 「완료 뒤 멈춤」은 같은 커밋으로
// 또 가지 않는다. 틀은 stands_test.go(가짜 hc·hc-lane·hc-sweep) + 레인 작업 트리 <repo>.wt/w1을 진짜 git 저장소로

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

type tfT struct {
	*stT
	wt, sha string
}

// tfSetup: 레인 w1(상태 status) · fix 판정 a1이 tkAgo 전에 수거됨(16칸 tk=, verdict 칸 v) · 작업 트리는 감사한 커밋 그대로·깨끗
func tfSetup(t *testing.T, status, v string, tkAgo time.Duration) *tfT {
	t.Helper()
	w, a := WAKE, ACKMAX
	WAKE, ACKMAX = 10, 30 // 기본값 그대로
	t.Cleanup(func() { WAKE, ACKMAX = w, a })
	s := &tfT{stT: stSetup(t, status)}
	s.wt = s.dir + "/app.wt/w1"
	stGit(t, s.dir, "init", "-q", "-b", "w1", s.wt)
	stGit(t, s.wt, "commit", "-q", "--allow-empty", "-m", "완료")
	s.sha = s.head()
	tk := time.Now().Add(-tkAgo)
	fl := "hml=0.1.0"
	if tkAgo > 0 {
		fl += ",tk=" + strconv.FormatInt(tk.Unix(), 10)
	}
	// 수거 전 마지막 깨움(판정 전달)은 수거보다 앞
	pre := strconv.FormatInt(tk.Add(-time.Minute).Unix(), 10)
	at := []string{"a1", "w1", "1", stRun, s.sha, "m", "m/w1", "taken", "1", v, "1", "60", pre, pre, "0", fl, "rep"}
	wr(t, AT, strings.Join(at, "\t")+"\n")
	// 완료는 later()가 당기는 수거 시각보다 늘 앞
	EV = []string{auTEv(tk.Add(-24*time.Hour).UTC().Format("2006-01-02T15:04:05Z"), "m/w1", "w1", "완료", s.sha[:8], "글", stRun)}
	return s
}

func (s *tfT) head() string {
	b, err := os.ReadFile(s.wt + "/.git/HEAD")
	if err != nil {
		s.t.Fatal(err)
	}
	ref := strings.TrimSpace(strings.TrimPrefix(string(b), "ref: "))
	h, err := os.ReadFile(s.wt + "/.git/" + ref)
	if err != nil {
		s.t.Fatal(err)
	}
	return strings.TrimSpace(string(h))
}

// round: audit_tick이 차수 줄을 읽어 aRound를 부르는 그대로
func (s *tfT) round() string {
	r := arow("a1")
	auAid, auLn, auRnd, auPrun, auSha, auAm, auPa, auAst = r.F(atID), r.F(atLane), r.F(atRound), r.F(atRun), r.F(atSHA), r.F(atMach), r.F(atAddr), r.F(atState)
	auAfx, auAv, auAwk, auAwt, auAlc, auAlw, auAnv, auAfl = r.F(atFixes), r.F(atVerdict), r.F(atWakes), r.F(atWaited), r.F(atChecked), r.F(atWoke), r.F(atNoVerdict), r.F(atFlags)
	return captured(s.t, aRound)
}

// later: d만큼 시간이 흐른 것으로 — 기록의 초 값(tk=·fq=·마지막 깨움)을 d만큼 당긴다
func (s *tfT) later(d time.Duration) {
	r := arow("a1")
	back := func(v string) string {
		if !isDigits(v) {
			return v
		}
		return strconv.FormatInt(int64(atoi10(v))-int64(d/time.Second), 10)
	}
	var fl []string
	for _, x := range words(r.F(atFlags)) {
		if k, v, ok := strings.Cut(x, "="); ok && (k == "tk" || k == "fq") {
			t, rest, _ := strings.Cut(v, "/")
			if k == "fq" {
				x = k + "=" + back(t) + "/" + rest
			} else {
				x = k + "=" + back(t)
			}
		}
		fl = append(fl, x)
	}
	aupd("a1", cv{atFlags, strings.Join(fl, ",")}, cv{atWoke, back(r.F(atWoke))})
}

func (s *tfT) rewakes() int {
	return strings.Count(s.logged(), "send m/w1 hc-fill: 판정 a1 를 가져간 뒤")
}

func (s *tfT) alerts() int { return strings.Count(s.logged(), "--key hf:a1:fixidle") }

func (s *tfT) want(step string, wakes, alerts int, out string) {
	s.t.Helper()
	if s.rewakes() != wakes || s.alerts() != alerts {
		s.t.Fatalf("%s: 다시 깨움 %d(기대 %d) · 알림 %d(기대 %d)\n출력:\n%s\n기록:\n%s\n차수: %s", step, s.rewakes(), wakes, s.alerts(), alerts, out, s.logged(), strings.Join(arow("a1"), "\t"))
	}
}

// ① 「일어난 일」 되밟기: 수거 뒤 쉼·변경 없음 → wake_every분마다 다시 깨움 → 수거 뒤 ack_max분에 주인 알림 한 번 · 두 번째 실행은 되풀이 없음
func TestFixTakenIdleRewakes(t *testing.T) {
	s := tfSetup(t, "done", "fix", 11*time.Minute)
	out := s.round()
	s.want("수거 11분 뒤", 1, 0, out)
	if !strings.Contains(s.logged(), "지적을 고치고 다시 완료 보고하라") || !strings.Contains(s.logged(), "hc-lane report 막힘") {
		t.Fatalf("깨우는 글: %s", s.logged())
	}
	s.want("같은 바퀴 두 번(두 번째 실행)", 1, 0, s.round())
	s.later(10 * time.Minute)
	s.want("수거 21분 뒤", 2, 0, s.round())
	s.later(10 * time.Minute)
	out = s.round()
	s.want("수거 31분 뒤 — 깨우기 멈추고 알림", 2, 1, out)
	if !strings.Contains(s.logged(), "w1 fix 판정을 가져간 뒤 멈춤 — 31분째 고침 없음 (m/w1, 판정 a1)") {
		t.Fatalf("알림 글: %s", s.logged())
	}
	s.round()
	s.later(30 * time.Minute)
	s.want("알림 뒤 — 같은 판정에 되풀이 없음", 2, 1, s.round())
	t.Logf("되밟은 출력(마지막 바퀴):\n%s\n기록:\n%s", out, s.logged())
}

// ② 수거 뒤 활동(턴 중·안에서 일이 돎) → 한 번도 다시 깨우지 않고 알리지도 않는다
func TestFixTakenBusyNoWake(t *testing.T) {
	s := tfSetup(t, "working", "fix", 11*time.Minute)
	for i := 0; i < 4; i++ {
		s.round()
		s.later(10 * time.Minute)
	}
	s.want("턴 중", 0, 0, "")
	s2 := tfSetup(t, "done", "fix", 11*time.Minute)
	restSay(t, s2.dir, "w1", restBusyLine)
	for i := 0; i < 4; i++ {
		s2.round()
		s2.later(10 * time.Minute)
	}
	s2.want("쉼 판정 활동(배경 작업)", 0, 0, "")
}

// ③ 수거 뒤 새 커밋만 있고 쉼(커밋하고 보고를 잊음): 처음 본 바퀴는 「고치는 중」, 그 커밋이 wake_every분 그대로면 「보고가 없다」로 깨움
func TestFixTakenCommitNoReport(t *testing.T) {
	s := tfSetup(t, "done", "fix", 11*time.Minute)
	stGit(t, s.wt, "commit", "-q", "--allow-empty", "-m", "고침")
	s.want("새 커밋을 처음 봄", 0, 0, s.round())
	s.later(10 * time.Minute)
	s.round()
	if n := strings.Count(s.logged(), "새 커밋 "+s.head()[:8]+" 이 있는데 보고가 없다 — 완료 또는 막힘을 보고하라"); n != 1 {
		t.Fatalf("보고 없음 깨움 %d번: %s", n, s.logged())
	}
	// 작업 트리 변경만(커밋 없음)도 처음 본 바퀴는 「고치는 중」
	s2 := tfSetup(t, "done", "fix", 11*time.Minute)
	wr(t, s2.wt+"/x.go", "package x\n")
	s2.want("작업 트리 변경을 처음 봄", 0, 0, s2.round())
}

// 고쳤고 일부러 기다림(주인 지휘 지시로 재검증을 미룸): 수거 뒤 새 커밋·쉼 → 한 번 깨워 보고를 받는다 → 레인이 중간(또는 막힘)으로
// 까닭을 적으면 그 판정에는 다시 깨우지 않고 알리지도 않는다
func TestFixTakenDeliberateWait(t *testing.T) {
	for _, st := range []string{"중간", "막힘"} {
		s := tfSetup(t, "done", "fix", 11*time.Minute)
		stGit(t, s.wt, "commit", "-q", "--allow-empty", "-m", "고침")
		s.round()
		s.later(10 * time.Minute)
		s.want(st+" — 보고 없음 깨움 한 번", 1, 0, s.round())
		if !strings.Contains(s.logged(), "일부러 기다리는 중이면 hc-lane report 중간 으로 까닭과 언제까지를 적으면 된다") {
			t.Fatalf("깨우는 글에 일부러 기다림 안내 없음: %s", s.logged())
		}
		EV = append(EV, auTEv(utcnow(), "m/w1", "w1", st, "-", "재검증은 지휘 지시로 내일까지 미룸", stRun))
		for i := 0; i < 6; i++ {
			s.later(10 * time.Minute)
			s.round()
		}
		s.want(st+" 뒤 — 되풀이 깨움·알림 없음", 1, 0, "")
	}
}

// ④ 모름(쉼 판정 모름 — 판 바뀜 보류도 여기 · 작업 트리 못 읽음) → 이 바퀴 아무것도 안 함, 다음 바퀴에 다시
func TestFixTakenUnknownWaits(t *testing.T) {
	s := tfSetup(t, "done", "fix", 11*time.Minute)
	restSay(t, s.dir, "w1", restOldLine)
	s.want("쉼 모름", 0, 0, s.round())
	restSay(t, s.dir, "w1", "")
	s.want("다음 바퀴에 쉼", 1, 0, s.round())
	s2 := tfSetup(t, "done", "fix", 11*time.Minute)
	if err := os.Rename(s2.wt, s2.wt+".x"); err != nil {
		t.Fatal(err)
	}
	s2.want("작업 트리 못 읽음", 0, 0, s2.round())
}

// ⑤ 다시 깨운 뒤 새 완료(바퀴 순서 반대 — 깨운 바퀴 뒤에 읽힘) → 그 뒤로 깨움·알림 없음(평소 흐름: 새 차수)
func TestFixTakenThenNewDone(t *testing.T) {
	s := tfSetup(t, "done", "fix", 11*time.Minute)
	s.want("깨움", 1, 0, s.round())
	EV = append(EV, auTEv(utcnow(), "m/w1", "w1", "완료", "cdcdcdcd", "글", stRun))
	for i := 0; i < 4; i++ {
		s.later(10 * time.Minute)
		s.round()
	}
	s.want("새 완료 뒤", 1, 0, "")
	for _, st := range []string{"중간", "막힘", "주차"} { // 다른 새 보고도 「고치는 중」
		s2 := tfSetup(t, "done", "fix", 11*time.Minute)
		EV = append(EV, auTEv(utcnow(), "m/w1", "w1", st, "-", "글", stRun))
		s2.want(st+" 뒤", 0, 0, s2.round())
	}
}

// ⑦ pass 판정을 가져간 줄 · 옛 꼴(수거 시각 tk= 없음) 줄 → 지금 그대로(아무것도 안 함)
func TestFixTakenPassAndLegacy(t *testing.T) {
	s := tfSetup(t, "done", "pass", 40*time.Minute)
	s.want("pass", 0, 0, s.round())
	s2 := tfSetup(t, "done", "fix", 0)
	s2.want("옛 꼴", 0, 0, s2.round())
}

// ⑧ 질문 창(blocked) 화면에는 보내지 않는다
func TestFixTakenBlockedNoSend(t *testing.T) {
	s := tfSetup(t, "blocked", "fix", 11*time.Minute)
	s.want("질문 창", 0, 0, s.round())
	// 같은 주소·이름으로 다시 뜬 다른 실행 → 보내지 않고 이 차수는 다시 묻지 않는다(16칸 fixgo)
	s2 := tfSetup(t, "done", "fix", 11*time.Minute)
	t.Setenv("HC_T_CREATED", "1700000000999")
	s2.want("다른 실행", 0, 0, s2.round())
	if !inlist("fixgo", arow("a1").F(atFlags)) {
		t.Fatalf("다른 실행인데 fixgo 없음: %s", arow("a1").F(atFlags))
	}
}

// 운영: 이미 쌓인 상태(판이 올라간 순간 몇 시간째 수거 뒤 멈춘 줄) → 먼저 한 번 깨우고, 다음 간격에 알림 한 번(상한은 수거 때부터)
func TestFixTakenBacklog(t *testing.T) {
	s := tfSetup(t, "done", "fix", 5*time.Hour)
	s.want("첫 바퀴", 1, 0, s.round())
	s.round()
	s.later(10 * time.Minute)
	s.round()
	s.want("다음 간격", 1, 1, "")
	if !strings.Contains(s.logged(), "310분째 고침 없음") {
		t.Fatalf("상한은 수거 때부터: %s", s.logged())
	}
}

// 수거로 닫을 때 수거 시각을 남긴다(tk=) — 위 물음의 시작점. 시각은 판정을 전한 마지막 깨움(레인은 그 뒤에야 수거할 수 있다):
// hc-fill이 수거를 알아채기 전에 레인이 적은 막힘도 「수거 뒤 새 보고」라 다시 깨우지 않는다(감사 atp8obo 중간)
func TestDeliverTakenStamps(t *testing.T) {
	s := stSetup(t, "done")
	s.ev("완료", "abababab")
	woke := time.Now().Add(-11 * time.Minute).Unix()
	aupd("a1", cv{atVerdict, "fix"}, cv{atWoke, strconv.FormatInt(woke, 10)})
	wr(t, s.vdir+"/a1.ack", "taken\tx\ty\tz\n")
	EV = append(EV, auTEv(time.Unix(woke+30, 0).UTC().Format("2006-01-02T15:04:05Z"), "m/w1", "w1", "막힘", "-", "고칠 수 없다 — 지휘 판단", stRun))
	s.round()
	r := arow("a1")
	if r.F(atState) != "taken" || flagVal(r.F(atFlags), "tk") != strconv.FormatInt(woke, 10) {
		t.Fatalf("수거 시각이 마지막 깨움이 아님: %s", strings.Join(r, "\t"))
	}
	tf := &tfT{stT: s}
	tf.want("수거를 알아채기 전에 적은 막힘", 0, 0, tf.round())
	if !inlist("fixgo", arow("a1").F(atFlags)) {
		t.Fatalf("막힘을 새 보고로 안 셌다: %s", arow("a1").F(atFlags))
	}
}
