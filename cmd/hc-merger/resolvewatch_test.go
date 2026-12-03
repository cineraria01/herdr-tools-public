//go:build !windows

package main

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// fakeHcWatch: 풀이 시험의 가짜 hc — 부른 인자를 $HCFAKE/hc.log에, get <주소>는 $HCFAKE/get(없으면 실패), get <이름>(「:」 없음)은
// $HCFAKE/get.<이름>(없으면 not_found 종료 3 — hc 0.1.22 실측), read는 $HCFAKE/screen. kill <주소>는 그 주소가 든 get.<이름>을 지운다
// (kill 뒤 이름이 바로 빈다 — 실측), $HCFAKE/killfail이 있으면 종료 1
const fakeHcWatch = `#!/bin/sh
echo "$*" >>"$HCFAKE/hc.log"
case "$1" in
get) case "$2" in
  *:*) [ -f "$HCFAKE/get" ] || exit 1; cat "$HCFAKE/get" ;;
  *) [ -f "$HCFAKE/get.$2" ] || { echo '{"error":{"kind":"not_found","message":"no terminal"}}' >&2; exit 3; }; cat "$HCFAKE/get.$2" ;;
  esac ;;
kill) [ -f "$HCFAKE/killfail" ] && { echo '{"error":{"kind":"io"}}' >&2; exit 1; }
  for f in "$HCFAKE"/get.*; do [ -f "$f" ] && grep -q "\"address\":\"$2\"" "$f" && rm -f "$f"; done ;;
read) cat "$HCFAKE/screen" 2>/dev/null ;;
esac
exit 0
`

const trustScreen = "Accessing workspace:\n\n /x\n\n Is this a project you created or one you trust?\n\n ❯ No, exit\n   Yes, I trust this folder\n"

func hcGetJSON(addr, status string) string {
	st := "null"
	if status != "" {
		st = `"` + status + `"`
	}
	return `{"address":"` + addr + `","state":"live","status":` + st + `,"agent":"claude","name":"merge-cx","cwd":"/x","pid":1,"created_ms":1}` + "\n"
}

func (r *rfx) hcCalls(prefix string) int {
	b, _ := os.ReadFile(os.Getenv("HCFAKE") + "/hc.log")
	n := 0
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(l, prefix) {
			n++
		}
	}
	return n
}

// 가짜 터미널이 신뢰 질문 화면을 내면 Down·Enter가 한 번 간다(다음 바퀴에 또 보내지 않는다). lane.auto_trust off면 안 보낸다
func TestResolveWatchTrust(t *testing.T) {
	r, _ := resolveFx(t, "none", "")
	hf := os.Getenv("HCFAKE")
	os.WriteFile(hf+"/get", []byte(hcGetJSON("box:t-merge-cx", "")), 0o666)
	os.WriteFile(hf+"/screen", []byte(trustScreen), 0o666)
	os.WriteFile(r.dir+"/herdr-tools-config", []byte("#!/bin/sh\necho on\n"), 0o777)
	r.rounds(3)
	if n := r.hcCalls("keys box:t-merge-cx down enter"); n != 1 {
		b, _ := os.ReadFile(hf + "/hc.log")
		t.Fatalf("신뢰 질문 키를 한 번 보내야: %d번\n%s", n, b)
	}
}

func TestResolveWatchTrustOff(t *testing.T) {
	r, _ := resolveFx(t, "none", "")
	hf := os.Getenv("HCFAKE")
	os.WriteFile(hf+"/get", []byte(hcGetJSON("box:t-merge-cx", "blocked")), 0o666)
	os.WriteFile(hf+"/screen", []byte(trustScreen), 0o666)
	// 곁의 herdr-tools-config가 lane.auto_trust off를 돌려준다(hc-lane과 같은 길)
	os.WriteFile(r.dir+"/herdr-tools-config", []byte("#!/bin/sh\necho off\n"), 0o777)
	r.rounds(3)
	if n := r.hcCalls("keys "); n != 0 {
		t.Fatalf("lane.auto_trust off면 키를 보내지 않는다: %d번", n)
	}
}

// ht-trust-dialog: Claude 2.1.335 「저장소 전체를 믿겠냐」 창(2026-12-03 mini-m6-4 실물 — merge-ht-stage-who-acts가 여기서 멈춰 3분 뒤
// 일반 멈춤만 갔다). 키는 아무것도 안 보내고(auto_trust on이어도) 「사람 할 일 · 폴더 믿음」 운영 사건 한 번 — 같은 터미널은 다시 안 감,
// 그 멈춤에 일반 「풀이 에이전트 멈춤」은 겹쳐 내지 않는다
const repoTrustScreen = " Accessing workspace:\n\n /w/herdr-tools.merger-resolve/1-x\n\n Quick safety check: Is this a project you created or one you trust? (Like your own code)\n\n" +
	" This folder is part of the repository at:\n /w/herdr-tools\n Saying yes trusts that whole repository, including anything added there later, and its settings can run commands.\n\n" +
	" ❯ No, exit\n   Yes, I trust this folder and its repository\n\n Enter to confirm · Esc to cancel\n"

