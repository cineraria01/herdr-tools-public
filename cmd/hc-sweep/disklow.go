package main

// SSD 낮음 처리(2026-11-30 ht-auto-handle, docs/hc-sweep/disk-sweep.md 「SSD 낮음」·docs/ops/auto-handle.md): 문턱은 손잡이 web_ssd_*(화면·attention과
// 같은 opsstate.SSDLevel). 낮으면 diskRun이 있는 정리만 차례로 — 안 쓴 Go 캐시(disk.go) → 밀린 임시 폴더(backlogRun, 사람이 고른 종류만) →
// NAS 보관 한 번(nasSweep force). 한 일은 <상태>/hc-sweep/disk-act 한 줄(「<초> <auto|done|human> <글>」)로 남기고, 대기열 기계의 기계 수치 조각이
// 그 줄을 읽어 상황판 처리 상태로 보인다. 낮지 않으면 그 줄을 지운다

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"herdr-tools/internal/atomic"
	"herdr-tools/internal/opsstate"
)

// lowBacklogHours: SSD 낮음 때 밀린 임시 폴더 한 번 치우기의 나이(시간) — 손으로 치울 때 docs/hc-sweep/job-tmp.md가 권하는 하루
const lowBacklogHours = 24

// diskTh: SSD 문턱 손잡이(이 쓸기의 kv — 원격 참조·손잡이 설정 파일·기본)
func diskTh(kv map[string]string) opsstate.AttnTh {
	return opsstate.AttnTh{SSDCritPct: knobInt(kv, "web_ssd_crit_pct"), SSDCritGB: knobInt(kv, "web_ssd_crit_gb"), SSDWarnPct: knobInt(kv, "web_ssd_warn_pct")}
}

// thNote: 위험 문턱 글(알림·dry-run)
func thNote(th opsstate.AttnTh) string {
	return fmt.Sprintf("위험 %d%% 또는 %dGB(web_ssd_crit_pct·web_ssd_crit_gb)", th.SSDCritPct, th.SSDCritGB)
}

func ssdNote(free, used float64, lv string, th opsstate.AttnTh) string {
	w := map[string]string{opsstate.LvCrit: "위험", opsstate.LvWarn: "주의", "": "낮지 않음"}[lv]
	p := 0.0
	if free+used > 0 {
		p = 100 * free / (free + used)
	}
	return fmt.Sprintf("%s(남음 %.1fGB %.0f%% · %s · 주의 %d%%)", w, free/gb, p, thNote(th), th.SSDWarnPct)
}

// tmpBacklogLow: 밀린 임시 폴더 한 번 치우기(backlogRun 그대로 — lsof·기록 파일·운영체제 것 빼기). 지울 종류는 사람이 dry-run으로 보고 정해 둔
// 설정 sweep.tmp_backlog_only(쉼표, 없으면 건너뜀 — 손으로 치울 때 --only가 꼭 있어야 하는 것과 같은 선). 레인 안(inJob)에서는 dry-run만.
// 지웠으면(dry면 지울 것이면) 한 마디, 아니면 빈 값
func tmpBacklogLow(dry bool, r runner) string {
	v, _ := conf("sweep.tmp_backlog_only", "")
	only := onlySet(v)
	if only == nil {
		if dry {
			fmt.Println("SSD 낮음: 밀린 임시 폴더는 건너뜀(sweep.tmp_backlog_only 없음 — 지울 종류는 사람이 hc-sweep --tmp-backlog 24 --dry-run으로 보고 정한다)")
		}
		return ""
	}
	if inJob() {
		dry = true
	}
	rc, n, total := backlogRun(lowBacklogHours, dry, only, r)
	if rc != 0 || n == 0 {
		return ""
	}
	word := "치움"
	if dry {
		word = "치울 것"
	}
	return fmt.Sprintf("밀린 임시 %d개 %s %s", n, human(total), word)
}

// nasLowDue: NAS 손잡이(nas_remote·nas_share·nas_qa_repos)가 켜진 기계이고 이번 낮음에 아직 안 띄웠으면 참 — 표식 <상태>/hc-sweep/disk-low-nas
// (낮지 않으면 diskAct가 지움 — 낮음 한 번에 한 번). dry는 표식을 안 쓴다
func nasLowDue(kv map[string]string, dry bool) bool {
	if len(knobList(kv, "nas_remote")) == 0 || len(knobList(kv, "nas_share")) == 0 || len(knobList(kv, "nas_qa_repos")) == 0 {
		return false
	}
	mark := filepath.Join(stateHome(), "hc-sweep", "disk-low-nas")
	if lexists(mark) {
		return false
	}
	if dry {
		fmt.Println("SSD 낮음: NAS 보관을 그날 표식과 상관없이 한 번 띄울 것")
		return true
	}
	if os.MkdirAll(filepath.Dir(mark), 0o755) != nil || atomic.WriteFile(mark, []byte(time.Now().Format(time.RFC3339)+"\n"), 0o644) != nil {
		fmt.Println("SSD 낮음: NAS 표식을 못 씀 — 다음 바퀴에 다시 띄울 수 있다:", mark)
	}
	return true
}

// diskAct: 처리 한 줄 — 낮지 않으면 지움, 정리 뒤에도 위험이면 human, NAS를 띄웠으면 auto, 지운 것이 있으면 done, 아무것도 못 했으면 지난 줄을
// 두고(없거나 human이었으면 「더 지울 것 없음」 done). dry는 찍기만
func diskAct(free, used float64, lv string, did []string, nas, dry bool) {
	p := filepath.Join(stateHome(), "hc-sweep", "disk-act")
	nasMark := filepath.Join(stateHome(), "hc-sweep", "disk-low-nas")
	if lv == "" {
		if !dry {
			os.Remove(p)
			os.Remove(nasMark)
		}
		return
	}
	st, what := opsstate.HDone, strings.Join(did, " · ")
	switch {
	case lv == opsstate.LvCrit:
		st, what = opsstate.HHuman, strings.TrimSuffix(fmt.Sprintf("정리 뒤에도 여유 %.1fGB — 사람이 정한다(hc-disk-low) · %s", free/gb, what), " · ")
	case nas:
		st = opsstate.HAuto
	case what == "":
		if b, err := os.ReadFile(p); err == nil && opsstate.SweepAct(string(b)).State == opsstate.HDone {
			return // 지난 처리를 그대로 보인다
		}
		what = "자동 정리 — 더 지울 것 없음"
	}
	line := fmt.Sprintf("%d %s %s", time.Now().Unix(), st, strings.NewReplacer("\t", " ", "\n", " ").Replace(what))
	if dry {
		fmt.Println("SSD 처리 (할 것):", line)
		return
	}
	if os.MkdirAll(filepath.Dir(p), 0o755) != nil || atomic.WriteFile(p, []byte(line+"\n"), 0o644) != nil {
		fmt.Println("SSD 처리 한 줄을 못 씀:", p)
	}
}
