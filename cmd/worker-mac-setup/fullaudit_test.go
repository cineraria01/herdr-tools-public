package main

// 2026-12-07 전수조사(ht-full-audit-fix) 36·37 실패 시험: 원격 본문 풀기는 맥·리눅스 공통 base64 -d, CodeGraph 링크는 끊긴 링크가
// 있어도 바로잡고, 원격 자동 단계는 현행 코어(--hc-launchd, launchd gui 작업)를 알아봐 살아 있는 코어를 끊지 않는다.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// gnuBase64: dir에 GNU 꼴 base64(-D 모름, -d·--decode만)를 둔다
func gnuBase64(t *testing.T, dir string) {
	t.Helper()
	real, err := exec.LookPath("base64")
	if err != nil {
		t.Fatal(err)
	}
	body := "#!/bin/sh\ncase ${1-} in -D) echo \"base64: invalid option -- 'D'\" >&2; exit 1 ;; -d|--decode) shift; set -- --decode \"$@\" ;; esac\nexec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, "base64"), []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
}

// [36] 원격 명령이 -D(맥 전용)가 아니라 공통 -d로 푼다 — GNU base64만 있는 원격에서도 본문이 돈다
func TestRemoteCmdPortableBase64(t *testing.T) {
	d := t.TempDir()
	gnuBase64(t, d)
	sh := exec.Command("/bin/sh", "-c", remoteCmd(`printf '%s|%s' "$1" "$2"`, "a", "b"))
	sh.Env = append(os.Environ(), "PATH="+d+":"+os.Getenv("PATH"))
	out, err := sh.CombinedOutput()
	if err != nil || string(out) != "a|b" {
		t.Errorf("GNU base64 원격: %v %q", err, out)
	}
}

// [36] ~/.local/bin/codegraph가 끊긴 링크(옛 nvm 판을 지움)여도 새 npm 폴더로 다시 잇는다 — ln -s는 「File exists」로 실패했다
func TestCodegraphBrokenLink(t *testing.T) {
	home := t.TempDir()
	nb := filepath.Join(home, "nvm/bin")
	lb := filepath.Join(home, ".local/bin")
	for _, p := range []string{nb, lb} {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(nb, "npm"), []byte("#!/bin/sh\n[ \"$1\" = prefix ] && echo \""+home+"/nvm\"\nexit 0\n"), 0o755)
	os.WriteFile(filepath.Join(nb, "codegraph"), []byte("#!/bin/sh\n[ \"$1\" = --version ] && echo 1.6.4\nexit 0\n"), 0o755)
	if err := os.Symlink(filepath.Join(home, "gone/bin/codegraph"), filepath.Join(lb, "codegraph")); err != nil {
		t.Fatal(err)
	}
	// npm은 기본 PATH 밖(nvm) — 조각은 command -v npm이 없으면 zsh 로그인 셸에서 찾는다. 시험은 그 자리를 nvm 폴더로 바꾼다
	s := strings.Replace(pieceOf(cgSrc, "head")+pieceOf(cgSrc, "install"),
		`npm=$(command -v npm ||`, `npm=$(echo "$HOME/nvm/bin/npm" ||`, 1)
	out, rc := runCG(t, home, s, "0", "20261207")
	got, err := os.Readlink(filepath.Join(lb, "codegraph"))
	if rc != 0 || err != nil || got != filepath.Join(home, "nvm/bin/codegraph") {
		t.Errorf("rc %d 링크 %q(%v)\n%s", rc, got, err, out)
	}
}

// coreRemote: remote.sh를 임시 HOME에서(DRY 0) — 코어는 현행 「herdr-core --hc-launchd」(launchd gui 작업, asid가 Dock과 다름),
// 살아 있는 터미널 3. 부른 hc·launchctl은 log에
func coreRemote(t *testing.T, ps, coreName string) (string, string) {
	t.Helper()
	home := t.TempDir()
	b := filepath.Join(home, ".local/bin")
	os.MkdirAll(b, 0o755)
	log := filepath.Join(home, "log")
	w := func(n, body string) { os.WriteFile(filepath.Join(b, n), []byte("#!/bin/sh\n"+body+"\n"), 0o755) }
	// pgrep: -x Dock은 123, -f는 가짜 프로세스 목록(PS)을 그 패턴(확장 정규식)으로 걸러 77
	w("pgrep", `[ "$1" = -x ] && { echo 123; exit 0; }
[ "$1" = -f ] && printf '%s\n' "$PS" | grep -qE -- "$2" && { echo 77; exit 0; }
exit 1`)
	w("launchctl", `case "$1 $2" in
  "print pid/123") echo "asid = 5" ;;
  "print pid/77") echo "asid = 9"; echo "name = $CORE_NAME" ;;
  "print gui/"*) exit 0 ;;
  *) echo "launchctl $*" >>"$LOG" ;;
esac`)
	w("herdr-core", `echo '{"live":3}'`)
	w("hc", `echo "hc $*" >>"$LOG"`)
	w("jq", `exit 1`)
	w("perl", `exit 0`) // Chrome 첫 실행(perl alarm으로 감싼 진짜 Chrome)이 이 기계에서 뜨지 않게
	c := exec.Command("bash", "-c", "TRUST='' SLOTS_FILE='';"+remote, "_", "0", "1", "20261207")
	c.Env = append(os.Environ(), "HOME="+home, "LOG="+log, "PS="+ps, "CORE_NAME="+coreName)
	out, _ := c.CombinedOutput()
	return string(out), readF(log)
}

// [37] 현행 --hc-launchd 코어(launchd gui 작업)는 「이미 GUI 문맥」 — 옛 판은 「herdr-core serve」만 찾아 코어가 없다고 보고
// hc server stop·kickstart로 살아 있는 레인 터미널을 끊었다
func TestRemoteCoreHcLaunchd(t *testing.T) {
	out, log := coreRemote(t, "/u/.local/bin/herdr-core --hc-launchd /tmp/hc-launchd-1/ready", "dev.herdr.core.1.2")
	if !strings.Contains(out, "코어: 이미 GUI 문맥") || strings.Contains(log, "server stop") || strings.Contains(log, "kickstart") {
		t.Errorf("현행 코어를 못 알아봄:\n%s\n기록:\n%s", out, log)
	}
	// SSH 문맥 serve(launchd 작업 아님)에 터미널이 살아 있으면 그대로 두고 알린다(기존 계약)
	out, log = coreRemote(t, "/u/.local/bin/herdr-core serve", "com.openssh.sshd.x")
	if !strings.Contains(out, "살아 있는 터미널이 3개라 다시 띄우지 않는다") || strings.Contains(log, "server stop") {
		t.Errorf("SSH 문맥 코어:\n%s\n기록:\n%s", out, log)
	}
}
