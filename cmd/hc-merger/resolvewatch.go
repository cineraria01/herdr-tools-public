package main

// 풀이 터미널 감시(2026-11-24 knob-test-leak, 지휘 지시 — 병합 쪽 충돌 풀이의 첫 실사용에서 푸는 에이전트가 폴더 신뢰 질문에서 멈춰
// 있었다. 풀이 작업 트리 <클론>.merger-resolve/<큐 이름>은 제출마다 새 폴더라 매번 뜨는데, 레인은 hc-lane 띄운 직후 확인이 넘기고
// 병합기가 resolve_launch로 띄운 에이전트에는 그 감시도 멈춤 사건도 없었다 — 지휘가 손으로 넘겼다, 못 봤으면 resolve_max 뒤 반송).
// 바퀴마다 푸는 중인 제출의 터미널(r.addr — 풀이 또는 풀이 감사)을 본다:
//   - 신뢰 질문: status가 아직 없거나 blocked이면 화면(hc read)을 보고, internal/trustq가 질문이라 하면 설정 lane.auto_trust(on 기본)일 때
//     그 키(Down·Enter)를 한 번 보낸다(<상태 폴더>/trusted에 그 주소 — 같은 터미널에 두 번 안 보냄). 글자가 다름·커서 없음·설정 모름은 건드리지 않는다.
//     「저장소 전체를 믿겠냐」 창(trustq.Repo — 2026-12-03 ht-trust-dialog)은 키 없이 운영 사건 hc-trust-repo 「사람 할 일」 한 번(rhuman).
//   - 멈춤: status blocked·error가 손잡이 resolve_stuck분(기본 3, 0이면 끔) 이어지면 운영 사건 merger 한 번(「병합 쪽 풀이 에이전트 멈춤
//     <주소> — hc read <주소>」, 키 hc-merger-resolve-stuck:<주소>:<처음 본 초>). 풀리면 다시 센다(<상태 폴더>/stuck).
// hc 조회가 실패하면 모름 — 아무것도 하지 않는다(다음 바퀴에).

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/hcjson"
	"herdr-tools/internal/jobtmp"
	"herdr-tools/internal/trustq"
)

const hcLook = 10 * time.Second

// resolveStuck: 손잡이 resolve_stuck(분, 기본 3, 0이면 끔)
func (m *M) resolveStuck() int {
	return intSetting("resolve_stuck", m.knobStr("resolve_stuck", "HC_LANE_MERGER_RESOLVE_STUCK"), 3, 0)
}

