package main

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/rest"
)

// 멈춘 agy 레인(A-2): agy(Antigravity)는 Claude의 진행 표시 줄·shell-snapshots가 없다 — working인데 화면 본문(프롬프트 구분선 위, 숫자·
// 스피너 뗀 지문)이 hang_min분 그대로이고, agy 본체 아래 도구 셸이 없고, 화면·쉼 판정에 배경 작업·하위 에이전트가 없으면 멈춤
const agyScr = "● 검증 결과를 정리한다\n  파일 3개를 읽었다\n\n⠋ Reticulating splines (12m 3s · esc to cancel)\n" +
	"╭──────────────────────────────────────────╮\n│ >                                        │\n╰──────────────────────────────────────────╯\n" +
	"~/w/proj (ht-a)          g3-pro (91% context left)\n"

func TestHangAgyBody(t *testing.T) {
	a := hangFP(agyBody(agyScr))
	// 스피너·경과 시간·남은 문맥 %·바뀌는 재치 문구 줄(esc to cancel)은 지문에 안 든다
	b := hangFP(agyBody(strings.NewReplacer("⠋", "⠙", "12m 3s", "13m 9s", "91%", "88%", "Reticulating splines", "Consulting the oracle").Replace(agyScr)))
	if a != b {
		t.Fatalf("진행 표시·상태 줄만 바뀌면 같은 지문이어야\n%q\n%q", agyBody(agyScr), agyBody(strings.Replace(agyScr, "12m 3s", "13m 9s", 1)))
	}
	if c := hangFP(agyBody(strings.Replace(agyScr, "파일 3개를", "파일 4개와 그 시험을", 1))); c == a {
		t.Fatal("본문이 바뀌면 다른 지문")
	}
	quoted := "● 「1 timer running」 글을 본문에서 인용\n" + strings.Repeat("본문\n", 30) + agyScr
	for _, c := range []struct {
		scr  string
		want bool
	}{
		{agyScr, false},
		{strings.Replace(agyScr, "esc to cancel", "esc to cancel · 1 timer running", 1), true},
		{strings.Replace(agyScr, "g3-pro", "2 tasks running · g3-pro", 1), true},
		{quoted, false},
	} {
		if got := agyBgScreen(c.scr); got != c.want {
			t.Errorf("agyBgScreen = %v, 바람 %v: %q", got, c.want, c.scr)
		}
	}
}

func TestAgyToolShells(t *testing.T) {
	base := "100 1 zsh -l\n200 100 sh -c exec \"$@\" jobtmp /t w exec agy\n201 200 /home/u/.local/bin/agy --model g3\n" +
		"202 201 node /x/mcp-server.js\n203 201 sh -c npx -y some-mcp\n900 1 agy\n901 900 bash -c go test ./...\n"
	for _, c := range []struct {
		name, ps string
		want     int
	}{
		{"MCP·래퍼·남의 터미널 셸은 안 셈", base, 0},
		{"agy 아래 도구 셸", base + "204 201 /bin/bash -c go test ./...\n", 1},
		{"도구 셸의 자식 셸도 agy 아래", base + "204 201 zsh -c make\n205 204 sh -c cc x.c\n", 2},
		{"agy 본체를 못 찾으면 자손의 -c 셸을 모두 셈(멈춤으로 치지 않는 쪽)", "100 1 zsh -l\n201 100 renamed-cli\n204 201 bash -c sleep 9\n", 1},
	} {
		if got := agyToolShells(c.ps, 100); got != c.want {
			t.Errorf("%s: %d, 바람 %d", c.name, got, c.want)
		}
	}
}

