package main

import (
	"strings"
	"testing"
)

// billScan 판정: 돈이 나가는 명령은 걸리고(종류), 비슷하지만 과금이 아닌 명령은 지나간다
func TestBillScan(t *testing.T) {
	cases := []struct {
		name string
		cmd  string
		want []billKind // nil = 통과
	}{
		// 걸림 — cf
		{"등록 -f(사고 꼴)", "cf registrar registrations create a.com b.net -f", []billKind{billReg}},
		{"등록 전역 플래그 앞", "cf --profile work -z z1 registrar registrations create a.com", []billKind{billReg}},
		{"등록 경로 cf", "/usr/local/bin/cf registrar registrations create a.com", []billKind{billReg}},
		{"npx cf@판", "npx cf@1.0.0 registrar registrations create a.com --force", []billKind{billReg}},
		{"등록 --dry-run=false", "cf registrar registrations create a.com --dry-run=false", []billKind{billReg}},
		{"등록 본문", `cf registrar registrations create --body '{"domain_name":"x.io","years":1}'`, []billKind{billReg}},
		{"이전", "cf registrar registrations transfer-in a.com --auth-code abc", []billKind{billTransfer}},
		{"자동 갱신 켜기", "cf registrar registrations update a.com --auto-renew", []billKind{billAutoRenew}},
		{"자동 갱신 true", "cf registrar registrations update a.com --auto-renew true", []billKind{billAutoRenew}},
		{"자동 갱신 본문 true", `cf registrar registrations update a.com --body '{"auto_renew":true}'`, []billKind{billAutoRenew}},
		{"계정 구독 생성", "cf accounts subscriptions create --rate-plan-id business", []billKind{billSub}},
		{"계정 구독 변경", "cf accounts subscriptions update sub1 --rate-plan-id pro", []billKind{billSub}},
		{"다운그레이드 취소", "cf accounts subscriptions cancel-delayed-downgrade", []billKind{billSub}},
		{"존 구독 생성", "cf zones subscriptions create -z z1 --rate-plan-id pro", []billKind{billSub}},
		{"존 구독 변경", "cf zones subscriptions update", []billKind{billSub}},
		{"사용자 구독 변경", "cf user subscriptions update s1", []billKind{billSub}},
		// 걸림 — 감싼 꼴
		{"&& 뒤", "cd /x && cf registrar registrations create a.com", []billKind{billReg}},
		{"파이프 뒤", "echo y | cf registrar registrations create a.com", []billKind{billReg}},
		{"bash -lc", `bash -lc "cf registrar registrations create a.com -f"`, []billKind{billReg}},
		{"sh -c 작은따옴표", `sh -c 'for d in a.com b.com; do cf registrar registrations create $d -f; done'`, []billKind{billReg}},
		{"eval", `eval "cf zones subscriptions create"`, []billKind{billSub}},
		{"$( )", `out=$(cf registrar registrations create a.com -f)`, []billKind{billReg}},
		{"큰따옴표 안 $( )", `echo "$(cf registrar registrations create a.com)"`, []billKind{billReg}},
		{"백틱", "x=`cf registrar registrations create a.com`", []billKind{billReg}},
		{"ssh 원격", `ssh host 'cf registrar registrations create a.com -f'`, []billKind{billReg}},
		{"hc exec", `hc exec --on m1 'cf registrar registrations create a.com -f'`, []billKind{billReg}},
		{"bash heredoc", "bash <<'EOF'\ncf registrar registrations create a.com -f\nEOF", []billKind{billReg}},
		{"bash here-string", `bash <<< "cf registrar registrations create a.com"`, []billKind{billReg}},
		{"env 앞", "env CLOUDFLARE_ACCOUNT_ID=1 timeout 60 cf registrar registrations create a.com", []billKind{billReg}},
		{"여러 줄 둘", "cf registrar registrations create a.com\ncf zones subscriptions create", []billKind{billReg, billSub}},
		// 걸림 — API 바로
		{"curl -X POST", "curl -s -X POST https://api.cloudflare.com/client/v4/accounts/acct/registrar/registrations -d @b.json", []billKind{billAPI}},
		{"curl 본문만(POST)", `curl https://api.cloudflare.com/client/v4/accounts/acct/registrar/registrations --data '{"domain_name":"a.com"}'`, []billKind{billAPI}},
		{"curl -sX POST", "curl -sX POST https://api.cloudflare.com/client/v4/accounts/acct/registrar/registrations/a.com/transfer-in", []billKind{billAPI}},
		{"curl -XPATCH 자동 갱신", "curl -XPATCH https://api.cloudflare.com/client/v4/accounts/acct/registrar/registrations/a.com --json '{}'", []billKind{billAPI}},
		{"curl --request=PUT 존 구독", "curl --request=PUT https://api.cloudflare.com/client/v4/zones/zid/subscription", []billKind{billAPI}},
		{"wget --post-data", "wget --post-data='{}' https://api.cloudflare.com/client/v4/accounts/acct/subscriptions", []billKind{billAPI}},
		{"http PUT", "http PUT https://api.cloudflare.com/client/v4/user/subscriptions/sid plan=pro", []billKind{billAPI}},
		{"http POST 사용자 구독(돈 안 나가는 방법)", "http POST https://api.cloudflare.com/client/v4/user/subscriptions/sid", nil},
		{"python requests.post", `python3 -c "import requests; requests.post('https://api.cloudflare.com/client/v4/accounts/acct/registrar/registrations', json={})"`, []billKind{billAPI}},
		// 통과
		{"check", "cf registrar registrations check a.com b.com", nil},
		{"list", "cf registrar registrations list", nil},
		{"get", "cf registrar registrations get a.com", nil},
		{"search", "cf registrar registrations search --query foo", nil},
		{"transfer-check", "cf registrar registrations transfer-check", nil},
		{"get-registration-status", "cf registrar registrations get-registration-status a.com", nil},
		{"--dry-run", "cf registrar registrations create a.com --dry-run --body '{}'", nil},
		{"--help", "cf registrar registrations create a.com --help", nil},
		{"-h", "cf registrar registrations transfer-in a.com -h", nil},
		{"sandbox 등록", "cf registrar-sandbox registrations create a.com -f", nil},
		{"sandbox 갱신", "cf registrar-sandbox registrations update a.com --auto-renew", nil},
		{"schema", "cf schema registrar registrations create", nil},
		{"cli search", `cf cli search "register a domain"`, nil},
		{"자동 갱신 끄기", "cf registrar registrations update a.com --auto-renew=false", nil},
		{"자동 갱신 끄기 띄어", "cf registrar registrations update a.com --auto-renew false", nil},
		{"no-auto-renew", "cf registrar registrations update a.com --no-auto-renew", nil},
		{"본문 false", `cf registrar registrations update a.com --body '{"auto_renew":false}'`, nil},
		{"update 아무것도", "cf registrar registrations update a.com", nil},
		{"구독 조회", "cf zones subscriptions get -z z1", nil},
		{"구독 지우기", "cf user subscriptions delete s1", nil},
		{"커밋 메시지", `git commit -m "billable-guard: cf registrar registrations create 막기"`, nil},
		{"heredoc 커밋", "git commit -F - <<'EOF'\ncf registrar registrations create a.com -f\nEOF", nil},
		{"hc send 글", `hc send w1 "cf registrar registrations create a.com 하지 마"`, nil},
		{"grep", `grep -rn "registrar registrations create" docs/`, nil},
		{"주석", "ls # cf registrar registrations create a.com", nil},
		{"curl GET 목록", "curl -s https://api.cloudflare.com/client/v4/accounts/acct/registrar/registrations", nil},
		{"curl -G", "curl -G -d per_page=50 https://api.cloudflare.com/client/v4/accounts/acct/registrar/registrations", nil},
		{"curl POST domain-check", "curl -X POST https://api.cloudflare.com/client/v4/accounts/acct/registrar/domain-check -d '{}'", nil},
		{"curl POST sandbox", "curl -X POST https://api.cloudflare.com/client/v4/accounts/acct/registrar-sandbox/registrations -d '{}'", nil},
		{"curl 구독 조회", "curl https://api.cloudflare.com/client/v4/zones/zid/subscription", nil},
		{"curl DELETE 구독", "curl -X DELETE https://api.cloudflare.com/client/v4/user/subscriptions/sid", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var got []billKind
			for _, h := range billScan(c.cmd, 0) {
				got = append(got, h.kind)
			}
			if len(got) != len(c.want) {
				t.Fatalf("got %v want %v", got, c.want)
			}
			for i := range got {
				if got[i] != c.want[i] {
					t.Fatalf("got %v want %v", got, c.want)
				}
			}
		})
	}
}

