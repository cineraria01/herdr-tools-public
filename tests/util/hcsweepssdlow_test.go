package util_test

// SSD 낮음 처리(2026-11-30 ht-auto-handle, docs/hc-sweep/disk-sweep.md 「SSD 낮음」): 문턱은 손잡이 web_ssd_*(화면·attention과 같은 판정).
// 낮으면 있는 정리만 차례로 — 안 쓴 Go 캐시 → 밀린 임시 폴더(사람이 고른 종류 sweep.tmp_backlog_only만) → NAS 보관 한 번(그날 표식과 상관없이,
// NAS 손잡이가 켜진 기계만 — 가짜 hc가 지킴이의 hc run을 적는다). 정리 뒤에도 위험이면 hc-disk-low 한 번, 처리 한 줄 disk-act.
// 문턱 위·sweep.disk_free_gb 0이면 아무것도 안 함

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestHcSweepSSDLow(t *testing.T) { run1(t, testHcSweepSSDLow) }

func testHcSweepSSDLow(t *testing.T, T string, e Env) {
	SWEEP := tool(t, "hc-sweep")
	tool(t, "hc-launchd-guard") // 같은 폴더(운영 ~/.local/bin과 같은 꼴) — NAS 단계는 이 지킴이로 hc run
	var out string
	c := checker{t: t, out: &out}
	mkdirs(t, T+"/bin", T+"/home", T+"/cfg", T+"/tmp")
	script(t, T+"/bin/hc", T, "#!/bin/sh\n[ \"$1\" = ls ] && { echo '{\"terminals\": []}'; exit 0; }\n"+
		"[ \"$1\" = run ] && { echo \"$*\" >> @T@/hc-run; exit 1; }\nexit 1\n")
	script(t, T+"/bin/lsof", T, "#!/bin/sh\nprintf 'p%s\\nfcwd\\nn/\\n' \"$PPID\"\nexit 0\n")
	script(t, T+"/bin/rclone", T, "#!/bin/sh\necho \"$*\" >> @T@/rclone-args\nexit 1\n")
	G := T + "/gocache"
	e = e.With("PATH="+T+"/bin:"+e["PATH"], "HOME="+T+"/home", "HERDR_TOOLS_CONFIG="+T+"/cfg", "TMPDIR="+T+"/tmp", "GOCACHE="+G,
		"HC_LANE_MACHINE=m1", "HC_SWEEP_TAILSCALE=off")
	ST := T + "/home/.local/state/hc-sweep"
	EV := T + "/home/.local/state/hc-lane/events.tsv"
	ACT := ST + "/disk-act"
	sweep := func(args ...string) { out, _ = run(T, e, SWEEP, append([]string{"--only-under", T}, args...)...) }
	put := func(p string, h float64) {
		write(t, p, strings.Repeat("\x00", 4096))
		m := time.Now().Add(-time.Duration(h * float64(time.Hour)))
		os.Chtimes(p, m, m)
		os.Chtimes(strings.TrimSuffix(p, "/f"), m, m)
	}
	conf := func(extra ...string) {
		write(t, T+"/cfg/config", strings.Join(append([]string{"sweep.tmp_hours 0", "sweep.gocache_idle_hours 0",
			"sweep.tmp_backlog_only lane-cache-*"}, extra...), "\n")+"\n")
	}
	knobs := func(ls ...string) { write(t, T+"/cfg/knobs.tsv", strings.Join(ls, "\n")+"\n") }
	const low, nasOn = "web_ssd_crit_pct 100", "nas_remote fake\nnas_share share\nnas_qa_repos repo"
	const ok = "web_ssd_crit_pct 0\nweb_ssd_crit_gb 0\nweb_ssd_warn_pct 0"
	write(t, ST+"/nas-day", time.Now().Format("2006-01-02")+"\n") // 그날 A·C는 이미 끝남 — 보통 바퀴는 안 띄운다

	// 문턱 위: 아무것도 안 함
	put(G+"/00/old", 7)
	put(T+"/tmp/lane-cache-123/f", 30)
	put(T+"/tmp/other-old-9/f", 30)
	conf()
	knobs(ok, nasOn)
	sweep()
	c.ok("문턱 위: Go 캐시·임시·NAS·알림·처리 줄 모두 없음", exists(G+"/00/old") && exists(T+"/tmp/lane-cache-123") &&
		!exists(T+"/hc-run") && read(EV) == "" && !exists(ACT))

	// dry-run: 판정·할 것만
	knobs(low, nasOn)
	sweep("--dry-run")
	c.ok("dry-run: SSD 판정과 세 정리를 찍기만", exists(G+"/00/old") && exists(T+"/tmp/lane-cache-123") && !exists(ACT) &&
		ordered(out, "SSD 판정: 위험(", "Go 캐시 줄이기 (할 것)", "한 번 치우기(", "NAS 보관을 그날 표식과 상관없이 한 번 띄울 것", "SSD 처리 (할 것):"))

	// 문턱 아래: 세 정리 차례 → 정리 뒤에도 위험이면 알림 한 번·처리 줄 human
	sweep()
	c.ok("Go 캐시 → 밀린 임시(고른 종류만) → NAS 차례", !exists(G+"/00/old") && !exists(T+"/tmp/lane-cache-123") && exists(T+"/tmp/other-old-9") &&
		ordered(out, "Go 캐시 줄이기:", "한 번 치우기(", "디스크 부족 알림:", "NAS 단계"))
	c.ok("NAS는 그날 표식과 상관없이 지킴이로 한 번", grepc(read(T+"/hc-run"), "hc-sweep-nas") == 1)
	c.ok("정리 뒤에도 위험이면 hc-disk-low 한 번", grepc(read(EV), "hc-disk-low") == 1)
	act := read(ACT)
	c.ok("처리 줄: human·한 일 차례", ordered(act, " human 정리 뒤에도 여유 ", "사람이 정한다(hc-disk-low)", "Go 캐시 ", "밀린 임시 1개", "NAS 보관 한 번 띄움"))
	sweep()
	c.ok("같은 낮음에서 다시: 알림·NAS 되풀이 없음", grepc(read(EV), "hc-disk-low") == 1 && grepc(read(T+"/hc-run"), "hc-sweep-nas") == 1)

	// 회복: 처리 줄·NAS 표식을 지운다
	knobs(ok, nasOn)
	sweep()
	c.ok("낮지 않으면 처리 줄·NAS 표식 지움", !exists(ACT) && !exists(ST+"/disk-low-nas"))

	// NAS 손잡이 꺼짐: 낮아도 NAS는 안 부름, 주의(위험 아님)면 알림 없이 done
	put(G+"/01/old", 7)
	knobs("web_ssd_crit_pct 0", "web_ssd_crit_gb 0", "web_ssd_warn_pct 100")
	sweep()
	c.ok("NAS 꺼진 기계는 안 부름", grepc(read(T+"/hc-run"), "hc-sweep-nas") == 1 && !strings.Contains(read(ACT), "NAS"))
	c.ok("주의면 정리만, 알림 없음, 처리 줄 done", !exists(G+"/01/old") && grepc(read(EV), "hc-disk-low") == 1 && strings.Contains(read(ACT), " done Go 캐시 "))
	sweep()
	c.ok("지울 것 없는 다음 바퀴는 지난 처리 그대로", strings.Contains(read(ACT), " done Go 캐시 "))

	// 끔: sweep.disk_free_gb 0이면 위험이어도 아무것도 안 함(옛 키는 0만 먹는다)
	put(G+"/02/old", 7)
	conf("sweep.disk_free_gb 0")
	knobs(low, nasOn)
	os.Remove(ACT)
	sweep()
	c.ok("sweep.disk_free_gb 0이면 끔", exists(G+"/02/old") && !exists(ACT) && grepc(read(EV), "hc-disk-low") == 1)
}
