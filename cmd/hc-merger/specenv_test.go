//go:build !windows

package main

// ht-spec-env-same(2026-12-02 — 12-01 밤부터 9시간 동안 끝까지 돈 한 저장소의 추측 검증이 모두 같은 시험에서 실패했고, 병합기가 그 뒤
// 돌린 직접 검증은 모두 통과했다. 추측 일꾼만 검증 스크립트에 LANE_REPO(그 기계 클론)를 줘, 그 값을 지우지 않는 저장소 시험이 진짜 클론을
// 읽었다): 추측 일꾼과 착지(병합기 기계·워커)가 검증에 주는 환경은 한 곳(verifyEnv)에서 짓는다 — 저장소 준비 값(LANE_*)은 준비 훅에만(prepEnv).

import (
	"os"
	"sort"
	"strings"
	"testing"

	"herdr-tools/internal/verified"
)

// envVerify: 받은 환경 이름을 $ENVDIR/<HC_LANE>에 적고, 저장소 준비 값이 있으면 실패하는 검증 스크립트(그 값을 지우지 않는 저장소 시험의 꼴).
// envSetup: 준비 훅 — 받은 LANE_REPO·LANE_BASE를 $ENVDIR/setup에 한 줄씩
const (
	envVerify = "#!/bin/bash\ncompgen -e | sort >\"$ENVDIR/$HC_LANE\"\n[ -z \"${LANE_REPO+x}\" ] && [ -z \"${LANE_BASE+x}\" ] && [ ! -e bad.txt ]\n"
	envSetup  = "#!/bin/bash\necho \"${LANE_REPO-없음} ${LANE_BASE-없음}\" >>\"$ENVDIR/setup\"\n"
)

var laneKeys = []string{"LANE_REPO", "LANE_BASE", "LANE_WORKTREE", "LANE_BRANCH"}

// laneEnvOf: 병합기가 뜬 환경의 레인 값 — inherit가 거짓이면 없음(운영의 병합기), 참이면 레인 터미널에서 뜬 것처럼 엉뚱한 값
func laneEnvOf(t *testing.T, inherit bool) {
	for _, k := range laneKeys {
		t.Setenv(k, "/엉뚱한/"+k)
		if !inherit {
			os.Unsetenv(k)
		}
	}
}

// envFx: specFx + 위 검증 스크립트·준비 훅, 가짜 착지는 검증 스크립트를 그대로 부른다(hc-lane land는 받은 환경을 검증에 물려준다)
func envFx(t *testing.T, s *sfx) string {
	dir := t.TempDir()
	t.Setenv("ENVDIR", dir)
	os.WriteFile(s.seed+"/.claude/herdr-verify.sh", []byte(envVerify), 0o777)
	os.WriteFile(s.seed+"/.claude/herdr-setup.sh", []byte(envSetup), 0o777)
	s.git(s.seed, "add", "-A")
	s.git(s.seed, "commit", "-qm", "env verify")
	s.git(s.seed, "push", "-q", "origin", "main")
	old, _ := os.ReadFile(gSelf)
	nw := strings.Replace(string(old), "[ ! -e bad.txt ] || exit 1", "bash .claude/herdr-verify.sh || exit 1", 1)
	if nw == string(old) {
		t.Fatal("가짜 착지의 검증 줄을 못 찾았다(fakeSpecLand가 바뀜)")
	}
	os.WriteFile(gSelf, []byte(nw), 0o777)
	return dir
}

func envKeys(t *testing.T, p string) map[string]bool {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("검증 스크립트가 돌지 않았다: %v", err)
	}
	m := map[string]bool{}
	for _, k := range strings.Fields(string(b)) {
		// 시험 틀만의 차이: verifyOn이 일꾼에만 기계 이름을 넣고(운영은 두 길 모두 그 기계 환경), 가짜 착지(sh)가 _를 내보낸다
		if k != "HC_LANE_MACHINE" && k != "_" {
			m[k] = true
		}
	}
	return m
}

func minus(a, b map[string]bool) string {
	var o []string
	for k := range a {
		if !b[k] {
			o = append(o, k)
		}
	}
	sort.Strings(o)
	return strings.Join(o, " ")
}

// 길마다 다른 이름(candidate.go verifyEnv 머리말) — 한쪽에만 값을 더하면 이 시험이 깨진다. 늘리려면 그 까닭을 verifyEnv 머리말에
const (
	specOnlyKeys = "HERDR_SPEC_VERIFY HERDR_VERIFIED_TREE HERDR_VERIFY_PARTS HERDR_VERIFY_SHARD"
	// 착지만: land의 인자 — land가 HERDR_MERGER·HERDR_LAND_PUSH_EXTRA·HERDR_SPEC_TREE는 지우고(cmd/hc-lane land.go), 통과 기록이 있으면
	// HERDR_VERIFIED_TREE를 둔다. HERDR_VERIFY_PARTS_FROM은 추측의 HERDR_VERIFY_PARTS와 짝
	landOnlyKeys = "HC_LANE_OWNER HC_LANE_OWNER_RUN HERDR_LAND_PATCHID HERDR_LAND_PUSH_EXTRA HERDR_LAND_SHA HERDR_LAND_VERDICT HERDR_MERGER " +
		"HERDR_SPEC_TREE HERDR_VERIFY_PARTS_FROM"
)

