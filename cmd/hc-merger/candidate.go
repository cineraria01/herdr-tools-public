package main

// 후보 작업 트리에서 묶음 쌓기와 착지 부르기(bash 판 mround의 뒤쪽·mrun_candidate).

import (
	"bufio"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"herdr-tools/internal/gitx"
	"herdr-tools/internal/proc"
)

// stack: 묶음 뒤쪽 구성원을 앞 구성원 위에 차례로 얹는다(그 제출이 기준에서 갈라진 뒤의 커밋만). 충돌하는 구성원은 이번 묶음에서
// 빼고 큐에 그대로. 착지를 부를 수 있으면 true
func (m *M) stack() bool {
	// 뒤 제출이 더 새 기준에서 되돌린 변경을 옛 트리에 얹으면 빈 커밋으로 사라진다 — 첫 후보를 이번 기준으로 맞춘다.
	// 충돌하면 원래 제출 하나로 착지의 rerere 절차를 탄다
	if inLog(m.mwt, m.lgf, m.frontArgs()...) != 0 {
		if m.rewrote { // 쌓인 맨 앞의 자기 커밋이 기준과 부딪힘 — 원본 제출로 돌아가면 선행 커밋까지 다시 얹으니 검증 전에 그 제출만 반송
			m.stackFail(m.stackConflictWhy(m.b[0]))
			return false
		}
		m.jround(jFront, "맨 앞 "+m.b[0].l+" 를 기준 위로 다시 얹으면 충돌 — 착지 없이 묶음 크기 1로", ", 로그 "+m.lgf)
		m.writeCap(1)
		m.fin()
		return false
	}
	// 승인 구성원은 얹은 결과가 승인 원본의 순변경과 같을 때만 묶음에 남는다(R-H01). 맨 앞이 증명되지 않으면 혼자(착지가 판정을 본다)
	k := []int{0}
	h0, rc := out("rev-parse", "--verify", "refs/heads/"+m.br)
	if rc != 0 {
		m.defer_("후보 가지 조회 실패")
		return false
	}
	front := m.applied(m.b[0], m.B, h0)
	if front == apUnknown {
		m.defer_("승인 구성원의 후보 트리 대조 실패")
		return false
	}
	if front == apDiffer && m.rewrote { // 원본 제출로 돌아가 착지가 판정을 보게 할 수 없다(선행 커밋까지 얹힘) — 다시 감사로
		m.stackFail("쌓인 제출(선행 " + m.stk[m.b[0].s].pred + " 위)의 자기 커밋을 기준 위에 얹은 결과가 승인 변경과 다름 — 다시 감사")
		return false
	}
	for i := 1; front == apOK && i < len(m.b); i++ { // 맨 앞이 다르면 뒤를 얹지 않는다 — 아래에서 원본 제출 하나로 줄인다
		if !m.predKept(i, k) { // 선행을 못 얹었으면 쌓인 뒤도 이번 묶음에서 뺀다(stack.go)
			continue
		}
		mf, rc := m.forkOf(m.b[i].s, m.B)
		if rc != 0 {
			dieGit(rc, "merger: git merge-base 실패(%s)", m.b[i].l)
		}
		prev, rc := out("rev-parse", "--verify", "refs/heads/"+m.br)
		if rc != 0 {
			m.defer_("후보 가지 조회 실패")
			return false
		}
		if inLog(m.mwt, m.lgf, "rebase", "-q", "--onto", m.br, mf, m.b[i].s) == 0 {
			got, rc := gitx.Out(m.mwt, os.Stderr, "rev-parse", "--verify", "HEAD")
			ap := apUnknown
			if rc == 0 {
				ap = m.applied(m.b[i], prev, got)
			}
			switch ap {
			case apUnknown:
				m.defer_("승인 구성원의 후보 트리 대조 실패")
				return false
			case apDiffer: // 앞 구성원까지의 후보로 되돌리고 이 구성원은 큐에 그대로
				if inLog(m.mwt, m.lgf, "checkout", "-q", "-f", m.br) != 0 {
					m.defer_("앞 구성원의 후보 작업 트리를 복구하지 못했다")
					return false
				}
				continue
			}
			if inLog(m.mwt, m.lgf, "checkout", "-q", "-B", m.br) != 0 {
				m.defer_("후보 가지 전환 실패")
				return false
			}
			k = append(k, i)
		} else {
			if inLog(m.mwt, m.lgf, "rebase", "--abort") != 0 || inLog(m.mwt, m.lgf, "checkout", "-q", "-f", m.br) != 0 {
				m.defer_("앞 구성원의 후보 작업 트리를 복구하지 못했다")
				return false
			}
			fmt.Fprintf(os.Stderr, "hc-lane merger: 묶음에서 뺌 — %s(앞 구성원 위에 얹으면 충돌, 큐에 그대로)\n", m.b[i].l)
		}
	}
	if len(k) < len(m.b) {
		// 하나만 남으면 혼자 착지와 같게 원본 제출 그대로 — 승인 착지는 HEAD가 제출 SHA(HERDR_LAND_SHA)여야 한다
		if len(k) == 1 && !m.rewrote && inLog(m.mwt, m.lgf, "checkout", "-q", "-B", m.br, m.C0) != 0 {
			m.defer_("후보 가지를 원본 제출로 되돌리지 못했다")
			return false
		}
		m.keep(k...)
		m.jwrite()
		m.exbuild()
	}
	return true
}

