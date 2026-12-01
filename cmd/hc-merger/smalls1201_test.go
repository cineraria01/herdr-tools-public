package main

// ht-smalls-1201 5(지휘 추가 13:5x): 「미리 검증한 판 그대로 착지」가 제출 전에 시작된 미리 검증(미리 줄 — 완료 보고 뒤 감사 동안)의
// 적중인지 제출 뒤 띄운 추측 검증의 통과인지 가르지 않아 미리 검증의 효과를 셀 수 없었다(12-01 이 글 63건 가운데 제출 전 시작 17건).
// 가름은 그 추측을 띄운 시각(specRow.at)과 착지 무리의 제출 시각(큐 이름 <UTC초>-<레인>)으로 — 띄운 때가 마지막 제출보다 앞이면 제출 전

import (
	"os"
	"path/filepath"
	"testing"

	"herdr-tools/internal/mergerstate"
)

// 워커 착지 중 기록(flight)도 추측을 띄운 시각을 싣는다 — 다음 바퀴 판정(flyTick)의 일지 글이 바퀴 안 착지와 같게. 옛 기록은 0(가름 없음)
func TestFlightCarriesSpecAt(t *testing.T) {
	f := &flight{cm: "0123456789abcdef", mach: "v1", t0: 10, path: "/p", lgf: "/l", why: "통과", vid: "0123abcd", vmach: "v2", vat: 1795999000}
	g, ok := parseFlight(f.text())
	if !ok || g.vat != 1795999000 || g.vid != "0123abcd" || g.vmach != "v2" {
		t.Fatalf("기록 왕복: %+v %v", g, ok)
	}
	old := "0123456789abcdef v1 10 0\n/p\n/l\n통과\n0123abcd\nv2\n"
	if g, ok := parseFlight(old); !ok || g.vat != 0 || g.vmach != "v2" {
		t.Errorf("옛 기록(띄운 시각 줄 없음): %+v %v", g, ok)
	}
}

func TestVtagPreBeforeAfterSubmit(t *testing.T) {
	d := t.TempDir()
	skip := "hc-lane land: 이 트리는 이미 검증 통과(x) — HERDR_VERIFIED_TREE를 검증에 넘긴다\n건너뜀 검증 — 이 트리(t)는 이미 통과(refs/herdr/verified)\n"
	narrow0 := "  기준: 추측 통과 트리 0123456789ab 이후 0개\n"
	b := []entry{{q: "refs/merge-queue/1796000000-l", s: "s1", l: "l"}}
	for _, c := range []struct {
		name, log string
		at        int64
		b         []entry
		want      string
	}{
		{"제출 전 미리 줄", skip, 1795999000, b, ", 미리 검증한 판 그대로 착지(제출 전 미리 검증 통과 0123abcd · v1)"},
		{"제출 뒤 추측", skip, 1796000060, b, ", 미리 검증한 판 그대로 착지(제출 뒤 추측 검증 통과 0123abcd · v1)"},
		{"착지 스크립트 0개 · 제출 전", narrow0, 1795999000, b, ", 미리 검증한 판 그대로 착지(제출 전 미리 검증 통과 0123abcd · v1 · 착지 스크립트 0개)"},
		// 묶음은 마지막 제출로 견준다(맨 앞 제출 뒤라도 마지막 구성원 제출 전이면 제출 전 — 맨 앞으로만 보면 제출 뒤)
		{"묶음은 마지막 제출로", skip, 1796000030, append(b, entry{q: "refs/merge-queue/1796000050-k", s: "s2", l: "k"}), ", 미리 검증한 판 그대로 착지(제출 전 미리 검증 통과 0123abcd · v1)"},
		{"띄운 시각 모름(옛 꼴)", skip, 0, b, ", 미리 검증한 판 그대로 착지(검증 통과 0123abcd · v1)"},
		{"제출 시각 모름(손 큐 이름)", skip, 1795999000, []entry{{q: "refs/merge-queue/hand", s: "s1", l: "l"}}, ", 미리 검증한 판 그대로 착지(검증 통과 0123abcd · v1)"},
	} {
		m := &M{vw: vwhy{why: "통과", id: "0123abcd", mach: "v1", at: c.at}, lgf: filepath.Join(d, "l.log"), b: c.b}
		if err := os.WriteFile(m.lgf, []byte(c.log), 0o666); err != nil {
			t.Fatal(err)
		}
		got := m.vtag()
		if got != c.want {
			t.Errorf("%s: %q, 바람 %q", c.name, got, c.want)
		}
		if !mergerstate.PreVerified(got) {
			t.Errorf("%s: 읽는 쪽(PreVerified)이 미리 검증 그대로로 못 읽음: %q", c.name, got)
		}
	}
}
