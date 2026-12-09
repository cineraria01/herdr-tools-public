//go:build !windows

package main

import (
	"os"
	"strings"
	"testing"
)

// ht-group-lead-hardening C-1: add --then <이미 뜬 레인>은 거절 대신 hc-fill note와 같은 길(레인 기계 coord-notes.md + hc send)로 이어 보낸다.
// 제출·착지·정리됨·완료를 보고한 뒤(감사·병합으로 넘어감)면 지금처럼 거절(종료 2)하고 --after를 안내한다. 대기 줄은 지시문 사본에 이어 붙임 그대로

// thenUpKit: nudgeKit(떠 있는 lane-a here/t1, 가짜 hc get·send) + 이어 붙일 지시문 하나
func thenUpKit(t *testing.T) (fillKit, string, string) {
	k, f := nudgeKit(t)
	nudgeGet(t, f, "lane-a", "working")
	b := k.home + "/next.md"
	ehPut(t, b, "# 다음 단계\n캐시 키를 sha로 바꾼다\n", 0o644)
	return k, f, b
}

// ① 대기 줄: 지시문 사본 끝에 「## 이어서:」 절로 붙임(지금 그대로), 보내지 않음
func TestThenWaitAppends(t *testing.T) {
	k, f, b := thenUpKit(t)
	pb := k.data + "/briefs/added/lane-w.md"
	if err := os.MkdirAll(k.data+"/briefs/added", 0o755); err != nil {
		t.Fatal(err)
	}
	ehPut(t, pb, "# 앞 단계\n본문\n", 0o644)
	ehPut(t, k.data+"/queue.tsv", "lane-w\tapp\t"+pb+"\t-\t-\twait\t-\t-\t-\t1\t-\t-\tnormal\t-\t-\t-\tr1\n", 0o644)
	out, se, rc := k.run(t, "add", "--name", "lane-w2", "--project", "app", "--brief", b, "--then", "lane-w")
	if rc != 0 || !strings.Contains(out, "이어 붙임 lane-w2 → lane-w") {
		t.Fatalf("대기 줄 --then: 종료 0·이어 붙임이어야 — %d %q %q", rc, out, se)
	}
	got, _ := os.ReadFile(pb)
	if !strings.Contains(string(got), "## 이어서: lane-w2 (hc-fill add --then") || !strings.Contains(string(got), "캐시 키를 sha로") {
		t.Fatalf("사본에 이어서 절이 없다: %q", got)
	}
	if s := nudgeSent(f); len(s) != 0 {
		t.Fatalf("대기 줄인데 보냄: %q", s)
	}
}

// ② 떠 있는(구현 중) 줄: 거절하지 않고 coord-notes.md에 「## 이어서: <이름>」 + 본문을 남기고 레인에 hc send, 종료 0
func TestThenUpSendsNote(t *testing.T) {
	k, f, b := thenUpKit(t)
	ehPut(t, k.data+"/last.tsv", "lane-a\t중간\tabcd1234\t10:00\t시험 고치는 중\t10:01\tfresh\tr1\t1700000000\n", 0o644)
	q0, _ := os.ReadFile(k.data + "/queue.tsv")
	out, se, rc := k.run(t, "add", "--name", "lane-a2", "--project", "app", "--brief", b, "--then", "lane-a")
	if rc != 0 || !strings.Contains(out, "이어 보냄 lane-a2 → lane-a @here (지휘 지시·다음 감사에도 반영)") {
		t.Fatalf("떠 있는 줄 --then: 종료 0·이어 보냄이어야 — %d %q %q", rc, out, se)
	}
	nf, err := os.ReadFile(k.home + "/.local/share/hc-fill/verdicts/lane-a/coord-notes.md")
	if err != nil || !strings.Contains(string(nf), "## 이어서: lane-a2\n# 다음 단계\n캐시 키를 sha로 바꾼다") || !strings.Contains(string(nf), " 지휘\n") {
		t.Fatalf("coord-notes.md에 이어서 지시가 없다: %q %v", nf, err)
	}
	s, _ := os.ReadFile(f + "/sent") // 여러 줄 글 한 번(가짜 hc는 주소|글을 덧붙임)
	if strings.Count(string(s), "t1|") != 1 || !strings.HasPrefix(string(s), "t1|hc-fill 지휘 지시(다음 감사도 ") || !strings.Contains(string(s), "## 이어서: lane-a2\n# 다음 단계") {
		t.Fatalf("레인에 보낸 글: %q", s)
	}
	if q1, _ := os.ReadFile(k.data + "/queue.tsv"); string(q1) != string(q0) {
		t.Fatalf("대기열이 바뀌었다(새 줄 없음이어야):\n%s", q1)
	}
}

