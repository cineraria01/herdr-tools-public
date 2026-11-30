//go:build !windows

package main

// ht-stall-one-wait(2026-11-30 — 일부러 기다리는 레인을 「완료 뒤 멈춤」으로 올린 거짓 알림을 같은 자리에서 다섯 번 고친 뒤): 완료 뒤 멈춤은
// 정상 기다림을 따로 빼는 목록을 두지 않고 상태 한 장 Lane.Wait와 같은 한 곳(laneWait)·같은 시계(laneWaitEnd)에서 읽는다. 장면마다
// stallTick의 알림과 상태 한 장의 정상 기다림·lane-long이 같은 답인지 본다. 「지휘로 넘김」 줄은 실제로 적은 바퀴에만.
// 틀은 heldwait_test.go(hwSetup — 가짜 hc·hc-lane, 진짜 git)·takenfix_test.go(tfSetup)·stall_test.go(가짜 git 원격)

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/opsstate"
)

// swHcLane: 가짜 hc-lane(asTLane) 앞에 진짜 report --key의 한 번만 적기를 흉내 — 같은 키가 두 번째면 「<레인> 막힘: 이미 있음(키 <키>)」
// (cmd/hc-lane/report.go 꼴)을 찍고 0
const swHcLane = `#!/bin/sh
if [ "$1" = report ]; then
	k=""; n=""; prev=""
	for a in "$@"; do [ "$prev" = --key ] && k=$a; [ "$prev" = --name ] && n=$a; prev=$a; done
	echo "report $* KEYED" >>"$HC_T_LOG"
	if [ -n "$k" ]; then
		if grep -qxF "$k" "$HC_T_DIR/keys" 2>/dev/null; then echo "$n $2: 이미 있음(키 $k)"; exit 0; fi
		echo "$k" >>"$HC_T_DIR/keys"
	fi
	echo "$n $2: - $4"; exit 0
fi
exec "$HC_T_DIR/hc-lane.inner" "$@"
`

// swKeyed: 가짜 hc-lane을 키 흉내로 감싼다(그 밖 명령은 원래 가짜 그대로)
func swKeyed(t *testing.T, dir string) {
	t.Helper()
	b, err := os.ReadFile(dir + "/hc-lane")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir+"/hc-lane.inner", b, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir+"/hc-lane", []byte(swHcLane), 0o755); err != nil {
		t.Fatal(err)
	}
}

// swLsHc: 가짜 hc에 ls(레인 w1 터미널 살아 있음)·machine ls — 상태 한 장이 레인을 「열림」으로 읽게(hwSetup 꼴)
func swLsHc(t *testing.T, dir, status string) {
	t.Helper()
	wr(t, dir+"/hc", strings.Replace(asTHc, "case $1 in\n", "case $1 in\nls) printf '%s\\n' '{\"terminals\":[{\"address\":\"m/w1\",\"name\":\"w1\",\"state\":\"live\",\"status\":\""+
		status+"\"}]}'; exit 0 ;;\nmachine) echo '{\"machines\":[]}'; exit 0 ;;\n", 1))
}

// swSeen: 상태 한 장의 w1 정상 기다림·단계 나이(분)와 손댈 것의 lane-long:w1
func swSeen(t *testing.T) (w *opsstate.WaitOn, age int, long bool) {
	t.Helper()
	now := time.Now()
	age = -1
	for _, l := range stateCollect(now).Lanes {
		if l.Name == "w1" {
			w = l.Wait
			if l.StageAgeS != nil {
				age = *l.StageAgeS / 60
			}
		}
	}
	for _, it := range adviseNow(now).Items {
		long = long || it.Key == "lane-long:w1"
	}
	return
}

// swStall: run 바퀴의 stallTick 한 번(fetch·완료 판정 캐시를 비우고)과 그 출력
func (s *stT) swStall() string {
	s.t.Helper()
	FETCHED, FETCHBAD = "", ""
	pcDrop(s.repo)
	return captured(s.t, stallTick)
}

