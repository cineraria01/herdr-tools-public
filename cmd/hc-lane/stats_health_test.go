package main

// ht-stats-health(2026-11-29): hc-lane stats 「== 건강」 절(다시 손댄 비율 · 막힘 도구/레인 · 운영 막힘 → 풀림 · 기계별)과
// --by project · --daily n — 고정 사건으로 손 계산과 같은지. 기존 줄은 TestStatsReport가 한 글자까지 본다

import (
	"strings"
	"testing"
	"time"
)

// shE: 기계·저장소(13칸)까지 고르는 사건 줄 — repo가 빈 값이면 12칸(옛 판·저장소 모름)
func shE(day, tm, mach, term, lane, st, sha, msg, run, key, repo string) string {
	c := []string{day + "T" + tm + ":00Z", mach, term, lane, st, sha, msg, "0", "-", run, "-", key}
	if repo != "" {
		c = append(c, repo)
	}
	return strings.Join(c, "\t")
}

const (
	shR1 = "github.com/org/proj"
	shR2 = "github.com/org/other"
)

// healthFixture: 2026-11-22 UTC
//   - A(w1, proj): 완료 한 번 → 병합기 착지 10:40(제출 → 착지 30분, 완료 → 착지 40분)
//   - B(w2, proj): 완료 → 제출 → 병합기 돌려보냄 → 고쳐 완료(다른 SHA) → 병합기 착지 11:30(35분 · 90분)
//   - C(w2, other): 완료 c1 · 같은 c1 다시 보고 · c2 · c3 → 레인 직접 착지 11:10(완료 SHA 셋 — 같은 SHA 다시 보고는 한 번)
//   - D(w1, 저장소 칸 없는 12칸): 완료 한 번 → 레인 직접 착지 12:30
//   - E: 실행 ID 칸 없는 8칸 착지 12:40(작업 모름)
//   - 막힘: 레인 1(B 반송) · 운영 5(병합기 멈춤 둘 — 같은 열쇠 다시 보고 · 격리 · 디스크 · 열쇠 없는 Tailscale)
func healthFixture() (ev, jr []string) {
	d := "2026-11-22"
	rA, rB, rC, rD := "tA@1795338000000", "tB@1795338000000", "tC@1795338000000", "tD@1795338000000"
	a1, b1, b2 := strings.Repeat("a", 40), strings.Repeat("b", 40), strings.Repeat("e", 40)
	c1, c2, c3, d1 := strings.Repeat("c", 40), strings.Repeat("f", 40), strings.Repeat("9", 40), strings.Repeat("d", 40)
	ev = []string{
		shE(d, "10:00", "w1", "tA", "a", "완료", a1, "일 끝", rA, "-", shR1),
		shE(d, "10:10", "w1", "tA", "a", "제출", a1, "제출", rA, "submit:S1", shR1),
		shE(d, "10:00", "w2", "tB", "b", "완료", b1, "일 끝", rB, "-", shR1),
		shE(d, "10:05", "w2", "tB", "b", "제출", b1, "제출", rB, "submit:S2", shR1),
		shE(d, "10:30", "w2", "tB", "b", "막힘", "-", "병합기: 착지 실패(종료 3, 충돌 x.go)", rB, "-", ""),
		shE(d, "10:50", "w2", "tB", "b", "완료", b2, "고침", rB, "-", shR1),
		shE(d, "10:55", "w2", "tB", "b", "제출", b2, "제출", rB, "submit:S3", shR1),
		shE(d, "10:00", "w2", "tC", "c", "완료", c1, "일 끝", rC, "-", shR2),
		shE(d, "10:20", "w2", "tC", "c", "완료", c1, "지금 커밋으로 다시", rC, "-", shR2),
		shE(d, "10:40", "w2", "tC", "c", "완료", c2, "고침", rC, "-", shR2),
		shE(d, "11:00", "w2", "tC", "c", "완료", c3, "또 고침", rC, "-", shR2),
		shE(d, "11:10", "w2", "tC", "c", "착지", c3[:8], "main 착지", rC, "-", shR2),
		shE(d, "12:00", "w1", "tD", "d", "완료", d1, "일 끝", rD, "-", ""),
		shE(d, "12:30", "w1", "tD", "d", "착지", d1[:8], "main 착지", rD, "-", ""),
		stE8(d, "12:40", "tE", "e", "착지", "abcdef12", "옛 착지"),
		// 운영 막힘·풀림
		shE(d, "10:00", "w1", "-", "merger", "막힘", "-", "병합기 멈춤: 클론 더러움", "-", "hc-merger-stop:100", ""),
		shE(d, "10:05", "w1", "-", "merger", "막힘", "-", "병합기 멈춤: 클론 더러움(다시)", "-", "hc-merger-stop:100", ""),
		shE(d, "10:45", "w1", "-", "merger", "중간", "-", "병합기 다시 돎", "-", "hc-merger-stop:100:up", ""),
		shE(d, "11:00", "w1", "-", "hc-fill-cordon", "막힘", "-", "격리 w2", "-", "hf:cordon:w2:5:t9", ""),
		shE(d, "13:00", "w1", "-", "hc-fill-cordon", "중간", "-", "저장소 읽기 돌아옴", "-", "hf:cordon:w2:5:t9:up", ""),
		shE(d, "12:00", "w1", "-", "hc-disk-low", "막힘", "-", "디스크 부족", "-", "hc-disk-low:w1", ""),
		shE(d, "12:10", "w1", "-", "hc-tailscale", "막힘", "-", "tailscale 끊김", "-", "-", ""),
	}
	at := func(s string) string { return d + "T" + s + ":00Z" }
	j := func(tm, lane, id, sub, t0, res, cand string) string {
		return strings.Join([]string{at(tm), "1795339000-" + lane, lane, id, "-", at(sub), "1", at(t0), at(tm), res, cand, "병합기 " + res}, tab)
	}
	jr = []string{
		j("10:40", "a", "S1", "10:10", "10:20", "착지", strings.Repeat("1", 40)),
		j("10:30", "b", "S2", "10:05", "10:10", "돌려보냄", "-"),
		j("11:30", "b", "S3", "10:55", "11:00", "착지", strings.Repeat("2", 40)),
	}
	return ev, jr
}