// ③ 떠 있지만 제출 뒤(감사·병합으로 넘어감): 거절(종료 2)·--after 안내, 보내지도 쓰지도 않음. 완료·착지·정리됨·주차(이어 할 실행이 없다 —
// 보낸 지시가 사라진다, 감사 M4)도 같다
func TestThenUpAfterSubmitRefused(t *testing.T) {
	for _, st := range []string{"제출", "완료", "착지", "정리됨", "주차"} {
		k, f, b := thenUpKit(t)
		ehPut(t, k.data+"/last.tsv", "lane-a\t"+st+"\tabcd1234\t10:00\t끝\t10:01\tfresh\tr1\t1700000000\n", 0o644)
		_, se, rc := k.run(t, "add", "--name", "lane-a2", "--project", "app", "--brief", b, "--then", "lane-a")
		if rc != 2 || !strings.Contains(se, "--after lane-a") || !strings.Contains(se, st) {
			t.Fatalf("%s 뒤 --then: 종료 2·--after 안내여야 — %d %q", st, rc, se)
		}
		if s := nudgeSent(f); len(s) != 0 {
			t.Fatalf("%s 뒤인데 보냄: %q", st, s)
		}
		if _, err := os.Stat(k.home + "/.local/share/hc-fill/verdicts/lane-a/coord-notes.md"); err == nil {
			t.Fatalf("%s 뒤인데 지휘 지시 파일을 썼다", st)
		}
	}
}

// ④ 주소를 모르는 떠 있는 줄: 거절(종료 2)하되 막다른 note(그것도 주소가 없으면 죽는다)가 아니라 ls로 주소 확인 뒤 hc send 또는 --after(감사 L13)
func TestThenUpNoAddrRefused(t *testing.T) {
	k, f, b := thenUpKit(t)
	ehPut(t, k.data+"/queue.tsv", "lane-a\tapp\t/b.md\t-\t-\tup\there\t-\t-\t1\t-\t-\tnormal\t-\t-\t-\tr1\n", 0o644)
	_, se, rc := k.run(t, "add", "--name", "lane-a2", "--project", "app", "--brief", b, "--then", "lane-a")
	if rc != 2 || !strings.Contains(se, "hc send") || !strings.Contains(se, "--after lane-a") || strings.Contains(se, "hc-fill note") {
		t.Fatalf("주소 모름: 종료 2·hc send/--after 안내여야 — %d %q", rc, se)
	}
	if s := nudgeSent(f); len(s) != 0 {
		t.Fatalf("주소 모르는데 보냄: %q", s)
	}
}

// ⑤ 보내기 실패(받는 쪽이 서비스 터미널 — hc send 안 함): 종료 1·「파일에는 남았다」, coord-notes.md에는 남음, 「이어 보냄」 없음(감사 L14)
func TestThenUpSendFails(t *testing.T) {
	k, f, b := thenUpKit(t)
	ehPut(t, f+"/get.json", `{"address":"t1","state":"live","status":"done","cwd":"/w","name":"lane-a","created_ms":1700000000000,"labels":{"hc-lane-watch":"1"}}`, 0o644)
	out, se, rc := k.run(t, "add", "--name", "lane-a2", "--project", "app", "--brief", b, "--then", "lane-a")
	if rc != 1 || !strings.Contains(se, "보내지 못함 — 파일에는 남았다") || strings.Contains(out, "이어 보냄") {
		t.Fatalf("보내기 실패: 종료 1·파일에는 남았다여야 — %d %q %q", rc, out, se)
	}
	if nf, err := os.ReadFile(k.home + "/.local/share/hc-fill/verdicts/lane-a/coord-notes.md"); err != nil || !strings.Contains(string(nf), "## 이어서: lane-a2") {
		t.Fatalf("보내기 실패여도 지휘 지시 파일은 남아야: %q %v", nf, err)
	}
	if s := nudgeSent(f); len(s) != 0 {
		t.Fatalf("막힌 받는 쪽인데 보냄: %q", s)
	}
}