// ① 운영 장면: 병합기 환경에 레인 값 없음. A는 병합기 기계가 직접 검증해 착지, B 추측은 검증 기계에서 — 둘 다 통과(옛 판: 추측만 LANE_REPO로
// 실패 → spec-fail, 착지는 통과). 두 길의 검증 환경 이름은 정한 차이뿐이고, 준비 훅은 두 길 모두 LANE_REPO·LANE_BASE를 받는다.
// 같은 추측을 두 번(다시 맡김) 돌아도 같다
func TestSpecVerifyEnvSameAsLand(t *testing.T) {
	for _, inherit := range []bool{false, true} {
		name := map[bool]string{false: "레인 값 없음", true: "레인 터미널에서 뜬 병합기"}[inherit]
		t.Run(name, func(t *testing.T) {
			oldFront(t)
			laneEnvOf(t, inherit)
			s := specFx(t)
			dir := envFx(t, s)
			s.sub(1000000001, "a", false)
			s.sub(1000000002, "b", false)
			s.round(1)
			if got := strings.Join(s.lines(s.landlog), " "); got != "verify|a" || !s.onMain("a.txt") {
				t.Fatalf("A는 직접 검증해 착지: %q", got)
			}
			d := s.dispatched()
			if len(d) != 1 {
				t.Fatalf("B 띄움: %v", d)
			}
			for try := 1; try <= 2; try++ {
				if rc := s.verifyOn(d[0]); rc != 0 {
					t.Fatalf("일꾼 %d번째 종료 %d", try, rc)
				}
				if v, f := s.refs(verified.Prefix), s.refs(specFails); len(v) != 1 || len(f) != 0 {
					lg, _ := os.ReadFile(s.dir + "/v1.spec-wt/" + d[0][1][:8] + ".log")
					t.Fatalf("%d번째: 추측도 착지처럼 통과해야(기록 %v 실패 %v)\n%s", try, v, f, lg)
				}
			}
			sp, ld := envKeys(t, dir+"/spec-"+d[0][1][:8]), envKeys(t, dir+"/a")
			if got := minus(sp, ld); got != specOnlyKeys {
				t.Errorf("추측에만 있는 검증 환경: %q, 기대 %q", got, specOnlyKeys)
			}
			if got := minus(ld, sp); got != landOnlyKeys {
				t.Errorf("착지에만 있는 검증 환경: %q, 기대 %q", got, landOnlyKeys)
			}
			for _, k := range append(laneKeys, "HERDR_VERIFY_LOAD_MAX", "HC_LANE", "HERDR_LAND_PHASE") {
				lane := strings.HasPrefix(k, "LANE_")
				if sp[k] == lane || ld[k] == lane {
					t.Errorf("%s: 추측 %v 착지 %v — 레인 값은 둘 다 없고 나머지는 둘 다 있어야", k, sp[k], ld[k])
				}
			}
			// 준비 훅: 착지(병합기 기계 클론 — s.clone이 아니라 병합기 작업 트리의 클론)와 추측(v1 클론) 모두 그 클론·기본 브랜치
			st := strings.Split(strings.TrimSpace(func() string { b, _ := os.ReadFile(dir + "/setup"); return string(b) }()), "\n")
			if len(st) != 3 || !strings.HasSuffix(st[1], "/v1 main") || !strings.HasSuffix(st[2], "/v1 main") ||
				strings.Contains(st[0], "엉뚱한") || !strings.HasSuffix(st[0], " main") {
				t.Fatalf("준비 훅은 두 길 모두 LANE_REPO(그 클론)·LANE_BASE를: %q", st)
			}
		})
	}
}

// ② 워커 착지(--land-run)도 같은 한 곳 — 병합기가 레인 터미널에서 떠 레인 값을 물려받아도 검증에는 없고 관문 끔은 있다
func TestLandOnWorkerVerifyEnv(t *testing.T) {
	laneEnvOf(t, true)
	s, runs := landFx(t)
	dir := envFx(t, s)
	s.sub(1000000001, "a", false)
	s.round(1)
	if r := runs(); len(r) != 1 || r[0] != "v1" || !s.onMain("a.txt") {
		t.Fatalf("v1에서 착지(검증 통과): 실행 %v\n%s", r, jdump())
	}
	ld := envKeys(t, dir+"/a")
	for _, k := range laneKeys {
		if ld[k] {
			t.Errorf("워커 착지 검증에 %s", k)
		}
	}
	if !ld["HERDR_VERIFY_LOAD_MAX"] || !ld["HERDR_MERGER"] {
		t.Errorf("워커 착지 검증 환경: %v", ld)
	}
	if b, _ := os.ReadFile(dir + "/setup"); !strings.HasSuffix(strings.TrimSpace(string(b)), "/v1 main") {
		t.Fatalf("워커 준비 훅은 그 클론·기본 브랜치: %q", b)
	}
}
