package main

// ht-audit-fix-1212 묶음 Hs: 분류 결과 읽기 실패의 시간 상한(P5)·이어 놓기의 이름 재사용(J1)·놓은 뒤 상태가 바뀐 요청(J2)·
// 상태 표 끝 반쪽 줄(J3)·원격 나눠 읽기 사이 파일 교체(J6)·노트 보기 실패(P8)

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// P5: 분류 결과를 못 읽는 일(띄운 기계가 꺼짐·hc exec 실패)이 이어져도 triTimeout이 지나면 레인 실패 → 결정 필요 + 막힘 한 번.
// 그 안에는 지금처럼 다음 부름에 다시(분류 그대로·막힘 없음). 옛 판은 읽기 오류 갈래가 먼저 걸려 상한을 건너뛰어 영영 「띄움」이었다
func TestFix1212hsTriReadErrTimeout(t *testing.T) {
	r := newDRig(t)
	r.add(man("p5"))
	r.run()
	open := r.triOpen()
	if len(open) != 1 {
		t.Fatalf("분류 하나: %v", open)
	}
	for n := range open { // 결과 자리가 폴더 — 읽기가 늘 실패(EISDIR)
		if err := os.MkdirAll(filepath.Join(os.Getenv("HOME"), triRel(n)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	out := r.run()
	if st, _ := r.status("p5"); st != "분류" || len(r.lane()) != 0 || !strings.Contains(out, "결과를 못 읽음") {
		t.Fatalf("상한 안: 분류 그대로·막힘 없음: %s %v\n%s", st, r.lane(), out)
	}
	r.sql("UPDATE defect_acts SET at = at - 5*3600 WHERE act LIKE 'tri:%';")
	out = r.run()
	if st, _ := r.status("p5"); st != "결정 필요" {
		t.Fatalf("상한 지남: 결정 필요여야 — %s\n%s", st, out)
	}
	if l := r.lane(); len(l) != 1 || l[0][1] != "막힘" || !strings.Contains(strings.Join(l[0], " "), "결과를 4h0m0s 동안 못 읽음") {
		t.Errorf("막힘 한 번(못 읽음 까닭): %v", l)
	}
	r.run()
	if len(r.lane()) != 1 {
		t.Errorf("다시 불러도 막힘 한 번: %v", r.lane())
	}
}

// J1: 요청을 받은편지에 놓은 뒤 「보냄」 앞에서 멈췄고 그사이 사람이 둠으로 정했으면, resume은 이름 기록을 지우지 않고 「보냄」으로 남긴다 —
// 지우면 결함이 다시 열릴 때 같은 이름(-1)을 다시 지어 post가 「이미 놓임」으로 아무것도 안 쓰고 옛 done/<이름>.md가 새 결함을 닫았다
func TestFixHsResumePostedKeepsName(t *testing.T) {
	r := newDRig(t)
	r.add(man("j1"))
	k := askJSON(t, "SELECT k FROM defects WHERE sig = 'j1'")[0]["k"].(string)
	name := "ht-dfx-" + k[:6] + "-1"
	r.sql(fmt.Sprintf("CREATE TABLE IF NOT EXISTS defect_acts(k TEXT NOT NULL, act TEXT NOT NULL, at INTEGER NOT NULL, name TEXT NOT NULL DEFAULT '', "+
		"state TEXT NOT NULL DEFAULT '', kind TEXT NOT NULL DEFAULT '', note TEXT NOT NULL DEFAULT '', PRIMARY KEY(k, act)); "+
		"INSERT INTO defect_acts VALUES('%s', 'req:%s', %d, '%s', '쓰는 중', '보통 herdr-tools', ''); "+
		"UPDATE defects SET status = '둠' WHERE k = '%s';", k, name, time.Now().Unix(), name, k))
	writeFile(t, r.inbox+"/"+name+".req", "project\therdr-tools\npriority\t보통\n") // 놓은 뒤 멈춤
	r.run()
	if a := askJSON(t, "SELECT state FROM defect_acts WHERE act = 'req:"+name+"'"); len(a) != 1 || a[0]["state"] != "보냄" {
		t.Fatalf("놓인 요청의 기록은 보냄으로 남아야: %v", a)
	}
	if st, _ := r.status("j1"); st != "둠" {
		t.Fatalf("사람이 정한 둠은 그대로: %s", st)
	}
	writeFile(t, r.inbox+"/done/"+name+".md", "결과: 넘김 이미 됨 abcdef12\n") // 옛 레인 결과
	r.run()
	r.sql("UPDATE defects SET status = '열림' WHERE k = '" + k + "';") // 다시 열림
	r.through(allNew)
	st, fl := r.status("j1")
	if want := "ht-dfx-" + k[:6] + "-2"; st != "레인" || fl != want {
		t.Fatalf("새 요청은 새 이름(%s)으로: %s %s · 받은편지 %v", want, st, fl, r.reqs())
	}
	r.run()
	if st, fl := r.status("j1"); st != "레인" {
		t.Errorf("옛 결과가 새 결함을 닫으면 안 됨: %s %s", st, fl)
	}
}

// J2: 요청을 놓은 뒤 장부에 적기 전에 사람이 상태를 바꿔 옮김이 무효가 되면(fix_lane 빈 채 「보냄」), 그 결함이 다시 열려도 앞 요청이 아직
// 받은편지에 있고 결과가 없는 동안은 두 번째 레인을 내지 않는다. 결과가 오면(받음) 그때 다시 나눈다
func TestFix1212hsSendMoveLost(t *testing.T) {
	r := newDRig(t)
	r.add(man("j2"))
	k := askJSON(t, "SELECT k FROM defects WHERE sig = 'j2'")[0]["k"].(string)
	ok := putFile
	putFile = func(p string, b []byte) error {
		err := ok(p, b)
		if strings.HasSuffix(p, ".req") { // 놓은 바로 뒤 사람이 decide keep
			r.sql("UPDATE defects SET status = '둠' WHERE k = '" + k + "';")
		}
		return err
	}
	r.through(allNew)
	putFile = ok
	first := r.reqs()
	if st, fl := r.status("j2"); len(first) != 1 || st != "둠" || fl != "" {
		t.Fatalf("요청 하나·둠·fix_lane 빈 값이어야(장면 만들기): %v %s %q", first, st, fl)
	}
	r.sql("UPDATE defects SET status = '열림' WHERE k = '" + k + "';") // 다시 열림
	nl := len(r.launches())
	for i := 0; i < 2; i++ {
		out := r.run()
		if g := r.reqs(); len(g) != 1 || len(r.launches()) != nl {
			t.Fatalf("부름 %d: 앞 요청이 도는 동안 두 번째 요청·분류 없음: %v 분류 %d→%d\n%s", i, g, nl, len(r.launches()), out)
		}
	}
	writeFile(t, r.inbox+"/done/"+first[0]+".md", "결과: 넘김 구조 필요 abcdef12\n")
	r.through(allNew)
	if g := r.reqs(); len(g) != 2 {
		t.Errorf("앞 요청 결과 뒤에는 다시 나눈다: %v", g)
	}
}

// J3: 상태 표의 줄바꿈 없는 끝 반쪽 줄(쓰는 중)은 넣지 않는다 — 다음 부름에 다 쓴 줄로 들어온다(backfill completeLines와 같은 규칙)
func TestFix1212hsEachLineHalf(t *testing.T) {
	d := t.TempDir()
	for _, c := range []struct {
		body string
		want []string
	}{
		{"a\nb\r\n\nhal", []string{"a", "b"}},
		{"a\nb\n", []string{"a", "b"}},
		{"half", nil},
		{"", nil},
	} {
		p := filepath.Join(d, "x.tsv")
		writeFile(t, p, c.body)
		var got []string
		if err := eachLine(p, func(l string) { got = append(got, l) }); err != nil {
			t.Fatal(err)
		}
		if strings.Join(got, "|") != strings.Join(c.want, "|") {
			t.Errorf("%q: %q (바람 %q)", c.body, got, c.want)
		}
	}
}

// J6: 원격 나눠 읽기 사이에 파일이 다른 판(더 큰 새 파일)으로 바뀌면 그 조각부터 버리고 그 앞까지만 — 옛 판 앞 조각과 새 판 뒤 조각을
// 이어 붙여 경계 줄이 섞이지 않는다(줄어든 때와 같은 규칙)
func TestFix1212hsRemoteReadReplaced(t *testing.T) {
	setup(t)
	root, bin := t.TempDir(), t.TempDir()
	writeFile(t, root+"/hc0", fakeHC)
	// 대역: 읽기 셋째 부름(크기·첫 조각 뒤 둘째 조각) 앞에 파일을 더 큰 새 파일로 바꿔 넣는다(넘기기·통째 다시 쓰기)
	writeFile(t, bin+"/hc", "#!/bin/sh\nn=$( (wc -l < \"$FAKE_HC_ROOT/calls\") 2>/dev/null || echo 0)\n"+
		"[ \"$n\" -eq 2 ] && [ -f \"$FAKE_HC_ROOT/new\" ] && mv \"$FAKE_HC_ROOT/new\" \"$FAKE_HC_ROOT/m1/f.log\"\nexec \"$FAKE_HC_ROOT/hc0\" \"$@\"\n")
	for _, f := range []string{root + "/hc0", bin + "/hc"} {
		if err := os.Chmod(f, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_HC_ROOT", root)
	oldLines := []string{"old-aaa", "old-bbb", "old-ccc", "old-ddd"}
	newLines := []string{"NEW-1111111111", "NEW-2222222222", "NEW-3333333333", "NEW-4444444444"}
	writeFile(t, root+"/m1/f.log", strings.Join(oldLines, "\n")+"\n")
	writeFile(t, root+"/new", strings.Join(newLines, "\n")+"\n")
	old := chunk
	chunk = 12
	defer func() { chunk = old }()
	b, err := remoteReader{"m1"}.read("f.log")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(root + "/new"); err == nil {
		t.Fatal("대역이 파일을 바꾸지 않았다(장면 만들기)")
	}
	known := map[string]bool{}
	for _, l := range append(oldLines, newLines...) {
		known[l] = true
	}
	for _, l := range completeLines(b) {
		if !known[l] {
			t.Errorf("섞인 줄 %q (읽은 것 %q)", l, b)
		}
	}
}

// 작업 중 발견: 원격 로그 폴더가 비었거나 이름 차례 맨 끝이 일반 파일이 아니면 목록 글이 종료 1로 끝나 그 기계 backfill 전체가 「못 넣음」이었다 —
// 이 기계 읽기(localReader.fails)처럼 빈 폴더는 빈 결과, 파일이 아닌 것은 건너뜀
func TestFixHsRemoteFailsEmptyDir(t *testing.T) {
	setup(t)
	root, bin := t.TempDir(), t.TempDir()
	writeFile(t, bin+"/hc", fakeHC)
	if err := os.Chmod(bin+"/hc", 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_HC_ROOT", root)
	if err := os.MkdirAll(root+"/m1/logs/empty", 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, root+"/m1/logs/mixed/a.log", "ok\n--- FAIL: TestA (1s)\n")
	if err := os.MkdirAll(root+"/m1/logs/mixed/zz-dir", 0o755); err != nil {
		t.Fatal(err)
	}
	for dir, want := range map[string]string{"logs/empty": "", "logs/mixed": "a.log=--- FAIL: TestA (1s)\n"} {
		got, err := remoteReader{"m1"}.fails(dir)
		if err != nil {
			t.Errorf("%s: %v", dir, err)
			continue
		}
		s := ""
		for n, v := range got {
			s += n + "=" + v
		}
		if s != want {
			t.Errorf("%s: %q (바람 %q)", dir, s, want)
		}
	}
}

// 작업 중 발견: 옛 꼴 감사 보고서의 코드 울타리 안 줄(셸 주석 「# …」·목록처럼 보이는 줄)은 절 머리·지적이 아니다 — 울타리 안 「#」 줄이
// 앞 차수 절을 끝내 그 아래 고쳐진 지적이 열림으로 들어갔다
func TestFix1212hsAuditFence(t *testing.T) {
	text := "# 감사\n## 앞 차수 지적 확인\n```sh\n# 앞 고침 확인\ngit log -1\n```\n### 낮음 1 — 앞 차수 것 — `cmd/x/a.go`\n" +
		"## 지적\n~~~\n### 높음 1 — 울타리 안 예시 — `cmd/x/b.go`\n~~~\n### 중간 1 — 진짜 지적 — `cmd/x/c.go`\n"
	fs, ok := parseAudit(text)
	if !ok || len(fs) != 2 {
		t.Fatalf("지적 둘(울타리 안 머리 빼고): %v %+v", ok, fs)
	}
	if !fs[0].fixed || fs[0].file != "cmd/x/a.go" {
		t.Errorf("앞 차수 절 안 지적은 고쳐짐: %+v", fs[0])
	}
	if fs[1].sev != "중간" || fs[1].fixed || fs[1].file != "cmd/x/c.go" {
		t.Errorf("울타리 뒤 지적: %+v", fs[1])
	}
}

// P8: 올리기 전 맞추기에서 git이 노트를 보지 못한 것(종료 1 「노트 없음」이 아닌 실패 — 저장소 잠금·손상·없어짐)은 노트가 사라진 것이 아니다 —
// 기록을 지우지 않고 「사라짐」 경고도 없이 다음 부름에 다시 맞춘다
func TestFix1212hsNotesShowFails(t *testing.T) {
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	r := newNotesRig(t)
	gitIn(t, r.work, "remote", "set-url", "origin", filepath.Join(r.workdir, "gone.git"))
	if o, _, _ := call(t, "", "notes"); !strings.Contains(o, "올리기 실패 1") {
		t.Fatalf("첫 부름:\n%s", o)
	}
	bin := t.TempDir()
	writeFile(t, bin+"/git", "#!/bin/sh\ncase \" $* \" in *\" --ref=hc-local show \"*) echo 'fatal: unable to read' >&2; exit 128 ;; esac\nexec "+real+" \"$@\"\n")
	if err := os.Chmod(bin+"/git", 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	o, _, _ := call(t, "", "notes")
	if strings.Contains(o, "노트가 사라짐") || !strings.Contains(o, "사라져 다시 0") {
		t.Fatalf("git 실패를 노트 사라짐으로 읽었다:\n%s", o)
	}
	if n := askJSON(t, "SELECT count(*) AS n FROM notes WHERE state = 'noted'"); n[0]["n"] != float64(2) {
		t.Fatalf("noted 기록이 지워짐: %v\n%s", n, o)
	}
}
