package main

// 지휘 옆 worker 입증(balanced.go, 2026-12-12): parent·hc-lane 라벨 없이 herdr-balance로 붙인 worker는 상태 파일·탭 목록·자식 유무로
// 입증되면 worker R2, 하나라도 모르면 「사람이 연 칸(where)」 보호 그대로

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// balFix: 한 경우의 재료 — 상태 파일 글(file — "" 없음), 그 수정 시각(mtime), pending, hc ls --label 응답(tabLs — "" 실패),
// hc ls 응답(allLs), hc get 응답의 parent(gets — "FAIL"이면 get 실패, "GONE"이면 not_found)
type balFix struct {
	t            map[string]any
	file         string
	mtime        time.Time
	pending      bool
	tabLs, allLs string
	gets         map[string]string
	events       string // hc-lane events.tsv 내용(빈 글이면 파일 없음)
}

func balBase(now time.Time) *balFix {
	return &balFix{
		t: map[string]any{"address": "t7", "name": "w1", "state": "live", "turn": 3.0, "task_arg": true,
			"created_ms": float64(now.Add(-2 * time.Hour).UnixMilli()),
			"status":     map[string]any{"state": "done", "app": "claude"},
			"labels":     map[string]any{"herdr.tab": "tb1", "where": "w / 1"}},
		file:  `["t7","t9"]`,
		mtime: now.Add(-time.Hour),
		tabLs: `{"terminals":[` + balLs("t3", "claude", "idle") + `,` + balLs("t7", "claude", "done") + `,` + balLs("t9", "claude", "idle") + `]}`,
		allLs: `{"terminals":[` + balLs("t3", "claude", "idle") + `,` + balLs("t7", "claude", "done") + `,` + balLs("t9", "claude", "idle") + `,` +
			balLs("t11", "codex", "working") + `]}`,
		gets: map[string]string{"t3": "", "t9": "", "t11": "t3"}, // t11은 지휘 t3의 자식 — t7의 자식은 없음
	}
}

func balLs(a, agent, status string) string {
	if status != "" {
		status = `"` + status + `"`
	} else {
		status = "null"
	}
	return `{"address":"` + a + `","state":"live","agent":"` + agent + `","status":` + status + `,"cwd":"/tmp","name":"n` + a + `"}`
}

// balEvent: 다른 레인 t20의 사건 한 줄(13칸) — 받는 쪽(to)·주인(owner) 칸만 바꾼다
func balEvent(to, owner string) string {
	return strings.Join([]string{"2026-12-12T10:00:00Z", "m", "t20", "lane-x", "완료", "-", "끝", "2", to, "t20@5", owner, "-", "repo"}, "\t") + "\n"
}

// taskArg: 첫 작업을 인자로 받은 명령 실행만(사람이 연 셸·인자 없는 에이전트 창·옵션 끝은 아님)
func TestBalancedTaskArg(t *testing.T) {
	for argv, want := range map[string]bool{
		"agent-cli|run|--|--model|x|지시문을 읽고 진행하라":        true,
		"env|A=1|sh|-c|exec claude \"$1\"|_|review this": true,
		"agent-cli":       false,
		"claude|--resume": false,
		"/bin/zsh|-l":     false,
		"zsh":             false,
		"agent-cli|run":   false,
	} {
		if got := taskArg(strings.Split(argv, "|")); got != want {
			t.Errorf("taskArg(%q) = %v, 기대 %v", argv, got, want)
		}
	}
}

