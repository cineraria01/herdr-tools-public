package util_test

// hc-sweep NAS 단계 배선(docs/hc-sweep/nas-lifecycle.md): 개인 설정 손잡이 파일(knobs.tsv)의 nas_* 값이 쓸기 바퀴까지 가는지 —
// 쓸기 바퀴는 A·C를 그 자리에서 하지 않고 곁의 hc-launchd-guard로 「hc-sweep --nas」를 터미널 hc-sweep-nas에 띄우기만(가짜 hc가 hc run을
// 적는다), --dry-run은 그 자리에서 올릴 것만 찍는다. hc-sweep --nas는 가짜 rclone이 실패하면(NAS 안 닿음) 아무것도 안 지우고
// sweep.nas_fail_alert번째에 사건 hc-nas-fail 한 번. 규칙 자체(대조·KEEP·예고·할당량·문서 참조)는 단위 시험 cmd/hc-sweep/nas*_test.go

import (
	"strings"
	"testing"
	"time"
)

func TestHcSweepNas(t *testing.T) { run1(t, testHcSweepNas) }

func testHcSweepNas(t *testing.T, T string, e Env) {
	SWEEP := tool(t, "hc-sweep")
	tool(t, "hc-launchd-guard") // 같은 폴더(운영 ~/.local/bin과 같은 꼴)
	var out string
	c := checker{t: t, out: &out}
	mkdirs(t, T+"/bin", T+"/home", T+"/cfg", T+"/tmp")
	script(t, T+"/bin/hc", T, "#!/bin/sh\n[ \"$1\" = ls ] && { echo '{\"terminals\": []}'; exit 0; }\n"+
		"[ \"$1\" = run ] && { echo \"$*\" >> @T@/hc-run; exit 1; }\nexit 1\n")
	script(t, T+"/bin/lsof", T, "#!/bin/sh\nprintf 'p%s\\nfcwd\\nn/\\n' \"$PPID\"\nexit 0\n")
	script(t, T+"/bin/rclone", T, "#!/bin/sh\necho \"$*\" >> @T@/rclone-args\necho 'CRITICAL: Failed to create file system' >&2\nexit 1\n")
	e = e.With("PATH="+T+"/bin:"+e["PATH"], "HOME="+T+"/home", "HERDR_TOOLS_CONFIG="+T+"/cfg", "TMPDIR="+T+"/tmp",
		"HC_LANE_MACHINE=m1", "HC_SWEEP_TAILSCALE=off")
	write(t, T+"/cfg/config", "sweep.disk_free_gb 0\nsweep.tmp_hours 0\n")
	write(t, T+"/cfg/knobs.tsv", "nas_remote\tfake\nnas_share\tshare\nnas_qa_repos\trepo\n")
	sweep := func(args ...string) { out, _ = run(T, e, SWEEP, append([]string{"--only-under", T}, args...)...) }
	D := T + "/home/work/repo/.qa/2026-01-01"
	write(t, D+"/a.log", "a")
	old := time.Now().Add(-30 * 24 * time.Hour).Format("200601021504.05")
	bash(t, T, e, `find "$1" -exec touch -h -t "$2" {} +`, D, old)

	sweep("--dry-run")
	c.ok("dry-run: 그 자리에서 올릴 것만 찍고 rclone·지킴이를 안 부름", strings.Contains(out, "NAS 보관 (할 것): "+D) &&
		strings.Contains(out, "fake:share/qa/repo/m1/2026-01-01.tar") && !exists(T+"/rclone-args") && !exists(T+"/hc-run") && exists(D))
	sweep()
	c.ok("쓸기 바퀴: rclone을 안 부르고 지킴이로 hc-sweep --nas를 띄우려 함",
		!exists(T+"/rclone-args") && exists(D) && grep(read(T+"/hc-run"), `--name hc-sweep-nas .*hc-sweep --nas$`))

	EV := T + "/home/.local/state/hc-lane/events.tsv"
	nas := func() { out, _ = run(T, e, SWEEP, "--nas") }
	for i := 0; i < 3; i++ {
		nas()
	}
	c.ok("--nas: NAS가 안 닿으면 로컬을 안 지움", exists(D) && strings.Contains(out, "NAS 보관: NAS가 안 닿음 — 아무것도 안 지움"))
	c.ok("가짜 rclone에 짧은 시간 제한", strings.Contains(read(T+"/rclone-args"), "--contimeout 10s --timeout 30s"))
	c.ok("세 번째에 hc-nas-fail 한 번", grepc(read(EV), "hc-nas-fail") == 1)
	nas()
	c.ok("같은 연속에는 다시 안 보냄", grepc(read(EV), "hc-nas-fail") == 1)

	// 손잡이가 없으면(기본 -) NAS 단계는 아무것도 안 함
	write(t, T+"/cfg/knobs.tsv", "")
	sweep("--dry-run")
	c.ok("nas_remote 없으면 끔", !strings.Contains(out, "NAS"))
	nas()
	c.ok("--nas도 꺼짐이라고만", strings.Contains(out, "NAS 단계: 꺼짐"))
}
