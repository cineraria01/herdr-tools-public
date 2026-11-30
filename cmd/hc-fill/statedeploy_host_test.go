package main

// ht-ctl-coord-paths ②(2026-11-30): 배포 기록·배포 표식·범용 저장소는 herdr-sync가 도는 기계(배포 기계)의 것이다 — 설정 on-land 줄 가운데
// herdr-sync를 부르는 줄이 `… --on <기계> …`면 그 기계, 아니면 이 기계(LOCAL). 대기열을 다른 기계(제어 기계)로 넘긴 뒤 배포를 지휘 기계에
// 두면 상태가 「배포 기록 없음 — 이 기계에서 배포한 적 없음」만 보였다. 가짜 hc의 exec는 원격 HOME(rh)으로 그 자리에서 돈다

import (
	"os"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/opsstate"
)

func dhRemote(t *testing.T) (rh string) {
	t.Helper()
	dhFx(t)
	rh = t.TempDir()
	repo := os.Getenv("HERDR_TOOLS_REPO")
	t.Setenv("HERDR_TOOLS_REPO", "") // 이 기계 환경은 배포 기계 저장소가 아니다 — repo 줄로
	for i, l := range confLines {
		if strings.HasPrefix(l, "on-land deploy ") {
			confLines[i] = "on-land deploy tools hc exec --on dhost -- herdr-sync --landed"
		}
	}
	confLines = append(confLines, "repo tools dhost "+repo)
	if err := os.MkdirAll(rh+"/.local/state/herdr-sync", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(HOME+"/.local/state/herdr-sync/deploy.tsv", rh+"/.local/state/herdr-sync/deploy.tsv"); err != nil {
		t.Fatal(err)
	}
	hc := "#!/bin/sh\ncase \"$1\" in exec) while [ \"$1\" != -- ]; do shift; done; shift; HOME='" + rh + "' exec \"$@\";;" +
		" ls) cat '" + DATA + "/lsjson';; machine) cat '" + DATA + "/mls' || exit 1;; esac\n"
	if err := os.WriteFile(DATA+"/hc", []byte(hc), 0o755); err != nil {
		t.Fatal(err)
	}
	DEPLOYAT = nil
	t.Cleanup(func() { DEPLOYAT = nil })
	return rh
}

func TestDeployRemoteHost(t *testing.T) {
	rh := dhRemote(t)
	if h, r := deployTarget(); h != "dhost" || r == "" || r != repoOf("tools", "dhost") {
		t.Fatalf("배포 기계 %q 저장소 %q", h, r)
	}
	var s opsstate.State
	src := stateDeploy(&s, time.Now())
	if src.Why != "" || len(s.Deploy) != 1 || s.Deploy[0].Machine != "m" || s.Deploy[0].Behind == nil || *s.Deploy[0].Behind != 5 {
		t.Fatalf("배포 칸: %+v %+v", src, s.Deploy)
	}
	if deployAt("m") == 0 {
		t.Fatal("배포 직후 점검 차례가 배포 기계 기록을 못 읽음")
	}
	// 배포 기계에서 배포가 도는 중 → 보류
	os.WriteFile(rh+"/.local/state/herdr-sync/deploying", []byte(itoa(int64(os.Getpid()))+"\tx\n"), 0o644)
	if h := deployHold(time.Now()); !strings.Contains(h, "배포 도는 중(dhost herdr-sync pid ") {
		t.Fatalf("배포 기계의 도는 표식: %q", h)
	}
	// 옛 기록의 「맥=」은 그 기록을 쓴 기계(배포 기계) — 이 기계(제어 기계 m)가 아니다(감사 atpbima-7nudeo 중간 2)
	tsv := rh + "/.local/state/herdr-sync/deploy.tsv"
	b, _ := readFile(tsv)
	f := strings.Split(strings.TrimSpace(b), "\t")
	f[7] = "맥=씀"
	os.WriteFile(tsv, []byte(b+strings.Join(f, "\t")+"\n"), 0o644)
	var s3 opsstate.State
	stateDeploy(&s3, time.Now())
	if len(s3.Deploy) != 2 || s3.Deploy[0].Machine != "m" || s3.Deploy[1].Machine != "dhost" {
		t.Fatalf("옛 「맥」 줄은 배포 기계로: %+v", s3.Deploy)
	}
	// 배포 기계에 기록이 없으면 그 기계 이름과 함께
	os.Remove(rh + "/.local/state/herdr-sync/deploy.tsv")
	var s2 opsstate.State
	if src := stateDeploy(&s2, time.Now()); !strings.Contains(src.Why, "배포 기록 없음") || !strings.Contains(src.Why, "배포 기계 dhost에서") {
		t.Fatalf("기록 없음: %+v", src)
	}
}

// 기계 하나(on-land가 이 기계에서 herdr-sync) — 지금과 같다
func TestDeployLocalHost(t *testing.T) {
	dhFx(t)
	if h, r := deployTarget(); h != LOCAL || r != os.Getenv("HERDR_TOOLS_REPO") {
		t.Fatalf("배포 기계 %q 저장소 %q", h, r)
	}
}
