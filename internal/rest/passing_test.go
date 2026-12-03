package rest

import (
	"os"
	"testing"
	"time"

	"herdr-tools/internal/upstream"
)

// 곧 풀리는 모름(Passing)은 까닭 글을 내는 자리에서 직접 만든 판정으로 본다 — 쓰는 쪽(hc-fill restSettle·hc-lane resting)이 다른 꾸러미의
// 글 머리를 따로 비교하지 않게(감사 atpg2s5 낮음 2). 읽기·묻기 실패와 판 실물 점검 전은 곧 풀림, 세션 자료 꼴·앱 모름·옛 판은 안 풀림
func TestPassingFromProducers(t *testing.T) {
	dirs(t)
	now := float64(time.Now().UnixMilli())
	of := func(pid float64, ps PS, h Held, st any) Verdict {
		return Of(map[string]any{"pid": pid, "status": st}, now, 3.6e7, ps, h)
	}
	claude := map[string]any{"app": "claude-code"}
	os.MkdirAll(SessDir, 0o755)
	os.Mkdir(SessDir+"/8.json", 0o755) // 읽으면 오류(디렉터리) — 못 읽음
	os.WriteFile(SessDir+"/9.json", []byte("{"), 0o644)
	os.WriteFile(SessDir+"/10.json", []byte(`{"sessionId":"../x"}`), 0o644)
	os.WriteFile(SessDir+"/11.json", []byte(`{"sessionId":"s11"}`), 0o644)
	os.MkdirAll(TaskRoot+"/-p/s11/tasks", 0o755)
	os.WriteFile(TaskRoot+"/-p/s11/tasks/b1.output", nil, 0o644)
	for _, c := range []struct {
		name string
		v    Verdict
		want bool
	}{
		{"묻기 실패(종료)", Parse("", 1), true},
		{"묻기 답 꼴 틀림", Parse("garbage", 0), true},
		{"묻기 답에 그 터미널 없음", ParseMany("", 0, []string{"t1", "t2"})["t2"], true},
		{"ps 실패", of(7, func() (string, bool) { return "", false }, nil, claude), true},
		{"세션 파일 못 읽음", of(8, noPS, nil, claude), true},
		{"배경 작업을 쥔 프로세스 못 읽음", of(11, noPS, nil, claude), true},
		{"hc-sweep --rest의 hc get 실패", Verdict{Sig: WhyHcGet}, true},
		{"판 실물 점검 전", Verdict{Sig: upstream.PendingWhy + "(…)"}, true},
		{"세션 파일 JSON 아님", of(9, noPS, nil, claude), false},
		{"세션 id 꼴", of(10, noPS, nil, claude), false},
		{"Claude인데 세션 자료 없음", of(12, noPS, nil, claude), false},
		{"앱 모름", of(12, noPS, nil, map[string]any{"state": "done"}), false},
		{"까닭 없음(답에 까닭 칸 빔)", Parse("REST\tunknown\t-\t-\tend", 0), false},
		{"모름이 아닌 판정", Verdict{State: Busy, Sig: WhyPS}, false},
	} {
		if c.v.State != Unknown && c.want {
			t.Errorf("%s: 모름이어야 %+v", c.name, c.v)
		}
		if got := c.v.Passing(); got != c.want {
			t.Errorf("%s: Passing %v, 바람 %v (%q)", c.name, got, c.want, c.v.Sig)
		}
	}
}
