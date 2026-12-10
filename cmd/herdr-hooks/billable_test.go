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
		// cf(yargs) 불 값 실측(2026-12-11 check로): 맨 꼴·=true·띄어 쓴 소문자 true만 참, 그 밖 값은 거짓, 마지막이 이긴다
		{"등록 --dry-run false(띄어 씀)", "cf registrar registrations create a.com --dry-run false -f", []billKind{billReg}},
		{"구독 --dry-run false", "cf zones subscriptions create --rate-plan-id pro --dry-run false", []billKind{billSub}},
		{"--dry-run=0", "cf registrar registrations create a.com --dry-run=0", []billKind{billReg}},
		{"--dry-run=TRUE(대문자는 거짓)", "cf registrar registrations create a.com --dry-run=TRUE", []billKind{billReg}},
		{"--dry-run=yes", "cf registrar registrations create a.com --dry-run=yes", []billKind{billReg}},
		{"--no-dry-run", "cf registrar registrations create a.com --no-dry-run", []billKind{billReg}},
		{"--dry-run 뒤 --no-dry-run", "cf registrar registrations create a.com --dry-run --no-dry-run", []billKind{billReg}},
		{"--help false", "cf registrar registrations create a.com --help false", []billKind{billReg}},
		{"--help=false", "cf registrar registrations create a.com --help=false", []billKind{billReg}},
		{"-h false", "cf registrar registrations transfer-in a.com -h false", []billKind{billTransfer}},
		{"--no-help", "cf registrar registrations create a.com --no-help", []billKind{billReg}},
		// 허용 목록: 판정 낱말(dry-run 무리·help 무리)이 무리마다 한 번, 실측 참 꼴일 때만 통과 — 두 번·섞인 꼴·대소문자·낙타 꼴은 묻는다
		{"--dry-run=false --dry-run(두 번)", "cf registrar registrations create a.com --dry-run=false --dry-run", []billKind{billReg}},
		{"--dry-run --dry-run(두 번, 둘 다 참)", "cf registrar registrations create a.com --dry-run --dry-run", []billKind{billReg}},
		{"--no-dry-run 뒤 --dry-run(섞임)", "cf registrar registrations create a.com --no-dry-run --dry-run", []billKind{billReg}},
		{"--dry-run 뒤 --dryRun=false(낙타 꼴)", "cf registrar registrations create a.com --dry-run --dryRun=false", []billKind{billReg}},
		{"--dry-run 뒤 --DRY-RUN=false(대소문자)", "cf registrar registrations create a.com --dry-run --DRY-RUN=false", []billKind{billReg}},
		{"--DRY-RUN(대문자 홀로)", "cf registrar registrations create a.com --DRY-RUN", []billKind{billReg}},
		{"--dry-run=True", "cf registrar registrations create a.com --dry-run=True", []billKind{billReg}},
		{"help 두 번", "cf registrar registrations create a.com -h --help=false", []billKind{billReg}},
		{"--dry-run 과 --no-help", "cf registrar registrations create a.com --dry-run --no-help", []billKind{billReg}},
		{"-- 뒤 --dry-run(위치 인자)", "cf registrar registrations create a.com -- --dry-run", []billKind{billReg}},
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
		{"python heredoc requests.post", "python3 - <<'EOF'\nimport requests\nrequests.post('https://api.cloudflare.com/client/v4/accounts/acct/registrar/registrations', json={})\nEOF", []billKind{billAPI}},
		{"node here-string fetch PUT", `node <<< "fetch('https://api.cloudflare.com/client/v4/zones/zid/subscription', {method: 'PUT'})"`, []billKind{billAPI}},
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
		{"--dry-run true(띄어 씀)", "cf registrar registrations create a.com --dry-run true -f", nil},
		{"--dry-run=true", "cf registrar registrations create a.com --dry-run=true", nil},
		{"--dry-run TRUE(값으로 안 먹힘 — 맨 꼴)", "cf registrar registrations create a.com --dry-run TRUE", nil},
		{"-h=true", "cf registrar registrations create a.com -h=true", nil},
		{"-h true", "cf registrar registrations create a.com -h true", nil},
		{"--dry-run 과 --help", "cf registrar registrations create a.com --dry-run --help", nil},
		{"--help true", "cf registrar registrations create a.com --help true", nil},
		{"python heredoc GET", "python3 - <<'EOF'\nimport requests\nrequests.get('https://api.cloudflare.com/client/v4/accounts/acct/registrar/registrations')\nEOF", nil},
		{"cat heredoc 파일 쓰기", "cat > x.py <<'EOF'\nrequests.post('https://api.cloudflare.com/client/v4/accounts/acct/registrar/registrations')\nEOF", nil},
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
	prices := map[string]billPrice{"a.com": {"USD", "11.17"}, "b.net": {"USD", "12.03"}}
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
		tenP[ten[i]] = billPrice{"USD", "11.17"}
	}
	if r := billReason([]billHit{{kind: billReg, domains: ten}}, tenP); !strings.Contains(r, "도메인 등록 10개(a.com, b.com, c.com, d.com, e.com 외 5개) — 합계 USD 111.70") {
		t.Errorf("열 개(사고 금액): %s", r)
	}
	auto := billScan("cf registrar registrations update a.com --auto-renew", 0)
	// 자동 갱신을 켜는 도메인은 이미 등록된 것이라 check가 pricing을 주지 않는다(cf 도움말 「Pricing is only returned for domains where registrable: true」) — 금액 없이 적는다
	if r := billReason(auto, prices); !strings.Contains(r, "자동 갱신 켜기(a.com) — 만료 30일 전부터 매년 갱신가 청구") || strings.Contains(r, "USD") {
		t.Errorf("자동 갱신: %s", r)
	}
	sub := billScan("cf zones subscriptions update -z z1 --rate-plan-id business", 0)
	if r := billReason(sub, nil); !strings.Contains(r, "구독 생성·변경(cf zones subscriptions update, business)") {
		t.Errorf("구독: %s", r)
	}
	mixed := map[string]billPrice{"a.com": {"USD", "11.17"}, "b.net": {"EUR", "10.00"}}
	if _, ok := sumPrices([]string{"a.com", "b.net"}, mixed); ok {
		t.Error("통화가 섞이면 합을 내지 않는다")
	}
}
