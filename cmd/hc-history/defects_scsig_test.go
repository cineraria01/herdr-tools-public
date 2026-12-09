package main

// ht-group-lead-hardening D-1 — 같은 「herdr-setup.sh 실패」가 자가 점검 후보 서명의 판 글자(Node.js vX.Y.Z)·임시 경로(mktemp)·
// 줄 끝 잘림 자리만 달라 장부에 여러 뿌리로 갈라졌다. 서명을 한 꼴로 맞춰 한 뿌리로 묶는다(증거에는 받은 서명 그대로)

import (
	"strconv"
	"strings"
	"testing"
)

func TestSelfcheckSigNormalize(t *testing.T) {
	const pre = "hc-fill/watch.log|실패 <레인> @<기계>: hc-lane: "
	a := pre + "herdr-setup.sh 실패, 레인을 띄우지 않았다. Node.js v22.11.0 설치 확인 /tmp/tmp.Ab12Cd34Ef/setup.log"
	b := pre + "herdr-setup.sh 실패, 레인을 띄우지 않았다. Node.js v24.3.1 설치 확인 /var/folders/x1/zq9_r8k/T/tmp.QWERTY12/setup.log"
	body := "#cand v1\n" + candLine12("0a0a0a", a, "2026-12-01T04:00:00Z") + candLine12("0b0b0b", b, "2026-12-01T05:00:00Z")
	ss := selfcheckSightings("loop", body, unix("2026-12-01T06:00:00Z"))
	if len(ss) != 2 || ss[0].sig != ss[1].sig || defectKey("selfcheck", ss[0].sig) != defectKey("selfcheck", ss[1].sig) {
		t.Fatalf("판·임시 경로만 다른 두 줄이 한 서명이 아니다:\n%q\n%q", ss[0].sig, ss[1].sig)
	}
	if strings.Contains(ss[0].sig, "22.11") || strings.Contains(ss[0].sig, "tmp.Ab12") || !strings.Contains(ss[0].sig, "herdr-setup.sh 실패") {
		t.Errorf("서명: %q", ss[0].sig)
	}
	if !strings.Contains(ss[1].evidence, "서명: "+b) {
		t.Errorf("증거는 받은 서명 그대로: %q", ss[1].evidence)
	}
	if ss[0].obs == ss[1].obs {
		t.Error("봄은 후보 키마다 따로")
	}
	// 짧은 서명·판 꼴이 아닌 수(IP 네 마디, 두 마디 수)는 그대로
	for _, s := range []string{
		"hc-fill/gc.log|gc 실패 app @<기계> (종료 1)",
		"R3|herdr-tools/tests/repo/verify TestRunShards",
		"ops|hc-merger 192.0.2.3 닿지 않음 1.5초",
	} {
		if got := scSigNorm(s); got != s {
			t.Errorf("바뀌면 안 되는 서명: %q → %q", s, got)
		}
	}
	// GitHub 요청 ID 꼬리(실물 28·29번)는 걷는다
	if x, y := scSigNorm("hc-fill/watch.log|PR 거울 실패: Please include `C7CC:56DDA:NB:44"),
		scSigNorm("hc-fill/watch.log|PR 거울 실패: Please include `C9D7:22CA5A:35AB"); x != y {
		t.Errorf("요청 ID만 다른 두 서명:\n%q\n%q", x, y)
	}
}

