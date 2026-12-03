package knob

// hc-lane이 읽는 손잡이는 모두 원격(Remote) — hc-lane은 knob.Local로 읽고, 저장 파일이 없는 기계(제어 기계를 넘긴 뒤의 지휘 기계)는
// sweep.knobs_repo 참조에 실린 Remote 손잡이만 읽는다. Remote가 아니면 제어 기계에서 knob set으로 바꾼 값이 그 기계 hc-lane에 안 먹는데
// knob ls에는 보인다(재감사 3-나: advise_wait·host_only). hc-lane 소스(시험 밖)에서 손잡이를 읽는 자리(knob.Local·e.knob·w.knobv·w.minutes와
// 그 이름을 담는 kn 변수)의 이름 글자(묶음 이름 「x@」 포함)를 모은다 — 새로 읽는 길을 만들면 이 꼴에도 더한다

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

var knobLit = regexp.MustCompile(`(?:\b(?:knob|knobv|minutes)\(|knob\.Local\([^,()]+,\s*|\bkn\s*:?=\s*)"([a-z][a-z0-9_]*@?)"`)

func TestHcLaneKnobsAreRemote(t *testing.T) {
	gs, err := filepath.Glob("../../cmd/hc-lane/*.go")
	if err != nil || len(gs) == 0 {
		t.Fatalf("hc-lane 소스를 못 찾음: %v", err)
	}
	seen, defs := map[string]string{}, map[string]Def{}
	for _, g := range gs {
		if strings.HasSuffix(g, "_test.go") {
			continue
		}
		b, err := os.ReadFile(g)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range knobLit.FindAllStringSubmatch(string(b), -1) {
			for _, d := range Defs {
				if d.Name == m[1] {
					seen[d.Name], defs[d.Name] = filepath.Base(g), d
				}
			}
		}
	}
	for _, must := range []string{"alert_coord", "coord_digest", "advise_wait", "host_only", "lane_nice"} {
		if seen[must] == "" {
			t.Errorf("hc-lane 소스에서 %s를 못 찾음 — 찾는 꼴이 깨졌다", must)
		}
	}
	var bad []string
	for n, g := range seen {
		if !defs[n].Remote {
			bad = append(bad, n+"("+g+")")
		}
	}
	sort.Strings(bad)
	if len(bad) > 0 {
		t.Errorf("hc-lane이 읽는데 Remote가 아닌 손잡이: %s — 등록 표(knob.go)에 Remote: true", strings.Join(bad, ", "))
	}
	for _, must := range []string{"tier@", "tier_busy", "light_only@", "seat_flex@"} {
		d, ok := Find(must + "box")
		if !strings.HasSuffix(must, "@") {
			d, ok = Find(must)
		}
		if !ok || !d.Remote {
			t.Errorf("원격 분류·배치가 읽는 손잡이 %s 는 Remote: true여야", must)
		}
	}
}
