package toolcfg

// 제어 기계·이 기계 이름(2026-11-30 ht-ctl-self — 사용자 「지휘컴 꺼져도 계속 돌게」 → 「제어부를 늘 켜진 기계로 옮기기」·「범용적으로」).
// 제어 기계 = 개인 설정 hc-fill.tsv의 local 줄(대기열이 도는 기계). 기계는 자기 자신을 hc machine ls에 원격으로 올리지 않으니,
// local이 이 기계의 원격 목록에 있으면 이 기계는 제어 기계가 아니다. 기본(local = 이 기계)이면 늘 제어 기계다.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"herdr-tools/internal/hcjson"
	"herdr-tools/internal/proc"
	"herdr-tools/internal/tri"
	"herdr-tools/internal/verified"
)

// Remotes: `hc machine ls` 출력의 원격 이름들. 출력이 온전하지 않으면(JSON 한 값 아님·machines 없음·이름·상태 없는 행) 오류 — 일부만 읽은
// 목록으로 판정하지 않는다
func Remotes(out []byte) ([]string, error) {
	ms, err := hcjson.ParseMachines(out)
	if err != nil {
		return nil, err
	}
	ns := make([]string, len(ms))
	for i, m := range ms {
		ns[i] = m.Name
	}
	return ns, nil
}

// IsControl: 이 기계가 제어 기계(local)인가. remotes는 이 기계 hc machine ls의 원격 이름 전부, rerr는 그 조회 오류.
// 목록을 못 읽었으면 모름(쓰는 명령은 75로 멈춘다 — 추측하지 않는다). local이 빈 값(줄 없음)이면 이 기계
func IsControl(local string, remotes []string, rerr error) tri.State {
	if rerr != nil {
		return tri.Unknown
	}
	return tri.Of(!slices.Contains(remotes, local))
}

// Self: 이 기계 이름. 차례: 환경 HC_LANE_MACHINE → ts()(Tailscale 자기 이름 — 이 망은 hc 이름과 같게 맞췄다) → local이 원격 목록에
// 없으면 그 값 → 모름(""). 고른 후보의 꼴이 틀렸거나(verified.MachineOK) 원격 목록에 든 이름이면(자기를 원격으로 올리지 않는다)
// 다음 차례로 넘어가지 않고 모름 — 어긋난 값을 다른 값으로 덮어 두 기계를 한 이름으로 적지 않게. ts는 앞 차례에서 정해지면 부르지 않는다
func Self(local string, remotes []string, rerr error, ts func() string) string {
	ok := func(m string) string {
		if !verified.MachineOK(m) || slices.Contains(remotes, m) {
			return ""
		}
		return m
	}
	if m := os.Getenv("HC_LANE_MACHINE"); m != "" {
		return ok(m)
	}
	if ts != nil {
		if m := ts(); m != "" {
			return ok(m)
		}
	}
	if rerr != nil || local == "" {
		return ""
	}
	return ok(local)
}

// SelfOrHost: 레인 임대 제목의 기계 칸(hc-lane이 쓰고 hc-lane「이미 돎」·hc-fill 임대 놓기가 견준다) — 이 기계의 hc 이름(Self 차례:
// HC_LANE_MACHINE → Tailscale 자기 이름), 둘 다 모르면 호스트 이름 첫 마디(모르면 ""). 2026-12-03 ht-watch-words S-9: hostname -s만 써서
// WSL 워커가 바탕 Windows 기계 이름으로 적혀 「이미 돎」이 엉뚱한 hc 기계에서 주인을 찾았다
func SelfOrHost() string {
	if m := Self("", nil, nil, TailscaleSelf); m != "" {
		return m
	}
	h, err := os.Hostname()
	if err != nil {
		return ""
	}
	h, _, _ = strings.Cut(h, ".")
	return h
}

// Here: 이 기계 이름의 한 곳(herdr-sync localName·hc-lane lane_nice@<이 기계>) — local(설정 hc-fill.tsv의 제어 기계)이 원격 목록에 없으면
// (기본 설치·이 기계가 제어 기계) local, 목록에 있거나(제어 기계가 따로 — 재감사 3-가: 넘긴 뒤 지휘 맥이 제어 기계 이름으로 손잡이를 읽었다)
// 목록을 못 읽었으면 Self. 모르면 ""
func Here(local string, remotes []string, rerr error, ts func() string) string {
	if local != "" && rerr == nil && !slices.Contains(remotes, local) {
		return local
	}
	return Self(local, remotes, rerr, ts)
}

// LocalLine: 설정 폴더 dir의 hc-fill.tsv 첫 local 줄 값(제어 기계). 파일·줄·값이 없으면 "". 못 읽음·값이 한 낱말이 아님·기록 칸을 깨는
// 글자(= :)는 오류
func LocalLine(dir string) (string, error) {
	p := dir + "/hc-fill.tsv"
	b, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("이 기계 이름을 읽지 못했다 (%s): %w", p, err)
	}
	for _, l := range strings.Split(string(b), "\n") {
		f := strings.Fields(l)
		if len(f) == 0 || f[0] != "local" {
			continue
		}
		if len(f) == 1 {
			return "", nil
		}
		if len(f) > 2 || strings.ContainsAny(f[1], "=:") {
			return "", fmt.Errorf("이 기계 이름이 틀렸다 (%s의 local 줄 — 한 낱말, = : 없이): %s", p, strings.Join(f[1:], " "))
		}
		return f[1], nil
	}
	return "", nil
}

// TailscaleCands: PATH에 없을 때 볼 Tailscale CLI 자리(앱 묶음·Homebrew·tailscaled 깔린 곳)
var TailscaleCands = []string{"/Applications/Tailscale.app/Contents/MacOS/Tailscale", "/opt/homebrew/bin/tailscale", "/usr/local/bin/tailscale"}

// TailscaleCLI: Tailscale CLI 경로(PATH, 없으면 TailscaleCands). 없으면 ""
func TailscaleCLI() string {
	if p, err := exec.LookPath("tailscale"); err == nil {
		return p
	}
	for _, p := range TailscaleCands {
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() && st.Mode()&0o111 != 0 {
			return p
		}
	}
	return ""
}

// TailscaleName: `tailscale status --self --peers=false --json` 출력의 자기 이름(DNSName 첫 마디, 소문자). 꼴이 틀리면 ""
func TailscaleName(out string) string {
	var v struct{ Self struct{ DNSName string } }
	if json.Unmarshal([]byte(out), &v) != nil {
		return ""
	}
	m, _, _ := strings.Cut(strings.ToLower(v.Self.DNSName), ".")
	if !verified.MachineOK(m) {
		return ""
	}
	return m
}

// TailscaleSelf: 이 기계의 Tailscale 자기 이름(CLI를 찾아 30초 상한으로 묻는다). CLI 없음·실패·꼴 틀림은 ""
func TailscaleSelf() string {
	ts := TailscaleCLI()
	if ts == "" {
		return ""
	}
	out, err := proc.OutputMax(exec.Command(ts, "status", "--self", "--peers=false", "--json"), 30*time.Second)
	if err != nil {
		return ""
	}
	return TailscaleName(string(out))
}
