// Package holders: 어떤 폴더를 살아 있는 프로세스가 cwd·열린 파일로 쥐었나 — lsof 한 번 읽기와 판정(2026-12-02 ht-lane-stop-first).
// hc-sweep(임시 찌꺼기·NAS·쉼 판정의 열린 경로, `hc-sweep --holders`)과 hc-lane clean(지우기 직전 holdGate)이 같은 판정을 쓴다 —
// 레인 작업 트리를 지우기 전에 그 레인 세션의 자식(CodeGraph serve --mcp·세션 훅)이 끝났는지 본다(지우는 사이·뒤에 써 반쯤 지워지거나
// 빈 .codegraph가 되살아났다). 비용은 출력이 아니라 내 프로세스·fd 열거에 있어(2026-11-25 ht-sweep-lsof 실측: 후보만 +D로 물어도 전체와
// 같다) 한 번에 전체를 묻는다. 맥·리눅스 같은 인자.
package holders

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// DefaultLimit: lsof 한 번의 기본 상한
const DefaultLimit = 60 * time.Second

// Limit: 설정 sweep.lsof_secs 값 v(초, 양수 — 느린 기계용 손잡이)의 상한과 맞는 값인가. 아니면 (DefaultLimit, false).
// hc-sweep(쓸기·--holders)과 hc-lane clean(holdGate)이 같은 손잡이를 읽는다(감사 atpdw11 낮음 2)
func Limit(v string) (time.Duration, bool) {
	const maxSec = float64(math.MaxInt64/int64(time.Second) - 1)
	if s, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil && s > 0 && !math.IsInf(s, 0) && !math.IsNaN(s) && s <= maxSec {
		return time.Duration(s * float64(time.Second)), true
	}
	return DefaultLimit, false
}

// Path: lsof는 /usr/sbin(macOS)·/usr/bin(리눅스)에 있는데 launchd 작업의 PATH에는 /usr/sbin이 없다. PATH가 먼저(시험의 가짜 lsof)
func Path() string {
	for _, d := range append(filepath.SplitList(os.Getenv("PATH")), "/usr/sbin", "/sbin", "/usr/bin") {
		p := filepath.Join(d, "lsof")
		if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			return p
		}
	}
	return "lsof"
}

// Args: 열린 경로를 묻는 인자. -b: 멈출 수 있는 커널 호출(마운트 지점·파일의 stat·readlink)을 피한다 — 응답 없는 네트워크·
// 디스크 이미지 볼륨에서 lsof가 상한까지 묶이지 않게(경로는 커널이 주는 vnode 경로라 그대로 나온다. 피했다는 경고는 -w로 끔).
// -u <내 uid>: 내 프로세스만 — root가 아니면 lsof는 남의 프로세스 파일을 어차피 못 보고, 지울 후보도 내 폴더뿐이다.
// 후보만 묻는 +D는 -b와 함께 못 쓰고(lsof 사용 오류) 열거 비용도 같아 쓰지 않는다.
// -F fn: f 줄도 요청한다 — macOS lsof는 -F n에도 f 줄을 내지만 리눅스 lsof는 n 줄만 내 온전함 검사(레코드마다 f·n)를 못 넘는다.
// c: 명령 이름(인자 없이 — 누가 쥐었는지 기록, ht-stop-first-gaps)
func Args() []string {
	return []string{"-n", "-P", "-w", "-b", "-u", strconv.Itoa(os.Getuid()), "-F", "cfn"}
}

// Parse: lsof(Args) 출력에서 경로마다 그 경로를 연 프로세스들(「<pid>」, 명령 이름 c 줄이 있으면 「<pid> <이름>」). 출력이 온전한지 본다(E13·R-25):
// 요청한 -F cfn 꼴의 레코드만 — 「p<숫자>」로 시작하고 그 뒤 c·f·n 줄만, 레코드마다 f·n이 하나 이상. 그 밖의 줄(경고·진단·요청 안 한 필드), p 앞 줄,
// 빈·숫자 아닌 pid, 잘린 레코드가 있거나 lsof를 부른 이 프로세스의 경로 줄(n/…, 적어도 cwd)이 없으면 잘렸거나 다른 출력이라 nil(모름)
func Parse(out string) map[string][]string {
	if out == "" {
		return nil
	}
	m, me, pid, who, self := map[string][]string{}, strconv.Itoa(os.Getpid()), "", "", false
	nf, nn := 0, 0
	whole := func() bool { return pid == "" || nf > 0 && nn > 0 } // 앞 레코드가 온전한가(첫 레코드 전이면 참)
	for _, l := range strings.Split(strings.TrimSuffix(out, "\n"), "\n") {
		switch {
		case l == "":
			return nil
		case l[0] == 'p':
			if !whole() || len(l) == 1 || strings.Trim(l[1:], "0123456789") != "" {
				return nil
			}
			pid, who, nf, nn = l[1:], l[1:], 0, 0
		case pid == "": // 첫 p 앞 줄
			return nil
		case l[0] == 'c':
			if c := strings.TrimSpace(l[1:]); c != "" {
				who = pid + " " + c
			}
		case l[0] == 'f':
			nf++
		case l[0] == 'n':
			nn++
			if strings.HasPrefix(l, "n/") {
				self = self || pid == me // 이 프로세스의 경로 줄(cwd 등) — pipe·소켓 이름 줄만으로는 온전하다 보지 않는다(J5, 2026-12-12 ht-audit-fix-1212)
				m[l[1:]] = append(m[l[1:]], who)
			}
		default:
			return nil // 요청 안 한 필드·오류 문구·잘린 줄
		}
	}
	if pid == "" || !whole() || !self {
		return nil
	}
	return m
}

// Check: top 폴더(또는 그 아래)를 쥔 프로세스 「pid <pid> [<명령 이름>] <경로>」(앞 5개, except의 pid는 뺌 — 부른 쪽 자신) — 없으면 "", 모르면(list가 nil)
// unknown. 닫은 직후 자식(CodeGraph·훅)이 끝나는 짧은 사이를 wait 간격으로 두 번 더 본다. 정확한 pid를 죽이지 않는다(누가 쥐었는지만).
// list는 한 번 읽기(lsof Args → Parse, 실패면 nil)
func Check(top string, except map[string]bool, list func() map[string][]string, wait time.Duration) (why string, unknown bool) {
	tops := []string{filepath.Clean(top)}
	if real, err := filepath.EvalSymlinks(top); err == nil && real != tops[0] {
		tops = append(tops, real)
	}
	for i := 0; i < 3; i++ {
		if i > 0 {
			time.Sleep(wait)
		}
		by := list()
		if by == nil {
			why, unknown = "그 폴더를 쥔 프로세스를 모름(lsof 실패)", true
			continue
		}
		var held []string
		for p, pids := range by {
			for _, t := range tops {
				if p != t && !strings.HasPrefix(p, t+"/") {
					continue
				}
				for _, who := range pids {
					if pid, _, _ := strings.Cut(who, " "); !except[pid] {
						held = append(held, "pid "+who+" "+p)
					}
				}
				break
			}
		}
		if len(held) == 0 {
			return "", false
		}
		slices.Sort(held)
		why, unknown = fmt.Sprintf("그 폴더를 쥔 프로세스 %d개: %s", len(held), strings.Join(held[:min(5, len(held))], ", ")), false
	}
	return why, unknown
}
