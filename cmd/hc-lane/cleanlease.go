package main

// clean의 레인 주인·임대(셸 판 lib/hc-lane/clean.sh의 clean_owner·clean_lease와 같은 판정)

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"

	"herdr-tools/internal/events"
	"herdr-tools/internal/verified"
)

// legacyParked: 대상 기계(--on이면 그 기계, 아니면 이 기계) 사건(events.tsv)에서 그 레인의 마지막 주차·제출 사건이 그 커밋(sha,
// 7자 이상 앞부분도)의 「주차」인가 — 옛 판 주차(원격 lane/<레인>)를 반송된 제출 가지와 가른다(gofix L07). 주차 사건은 레인이 돈
// 기계에 적히니 --on이면 그 기계 것을 읽는다(재감사 R-24). 못 읽으면 false(멈춤 쪽)
func legacyParked(lane, sha string) bool {
	p, _ := legacyParkedK(lane, sha)
	return p
}

// legacyParkedK: legacyParked와 같고, 사건을 읽었나(known)를 함께 — 띄우기는 못 읽음을 확정 거절(종료 11)로 읽지 않는다(fill-reject-hold 감사 중간-1)
func legacyParkedK(lane, sha string) (parked, known bool) {
	var ls []string
	if on != "" {
		// 통째 읽기 — 출력 상한에 잘리면 나눠 읽어 조립하고, 못 하면 모름(evfull.go — 옛 판은 잘림을 모름으로만 끝내 큰 사건 파일의 기계에서 늘 모름)
		out, err := evRemoteAll(on)
		if err != nil {
			return false, false
		}
		ls = lines(out)
	} else {
		var err error
		// 파일 없음은 사건 없음(원격 evrd도 없으면 빈 출력·종료 0) — 그 밖의 읽기 실패만 모름
		if ls, err = readLines(evdir() + "/events.tsv"); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return false, false
		}
	}
	return lastParkIs(ls, lane, sha), true
}

// lastParkIs: 사건 줄들에서 그 레인의 마지막 주차·제출 사건이 그 커밋의 「주차」인가
func lastParkIs(ls []string, lane, sha string) bool {
	ok := false
	for _, l := range ls {
		x := events.Cols(l)
		if x.N < 6 || x.Lane != lane || (x.State != "주차" && x.State != "제출") {
			continue
		}
		ok = x.State == "주차" && len(x.SHA) >= 7 && strings.HasPrefix(sha, x.SHA)
	}
	return ok
}

// cleanOwner: 가지 별칭으로 정리할 때도 띄울 때 기록한 레인 이름과 임대 커밋을 쓴다(owner·saved). 조회 실패면 false
func cleanOwner() bool {
	owner = name
	if owner == "" {
		owner = branch
	}
	if name == "" && os.Getenv("LANE_BRANCH") == branch {
		owner = os.Getenv("HC_LANE")
		if owner == "" {
			owner = branch
		}
	}
	var r int
	saved, r = xout("git", "-C", repo, "rev-parse", "-q", "--verify", "refs/hc-lease-owners/"+branch)
	if r != 0 && r != 1 {
		return false
	}
	if saved != "" {
		title, r := xout("git", "-C", repo, "log", "-1", "--format=%s", saved)
		if r != 0 || !strings.HasPrefix(title, "hc-lane lease ") {
			return false
		}
		owner, _, _ = strings.Cut(strings.TrimPrefix(title, "hc-lane lease "), " ")
	}
	return true
}

// cleanPre: 정리한 레인의 미리 검증 표식(refs/merge-pre/<레인>, reportpre.go)을 본 값 lease로 지운다 — 정리한 레인은 그 sha를 더
// 제출하지 않으니 병합기가 기준이 움직일 때마다 미리 검증을 다시 돌리지 않게(preverify-wait-cap). 제출된 레인의 추측은 표식이 아니라
// 추측 참조로 찾으니 지워도 그대로다. 실패는 알리기만 한다(정리는 성공 — 병합기가 나이 상한 HC_LANE_PRE_MAX에 치운다)
func cleanPre() {
	lanes := []string{owner}
	if l := os.Getenv("HC_LANE"); l != "" && l != owner && os.Getenv("LANE_BRANCH") == branch {
		lanes = append(lanes, l) // 자기 정리 — 표식은 report가 HC_LANE 이름으로 올렸다
	}
	var refs []string
	for _, l := range lanes {
		if lnameOK(l) {
			refs = append(refs, verified.PreRefs+l, stackDoneRefs+l) // 완료 커밋 표식도 같은 때(stackdone.go)
		}
	}
	if len(refs) == 0 {
		return
	}
	o, r := xoutQ(append([]string{"git", "-C", repo, "ls-remote", "origin"}, refs...)...)
	if r != 0 {
		errf("hc-lane clean: 미리 검증 표식 조회 실패 — 두면 병합기가 나이 상한에 치운다\n")
		return
	}
	args := []string{"git", "-C", repo, "push", "-q", "origin"}
	var gone []string
	for _, ln := range strings.Split(o, "\n") {
		if f := strings.Fields(ln); len(f) == 2 && slices.Contains(refs, f[1]) {
			args = append(args, "--force-with-lease="+f[1]+":"+f[0], ":"+f[1])
			gone = append(gone, f[1])
		}
	}
	switch {
	case len(gone) == 0:
	case dry:
		fmt.Printf("[dry-run] 미리 검증 표식 지움: %s\n", strings.Join(gone, " "))
	case xrun(nil, os.Stderr, args...) != 0:
		errf("hc-lane clean: 미리 검증 표식을 지우지 못했다 — 두면 병합기가 나이 상한에 치운다\n")
	default:
		fmt.Printf("미리 검증 표식 지움: %s\n", strings.Join(gone, " "))
	}
}

