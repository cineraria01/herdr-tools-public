package merger_test

// ht-land-fail-logs(2026-12-01 — 한 저장소 착지가 go-test 묶음 둘에서 실패했는데 병합기 로그에 실패 줄이 하나뿐이었고, 로그가 가리킨
// 검증 로그 폴더는 그 기계에서 못 찾았다): 병합기 직접 검증 착지가 여러 묶음에서 실패하면 —
//   - 병합기 로그의 「실패 줄」에 실패한 묶음마다 그 시험 줄이 [묶음 이름]과 함께 있다(통과한 작업 로그의 잡음 줄은 안 셈)
//   - 반송 글(막힘 사건)에 실패 줄 요약(묶음·시험 이름)이 붙는다
//   - 로그가 가리킨 검증 로그 폴더는 착지 작업 트리를 치운 뒤에도 그 기계에 남는다(로그만)

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// 작업·묶음 로그를 따로 남기는 저장소 꼴 검증 스크립트: 작업마다 <실행 폴더>/<이름>.log·<이름>.rc(「<종료> <초>」), go-test는 묶음 로그 go-test-s<N>.log를 따로 두고
// go-test.log에 모은다. 화면에는 실패 작업 로그의 끝 두 줄만(앞 묶음의 실패는 화면에 없다). 앞 작업 a-lint는 통과(rc 0)인데 로그에
// 실패 줄 꼴의 잡음이 많다
const landFailVerify = `#!/bin/bash
b=$(git rev-parse --abbrev-ref HEAD)
echo "verify $b" >>"$T/verify.log"
[ -e "$T/vq/$b" ] || exit 0
d=.qa/$(date +%F)/herdr-verify-$(date +%H%M%S)-$$; mkdir -p "$d"
i=0; while [ $i -lt 60 ]; do echo "✗ lint noise $i"; i=$((i+1)); done >"$d/a-lint.log"; echo "0 1" >"$d/a-lint.rc"
i=0; while [ $i -lt 50 ]; do echo "--- FAIL: TestOne$i (0.01s)"; i=$((i+1)); done >"$d/go-test-s1.log"
printf -- '--- FAIL: TestTwo (0.01s)\nFAIL\texample.com/two\t0.1s\n' >"$d/go-test-s2.log"
printf -- 'ok\texample.com/pass\t0.1s\n' >"$d/go-test-s4.log"
printf -- '--- FAIL: TestThree (0.02s)\nFAIL\texample.com/three\t0.1s\n' >"$d/go-test-s3.log"
cat "$d/go-test-s1.log" "$d/go-test-s2.log" "$d/go-test-s3.log" >"$d/go-test.log"; echo "1 3" >"$d/go-test.rc"
echo "✗ go-test 실패 (3초) — 나머지 0개 작업 멈춤"; tail -n 2 "$d/go-test.log"; exit 1
`

func TestMergerLandFailAllShards(t *testing.T) {
	m := newM(t)
	k, T, W := m.K, m.T, m.W
	write(t, filepath.Join(W, "seed/.claude/herdr-verify.sh"), landFailVerify)
	k.sh(filepath.Join(W, "seed"), `git add -A && git commit -qm vq && git push -q origin main`)
	m.on()
	m.lane("a", "l-q", "q.txt", "q")
	m.land("a", "l-q")
	touch(t, filepath.Join(T, "vq/l-q"))
	m.merge()
	ev := m.ev("l-q", "막힘")
	k.check("세 묶음 실패: 반송(막힘 사건 하나)", len(ev) == 1 && strings.Contains(m.failed(), "l-q"), m.dm())
	if len(ev) != 1 {
		return
	}
	lg := regexp.MustCompile(`, 로그 (\S+)`).FindStringSubmatch(ev[0])
	k.check("반송 글에 병합기 로그 경로", lg != nil, ev[0])
	if lg == nil {
		return
	}
	log := read(lg[1])
	_, block, _ := strings.Cut(log, "hc-lane land: 실패 줄(")
	k.check("병합기 로그의 실패 줄: 묶음 s1·s2·s3 모두 [묶음 이름]과 함께(화면에 없던 앞 묶음 포함)",
		hasLine(block, "[go-test-s1] --- FAIL: TestOne0 (0.01s)") && hasLine(block, "[go-test-s2] --- FAIL: TestTwo (0.01s)") &&
			hasLine(block, "[go-test-s3] --- FAIL: TestThree (0.02s)"), log)
	k.check("병합기 로그의 실패 줄: 통과한 작업(rc 0) 로그의 잡음은 안 셈", !strings.Contains(block, "lint noise"), block)
	k.check("반송 글에 실패 줄 요약 — 묶음과 시험 이름", strings.Contains(ev[0], "실패 줄 ") && strings.Contains(ev[0], "TestTwo") &&
		strings.Contains(ev[0], "TestThree") && strings.Contains(ev[0], "go-test-s2"), ev[0])
	dirs := regexp.MustCompile(`(?m)^hc-lane land: 검증 로그 폴더 (\S+)`).FindAllStringSubmatch(log, -1)
	k.check("병합기 로그가 검증 로그 폴더 하나를 가리킴", len(dirs) == 1, log)
	if len(dirs) != 1 {
		return
	}
	d := dirs[0][1]
	_, e1 := os.Stat(filepath.Join(d, "go-test-s1.log"))
	_, e2 := os.Stat(filepath.Join(d, "go-test-s3.log"))
	wts, _ := filepath.Glob(filepath.Join(W, "m/proj.merger-wt/c-*"))
	k.check("착지 작업 트리를 치운 뒤에도 그 검증 로그 폴더(묶음 로그)가 남음", e1 == nil && e2 == nil && len(wts) == 0,
		d, strings.Join(wts, " "))
	k.check("남긴 폴더는 상태 폴더 land-logs 아래(있는 정리 기한에 얹음)", strings.HasPrefix(d, filepath.Join(T, ".local/state/hc-lane/land-logs")+"/"), d)
	// 보고용 증거(go test -v): 병합기 로그의 실패 줄 묶음 · 반송 사건 한 줄 · 작업 트리를 치운 뒤 남은 폴더
	end := strings.Index(block, "hc-lane: land:")
	if end < 0 {
		end = len(block)
	}
	t.Logf("병합기 로그 %s 의 실패 줄 묶음:\nhc-lane land: 실패 줄(%s", lg[1], block[:end])
	t.Logf("반송 사건:\n%s", ev[0])
	var kept []string
	filepath.WalkDir(d, func(p string, e os.DirEntry, err error) error {
		if err == nil && !e.IsDir() {
			kept = append(kept, strings.TrimPrefix(p, d+"/"))
		}
		return nil
	})
	t.Logf("작업 트리(%s/m/proj.merger-wt/c-*) %d개 남음 · 남긴 폴더 %s:\n%s", W, len(wts), d, strings.Join(kept, "\n"))
}
