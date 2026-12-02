// stats_health.go: hc-lane stats 건강 지표(ht-stats-health, 2026-11-29 — 업계 이름 DORA 네 숫자: 만드는 데 걸린 시간·내보낸 횟수·
// 다시 손댄 비율·고장에서 돌아오는 시간). 기존 표 끝의 「== 건강」 절과 --by project · --daily n. 새 기록 없이 같은 사건·일지에서 센다
package main

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"herdr-tools/internal/events"
)

// statsDefHealth: 정의 머리 뒤에 새 줄의 뜻(한 줄씩 — 기존 「정의:」 줄은 그대로)
const statsDefHealth = "정의(건강) · 한 번에 착지 = 기간에 착지한 작업 가운데 그 착지 구간(그 작업의 직전 착지 — 기간 앞이어도 — 뒤, 착지 전)의 완료 SHA가 하나인 것(같은 SHA 다시 보고는 한 번), " +
	"병합기 돌려보냄 겪음 = 그 구간에 그 작업의 제출이 일지에서 돌려보내짐, 다시 냄(거짓 실패) = 그 가운데 돌려보낸 그 제출 ID가 뒤에 그대로 착지(hc-fill requeue — 레인 몫이 아니라 따로)\n" +
	"정의(건강) · 막힘: 도구 = 한 문(hc-lane watch)이 운영으로 보는 막힘(종류 칸·도구 이름 표), 레인 = 그 밖 — 둘의 합이 「레인 자리」의 막힘 n, 착지 100건당은 착지 수로 나눔\n" +
	"정의(건강) · 운영 막힘 → 풀림 = 열쇠 있는 운영 막힘(같은 이름·열쇠는 안 풀린 동안 한 번 — 풀린 뒤 다시 막히면 새 막힘)부터 한 문의 풀림(갈래 표의 그 종류 규칙 — 운영 막힘은 같은 이름의 같은 열쇠 또는 열쇠 + :up, 맨 앞 못 맡김은 그 레인 착지) 첫 사건까지 — 관측 마감까지 없으면 안 풀림\n" +
	"정의(건강) · 기계별 착지 = 작업(레인 터미널 실행)의 사건을 적은 기계마다 착지 수. --by project: 작업의 저장소 = 그 작업 사건의 13칸(없거나 둘이면 모름). --daily n: 그 기계 시간대로 하루씩\n"

func (r *stRes) healthLines(p func(string, ...any), m stLM, tool, lane int) {
	n := stGroupsN(r.lands)
	p("== 건강")
	p("%s", stRework(m))
	p("막힘: 도구 %d · 레인 %d · 착지 100건당 도구 %s · 레인 %s", tool, lane, stPer100(tool, n), stPer100(lane, n))
	p("운영 막힘 → 풀림: %s", r.opsRestore())
	p("%s", stMachLine(m.mach))
}

// stOncePct: 한 번에 착지 %(반올림), 모르면 -
func stOncePct(m stLM) string {
	n := m.rw[0] + m.rw[1] + m.rw[2]
	if n == 0 {
		return "-"
	}
	return fmt.Sprintf("%d%%", (m.rw[0]*200+n)/(2*n))
}

func stRework(m stLM) string {
	rq := ""
	if m.rwRequeue > 0 {
		rq = fmt.Sprintf(" · 다시 냄(거짓 실패) %d", m.rwRequeue)
	}
	return fmt.Sprintf("한 번에 착지: %d/%d (%s) · 완료 2번 %d · 3번 이상 %d · 병합기 돌려보냄 겪음 %d%s%s",
		m.rw[0], m.rw[0]+m.rw[1]+m.rw[2], stOncePct(m), m.rw[1], m.rw[2], m.rwBounce, rq, stUnk(stOrder, m.rwUnk))
}

func stPer100(c, n int) string {
	if n == 0 {
		return "-"
	}
	return fmt.Sprintf("%.1f", float64(c)*100/float64(n))
}

// gev: 한 문(gate.go)이 읽는 사건 꼴 — 종류 칸은 isOps로 읽은 그대로(14칸)
func (x stEv) gev() events.Event {
	k := events.KindLane
	if x.ops {
		k = events.KindOps
	}
	return events.Event{Time: x.t, Term: x.term, Lane: x.lane, State: x.st, SHA: x.sha, Msg: x.msg, Run: x.run, Key: x.key, Kind: k, N: 14}
}

