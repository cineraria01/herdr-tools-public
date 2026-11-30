package main

// 낮은 우선순위로 띄우기(2026-11-30 ht-lane-nice, docs/hc-lane/launch.md 「낮은 우선순위로 띄우기」) — 업계 표준 프로세스 우선순위(nice):
// 레인 터미널을 nice -n <값>으로 띄우면 그 안의 빌드·시험이 모두 물려받는다. 차례는 launchMain(작업 임시 폴더 감싸개 바깥)

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"strings"
	"time"

	"herdr-tools/internal/knob"
	"herdr-tools/internal/toolcfg"
)

// niceWrap: 손잡이 lane_nice@<대상 기계>(없으면 lane_nice)가 0보다 크면 실행 명령 앞에 nice -n <값>. 대상 기계에 nice가 없으면
// (Windows — sh가 없다, 조회 실패) 한 줄 알리고 그대로
func niceWrap(rest []string) []string {
	m := on
	if m == "" {
		m = fillLocal()
	}
	v := laneNice(os.Getenv("HOME"), m)
	if v == "0" {
		return rest
	}
	if _, r := xoutQ("sh", "-c", "command -v nice"); r != 0 {
		errf("hc-lane: 알림 — 손잡이 lane_nice %s 이지만 %snice를 찾지 못해(종료 %d) 보통 우선순위로 띄운다\n", v, onOf(), r)
		return rest
	}
	return append([]string{"nice", "-n", v}, rest...)
}

// laneNice: 이 기계 손잡이(저장 파일 > 설정 파일 > 기본)로 기계 m의 nice 값 — 기계 줄 lane_nice@m이 있으면 그것, 없으면 공통 lane_nice.
// 값은 knob이 범위(0~19)를 본 것만 온다. 저장 파일이 깨졌거나 설정 파일 줄을 버리면 한 번 알리고 설정 파일·기본 값으로
func laneNice(home, m string) string {
	now := time.Now()
	var w io.Writer = os.Stderr // 알림은 처음 읽을 때 한 번만
	if m != "" {
		v, err := knob.Local(home, "lane_nice@"+m, w, now)
		if err != nil {
			errf("hc-lane: 알림 — 손잡이 lane_nice@%s 를 읽다 오류(설정 파일·기본 값으로): %v\n", m, err)
		}
		if v != "" { // 기계 줄은 기본이 없다 — 빈 값이면 공통으로
			return v
		}
		w = nil
	}
	v, err := knob.Local(home, "lane_nice", w, now)
	if err != nil && w != nil {
		errf("hc-lane: 알림 — 손잡이 lane_nice 를 읽다 오류(설정 파일·기본 값으로): %v\n", err)
	}
	return v
}

// fillLocal: 이 기계(--on 없이 띄우는 기계)의 이름 — 개인 설정 hc-fill.tsv의 첫 local 줄 값(hc-fill·herdr-sync와 같은 줄, hostname과
// 다를 수 있다). 파일·줄·값이 없으면 빈 값(기계 줄 없이 공통 lane_nice만)
func fillLocal() string {
	b, err := os.ReadFile(toolcfg.Dir() + "/hc-fill.tsv")
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			errf("hc-lane: 알림 — 이 기계 이름(hc-fill.tsv local 줄)을 못 읽어 기계 손잡이 없이: %v\n", err)
		}
		return ""
	}
	for _, l := range strings.Split(string(b), "\n") {
		if f := strings.Fields(l); len(f) > 0 && f[0] == "local" {
			if len(f) == 2 {
				return f[1]
			}
			return ""
		}
	}
	return ""
}
