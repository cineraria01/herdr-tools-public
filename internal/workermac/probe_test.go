package workermac

import "testing"

// 풀 프록시 status 출력에서 쓸 계정 수만(2026-11-28 실제 꼴 「Usable now:     2/6 accounts」 — 계정 줄은 시험 대역 값)
func TestPoolUsable(t *testing.T) {
	for out, want := range map[string]int{
		"Server:         running (pid 1, port 1)\nUsable now:     2/6 accounts\n    Status:   limit (not usable now)\n": 2,
		"Usable now:\t0/6 accounts\n": 0,
		"usable now: 13":              13,
		`{"ok":true,"running":true,"usableCount":2,"totalCount":4}`:                                                                  2,
		`{"ok":true,"running":true,"usableCount":0,"totalCount":4}`:                                                                  0,
		`{"pool":"claude","ok":true,"running":true,"accounts":[{"n":1,"usable":false},{"n":2,"usable":true},{"n":3,"usable":true}]}`: 2,
		`{"pool":"claude","accounts":[{"n":1,"usable":false},{"n":2,"usable":false}]}`:                                               0,
		`{"pool":"claude","ok":true,"accounts":[]}`:                                                                                  0,
		// 원격 클라이언트 status --json: usableCount 없음. usable이 있으면 그 bool(state로 뒤집지 않음).
		// 사고 꼴(usable:false)은 0, 쓸 수 있는 계정(usable:true)은 1 — 판독이 ok 1로 바꾸지 않는다.
		`{"ok":true,"running":true,"remote":"https://example.invalid","accounts":[{"state":"limit","usable":false},{"state":"limit","usable":false}]}`: 0,
		`{"ok":true,"running":true,"accounts":[{"usable":true,"state":"limit"}]}`:                                                                      1,
		"warning line\n" + `{"ok":true,"running":true,"usableCount":3}`:                                                                                3,
		// 원격 실행 중: remote가 bool(Rust판)이든 문자열(Node판)이든 파싱이 깨지지 않는다
		`{"ok":true,"running":true,"remote":true,"accounts":[{"usable":true},{"usable":false}]}`:     1,
		`{"ok":true,"running":true,"remote":"https://example.invalid","accounts":[{"usable":true}]}`: 1,
		// 미구성 로컬 풀(running:false·원격 아님·계정 0)은 모름이 아니라 0(zero) — 폴백 후보에서 빠져야 한다
		`{"accounts":[],"byok":null,"currentAccount":null,"manualAccount":null,"ok":true,"pid":null,"pool":"agy","port":3458,"running":false,"switchThreshold":0.99,"totalCount":0,"usableCount":0}`: 0,
		`{"ok":true,"running":false,"totalCount":0,"usableCount":0}`: 0,
		`{"pool":"agy","ok":true,"running":false,"accounts":[]}`:     0,
	} {
		if n, ok := PoolUsable(out); !ok || n != want {
			t.Errorf("%q → %d %v, 바라는 것 %d", out, n, ok, want)
		}
	}
	for _, out := range []string{
		"",
		"Server: stopped",
		"    Status:   limit (not usable now)",
		"Usable now: -",
		`{"ok":true,"running":false,"usableCount":0,"totalCount":4}`,
		`{"ok":false,"error":"remote_error","message":"unreachable"}`,
		`{"accounts":[{"n":1}]}`,
		// 원격 풀이 멈춤 — 계정 0이어도 원격 쪽 상태는 모름
		`{"accounts":[],"ok":true,"pool":"agy","running":false,"remote":true,"totalCount":0,"usableCount":0}`,
		`{"accounts":[],"ok":true,"pool":"agy","running":false,"remote":"https://example.invalid","totalCount":0,"usableCount":0}`,
		// 계정 수 정보 없는 멈춤 · 모순(totalCount 0인데 accounts 있음)은 모름
		`{"ok":true,"running":false}`,
		`{"ok":true,"running":false,"totalCount":0,"accounts":[{"usable":false}]}`,
	} {
		if n, ok := PoolUsable(out); ok {
			t.Errorf("%q → %d, 모름이어야", out, n)
		}
	}
}

func TestParsePoolSummary(t *testing.T) {
	got := ParsePoolSummary("쓸 계정 3 (pxa 1·pxb 0·pxc 없음·pxd 모름(5s 안에 안 끝남)·pxe 2)")
	if len(got) != 5 {
		t.Fatalf("항목 수: %+v", got)
	}
	if got["pxa"].State != "ok" || got["pxa"].Usable != 1 {
		t.Errorf("pxa: %+v", got["pxa"])
	}
	if got["pxb"].State != "zero" || got["pxb"].Usable != 0 {
		t.Errorf("pxb: %+v", got["pxb"])
	}
	if got["pxc"].State != "missing" {
		t.Errorf("pxc: %+v", got["pxc"])
	}
	if got["pxd"].State != "unknown" {
		t.Errorf("pxd: %+v", got["pxd"])
	}
	if got["pxe"].State != "ok" || got["pxe"].Usable != 2 {
		t.Errorf("pxe: %+v", got["pxe"])
	}
	if ParsePoolSummary("쓸 계정 3") != nil {
		t.Errorf("단일 풀은 nil이어야")
	}
	// 괄호 안 모름(…)에 중첩 괄호나 ·가 들어 있어도 이웃 풀 파싱이 깨지지 않아야 한다
	nested := ParsePoolSummary("쓸 계정 3 (pxa 1·pxb 모름(오류·상세 (exit 2))·pxc 2)")
	if len(nested) != 3 || nested["pxa"].Usable != 1 || nested["pxb"].State != "unknown" || nested["pxb"].Note != "모름(오류·상세 (exit 2))" || nested["pxc"].Usable != 2 {
		t.Errorf("중첩 괄호·점 파싱: %+v", nested)
	}
}

func TestProxyFromTemplateAndAgentKind(t *testing.T) {
	proxies := []string{"px-alpha", "px-beta", "pxcodex"}
	if got := ProxyFromTemplate(`zsh -c 'source ~/.zshrc; exec px-beta run -- "$1"' _ {task}`, proxies); got != "px-beta" {
		t.Fatalf("px-beta 추출: %q", got)
	}
	if got := ProxyFromTemplate(`/usr/local/bin/pxcodex run -- --no-daemon {brief}`, proxies); got != "pxcodex" {
		t.Fatalf("절대경로 추출: %q", got)
	}
	if got := ProxyFromTemplate(`other-cli {brief}`, proxies); got != "" {
		t.Fatalf("미일치: %q", got)
	}
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"zsh", "-c", "exec claude --model m \"$1\"", "_", "/tmp/b.md"}, "claude"},
		{[]string{"zsh", "-c", "exec pxcodex run -- --no-daemon \"$1\""}, "codex"},
		{[]string{"zsh", "-c", "exec pxagy run -- -i \"$1\""}, "agy"},
		{[]string{"zsh", "-c", "exec pxgrok run -- \"$1\""}, "grok"},
		{[]string{"zsh", "-c", "exec cursor-agent --yolo \"$1\""}, "cursor"},
		{[]string{"zsh", "-c", "exec teambuild run -- \"$1\""}, "cursor"},
		{[]string{"example-cli", "/path/CLAUDE.md"}, ""},
	} {
		if got := AgentKind(c.args); got != c.want {
			t.Errorf("AgentKind(%v) = %q, want %q", c.args, got, c.want)
		}
	}
}
