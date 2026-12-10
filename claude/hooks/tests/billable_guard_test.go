package tests

// billable-guard: 돈이 나가는 명령이면 종료 0 + permissionDecision "ask"(확인 창) JSON, 아니면 종료 0·출력 없음.
// cf는 PATH 앞의 가짜 cf — `registrar registrations check <도메인…>`만 받아 FAKE_CHECK를 찍고(FAKE_SLEEP초 잔 뒤) FAKE_RC로 끝난다.
// 가짜 출력 꼴은 cf 1.0 실제 check 출력(2026-12-11 읽기 조회)과 같다: {"domains":[{"name","registrable","tier","pricing":{"currency","registration_cost","renewal_cost"}}]}

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBillableGuard(t *testing.T) {
	const hook = "billable-guard"
	T := t.TempDir()
	for _, d := range []string{"bin", "home"} {
		if err := os.MkdirAll(filepath.Join(T, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	log := filepath.Join(T, "cf-calls")
	fake := "#!/bin/bash\necho \"$*\" >> \"" + log + "\"\n[ \"$1 $2 $3\" = \"registrar registrations check\" ] || exit 9\n" +
		"sleep \"${FAKE_SLEEP:-0}\"\nprintf '%s' \"$FAKE_CHECK\"\nexit \"${FAKE_RC:-0}\"\n"
	if err := os.WriteFile(filepath.Join(T, "bin", "cf"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	price := func(names ...string) string {
		var ds []string
		for _, n := range names {
			ds = append(ds, `{"name":"`+n+`","registrable":true,"tier":"standard","pricing":{"currency":"USD","registration_cost":"11.17","renewal_cost":"11.17"}}`)
		}
		return `{"domains":[` + strings.Join(ds, ",") + `]}`
	}
	cases := []struct {
		name, cmd     string
		check, rc     string // 가짜 cf
		sleep         string
		ask           bool
		reason, calls string // reason: 확인 창 글에 들 글, calls: 가짜 cf가 받은 인자
	}{
		{"등록 둘 — 가격 합", "cf registrar registrations create a.com b.com -f", price("a.com", "b.com"), "0", "", true,
			"도메인 등록 2개(a.com, b.com) — 합계 USD 22.34(1년 등록가, 환불 불가)", "registrar registrations check a.com b.com"},
		{"check 실패여도 묻는다", "cf registrar registrations create a.com", "", "1", "", true, "금액 확인 못 함", "registrar registrations check a.com"},
		{"check가 늦어도 묻는다(6초 상한)", "cf registrar registrations create a.com", price("a.com"), "0", "20", true, "금액 확인 못 함", "registrar registrations check a.com"},
		{"자동 갱신 켜기(check 안 부름 — 등록된 도메인은 pricing 없음)", "cf registrar registrations update a.com --auto-renew", price("a.com"), "0", "", true, "매년 갱신가 청구", ""},
		{"이전(check 안 부름)", "cf registrar registrations transfer-in a.com", "", "0", "", true, "도메인 이전 1개(a.com)", ""},
		{"구독", "cf zones subscriptions create --rate-plan-id pro", "", "0", "", true, "구독 생성·변경(cf zones subscriptions create, pro)", ""},
		{"API POST", "curl -X POST https://api.cloudflare.com/client/v4/accounts/acct/registrar/registrations -d @b", "", "0", "", true,
			"Cloudflare API POST /accounts/acct/registrar/registrations (도메인 등록)", ""},
		{"check 통과", "cf registrar registrations check a.com", "", "0", "", false, "", ""},
		{"list 통과", "cf registrar registrations list", "", "0", "", false, "", ""},
		{"--dry-run 통과", "cf registrar registrations create a.com --dry-run", "", "0", "", false, "", ""},
		{"--dry-run false는 실행", "cf registrar registrations create a.com --dry-run false -f", price("a.com"), "0", "", true, "합계 USD 11.17", "registrar registrations check a.com"},
		{"sandbox 통과", "cf registrar-sandbox registrations create a.com -f", "", "0", "", false, "", ""},
		{"GET API 통과", "curl https://api.cloudflare.com/client/v4/accounts/acct/registrar/registrations", "", "0", "", false, "", ""},
		{"관계없는 명령", "ls -la", "", "0", "", false, "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			os.Remove(log) //nolint:errcheck // 없을 수 있다
			env := envWith(nil, "HOME="+filepath.Join(T, "home"), "PATH="+filepath.Join(T, "bin")+":/usr/bin:/bin",
				"FAKE_CHECK="+c.check, "FAKE_RC="+c.rc, "FAKE_SLEEP="+c.sleep)
			t0 := time.Now()
			rc, out, errOut := runHook(t, hook, bashInput(c.cmd), env, "")
			if d := time.Since(t0); d > 9*time.Second {
				t.Errorf("훅이 %v 걸렸다(want 훅 기한 8초 안)", d)
			}
			if rc != 0 {
				t.Fatalf("rc=%d(want 0 — 막지 않고 묻는다) err=[%s]", rc, errOut)
			}
			calls := ""
			if b, err := os.ReadFile(log); err == nil {
				calls = strings.TrimSpace(string(b))
			}
			if calls != c.calls {
				t.Errorf("가짜 cf 호출 [%s] want [%s]", calls, c.calls)
			}
			if !c.ask {
				if strings.TrimSpace(out) != "" {
					t.Errorf("통과여야 하는데 출력 [%s]", out)
				}
				return
			}
			var v struct {
				H struct {
					Event    string `json:"hookEventName"`
					Decision string `json:"permissionDecision"`
					Reason   string `json:"permissionDecisionReason"`
				} `json:"hookSpecificOutput"`
			}
			if err := json.Unmarshal([]byte(out), &v); err != nil {
				t.Fatalf("출력이 JSON이 아니다: [%s] %v", out, err)
			}
			if v.H.Event != "PreToolUse" || v.H.Decision != "ask" {
				t.Errorf("결정 %+v(want PreToolUse·ask)", v.H)
			}
			if !strings.Contains(v.H.Reason, c.reason) || !strings.HasPrefix(v.H.Reason, "돈이 나가는 명령: ") || strings.Contains(v.H.Reason, "\n") {
				t.Errorf("확인 창 글 [%s] — want 한 줄, [%s] 포함", v.H.Reason, c.reason)
			}
		})
	}
}

// 안티그레비티에는 확인 창이 없다 — ask는 deny로 막는다(사람 확인 없이 지나가지 않게), 과금 아닌 명령은 allow
func TestBillableGuardAgy(t *testing.T) {
	T := t.TempDir()
	env := envWith(nil, "HOME="+filepath.Join(T, "home"), "PATH=/usr/bin:/bin")
	for _, c := range []struct {
		cmd, want string
	}{
		{"cf registrar registrations create a.com -f", "deny"},
		{"cf registrar registrations check a.com", "allow"},
	} {
		in, err := json.Marshal(map[string]any{"hookEventName": "PreToolUse", "conversationId": "c1", "cwd": T,
			"toolCall": map[string]any{"name": "run_command", "args": map[string]any{"CommandLine": c.cmd}}})
		if err != nil {
			t.Fatal(err)
		}
		rc, out, errOut := runHook(t, "billable-guard", in, env, "")
		var v struct{ Decision, Reason string }
		if json.Unmarshal([]byte(out), &v) != nil || rc != 0 || v.Decision != c.want {
			t.Errorf("%s: rc=%d out=[%s] err=[%s] want %s", c.cmd, rc, out, errOut, c.want)
		}
		if c.want == "deny" && !strings.Contains(v.Reason, "돈이 나가는 명령") {
			t.Errorf("까닭 [%s]", v.Reason)
		}
	}
}