// runCandidate: 준비 훅(.claude/herdr-setup.sh — 실패는 일시 실패 75) 뒤 hc-lane land를 후보 작업 트리에서. 둘 다 새 프로세스 무리로,
// 출력은 로그 뒤에. 워커 착지(landrun.go)·추측 일꾼과 같은 길 — 이 기계의 셸 환경(shellCmd)에서. 둘째 값은 준비 훅이
// 명령 없음(127)으로 끝났을 때 그 명령(착지는 안 돎 — landExec가 기계 문제로 다룬다)
func (m *M) runCandidate() (int, string) {
	lf, err := os.OpenFile(m.lgf, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o666)
	if err != nil {
		fmt.Fprintf(os.Stderr, "hc-lane merger: 착지 로그를 열지 못했다: %v\n", err)
		return 75, ""
	}
	defer lf.Close()
	pf, stop := m.stLandLocal() // 착지하는 동안 상태 한 장을 이어 씀(staterec.go)
	defer stop()
	if rc, nc := setupHook(m.mwt, m.top, m.base, lf, m.mj+"/child"); rc != 0 {
		return rc, nc
	}
	// 셸 환경의 PATH가 다른 hc-lane을 먼저 찾지 않게 지금 것의 절대 경로로
	self, err := exec.LookPath(gSelf)
	if err != nil {
		fmt.Fprintf(lf, "hc-lane merger: %s 를 못 찾았다: %v\n", gSelf, err)
		return rcNotRun, ""
	}
	c := shellCmd(m.mwt, self, "land", m.base)
	c.Stdout, c.Stderr = lf, lf
	c.Env = verifyEnv(append([]string{"HERDR_MERGER=1", "HERDR_LAND_PHASE=" + pf}, m.landEnv(lf, m.ex, "HERDR_VERIFY_PARTS_FROM="+m.sparts)...)...)
	// 착지에도 상한(재감사 3바퀴 merger/R-3M07 — 검증·착지 훅이 끝나지 않으면 일꾼·상주가 사건 없이 끝없이 기다렸다). 넘으면 무리째 거두고
	// 124(모름 — 일시 실패, judge가 원격부터 본다). keep: 이 일꾼이 죽으면 상한을 걸 쪽이 없지만 그 착지는 끝까지 가게 둔다(다음 바퀴가
	// 기다리다 상한을 넘기면 쉰 바퀴로 센다 — childWait)
	rc, ran := proc.WaitFor(c, m.mj+"/child", landMax(), true)
	if !ran {
		return rcNotRun, ""
	}
	return rc, ""
}

// setupHook: 작업 트리 wt에 준비 훅이 있으면 이 기계의 셸 환경에서 돌린다(shellCmd — 병합기 기계·워커 착지가 같은 길, 상한
// HERDR_TIMEOUT_SETUP, 자식 기록 rec). 0 통과·없음 · 75 실패 · rcNotRun 못 띄움. 둘째 값은 훅이 명령 없음(127)으로 끝났을 때 그 명령
// (이 훅 출력의 「command not found」 줄에서, 모르면 「?」) — 되풀이해도 같은 기계 문제라 부른 쪽이 일시 실패로 세지 않는다
func setupHook(wt, top, base string, lf *os.File, rec string) (int, string) {
	if _, err := os.Stat(wt + "/.claude/herdr-setup.sh"); err != nil {
		return 0, ""
	}
	var off int64 // 이 훅의 출력만 본다(로그에 앞 실행이 남았을 수 있다)
	if fi, err := lf.Stat(); err == nil {
		off = fi.Size()
	}
	c := shellCmd(wt, "bash", ".claude/herdr-setup.sh") // PATH는 그 셸 환경 그대로(병합기가 손대지 않는다)
	c.Env = prepEnv(top, base)
	c.Stdout, c.Stderr = lf, lf
	// 준비 훅에도 상한(E11·G1 — 의존성 설치가 망에서 멈추면 main에 쓰는 유일한 프로세스가 선다). 넘으면 무리째 거두고 큐를 둔 채 쉰다
	rc, ran := proc.WaitFor(c, rec, setupMax(), setupMax() <= 0)
	if !ran {
		return rcNotRun, ""
	}
	if rc == 0 {
		return 0, ""
	}
	nc := ""
	if rc == 127 {
		nc = "?"
		if b, err := os.ReadFile(lf.Name()); err == nil && int64(len(b)) >= off {
			nc = missingCmd(string(b[off:]))
		}
	}
	fmt.Fprintf(lf, "hc-lane merger: 준비 훅(.claude/herdr-setup.sh) 실패(종료 %d)\n", rc)
	return 75, nc
}