func shSection(t *testing.T, got, head string) string {
	t.Helper()
	i := strings.Index(got, "\n"+head+"\n")
	if i < 0 {
		t.Fatalf("%q 절 없음:\n%s", head, got)
	}
	s := got[i+1:]
	if j := strings.Index(s[len(head)+1:], "\n== "); j >= 0 {
		s = s[:len(head)+1+j+1]
	}
	return s
}

func TestStatsHealthSection(t *testing.T) {
	ev, jr := healthFixture()
	got := statsReport(ev, jr, "2026-11-22T00:00:00Z", "2026-11-23T00:00:00Z")
	want := strings.Join([]string{
		"== 건강",
		"한 번에 착지: 2/4 (50%) · 완료 2번 1 · 3번 이상 1 · 병합기 돌려보냄 겪음 1 · 모름 1(작업 ID 없음 1)",
		"막힘: 도구 5 · 레인 1 · 착지 100건당 도구 100.0 · 레인 20.0",
		"운영 막힘 → 풀림: n 2 · 중앙 45분 · 상위 10% 120분 · 안 풀림 1 · 열쇠 없음 1",
		"기계별 착지: w1 2 · w2 2 · 모름 1",
	}, "\n") + "\n"
	if s := shSection(t, got, "== 건강"); s != want {
		t.Errorf("건강 절\n--- 받음\n%s--- 바람\n%s", s, want)
	}
	if !strings.Contains(got, "\n막힘 6\n") {
		t.Errorf("기존 「막힘 n」은 도구 + 레인 그대로:\n%s", got)
	}
	for _, w := range []string{"한 번에 착지", "막힘: 도구", "운영 막힘 → 풀림", "기계별 착지"} {
		if !strings.Contains(got[:strings.Index(got, "기간:")], w) {
			t.Errorf("정의 머리에 %q 뜻이 없다", w)
		}
	}
	if strings.Contains(got, "== 프로젝트") || strings.Contains(got, "== 날짜별") {
		t.Errorf("옵션 없이는 프로젝트·날짜 절이 없다:\n%s", got)
	}
}

