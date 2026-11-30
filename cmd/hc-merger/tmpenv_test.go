//go:build !windows

package main

// ht-merger-same-tmp(2026-11-30 — 한 저장소의 시험이 레인 검증에서는 통과하고 병합기 기계 착지 검증에서는 실패했다: macOS 기본 임시 폴더
// /var/folders → /private/var 링크 경로를 글자로 견주는 시험. 레인은 작업 임시 폴더(jobtmp) 안, 병합기 기계 착지는 그 기계 기본 TMPDIR에서
// 돌았다): 병합기가 돌리는 검증 — 추측 일꾼의 준비 훅·검증, 병합기 기계 착지, 워커 착지 — 이 모두 shellCmd 한 곳에서 레인과 같은 뿌리
// 아래 저마다의 폴더(run 꼴 — 끝나면 지움, 표식 주인은 그 프로세스의 hc 터미널)로 돈다. 띄우는 hc run 줄에는 감싸개가 없다(한 곳)

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"herdr-tools/internal/jobtmp"
)

// tmpSeen: 훅·검증 스크립트가 본 TMPDIR과 표식 두 줄(주소 이름)을 $HOME/tmp-seen에 한 줄씩
const tmpSeen = `printf '%s|%s\n' "$TMPDIR" "$(head -2 "${TMPDIR%/}/.hc-job" 2>/dev/null | tr '\n' ' ')" >>"$HOME/tmp-seen"`

// jobRootConf: PATH의 가짜 herdr-tools-config가 jobtmp.root에 v로 답한다(다른 키는 기본값)
func jobRootConf(t *testing.T, s *sfx, v string) {
	t.Helper()
	sc := "#!/bin/sh\n[ \"$1 $2\" = \"get " + jobtmp.Key + "\" ] && { echo '" + v + "'; exit 0; }\necho \"$3\"\n"
	if err := os.WriteFile(s.dir+"/bin/herdr-tools-config", []byte(sc), 0o777); err != nil {
		t.Fatal(err)
	}
}

// tmpFx: 작업 임시 뿌리(짧은 /tmp 아래 — 41자 상한)·hc 터미널 t1 안·hc get t1이 이름 name으로 답함·준비 훅이 본 TMPDIR을 적음. 뿌리를 준다
func tmpFx(t *testing.T, s *sfx, name string) string {
	t.Helper()
	root, err := os.MkdirTemp("/tmp", "jt")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	jobRootConf(t, s, root)
	t.Setenv("HC_TERMINAL_ID", "t1")
	bin := s.dir + "/bin-get"
	os.MkdirAll(bin, 0o777)
	hc := fmt.Sprintf("#!/bin/sh\nif [ \"$1 $2\" = \"get t1\" ]; then echo '{\"address\":\"t1\",\"state\":\"live\",\"cwd\":\"/\",\"name\":\"%s\"}'; exit 0; fi\nexec %q \"$@\"\n", name, s.dir+"/bin/hc")
	if err := os.WriteFile(bin+"/hc", []byte(hc), 0o777); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	termNameV = ""
	t.Cleanup(func() { termNameV = "" })
	landHook(s, tmpSeen)
	return root
}

// seenOK: 적힌 줄마다 TMPDIR이 <뿌리>/<6글자>(macOS는 끝 「/」 — 운영체제 기본 꼴)이고 표식이 「t1 <이름>」, 폴더는 줄마다 다르고
// 끝나면 뿌리가 빈다(run 꼴). 적힌 줄을 준다
func seenOK(t *testing.T, s *sfx, root, name string, min int) []string {
	t.Helper()
	b, _ := os.ReadFile(s.dir + "/tmp-seen")
	ls := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(ls) < min || ls[0] == "" {
		t.Fatalf("검증 명령이 %d번 넘게 TMPDIR을 적어야: %q\n%s", min, ls, jdump())
	}
	dirs := map[string]bool{}
	for _, l := range ls {
		d, mk, _ := strings.Cut(l, "|")
		c := filepath.Clean(d)
		if filepath.Dir(c) != root || len(filepath.Base(c)) != 6 || strings.HasSuffix(d, "/") != (runtime.GOOS == "darwin") || strings.TrimSpace(mk) != "t1 "+name || dirs[c] {
			t.Fatalf("TMPDIR·표식 꼴(%s/<6글자>, 표식 「t1 %s」, 검증마다 따로): %q", root, name, ls)
		}
		dirs[c] = true
	}
	if ents, _ := os.ReadDir(root); len(ents) != 0 {
		t.Fatalf("검증이 끝났는데 작업 폴더가 남음: %v", ents)
	}
	t.Logf("본 TMPDIR|표식: %q", ls)
	return ls
}

