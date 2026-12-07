package main

// 밀린 기계 자동 배포 복구(2026-12-06 사용자 「커밋 배포 부분도 자동 처리 되어야 할듯」):
// 손잡이 deploy_auto_catchup=1 이고 설정에 herdr-sync를 부르는 on-land 줄이 있을 때,
// 배포 보류(deployHold: 진행 중인 herdr-sync·대기 중 on-land deploy·deploy_grace 유예)가 없는데도
// 배포 기록상 origin/main보다 밀린 기계가 남아 있으면 그 on-land 배포 명령을 자동으로 한 번 다시 돌린다.
// 파일 충돌·연결 실패가 반복되지 않도록 기계별 15분 쿨다운(DATA/deploy-auto.tsv)을 둔다.

import (
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/opsstate"
)

var (
	deployAutoCooldown = 15 * time.Minute
	deployAutoRun      = deployAutoTrigger
)

func deployAutoFile() string { return DATA + "/deploy-auto.tsv" }

func deployAutoEnabled() bool {
	return conf("deploy_auto_catchup") == "1"
}

func deployOnlandName() string {
	for _, l := range confLines {
		if f := fields(l); len(f) >= 4 && f[0] == "on-land" && strings.Contains(restAfter(l, 3), "herdr-sync") {
			return f[1]
		}
	}
	return ""
}

func deployAutoTick(now time.Time) {
	if dry || !deployAutoEnabled() {
		return
	}
	name := deployOnlandName()
	if name == "" {
		return
	}
	var st opsstate.State
	if src := stateDeploy(&st, now); src.Why != "" {
		return
	}
	if deployHoldIf(st.Deploy, now) != "" {
		return
	}
	// 지금 닿는(이 기계·연결 목록) 배포 대상(마지막 결과가 건너뜀이 아님)만 — 꺼진 기계·대상에서 뺀 기계의 밀림은 다시 돌려도 안 풀린다
	var behind []string
	var skip map[string]bool
	for _, d := range st.Deploy {
		if d.Behind == nil || *d.Behind <= 0 || d.Machine == "" || d.Machine != LOCAL && !connHas(d.Machine) {
			continue
		}
		if skip == nil {
			ls, _ := deployLog()
			skip = deployLastSkip(ls)
		}
		if !skip[d.Machine] {
			behind = append(behind, d.Machine)
		}
	}
	if len(behind) == 0 {
		_ = os.Remove(deployAutoFile())
		return
	}
	sort.Strings(behind)
	last := map[string]int64{}
	for _, r := range readRows(deployAutoFile()) {
		if r.F(kvKey) != "" {
			if n, err := strconv.ParseInt(r.F(kvVal), 10, 64); err == nil {
				last[r.F(kvKey)] = n
			}
		}
	}
	nowS := now.Unix()
	cd := int64(deployAutoCooldown.Seconds())
	var pick []string
	for _, m := range behind {
		if nowS-last[m] >= cd {
			pick = append(pick, m)
			last[m] = nowS
		}
	}
	if len(pick) == 0 {
		return
	}
	var rows []Row
	for _, m := range behind {
		if last[m] > 0 {
			rows = append(rows, Row{m, strconv.FormatInt(last[m], 10)})
		}
	}
	if err := writeAtomic(deployAutoFile(), rowsText(rows)); err != nil {
		fmt.Fprintf(os.Stderr, "hc-fill: 자동 배포 기록 쓰기 실패: %v\n", err)
		return
	}
	if err := deployAutoRun(name, pick, now); err != nil {
		fmt.Fprintf(os.Stderr, "hc-fill: 자동 배포 복구 시작 실패(%s): %v\n", strings.Join(pick, " "), err)
		return
	}
	say("자동 배포 복구: on-land %s 실행 (밀린 기계: %s)", name, strings.Join(pick, " "))
}

// deployLastSkip: 배포 기록에서 마지막 결과가 건너뜀인 기계(지금 배포 대상이 아님 — sh 없음·OS 다름·대상에서 뺌)
func deployLastSkip(ls []string) map[string]bool {
	o := map[string]bool{}
	for _, l := range ls {
		f := strings.Split(l, "\t")
		if len(f) < 8 {
			continue
		}
		for _, mr := range strings.Fields(f[7]) {
			if m, r, ok := strings.Cut(mr, "="); ok {
				o[deployMachine(m)] = r == "건너뜀"
			}
		}
	}
	return o
}

func deployAutoTrigger(name string, _ []string, _ time.Time) error {
	if err := onlandPend(name, "deploy-auto", "-", "-"); err != nil {
		return err
	}
	onlandSpawn(name)
	return nil
}