// opsRestore: 운영 막힘 → 풀림 — 풀림 짝은 한 문의 판정 그대로: 갈래 표에서 그 막힘의 종류(classify)가 가진 풀림 규칙. 운영 막힘은
// opsKeyDone(열쇠 + :up), 병합기 「맨 앞 못 맡김」은 frontDone(그 맨 앞 레인의 착지 — ht-smalls-1201: 열쇠로만 봐 늘 안 풀림이었다).
// 풀림 규칙이 없는 종류(사람이 정한다 등)는 마감까지 안 풀림
func (r *stRes) opsRestore() string {
	var dl []int64
	open, nokey := 0, 0
	upAt := map[string]string{} // 이름·열쇠 → 센 막힘의 풀림 시각(「」 = 아직 안 풀림) — 그 풀림 뒤의 같은 열쇠 막힘은 새 막힘
	for i, x := range r.evs {
		if !x.ops || x.st != "막힘" || !r.in(x.t) {
			continue
		}
		if x.key == "-" {
			nokey++
			continue
		}
		k := x.lane + tab + x.key
		if u, ok := upAt[k]; ok && (u == "" || x.t <= u) {
			continue // 안 풀린 동안의 다시 보고
		}
		upAt[k] = ""
		xe := x.gev()
		done := classify(xe).done
		for _, y := range r.evs[i+1:] {
			if y.t >= r.until || done == nil {
				break
			}
			if done(xe, y.gev()) {
				t0, _ := stT(x.t)
				t1, _ := stT(y.t)
				dl, upAt[k] = append(dl, t1-t0), y.t
				break
			}
		}
		if upAt[k] == "" {
			open++
		}
	}
	return fmt.Sprintf("%s · 안 풀림 %d · 열쇠 없음 %d", stDur(dl), open, nokey)
}

// stMachLine: 많은 차례(같으면 이름), 모름은 끝
func stMachLine(c map[string]int) string {
	var ks []string
	for k := range c {
		if k != "모름" {
			ks = append(ks, k)
		}
	}
	sort.Slice(ks, func(i, j int) bool {
		if c[ks[i]] != c[ks[j]] {
			return c[ks[i]] > c[ks[j]]
		}
		return ks[i] < ks[j]
	})
	if c["모름"] > 0 {
		ks = append(ks, "모름")
	}
	parts := []string{}
	for _, k := range ks {
		parts = append(parts, fmt.Sprintf("%s %d", k, c[k]))
	}
	return "기계별 착지: " + orDefault(strings.Join(parts, " · "), "없음")
}

// projOf: 작업의 저장소(모르거나 둘이면 빈 값)
func (r *stRes) projOf(run string) string {
	if p := r.repo[run]; p != stRepoTwo {
		return p
	}
	return ""
}

// projLines: --by project — 프로젝트(저장소)마다 착지 절·한 번에 착지·기계별, 이름 순, 모름은 끝
func (r *stRes) projLines(p func(string, ...any)) {
	by := map[string][]stLand{}
	for _, ld := range r.lands {
		pr := r.projOf(ld.run)
		by[pr] = append(by[pr], ld)
	}
	var names []string
	for n := range by {
		if n != "" {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	if len(by[""]) > 0 {
		names = append(names, "")
	}
	for _, n := range names {
		p("== 프로젝트 %s", orDefault(n, "모름"))
		m := r.landStats(by[n])
		r.landLines(p, by[n], m, func(run string) bool { return r.projOf(run) == n })
		p("%s", stRework(m))
		p("%s", stMachLine(m.mach))
	}
}

// dailySince: 관측 마감이 든 날부터 n-1일 앞 그 시간대 0시(UTC 사건 시각 꼴). 마감이 0시 정각이면 그 앞날이 마지막 날
func dailySince(n int, until string, loc *time.Location) string {
	u, _ := stT(until)
	t := time.Unix(u-1, 0).In(loc)
	return utcAt(time.Date(t.Year(), t.Month(), t.Day()-(n-1), 0, 0, 0, 0, loc).Unix())
}

// stDailyLines: --daily n — 하루 한 줄(그 날로 기간을 잡아 다시 모은다)
func stDailyLines(p func(string, ...any), evl, jrl []string, until string, n int, loc *time.Location) {
	u, _ := stT(until)
	p("== 날짜별 (최근 %d일, 시간대 %s)", n, time.Unix(u, 0).In(loc).Format("-0700"))
	s0, _ := stT(dailySince(n, until, loc))
	d0 := time.Unix(s0, 0).In(loc)
	mins := func(xs []int64, q float64) string {
		if len(xs) == 0 {
			return "-"
		}
		sort.Slice(xs, func(i, j int) bool { return xs[i] < xs[j] })
		return fmt.Sprintf("%d분", (stQ(xs, q)+30)/60)
	}
	for i := 0; i < n; i++ {
		a := time.Date(d0.Year(), d0.Month(), d0.Day()+i, 0, 0, 0, 0, loc)
		end := utcAt(time.Date(d0.Year(), d0.Month(), d0.Day()+i+1, 0, 0, 0, 0, loc).Unix())
		if end > until {
			end = until
		}
		r := stCollect(evl, jrl, utcAt(a.Unix()), end)
		m := r.landStats(r.lands)
		nl := stGroupsN(r.lands)
		tool, _ := r.blocks()
		p("%s · 착지 %d · 완료→착지 중앙 %s · 제출→착지 중앙 %s · 상위 10%% %s · 한 번에 착지 %s · 도구 막힘/착지 100건 %s",
			a.Format("2006-01-02"), nl, mins(m.doneL, 0.5), mins(m.subL, 0.5), mins(m.subL, 0.9), stOncePct(m), stPer100(tool, nl))
	}
}
