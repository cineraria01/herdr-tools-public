package main

import (
	"os"
	"testing"

	"herdr-tools/internal/tri"
)

func TestStartStateAuthBlocked(t *testing.T) {
	origWait, origPoll, origRun := WAIT, POLL, START_RUN
	t.Cleanup(func() { WAIT, POLL, START_RUN = origWait, origPoll, origRun })
	WAIT, POLL = 2, 1

	cases := []struct {
		name       string
		statusJSON string
		want       tri.State
	}{
		{"blocked_kind_auth", `{"app":"cli","kind":"auth","msg":"Sign in to CLI","state":"blocked"}`, tri.No},
		{"blocked_no_kind", `{"app":"cli","state":"blocked"}`, tri.Yes},
		{"working", `{"app":"cli","state":"working"}`, tri.Yes},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := t.TempDir()
			getJSON := `{"address":"m1/t1","created_ms":1796414449873,"cwd":"/r","name":"w","pid":12,"state":"live","status":` + c.statusJSON + `}`
			hc := "#!/bin/sh\ncase $1 in\nget) printf '%s\\n' '" + getJSON + "' ;;\nesac\nexit 0\n"
			if err := os.WriteFile(d+"/hc", []byte(hc), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", d+":"+os.Getenv("PATH"))
			START_RUN = ""
			if got := startState("m1/t1", "w"); got != c.want {
				t.Fatalf("startState() = %v, want %v", got, c.want)
			}
		})
	}

	t.Run("transient_auth_recovers_to_working", func(t *testing.T) {
		WAIT, POLL = 4, 1
		d := t.TempDir()
		cntFile := d + "/cnt"
		hc := "#!/bin/sh\n" +
			"case $1 in\n" +
			"get)\n" +
			"  n=0; [ -f '" + cntFile + "' ] && n=$(cat '" + cntFile + "')\n" +
			"  n=$((n + 1)); printf '%d' \"$n\" > '" + cntFile + "'\n" +
			"  if [ \"$n\" -le 1 ]; then\n" +
			"    printf '{\"address\":\"m1/t1\",\"created_ms\":1796414449873,\"cwd\":\"/r\",\"name\":\"w\",\"pid\":12,\"state\":\"live\",\"status\":{\"app\":\"cli\",\"kind\":\"auth\",\"msg\":\"Sign in required\",\"state\":\"blocked\"}}\\n'\n" +
			"  else\n" +
			"    printf '{\"address\":\"m1/t1\",\"created_ms\":1796414449873,\"cwd\":\"/r\",\"name\":\"w\",\"pid\":12,\"state\":\"live\",\"status\":{\"app\":\"cli\",\"state\":\"working\"}}\\n'\n" +
			"  fi\n" +
			"  ;;\n" +
			"esac\nexit 0\n"
		if err := os.WriteFile(d+"/hc", []byte(hc), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", d+":"+os.Getenv("PATH"))
		START_RUN = ""
		if got := startState("m1/t1", "w"); got != tri.Yes {
			t.Fatalf("startState() = %v, want tri.Yes", got)
		}
	})
}
