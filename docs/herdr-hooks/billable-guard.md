# herdr-hooks: 돈이 나가는 명령 확인 (billable-guard)

- **까닭**(2026-12-11 사용자 「아니야 추가해도 돼」 — herdr-tools 기능 동결의 예외로 사용자가 허락한 새 기능): 지휘가 「도메인 10개 등록할까요?」의 답을 진행 신호로 잘못 읽어 `cf registrar registrations create … -f`로 도메인 10개(USD 111.70, 환불 불가)를 사용자의 명시 승인 없이 등록했다.
- **하는 일**: Claude Code의 Bash 도구가 돈이 나가는 명령을 돌리려 하면 PreToolUse 훅 `herdr-hooks billable-guard`가 종료 0과 `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"ask","permissionDecisionReason":"…"}}`를 내 사용자 확인 창을 띄운다.
  확인 창 글은 한 줄 — 예: `돈이 나가는 명령: 도메인 등록 10개(a.com, b.com, c.com, d.com, e.com 외 5개) — 합계 USD 111.70(1년 등록가, 환불 불가). 사용자가 이 금액을 이 대화에서 직접 승인했을 때만 Yes.`
  금액은 도메인 등록일 때 `cf registrar registrations check <도메인…>`(읽기 전용, 20개까지, 6초 상한)의 `pricing.registration_cost` 합이다. 못 구하면(cf 없음·실패·시간 넘김·통화 섞임) 「금액 확인 못 함」으로 적고 그래도 묻는다.
  자동 갱신 켜기는 check를 부르지 않는다 — 켜는 도메인은 이미 등록된 것이라 check가 `registrable:false`에 pricing을 주지 않는다(도움말 원문 「Pricing is only returned for domains where `registrable: true`」). 글은 「매년 갱신가 청구(금액은 대시보드에서 확인)」.
- **대상**(cf 1.0의 `dist/_meta/commands.json` 설명에 과금 표시가 붙은 명령, 2026-12-11 `cf cli search`·`--help`로 확인):
  - `cf registrar registrations create` — 도움말 원문 「Register a domain. Billable and non-refundable — a successful registration charges the account's default payment method.」
  - `cf registrar registrations transfer-in` — 「This is typically a billable operation — successful transfers charge the account's default payment method … All successful domain transfers are non-refundable.」
  - `cf registrar registrations update`(자동 갱신을 켤 때만) — 「This endpoint currently supports updating `auto_renew` only.」, 그리고 「Setting it to `true` is an explicit opt-in authorizing Cloudflare to charge the account's default payment method up to 30 days before domain expiry to renew the registration.」 cf 1.0에는 `renew` 명령이 없고 갱신은 이 자동 갱신뿐이다.
  - 구독 생성·변경: `cf accounts subscriptions create|update|cancel-delayed-downgrade`, `cf zones subscriptions create|update`, `cf user subscriptions update`(「Creates an account or zone subscription.」·「Updates zone subscriptions, either plan or add-ons.」 — 요금제 구독).
  - 같은 API를 바로 부르는 길: 명령 낱말에 `api.cloudflare.com/client/v4`의 위 경로(`POST …/registrar/registrations`, `POST …/registrations/<도메인>/transfer-in`, `PATCH …/registrations/<도메인>`, `POST /accounts|zones/<id>/subscriptions`, `POST …/subscriptions/cancel-downgrade`, `PUT /accounts/<id>/subscriptions/<id>`, `POST|PUT /zones/<id>/subscription`, `PUT /user/subscriptions/<id>`)가 있고 그 방법으로 부를 때.
    curl·wget은 플래그로 방법을 가린다(`-X`·`--request`·짧은 뭉치 `-sX POST`, 본문 플래그면 POST, `-G`면 GET, 없으면 GET). 그 밖(httpie·xh·`python -c` 등)은 같은 명령에 POST·PUT·PATCH 낱말이 있으면 그 방법으로 본다.
- **통과**: `--dry-run`·`--help`·`-h`가 참일 때, `registrar-sandbox`, `check`·`list`·`get`·`search`·`transfer-check`·`get-*-status`·`schema`·`cli search` 같은 읽기, 자동 갱신을 끄거나(`--auto-renew=false`·`--auto-renew false`·`--no-auto-renew`·본문 `"auto_renew":false`) 아무것도 바꾸지 않는 `update`, 구독 조회·지우기, GET API.
  미리 보기 판정은 **허용 목록**이다(꼴별 예외를 덧대다 같은 구멍이 세 번 나온 뒤, 2026-12-11 지휘 결정): 판정 낱말은 dry-run 무리(`--dry-run`·`--no-dry-run`)와 help 무리(`--help`·`-h`·`--no-help`)이고, 이름을 소문자로 바꾸고 `-`·`_`를 지운 꼴로 센다(cf(yargs)는 `--DRY-RUN`·`--dryRun`도 같은 플래그로 읽는다). 통과는 판정 낱말이 무리마다 **한 번**이고 모두 cf가 참으로 읽는다고 실측한 꼴(`--dry-run`·`--dry-run=true`·`--dry-run true`, `--help`·`-h`도 같은 세 꼴 — 2026-12-11 읽기 전용 `check`로)일 때뿐이다. 두 번 이상(`--dry-run=false --dry-run`·`--no-dry-run --dry-run`), 거짓 값(`false`·`=0`·`=yes`·`=True`), 대소문자·낙타 꼴(`--DRY-RUN`·`--dryRun=false`), `--` 뒤처럼 처음 보는 꼴은 모두 실행으로 보고 묻는다. 띄어 쓴 값은 바로 다음 낱말이 소문자 `true`·`false`일 때만 값으로 먹히고(그 밖 낱말은 위치 인자), 맨 꼴로 센다.