// ① 통과 보류(선행 미착지 — hw=pred) ② 지휘 양보(지휘가 edit --after로 다른 레인 뒤에 세움, 이 판 전 옛 꼴 held만): 완료 뒤 멈춤 0,
// 상태 한 장 정상 기다림 pred, lane-long 0 — 두 바퀴 돌려도 같다
func TestStallWaitHeld(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		t.Run(fmt.Sprint("옛 꼴 ", legacy), func(t *testing.T) {
			s := shStall(t)
			s.round()
			if legacy { // 지휘 양보 — hw를 적기 전 판의 held만
				r := arow("a1")
				wr(t, AT, strings.Join(r.Set(atFlags, "held"), "\t")+"\n")
			}
			for i := 0; i < 2; i++ {
				out := s.swStall()
				w, _, long := swSeen(t)
				t.Logf("%d바퀴 — stallTick 출력 %q · wait=%+v · lane-long=%v", i+1, out, w, long)
				if s.stalls() != 0 || w == nil || w.Kind != opsstate.WaitPred || long {
					t.Fatalf("%d바퀴: 완료 뒤 멈춤 %d wait=%+v long=%v 16칸 %q\n%s\n%s", i+1, s.stalls(), w, long, arow("a1").F(atFlags), out, s.logged())
				}
			}
		})
	}
}

// ③ 가져간 fix 판정을 고치는 중(수거 100분 뒤, 터미널 working): 완료 뒤 멈춤 0 · 상태 한 장 정상 기다림 fix · lane-long 0 — 고치기 전에는
// 단계 나이를 수거부터 세어 state_stage(90분)를 넘기면 lane-long이 「수거 뒤」 확인과 겹쳐 나갔다(한 일에 알림 두 문)
func TestStallWaitTakenFix(t *testing.T) {
	s := tfSetup(t, "working", "fix", 100*time.Minute)
	swLsHc(t, s.dir, "working")
	wr(t, DATA+"/try.tsv", "w1\tr1\tm\t-\t-\tm/w1\t"+stRun+"\n")
	wr(t, DATA+"/last.tsv", "w1\t완료\t"+s.sha[:8]+"\t"+time.Now().Add(-25*time.Hour).Format("15:04")+"\t글\t-\tfresh\tr1\n")
	out := captured(t, stallTick)
	w, _, long := swSeen(t)
	t.Logf("가져간 fix 고치는 중 — stallTick 출력 %q · wait=%+v · lane-long=%v", out, w, long)
	if s.stalls() != 0 || w == nil || w.Kind != opsstate.WaitFix || w.On != "a1" || long {
		t.Fatalf("완료 뒤 멈춤 %d wait=%+v long=%v\n%s", s.stalls(), w, long, s.logged())
	}
	// 손 뗀 줄(fixgo)은 정상 기다림이 아니다 — 지금처럼 센다
	aupd("a1", cv{atFlags, arow("a1").F(atFlags) + ",fixgo"})
	if w, _, _ := swSeen(t); w != nil {
		t.Fatalf("fixgo 줄에 정상 기다림 %+v", w)
	}
}

// ④ 병합 줄(병합기가 살아 있고 그 제출이 줄에 있음): 완료 뒤 멈춤 0 · 정상 기다림 merge · lane-long 0
func TestStallWaitMerge(t *testing.T) {
	s := shStall(t)
	s.setAfter("-")
	repo := t.TempDir()
	stGit(t, repo, "init", "-q", "-b", "main")
	stGit(t, repo, "commit", "-q", "--allow-empty", "-m", "처음")
	confLines = append(confLines, "merger app m")
	TERMS = append(TERMS, Term{M: "m", Addr: "m/mg", Name: "merger-app", Cwd: repo})
	// 큐는 바퀴가 읽은 그대로(mqload가 채우는 MQS 꼴 — 프로젝트·참조·sha). 원격 없는 저장소라 병합기 참조 판정(stallMerger)은 건너뛴다 —
	// 줄에 있음은 정상 기다림 한 곳(laneWait)이 본다. mergerAliveTick이 바퀴마다 큐를 다시 읽으니 같은 큐를 쥐여 준다
	keep := func() {
		MQP, MQS, MQBAD, maSnap = ",app", []Row{{"app", "refs/merge-queue/1795349900-w1", strings.Repeat("6", 40)}}, "", mqSnap{}
	}
	keep()
	mergerAliveTick()
	if x := maLoad()["app"]; x.St != "alive" || !has(x.Lanes, "w1") {
		t.Fatalf("병합기 살아 있음 기록: %+v", x)
	}
	wr(t, AT, strings.Join(arow("a1").Set(atState, "taken"), "\t")+"\n")
	keep()
	out := s.swStall()
	keep()
	w, _, long := swSeen(t)
	t.Logf("병합 줄 — stallTick 출력 %q · wait=%+v · lane-long=%v", out, w, long)
	if s.stalls() != 0 || w == nil || w.Kind != opsstate.WaitMerge || long {
		t.Fatalf("완료 뒤 멈춤 %d wait=%+v long=%v\n%s\n%s", s.stalls(), w, long, out, s.logged())
	}
}

