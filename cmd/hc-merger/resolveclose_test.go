//go:build !windows

package main

// ht-reland-quiet 가: 병합 쪽 풀이가 끝나면 그 풀이 터미널을 받은 주소로 닫는다 — 같은 제출이 다시 충돌해도 둘째 풀이가 뜬다(옛 판은
// 앞 풀이 터미널이 살아 있어 「name_taken」으로 포기·반송했다). 가짜 hc(get <이름>·kill)와 끝난 뒤에도 살아 있는 가짜 에이전트로.
// rounds()는 바퀴마다 새 M이라 「병합기가 풀이 도중 다시 떠도」(상태 기록·장부를 파일에서 읽음)는 모든 시험이 이미 밟는다.

import (
	"os"
	"strings"
	"testing"
)

// untilResolved: 풀이를 큐에 다시 넣은 바퀴까지 돌린다(일지 「풀이 넣음」) — 그 뒤 main을 또 옮기면 같은 제출이 다시 충돌한다
func (r *rfx) untilResolved(t *testing.T) {
	t.Helper()
	for i := 0; i < 6; i++ {
		r.rounds(1)
		if strings.Contains(r.journal(), "\t"+jResolved+"\t") {
			return
		}
	}
	t.Fatalf("풀이를 다시 넣지 못함:\n%s\n%s", r.journal(), r.evs())
}

func (r *rfx) launchedN(name string) int {
	n := 0
	for _, l := range strings.Split(r.launched(), "\n") {
		if l == name {
			n++
		}
	}
	return n
}

// 풀이 끝(다시 넣음) → 풀이·풀이 감사 터미널을 받은 주소로 닫는다, 장부도 비운다
func TestResolveCloseOnEnd(t *testing.T) {
	r, _ := resolveFx(t, "ok", "pass")
	r.untilResolved(t)
	for _, a := range []string{"kill box:t-merge-cx", "kill box:t-audit-merge-cx"} {
		if r.hcCalls(a) != 1 {
			b, _ := os.ReadFile(os.Getenv("HCFAKE") + "/hc.log")
			t.Fatalf("%q 한 번:\n%s", a, b)
		}
	}
	if des, _ := os.ReadDir(r.merger().mj + "/resolve-term"); len(des) != 0 {
		t.Fatalf("닫은 터미널은 장부에서 지운다: %v", des)
	}
}

// 같은 제출 두 번째 충돌 → 둘째 풀이가 뜬다(옛 판: name_taken으로 포기·반송)
func TestResolveSecondConflict(t *testing.T) {
	r, q := resolveFx(t, "ok", "pass")
	r.untilResolved(t)
	r.mainC("main2\n")
	r.rounds(2)
	if n := r.launchedN("merge-cx"); n != 2 {
		t.Fatalf("둘째 풀이가 떠야(merge-cx %d번):\n%s\n%s", n, r.launched(), r.evs())
	}
	fq := strings.Replace(q, "refs/merge-queue/", "refs/merge-failed/", 1)
	if r.has(fq) || strings.Contains(r.evs(), "name_taken") {
		t.Fatalf("반송·name_taken 없이:\n%s", r.evs())
	}
}

// 병합기가 띄우지 않은 같은 이름 터미널 → 건드리지 않고 포기, 사건 글은 짧게(띄울 명령 출력·Traceback 없음)
func TestResolveForeignSameName(t *testing.T) {
	r, q := resolveFx(t, "ok", "pass")
	hf := os.Getenv("HCFAKE")
	os.WriteFile(hf+"/get.merge-cx", []byte(`{"address":"box:t-other","state":"live","status":"working","agent":"claude","name":"merge-cx","cwd":"/y","pid":2,"created_ms":2}`+"\n"), 0o666)
	r.rounds(1)
	r.rejected(t, q, "푸는 에이전트를 못 띄움 — 같은 이름의 다른 터미널 box:t-other가 살아 있다")
	if r.hcCalls("kill box:t-other") != 0 || !fileExists(hf+"/get.merge-cx") {
		t.Fatal("남의 터미널은 닫지 않는다")
	}
	if ev := r.evs(); strings.Contains(ev, "Traceback") || strings.Contains(ev, "name_taken") || r.launchedN("merge-cx") != 0 {
		t.Fatalf("띄우지 않고 짧은 글만:\n%s", ev)
	}
}

// 닫기 실패 → 풀이 결과는 그대로, 다음 띄우기가 장부의 그 주소를 닫고 띄운다
func TestResolveCloseFailThenRelaunch(t *testing.T) {
	r, q := resolveFx(t, "ok", "pass")
	hf := os.Getenv("HCFAKE")
	os.WriteFile(hf+"/killfail", nil, 0o666)
	r.untilResolved(t)
	if !fileExists(hf+"/get.merge-cx") || !fileExists(r.merger().mj+"/resolve-term/merge-cx") {
		t.Fatal("닫기 실패 — 터미널·장부가 남아야(시험 전제)")
	}
	os.Remove(hf + "/killfail")
	r.mainC("main2\n")
	r.rounds(2)
	if n := r.launchedN("merge-cx"); n != 2 {
		t.Fatalf("앞 터미널을 닫고 둘째 풀이가 떠야(merge-cx %d번):\n%s", n, r.evs())
	}
	if r.has(strings.Replace(q, "refs/merge-queue/", "refs/merge-failed/", 1)) {
		t.Fatalf("반송 없이:\n%s", r.evs())
	}
}

// 띄울 명령이 hc run --bg 그대로(터미널이 아니면 첫 줄이 JSON — 실측) → 주소 칸을 받아 닫는다(작업 중 발견해 함께 고침)
func TestResolveLaunchJSON(t *testing.T) {
	t.Setenv("FAKE_JSON", "1")
	r, _ := resolveFx(t, "ok", "pass")
	r.untilResolved(t)
	if r.hcCalls("kill box:t-merge-cx") != 1 || r.hcCalls("kill box:t-audit-merge-cx") != 1 {
		b, _ := os.ReadFile(os.Getenv("HCFAKE") + "/hc.log")
		t.Fatalf("JSON 첫 줄의 address로 닫아야:\n%s", b)
	}
}

// 판이 올라가는 순간 풀이 중(옛 판은 장부를 안 적음) → 끝날 때 상태 기록의 주소로 닫는다
func TestResolveCloseFromOldState(t *testing.T) {
	r, _ := resolveFx(t, "ok", "pass")
	r.rounds(1)
	os.RemoveAll(r.merger().mj + "/resolve-term")
	r.untilResolved(t)
	if r.hcCalls("kill box:t-merge-cx") != 1 {
		t.Fatal("상태 기록(st)의 주소로 닫아야")
	}
}