func TestStatsByProject(t *testing.T) {
	ev, jr := healthFixture()
	got := statsReportOpt(ev, jr, "2026-11-22T00:00:00Z", "2026-11-23T00:00:00Z", stOpt{byProj: true})
	for head, want := range map[string]string{
		"== 프로젝트 " + shR2: strings.Join([]string{
			"착지 1건 (병합기 0 · 레인 직접 1) · 묶음 크기 중앙 1 · 최대 1",
			"제출 → 착지: n 0",
			"완료 → 착지: n 1 · 중앙 70분 · 상위 10% 70분",
			"감사 통과 → 착지: n 0 · 판정 없음 1",
			"시간당 피크: 착지 1건(2026-11-22T11) · 완료 3건(2026-11-22T10)",
			"한 번에 착지: 0/1 (0%) · 완료 2번 0 · 3번 이상 1 · 병합기 돌려보냄 겪음 0",
			"기계별 착지: w2 1",
		}, "\n"),
		"== 프로젝트 " + shR1: strings.Join([]string{
			"착지 2건 (병합기 2 · 레인 직접 0) · 묶음 크기 중앙 1 · 최대 1",
			"제출 → 착지: n 2 · 중앙 30분 · 상위 10% 35분",
			"완료 → 착지: n 2 · 중앙 40분 · 상위 10% 90분",
			"감사 통과 → 착지: n 0 · 판정 없음 2",
			"시간당 피크: 착지 1건(2026-11-22T10) · 완료 3건(2026-11-22T10)",
			"한 번에 착지: 1/2 (50%) · 완료 2번 1 · 3번 이상 0 · 병합기 돌려보냄 겪음 1",
			"기계별 착지: w1 1 · w2 1",
		}, "\n"),
		"== 프로젝트 모름": strings.Join([]string{
			"착지 2건 (병합기 0 · 레인 직접 2) · 묶음 크기 중앙 1 · 최대 1",
			"제출 → 착지: n 0",
			"완료 → 착지: n 1 · 중앙 30분 · 상위 10% 30분 · 모름 1(작업 ID 없음 1)",
			"감사 통과 → 착지: n 0 · 판정 없음 1 · 모름 1(작업 ID 없음 1)",
			"시간당 피크: 착지 2건(2026-11-22T12) · 완료 1건(2026-11-22T12)",
			"한 번에 착지: 1/1 (100%) · 완료 2번 0 · 3번 이상 0 · 병합기 돌려보냄 겪음 0 · 모름 1(작업 ID 없음 1)",
			"기계별 착지: w1 1 · 모름 1",
		}, "\n"),
	} {
		if s := shSection(t, got, head); s != head+"\n"+want+"\n" {
			t.Errorf("%s\n--- 받음\n%s--- 바람\n%s\n", head, s, want)
		}
	}
	// 차례: 이름 순, 모름은 끝
	if i, j, k := strings.Index(got, "== 프로젝트 "+shR2), strings.Index(got, "== 프로젝트 "+shR1), strings.Index(got, "== 프로젝트 모름"); !(i < j && j < k) {
		t.Errorf("프로젝트 절 차례: %d %d %d", i, j, k)
	}
	// 한 작업에 저장소가 둘이면 어림하지 않고 모름
	ev = append(ev, shE("2026-11-22", "10:01", "w2", "tC", "c", "중간", "-", "다른 저장소", "tC@1795338000000", "-", shR1))
	got = statsReportOpt(ev, jr, "2026-11-22T00:00:00Z", "2026-11-23T00:00:00Z", stOpt{byProj: true})
	if strings.Contains(got, "== 프로젝트 "+shR2) || !strings.Contains(shSection(t, got, "== 프로젝트 모름"), "착지 3건") {
		t.Errorf("저장소가 둘인 작업은 모름:\n%s", got)
	}
}