// 병합기가 띄우는 준비·검증의 환경은 이 둘로만 짓는다 — 세 길(추측 일꾼·병합기 기계 착지·워커 착지) 모두(ht-spec-env-same, 2026-12-02:
// 추측 일꾼만 검증 스크립트에도 LANE_REPO를 줘, 그 값을 지우지 않는 저장소 시험이 그 기계의 진짜 클론을 읽고 추측이 9시간 동안 모두
// 실패했다 — 착지는 통과). 추측은 「착지가 돌릴 검증을 미리 돌린 것」이라 검증 환경이 같아야 그 결과를 대신 쓸 수 있다.
//
// prepEnv: 준비 훅(.claude/herdr-setup.sh)·추측 준비 훅 — 지금 환경 + LANE_REPO(그 기계 클론)·LANE_BASE(기본 브랜치). 저장소 준비 값은
// 여기에만 준다(docs/hc-lane/merger-spec-verify.md 「추측 준비 훅」의 계약)
func prepEnv(top, base string) []string {
	return append(os.Environ(), "LANE_REPO="+top, "LANE_BASE="+base)
}

// verifyEnv: 검증 스크립트(추측 일꾼)와 hc-lane land(병합기 기계·워커 착지 — land가 검증·착지 스크립트에 그대로 물려준다)의 환경 —
// 지금 환경에서 레인 준비 값(LANE_* — 병합기가 레인 터미널에서 떠도 검증에 새지 않게)을 빼고 관문 끔(noLoadGate)을 더한 것 + 길마다의
// 값(own). 길마다 다른 값은 짝이 있거나 그 길에만 뜻이 있는 것뿐이다(specenv_test.go가 차이를 고정한다):
// 둘 다 — HC_LANE(추측 spec-<아이디 8> · 착지 레인)·HERDR_LAND_PHASE(같은 계약) · 추측만 — HERDR_SPEC_VERIFY·HERDR_VERIFY_SHARD·
// HERDR_VERIFY_PARTS(착지는 HERDR_VERIFY_PARTS_FROM)·빈 HERDR_VERIFIED_TREE(착지는 land가 통과 기록을 보고 둔다) · 착지만 — land의 인자(landEnv)
func verifyEnv(own ...string) []string {
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "LANE_") {
			env = append(env, kv)
		}
	}
	return append(append(env, noLoadGate), own...)
}

// noLoadGate: 병합기가 띄우는 검증(직접 착지·워커 착지 실행·추측 일꾼)은 검증 부하 관문(hc-lane verify-gate)을 끈다 — 기계는 병합기가
// 이미 골랐고(한가함·병합 검증 자리·「모두 검증 중 — 가장 덜 바쁨」·닿는 워커 없음), 병합 줄은 한 줄 차례라 관문이 다시 기다리면 뒤 제출이
// 모두 선다(감사 atpajgb 중간 1, docs/hc-lane/verify-load-gate.md)
const noLoadGate = "HERDR_VERIFY_LOAD_MAX=0"