- **명령 찾기**: 명령 줄을 단순 명령으로 갈라(따옴표·`\` 벗김, `; & | 줄바꿈 ( )` 경계, `#` 주석, heredoc 본문) 낱말 `cf`(경로·`cf@판` 포함) 뒤의 첫 세 위치 낱말을 본다 — `env`·`timeout`·`npx` 등 앞에 무엇이 와도 된다.
  다시 가르는 글: `$(…)`·백틱, `bash|sh|zsh|dash|ksh -c '…'`, `eval …`, `ssh`·`su`·`watch`·`hc exec|run`의 여러 낱말 인자, 셸·ssh에 넣는 heredoc·here-string(`<<<`).
  python·pypy·node·deno·bun·ruby·perl·php에 넣는 heredoc·here-string 본문은 셸로 가르지 않고 과금 API 부르기만 본다(주소와 POST·PUT·PATCH 낱말 — `python -c`와 같은 꼴).
  주소를 변수에 담아 부르는 꼴(`URL=…; curl -X POST "$URL"`)은 잡지 않는다.
  따옴표 안의 글(커밋 메시지·`grep` 패턴·`hc send`의 글)은 위 실행 꼴이 아니면 명령으로 보지 않는다 — `hc send`로 보낸 글은 받는 에이전트가 제 훅으로 판정한다.
  같은 단순 명령에 낱말 `cf`가 홀로 있으면(`echo cf registrar registrations create …`) 묻는다(지나치게 묻는 쪽).
- **bypass 모드**: `--dangerously-skip-permissions`(bypassPermissions)에서도 훅의 `ask`는 확인 창을 띄운다 — 공식 문서에는 이 조합을 적은 문장이 없어(hooks 문서는 「`"ask"` prompts the user to confirm」만) Claude Code 2.1.341로 실측했다(2026-12-11).
  대화형 `claude --dangerously-skip-permissions`(화면 아래 「bypass permissions on」)에서 ask를 내는 시험 훅이 「Hook PreToolUse:Bash requires confirmation for this command … Do you want to proceed?」 창을 띄웠고, No를 고르자 명령이 돌지 않았다(「Did not run 1 call」).
  `claude -p --dangerously-skip-permissions`에서는 답할 사람이 없어 거부되어 명령이 돌지 않았다(문서 원문 「When Claude Code denies the call in a `-p` run where no one can answer that prompt, Claude reads the reason in the tool result instead」).
  그래서 deny로 바꾸는 길·에이전트가 켤 수 있는 환경 변수 스위치는 두지 않았다. Claude Code 새 판에서 이 동작이 바뀌면(hc-sweep 상대 판 확인이 알린다) 같은 실측을 다시 한다.
- **안티그레비티**: 확인 창이 없어 어댑터(`agy.go`)가 Claude 꼴 출력의 `permissionDecision` `ask`·`deny`를 `{"decision":"deny"}`로 바꿔 막는다(사람 확인 없이 지나가지 않게).
- **settings.json 등록**(지휘 맥 `~/.claude/settings.json`의 `hooks.PreToolUse`, 개인 저장소 settings와 keys.json 판별 글자 `billable-guard` — 배포는 herdr-sync):
  `{"matcher":"Bash","hooks":[{"type":"command","command":"[ -x \"$HOME/.local/bin/herdr-hooks\" ] || exit 0; exec \"$HOME/.local/bin/herdr-hooks\" billable-guard","timeout":15}]}`
  바이너리가 없거나 실행할 수 없으면 통과(0)다(편의 막과 같은 쪽).
  배포 범위: herdr-hooks 바이너리 줄은 `macos` 묶음이라([바이너리 줄](../herdr-sync/binary-lines.md)) 리눅스 워커에는 이 훅이 깔리지 않는다. 리눅스에 넣을지는 지휘가 정하고, 넣기 전에는 그 기계 settings에 이 줄을 넣지 않는다(옛 판 바이너리는 모르는 훅 이름에 쓰임 줄과 종료 1을 낸다).
- **되돌리기**: settings.json `hooks.PreToolUse`에서 그 항목을 지우고(개인 저장소 settings·keys.json 판별 글자도) herdr-sync로 맞춘다. 바이너리의 갈래는 남아도 부르는 곳이 없으면 아무것도 하지 않는다.
- 시험: `cmd/herdr-hooks/billable_test.go`(판정 표 — 걸림·통과 70여 꼴, 확인 창 글), `claude/hooks/tests/billable_guard_test.go`(settings 명령 줄 그대로, 가짜 cf로 가격·실패·시간 넘김, 안티그레비티 deny).
