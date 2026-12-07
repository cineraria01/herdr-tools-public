package main

import (
	"os"
	"strings"
	"testing"
)

func TestStartCheckTrustStatusRace(t *testing.T) {
	origName, origSwait, origStrust, origStart, origFwait, origBorn := name, swait, strust, start, fwait, runBorn
	t.Cleanup(func() {
		name, swait, strust, start, fwait, runBorn = origName, origSwait, origStrust, origStart, origFwait, origBorn
	})

	trustScreen := "Accessing workspace:\n/tmp/rc\nDo you trust the contents of this project?\n> Yes, I trust this folder\n  No, exit\n"

	cases := []struct {
		name      string
		strust    string
		swait     string
		script    string
		wantRC    int
		wantStart string
		wantKeys  int
	}{
		{
			name:   "osc_before_tui_render",
			strust: "on",
			swait:  "5",
			script: `#!/bin/sh
cnt=$(cat "$STATE/gets" 2>/dev/null || echo 0)
keys=$(wc -l < "$STATE/keys" 2>/dev/null || echo 0)
case $1 in
get)
  cnt=$((cnt+1)); echo "$cnt" > "$STATE/gets"
  if [ "$keys" -ge 1 ]; then
    printf '{"address":"t1","created_ms":1,"cwd":"/r","name":"w","pid":12,"state":"live","status":{"app":"cli","state":"working"}}\n'
  else
    printf '{"address":"t1","created_ms":1,"cwd":"/r","name":"w","pid":12,"state":"live","status":{"app":"cli","kind":"permission","msg":"Trust this folder?","state":"blocked"}}\n'
  fi ;;
read)
  if [ "$cnt" -ge 2 ]; then
    cat "$STATE/trust"
  else
    printf '\n'
  fi ;;
keys)
  shift; echo "$*" >> "$STATE/keys" ;;
esac
exit 0
`,
			wantRC:    0,
			wantStart: "ok",
			wantKeys:  1,
		},
		{
			name:   "first_enter_dropped_retry_succeeds",
			strust: "on",
			swait:  "6",
			script: `#!/bin/sh
keys=$(wc -l < "$STATE/keys" 2>/dev/null || echo 0)
case $1 in
get)
  if [ "$keys" -ge 2 ]; then
    printf '{"address":"t1","created_ms":1,"cwd":"/r","name":"w","pid":12,"state":"live","status":{"app":"cli","state":"working"}}\n'
  else
    printf '{"address":"t1","created_ms":1,"cwd":"/r","name":"w","pid":12,"state":"live","status":{"app":"cli","kind":"permission","msg":"Trust this folder?","state":"blocked"}}\n'
  fi ;;
read)
  cat "$STATE/trust" ;;
keys)
  shift; echo "$*" >> "$STATE/keys" ;;
esac
exit 0
`,
			wantRC:    0,
			wantStart: "ok",
			wantKeys:  2,
		},
		{
			name:   "stays_blocked_caps_retries_and_fails",
			strust: "on",
			swait:  "5",
			script: `#!/bin/sh
case $1 in
get)
  printf '{"address":"t1","created_ms":1,"cwd":"/r","name":"w","pid":12,"state":"live","status":{"app":"cli","kind":"permission","msg":"Trust this folder?","state":"blocked"}}\n' ;;
read)
  cat "$STATE/trust" ;;
keys)
  shift; echo "$*" >> "$STATE/keys" ;;
esac
exit 0
`,
			wantRC:    5,
			wantStart: "no_status",
			wantKeys:  3,
		},
		{
			name:   "auto_trust_off_never_sends_keys_nor_ok",
			strust: "off",
			swait:  "2",
			script: `#!/bin/sh
case $1 in
get)
  printf '{"address":"t1","created_ms":1,"cwd":"/r","name":"w","pid":12,"state":"live","status":{"app":"cli","kind":"permission","msg":"Trust this folder?","state":"blocked"}}\n' ;;
read)
  cat "$STATE/trust" ;;
keys)
  shift; echo "$*" >> "$STATE/keys" ;;
esac
exit 0
`,
			wantRC:    5,
			wantStart: "no_status",
			wantKeys:  0,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := t.TempDir()
			if err := os.WriteFile(d+"/trust", []byte(trustScreen), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(d+"/hc", []byte(c.script), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("STATE", d)
			t.Setenv("PATH", d+":"+os.Getenv("PATH"))
			name, swait, strust, start, fwait, runBorn = "w", c.swait, c.strust, "", 0, ""

			rc := startCheck("t1")
			if rc != c.wantRC || start != c.wantStart {
				t.Fatalf("startCheck() = rc %d start=%q, want rc %d start=%q", rc, start, c.wantRC, c.wantStart)
			}
			b, _ := os.ReadFile(d + "/keys")
			lines := 0
			for _, ln := range strings.Split(strings.TrimSpace(string(b)), "\n") {
				if ln != "" {
					lines++
				}
			}
			if lines != c.wantKeys {
				t.Fatalf("keys count = %d (%q), want %d", lines, string(b), c.wantKeys)
			}
		})
	}
}

// grok 폴더 질문 실측 화면. 경로가 작업 폴더(cwd) 또는 읽기 사본과 같을 때만 키 y.
const grokTrustScreen = "Do you trust the contents of this directory?\n" +
	"  /tmp/hctmp.noindex/z9t4af/rc\n" +
	"Grok Build may run or modify contents in this directory,\n" +
	"        posing security risks.\n" +
	"    Yes, proceed                 y\n" +
	"    No, quit                     n\n" +
	"Grok Build  1.0.92\n"

func TestStartCheckGrokTrustPath(t *testing.T) {
	origName, origSwait, origStrust, origStart, origFwait, origBorn, origPoll := name, swait, strust, start, fwait, runBorn, poll
	origCwd, origCopy := cwd, readCopyDir
	t.Cleanup(func() {
		name, swait, strust, start, fwait, runBorn, poll = origName, origSwait, origStrust, origStart, origFwait, origBorn, origPoll
		cwd, readCopyDir = origCwd, origCopy
	})
	script := `#!/bin/sh
keys=$(wc -l < "$STATE/keys" 2>/dev/null || echo 0)
case $1 in
get)
  if [ "$keys" -ge 1 ]; then
    printf '{"address":"t1","created_ms":1,"cwd":"/r","name":"w","pid":12,"state":"live","status":{"app":"grok","state":"working"}}\n'
  else
    printf '{"address":"t1","created_ms":1,"cwd":"/r","name":"w","pid":12,"state":"live","status":{"app":"grok","kind":"permission","msg":"Trust this folder?","state":"blocked"}}\n'
  fi ;;
read)
  cat "$STATE/trust" ;;
keys)
  shift; echo "$*" >> "$STATE/keys" ;;
esac
exit 0
`
	run := func(t *testing.T, dir, copy string) (int, string) {
		t.Helper()
		d := t.TempDir()
		if err := os.WriteFile(d+"/trust", []byte(grokTrustScreen), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(d+"/hc", []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("STATE", d)
		t.Setenv("PATH", d+":"+os.Getenv("PATH"))
		name, swait, strust, start, fwait, runBorn, poll = "w", "1", "on", "", 0, "", "0.2"
		cwd, readCopyDir = dir, copy
		rc := startCheck("t1")
		b, _ := os.ReadFile(d + "/keys")
		return rc, string(b)
	}
	t.Run("read_copy", func(t *testing.T) {
		rc, keys := run(t, "/tmp/lane-wt", "/tmp/hctmp.noindex/z9t4af/rc")
		if rc != 0 || start != "ok" || !strings.Contains(keys, "y") || strings.Contains(keys, "down") {
			t.Fatalf("rc %d start %q keys %q, 바람 0 ok 키 y", rc, start, keys)
		}
	})
	t.Run("other_folder", func(t *testing.T) {
		rc, keys := run(t, "/tmp/other", "")
		if rc != 5 || strings.TrimSpace(keys) != "" {
			t.Fatalf("rc %d keys %q, 바람 5 키 없음", rc, keys)
		}
	})
}
