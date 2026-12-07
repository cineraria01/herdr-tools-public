//go:build !windows

package main

// ht-lease-leak: 병합기로 착지한 레인의 임대 refs/hc-lanes/<레인>이 며칠씩 남았다(병합기 제출은 임대를 쥔 채 끝나고, 착지 뒤 놓는 곳이 없었다).
// gc 끝의 leaseReap 한 곳이 「착지 표식이 임대 뒤 · 주인 터미널 끝남」인 임대만 본 값으로 놓는다

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

// reapFake: hc get <주소>는 $D/get.<주소의 /를 _로>(없으면 확인된 not_found, 주소가 「?」로 시작하면 모르는 기계)
const reapFake = `#!/bin/sh
case $1 in
get) f="$D/get.$(printf %s "$2" | tr / _)"
  case $2 in \?*) echo '{"error":{"kind":"machine_unknown"}}' >&2; exit 3 ;; esac
  [ -f "$f" ] && { cat "$f"; exit 0; }; echo '{"error":{"kind":"not_found"}}' >&2; exit 3 ;;
ls) echo '{"terminals":[]}' ;;
esac
exit 0
`

type reapFx struct {
	*glFx
	d string
}

func newReapFx(t *testing.T) *reapFx {
	f := &reapFx{newGlFx(t, ""), t.TempDir()}
	os.WriteFile(f.d+"/hc", []byte(reapFake), 0o755)
	t.Setenv("PATH", f.d+":"+os.Getenv("PATH"))
	t.Setenv("D", f.d)
	t.Setenv("HC_LANE_MACHINE", "self-x")
	t.Setenv("HERDR_TOOLS_OPLOG", f.d+"/ops.tsv")
	return f
}

// lease: 원격 refs/hc-lanes/<레인>에 임대(제목 「hc-lane lease <레인> <기계> <UTC>」 — at초에 잡음). 그 값
func (f *reapFx) lease(ln, mach string, at int64) string {
	t := f.git(f.R, "hash-object", "-t", "tree", "-w", "/dev/null")
	c := f.git(f.R, "commit-tree", t, "-m", "hc-lane lease "+ln+" "+mach+" "+time.Unix(at, 0).UTC().Format("2006-01-02T15:04:05Z"))
	f.git(f.R, "push", "-q", "origin", c+":refs/hc-lanes/"+ln)
	return c
}

// mark: 착지 표식 refs/hc-landed/<레인>/<at>
func (f *reapFx) mark(ln string, at int64) {
	f.git(f.R, "push", "-q", "origin", "origin/main:refs/hc-landed/"+ln+"/"+strconv.FormatInt(at, 10))
}

// term: 주소 a의 hc get 응답(state)
func (f *reapFx) term(a, state string) {
	os.WriteFile(f.d+"/get."+strings.ReplaceAll(a, "/", "_"), []byte(`{"address":"`+a+`","cwd":"/","name":"x","state":"`+state+`"}`), 0o644)
}

func (f *reapFx) ops() string { b, _ := os.ReadFile(f.d + "/ops.tsv"); return string(b) }

// 병합기 착지 꼴(표식이 임대 뒤·터미널 끝남 — 없음이든 finished든, 다른 기계든 이 기계든)은 놓이고 운영 기록에 한 줄씩
func TestLeaseReapLandedEnded(t *testing.T) {
	f := newReapFx(t)
	t0 := time.Now().Unix() - 10000
	f.lease("lr-a", "m1", t0) // 다른 기계, 그 이름 터미널 없음
	f.mark("lr-a", t0+100)
	f.lease("lr-f", "self-x", t0) // 이 기계, 터미널 finished
	f.mark("lr-f", t0+50)
	f.term("lr-f", "finished")
	leaseReap()
	if f.oref("refs/hc-lanes/lr-a") || f.oref("refs/hc-lanes/lr-f") || gcErr {
		t.Fatalf("착지 뒤 끝난 실행의 임대를 놓지 않음: lr-a %v lr-f %v 오류 %v", f.oref("refs/hc-lanes/lr-a"), f.oref("refs/hc-lanes/lr-f"), gcErr)
	}
	if o := f.ops(); strings.Count(o, "임대 놓음") != 2 || !strings.Contains(o, "refs/hc-lanes/lr-a") || !strings.Contains(o, "refs/hc-lanes/lr-f") {
		t.Fatalf("놓을 때마다 운영 기록 한 줄: %q", o)
	}
}

