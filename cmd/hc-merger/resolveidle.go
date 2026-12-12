package main

// 병합 쪽 충돌 풀이 병목 개선(ht-bottleneck-ux):
//   1. merger_resolve_hold(all 기본·conflict): 풀이 중 뒤 제출 미룸 범위 — all이면 풀이 제출이 고친 파일 전체를 미뤄
//      30~50분 풀고 돌아온 직후(4초 뒤) 다른 파일로 연쇄 재충돌하는 병목을 막는다.
//   2. merger_resolve_idle(분, 기본 5, 0 끔): 풀이·풀이 감사 터미널이 결과 파일 없이 쉼(idle·done)으로 머물면 절반 시각에
//      한 번 hc send로 깨우고, 문턱을 넘기면 1시간(merger_resolve_max)을 기다리지 않고 조기 포기한다. 터미널이 사라지거나
//      셸만 남았으면 60초 유예 뒤 조기 포기해 뒤쪽 미룸(resolvehold)까지 바로 푼다.
//   3. merger_resolve_audit(on 기본·off): off면 깨끗한 rebase 확인 뒤 audit-merge 에이전트 없이 바로 재제출(뒤 병합 검증이 확인).

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/gitx"
	"herdr-tools/internal/hcjson"
	"herdr-tools/internal/rest"
)

const resolveGoneGrace = 60 // 터미널 사라짐·셸만 남음 확인 뒤 조기 포기까지 유예(초)

// resolveHoldMode: 손잡이 resolve_hold — all(기본)·conflict
func (m *M) resolveHoldMode() string {
	v := m.knobStr("resolve_hold", "HC_LANE_MERGER_RESOLVE_HOLD")
	switch v {
	case "", "all":
		return "all"
	case "conflict":
		return "conflict"
	}
	fmt.Fprintf(os.Stderr, "hc-lane merger: 경고 — 손잡이 resolve_hold 는 all·conflict: %q — all 로\n", v)
	return "all"
}

// resolveAuditMode: 손잡이 resolve_audit — on(기본)·off
func (m *M) resolveAuditMode() string {
	v := m.knobStr("resolve_audit", "HC_LANE_MERGER_RESOLVE_AUDIT")
	switch v {
	case "", "on":
		return "on"
	case "off":
		return "off"
	}
	fmt.Fprintf(os.Stderr, "hc-lane merger: 경고 — 손잡이 resolve_audit 는 on·off: %q — on 으로\n", v)
	return "on"
}

// resolveIdle: 손잡이 resolve_idle(분, 기본 5, 0이면 끔)
func (m *M) resolveIdle() int {
	return intSetting("resolve_idle", m.knobStr("resolve_idle", "HC_LANE_MERGER_RESOLVE_IDLE"), 5, 0)
}

func resolvePhaseLabel(phase string) string {
	if phase == "audit" {
		return "풀이 감사"
	}
	return "풀이"
}

// rwatchGone: 터미널이 사라졌거나 셸만 남았음을 기록한다(조기 포기 유예 시계 시작)
func (m *M) rwatchGone(r *rstate) {
	removeQuiet(r.dir + "/idle")
	removeQuiet(r.dir + "/stuck")
	if m.resolveIdle() == 0 {
		return
	}
	gf := r.dir + "/gone"
	if f := strings.Fields(readS(gf)); len(f) == 2 && f[0] == r.addr {
		return
	}
	writeVia(gf, r.addr+" "+strconv.FormatInt(time.Now().Unix(), 10)+"\n") //nolint:errcheck
}