// rwatch: 푸는 중인 터미널 한 바퀴 감시
func (m *M) rwatch(r *rstate) {
	m.rsee(r.dir, seenUnknown) // 이번 바퀴에 살핌 — 본 것은 아래에서(상태 한 장의 진행 판단: staterec.go stResolve)
	if r.addr == "" || r.addr[0] == '-' {
		return
	}
	for _, p := range strings.FieldsFunc(r.addr, func(c rune) bool { return c == ':' || c == '/' }) { // 주소 조각마다(기계/터미널·w1:t2)
		if !addrOK(p) {
			return // hc에 옵션·이상한 글자로 넘기지 않는다
		}
	}
	t, found, err := hcGet(r.addr, r.addr)
	if err == nil && (!found || t.State != "live") {
		m.rsee(r.dir, seenGone)
		m.rwatchGone(r)
	}
	if err != nil || !found || t.State != "live" {
		return
	}
	trust := (t.Status == "" || t.Status == "blocked") && strings.TrimSpace(readS(r.dir+"/trusted")) != r.addr
	if t.Status == "" && hcjson.SendBlocked(t, true, nil) == "" {
		t.Status = m.rscreenIdle(r) // status를 알리지 않는 CLI(OSC 7501 없음): 화면이 바퀴 사이 그대로면 쉼
	}
	m.rsee(r.dir, cmpOr(t.Status, seenLive))
	m.rwatchIdle(r, t)
	if trust {
		m.rtrust(r, t)
	}
	sf := r.dir + "/stuck"
	if t.Status != "blocked" && t.Status != "error" {
		removeQuiet(sf)
		return
	}
	f := strings.Fields(readS(sf)) // 주소 처음본초 알림(0|1)
	now := time.Now().Unix()
	if len(f) != 3 || f[0] != r.addr {
		f = []string{r.addr, strconv.FormatInt(now, 10), "0"}
		writeVia(sf, strings.Join(f, " ")+"\n") //nolint:errcheck // 못 쓰면 다음 바퀴에 처음부터 센다
		return
	}
	since, _ := strconv.ParseInt(f[1], 10, 64)
	lim := m.resolveStuck()
	if lim == 0 || f[2] == "1" || now-since < int64(lim)*60 {
		return
	}
	msg := fmt.Sprintf("병합 쪽 풀이 에이전트 멈춤 %s — hc read %s (레인 %s, %s %d분째, 작업 트리 %s)", r.addr, r.addr, r.ln, t.Status, (now-since)/60, r.wt)
	args := []string{"report", "막힘", "-", msg, "--name", "merger", "--key", "hc-merger-resolve-stuck:" + r.addr + ":" + f[1]}
	if _, rc, e := boundedRun(reportMax, gSelf, nil, args...); rc != 0 {
		fmt.Fprintf(os.Stderr, "hc-lane merger: 풀이 멈춤 사건을 적지 못했다(종료 %d): %s — 다음 바퀴에\n", rc, strings.TrimSpace(e))
		return
	}
	writeVia(sf, r.addr+" "+f[1]+" 1\n") //nolint:errcheck // 못 쓰면 같은 키로 다시 — report가 한 번만 적는다
	fmt.Fprintf(os.Stderr, "hc-lane merger: %s\n", msg)
}

// rtrust: 화면이 신뢰 질문이면(설정 lane.auto_trust on일 때) 키를 한 번 보낸다. t는 rwatch가 이미 받은 hc get
func (m *M) rtrust(r *rstate, t hcjson.Terminal) {
	// 에이전트가 끝나 셸만 남았으면 화면에 질문 글이 남아 있어도 키는 셸로 간다(ht-send-target-live) — 다음 바퀴에 다시 본다
	if hcjson.SendBlocked(t, true, nil) != "" {
		return
	}
	scr, rc, _ := hcRun(hcLook, "read", r.addr)
	if rc != 0 {
		return
	}
	v, keys := trustq.Look(scr, r.wt)
	switch v {
	case trustq.None:
		return
	case trustq.Repo: // 저장소 전체 믿음 — 사람이 고른다(키 없음, lane.auto_trust와 상관없이)
		m.rhuman(r, scr)
		return
	case trustq.Keys:
	default:
		fmt.Fprintf(os.Stderr, "hc-lane merger: 모름 — 풀이 터미널 %s 신뢰 질문 글자가 다르거나 커서가 안 보여 건드리지 않았다(hc read %s)\n", r.addr, r.addr)
		writeVia(r.dir+"/trusted", r.addr+"\n") //nolint:errcheck // 한 번 알리면 됨 — 멈추면 멈춤 사건이 간다
		return
	}
	at, ok := autoTrust()
	if !ok {
		fmt.Fprintf(os.Stderr, "hc-lane merger: 설정 lane.auto_trust를 읽지 못해 풀이 터미널 %s 신뢰 질문을 건드리지 않았다 — 다음 바퀴에\n", r.addr)
		return
	}
	if at == "off" {
		writeVia(r.dir+"/trusted", r.addr+"\n") //nolint:errcheck // 꺼짐 — 멈추면 멈춤 사건
		return
	}
	if _, rc, e := hcRun(hcLook, append([]string{"keys", r.addr}, keys...)...); rc != 0 {
		fmt.Fprintf(os.Stderr, "hc-lane merger: 풀이 터미널 %s 신뢰 질문 키를 보내지 못했다(종료 %d): %s\n", r.addr, rc, strings.TrimSpace(e))
		return
	}
	writeVia(r.dir+"/trusted", r.addr+"\n") //nolint:errcheck // 못 쓰면 다음 바퀴에 화면을 다시 본다(질문이 없으면 안 보냄)
	fmt.Printf("hc-lane merger: 풀이 터미널 신뢰 질문 넘김(%s)\n", r.addr)
}

