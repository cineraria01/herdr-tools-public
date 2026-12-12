package tests

// ht-audit-fix-1212 Ha S2·S3: hc-lane-wait-guard의 hc send·keys 받는 쪽 확인이 놓친 꼴.
// S2: 따옴표 밖 \+줄바꿈(줄 잇기)을 글자로 읽어 `hc send \⏎ t1 …`의 대상을 「줄바꿈」으로 잡았다(없는 터미널 → 통과).
// S3: 명령 자리 앞 글자에 ' " 가 없어 `zsh -lc 'hc send …'`·`"$HOME/.local/bin/hc" send …`는 경고도 없이 통과했다.

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFix1212haSendGuardForms(t *testing.T) {
	const hook = "hc-lane-wait-guard"
	T := t.TempDir()
	for _, d := range []string{"bin", "home", "get"} {
		if err := os.MkdirAll(filepath.Join(T, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// 가짜 hc(send_guard_test.go와 같은 꼴): get <주소> --json — get/<주소>.json, 없으면 not_found(종료 3)
	fake := `#!/bin/bash
[ "$1" = get ] && [ "$3" = --json ] || exit 9
f="$FAKE_DIR/$2"
[ -f "$f.json" ] || { echo '{"error":{"kind":"not_found","message":"no such terminal"}}' >&2; exit 3; }
cat "$f.json"
`
	files := map[string]string{
		"t1.json": `{"address":"t1","argv":["zsh","-l"],"created_ms":1,"cwd":"/u/repo","foreground":{"argv":["zsh","-l"],"cwd":"/u/repo","name":"zsh","pid":50980},"name":"wag","parent":null,"pid":50980,"state":"live","status":null,"turn":2}`,
		"t2.json": `{"address":"t2","argv":["zsh","-l"],"created_ms":1,"cwd":"/u/repo","foreground":{"argv":["/x/node","/x/agent.js","run"],"cwd":"/u/repo","name":"node","pid":57907},"name":"w","parent":null,"pid":50980,"state":"live","status":{"app":"claude-code","state":"idle"},"turn":0}`,
	}
	if err := os.WriteFile(filepath.Join(T, "bin", "hc"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	for n, b := range files {
		if err := os.WriteFile(filepath.Join(T, "get", n), []byte(b), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		name, cmd string
		want      int
	}{
		{"S2 대상 앞 줄 잇기", "hc send \\\n  t1 \"다음 일\"", 2},
		{"S2 hc와 send 사이 줄 잇기", "hc \\\n send t1 hi", 2},
		{"S2 keys 줄 잇기", "hc keys \\\n\tt1 Enter", 2},
		{"S2 줄 잇기 뒤 에이전트", "hc send \\\n  t2 hi", 0},
		{"S3 zsh -lc 글", "zsh -lc 'hc send t1 hi'", 2},
		{"S3 bash -c 큰따옴표 글", `bash -c "hc keys t1 Enter"`, 2},
		{"S3 bash -l -c 경로 hc", "bash -l -c '~/.local/bin/hc send t1 x'", 2},
		{"S3 eval 글", "eval 'hc send t1 x'", 2},
		{"S3 따옴표로 감싼 경로 hc", `"$HOME/.local/bin/hc" send t1 hi`, 2},
		{"S3 따옴표로 감싼 hc", `'hc' send t1 hi`, 2},
		{"S3 zsh -lc 에이전트", "zsh -lc 'hc send t2 hi'", 0},
		{"S3 따옴표 안 글은 그대로 통과", `grep -n "hc send t1" notes.md`, 0},
		{"S3 grep -c 패턴은 그대로 통과", `grep -c 'hc send t1' notes.md`, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			env := envWith(nil, "HOME="+filepath.Join(T, "home"), "PATH="+filepath.Join(T, "bin")+":/usr/bin:/bin", "FAKE_DIR="+filepath.Join(T, "get"))
			rc, out, errOut := runHook(t, hook, bashInput(c.cmd), env, "")
			if rc != c.want {
				t.Errorf("rc=%d, want %d err=[%s] out=[%s]", rc, c.want, errOut, out)
			}
		})
	}
}