// rwatchIdle: 살아 있는 풀이·풀이 감사 터미널이 셸만 남았으면 조기 포기 시계를 켜고, 결과 없이 idle·done으로 쉬면 터미널당 한 번 깨우고 시계를 남긴다
func (m *M) rwatchIdle(r *rstate, t hcjson.Terminal) {
	// 셸만 남은 터미널은 status가 빈 값이라 idle·done 검사보다 먼저 본다(빈 status에서 조기 포기 시계가 꺼지던 버그)
	if hcjson.SendBlocked(t, true, nil) != "" {
		m.rsee(r.dir, seenGone)
		m.rwatchGone(r)
		return
	}
	removeQuiet(r.dir + "/gone")
	if t.Status != "idle" && t.Status != "done" {
		removeQuiet(r.dir + "/idle")
		return
	}
	lim := m.resolveIdle()
	if lim == 0 {
		return
	}
	idlf, wokef := r.dir+"/idle", r.dir+"/woke"
	now := time.Now().Unix()
	f := strings.Fields(readS(idlf))
	if len(f) != 3 || f[0] != r.addr {
		writeVia(idlf, r.addr+" "+strconv.FormatInt(now, 10)+" 0\n") //nolint:errcheck
		return
	}
	since, err := strconv.ParseInt(f[1], 10, 64)
	if err != nil {
		return
	}
	wakeAfter := int64(lim) * 60 / 2
	if wakeAfter < 60 {
		wakeAfter = 60
	}
	// woke 파일은 단계 전환(rclearWatch) 때만 지운다 — 깨운 뒤 working→idle로 되돌아와도 같은 터미널을 끝없이 다시 깨우지 않게
	if f[2] == "0" && strings.TrimSpace(readS(wokef)) != r.addr && now-since >= wakeAfter {
		msg := fmt.Sprintf("hc-merger: 충돌 풀이 결과 파일(%s/result)이 아직 없다 — rebase를 마쳤으면 printf '풀림\\n' >%s/result, 못 풀면 printf '못 풂 — <까닭>\\n' >%s/result 를 실행하라", r.dir, r.dir, r.dir)
		if r.phase == "audit" {
			msg = fmt.Sprintf("hc-merger: 풀이 감사 판정 파일(%s/audit)이 아직 없다 — 지금 바로 printf '감사 완료 %s 높음 n·중간 n·낮음 n\\n' >%s/audit 를 실행하라", r.dir, r.aid, r.dir)
		}
		if _, rc, e := hcRun(hcLook, "send", r.addr, msg); rc != 0 && rc != 142 {
			// 안 닿음 — 깨웠다고 적지 않고 다음 바퀴에 다시(2026-12-12 ht-audit-fix-1212 M4). 상한 넘김(142)은 닿았을 수 있어 깨운 것으로 친다
			fmt.Fprintf(os.Stderr, "hc-lane merger: %s 터미널 %s 깨우기 실패(종료 %d): %s — 다음 바퀴에 다시\n", resolvePhaseLabel(r.phase), r.addr, rc, strings.TrimSpace(e))
			return
		}
		fmt.Printf("hc-lane merger: %s 터미널 %s 결과 파일 없음 — 한 번 깨움\n", resolvePhaseLabel(r.phase), r.addr)
		writeVia(wokef, r.addr+"\n")           //nolint:errcheck
		writeVia(idlf, r.addr+" "+f[1]+" 1\n") //nolint:errcheck
	}
}

// ridleGiveUp: 결과 파일이 없을 때 조기 포기할 까닭을 돌려준다(아니면 빈 글)
func (m *M) ridleGiveUp(r *rstate) string {
	lim := m.resolveIdle()
	if lim == 0 || r.addr == "" || r.addr[0] == '-' {
		return ""
	}
	now := time.Now().Unix()
	if f := strings.Fields(readS(r.dir + "/gone")); len(f) == 2 && f[0] == r.addr {
		if since, err := strconv.ParseInt(f[1], 10, 64); err == nil && now-since >= resolveGoneGrace {
			return fmt.Sprintf("%s 에이전트(%s)가 결과 없이 종료됨", resolvePhaseLabel(r.phase), r.addr)
		}
	}
	if f := strings.Fields(readS(r.dir + "/idle")); len(f) == 3 && f[0] == r.addr {
		if since, err := strconv.ParseInt(f[1], 10, 64); err == nil && now-since >= int64(lim)*60 {
			// 상태 idle·done은 턴 끝일 뿐 — 닫기(반송) 전에 쉼 한 문(rest.Ask, ht-rest-one-gate). 안에서 일이 돌거나 곧 풀리는 모름이면
			// 포기하지 않고 쉼 시계를 다시 센다(끝 상한은 merger_resolve_max). 쉼·안 풀리는 모름은 지금처럼(2026-12-12 ht-audit-fix-1212 M1)
			if v := rest.Ask(resolveRestRun, r.addr, m.mme); v.State == rest.Busy || v.Passing() {
				fmt.Printf("hc-lane merger: %s 터미널 %s 쉼 문턱을 넘겼지만 조기 포기하지 않는다 — %s\n", resolvePhaseLabel(r.phase), r.addr, rest.Why(v))
				writeVia(r.dir+"/idle", r.addr+" "+strconv.FormatInt(now, 10)+" "+f[2]+"\n") //nolint:errcheck // 못 쓰면 다음 바퀴에 다시 묻는다
				return ""
			}
			return fmt.Sprintf("%s 에이전트(%s)가 결과 파일 없이 %d분째 쉼(손잡이 merger_resolve_idle)", resolvePhaseLabel(r.phase), r.addr, (now-since)/60)
		}
	}
	return ""
}

