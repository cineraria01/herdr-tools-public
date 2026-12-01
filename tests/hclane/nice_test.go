package hclane_test

// 레인 우선순위(ht-lane-nice, 2026-11-30 — docs/hc-lane/launch.md 「낮은 우선순위로 띄우기」): 손잡이 lane_nice@<기계>(없으면 lane_nice)가
// 0보다 크면 hc-lane이 띄우는 레인·--read 감사·--revive 실행 명령 앞에 nice -n <값>(env 뒤, 작업 임시 폴더 감싸개 앞). 기본 0은 그대로

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

func init() { reg(131, "lane-nice", laneNice) }

func laneNice(k *K) {
	knobs := func(lines ...string) { // 손잡이 설정 파일(정해 둔 값 층) — 실제 손잡이 저장 파일은 건드리지 않는다
		write(k.t, filepath.Join(k.T, ".config/herdr-tools/knobs.tsv"), strings.Join(lines, "\n")+"\n")
	}
	// niced: env 뒤 「nice -n v」 다음이 감싸개(sh -c …) — 실행 명령 앞
	niced := func(v string) bool {
		n := k.line("nice")
		return n > 0 && k.pair("nice", "-n") && k.pair("-n", v) && k.pair(v, "sh") && k.line("LANE_REPO="+k.R) < n && n < k.line("claude")
	}

	k.mk("n0")
	k.run("--name", "nv-0", "--on", "w1", "--repo", k.R, "--", "claude", "-p", "일")
	lease := regexp.MustCompile(`HC_LANE_LEASE=[0-9a-f]+`) // 저장소마다 다른 값(경로·임대)만 가린다
	args := func() string {
		return lease.ReplaceAllString(strings.ReplaceAll(strings.Join(k.hclog(""), "\n"), k.D, "<저장소>"), "HC_LANE_LEASE=<임대>")
	}
	base := args()
	k.check("기본(손잡이 없음): nice를 붙이지 않는다", k.rc == 0 && !k.has("nice") && k.pair("exec", "claude"))
	knobs("lane_nice 0")
	k.mk("n0b")
	k.run("--name", "nv-0", "--on", "w1", "--repo", k.R, "--", "claude", "-p", "일")
	k.check("lane_nice 0: 조립한 hc run 인자가 손잡이 없을 때와 글자까지 같다", k.rc == 0 && args() == base)

	knobs("lane_nice@w1 10 # 시험")
	k.mk("n1")
	k.run("--name", "nv-1", "--on", "w1", "--repo", k.R, "--", "claude", "-p", "일")
	k.check("lane_nice@w1 10: w1 레인은 env 뒤 nice -n 10", k.rc == 0 && niced("10"))
	k.mk("n2")
	k.run("--name", "nv-2", "--on", "w2", "--repo", k.R, "--", "claude", "-p", "일")
	k.check("lane_nice@w1 10: 다른 기계(w2) 레인은 그대로", k.rc == 0 && !k.has("nice"))
	k.mk("n3")
	k.run("--read", "--name", "nv-a", "--on", "w1", "--repo", k.R, "--", "claude", "-p", "감사")
	k.check("lane_nice@w1 10: w1의 --read 감사도 nice -n 10", k.rc == 0 && niced("10"))
	k.mk("n3b") // 그 기계에서 nice를 못 찾음(Windows — sh가 없어 hc exec가 못 띄운 꼴): 이름이 아니라 확인 결과로 가린다
	k.runE([]string{"HC_FAKE_EXEC_FAIL=*command -v nice*"}, "--name", "nv-w", "--on", "w1", "--repo", k.R, "--", "claude", "-p", "일")
	k.check("nice가 없는 기계: 한 줄 알리고 nice 없이 띄운다", k.rc == 0 && !k.has("nice") && k.has("claude") && strings.Contains(k.errf(), "nice를 찾지 못해"))

	// 이 기계(--on 없음)는 hc-fill 설정 local 줄의 이름으로 찾는다(hostname과 다를 수 있다)
	write(k.t, filepath.Join(k.T, ".config/herdr-tools/hc-fill.tsv"), "# 주석\nlocal\there\n")
	knobs("lane_nice 7", "lane_nice@here 5")
	k.mk("n4")
	k.run("--name", "nv-4", "--repo", k.R, "--", "claude", "-p", "일")
	k.check("이 기계 레인: lane_nice@<local 이름>이 공통 lane_nice보다 앞선다(nice -n 5)", k.rc == 0 && niced("5"))
	k.mk("n5")
	k.run("--name", "nv-5", "--on", "w2", "--repo", k.R, "--", "claude", "-p", "일")
	k.check("기계 줄이 없는 기계는 공통 lane_nice(nice -n 7)", k.rc == 0 && niced("7"))
	// 제어 기계가 따로(local이 hc machine ls의 원격 — 재감사 3-가): 이 기계는 local이 아니라 toolcfg.Here(HC_LANE_MACHINE·Tailscale 이름)
	write(k.t, filepath.Join(k.T, ".config/herdr-tools/hc-fill.tsv"), "local\tw1\n")
	knobs("lane_nice@here 5", "lane_nice@w1 9")
	ms := `HC_FAKE_MACHINES={"machines":[{"name":"w1","state":"connected"},{"name":"w2","state":"connected"}]}`
	k.mk("n5b")
	k.runE([]string{ms, "HC_LANE_MACHINE=here"}, "--name", "nv-5b", "--repo", k.R, "--", "claude", "-p", "일")
	k.check("제어 기계가 따로: 이 기계 레인은 lane_nice@<이 기계>(nice -n 5) — 제어 기계 줄(9)이 아니다", k.rc == 0 && niced("5"))
	write(k.t, filepath.Join(k.T, ".config/herdr-tools/hc-fill.tsv"), "# 주석\nlocal\there\n")

	// 이어 띄우기(--revive)도 같은 조립 길
	k.mk("n6")
	knobs()
	bf := k.T + "/nv.md"
	write(k.t, bf, "# 시험 지시문\n")
	k.run("--brief", bf, "--name", "nv-r", "--repo", k.R, "--", "claude", "{brief} 를 읽어라")
	k.check("준비: 손잡이 없이 띄운 레인", k.rc == 0 && !k.has("nice"))
	knobs("lane_nice@here 3")
	os.Remove(k.HCLOG)
	k.run("--brief", bf, "--revive", "--name", "nv-r", "--repo", k.R, "--", "claude", "{brief} 를 읽어라")
	k.check("--revive도 nice -n 3", k.rc == 0 && niced("3"))

	// 범위 밖 값은 설정 파일 줄을 버린다(기본 0 — 붙이지 않음)
	knobs("lane_nice@w1 20", "lane_nice -1")
	k.mk("n7")
	k.run("--name", "nv-7", "--on", "w1", "--repo", k.R, "--", "claude", "-p", "일")
	k.check("범위 밖 값(20·-1)은 먹지 않는다", k.rc == 0 && !k.has("nice") && strings.Contains(k.errf(), "lane_nice"))
}
