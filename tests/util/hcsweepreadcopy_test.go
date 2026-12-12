package util_test

// ht-done-sweep-1212 ②: --read 레인(라벨 hc-lane=1, parent 없음)의 버리는 사본 <뿌리>/<6글자>/rc는 HEAD가 사본의 origin/main보다 앞선
// 검토 커밋이라 git cherry +(착지 전 커밋)로 R2를 못 타고 R3(6시간)까지 남았다. 사본에만 있는 것이 없음(고유 객체 0·원본에 HEAD·변경 0·
// 표식 일치·생성 흔적)이 입증되면 R2로 닫고 그 작업 폴더째 지운다 — CLI 실제 경로(hc ls → hc get → readCopyHeld → judge → closeTerm →
// jobDrop). 사본은 cmd/hc-lane/readcopy.go readCopySh와 같은 단계로 만든다

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/jobtmp"
)

// rcSweep: 원본 저장소(가지 lane에 검토 커밋)와 그 HEAD의 읽기 사본을 만들고, prep(사본 맨 위)을 돌린 뒤 쓸기를 한 번(args 더함) 돌린다
func rcSweep(t *testing.T, prep string, args ...string) (T, job, out string, rc int) {
	return rcSweepIdle(t, prep, 40*time.Minute, args...)
}

// rcSweepIdle: rcSweep과 같고 t5가 쉰 시간만 idle로
func rcSweepIdle(t *testing.T, prep string, idle time.Duration, args ...string) (T, job, out string, rc int) {
	T, e := j2Sweep(t)
	root := T + "/jroot"
	write(t, T+"/cfg/config", "sweep.disk_free_gb 0\nsweep.tmp_hours 0\njobtmp.root "+root+"\n")
	job = root + "/Ab12Cd"
	rcDir := job + "/rc"
	bash(t, T, e, `set -e; g() { git -c user.name=t -c user.email=t@t "$@"; }
g init -q --bare -b main o.git; g clone -q o.git repo 2>/dev/null; cd repo
echo a >a; g add a; g commit -qm base; g push -q origin HEAD:main
g switch -qc lane; echo b >b; g add b; g commit -qm lane
s=$(git rev-parse HEAD); gd=$(git rev-parse --path-format=absolute --git-common-dir); c=$1
mkdir -p "$(dirname "$c")"; git init -q "$c"
printf '%s\n' "$gd/objects" >"$c/.git/objects/info/alternates"
git for-each-ref --format='update %(refname) %(objectname)' refs/heads refs/remotes refs/tags | git -C "$c" update-ref --stdin
git -C "$c" remote add origin "$(git config --get remote.origin.url)"
git -C "$c" config remote.origin.pushurl "$2"
mkdir "$c/.git/hc-hooks"; printf '#!/bin/sh\nexit 1\n' >"$c/.git/hc-hooks/pre-push"; chmod 755 "$c/.git/hc-hooks/pre-push"
git -C "$c" config core.hooksPath "$c/.git/hc-hooks"
git -C "$c" -c advice.detachedHead=false checkout -q --detach "$s"
printf '%s\nrefs/heads/lane %s\n' "$PWD" "$s" >"$c/.git/hc-read-orig"`, rcDir, jobtmp.ReadNoPush)
	now := time.Now()
	created := now.Add(-90 * time.Minute)
	write(t, job+"/.hc-job", fmt.Sprintf("t5\naudit-x\n%d\n", created.Unix()+5))
	if prep != "" {
		bash(t, rcDir, e, prep)
	}
	old := now.Add(-2 * time.Hour) // 닫은 뒤 jobDrop의 유예(맨 위가 10분 안에 바뀜)에 걸리지 않게
	for _, p := range []string{job, job + "/.hc-job", rcDir} {
		os.Chtimes(p, old, old)
	}
	write(t, T+"/get-t5.json", fmt.Sprintf(`{"address":"t5","name":"audit-x","state":"live","pid":4343,"parent":null,"labels":{"hc-lane":"1","where":"m / 1"},`+
		`"where":"m / 1","status":{"app":"claude-code","state":"done"},"created_ms":%d,"status_ms":%d,"turn":3,"cwd":"%s"}`+"\n",
		created.UnixMilli(), now.Add(-idle).UnixMilli(), rcDir))
	write(t, T+"/ls.json", fmt.Sprintf(`{"terminals":[{"address":"t5","name":"audit-x","state":"live","status":"done","cwd":"%s"}]}`+"\n", rcDir))
	script(t, T+"/bin/hc", T, `#!/bin/bash
echo "$*" >>"@T@/hc.log"
case $1 in
  ls) [ -e "@T@/killed-t5" ] && { echo '{"terminals":[{"address":"t9","state":"live","status":"working","cwd":"/"}]}'; exit 0; }; exec cat "@T@/ls.json" ;;
  get) [ -e "@T@/killed-$2" ] && exec sed 's/"state":"live"/"state":"finished"/' "@T@/get-$2.json"
       [ -f "@T@/get-$2.json" ] && exec cat "@T@/get-$2.json"; exit 1 ;;
  read) echo "% " ;;
  kill) touch "@T@/killed-$2" ;;
  rm) ;;
  exec) shift; c=; while [ "$1" != -- ]; do [ "$1" != --cwd ] || c=$2; shift; done; shift
        cd "$c" && exec "$@" ;;
  *) exit 1 ;;
esac
`)
	out, rc = run(T, e, tool(t, "hc-sweep"), append([]string{"--only-under", T}, args...)...)
	return T, job, out, rc
}