func TestStatsDaily(t *testing.T) {
	ev, jr := healthFixture()
	// 이 기계 시간대 +09: 2026-11-22T16:00Z는 그 기계의 11-23 01:00 — 다음 날 줄로
	ev = append(ev, shE("2026-11-22", "15:50", "w1", "tG", "g", "완료", strings.Repeat("7", 40), "일 끝", "tG@1795338000000", "-", shR1),
		shE("2026-11-22", "16:00", "w1", "tG", "g", "착지", "77777777", "main 착지", "tG@1795338000000", "-", shR1))
	loc := time.FixedZone("+09", 9*3600)
	got := statsReportOpt(ev, jr, "", "2026-11-22T20:00:00Z", stOpt{daily: 3, loc: loc})
	want := strings.Join([]string{
		"== 날짜별 (최근 3일, 시간대 +0900)",
		"2026-11-21 · 착지 0 · 완료→착지 중앙 - · 제출→착지 중앙 - · 상위 10% - · 한 번에 착지 - · 도구 막힘/착지 100건 -",
		"2026-11-22 · 착지 5 · 완료→착지 중앙 40분 · 제출→착지 중앙 30분 · 상위 10% 35분 · 한 번에 착지 50% · 도구 막힘/착지 100건 100.0",
		"2026-11-23 · 착지 1 · 완료→착지 중앙 10분 · 제출→착지 중앙 - · 상위 10% - · 한 번에 착지 100% · 도구 막힘/착지 100건 0.0",
	}, "\n") + "\n"
	if s := shSection(t, got, "== 날짜별 (최근 3일, 시간대 +0900)"); s != want {
		t.Errorf("날짜별\n--- 받음\n%s--- 바람\n%s", s, want)
	}
}

// 감사 atp8obp-g6igo9 중간: 같은 열쇠가 풀린(:up) 뒤 다시 막히면 새 막힘 — 마감까지 안 풀렸으면 안 풀림 1(풀리기 전 다시 보고는 그대로 한 번)
func TestStatsOpsReblock(t *testing.T) {
	d := "2026-11-22"
	ev := []string{
		shE(d, "10:00", "w1", "-", "hc-disk-low", "막힘", "-", "디스크 부족", "-", "hc-disk-low:w1", ""),
		shE(d, "10:05", "w1", "-", "hc-disk-low", "막힘", "-", "디스크 부족(다시 보고)", "-", "hc-disk-low:w1", ""),
		shE(d, "10:10", "w1", "-", "hc-disk-low", "중간", "-", "돌아옴", "-", "hc-disk-low:w1:up", ""),
		shE(d, "11:00", "w1", "-", "hc-disk-low", "막힘", "-", "디스크 부족", "-", "hc-disk-low:w1", ""),
	}
	got := statsReport(ev, nil, "2026-11-22T00:00:00Z", "2026-11-23T00:00:00Z")
	if w := "운영 막힘 → 풀림: n 1 · 중앙 10분 · 상위 10% 10분 · 안 풀림 1 · 열쇠 없음 0\n"; !strings.Contains(got, w) {
		t.Errorf("다시 막힘은 새 막힘:\n%s", got)
	}
}

// 감사 atp8obp-g6igo9 낮음: 한 작업이 두 번 착지하고(--then 등) 첫 착지가 기간 앞이면, 둘째 착지의 한 번에 착지 구간은 그 첫 착지 뒤부터
// (기간 밖 착지도 구간 시작으로만 쓴다 — 기존 「완료 → 착지」 값은 그대로)
func TestStatsReworkPrevLandOutside(t *testing.T) {
	r := "tX@1795338000000"
	ev := []string{
		shE("2026-11-21", "09:00", "w1", "tX", "x", "완료", strings.Repeat("1", 40), "앞 단계", r, "-", shR1),
		shE("2026-11-21", "09:30", "w1", "tX", "x", "착지", "11111111", "main 착지", r, "-", shR1),
		shE("2026-11-22", "10:00", "w1", "tX", "x", "완료", strings.Repeat("2", 40), "뒤 단계", r, "-", shR1),
		shE("2026-11-22", "10:30", "w1", "tX", "x", "착지", "22222222", "main 착지", r, "-", shR1),
	}
	got := statsReport(ev, nil, "2026-11-22T00:00:00Z", "2026-11-23T00:00:00Z")
	if !strings.Contains(got, "한 번에 착지: 1/1 (100%)") {
		t.Errorf("기간 앞 착지 뒤부터:\n%s", got)
	}
}

// --daily만 주면 위 표의 기간도 그 n일(첫날 0시부터) · 옵션 꼴
func TestStatsDailySince(t *testing.T) {
	loc := time.FixedZone("+09", 9*3600)
	if s := dailySince(3, "2026-11-22T20:00:00Z", loc); s != "2026-11-20T15:00:00Z" {
		t.Errorf("3일 전 그 기계 0시: %s", s)
	}
}