// keepOffSelf:자기 레인(HC_LANE이 이 가지·이름)을 정리했으면 자기 터미널(HC_TERMINAL_ID)의 hc keep을 끈다. Herdr 창에 붙인
// 터미널은 keep이 켜져 에이전트가 끝나면 셸로 남아 그 기계 hc-fill 자리를 붙잡았다(2026-11-21 mini-m4 land-claim-net 13시간).
// 다른 레인 정리(hc-sweep·gc)·dry-run은 건드리지 않는다. 실패는 알리기만 한다(정리는 이미 끝남)
func keepOffSelf() {
	self, ln := os.Getenv("HC_TERMINAL_ID"), os.Getenv("HC_LANE")
	if dry || self == "" || ln == "" || (ln != branch && ln != name) {
		return
	}
	if _, r := hcRun(30, errDrop, "keep", self, "--off"); r != 0 {
		errf("hc-lane clean: 자기 터미널 %s keep 끄기 실패(종료 %d) — hc-sweep이 착지 증거로 정리한다\n", self, r)
	}
}

// cleanLease: 정리가 끝나면 이 실행의 임대만 놓고, 이 실행의 미리 검증·완료 커밋 표식만 지운다. 표식에는 실행 칸이 없어 레인 임대
// (refs/hc-lanes/<레인> — 실행 하나)로 가린다: 다른 실행이 쥐었으면(주차 레인이 다른 기계에서 다시 뜸) 표식도 그 실행의 것이라 둔다 —
// 옛 판은 저장소·가지로만 묶여 늦은 정리(hc-sweep 다음 바퀴)가 새 실행의 표식을 지웠다(2026-12-03 감사 atpdxrz 낮음 1). 새 실행은 뜰 때
// 임대를 먼저 잡고 완료 보고 때 표식을 올리니, 임대를 본 뒤 표식을 읽어 본 값으로 지우면 그 사이 새 표식을 덮지 않는다
func cleanLease() {
	if !remote {
		return
	}
	if !cleanOwner() {
		errf("hc-lane clean: 임대 기록 조회 실패 — 임대를 보존한다\n")
		return
	}
	token := saved
	if os.Getenv("HC_LANE") == owner && os.Getenv("HC_LANE_LEASE") != "" {
		token = os.Getenv("HC_LANE_LEASE")
	}
	cur, r := leaseX("show", owner, "")
	switch v := firstWord(cur); {
	case r != 0:
		errf("hc-lane clean: 임대를 읽지 못했다 — 미리 검증 표식을 둔다(병합기가 나이 상한에 치운다)\n")
	case v != "-" && v != token:
		fmt.Printf("미리 검증 표식 보존: refs/hc-lanes/%s 를 다른 실행이 쥐었다 — 표식도 그 실행의 것\n", owner)
	default:
		cleanPre()
	}
	if token == "" {
		return
	}
	if dry {
		fmt.Printf("[dry-run] 이 실행의 임대 refs/hc-lanes/%s 확인\n", owner)
		return
	}
	_, r = leaseX("drop", owner, token)
	switch r {
	case 0:
		fmt.Printf("임대 확인: refs/hc-lanes/%s 없음(놓음)\n", owner)
	case 3:
		fmt.Printf("임대 보존: refs/hc-lanes/%s 는 다른 실행의 것\n", owner)
	default:
		errf("hc-lane clean: 임대를 확인하지 못했다 — 같은 clean으로 다시 시도\n")
		return
	}
	if token == saved && xrun(os.Stdout, os.Stderr, "git", "-C", repo, "update-ref", "-d", "refs/hc-lease-owners/"+branch, saved) != 0 {
		errf("hc-lane clean: 이전 임대 기록 정리 실패\n")
	}
}
