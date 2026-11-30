package main

// hc-fill merger why(= hc-lane merger --why, ht-merger-record-one): 병합기가 다른 기계여도 그 기계 hc-merger --state(run 바퀴와 같은 길)의
// 일지 요약을 낸다 — 옛 --why는 친 기계의 묵은 일지 숫자를 경고 없이 냈다. 못 읽으면 「모름(까닭)」·종료 1

import (
	"os"
	"strings"
	"testing"
	"time"
)

// whyFx: maFx(가짜 hc — exec --on은 이 기계에서 그대로, 가짜 hc-merger --state는 DATA/state-<클론 이름>.json)에 hc-merger가 받은 환경을 적게
func whyFx(t *testing.T, lsAll string, conf ...string) func() string {
	maFx(t, "", lsAll)
	confLines = conf
	os.WriteFile(DATA+"/hc-merger", []byte("#!/bin/sh\necho \"alone=$HC_MERGER_ALONE n=$HC_MERGER_HIST_N d=$2\" >>'"+DATA+"/env.log'\n"+
		"f='"+DATA+"'/state-$(basename \"$2\").json\n[ \"$1\" = --state ] || exit 2\n[ -f \"$f\" ] || exit 3\ncat \"$f\"\n"), 0o755)
	return func() string { b, _ := os.ReadFile(DATA + "/env.log"); return string(b) }
}

func TestMergerWhyRemote(t *testing.T) {
	env := whyFx(t, `{"terminals":[]}`, "local m", "merger app m2 /c/app", "merger web m2 /c/web", "merger solo m3 /c/solo")
	last := time.Now().Unix() - 125
	os.WriteFile(DATA+"/state-app.json", []byte(`{"v":1,"phase":"idle","hist":{"n":5,"why":"최근 착지 3번: 검증 건너뜀 1 · 직접 검증 2","lands":3,"last":`+itoa(last)+`,"old":2}}`), 0o644)
	os.WriteFile(DATA+"/state-web.json", []byte(`{"v":1,"phase":"idle"}`), 0o644) // 옛 판 hc-merger — 요약 없음
	// solo: 기록 없음(종료 3)
	var rc int
	out := captured(t, func() { rc = mergerWhy(5) })
	want := []string{
		"병합기 app m2: 최근 착지 3번: 검증 건너뜀 1 · 직접 검증 2 · 일지 마지막 줄 2m 전 · 누구 것인지 모르는 옛 일지 줄 2개 뺌(후보 커밋 없음·같은 큐·레인 줄 없음)",
		"병합기 web m2: 모름(그 기계 hc-merger가 옛 판 — 일지 요약 없음)",
		"병합기 solo m3: " + maOldMerger,
	}
	if strings.TrimSpace(out) != strings.Join(want, "\n") || rc != 1 {
		t.Fatalf("종료 %d\n%s", rc, out)
	}
	// m2에는 병합기가 둘(옛 줄은 누구 것인지 모름), m3에는 하나(옛 줄도 그 병합기 것) — 최근 착지 수는 그대로 넘긴다
	if e := env(); !strings.Contains(e, "alone= n=5 d=/c/app") || !strings.Contains(e, "alone=1 n=5 d=/c/solo") {
		t.Fatalf("hc-merger 환경:\n%s", e)
	}
}

// 설정에 클론이 없으면 hc ls --all의 그 기계 병합기 터미널 폴더(살아 있는 것 먼저). 다 읽으면 종료 0, 기본 N은 병합기 기본(환경 없음)
func TestMergerWhyCloneFromTerm(t *testing.T) {
	env := whyFx(t, `{"terminals":[{"address":"m2/t1","state":"live","name":"merger-app","agent":"zsh","cwd":"/c/app"},`+
		`{"address":"m2/t2","state":"finished","name":"merger-app","agent":"zsh","cwd":"/c/old"}]}`, "local m", "merger app m2")
	os.WriteFile(DATA+"/state-app.json", []byte(`{"v":1,"phase":"idle","hist":{"n":20,"why":"최근 착지 0번"}}`), 0o644)
	var rc int
	out := captured(t, func() { rc = mergerWhy(0) })
	if strings.TrimSpace(out) != "병합기 app m2: 최근 착지 0번 · 일지에 이 병합기 줄 없음" || rc != 0 || !strings.Contains(env(), "alone=1 n= d=/c/app") {
		t.Fatalf("종료 %d\n%s\n%s", rc, out, env())
	}
	confLines = []string{"local m"}
	if out := captured(t, func() { rc = mergerWhy(0) }); !strings.HasPrefix(out, "병합기 없음") || rc != 0 {
		t.Fatalf("병합기 없음: %d %s", rc, out)
	}
}