func (f *balFix) runner() runner {
	return func(d time.Duration, env []string, name string, args ...string) result {
		switch {
		case name == "hc" && len(args) == 4 && args[0] == "ls" && args[2] == "--label":
			if args[3] != "herdr.tab="+str(obj(f.t, "labels"), "herdr.tab") || f.tabLs == "" {
				return result{rc: 1, errs: "hc ls 실패"}
			}
			return result{out: f.tabLs}
		case name == "hc" && len(args) == 2 && args[0] == "ls":
			if f.allLs == "" {
				return result{rc: 1, errs: "hc ls 실패"}
			}
			return result{out: f.allLs}
		case name == "hc" && len(args) == 3 && args[0] == "get":
			p, ok := f.gets[args[1]]
			switch {
			case !ok || p == "GONE":
				return result{rc: 3, errs: `{"error":{"kind":"not_found"}}`}
			case p == "FAIL":
				return result{rc: 1, errs: "error: cannot reach the core"}
			case p != "":
				p = `"` + p + `"`
			default:
				p = "null"
			}
			return result{out: `{"address":"` + args[1] + `","state":"live","cwd":"/tmp","parent":` + p + `,"status":{"state":"idle"}}`}
		}
		return result{rc: 1, errs: "예상 밖 호출 " + name + " " + strings.Join(args, " ")}
	}
}

