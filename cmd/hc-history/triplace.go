package main

// 분류 레인 자리 고르기(triage.go에서 줄 수 예산으로 뗌): 대기열의 기계 고르기(tier@·tier_busy·light_only@·seat_flex@)와 맞춘다.

import (
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"sort"
	"strconv"
	"time"

	"herdr-tools/internal/knob"
	"herdr-tools/internal/proc"
	"herdr-tools/internal/toolcfg"
)

// machRow: hc-fill machine --json 한 줄에서 쓰는 칸
type machRow struct {
	Machine string   `json:"machine"`
	Free    *int     `json:"free"`
	PerCore *float64 `json:"per_core"`
}

// triPlace: 분류 레인 자리 — 대기열의 기계 고르기를 따른다: 대기열이 지난 바퀴에 본 빈 자리(hc-fill machine --json의 free — 멈춤·지목만·
// 메모리 낮음·바쁨은 이미 0)가 있고 가벼운 일만(light_only@)이 아니며 그 프로젝트 저장소 줄이 있는 기계 가운데,
// 앞 등급 과부하(tier_busy — seat_flex@ 켜진 기계는 CPU 기준이라 제외)를 뒤로 미룬 뒤 등급(tier@ — 없으면 5) 작은 것,
// 같은 등급은 코어당 부하 낮은 것, 그다음 설정 차례. 없으면 ""
// shortcut: 지난 바퀴의 빈 자리라 같은 때 대기열이 그 자리를 채우면 한 자리 넘칠 수 있다 — 넘침이 잦으면 hc-fill에 「자리 하나 잡기」 명령을 둔다
func triPlace(project string, now time.Time) (string, string, error) {
	o, err := proc.OutputMax(exec.Command("hc-fill", "machine", "--json"), time.Minute)
	if err != nil {
		return "", "", fmt.Errorf("hc-fill machine --json: %w", err)
	}
	var rows []machRow
	if err := json.Unmarshal(o, &rows); err != nil {
		return "", "", fmt.Errorf("hc-fill machine --json 출력을 못 읽음: %w", err)
	}
	home := homeDir()
	tb := 1.0
	if v, _ := knob.Local(home, "tier_busy", io.Discard, now); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			tb = float64(n) / 100
		}
	}
	type cand struct {
		m, repo string
		tier    int
		per     float64
		hot     bool
	}
	var cs []cand
	for _, r := range rows {
		if r.Free == nil || *r.Free <= 0 || !idRe.MatchString(r.Machine) {
			continue
		}
		if v, _ := knob.Local(home, "light_only@"+r.Machine, io.Discard, now); v == "1" {
			continue
		}
		repo, err := toolcfg.RepoLine(toolcfg.Dir(), project, r.Machine)
		if err != nil {
			return "", "", err
		}
		if repo == "" {
			continue
		}
		c := cand{m: r.Machine, repo: repo, tier: 5, per: 1e9}
		if v, _ := knob.Local(home, "tier@"+r.Machine, io.Discard, now); v != "" {
			if n, err := strconv.Atoi(v); err == nil {
				c.tier = n
			}
		}
		if r.PerCore != nil {
			c.per = *r.PerCore
			if tb > 0 && c.per > tb {
				if v, _ := knob.Local(home, "seat_flex@"+r.Machine, io.Discard, now); v != "1" {
					c.hot = true
				}
			}
		}
		cs = append(cs, c)
	}
	sort.SliceStable(cs, func(i, j int) bool {
		if cs[i].hot != cs[j].hot {
			return !cs[i].hot
		}
		return cs[i].tier < cs[j].tier || cs[i].tier == cs[j].tier && cs[i].per < cs[j].per
	})
	if len(cs) == 0 {
		return "", "", nil
	}
	return cs[0].m, cs[0].repo, nil
}
