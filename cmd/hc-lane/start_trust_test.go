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
