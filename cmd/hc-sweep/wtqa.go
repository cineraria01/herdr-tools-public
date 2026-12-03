package main

// 작업 트리 거두기 전 .qa NAS 보관(ht-wt-qa-archive, 2026-12-03 사용자 「거두기 전 NAS 보관을 도구에 (추천)」 — docs/hc-sweep/wt-reap.md
// 「보관 뒤 거둘 것」, 업계 방식 지우기 전 보관 archive-before-delete). 판정 셋째 갈래는 wtQA(거두기 판정 wtJudgeAll 안), 보관은 A 단계 한 길
// (nas.go archiveQA — 후보만 wtQACands가 더한다). 지우는 것은 지금처럼 거두기뿐이고, 보관이 .qa를 비운 다음 바퀴에 거둔다

import (
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

// wtQAScript: 작업 트리 맨 위($PWD)의 .qa 꼴 — 「qa <경로>」(어느 깊이든 .qa 폴더, .git 밖), 「ent <d|f|l> <이름>」(맨 위 .qa 바로 아래 하나 —
// 숨은 것 포함, 폴더 d·링크 l·그 밖 f). 확인 실패는 종료 2
const wtQAScript = `q=$(find . -path ./.git -prune -o -type d -name .qa -print) || exit 2
[ -z "$q" ] || printf '%s\n' "$q" | sed 's/^/qa /'
for e in .qa/* .qa/.[!.]* .qa/..?*; do
  [ -e "$e" ] || [ -L "$e" ] || continue
  if [ -L "$e" ]; then k=l; elif [ -d "$e" ]; then k=d; else k=f; fi
  printf 'ent %s %s\n' "$k" "${e#.qa/}"
done
exit 0`

// wtQA: keepScript가 「보관물 .qa 있음」인 작업 트리 — A가 다 옮길 수 있는 꼴(맨 위 .qa 하나·바로 아래가 모두 숨지 않은 폴더·.qa 안 추적 파일 없음·
// NAS 보관 대상 저장소)이면 t.qa(그 폴더들 — 빈 .qa면 비어 깨끗), 아니면 t.dirty(「보관물 .qa 있음 — <까닭>」). .qa 밖 변경은 wtFacts의 status가 본다.
// 모르면 까닭
func wtQA(t *wtTree, e wtEnv, r runner) string {
	res := hcExec(r, t.top, 60, "sh", "-c", wtQAScript)
	if res.err != nil || res.rc != 0 {
		return ".qa 꼴을 모름"
	}
	no := func(why string) string { t.dirty = "보관물 .qa 있음 — " + why; return "" }
	var dirs []string
	for _, l := range strings.Split(strings.TrimSpace(res.out), "\n") {
		k, v, _ := strings.Cut(l, " ")
		switch {
		case k == "qa" && v == "./.qa":
		case k == "qa":
			return no("깊은 자리 " + v + "(A는 맨 위 .qa만 옮긴다)")
		case k == "ent" && strings.HasPrefix(v, "d ") && !strings.HasPrefix(v, "d ."):
			dirs = append(dirs, v[2:])
		case k == "ent" && len(v) > 2:
			return no(".qa 바로 아래 폴더 아닌 것·숨은 것 " + v[2:] + "(A가 안 옮긴다)")
		default:
			return no(".qa 꼴이 틀림")
		}
	}
	if len(dirs) == 0 {
		return ""
	}
	if !e.qaRepos[filepath.Base(t.repo)] {
		return no("NAS 보관 대상 아닌 저장소(nas_qa_repos·nas_remote·nas_share)")
	}
	switch ls := hcGit(r, t.top, 60, "ls-files", "-z", "--", ".qa"); {
	case ls.err != nil || ls.rc != 0:
		return ".qa 추적 파일을 모름(git ls-files)"
	case ls.out != "":
		return no(".qa 안 추적 파일(보관하면 추적 파일이 지워진다)")
	}
	t.qa = dirs
	return ""
}

// wtQALater: 보관 뒤 거둘 것 — 지우지도 알리지도 않는다(git worktree remove는 무시된 .qa를 지운다 — 보관이 먼저). 같은 작업 트리·HEAD에 하루 한 번
func wtQALater(e wtEnv, t wtTree, how string) string {
	head := "작업 트리 보관 뒤 거둘 것"
	if e.mode != "on" {
		head += "(봄)"
	}
	what := t.top + " (" + dash(t.branch) + " " + t.head[:12] + ", 원격에 듦: " + how + ") — .qa 폴더 " + strconv.Itoa(len(t.qa)) +
		"개를 NAS 보관(hc-sweep --nas) 뒤 거둠"
	if !wtNote(e, t, head, what) {
		return ""
	}
	return head + ": " + what
}

// wtAct: 주인 없는 작업 트리 하나의 판정(wtJudgeAll) — 거둘 것(how — t.qa가 있으면 보관 뒤 거둘 것) 또는 못 거둠(why)
type wtAct struct {
	t        wtTree
	how, why string
}

// wtEnvOf:손잡이·설정으로 만든 한 바퀴 입력(쓸기 바퀴 wtReapRun과 NAS 단계 A의 작업 트리 후보가 같은 것). 끔·Windows면 mode off(판정도 안 함 —
// Windows 호스트는 레인 작업 트리가 없다), 설정을 못 읽으면 까닭
func wtEnvOf(r runner, kv map[string]string) (wtEnv, string) {
	e := wtEnv{mode: knobVal(kv, "sweep_wt_reap"), age: knobMinutes(kv, "sweep_wt_reap_age"), home: home,
		keepFile: filepath.Join(tasksDir, "keep"), queueFile: fillQueue(), machine: sweepMachine()}
	if e.mode == "off" || runtime.GOOS == "windows" {
		e.mode = "off"
		return e, ""
	}
	suffix, ok := conf("sweep.wt_suffix", ".wt")
	if !ok || suffix == "" || strings.Contains(suffix, "/") {
		return e, "설정 sweep.wt_suffix를 못 읽음"
	}
	e.suffix, e.qaRepos = suffix, wtQARepos(kv)
	lane := filepath.Join(binDir, "hc-lane")
	e.report = func(msg, key string) bool { return laneReport(r, lane, "hc-wt-unreaped", msg, key) } // 운영 사건 표 events.OpsWtUnreaped
	return e, ""
}

// wtQARepos:작업 트리 .qa를 보관할 저장소 이름 — NAS 원격·공유 폴더가 있을 때 nas_qa_repos − nas_archive_skip(A의 메인 폴더 대상과 같다)
func wtQARepos(kv map[string]string) map[string]bool {
	c := newNasCtx(false, nil, kv)
	if c.remote == "" || c.share == "" {
		return nil
	}
	m := map[string]bool{}
	for _, n := range c.repos {
		if !slices.Contains(c.skip, n) {
			m[n] = true
		}
	}
	return m
}

// wtQACands: A의 작업 트리 후보 — 거두기 판정(wtJudgeAll — 거두기와 같은 판정)이 「보관 뒤 거둘 것」인 작업 트리의 .qa 바로 아래 폴더 가운데
// 안쪽 가장 새 항목이 거두기 나이(sweep_wt_reap_age)를 넘은 것. 묶음 이름 <폴더>-<작업 트리 이름>(메인 폴더의 같은 날짜 묶음과 안 부딪힘),
// 안내 줄 자리는 메인 폴더 .qa(작업 트리는 곧 사라진다). 거두기 손잡이가 켬일 때만(봄은 아무것도 안 옮긴다), 판정에 모름이 있으면 하나도 없음
func (c *nasCtx) wtQACands() []qaCand {
	if c.wt == nil {
		e, why := wtEnvOf(c.r, c.vals)
		if why != "" {
			fmt.Println("NAS 보관: 작업 트리 건너뜀 —", why)
			return nil
		}
		c.wt = &e
	}
	if c.wt.mode != "on" || c.dry { // --dry-run 미리보기는 거두기 줄 「보관 뒤 거둘 것(봄)」이 보인다(판정을 두 번 돌리지 않는다)
		return nil
	}
	acts, _, _, _, why := wtJudgeAll(*c.wt, c.r)
	if why != "" {
		fmt.Println("NAS 보관: 작업 트리 건너뜀 — " + why + "(모름은 주인 있음)")
		return nil
	}
	cutoff := c.now.Add(-c.wt.age)
	var out []qaCand
	for _, a := range acts {
		if a.why != "" {
			continue
		}
		for _, d := range a.t.qa {
			dir := filepath.Join(a.t.top, ".qa", d)
			if size, aged, err := scan(dir, cutoff); err == nil && aged {
				out = append(out, qaCand{filepath.Base(a.t.repo), filepath.Join(a.t.repo, ".qa"), d + "-" + filepath.Base(a.t.top), dir, size})
			}
		}
	}
	return out
}