// ① 추측 일꾼: 준비 훅·검증 스크립트가 저마다의 작업 폴더에서(주인은 일꾼 터미널). 띄우는 hc run 줄에는 감싸개 없음
func TestSpecVerifyJobTmp(t *testing.T) {
	oldFront(t)
	s := specFx(t)
	root := tmpFx(t, s, "spec-x")
	os.WriteFile(s.seed+"/.claude/herdr-verify.sh", []byte("#!/bin/bash\n"+tmpSeen+"\n[ ! -e bad.txt ]\n"), 0o777)
	s.git(s.seed, "commit", "-qam", "verify prints tmp")
	s.git(s.seed, "push", "-q", "origin", "main")
	s.sub(1000000001, "a", false)
	s.sub(1000000002, "b", false)
	s.round(1)
	d := s.dispatched()
	if len(d) != 1 {
		t.Fatalf("띄움: %v", d)
	}
	for _, l := range specLines(s) {
		if strings.Contains(l, "jobtmp") {
			t.Fatalf("띄우는 줄에 감싸개(감싸기는 shellCmd 한 곳): %s", l)
		}
	}
	if rc := s.verifyOn(d[0]); rc != 0 {
		t.Fatalf("일꾼 종료 %d", rc)
	}
	seenOK(t, s, root, "spec-x", 2)
}

// ② 병합기 기계 착지(runCandidate): 준비 훅이 작업 폴더에서(주인은 병합기 터미널) — 옛 판은 기본 TMPDIR(실패 장면)
func TestLocalLandJobTmp(t *testing.T) {
	s := specFx(t)
	t.Setenv("HC_LANE_FRONT_DISPATCH", "0")
	root := tmpFx(t, s, "merger-x")
	s.sub(1000000001, "a", false)
	s.round(1)
	if !s.onMain("a.txt") {
		t.Fatalf("착지 안 됨\n%s", jdump())
	}
	seenOK(t, s, root, "merger-x", 1)
}

// ③ 워커 착지(--land-run): 준비 훅이 그 기계 작업 폴더에서(주인은 land 터미널). 띄우는 hc run 줄에는 감싸개 없음
func TestWorkerLandJobTmp(t *testing.T) {
	s, runs := landFx(t)
	root := tmpFx(t, s, "land-x")
	s.sub(1000000001, "a", false)
	s.round(1)
	if r := runs(); len(r) != 1 || !s.onMain("a.txt") {
		t.Fatalf("착지: %v\n%s", r, jdump())
	}
	b, _ := os.ReadFile(s.hclog)
	for _, l := range strings.Split(string(b), "\n") {
		if strings.Contains(l, "--land-run") && strings.Contains(l, "jobtmp") {
			t.Fatalf("띄우는 줄에 감싸개(감싸기는 shellCmd 한 곳): %s", l)
		}
	}
	seenOK(t, s, root, "land-x", 1)
}

// ④ 레인 검증(hc-lane 띄우기 launch.go — 같은 설정 키·같은 감싸개, exec 꼴)도 같은 꼴: 넷을 한 화면에 견준다(보고용 -v)
func TestLaneVerifyJobTmpShape(t *testing.T) {
	root, err := os.MkdirTemp("/tmp", "jt")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	home := t.TempDir()
	argv := jobtmp.Wrap(root, "lane-a", home, false, []string{"bash", "-c", tmpSeen})
	c := exec.Command(argv[0], argv[1:]...)
	c.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "HC_TERMINAL_ID=t1"}
	if b, err := c.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, b)
	}
	b, _ := os.ReadFile(home + "/tmp-seen")
	d, mk, _ := strings.Cut(strings.TrimSpace(string(b)), "|")
	if c := filepath.Clean(d); filepath.Dir(c) != root || len(filepath.Base(c)) != 6 || mk != "t1 lane-a" {
		t.Fatalf("레인 TMPDIR 꼴: %q", b)
	}
	t.Logf("본 TMPDIR|표식: %q", strings.TrimSpace(string(b)))
}

// ⑤ 끔(jobtmp.root off)·hc 터미널 이름을 못 읽음 → 감싸지 않음(기본 TMPDIR). 못 읽은 이름은 담아 두지 않는다(다음 검증에 다시)
func TestMergerJobTmpOffOrNoName(t *testing.T) {
	s := specFx(t)
	t.Setenv("HC_LANE_FRONT_DISPATCH", "0")
	root := tmpFx(t, s, "merger-x")
	jobRootConf(t, s, "off")
	s.sub(1000000001, "a", false)
	s.round(1)
	b, _ := os.ReadFile(s.dir + "/tmp-seen")
	if !s.onMain("a.txt") || len(b) == 0 || strings.Contains(string(b), root) {
		t.Fatalf("off인데 감쌈: %q", b)
	}
	termNameV = ""
	t.Setenv("HC_TERMINAL_ID", "t2") // 가짜 hc get이 모르는 터미널
	if n := termName(); n != "" || termNameV != "" {
		t.Fatalf("못 읽은 이름: %q 담음 %q", n, termNameV)
	}
	if a := shellCmd(s.dir, "true").Args; a[0] != "sh" || strings.Contains(strings.Join(a, " "), "jobtmp") {
		t.Fatalf("이름 모르면 감싸지 않음: %q", a)
	}
	t.Setenv("HC_TERMINAL_ID", "t1")
	if n := termName(); n != "merger-x" || termNameV != "merger-x" {
		t.Fatalf("읽은 이름: %q", n)
	}
}

func specLines(s *sfx) []string {
	b, _ := os.ReadFile(s.hclog)
	var o []string
	for _, l := range strings.Split(string(b), "\n") {
		if strings.Contains(l, "--spec-verify") {
			o = append(o, l)
		}
	}
	return o
}
