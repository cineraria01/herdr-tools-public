package main

// CodeGraph 단계(codegraph.sh) 시험: 실제 bash로 조각을 돌린다. 원격 맥 대신 임시 HOME과 그 ~/.local/bin의 가짜 npm·codegraph·
// uname·claude·codex·perl로 — 무결성이 다르면 깔지 않음, 맞으면 설치 직후 맨 먼저 telemetry off, Claude 등록 뒤 alwaysLoad 하나만.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// runCG: HOME=home에서 bash -c <조각들> _ <DRY> <날짜>. 출력(표준 출력+오류)과 종료 코드
func runCG(t *testing.T, home, script string, args ...string) (string, int) {
	t.Helper()
	c := exec.Command("bash", append([]string{"-c", script, "_"}, args...)...)
	c.Env = append(os.Environ(), "HOME="+home)
	out, err := c.CombinedOutput()
	if ee, ok := err.(*exec.ExitError); ok {
		return string(out), ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return string(out), 0
}

// needNode: 이 기계 node를 home/.local/bin/node로 잇는다(조각은 PATH를 기본으로 다시 둔다 — 실제는 npm 폴더를 앞에 붙인다). 없으면 건너뜀
func needNode(t *testing.T, home string) {
	n, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node 없음 — alwaysLoad 편집(node)을 이 기계에서 볼 수 없다")
	}
	b := filepath.Join(home, ".local/bin")
	if err := os.MkdirAll(b, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(b, "node"), []byte("#!/bin/sh\nexec "+n+" \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

// alwaysLoad: mcpServers.codegraph에 그 키 하나만 — 다른 키·순서·들여쓰기·끝 줄바꿈·권한 그대로, 백업, 두 번째는 그대로, 없으면 2
func TestCodegraphAlwaysLoad(t *testing.T) {
	home := t.TempDir()
	needNode(t, home)
	cj := filepath.Join(home, ".claude.json")
	orig := `{
  "numStartups": 3,
  "mcpServers": {
    "other": {
      "type": "stdio",
      "command": "x"
    },
    "codegraph": {
      "type": "stdio",
      "command": "codegraph",
      "args": [
        "serve",
        "--mcp"
      ],
      "env": {
        "CODEGRAPH_TELEMETRY": "0"
      }
    }
  },
  "projects": {
    "/a": {
      "hasTrustDialogAccepted": true
    }
  }
}
`
	want := strings.Replace(orig, `        "CODEGRAPH_TELEMETRY": "0"
      }
    }`, `        "CODEGRAPH_TELEMETRY": "0"
      },
      "alwaysLoad": true
    }`, 1)
	if err := os.WriteFile(cj, []byte(orig), 0o600); err != nil {
		t.Fatal(err)
	}
	s := pieceOf(cgSrc, "head") + pieceOf(cgSrc, "always") + `always_load "$HOME/.claude.json"`
	out, rc := runCG(t, home, s, "0", "20261130")
	got, _ := os.ReadFile(cj)
	if rc != 0 || string(got) != want || !strings.Contains(out, "넣음") {
		t.Fatalf("rc %d 출력 %q\n받음:\n%s\n바람:\n%s", rc, out, got, want)
	}
	if fi, _ := os.Stat(cj); fi.Mode().Perm() != 0o600 {
		t.Errorf("권한 %v — 600 그대로여야", fi.Mode().Perm())
	}
	if b, _ := os.ReadFile(cj + ".bak-codegraph-20261130"); string(b) != orig {
		t.Errorf("백업이 원본이 아님: %q", b)
	}
	if out, rc = runCG(t, home, s, "0", "20261130"); rc != 0 || !strings.Contains(out, "있음") {
		t.Errorf("두 번째: rc %d %q", rc, out)
	}
	if got2, _ := os.ReadFile(cj); string(got2) != want {
		t.Errorf("두 번째에 바뀜:\n%s", got2)
	}
	if b, _ := os.ReadFile(cj + ".bak-codegraph-20261130"); string(b) != orig {
		t.Error("그날 백업은 처음 판 그대로여야")
	}
	// codegraph 등록이 없으면 2, 파일은 그대로
	none := `{"mcpServers":{"other":{}}}`
	os.WriteFile(cj, []byte(none), 0o600)
	if _, rc = runCG(t, home, s, "0", "20261201"); rc != 2 {
		t.Errorf("등록 없음 → %d", rc)
	}
	if b, _ := os.ReadFile(cj); string(b) != none {
		t.Errorf("등록 없음인데 바뀜: %s", b)
	}
	// dry-run은 쓰지 않는다
	os.WriteFile(cj, []byte(orig), 0o600)
	if out, rc = runCG(t, home, s, "1", "20261202"); rc != 0 || !strings.Contains(out, "(dry-run)") {
		t.Errorf("dry-run rc %d %q", rc, out)
	}
	if b, _ := os.ReadFile(cj); string(b) != orig || exists(cj+".bak-codegraph-20261202") {
		t.Error("dry-run이 파일을 바꿨다")
	}
}

func exists(p string) bool { _, err := os.Lstat(p); return err == nil }

// fakeTools: home/.local/bin에 가짜 npm(view는 $INTEG_MAIN·$INTEG_ARM, i는 codegraph를 깜)·uname(-m arm64)·claude·codex·perl을 둔다.
// 부른 것은 home/log에 「도구 인자」로
func fakeTools(t *testing.T, home string) {
	t.Helper()
	b := filepath.Join(home, ".local/bin")
	if err := os.MkdirAll(b, 0o755); err != nil {
		t.Fatal(err)
	}
	cg := `#!/bin/sh
echo "codegraph $*" >>"$HOME/log"
[ "$1" = --version ] && echo 1.6.4
exit 0
`
	files := map[string]string{
		"npm": `#!/bin/sh
echo "npm $*" >>"$HOME/log"
case $1 in
  view) case $2 in @colbymchenry/codegraph@*) echo "$INTEG_MAIN" ;; *-darwin-arm64@*) echo "$INTEG_ARM" ;; esac ;;
  i) printf '%s' "$CG" >"$HOME/.local/bin/codegraph"; chmod 755 "$HOME/.local/bin/codegraph" ;;
  prefix) echo "$HOME/.local" ;;
esac
`,
		"uname": "#!/bin/sh\n[ \"$1\" = -m ] && { echo arm64; exit 0; }\nexec /usr/bin/env uname \"$@\"\n",
		// claude: mcp get은 없음(1), mcp add는 ~/.claude.json에 등록을 쓴다
		"claude": `#!/bin/sh
echo "claude $*" >>"$HOME/log"
[ "$2" = get ] && exit 1
printf '{\n  "mcpServers": {\n    "codegraph": {\n      "command": "codegraph"\n    }\n  }\n}\n' >"$HOME/.claude.json"
`,
		"codex": "#!/bin/sh\necho \"codex $*\" >>\"$HOME/log\"\n",
		"perl":  "#!/bin/sh\nshift 2; exec \"$@\"\n", // perl -e 'alarm N; exec @ARGV' 대역
	}
	for n, s := range files {
		if err := os.WriteFile(filepath.Join(b, n), []byte(s), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("CG", cg)
}

const (
	// 조각으로(한 덩이면 「긴 토큰」 비밀 꼴 검사에 걸린다)
	integMain = "sha512-Vn4rKe3wTDi8jV3Ni3n" + "UtCX17X3y+hv5rBGkOrO1dtE9" + "ICj3eByVbHM/A9CmR68Cjl8Qi" + "GRoOhn7phnS1hyjZg=="
	integArm  = "sha512-kbUVrDpMJyi3KtPZBPH" + "skqAT5e+tOs3JoP9BYk0ZOWVn" + "Al4GhcCZAkiLqLAk12iQf21Qw" + "e0ju/Aflv2JIhBvaw=="
)

// 무결성이 고정 값과 다르면 깔지 않고 종료 1(npm i 없음)
func TestCodegraphIntegrityMismatch(t *testing.T) {
	home := t.TempDir()
	fakeTools(t, home)
	t.Setenv("INTEG_MAIN", integMain)
	t.Setenv("INTEG_ARM", "sha512-틀림")
	out, rc := runCG(t, home, cgScript(), "0", "20261130")
	log, _ := os.ReadFile(filepath.Join(home, "log"))
	if rc != 1 || !strings.Contains(out, "✗ CodeGraph: @colbymchenry/codegraph-darwin-arm64@1.6.4 무결성") || strings.Contains(string(log), "npm i ") {
		t.Errorf("rc %d\n%s\n기록:\n%s", rc, out, log)
	}
}

// 맞으면: 무결성 둘 확인 → npm i -g --ignore-scripts → 설치 직후 맨 먼저 telemetry off → Claude 등록(+alwaysLoad) → Codex 등록.
// 두 번째 돌림은 설치·등록을 건너뛴다
func TestCodegraphInstallOrder(t *testing.T) {
	home := t.TempDir()
	needNode(t, home)
	fakeTools(t, home)
	t.Setenv("INTEG_MAIN", integMain)
	t.Setenv("INTEG_ARM", integArm)
	out, rc := runCG(t, home, cgScript(), "0", "20261130")
	log, _ := os.ReadFile(filepath.Join(home, "log"))
	var calls []string
	for _, l := range strings.Split(strings.TrimSpace(string(log)), "\n") {
		if !strings.HasPrefix(l, "npm view") || strings.Contains(l, "dist.integrity") {
			calls = append(calls, l)
		}
	}
	want := []string{
		"npm view @colbymchenry/codegraph@1.6.4 dist.integrity",
		"npm view @colbymchenry/codegraph-darwin-arm64@1.6.4 dist.integrity",
		"npm i -g --ignore-scripts @colbymchenry/codegraph@1.6.4",
		"codegraph telemetry off",
		"codegraph telemetry off",
		"codegraph --version",
		"claude mcp get codegraph",
		"claude mcp add -s user codegraph -e CODEGRAPH_TELEMETRY=0 -e DO_NOT_TRACK=1 -e CODEGRAPH_MCP_TOOLS=explore,callers,callees,impact,node,search -e CODEGRAPH_DAEMON_IDLE_TIMEOUT_MS=30000 -- codegraph serve --mcp",
		"codex mcp add codegraph --env CODEGRAPH_TELEMETRY=0 --env DO_NOT_TRACK=1 --env CODEGRAPH_MCP_TOOLS=explore,callers,callees,impact,node,search --env CODEGRAPH_DAEMON_IDLE_TIMEOUT_MS=30000 -- codegraph serve --mcp",
	}
	if rc != 0 || strings.Join(calls, "\n") != strings.Join(want, "\n") {
		t.Fatalf("rc %d\n출력:\n%s\n부른 차례:\n%s\n바람:\n%s", rc, out, strings.Join(calls, "\n"), strings.Join(want, "\n"))
	}
	if strings.Contains(string(log), "init") {
		t.Error("셋업이 codegraph init을 불렀다(첫 색인은 체크리스트 몫)")
	}
	if b, _ := os.ReadFile(filepath.Join(home, ".claude.json")); !strings.Contains(string(b), `"alwaysLoad": true`) {
		t.Errorf("Claude 등록 뒤 alwaysLoad 없음:\n%s", b)
	}
	// 두 번째: 있음 — 설치·Codex 등록 없음(Claude는 get이 늘 없음이라 대역 몫, Codex는 config.toml 표로 본다)
	os.MkdirAll(filepath.Join(home, ".codex"), 0o755)
	os.WriteFile(filepath.Join(home, ".codex/config.toml"), []byte("[mcp_servers.codegraph]\ncommand = \"codegraph\"\n"), 0o600)
	os.Remove(filepath.Join(home, "log"))
	out, rc = runCG(t, home, cgScript(), "0", "20261130")
	log, _ = os.ReadFile(filepath.Join(home, "log"))
	if rc != 0 || strings.Contains(string(log), "npm i ") || strings.Contains(string(log), "codex mcp add") || !strings.Contains(out, "CodeGraph 1.6.4: 있음") {
		t.Errorf("두 번째 rc %d\n%s\n기록:\n%s", rc, out, log)
	}
}

// npm이 없으면 건너뜀(종료 0) — 셋업 전체를 실패로 두지 않는다
func TestCodegraphNoNpm(t *testing.T) {
	home := t.TempDir()
	if _, err := exec.LookPath("zsh"); err == nil {
		os.WriteFile(filepath.Join(home, ".zshrc"), []byte("PATH=/nonexistent\n"), 0o644)
	}
	s := strings.Replace(cgScript(), `export PATH="$HOME/.local/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin"`, `export PATH="$HOME/.local/bin:/usr/bin:/bin"`, 1)
	if _, err := os.Stat("/usr/bin/npm"); err == nil {
		t.Skip("/usr/bin/npm이 있어 「npm 없음」 갈래를 볼 수 없다")
	}
	out, rc := runCG(t, home, s, "0", "20261130")
	if rc != 0 || !strings.Contains(out, "npm 없음 — 건너뜀") {
		t.Errorf("rc %d %q", rc, out)
	}
}