func TestResolveWatchTrustRepo(t *testing.T) {
	r, q := resolveFx(t, "none", "")
	hf := os.Getenv("HCFAKE")
	os.WriteFile(hf+"/get", []byte(hcGetJSON("box:t-merge-cx", "blocked")), 0o666)
	os.WriteFile(hf+"/screen", []byte(repoTrustScreen), 0o666)
	os.WriteFile(r.dir+"/herdr-tools-config", []byte("#!/bin/sh\necho on\n"), 0o777)
	r.rounds(3)
	if n := r.hcCalls("keys "); n != 0 {
		t.Fatalf("저장소 믿음 창에는 키를 보내지 않는다: %d번", n)
	}
	want := "사람 할 일: 폴더 믿음 확인 — "
	if n := strings.Count(r.evs(), want); n != 1 || !strings.Contains(r.evs(), " /w/herdr-tools — 그 터미널(box:t-merge-cx)") ||
		!strings.Contains(r.evs(), "--name|hc-trust-repo|--key|hc-trust-repo:box:t-merge-cx") {
		t.Fatalf("사람 할 일 한 번(저장소 경로·운영 사건 hc-trust-repo·키): %d\n%s", n, r.evs())
	}
	// 문턱을 넘겨도 일반 멈춤 사건은 겹쳐 내지 않는다
	sf := r.clone + "/.git/hc-merger/resolve/" + strings.TrimPrefix(q, "refs/merge-queue/") + "/stuck"
	if f := strings.Fields(readS(sf)); len(f) == 3 {
		os.WriteFile(sf, []byte(f[0]+" "+strconv.FormatInt(time.Now().Unix()-600, 10)+" "+f[2]+"\n"), 0o666)
	}
	r.rounds(2)
	if strings.Contains(r.evs(), "풀이 에이전트 멈춤") || strings.Count(r.evs(), want) != 1 {
		t.Fatalf("같은 멈춤에 일반 멈춤 사건·사람 할 일 되풀이 없음:\n%s", r.evs())
	}
}

// blocked가 손잡이 resolve_stuck분 이어지면 운영 사건(merger) 한 번 — 다음 바퀴에 또 내지 않는다, 풀리면 다시 센다
func TestResolveWatchStuck(t *testing.T) {
	r, q := resolveFx(t, "none", "")
	hf := os.Getenv("HCFAKE")
	os.WriteFile(hf+"/get", []byte(hcGetJSON("box:t-merge-cx", "blocked")), 0o666)
	r.rounds(2) // 띄움 → 처음 봄
	sf := r.clone + "/.git/hc-merger/resolve/" + strings.TrimPrefix(q, "refs/merge-queue/") + "/stuck"
	f := strings.Fields(readS(sf))
	if len(f) != 3 || f[0] != "box:t-merge-cx" || f[2] != "0" {
		t.Fatalf("처음 본 blocked를 적어야: %q", readS(sf))
	}
	if strings.Contains(r.evs(), "풀이 에이전트 멈춤") {
		t.Fatal("문턱 전에는 사건이 없다")
	}
	// 문턱(기본 3분)을 넘긴 것으로 — 처음 본 시각을 4분 앞으로
	os.WriteFile(sf, []byte("box:t-merge-cx "+strconv.FormatInt(time.Now().Unix()-240, 10)+" 0\n"), 0o666)
	r.rounds(2)
	if n := strings.Count(r.evs(), "병합 쪽 풀이 에이전트 멈춤 box:t-merge-cx — hc read box:t-merge-cx"); n != 1 {
		t.Fatalf("멈춤 사건 한 번: %d\n%s", n, r.evs())
	}
	if !strings.Contains(r.evs(), "--name|merger|--key|hc-merger-resolve-stuck:box:t-merge-cx:") {
		t.Fatalf("운영 사건 merger·키: %s", r.evs())
	}
	// 풀리면 다시 센다
	os.WriteFile(hf+"/get", []byte(hcGetJSON("box:t-merge-cx", "working")), 0o666)
	r.rounds(1)
	if fileExists(sf) {
		t.Fatal("blocked가 풀리면 센 것을 지운다")
	}
}