func (f *balFix) run(t *testing.T) (bool, string) {
	h := t.TempDir()
	old, oldLane := home, laneDir
	t.Cleanup(func() { home, laneDir = old, oldLane })
	home, laneDir = h, filepath.Join(h, "lane")
	if f.events != "" {
		if err := os.MkdirAll(laneDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(laneDir, "events.tsv"), []byte(f.events), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	d := filepath.Join(h, ".local/state/herdr-balance")
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	if f.file != "" {
		p := filepath.Join(d, "tb1.json")
		if err := os.WriteFile(p, []byte(f.file), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, f.mtime, f.mtime); err != nil {
			t.Fatal(err)
		}
	}
	if f.pending {
		if err := os.WriteFile(filepath.Join(d, "tb1.pending.json"), []byte(`{}`), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return balancedWorker(f.t, f.runner())
}

func TestBalancedWorkerProven(t *testing.T) {
	t.Setenv("HC_TERMINAL_ID", "t1")
	if ok, why := balBase(time.Now()).run(t); !ok {
		t.Fatalf("입증되어야 하는데 거짓: %s", why)
	}
}

func TestBalancedWorkerUnproven(t *testing.T) {
	now := time.Now()
	cases := map[string]func(f *balFix){
		"상태 파일 실종":      func(f *balFix) { f.file = "" },
		"깨진 JSON":       func(f *balFix) { f.file = `["t7"` },
		"숫자 원소":         func(f *balFix) { f.file = `["t7",9]` },
		"null 원소":       func(f *balFix) { f.file = `["t7",null]` },
		"null 파일":       func(f *balFix) { f.file = `null` },
		"배열에 없음":        func(f *balFix) { f.file = `["t9"]` },
		"pending 있음":    func(f *balFix) { f.pending = true },
		"파일이 created 앞": func(f *balFix) { f.mtime = now.Add(-3 * time.Hour) },
		"created_ms 없음": func(f *balFix) { delete(f.t, "created_ms") },
		"라벨 탭이 다른 탭(파일 없음)": func(f *balFix) { f.t["labels"] = map[string]any{"herdr.tab": "tb2", "where": "w / 1"} },
		"탭 목록에 자신 없음": func(f *balFix) {
			f.tabLs = `{"terminals":[` + balLs("t3", "claude", "idle") + `,` + balLs("t9", "claude", "idle") + `]}`
		},
		"탭 목록에 읽지 못한 항목": func(f *balFix) {
			f.tabLs = `{"terminals":[` + balLs("t3", "claude", "idle") + `,` + balLs("t7", "claude", "done") + `,{"address":"t9","state":"weird"}]}`
		},
		"main 없음(배열 밖 에이전트 없음)": func(f *balFix) {
			f.tabLs = `{"terminals":[` + balLs("t3", "zsh", "") + `,` + balLs("t7", "claude", "done") + `,` + balLs("t9", "claude", "idle") + `]}`
		},
		"이름 없음":                func(f *balFix) { delete(f.t, "name") },
		"turn 0":               func(f *balFix) { f.t["turn"] = 0.0 },
		"turn 없음":              func(f *balFix) { delete(f.t, "turn") },
		"app 없음":               func(f *balFix) { f.t["status"] = map[string]any{"state": "done"} },
		"셸 칸":                  func(f *balFix) { f.t["shell"] = true },
		"탭 라벨 없음":              func(f *balFix) { f.t["labels"] = map[string]any{"where": "w / 1"} },
		"열린 자식(지휘)":            func(f *balFix) { f.gets["t11"] = "t7" },
		"hc get 실패":            func(f *balFix) { f.gets["t9"] = "FAIL" },
		"hc ls --label 실패":     func(f *balFix) { f.tabLs = "" },
		"hc ls 실패":             func(f *balFix) { f.allLs = "" },
		"idle(done 아님)":        func(f *balFix) { f.t["status"] = map[string]any{"state": "idle", "app": "claude"} },
		"첫 작업 인자 없음(사람 창)":     func(f *balFix) { delete(f.t, "task_arg") },
		"이 실행이 레인 지휘로 등록":      func(f *balFix) { f.events = balEvent("-", "t7@"+pyStr(f.t["created_ms"])) },
		"받는 지휘(--to)로 적힘":      func(f *balFix) { f.events = balEvent("m/t7", "-") },
		"사건 파일 못 읽음(UTF-8 아님)": func(f *balFix) { f.events = "\xff\xfe\n" },
	}
	for name, mut := range cases {
		t.Run(name, func(t *testing.T) {
			t.Setenv("HC_TERMINAL_ID", "t1")
			f := balBase(now)
			mut(f)
			ok, why := f.run(t)
			if ok || why == "" {
				t.Fatalf("입증 안 되어야 함: (%v, %q)", ok, why)
			}
			t.Log(why)
		})
	}
	t.Run("HC_TERMINAL_ID 같음", func(t *testing.T) {
		t.Setenv("HC_TERMINAL_ID", "t7")
		if ok, why := balBase(now).run(t); ok || why == "" {
			t.Fatalf("자신은 입증 안 되어야 함: (%v, %q)", ok, why)
		}
	})
	t.Run("다른 실행(옛 created)의 지휘 등록은 이 실행 증거 아님", func(t *testing.T) {
		t.Setenv("HC_TERMINAL_ID", "t1")
		f := balBase(now)
		f.events = balEvent("-", "t7@1000")
		if ok, why := f.run(t); !ok {
			t.Fatalf("옛 실행 주인 줄로 막으면 안 됨: %s", why)
		}
	})
	t.Run("사라진 터미널 get은 건너뜀", func(t *testing.T) {
		t.Setenv("HC_TERMINAL_ID", "t1")
		f := balBase(now)
		f.gets["t11"] = "GONE"
		if ok, why := f.run(t); !ok {
			t.Fatalf("not_found는 자식 아님으로 건너뛰어야 함: %s", why)
		}
	})
}

// judge 수준: 입증된 worker는 쉰 지 31분이면 R2, 입증 못 하면 where 보호 줄에 까닭
func TestBalancedJudge(t *testing.T) {
	old := lim
	t.Cleanup(func() { lim = old })
	lim = limits{30, 30, 360}
	now := time.Now()
	tm := balBase(now).t
	tm["status_ms"] = float64(now.Add(-31 * time.Minute).UnixMilli())
	tail := "% "
	f := facts{worktree: no, unlanded: no, tail: &tail, balanced: true}
	if rule, why := judge(tm, f, float64(now.UnixMilli()), nil); rule != "R2" {
		t.Fatalf("입증된 worker가 R2 아님: %q %q", rule, why)
	}
	f.balanced, f.balwhy = false, "herdr-balance 상태 파일 없음·못 읽음"
	if rule, why := judge(tm, f, float64(now.UnixMilli()), nil); rule != "" || !strings.Contains(why, "보호: 사람이 연 칸(where) — worker 입증 못 함: ") {
		t.Fatalf("입증 못 한 칸이 where 보호 아님: %q %q", rule, why)
	}
}