// 감사 atprtzs M6: 고정 길이로 자르지 않는다 — 원인을 가르는 글이 앞 120바이트 뒤에 있는 land 실패 셋, refs 쥠·권한 거부는 다른 뿌리.
// 자가 점검이 잘라 꼬리만 다른 같은 뿌리(짧은 쪽이 긴 쪽의 앞부분이고 잘렸다고 보일 만큼 김)는 한 뿌리
func TestSelfcheckRootsKeepCauses(t *testing.T) {
	const land = "hc-fill/watch.log|대기열 제출 넘김 <레인> — 대기열이 제출을 시도했으나 land 종료 1에서 멈췄다: hc-lane: land(제출): "
	const refs = "hc-fill/watch.log|실패 <레인> @<기계>: hc-lane: hc-lane: 메인 폴더 최신 <sha> (<경로> hc-lane: refs/hc-lanes/<레인> 를 "
	causes := []string{
		land + "사전 검사(.claude/herdr-precheck.sh)가 실패해 큐에 넣지 않았다",
		land + "origin/main과 충돌 — rebase가 멈췄다, 손으로 풀어라",
		land + "주차된 커밋이 있어 제출하지 않는다(hc-lane unpark)",
		refs + "다른 실행이 쥐고 있다(<sha> hc-lane",
		refs + "지울 수 없다: 권한 거부",
	}
	var r scRoots
	seen := map[string]bool{}
	for _, c := range causes {
		got := r.pick(scSigNorm(c))
		if seen[got] {
			t.Errorf("다른 원인을 한 뿌리로 묶었다: %q", got)
		}
		seen[got] = true
	}
	// 같은 원인이 자가 점검 자르기로 꼬리만 다르면(앞 줄의 앞부분) 처음 본 뿌리로
	cut := causes[0][:len(causes[0])-len("넣지 않았다")]
	if got := r.pick(scSigNorm(cut)); got != scSigNorm(causes[0]) {
		t.Errorf("잘린 꼬리만 다른 같은 원인: %q", got)
	}
	// 반쪽 글자·반쪽 자리 표시로 잘린 꼴도
	half := causes[3][:len(causes[3])-len("sha> hc-lane")]
	if got := r.pick(scSigNorm(half + "\xec")); got != scSigNorm(causes[3]) {
		t.Errorf("반쪽 자리 표시로 잘림: %q", got)
	}
	// 짧은 서명은 앞부분이 같아도 묶지 않는다(잘렸다고 보이지 않음)
	var s scRoots
	if s.pick("hc-fill/gc.log|gc 실패 app") == s.pick("hc-fill/gc.log|gc 실패 app @<기계> (종료 1)") {
		t.Error("짧은 서명을 앞부분으로 묶었다")
	}
	// 실물 표본 30건: 묶이는 것은 요청 ID 꼬리만 다른 PR 열기 실패 둘(28·29번)뿐
	var q scRoots
	got := map[string]string{}
	merged := 0
	for _, x := range readSample30(t) {
		n := q.pick(scSigNorm(x.sig))
		if o, ok := got[n]; ok && o != x.sig {
			merged++
			if !strings.HasPrefix(o, "hc-fill/watch.log|PR 거울 실패 PR 열기") {
				t.Errorf("다른 뿌리를 묶었다:\n%q\n%q", o, x.sig)
			}
		}
		got[n] = x.sig
	}
	if merged != 1 {
		t.Errorf("표본에서 묶인 수 %d — 요청 ID 꼬리만 다른 PR 열기 실패 둘이 하나여야", merged)
	}
}

// dbExec: 시험이 장부를 바꾼다(사람·나누기가 정한 상태 흉내) — 시험이 정한 글만
func dbExec(t *testing.T, db, sql string) {
	t.Helper()
	if _, err := sqlRun(nil, db, []string{sql}, nil); err != nil {
		t.Fatal(err)
	}
}

// oldDB: 장부 표만 있는 DB(옛 줄은 oldRow로 — 장부 쓰기를 거치면 그 자리에서 옮겨진다)
func oldDB(t *testing.T) string {
	t.Helper()
	db := setup(t)
	if err := storeDefects(db, nil, 1); err != nil {
		t.Fatal(err)
	}
	return db
}

// oldRow: 서명 맞추기 전 판이 넣은 자가 점검 줄(받은 서명 그대로의 열쇠)과 그 봄 하나 — 시험 글만
func oldRow(t *testing.T, db, sig, obs, status string, at int64) {
	t.Helper()
	k, a := defectKey("selfcheck", sig), strconv.FormatInt(at, 10)
	dbExec(t, db, "INSERT INTO defects(k, source, sig, tool, title, evidence, status, hits, first_at, last_at) VALUES ('"+k+"', 'selfcheck', '"+
		sig+"', 'hc-fill', '옛 제목', '옛', '"+status+"', 1, "+a+", "+a+");INSERT INTO defect_obs(k, obs, at) VALUES ('"+k+"', '"+obs+"', "+a+");")
}