// [②] 깨끗한 사본: 고유 객체 0·원본에 HEAD·표식 일치 → R2로 닫고 작업 폴더(사본째)를 지운다. 고치기 전에는 착지 전 커밋으로 남았다
func TestSweepReadCopyDoneClosed(t *testing.T) {
	T, job, out, rc := rcSweep(t, "")
	c := checker{t: t, out: &out, rc: &rc}
	c.ok("닫힘: R2 t5", strings.Contains(out, "닫힘: R2 t5 audit-x") && exists(T+"/killed-t5"))
	c.ok("작업 폴더(사본째) 지움", !exists(job) && strings.Contains(out, "지운 작업 임시(터미널 닫음): "+job))
	c.ok("원본 저장소·가지 그대로", exists(T+"/repo/.git") && strings.Contains(read(T+"/repo/.git/HEAD"), "lane"))
	c.ok("종료 0", rc == 0)
}

// [②] 실측 사례: 원본에서 가지를 지워도(객체는 남음) 사본 HEAD가 원본에 있으면 닫는다
func TestSweepReadCopyBranchGoneClosed(t *testing.T) {
	T, job, out, rc := rcSweep(t, `o=$(dirname "$(dirname "$(cat .git/objects/info/alternates)")"); git -C "$o" switch -q main && git -C "$o" branch -q -D lane`)
	c := checker{t: t, out: &out, rc: &rc}
	c.ok("원본 가지 지워짐(시험 준비)", !strings.Contains(read(T+"/repo/.git/HEAD"), "lane"))
	c.ok("가지 지운 원본: 닫힘 R2·폴더 지움", strings.Contains(out, "닫힘: R2 t5") && !exists(job))
}

// [②] 사본에만 있는 것(로컬 커밋·stash·추적 안 된 파일·원본 유실·표식 다름)이 있으면 닫지 않고 폴더도 남긴다 — dry-run 남김 줄에 까닭
func TestSweepReadCopyUniqueKept(t *testing.T) {
	for name, prep := range map[string]string{
		"사본 안 새 커밋": `git -c user.name=t -c user.email=t@t commit -q --allow-empty -m mine`,
		"stash":     `echo z >>a && git -c user.name=t -c user.email=t@t stash -q`,
		"추적 안 된 파일": `echo z >note.md`,
		"원본 저장소 유실": `o=$(dirname "$(dirname "$(cat .git/objects/info/alternates)")"); mv "$o" "$o.gone"`,
		"표식 이름 다름":  `printf 't5\nother-lane\n%s\n' "$(date +%s)" >../.hc-job`,
		"멈춘 git 작업": `git rev-parse HEAD >.git/MERGE_HEAD`,
	} {
		_, _, out, rc := rcSweep(t, prep, "--dry-run")
		c := checker{t: t, out: &out, rc: &rc}
		c.ok(name+": 닫을 것 아님·남김 까닭에 읽기 사본", !strings.Contains(out, "닫을 것: R2 t5") && strings.Contains(out, "읽기 사본: "))
		T, job, out, rc := rcSweep(t, prep)
		c = checker{t: t, out: &out, rc: &rc}
		c.ok(name+": hc kill 없음·폴더 남음", !exists(T+"/killed-t5") && exists(job+"/rc"))
	}
}

// [②] 입증 못 한 사본은 R3(6시간)이 지나도 닫지 않는다 — 닫으면 jobDrop이 작업 폴더째 지운다(고치기 전에는 R3로 닫고 지웠다)
func TestSweepReadCopyR3Kept(t *testing.T) {
	for name, prep := range map[string]string{
		"사본 안 새 커밋": `git -c user.name=t -c user.email=t@t commit -q --allow-empty -m mine`,
		"추적 안 된 파일": `echo z >note.md`,
	} {
		T, job, out, rc := rcSweepIdle(t, prep, 7*time.Hour)
		c := checker{t: t, out: &out, rc: &rc}
		c.ok(name+": 7시간 쉼에도 hc kill 없음·폴더 남음", !exists(T+"/killed-t5") && exists(job+"/rc") && !strings.Contains(out, "R3 t5"))
	}
	// 대조: 깨끗한 사본은 7시간이면 닫고 지운다
	T, job, out, rc := rcSweepIdle(t, "", 7*time.Hour)
	c := checker{t: t, out: &out, rc: &rc}
	c.ok("깨끗한 사본 7시간: 닫고 폴더 지움", exists(T+"/killed-t5") && !exists(job))
}