func TestHangAgyTick(t *testing.T) {
	now := time.Now()
	fp := hangFP(agyBody(agyScr))
	old := fmt.Sprintf("w\tm/w\ta\t%d\t%s\n", now.Add(-16*time.Minute).Unix(), fp)
	idle := "61774 1 zsh -l\n61775 61774 agy --model g3\n61777 61775 node /x/mcp.js\n500 1 agy\n501 500 bash -c sleep 99\n"
	tool := idle + "61790 61775 bash -c go test ./...\n"
	run := rest.Line(rest.Verdict{State: rest.Busy, Sid: "c1", Sig: rest.AgyWhyRun})
	kids := rest.Line(rest.Verdict{State: rest.Busy, Sid: "c1", Sig: rest.AgyWhyRun + " · agy 하위 에이전트 2개 도는 중"})
	// 결함 3970458003f0: agy 화면 꼴은 실물로 확인 전이다 — 본문이 비었거나(지문이 늘 같아 「그대로」가 증거가 못 됨) 아래쪽에 턴 진행 표식
	// (esc to cancel·interrupt)이 없으면 화면 글자에 기대는 Escape를 보내지 않고 알리기만(hang.go 판 실물 점검 보류와 같은 방향)
	blank := agyScr[strings.Index(agyScr, "⠋"):]
	noMark := strings.Replace(agyScr, "⠋ Reticulating splines (12m 3s · esc to cancel)\n", "", 1)
	prevOf := func(scr string) string {
		return fmt.Sprintf("w\tm/w\ta\t%d\t%s\n", now.Add(-16*time.Minute).Unix(), hangFP(agyBody(scr)))
	}
	if agyBody(blank) != "" || agyBody(noMark) == "" {
		t.Fatalf("차림: 빈 본문 %q, 표식 없는 본문 %q", agyBody(blank), agyBody(noMark))
	}
	for _, c := range []struct {
		name, scr, ps, prev, rest, knobs, want, row string
		keys                                        int
	}{
		{name: "처음 봄 — 적기만", scr: agyScr, ps: idle, rest: run, row: "a"},
		{name: "16분 그대로·도구 셸·배경 없음 — 끊고 이어 보냄", scr: agyScr, ps: idle, prev: old, rest: run,
			want: "w 멈춘 레인(agy) — 화면 16분 그대로", keys: 1, row: "a"},
		// 감사 L1: 쉼 판정이 모름(묻기 실패·옛 판 hc-sweep·DB 못 읽음)이면 배경 일을 모른다 — 끊지 않고 알리기만(도구 셸 모름과 같은 방향)
		{name: "쉼 판정 묻기 실패 — 끊지 않고 알리기만", scr: agyScr, ps: idle, prev: old, rest: "",
			want: "끊지 않음(그 기계 쉼 판정 모름", row: "a"},
		{name: "쉼 판정 모름, DB 못 읽음 — 끊지 않고 알리기만", scr: agyScr, ps: idle, prev: old,
			rest: rest.Line(rest.Verdict{Sig: "agy 대화 요약 DB " + rest.WhyUnread}), want: "agy 대화 요약 DB 못 읽음", row: "a"},
		{name: "hang_esc 0 — 알리기만", scr: agyScr, ps: idle, prev: old, rest: run, knobs: "hang_esc 0",
			want: "끊지 않음(손잡이 hang_esc 0)", row: "a"},
		{name: "도구 셸이 도는 중 — 멈춤 아님", scr: agyScr, ps: tool, prev: old, rest: run, row: "a"},
		{name: "하위 에이전트가 도는 중(쉼 판정) — 멈춤 아님", scr: agyScr, ps: idle, prev: old, rest: kids, row: "a"},
		{name: "화면에 배경 타이머 — 대상 아님", scr: strings.Replace(agyScr, "esc to cancel", "esc to cancel · 1 timer running", 1), ps: idle, prev: old, rest: run},
		{name: "화면이 바뀜 — 다시 셈", scr: strings.Replace(agyScr, "파일 3개를", "시험 파일을", 1), ps: idle, prev: old, rest: run, row: "a"},
		{name: "본문이 빈 화면 — 끊지 않고 알리기만", scr: blank, ps: idle, prev: prevOf(blank), rest: run,
			want: "끊지 않음(agy 화면 꼴 확인 안 됨", row: "a"},
		{name: "턴 진행 표식 없음 — 끊지 않고 알리기만", scr: noMark, ps: idle, prev: prevOf(noMark), rest: run,
			want: "끊지 않음(agy 화면 꼴 확인 안 됨", row: "a"},
	} {
		t.Run(c.name, func(t *testing.T) {
			DATA = t.TempDir()
			Q, LOCAL, dry, CONN = DATA+"/queue.tsv", "m", false, nil
			confLines = strings.Split(strings.TrimSpace("hang_min 15\n"+c.knobs), "\n")
			TERMS = []Term{{M: "m", Addr: "m/w", Name: "w", Status: "working", Agent: "antigravity"}}
			wr := func(f, s string) {
				if err := os.WriteFile(DATA+"/"+f, []byte(s), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			log := DATA + "/calls.log"
			// 시험 이름(임시 폴더 이름)에 괄호·빈칸이 들어도 깨지지 않게 스크립트 속 경로는 따옴표로(따옴표 없으면 sh 문법 오류로 hc read가
			// 실패해 지난 기록만 남는 시험이 헛통과)
			ql, D := "'"+log+"'", "'"+DATA+"'"
			wr("hc-lane", "#!/bin/sh\nprintf 'hc-lane %s\\n' \"$*\" >>"+ql+"\n")
			wr("scr.txt", c.scr)
			wr("ps.txt", c.ps)
			wr("ps", "#!/bin/sh\ncat "+D+"/ps.txt\n")
			if c.rest != "" {
				wr("hc-sweep", "#!/bin/sh\nprintf 'hc-sweep %s\\n' \"$*\" >>"+ql+"\nprintf '%s\\n' '"+c.rest+"'\n")
			} else {
				wr("hc-sweep", "#!/bin/sh\nexit 2\n")
			}
			wr("get.json", `{"address":"m/w","state":"live","name":"w","agent":"antigravity","pid":61774,"created_ms":1,"cwd":"/wt","status":null}`+"\n")
			wr("hc", "#!/bin/sh\nprintf 'hc %s\\n' \"$*\" >>"+ql+"\ncase $1 in\nread) cat "+D+"/scr.txt;;\nget) cat "+D+"/get.json;;\nesac\nexit 0\n")
			t.Setenv("PATH", DATA+":"+os.Getenv("PATH"))
			wr("queue.tsv", strings.Join([]string{"w", "app", "b", "-", "m", "up", "m", "m/w", "-", "t", "-", "own", "normal", "-", "auto", "-", "r1"}, "\t")+"\n")
			if c.prev != "" {
				wr("hang.tsv", c.prev)
			}
			hangTick(now)
			b, _ := os.ReadFile(log)
			calls := string(b)
			if !strings.Contains(calls, "hc read m/w") { // 모든 경우가 화면을 읽는다 — 가짜 도구가 깨져 헛통과하지 않게
				t.Fatalf("화면을 읽지 않음(가짜 도구 실패?): %q", calls)
			}
			if c.want == "" && strings.Contains(calls, "hc-lane report") {
				t.Fatalf("알리지 않아야: %q", calls)
			}
			if c.want != "" && (!strings.Contains(calls, "hc-lane report 막힘 - ") || !strings.Contains(calls, c.want)) {
				t.Fatalf("알림 %q 없음: %q", c.want, calls)
			}
			if n := strings.Count(calls, "hc keys m/w esc"); n != c.keys {
				t.Fatalf("hc keys esc %d번 — 바람 %d: %q", n, c.keys, calls)
			}
			if c.keys > 0 && !strings.Contains(calls, "hc send m/w 앞 요청이 16분 멈춰 끊었다") {
				t.Fatalf("이어 가라는 글 없음: %q", calls)
			}
			h, _ := os.ReadFile(DATA + "/hang.tsv")
			got := ""
			if r := splitRow(strings.TrimSpace(string(h))); len(h) > 0 {
				got = r.F(hgKind)
			}
			if got != c.row {
				t.Fatalf("hang.tsv 종류 %q — 바람 %q (%q)", got, c.row, h)
			}
		})
	}
}
