package main

import (
	"os"
	"testing"
)

func TestStartCheckAuthBlocked(t *testing.T) {
	origName, origSwait, origStrust, origStart, origFwait, origBorn := name, swait, strust, start, fwait, runBorn
	t.Cleanup(func() {
		name, swait, strust, start, fwait, runBorn = origName, origSwait, origStrust, origStart, origFwait, origBorn
	})

	cases := []struct {
		name       string
		statusJSON string
		wantRC     int
		wantStart  string
		wantAuth   string
	}{
		{
			name:       "blocked_kind_auth_sign_in",
			statusJSON: `{"app":"cli","kind":"auth","msg":"Sign in to CLI","state":"blocked"}`,
			wantRC:     6,
			wantStart:  "login",
			wantAuth:   "Sign in to",
		},
		{
			name:       "blocked_kind_auth_custom_msg",
			statusJSON: `{"app":"cli","kind":"auth","msg":"custom secret_token_12345","state":"blocked"}`,
			wantRC:     6,
			wantStart:  "login",
			wantAuth:   "status.kind=auth",
		},
		{
			name:       "blocked_msg_sign_in_no_kind",
			statusJSON: `{"app":"cli","msg":"Sign in to continue","state":"blocked"}`,
			wantRC:     6,
			wantStart:  "login",
			wantAuth:   "Sign in to",
		},
		{
			name:       "blocked_no_auth_passes_as_status",
			statusJSON: `{"app":"cli","state":"blocked"}`,
			wantRC:     0,
			wantStart:  "ok",
		},
		{
			name:       "working_passes",
			statusJSON: `{"app":"cli","kind":"auth","msg":"Sign in to CLI","state":"working"}`,
			wantRC:     0,
			wantStart:  "ok",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := t.TempDir()
			getJSON := `{"address":"m1/t1","created_ms":1796414449873,"cwd":"/r","name":"w","pid":12,"state":"live","status":` + c.statusJSON + `}`
			hc := "#!/bin/sh\ncase $1 in\n" +
				"get) printf '%s\\n' '" + getJSON + "' ;;\n" +
				"read) printf 'ctrl+q  quit\\n' ;;\n" +
				"esac\nexit 0\n"
			if err := os.WriteFile(d+"/hc", []byte(hc), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", d+":"+os.Getenv("PATH"))
			name, swait, strust, start, fwait, runBorn = "w", "2", "on", "", 0, ""

			if c.wantAuth != "" {
				if pr, msg := startPoll("m1/t1"); pr != spAuth || msg != c.wantAuth {
					t.Fatalf("startPoll() = (%v, %q), want (spAuth, %q)", pr, msg, c.wantAuth)
				}
			}
			rc := startCheck("m1/t1")
			if rc != c.wantRC || start != c.wantStart {
				t.Fatalf("startCheck() = rc %d start=%q, want rc %d start=%q", rc, start, c.wantRC, c.wantStart)
			}
		})
	}
}

func TestStartCheckAuthTransientRecover(t *testing.T) {
	origName, origSwait, origStrust, origStart, origFwait, origBorn := name, swait, strust, start, fwait, runBorn
	t.Cleanup(func() {
		name, swait, strust, start, fwait, runBorn = origName, origSwait, origStrust, origStart, origFwait, origBorn
	})

	t.Run("transient_auth_then_trust_then_working", func(t *testing.T) {
		d := t.TempDir()
		cntFile := d + "/cnt"
		keyFile := d + "/keys"
		hc := "#!/bin/sh\n" +
			"case $1 in\n" +
			"get)\n" +
			"  n=0; [ -f '" + cntFile + "' ] && n=$(cat '" + cntFile + "')\n" +
			"  n=$((n + 1)); printf '%d' \"$n\" > '" + cntFile + "'\n" +
			"  if [ \"$n\" -le 2 ]; then\n" +
			"    printf '{\"address\":\"m1/t1\",\"created_ms\":1796414449873,\"cwd\":\"/r\",\"name\":\"w\",\"pid\":12,\"state\":\"live\",\"status\":{\"app\":\"cli\",\"kind\":\"auth\",\"msg\":\"Sign in required\",\"state\":\"blocked\"}}\\n'\n" +
			"  elif [ -f '" + keyFile + "' ]; then\n" +
			"    printf '{\"address\":\"m1/t1\",\"created_ms\":1796414449873,\"cwd\":\"/r\",\"name\":\"w\",\"pid\":12,\"state\":\"live\",\"status\":{\"app\":\"cli\",\"state\":\"working\"}}\\n'\n" +
			"  else\n" +
			"    printf '{\"address\":\"m1/t1\",\"created_ms\":1796414449873,\"cwd\":\"/r\",\"name\":\"w\",\"pid\":12,\"state\":\"live\",\"status\":{\"app\":\"cli\",\"kind\":\"permission\",\"msg\":\"Trust this folder?\",\"state\":\"blocked\"}}\\n'\n" +
			"  fi\n" +
			"  ;;\n" +
			"read)\n" +
			"  printf 'Do you trust the contents of this project?\\n> Yes, I trust this folder\\n  No, exit\\n'\n" +
			"  ;;\n" +
			"keys)\n" +
			"  printf '%s\\n' \"$*\" >> '" + keyFile + "'\n" +
			"  ;;\n" +
			"esac\nexit 0\n"
		if err := os.WriteFile(d+"/hc", []byte(hc), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", d+":"+os.Getenv("PATH"))
		name, swait, strust, start, fwait, runBorn = "w", "6", "on", "", 0, ""

		rc := startCheck("m1/t1")
		if rc != 0 || start != "ok" {
			t.Fatalf("startCheck() = rc %d start=%q, want rc 0 start=ok", rc, start)
		}
		if _, err := os.Stat(keyFile); err != nil {
			t.Fatalf("expected trust keys to be sent after transient auth: %v", err)
		}
	})

	t.Run("transient_auth_then_idle", func(t *testing.T) {
		d := t.TempDir()
		cntFile := d + "/cnt"
		hc := "#!/bin/sh\n" +
			"case $1 in\n" +
			"get)\n" +
			"  n=0; [ -f '" + cntFile + "' ] && n=$(cat '" + cntFile + "')\n" +
			"  n=$((n + 1)); printf '%d' \"$n\" > '" + cntFile + "'\n" +
			"  if [ \"$n\" -le 2 ]; then\n" +
			"    printf '{\"address\":\"m1/t1\",\"created_ms\":1796414449873,\"cwd\":\"/r\",\"name\":\"w\",\"pid\":12,\"state\":\"live\",\"status\":{\"app\":\"cli\",\"kind\":\"auth\",\"msg\":\"Sign in required\",\"state\":\"blocked\"}}\\n'\n" +
			"  else\n" +
			"    printf '{\"address\":\"m1/t1\",\"created_ms\":1796414449873,\"cwd\":\"/r\",\"name\":\"w\",\"pid\":12,\"state\":\"live\",\"status\":{\"app\":\"cli\",\"state\":\"idle\"}}\\n'\n" +
			"  fi\n" +
			"  ;;\n" +
			"read)\n" +
			"  printf 'ready\\n'\n" +
			"  ;;\n" +
			"esac\nexit 0\n"
		if err := os.WriteFile(d+"/hc", []byte(hc), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", d+":"+os.Getenv("PATH"))
		name, swait, strust, start, fwait, runBorn = "w", "5", "on", "", 0, ""

		rc := startCheck("m1/t1")
		if rc != 0 || start != "ok" {
			t.Fatalf("startCheck() = rc %d start=%q, want rc 0 start=ok", rc, start)
		}
	})
}