// rhuman: 저장소 전체 믿음 창(trustq.Repo) — 운영 사건 hc-trust-repo 「사람 할 일 · 폴더 믿음」 한 번(키 trustq.Key). 적으면 그 주소를
// trusted에(다시 안 봄), stuck에 「알림 감」으로(같은 멈춤에 일반 멈춤 사건을 겹쳐 내지 않음 — 풀리면 rwatch가 지워 다시 센다).
// 못 적으면 아무것도 안 적고 다음 바퀴에 같은 키로
func (m *M) rhuman(r *rstate, scr string) {
	msg := trustq.Human(r.addr, machine(), trustq.RepoPath(scr), r.wt)
	args := []string{"report", "막힘", "-", msg, "--name", "hc-trust-repo", "--key", trustq.Key(r.addr)}
	if _, rc, e := boundedRun(reportMax, gSelf, nil, args...); rc != 0 {
		fmt.Fprintf(os.Stderr, "hc-lane merger: 폴더 믿음 사건을 적지 못했다(종료 %d): %s — 다음 바퀴에\n", rc, strings.TrimSpace(e))
		return
	}
	since := strconv.FormatInt(time.Now().Unix(), 10)
	if f := strings.Fields(readS(r.dir + "/stuck")); len(f) == 3 && f[0] == r.addr {
		since = f[1]
	}
	writeVia(r.dir+"/stuck", r.addr+" "+since+" 1\n") //nolint:errcheck // 못 쓰면 일반 멈춤 사건이 한 번 더 갈 뿐
	writeVia(r.dir+"/trusted", r.addr+"\n")           //nolint:errcheck // 못 쓰면 같은 키로 다시 — report가 한 번만 적는다
	fmt.Fprintf(os.Stderr, "hc-lane merger: %s\n", msg)
}

// autoTrust: 설정 lane.auto_trust(on·off, 기본 on)
func autoTrust() (string, bool) {
	if v, ok := confGet("lane.auto_trust", "on"); ok && (v == "on" || v == "off") {
		return v, true
	}
	return "", false
}

// confGet: 설정 값 — hc-lane과 같은 길(곁의 herdr-tools-config, 없으면 PATH, 그것도 없으면 기본). 못 읽으면 ok false
func confGet(key, def string) (string, bool) {
	c := filepath.Join(filepath.Dir(gSelf), "herdr-tools-config")
	if st, err := os.Stat(c); err != nil || st.IsDir() || st.Mode()&0o111 == 0 {
		p, err := exec.LookPath("herdr-tools-config")
		if err != nil {
			return def, true
		}
		c = p
	}
	o, rc, _ := boundedRun(hcLook, c, nil, "get", key, def)
	return strings.TrimSpace(o), rc == 0
}

// jobWrap: 병합기가 워커에 띄우는 명령에 작업별 임시 폴더(run 꼴 — 끝나면 지움, docs/hc-sweep/job-tmp.md). 설정을 못 읽으면 감싸지 않는다
func jobWrap(name, cwd string, argv []string) []string {
	root, ok := confGet(jobtmp.Key, jobtmp.Default)
	if !ok {
		return argv
	}
	return jobtmp.Wrap(root, name, cwd, true, argv)
}

func readS(p string) string { b, _ := os.ReadFile(p); return string(b) }