// landEnv: 착지(hc-lane land)에 줄 환경(HERDR_MERGER 빼고) — ex는 HERDR_LAND_PUSH_EXTRA, parts는 통과 조각 「키=값」(병합기 기계는
// HERDR_VERIFY_PARTS_FROM, 워커는 HC_MERGER_LAND_SPEC — landon.go, 빈 값이면 안 넣음). 워커에는 이 값이 env 인자로 간다
func (m *M) landEnv(lf *os.File, ex, parts string) []string {
	// 혼자면 착지가 그 제출의 승인 patch-id를 대조한다. 묶음 HEAD는 어느 한 승인 변경도 아니라 묶음 전체에 대한 판정은 넘기지 않는다 —
	// 판정이 붙은 구성원은 filterBatch(approved)가 하나씩 확인해야만 묶음에 들었다
	v, p := m.bv, m.bp
	if len(m.b) > 1 || m.rewrote { // 다시 쓰인 선행 위 쌓인 맨 앞도 HEAD가 원본이 아니다 — 묶음처럼(stack.go)
		v, p = "", ""
		lease := false
		for _, e := range m.b {
			if e.v != "" {
				fmt.Fprintf(lf, "hc-lane merger: 묶음 구성원 승인 확인됨 — %s 제출 ID %s 판정 %s patch-id %s\n", e.l, e.d, e.v, e.p)
				lease = true
			}
		}
		// 승인 구성원의 결과 트리는 기준 m.B 위에서 확인했다(stack·applied) — 착지가 더 새 기준으로 다시 rebase하면 그 확인이 무효라
		// 기본 브랜치가 m.B일 때만 올린다(lease, 바뀌었으면 착지가 종료 6 → 다음 바퀴에 새 기준으로 다시 확인. R-H01)
		if lease {
			ex += " --force-with-lease=refs/heads/" + m.base + ":" + m.B
		}
	}
	// noLoadGate는 verifyEnv도 더하지만 워커에는 이 값이 env 인자로 간다 — --land-run이 verifyEnv 앞 옛 판이어도 관문을 끄게 남긴다
	env := []string{"HC_LANE=" + m.br, "HERDR_LAND_PUSH_EXTRA=" + strings.TrimSpace(ex),
		"HERDR_LAND_VERDICT=" + v, "HERDR_LAND_PATCHID=" + p, "HERDR_LAND_SHA=" + m.C0, "HERDR_SPEC_TREE=" + m.stree, noLoadGate}
	if parts != "" {
		env = append(env, parts)
	}
	env = append(env, m.ownerEnv()...)
	if h := m.prHeads(); h != "" { // PR 거울의 머리 가지가 있는 구성원만(prhead.go) — 없으면 환경이 전과 같다
		env = append(env, "HERDR_LAND_PR_HEADS="+h)
	}
	return env
}

// rcNotRun: runCandidate가 준비 훅·착지를 띄우지 못했다(고아 기록·시작 시각을 확정 못 함, 실행 파일 없음 — 명령은 한 줄도 안 돎).
// 착지 실패가 아니라 모름: 제출을 반송하지 않고 이 바퀴를 쉰다(재감사 3바퀴 merger/R-3M02 — 옛 판은 127을 착지 실패로 읽어 반송했다)
const rcNotRun = -1

// ownerEnv: 착지가 내는 중간 사건(「land 실패」 — hc-lane report)의 주인. 묶음 구성원이 모두 같은 지휘면 제출 기록의 owner(실행이
// 모두 같으면 owner_run도), 아니면 빈 값 = 사건 주인 '-'(모든 지휘에게). 병합기 자신의 환경 값은 늘 덮는다
func (m *M) ownerEnv() []string {
	o, r := "", ""
	for i, e := range m.b {
		if i == 0 {
			o, r = e.ow, e.owr
		} else if e.ow != o {
			o = ""
		} else if e.owr != r {
			r = ""
		}
	}
	if o == "" {
		r = ""
	}
	return []string{"HC_LANE_OWNER=" + o, "HC_LANE_OWNER_RUN=" + r}
}

// setupMax: 준비 훅 상한 HERDR_TIMEOUT_SETUP(초, 기본 1800 — 큰 저장소의 의존성 설치·빌드). 0이면 상한 없음
func setupMax() time.Duration {
	return time.Duration(intSetting("HERDR_TIMEOUT_SETUP", os.Getenv("HERDR_TIMEOUT_SETUP"), 1800, 0)) * time.Second
}

// landMax: 착지(hc-lane land) 상한 HERDR_TIMEOUT_LAND(초, 기본 10800 — 검증 자리·착지 차례 기다림과 전체 검증을 넉넉히). 0이면 상한 없음
func landMax() time.Duration {
	return time.Duration(intSetting("HERDR_TIMEOUT_LAND", os.Getenv("HERDR_TIMEOUT_LAND"), 10800, 0)) * time.Second
}

// mktempDir: <폴더>/c-XXXXXX(6글자 — 남은 빈 폴더를 wtclean이 이 꼴로 거둔다)
func mktempDir(parent string) (string, error) {
	const abc = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
	for try := 0; try < 100; try++ {
		var r [6]byte
		if _, err := rand.Read(r[:]); err != nil {
			return "", err
		}
		for i := range r {
			r[i] = abc[int(r[i])%len(abc)]
		}
		p := parent + "/c-" + string(r[:])
		err := os.Mkdir(p, 0o700)
		if err == nil {
			return p, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return "", err
		}
	}
	return "", fmt.Errorf("임시 폴더 이름이 계속 겹친다: %s", parent)
}

// tail5: 로그 끝 다섯 줄을 화면에
func tail5(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	var lines []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		lines = append(lines, sc.Text())
		if len(lines) > 5 {
			lines = lines[1:]
		}
	}
	for _, l := range lines {
		fmt.Println(l)
	}
}