// ⑤ 진짜 멈춤(통과 수거 뒤 착지·제출 없음): 완료 뒤 멈춤은 한 번, 「지휘로 넘김」 줄은 실제로 적은 첫 바퀴에만(hc-lane은 바퀴마다 불리지만
// 키로 한 번만 적는다). 상태 한 장은 정상 기다림 없음·lane-long — 두 판정이 같은 값을 본다
func TestStallWaitRealOnce(t *testing.T) {
	s := shStall(t)
	swKeyed(t, s.dir)
	s.setAfter("-")
	s.round()
	wr(t, AT, strings.Join(arow("a1").Set(atState, "taken"), "\t")+"\n")
	sent := 0
	for i := 0; i < 3; i++ {
		out := s.swStall()
		t.Logf("%d바퀴 stallTick 출력\n%s", i+1, out)
		sent += strings.Count(out, "지휘로 넘김 w1")
	}
	calls := strings.Count(s.logged(), "--key hf:w1:stall:")
	w, _, long := swSeen(t)
	if calls != 3 || sent != 1 || w != nil || !long {
		t.Fatalf("hc-lane 부름 %d(기대 3) · 「지휘로 넘김」 %d줄(기대 1) · wait=%+v · lane-long=%v\n%s", calls, sent, w, long, s.logged())
	}
	b, err := os.ReadFile(s.dir + "/keys")
	if err != nil || strings.Count(string(b), "hf:w1:stall:") != 1 {
		t.Fatalf("적힌 사건 열쇠: %q %v", b, err)
	}
}

// ⑥ 같은 시계: 통과를 수거해 끝 상태가 된 차수는 마지막 수거 확인·깨운 시각(13·14칸)부터 — 완료 뒤 멈춤과 상태 한 장 단계 나이가
// 같은 시각부터 센다(고치기 전 단계 나이는 감사 앞 완료부터라 수거 5분 뒤 레인이 「같은 단계에 100분」으로 나갔다)
func TestStallWaitSameClock(t *testing.T) {
	s := shStall(t)
	s.setAfter("-")
	s.round()
	put := func(ago time.Duration) {
		r := arow("a1").Set(atState, "taken")
		r = Row(r).Set(atWoke, strconv.FormatInt(time.Now().Add(-ago).Unix(), 10))
		wr(t, AT, strings.Join(r, "\t")+"\n")
	}
	put(5 * time.Minute)
	s.swStall()
	w, age, long := swSeen(t)
	if s.stalls() != 0 || w != nil || age != 5 || long {
		t.Fatalf("수거 5분 뒤: 완료 뒤 멈춤 %d wait=%+v 단계 나이 %d분(기대 5) long=%v\n%s", s.stalls(), w, age, long, s.logged())
	}
	put(95 * time.Minute)
	s.swStall()
	if _, age, long := swSeen(t); s.stalls() != 1 || age != 95 || !long {
		t.Fatalf("수거 95분 뒤: 완료 뒤 멈춤 %d(기대 1) 단계 나이 %d분 long=%v\n%s", s.stalls(), age, long, s.logged())
	}
	if !strings.Contains(s.logged(), "w1 완료 뒤 멈춤 — 95분째") {
		t.Fatalf("분 수는 수거 뒤부터: %s", s.logged())
	}
}