// 그대로: 터미널 살아 있음 · 옛 착지(표식이 임대 앞) · 착지 표식 없음 · 터미널 모름(모르는 기계) · dry-run
func TestLeaseReapKept(t *testing.T) {
	f := newReapFx(t)
	t0 := time.Now().Unix() - 10000
	f.lease("lr-b", "m1", t0)
	f.mark("lr-b", t0+100)
	f.term("m1/lr-b", "live")
	f.lease("lr-c", "m1", t0)
	f.mark("lr-c", t0-100)
	f.lease("lr-d", "m1", t0)
	f.lease("lr-e", "?old-host", t0)
	f.mark("lr-e", t0+100)
	leaseReap()
	dry = true
	f.lease("lr-g", "m1", t0)
	f.mark("lr-g", t0+100)
	leaseReap()
	for _, ln := range []string{"lr-b", "lr-c", "lr-d", "lr-e", "lr-g"} {
		if !f.oref("refs/hc-lanes/" + ln) {
			t.Fatalf("놓으면 안 되는 임대를 놓음: %s", ln)
		}
	}
	if strings.Contains(f.ops(), "임대 놓음") {
		t.Fatalf("놓지 않았는데 운영 기록: %q", f.ops())
	}
}

// 옛 실행의 늦은 착지: 임대(t0) 뒤에 찍힌 착지 표식이라도 그 착지 커밋을 임대 전에 만들었으면(옛 실행의 일 — 병합기가 늦게 넣음)
// 새로 뜬 실행의 임대를 놓지 않는다(새 실행 터미널이 끝나 있어도)
func TestLeaseReapLateOldLanding(t *testing.T) {
	f := newReapFx(t)
	t0 := time.Now().Unix() - 10000
	f.lease("lr-o", "m1", t0)
	c := exec.Command("git", "-C", f.R, "commit-tree", f.git(f.R, "rev-parse", "origin/main^{tree}"), "-p", "origin/main", "-m", "옛 실행")
	c.Env = append(os.Environ(), "GIT_AUTHOR_DATE=@"+strconv.FormatInt(t0-500, 10)+" +0000")
	b, err := c.Output()
	if err != nil {
		t.Fatal(err)
	}
	f.git(f.R, "push", "-q", "origin", strings.TrimSpace(string(b))+":refs/hc-landed/lr-o/"+strconv.FormatInt(t0+100, 10))
	leaseReap()
	if !f.oref("refs/hc-lanes/lr-o") || strings.Contains(f.ops(), "임대 놓음") {
		t.Fatalf("옛 실행의 늦은 착지 표식으로 새 실행의 임대를 놓음")
	}
}

// 원격을 못 읽으면 아무것도 안 놓는다(판정 못 함 — gc 실패로 알림)
func TestLeaseReapRemoteUnknown(t *testing.T) {
	f := newReapFx(t)
	t0 := time.Now().Unix() - 10000
	f.lease("lr-h", "m1", t0)
	f.mark("lr-h", t0+100)
	f.git(f.R, "remote", "set-url", "origin", f.d+"/없음.git")
	leaseReap()
	if !f.oref("refs/hc-lanes/lr-h") || !gcErr {
		t.Fatalf("원격을 못 읽었는데 놓음(%v)이나 실패 안 알림(%v)", !f.oref("refs/hc-lanes/lr-h"), gcErr)
	}
}
