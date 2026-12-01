package toolcfg

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"herdr-tools/internal/tri"
)

// 가짜 hc machine ls(실제 꼴: machines[].name·state, 그 밖 칸은 무시)
const fakeLs = `{"machines":[{"host":"h1","name":"ctl1","state":"connected","version":"0.1.22"},{"name":"w1","state":"disconnected"}]}`

// 제어 기계 판정: local이 원격 목록에 있음 → 아님 / 없음 → 맞음 / 목록 못 읽음 → 모름
func TestIsControl(t *testing.T) {
	rs, err := Remotes([]byte(fakeLs))
	if err != nil || len(rs) != 2 || rs[0] != "ctl1" || rs[1] != "w1" {
		t.Fatalf("Remotes: %v %v", rs, err)
	}
	for _, c := range []struct {
		local string
		want  tri.State
	}{{"ctl1", tri.No}, {"w1", tri.No}, {"here", tri.Yes}, {"", tri.Yes}} {
		if g := IsControl(c.local, rs, nil); g != c.want {
			t.Errorf("IsControl(%q) = %v, 바람 %v", c.local, g, c.want)
		}
	}
	for _, bad := range []string{"", "not json", `{"machines":[{"state":"connected"}]}`, `{"other":1}`, fakeLs + fakeLs} {
		rs, err := Remotes([]byte(bad))
		if err == nil {
			t.Errorf("온전하지 않은 출력 %q는 오류여야 한다: %v", bad, rs)
		}
		if g := IsControl("here", rs, err); g != tri.Unknown {
			t.Errorf("목록 못 읽음은 모름이어야 한다: %v", g)
		}
	}
	if rs, err := Remotes([]byte(`{"machines":[]}`)); err != nil || IsControl("here", rs, err) != tri.Yes {
		t.Errorf("원격 없음(기계 하나) → 제어 기계: %v %v", rs, err)
	}
}

// 이 기계 이름 차례: HC_LANE_MACHINE → Tailscale → local(원격 목록에 없을 때) → 모름
func TestSelf(t *testing.T) {
	rs := []string{"ctl1", "w1"}
	calls := 0
	ts := func(n string) func() string { return func() string { calls++; return n } }
	t.Setenv("HC_LANE_MACHINE", "env-1")
	if g := Self("here", rs, nil, ts("ts-1")); g != "env-1" || calls != 0 {
		t.Errorf("환경이 먼저, Tailscale은 묻지 않음: %q %d", g, calls)
	}
	for _, bad := range []string{"ctl1", "Bad Name", "-x"} { // 원격 이름·틀린 꼴은 다음 차례로 넘어가지 않고 모름
		t.Setenv("HC_LANE_MACHINE", bad)
		if g := Self("here", rs, nil, ts("ts-1")); g != "" {
			t.Errorf("HC_LANE_MACHINE=%q → 모름이어야 한다: %q", bad, g)
		}
	}
	t.Setenv("HC_LANE_MACHINE", "")
	for _, c := range []struct {
		local, ts string
		rerr      error
		want      string
	}{
		{"here", "ts-1", nil, "ts-1"},
		{"ctl1", "ts-1", nil, "ts-1"},                   // 제어 기계가 따로 — Tailscale 이름
		{"ctl1", "w1", nil, ""},                         // Tailscale 이름이 원격 이름 — 모름
		{"here", "", nil, "here"},                       // 기본: local = 이 기계
		{"ctl1", "", nil, ""},                           // local이 원격, Tailscale 모름 — 모름
		{"here", "", errors.New("hc 못 읽음"), ""},         // 목록을 못 읽으면 local로 정하지 않는다
		{"here", "ts-1", errors.New("hc 못 읽음"), "ts-1"}, // Tailscale 이름은 목록 없이도
		{"", "", nil, ""},
	} {
		if g := Self(c.local, rs, c.rerr, ts(c.ts)); g != c.want {
			t.Errorf("Self(%q, ts %q, %v) = %q, 바람 %q", c.local, c.ts, c.rerr, g, c.want)
		}
	}
	if g := Self("here", nil, nil, nil); g != "here" {
		t.Errorf("ts 없음: %q", g)
	}
}

// Tailscale 자기 이름: 실제 꼴(Self.DNSName 「<이름>.<망>.ts.net.」) — 가짜 CLI를 PATH에 두고 끝까지
func TestTailscaleSelf(t *testing.T) {
	for in, want := range map[string]string{
		`{"Self":{"DNSName":"Box-1.tail000.ts.net.","HostName":"x"}}`: "box-1",
		`{"Self":{"DNSName":""}}`:                                     "",
		`{"Self":{"DNSName":"a b.ts.net."}}`:                          "",
		`not json`:                                                    "",
	} {
		if g := TailscaleName(in); g != want {
			t.Errorf("TailscaleName(%q) = %q, 바람 %q", in, g, want)
		}
	}
	tailscaleCLI(t)
}

// 이 기계 이름 Here: local이 원격이 아니면 local(Tailscale을 안 묻는다), 원격이면·목록 모르면 Self(HC_LANE_MACHINE → Tailscale)
func TestHere(t *testing.T) {
	t.Setenv("HC_LANE_MACHINE", "")
	ts := func() string { return "me" }
	no := func() string { t.Error("local이 이 기계인데 Tailscale을 물었다"); return "" }
	rem := []string{"ctl1", "w1"}
	for _, c := range []struct {
		local string
		rerr  error
		ts    func() string
		want  string
	}{
		{"here", nil, no, "here"},                      // 기본 설치·이 기계가 제어 기계
		{"ctl1", nil, ts, "me"},                        // 제어 기계가 따로 — 재감사 3-가
		{"here", errors.New("x"), ts, "me"},            // 목록 모름 — local을 믿지 않는다
		{"ctl1", nil, func() string { return "" }, ""}, // 모름
	} {
		if g := Here(c.local, rem, c.rerr, c.ts); g != c.want {
			t.Errorf("Here(%q, err=%v) = %q, 바람 %q", c.local, c.rerr, g, c.want)
		}
	}
	d := t.TempDir()
	for body, want := range map[string]string{"": "", "# x\nlocal\tctl1\n": "ctl1", "local\n": "", "local a b\n": "!", "local a:b\n": "!"} {
		if err := os.WriteFile(d+"/hc-fill.tsv", []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		g, err := LocalLine(d)
		if want == "!" && err == nil || want != "!" && (err != nil || g != want) {
			t.Errorf("LocalLine(%q) = %q %v", body, g, err)
		}
	}
}

// tailscaleCLI: TestTailscaleSelf의 가짜 CLI 끝까지 부분
func tailscaleCLI(t *testing.T) {
	d := t.TempDir()
	cli := filepath.Join(d, "tailscale")
	write := func(body string) {
		if err := os.WriteFile(cli, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", d)
	write(`[ "$*" = "status --self --peers=false --json" ] || exit 9
echo '{"Self":{"DNSName":"fake-9.tail000.ts.net."}}'
`)
	if g := TailscaleSelf(); g != "fake-9" {
		t.Errorf("가짜 CLI: %q", g)
	}
	write("echo '{\"Self\":{\"DNSName\":\"fake-9.x.\"}}'; exit 1\n")
	if g := TailscaleSelf(); g != "" {
		t.Errorf("CLI 실패는 모름: %q", g)
	}
}
