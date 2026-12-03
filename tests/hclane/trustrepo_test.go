package hclane_test

// ht-trust-dialog: Claude Code 2.1.335가 다른 저장소의 작업 트리에서 띄울 때 내는 「저장소 전체를 믿겠냐」 창(2026-12-03 실측 —
// 「This folder is part of the repository at:」·다음 줄 저장소·「Yes, I trust this folder and its repository」). hc-lane 띄운 직후 확인은
// 키를 아무것도 보내지 않고(lane.auto_trust on이어도) 운영 사건 hc-trust-repo 「사람 할 일: 폴더 믿음 확인 — <기계> <저장소>」를 한 번
// 적는다(같은 터미널 — 같은 키 — 에 다시 안 감). 판정은 internal/trustq 한 곳

import (
	"os"
	"path/filepath"
	"strings"
)

func init() { reg(100, "trust-repo", trustRepoSec) }

func trustRepoSec(k *K) {
	k.mk("ttr")
	R, T := k.R, k.T
	SC := T + "/screen-repo"
	write(k.t, SC, strings.Join([]string{" Accessing workspace:", "", " " + R + ".wt/lane-rp", "",
		" Quick safety check: Is this a project you created or one you trust? (Like your own code)", "", " Security guide", "",
		" This folder is part of the repository at:", " " + R,
		" Saying yes trusts that whole repository, including anything added there later, and its settings can run commands.", "",
		" ❯ No, exit", "   Yes, I trust this folder and its repository", "", " Enter to confirm · Esc to cancel"}, "\n")+"\n")
	evs := func() string { return read(filepath.Join(T, ".local/state/hc-lane/events.tsv")) }
	want := "사람 할 일: 폴더 믿음 확인 — "

	// Claude는 이 창에서도 status(blocked)를 낸다 — 화면을 보고 알린 뒤 지금처럼 시작은 됨(사람이 고르면 첫 지시로 이어 간다)
	os.Remove(k.HCLOG + ".keys")
	k.runE([]string{"HC_FAKE_SCREEN=" + SC}, "--name", "lane-rp", "--repo", R, "--", "claude")
	k.check("저장소 믿음 창: 키를 아무것도 안 보냄", !exists(k.HCLOG+".keys"))
	k.check("저장소 믿음 창: 운영 사건 hc-trust-repo 막힘 한 번(저장소 경로·그 터미널)", strings.Count(evs(), want) == 1 &&
		strings.Contains(evs(), "\thc-trust-repo\t막힘\t") && strings.Contains(evs(), " "+R+" — 그 터미널(t9zz)") && strings.Contains(evs(), "hc-trust-repo:t9zz"))

	// status가 안 잡히는 채로 상한이 지나면 종료 5, 까닭에 폴더 믿음 — 같은 터미널(같은 키)에는 알림을 다시 내지 않는다
	k.runE([]string{"HC_FAKE_SCREEN=" + SC, "HC_FAKE_NOSTATUS=1"}, "--start-wait", "1", "--name", "lane-rp2", "--repo", R, "--", "claude")
	k.check("저장소 믿음 창·status 없음: 종료 5, 까닭 「폴더 믿음 확인(사람 할 일)」, 키 없음", k.rc == 5 && strings.Contains(k.errf(), "폴더 믿음 확인(사람 할 일)") &&
		!exists(k.HCLOG+".keys"))
	k.check("같은 터미널에는 사람 할 일을 다시 안 냄", strings.Count(evs(), want) == 1)

	// lane.auto_trust off여도 알림은 같다(넘기기 설정과 상관없음 — 고르는 것은 사람). status가 이미 잡힌 꼴(실물: 창에서도 blocked)도
	// 화면을 본다 — 다른 터미널(w1/t9zz)이라 새 알림, 글의 기계는 주소의 기계
	k.conf("lane.auto_trust off")
	k.runE([]string{"HC_FAKE_SCREEN=" + SC, "HC_FAKE_RUN_ADDR=w1/t9zz"}, "--name", "lane-rp3", "--repo", R, "--", "claude")
	k.check("lane.auto_trust off·status 잡힘: 키 없음, 그 터미널 사람 할 일 한 번", !exists(k.HCLOG+".keys") && strings.Count(evs(), want) == 2 &&
		strings.Contains(evs(), want+"w1 "+R+" — 그 터미널(w1/t9zz)") && strings.Contains(evs(), "hc-trust-repo:w1/t9zz"))
	k.runE([]string{"HC_FAKE_SCREEN=" + SC, "HC_FAKE_NOSTATUS=1"}, "--start-wait", "1", "--name", "lane-rp4", "--repo", R, "--", "claude")
	k.check("lane.auto_trust off·status 없음: 까닭은 폴더 믿음", k.rc == 5 && !exists(k.HCLOG+".keys") && strings.Contains(k.errf(), "폴더 믿음 확인(사람 할 일)"))
	k.noconf()
}