// 감사 atprtzs M5(운영 장면 ①): 서명 맞추기 전에 든 줄을 사람이 「잡음」으로 정했는데 같은 후보가 맞춘 서명으로 다시 오면 —
// 장부 쓰기가 옛 줄을 맞춘 열쇠로 옮겨 한 줄·잡음 그대로·횟수 합·봄 함께
func TestSelfcheckRekeyKeepsDecision(t *testing.T) {
	db := oldDB(t)
	const raw = "hc-fill/watch.log|실패 <레인> @<기계>: hc-lane: herdr-setup.sh 실패, 레인을 띄우지 않았다. Node.js v22.11.0 설치 확인 /tmp/tmp.Ab12Cd34Ef/x"
	oldRow(t, db, raw, "o1", "잡음", 100) // 옛 판이 넣은 줄(맞추기 없는 서명 그대로)
	oldRow(t, db, "hc-fill/gc.log|gc 실패 app @<기계> (종료 1)", "o9", "열림", 100)
	oldK := defectKey("selfcheck", raw)
	dbExec(t, db, "INSERT INTO defect_acts(k, act, at) VALUES ('"+oldK+"', 'dec:noise', 101);")

	body := "#cand v1\n" + candLine12("0a0a0a", strings.Replace(raw, "v22.11.0", "v24.3.1", 1), "2026-12-01T05:00:00Z")
	if err := storeDefects(db, selfcheckSightings("loop", body, 300), 300); err != nil {
		t.Fatal(err)
	}
	rows := askJSON(t, "SELECT k, sig, status, hits FROM defects WHERE source = 'selfcheck' AND sig LIKE '%herdr-setup%'")
	newK := defectKey("selfcheck", scSigNorm(raw))
	if len(rows) != 1 || rows[0]["k"] != newK || rows[0]["status"] != "잡음" || rows[0]["hits"] != float64(2) {
		t.Fatalf("한 줄·잡음·횟수 2여야: %v", rows)
	}
	if o := askJSON(t, "SELECT obs FROM defect_obs WHERE k = '"+newK+"'"); len(o) != 2 {
		t.Errorf("봄 둘이 맞춘 열쇠로: %v", o)
	}
	if a := askJSON(t, "SELECT act FROM defect_acts WHERE k = '"+newK+"'"); len(a) != 1 {
		t.Errorf("결정 기록이 맞춘 열쇠로: %v", a)
	}
	if n := askJSON(t, "SELECT count(*) AS n FROM defect_obs WHERE k = '"+oldK+"'"); n[0]["n"] != float64(0) {
		t.Errorf("옛 열쇠 봄이 남음: %v", n)
	}
	if n := askJSON(t, "SELECT count(*) AS n FROM defects"); n[0]["n"] != float64(2) {
		t.Errorf("다른 줄은 그대로: %v", n)
	}
	// 두 번째 쓰기는 옮길 것이 없다(한 번 도는 옮기기)
	if err := storeDefects(db, nil, 400); err != nil {
		t.Fatal(err)
	}
	if r := askJSON(t, "SELECT status, hits FROM defects WHERE k = '"+newK+"'"); len(r) != 1 || r[0]["status"] != "잡음" || r[0]["hits"] != float64(2) {
		t.Errorf("다시 써도 그대로: %v", r)
	}
}

// 옛 줄 둘이 한 뿌리로 모이면 상태는 더 나아간 쪽(열림 < 잡음), 횟수는 합
func TestSelfcheckRekeyMergesTwo(t *testing.T) {
	db := oldDB(t)
	const pre = "hc-fill/watch.log|실패 <레인> @<기계>: hc-lane: herdr-setup.sh 실패, 레인을 띄우지 않았다. Node.js "
	oldRow(t, db, pre+"v22.11.0 끝", "a", "열림", 100)
	oldRow(t, db, pre+"v24.3.1 끝", "b", "둠", 200)
	if err := storeDefects(db, nil, 300); err != nil {
		t.Fatal(err)
	}
	r := askJSON(t, "SELECT k, status, hits, first_at, last_at FROM defects")
	if len(r) != 1 || r[0]["k"] != defectKey("selfcheck", scSigNorm(pre+"v22.11.0 끝")) || r[0]["status"] != "둠" || r[0]["hits"] != float64(2) ||
		r[0]["first_at"] != float64(100) || r[0]["last_at"] != float64(200) {
		t.Fatalf("두 옛 줄 → 한 줄(둠·2·100~200): %v", r)
	}
}