// resolveRestRun: rest.Ask의 실행기 — 이 기계 hc-sweep --rest(다른 기계면 hc exec, 상한은 AskMax보다 30초 길게). 못 띄움·시간 넘김은 모름
func resolveRestRun(a []string) (string, int) {
	o, rc, _ := boundedRun(rest.AskMax+30*time.Second, a[0], nil, a[1:]...)
	return o, rc
}

// rclearWatch: 단계 전환(resolve → audit·resubmit) 때 앞 단계의 감시 파일을 비운다
func rclearWatch(dir string) {
	for _, f := range []string{"idle", "woke", "gone", "stuck", "trusted", "screen"} {
		removeQuiet(dir + "/" + f)
	}
}

// keepMerges: 풀이 rebase(conflictTake)의 병합 모양 인자 — 제출(B..s)에 병합 커밋이 있으면(모르면 지키는 쪽) --rebase-merges로 그대로,
// 없으면 --no-rebase-merges(지금처럼 한 줄)
func keepMerges(B, s string) string {
	if mg, rc := out("rev-list", "--merges", B+".."+s); rc != 0 || mg != "" {
		return "--rebase-merges"
	}
	return "--no-rebase-merges"
}

// rscreenIdle: status를 알리지 않는 터미널의 화면(hc read)이 지난 바퀴와 같으면 "idle", 움직였거나 처음·못 읽음·빈 화면이면 ""
// (<상태 폴더>/screen에 「주소 화면 해시」)
func (m *M) rscreenIdle(r *rstate) string {
	scr, rc, _ := hcRun(hcLook, "read", r.addr)
	if rc != 0 || strings.TrimSpace(scr) == "" {
		return ""
	}
	h := sha256.Sum256([]byte(scr))
	cur := r.addr + " " + hex.EncodeToString(h[:])
	if strings.TrimSpace(readS(r.dir+"/screen")) == cur {
		return "idle"
	}
	writeVia(r.dir+"/screen", cur+"\n") //nolint:errcheck // 못 쓰면 다음 바퀴에 움직임으로 본다
	return ""
}

// rebasing: 그 작업 트리에 멈춘 rebase가 있나(못 보면 있음으로)
func (m *M) rebasing(wt string) bool {
	for _, s := range []string{"rebase-merge", "rebase-apply"} {
		p, rc := gitx.Out(wt, nil, "rev-parse", "--git-path", s)
		if rc != 0 {
			return true
		}
		if !filepath.IsAbs(p) {
			p = wt + "/" + p
		}
		if fileExists(p) {
			return true
		}
	}
	return false
}

// ownerEvent: 그 제출 주인 지휘에 사건(--name merger, 결과 열쇠) — 못 적어도 경고만
func (m *M) ownerEvent(mt meta, st, key, msg string) {
	owner := mt.owner
	if owner == "" {
		owner = "*"
	}
	args := []string{"report", st, "-", msg, "--name", "merger", "--key", key}
	if mt.owner != "" {
		args = append(args, "--to", mt.owner)
	}
	if _, rc, e := boundedRun(reportMax, gSelf, []string{"HC_LANE_OWNER=" + owner, "HC_LANE_OWNER_RUN=" + mt.ownerRun}, args...); rc != 0 {
		fmt.Fprintf(os.Stderr, "hc-lane merger: 풀이 사건을 적지 못했다(종료 %d): %s\n", rc, strings.TrimSpace(e))
	}
}