// 도메인·요금제 뽑기와 확인 창 한 줄
func TestBillReason(t *testing.T) {
	hits := billScan(`cf registrar registrations create A.com b.net --extension com -f; cf registrar registrations create --body '{"domain_name":"c.org"}'`, 0)
	if len(hits) != 2 || strings.Join(hits[0].domains, ",") != "a.com,b.net" || strings.Join(hits[1].domains, ",") != "c.org" {
		t.Fatalf("도메인 뽑기: %+v", hits)
	}
	prices := map[string]billPrice{"a.com": {"USD", "11.17", "11.17"}, "b.net": {"USD", "12.03", "12.30"}}
	r := billReason(hits[:1], prices)
	if !strings.Contains(r, "도메인 등록 2개(a.com, b.net) — 합계 USD 23.20(1년 등록가, 환불 불가)") || strings.Contains(r, "\n") {
		t.Errorf("등록 한 줄: %s", r)
	}
	if r := billReason(hits[1:], prices); !strings.Contains(r, "금액 확인 못 함") {
		t.Errorf("가격 없음: %s", r)
	}
	ten := make([]string, 10)
	tenP := map[string]billPrice{}
	for i := range ten {
		ten[i] = string(rune('a'+i)) + ".com"
		tenP[ten[i]] = billPrice{"USD", "11.17", "11.17"}
	}
	if r := billReason([]billHit{{kind: billReg, domains: ten}}, tenP); !strings.Contains(r, "도메인 등록 10개(a.com, b.com, c.com, d.com, e.com 외 5개) — 합계 USD 111.70") {
		t.Errorf("열 개(사고 금액): %s", r)
	}
	auto := billScan("cf registrar registrations update a.com --auto-renew", 0)
	if r := billReason(auto, prices); !strings.Contains(r, "자동 갱신 켜기(a.com) — 만료 30일 전부터 매년 USD 11.17 청구") {
		t.Errorf("자동 갱신: %s", r)
	}
	sub := billScan("cf zones subscriptions update -z z1 --rate-plan-id business", 0)
	if r := billReason(sub, nil); !strings.Contains(r, "구독 생성·변경(cf zones subscriptions update, business)") {
		t.Errorf("구독: %s", r)
	}
	mixed := map[string]billPrice{"a.com": {"USD", "11.17", "11.17"}, "b.net": {"EUR", "10.00", "10.00"}}
	if _, ok := sumPrices([]string{"a.com", "b.net"}, mixed, false); ok {
		t.Error("통화가 섞이면 합을 내지 않는다")
	}
}
