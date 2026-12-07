# 시험

시험은 모두 Go다(셸 시험 `*.test.sh`는 두지 않는다 — `tests/repo`의 `TestNoShellTests`가 막는다).
계약 시험은 시험 프로세스에서 지은 바이너리(`internal/clitest` `Bin`·`BinDir` — 도구마다 `go build` 한 번)를 가짜 hc·ssh·git(PATH 앞)과 임시 HOME·임시 저장소로 부른다.
실제 기계·레인에 닿지 않는다.

```sh
bash .claude/herdr-verify.sh        # 저장소 검증(hc-lane land가 부른다): go vet ./... → go test ./tests/repo/(싼 검사) → TestCotenantGuard 홀로 → go test -race 조각 여럿 함께, 단계마다 고아 검사
bash .claude/herdr-verify.sh --cheap-only   # 싼 검사까지(.claude/herdr-precheck.sh — 병합기 제출 직전)
go run ./tests/repo/verify --flaky  # 이 기계의 흔들림 기록을 시험별 횟수로(아래 「검증의 흔들림」)
go test -race ./...                 # 계약 시험 전부
go test ./tests/repo/               # 싼 검사: 줄 수 예산·함수 길이 예산·싼 검사 파일 빠짐·gofmt·셸 문법(남은 .sh)·셸 시험 없음·개인 값(lint --strict)·비밀 꼴
go test ./tests/hclane/ ./tests/merger/ ./tests/hcfill/ ./tests/util/ ./claude/hooks/tests/ ./cmd/...   # 도구별(hc-lane·병합기·hc-fill·작은 도구·훅·운영 도구)
```

싼 검사 파일 빠짐(`TestCheapKept`)은 이 가지가 기본 가지에서 갈라진 자리(merge-base)에 있던 `tests/repo` 파일을 본다 — 갈라진 뒤 다른 레인이 더한 파일은 받지 않은 것이라 막지 않고, 병합기는 rebase한 트리라 기본 가지 끝과 같다(갈라진 자리를 못 구하거나 얕은 클론이면 기본 가지 끝, 2026-11-24 cheapkept-base).

전체 검증(`--cheap-only` 아님)이 통과로 끝나고 시작과 끝에 작업 트리가 깨끗한(추적 파일 변경·추적 안 된 파일 없음) 같은 트리면, 그 `HEAD^{tree}`를 이 작업 트리의 git 폴더 `herdr-verified-tree`에 「<트리> <유닉스 초>」로 남긴다(`tests/repo/verify/mark.go` — 원격으로 안 나감, 읽는 곳은 제출의 [사전 검사 건너뜀](../hc-lane/merger.md)과 워커 검증 증명 올리기). 줄어든 실행(`HERDR_VERIFY_NO_LINT=1`·`HERDR_VERIFY_PARTS`로 조각을 건너뜀)은 남기지 않고, 곁 표식 `herdr-verified-tree.key`에 「<트리> <검증 스크립트 blob> <툴체인 열쇠>」를 남긴다 — 워커 증명 올리기는 그것이 지금 트리·스크립트·이 기계 열쇠와 같을 때만 원격에 올린다(2026-12-07 ht-full-audit-fix).

## 시험의 환경 — 바깥 변수를 읽어야 할 때

시험이 부르는 도구의 환경은 허용 목록에서 시작한다(2026-11-24 test-env-allowlist, `internal/clitest` `Env`·`Isolate`).
전에는 바깥 환경을 통째로 받고 지우는 목록 여섯 벌(공용 도우미·util·hclane 틀 둘·merger·hcfill, 18~39개)으로 걸렀는데 목록마다 빠진 것이 달라, 레인 터미널·병합기 안에서 돌면 `LANE_*`·`HC_SCOPE`·`HERDR_TOOLS_CONFIG`·`HERDR_MERGER`·`HC_FILL_DATA` 같은 값이 새어 들었다.
- `clitest.EnvAllow`만 바깥에서 받는다: 실행 경로 `PATH`, 임시 폴더 `TMPDIR`·`HERDR_VERIFY_BOOT_TMPDIR`(검증 실행기의 메모리 디스크와 부팅 볼륨 — 그대로 넘어간다), `USER`·`LOGNAME`·`SHELL`·`TERM`, 언어 `LANG`·`LC_ALL`·`LC_CTYPE`, `TZ`, 그리고 시험 바이너리가 스스로 넣는 일지·운영 기록 `HERDR_TOOLS_JOURNAL`·`HERDR_TOOLS_OPLOG`(`internal/journal`·`internal/oplog`의 init이 `/dev/null`로 — 시험이 띄운 도구가 실제 일지에 쌓지 않게).
- `clitest.Env(T, keep…)`는 시험 틀의 자식 환경 바탕이다 — 허용 목록·keep의 바깥 값, `HOME=T`(임시), `GIT_CEILING_DIRECTORIES`(T 위 저장소를 못 찾게). 틀은 그 위에 자기 값(가짜 명령 PATH·git 이름·설정 폴더)을 덧씌운다.
- `clitest.Isolate(t, T, keep…)`는 시험 프로세스 자신의 환경을 허용 목록으로 줄인다(`os.Environ()`을 물려주는 `clitest.Cmd`·`Git`의 자식도 같아진다). 이 프로세스가 `go build`·`go test`를 부르니 `HOME`·`PWD`(go test가 꾸러미 폴더로 넣는다)와 go 도구 값(`GO*`·`CGO_*`)은 남긴다.
- 시험이 바깥 값을 꼭 읽어야 하면(시험 전용 덮어쓰기 `HC_FILL_EXAMPLE`·`HERDR_BUILD_OVERLAY` 같은 것) 시험 프로세스에서 `os.Getenv`로 읽어 자식에 값을 넘기고(`Isolate`보다 먼저), 자식이 바깥 이름 그대로 받아야 하면 `Env`·`Isolate`의 keep에 이름을 적는다 — 허용 목록 자체는 늘리지 않는다.
- `clitest.Poison`·`Leaked`: 레인 터미널·병합기 값(`clitest.LaneEnv`, 아직 없는 손잡이 자리 하나 포함)을 넣고 틀의 자식 환경에 남은 것을 본다. 틀마다 `TestKitEnvNoLeak`(`tests/{util,hclane,merger,hcfill}/envleak_test.go`)가 지킨다 — 새 시험 틀은 `clitest.Env`에서 시작하고 같은 시험을 하나 둔다.

## 시험의 집 — 시험 바이너리는 실제 상태를 읽지도 쓰지도 않는다

2026-11-24 knob-test-leak: 지휘가 `hc-fill knob set merger_idle_load 100`을 걸자 병합기가 일꾼에 넘긴 `HC_LANE_SPEC_IDLE_LOAD=100`이 그 기계의 저장소 검증(`go test`)까지 이어져, 「한가함 문턱」을 기본값으로 보는 병합기 시험 넷이 깨지고 무관한 제출이 반송됐다(손잡이 파일이 아니라 환경 변수 길이었다 — 가짜 HOME의 손잡이 파일로는 안 깨지고 환경 변수로 깨짐을 재현).
- 시험이 있는 꾸러미는 모두 `internal/clitest/sandbox`를 가져온다(폴더마다 `sandbox_test.go`의 `TestSandboxed` 한 줄). 그 init이 시험 바이너리 시작에 한 번(시험하는 꾸러미의 꾸러미 변수보다 먼저):
  - 도구가 설정·운영 값으로 읽는 이름 공간 `HC_*`·`HERDR_*`·`LANE_*`·`XDG_*`·`CLAUDE_*`·`GIT_*`을 지운다 — 검증 실행기 값 `HERDR_VERIFY_*`와 시험 전용 이름(`…_TEST…`·`…_EXAMPLE`·`…_CRASH_AT`, 도구 덮어쓰기 `HERDR_SYNC` 등 `sandbox.Keep`)은 남긴다.
  - HOME을 새 임시 폴더(`herdr-test-home.<pid>.*`, git 이름만 둔 `.gitconfig`)로 돌린다 — 실제 손잡이·대기열·일지·기계 쉬게 하기·부하·배포 기록이 모두 HOME 아래라 닿지 않는다. go 캐시·모듈·설정 자리는 그 전 값으로 못박는다.
  - 일지·운영 기록은 `/dev/null`(`HERDR_TOOLS_JOURNAL`·`HERDR_TOOLS_OPLOG`).
  - 다시 부른 자식 시험 바이너리는 표식 `HERDR_SANDBOX_HOME`(`clitest.EnvAllow`에 있어 틀의 자식에도 감)가 있으면 아무것도 하지 않는다 — 부모 시험이 넣은 HOME·값 그대로.
- `TestSandboxed`(`sandbox.Check`)는 격리됐는지 보고, 독(실제 꼴의 손잡이·대기열·설정 파일을 둔 HOME, 운영 손잡이 환경 변수)을 넣고 표식 없이 자기 바이너리를 다시 불러 자식이 그것을 안 보는지 본다.
- 싼 검사 `tests/repo` `TestTestsSandboxed`가 시험 폴더마다 가져오기를 본다(구문만). 빠지는 것은 `sandboxExempt`(까닭과 함께) — `tests/repo` 자신은 이 기계의 개인 값 패턴과 레인 표식을 일부러 읽는다.
- 새 시험 폴더는 다른 폴더의 `sandbox_test.go`를 본떠 하나 둔다. 시험이 실제 상태를 읽어야 하면 격리를 빼지 말고 그 값을 시험이 만든다.

## 시험의 기다림 — 새 장면을 쓸 때의 규칙

검증 바닥은 조각 초의 합 ÷ 자리라, 일 없이 기다리는 초가 검증 시간이 된다(2026-11-24 tests-wait-trim: 병합기 상주 시험 122초·hc-fill gc 배경 32초를 걷었다).
- 도구의 기본 대기(시작 확인 `--start-wait`, 쉼 `sleep`, `HC_LANE_*`·`HC_FILL_*`·`HC_MERGER_*` 손잡이)를 끝까지 기다리지 않는다 — 그 대기 동안 시험이 보는 상태(사건·기록·종료 코드)가 안 바뀌면 손잡이로 줄이거나 PATH의 가짜 명령으로 바로 끝낸다.
- 「그쯤이면 됐겠지」 고정 `time.Sleep`·가짜 명령의 고정 잠 대신 조건(파일·사건·놓아줌 표식)이 될 때까지 폴링한다(상한은 넉넉히 — 상한에 걸리면 실패).
- 「안 일어난다」를 보는 창은 제품 주기를 손잡이로 함께 줄일 때만 줄인다(창만 줄이면 거짓 통과).
  시간 넘김을 보는 장면은 상한 손잡이를 줄이되 부하에서 흔들리면 되돌린다.
  「N초 안에 끝남」 같은 시간 단언은 새로 만들거나 조이지 않는다.

## 새 명령을 더할 때

`cmd/<도구>`를 새로 만들면 함께 고칠 곳이다.
싼 단계의 `TestNewCmd`(`tests/repo/newcmd_test.go`, 파일 읽기만)가 도구마다 보고, 빠지면 「<무엇>이 빠졌다 — <어느 파일>에 <어떤 줄>을 더하라」로 실패한다(2026-11-24 newcmd-cheap — 바이너리 줄 확인이 무거운 조각의 herdr-sync 계약 시험에서만 돌아, 새 명령을 더한 레인이 병합기 검증 뒤에야 반송됐다. 그 계약 시험의 확인도 그대로 있다).

- `config.example/sync.list`에 바이너리 줄 「`<묶음>  .local/bin/<도구>  tools:cmd/<도구>  <대상>`」(대상은 도는 곳대로 `all`·`macos`·`local`, [바이너리 줄](../herdr-sync/binary-lines.md)).
- README 도구 표(`## 목차` 앞)에 `` `<도구>` ``가 든 줄.
- 문서 `docs/<도구>/<기능>.md`와 README 목차 한 줄(이름순 자리). 다른 문서가 그 도구를 설명하면 대신 `newcmd_test.go`의 `docsElsewhere`에 그 문서를 적는다(그 문서가 있고 도구 이름이 나와야 한다).
- `--version`은 `version.String("<도구>")`(꼴 「<도구> (Go …)」, `internal/version`). 다른 꼴을 쓰는 도구는 `versionOwn`에 까닭과 함께 적는다.
- 곁 도구(다른 도구가 부르는 것)면 `cmd/<곁>/OWNER`에 부르는 도구 이름, 바이너리 줄은 부르는 도구와 같은 대상(`config.example/sync.list` 머리 주석 — `sync-lint`가 본다).
- 예외 목록(`docsElsewhere`·`versionOwn`)에 있는데 `cmd/`에 없는 도구는 실패한다(도구를 지우면 그 줄도 지운다).

## 검증의 시작 — 부하 관문

- 2026-11-30 ht-verify-load-gate: `.claude/herdr-verify.sh`는 추측 검증 기록 건너뛰기 뒤·검증 본문 짓기 앞에서 `hc-lane verify-gate`를 부른다 — 이 기계의 1분 부하가 코어 수의 `verify_load_max` %(기본 200) 밑일 때까지 기다린다(상한 `verify_load_wait` 분, 부하 모름·손잡이 0·`HERDR_VERIFY_GATE=1`은 바로).
  `--cheap-only`·`--flaky`는 안 부른다. 같은 기계의 이 저장소 검증끼리는 그 뒤 검증 잠금(아래 「검증의 조각 실행」)이 차례를 정하고, 관문은 저장소를 가리지 않고 부하만 본다.
  진짜 스크립트를 돌리는 시험은 `HERDR_VERIFY_LOAD_MAX=0`으로 관문을 끈다(검증 중인 기계의 부하를 기다리지 않게). 뜻·다른 저장소에서 쓰는 한 덩이는 [검증 부하 관문](../hc-lane/verify-load-gate.md).

## 검증의 조각 실행

- 2026-11-23 verify-shard: 꾸러미 안 시험은 차례로 돌아, 검증 한 번(병합기 기계 970초)이 거의 `tests/hclane` 하나(927초)의 시간이었고 처음 5분쯤 뒤로는 코어 대부분이 놀았다.
  그래서 무거운 단계를 `go test` 조각 여럿으로 나눠 함께 돌린다.
- 나누는 표는 `tests/repo/verify/main.go`의 `splits`다.
  꾸러미마다 part(`-run` 꼴)를 적으면 part마다 조각 하나(앞 part가 고른 것은 `-skip`)와 그 꾸러미 나머지 조각(`-skip` part 전부)이 생긴다.
  표에 없는 꾸러미는 모아 한 조각이다.
  그래서 시험(하위 시험·절)은 조각 하나에서 한 번만 돌고, 새 시험·새 꾸러미는 나머지 조각에 저절로 든다(시험 파일은 옮기지 않는다).
- `tests/hcfill`의 `TestHcFill`과 `tests/hclane`의 `TestHcLane`은 절(`reg(<차례>, "<이름>", …)`)마다 하위 시험이고, 표는 `-run '^TestHcFill$/^(a|b|c)$'` 꼴 part로 묶는다 — 어느 part에도 안 든 절은 그 꾸러미 나머지 조각에 든다.
  절은 저마다 새 상태(임시 폴더·가짜 HOME·설정·환경)에서 시작하니(2026-11-24 contract-subtests) 혼자·어떤 차례로도 돌고, 묶음은 시간만 보고 나눈다.
  전에는 한 상태를 차례로 이어 써서 `TestHcFill`은 환경 변수(`HCFILL_SEC`)로만 고를 수 있었고 `TestHcLane`은 앞 절 상태에 기대는 절을 떼지 못했다.
  새 절도 앞 절 상태에 기대지 않는다 — 필요한 상태는 그 절의 준비에서 제품 명령으로 만든다.
  절 하나 고르기: `go test -run '^TestHcFill$/^k2$' ./tests/hcfill/`.
  레인을 띄우는 장면은 띄우기의 시작 확인을 보지 않으면 `--start-wait 0`을 준다 — 가짜 hc에서는 상태가 안 잡혀 상한(기본 60초)을 끝까지 기다린다(2026-11-24 s21b1-trim: 가장 긴 조각 `s21b1` 약 290초 → 약 60초).
- 두 계약 시험은 최상위 시험 여럿이다(2026-11-23 contract-split — 시험 하나일 때 가장 긴 조각이라 표로 못 나눴다): 병합기 `TestMergerContractA`~`E`(`tests/merger`), herdr-sync `TestContractA`~`E`(`cmd/herdr-sync`).
  묶음마다 자기 준비를 스스로 하니(뒤 묶음이 기대는 상태는 준비에서 제품 명령을 돌려 만든다) 혼자서도·어떤 차례로도 돈다.
  새 장면은 기대는 상태가 있는 묶음에 넣는다.
- `TestSplitsCoverRepo`가 표를 지킨다: 표의 꾸러미·part가 다 있고, 그 꾸러미의 최상위 시험(나눈 시험은 절마다)이 정확히 조각 하나에서 돈다.
  `TestShardsRealGo`는 진짜 `go test`로 같은 꼴의 조각을 돌려 시험마다 한 번씩 도는지 본다.
- 함께 도는 자리 수는 `HERDR_VERIFY_JOBS=<수>`이고, 없으면 코어 수다.
  조각은 한 자리를, 표에 없는 꾸러미를 모은 나머지 조각은 `go test -p <그 1/3>`로 그만큼 자리를 쓴다(나머지 조각만 따로 `-p` 코어 수로 돌면 시험 바이너리가 코어 수의 두 배쯤 함께 떠 시간을 기다리는 시험이 넘쳤다).
  2026-11-23 실측: 코어 수의 7/10보다 코어 수가 빨랐다(10코어 487초 대 542·544초, 8코어 612초 대 761초).
  함께 돌면 시험마다 1.5~2배 느려지지만(시험이 띄우는 프로세스 쪽에서 막혀 CPU는 2코어쯤만 쓴다) 총시간은 줄었다.
  `TestCotenantGuard`(부하를 재는 시험)는 조각 전에 홀로 돈다.
- 들어가는 조각 먼저: 빈자리가 앞 조각(자리 여럿을 원하는 나머지 조각)에 모자라면 그 뒤에서 빈자리에 들어가는 조각을 먼저 띄운다.
- 검증 잠금: 무거운 단계(`TestCotenantGuard`·조각) 앞에서 기계 단위 잠금(사용자 캐시 폴더 `herdr-tools/verify.lock`, flock)을 얻어 같은 기계의 검증 둘이 겹치지 않게 하고(기다린 초 한 줄, 검증 시간에서 뺀다), 30분 상한을 넘기면 경고 한 줄 뒤 그대로 진행하며, `HERDR_VERIFY_NO_LOCK=1`이면 잠금을 안 본다.
  - 병합 검증 자리(2026-11-26 ht-merger-gate-slot, [추측 검증 「병합 검증 자리」](../hc-lane/merger-spec-verify.md)): `HERDR_VERIFY_GATE=1`이면 레인 잠금 대신 같은 폴더의 `verify-gate.lock`을 쥔다 — 레인 검증과 함께 돌고, 다른 병합 검증은 기다린다.
    함께 돌아도 안전한 까닭: 고아 검사는 이 검증 폴더 경로가 든 것만 보고(병합 검증은 `<클론>.spec-wt/`·`.land-wt/` 아래), 조각의 임시 폴더·메모리 디스크(`herdr-verify-ram-<pid>`)는 검증마다 따로, 통과 기록은 입력 지문 이름이라 겹쳐 써도 뜻이 같다.
    무거운 조각만 레인 검증과 함께 돈다(자리 수는 코어 수 그대로). 판정을 정하는 시간 시험 — 1분 부하를 기다리는 홀로 단계(`TestCotenantGuard`)와 「검증의 흔들림」의 혼자 다시 돌기 — 는 조각 **뒤에**, 레인 잠금(`verify.lock`)을 기다려 쥐고 돈다(감사 atp3qsv 중간 2 — 레인 검증의 조각과 겹친 채 흔들린 판정이 「다른 기계에서 한 번 더 → 반송」으로 이어지지 않게, 기다린 초 한 줄). 거꾸로 레인 검증의 홀로 단계는 병합 검증의 조각과 겹칠 수 있다 — 그 시험의 calm이 부하가 내리기를 기다리고, 끝내 높으면 시간 검사만 건너뛴다.
- 조각 출력은 끝날 때 한 덩이로 찍힌다(`== [i/n] …` 띄움, `-- [i/n] … 끝 <초> 종료 <코드> · +<시작>~+<끝>초 자리 <수>` 다음에 그 출력).
  싼 단계·홀로 단계도 `-- … 끝 <초> 종료 <코드> · +<시작>~+<끝>초` 한 줄이고(검증 시작부터의 초, 잠금 기다림은 뺀다), 조각 단계 끝에 「조각 단계 <초> · … — 자리 n, 쥔 자리·초, 빈 자리·초 (%)」 한 줄이다.
  2026-11-24 verify-pack-measure(워커 맥 10코어): 빈 몫 8~9% → 4~5% — 나머지 조각(자리 3) 안의 `tests/repo/verify`(150초)가 늦게 떠 그 조각이 단계를 묶어 따로 떼고, est를 실측으로(hc-fill 절 묶음마다 — 지금은 묶음이 part 하나씩이라 part의 est). 조각 단계 274~285 → 251~257초.
  이름표에는 조각마다 다른 환경만 찍고(지금 표에는 없다 — 조각은 `-run`·`-skip`으로만 고른다), 모든 조각에 같은 메모리 디스크 환경(`TMPDIR`·`HERDR_VERIFY_BOOT_TMPDIR`·`GOTMPDIR`)은 띄울 때만 넘긴다(단계 앞 「메모리 디스크 …」 한 줄이 알린다).
  실패 줄(`--- FAIL:`·`FAIL <꾸러미>`)은 그대로다.
  고아 검사는 조각마다 끝나자마자 그 무리를 보고(늦게 보면 pid가 한 바퀴 돌아 남의 새 무리를 끌 수 있다), 떼어 띄워 부모가 1(리눅스는 고아를 넘겨받는 조상도 — `tests/repo/verify/adopt.go`)이 된 것은 조각이 다 끝난 뒤 한 번 본다(함께 도는 다른 조각의 것을 고아로 읽지 않게).
  조각의 TMPDIR은 그 검증만의 폴더(메모리 디스크 볼륨, 없으면 mktemp `herdr-verify-tmp.*`)이고, 끝날 때와 끊길 때 메모리 디스크를 떼기 전에 그 아래(와 Go 작업 폴더 `GOTMPDIR`) 경로가 명령 줄에 든 프로세스, 그리고 조각 단계 뒤 생겨 cwd·연 파일로 그 아래를 쥔 프로세스(lsof `-b`·상한, 2026-12-07 ht-full-audit-fix)를 찍고 끈다 — 시험 바이너리가 끊겨 죽으면 새 무리로 띄운 자식이 저장소 밖 경로로 남아, 떼어진 디스크 위에서 CPU를 태웠다(2026-11-26 ht-test-orphan-leak, [시험 고아 점검](../hc-sweep/test-orphans.md)).
- 외부 CLI 계약 시험 `-race` 분리와 `cmd/*` 도구 사전 1회 빌드(2026-12-08 ht-verify-fast): `splits`에서 외부 실행 파일만 호출하는 블랙박스 CLI 계약 시험 꾸러미 넷(`tests/hclane`·`tests/hcfill`·`tests/merger`·`tests/util`)은 `noRace: true`로 표시해 바깥 시험 프로세스의 `-race`를 뺀다.
  제품 꾸러미와 내부 시험(`./cmd/...`·`./internal/...`·`./claude/hooks/tests/...`·`./tests/repo/...`와 홀로 단계 `TestCotenantGuard`)은 `-race`를 그대로 유지하고, `TestNoRaceSplitsAreBlackbox`가 `noRace` 꾸러미의 직접 가져오기를 검사해 제품 코드를 가져오면 즉시 막는다.
  실제로 돌 무거운 조각이 있고 `cmd/` 아래 명령 폴더가 있으면 조각 단계 전에 `tests/repo/verify/prebuild.go`가 `cmd/*` 도구들을 `clitest.Bin`과 같은 환경·태그(`CGO_ENABLED=0`·`-tags herdrtest`)로 한 번 병렬 빌드(동시 최대 8)해 임시 폴더(`herdr-verify-bin.<pid>.*`, `.root`에 실제 루트 기록)에 두고 `HERDR_VERIFY_BINDIR`을 조각 공통 환경으로 넘긴다.
  `internal/clitest/prebuild.go`는 시작 때 그 경로를 읽어 `Isolate` 뒤에도 쓰고, `HERDR_BUILD_OVERLAY`가 없고 `.root`가 같으면 `clitest.Bin`이 `go build` 대신 시험 프로세스의 `binDir/<도구>`로 하드링크(다른 파일 시스템이면 실행 파일 복사)한다.
  요청하지 않은 도구는 `BinDir`에 섞이지 않으며, 태그 없는 `BinPlain`과 변이 시험 `HERDR_BUILD_OVERLAY`, 빌드 실패·신호 끊김 시 폴백과 임시 폴더 정리는 그대로 동작한다.
- 메모리 디스크·리눅스 `tmpfs`(2026-11-24 verify-ramdisk · 2026-12-08 ht-verify-fast, `tests/repo/verify/ramtmp*.go`): 자리를 늘려도 검증이 안 줄었고(자리 10·20·30에 546·530·527초) 병목은 디스크의 작은 쓰기였다(시험들이 임시 폴더에 git 저장소를 만들고 커밋·push하기를 되풀이).
  그래서 macOS에서는 조각 단계 앞에 메모리 디스크(APFS, 대소문자 구분 없음, `.metadata_never_index`)를 만들고, 리눅스 워커에서는 이미 마운트된 `tmpfs`(`TMPFS_MAGIC`, 기본 `/dev/shm`) 아래 검증 전용 폴더(`herdr-verify-ram-<pid>/t`)를 만들어 조각의 `TMPDIR`로 주고, 원래 임시 폴더는 `HERDR_VERIFY_BOOT_TMPDIR`로 넘기고, 끝나면(신호로 끝날 때도) 떼거나 지운다.
  `TestCotenantGuard`와 싼 단계는 그대로다(메모리 디스크에서도 같은 시간이었다).
  - 켜짐: macOS 또는 실제 `tmpfs`가 있는 리눅스이고 `HERDR_VERIFY_RAMTMP`가 없으면(기본 크기 = 코어 수 × 100MB, 기계 메모리의 1/4에서 살아 있는 다른 검증 몫을 뺀 값과 리눅스는 `/dev/shm` 가용 공간의 절반까지) 또는 `<MB>`면 켠다.
    `0`이면 끈다.
    크기가 기계 메모리의 1/4(리눅스는 `/proc/meminfo`의 `MemTotal:`) 또는 리눅스 `/dev/shm` 가용 공간을 넘으면 켜지 않는다.
    리눅스 메모리 임시 폴더의 크기는 따로 된 파일 시스템의 용량 한도가 아니라 시작 때 가용 공간 확인과 끝의 「거의 가득 참」 알림 기준이다 — 그래서 리눅스에서 ENOSPC 문구는 `/dev/shm` 볼륨 전체가 찰 때를 뜻한다.
    Go 짓기 작업 폴더(`GOTMPDIR`)는 메모리 디스크가 아니라 원래 임시 폴더 아래 그 검증만의 폴더다(2026-12-07 ht-full-audit-fix — `-race` 시험 바이너리가 메모리 디스크를 채웠다).
    시험 바이너리 안에서는 `internal/clitest/sandbox`가 `HERDR_VERIFY_BOOT_TMPDIR`이 있을 때 `GOTMPDIR`을 비워 `t.TempDir()`가 메모리 디스크에서 돈다 — Go의 `t.TempDir()`는 `GOTMPDIR`을 `TMPDIR`보다 먼저 써, 비우기 전에는 시험 임시 폴더가 일반 디스크로 가 맥 조각 단계가 약 250초에서 1010초로 늘었다(2026-12-08 ht-verify-gotmp-fix, 시험 `TestGoTestTempDirOnRAM`·`TestVerifyDropsGOTMPDIR`).
    조각이 `no space left on device`로 실패하면 조각 단계 뒤 메모리 디스크를 떼거나 지우고 그 조각을 보통 임시 폴더로 다시 돌린다.
  - 못 만들면(명령 실패·1분 상한 넘김·확인 실패·`tmpfs` 아님) 알림 한 줄 뒤 보통 임시 폴더로 그대로 검증한다 — 메모리 디스크 때문에 검증이 실패하지 않는다.
    리눅스 `tmpfs`가 `noexec`(statfs `ST_NOEXEC`)로 마운트돼 있어도 `tmpfs` 아님과 같이 보통 임시 폴더로 돈다 — 그 아래 실행 파일(시험 도구·가짜 스크립트)이 `permission denied`로 실패하기 때문이다.
  - 끝에 「메모리 디스크 사용량 최대 …MB / …MB」 한 줄(리눅스는 공용 `tmpfs` 전체가 아니라 자기 폴더 아래 파일 크기 합만 재며, 거의 가득 차면 ENOSPC 거짓 실패일 수 있다는 말을 덧붙인다).
  - 지우기 안전: macOS 포맷은 방금 붙인 장치 하나에만, 붙이기 출력이 `/dev/disk<수>` 한 줄이고 `hdiutil info`에서 그 장치가 메모리 디스크 이미지(`ram://…`)·요청한 섹터 수·마운트 없음일 때만 한다.
    떼기는 메모리 디스크 이미지이고 우리 볼륨(`herdr-verify-ram-<pid>`)이 마운트돼 있을 때만, 시작할 때는 이름의 pid가 죽은 우리 볼륨만 치운다.
    리눅스도 시작할 때 `/dev/shm` 아래 `herdr-verify-ram-<pid>` 폴더 가운데 pid가 죽은(자기 pid 제외) 것만 지우고, 끝에는 자기 폴더만 지운다.
    시험은 가짜 `hdiutil`·`diskutil`과 가짜 `shmRoot`·`isTmpfs`(`ramtmp_test.go`).
  - 메모리 디스크는 `/Volumes/` 아래라, 부팅 볼륨이 필요한 시험은 `HERDR_VERIFY_BOOT_TMPDIR` 아래 폴더를 쓴다(지금 쓰는 시험은 없다 — 유일한 쓰임이던 hc-sweep 색인 장면은 2026-11-30 ht-cbm-out으로 걷었다).
- 되돌리기: `splits`를 비우면 표에 없는 꾸러미 한 조각이 옛 꼴(`-skip ^TestCotenantGuard$ <꾸러미 전부>`)이 된다.

## 검증의 범위 — 입력이 통과 기록과 같은 조각은 건너뛴다

2026-11-24 verify-scope(사용자 「지금 herdr-verify.sh 검증 돌리는거 좀 너무 과한건 아니야?」): 무엇을 고쳤든 조각 38개를 전부 돌았다(주석·문서만 고친 레인도).
그래서 조각(`TestCotenantGuard` 홀로 단계 포함)마다 「그 결과가 기댈 수 있는 것」의 내용 지문을 내고(`tests/repo/verify/scope.go`), 통과한 지문을 이 기계의 사용자 캐시 `herdr-tools/verify-pass/<지문>`(「초<탭>이름표」 한 줄)에 남긴다.
싼 단계(`go vet`·`tests/repo`)는 늘 돈다.

- 지문의 입력(넓게 잡는다 — 넓어 덜 건너뛰면 느릴 뿐이고, 좁아 잘못 건너뛰면 깨진 것이 main에 든다):
  - (가) 조각이 도는 꾸러미와 그 시험 짓기의 모듈 안 의존 전부(`go list -test`의 `<꾸러미>.test` Deps). 조각이 도는 꾸러미는 폴더의 추적 파일 전부(시험 파일·testdata·embed), 가져오는 꾸러미는 짓는 파일만(`_test.go`·`testdata/` 빼고).
  - (나) 시험이 지어 돌리는 도구와 그 도구가 부르는 도구: 꾸러미의 Go 글자 상수(주석은 아님)·Go 아닌 파일에 폴더 경로(`cmd/hc-lane`·`internal/proc`)가 나오거나, `cmd/<이름>`의 `<이름>`이 명령 꼴 낱말(앞뒤가 빈칸·`/`·따옴표·셸 기호·끝 — `exec.Command("hc-lane")`, `"bin/hc-lane land"`)로 나오면 그 꾸러미와 그 짓기 의존을 더하고, 그 짓는 파일에서 또 찾는다(hc-fill → hc-lane → hc-merger …). 손으로 적은 표는 없다.
  - (다) 모든 조각의 공통 입력: 이 판(`scopeVer`)·Go 판·OS·아키텍처·go 환경(`GOFLAGS` 등), 어느 꾸러미 폴더에도 안 든 추적 파일 전부(`go.mod`·`go.sum`·`.claude/`·`config.example/` 전체·`launchd/`·`tests/line-budget.tsv` …, 문서 빼고), `cmd/*/OWNER`, `cmd/` 아래 폴더 이름 목록(디스크 그대로 — 세션 훅이 남기는 점 폴더 `cmd/.omc` 등은 뺀다), 검증 본문(`tests/repo/verify`의 시험 아닌 소스), 시험이 읽는 문서, 조각의 argv·env.
  - 문서(`docs/` 아래, 꾸러미 폴더 밖의 `*.md`)는 입력이 아니다 — `config.example/`·`.claude/` 아래는 `.md`여도 공통 입력이다(설정 틀·검증 규칙). 그래서 문서만 고친 변경은 조각을 전부 건너뛴다(따로 규칙을 두지 않는다).
    단 Go 글자 상수(`tests/repo` 밖)에 그 경로(`docs/…`)가 나오거나, 뿌리의 `*.md` 이름이 저장소 뿌리를 읽는 시험 파일(clitest `Repo(t)`·`Root(t)`, `"../.."`)의 글자 상수에 나오면 공통 입력이다.
  - 실례(2026-11-24): 새 명령 폴더 `cmd/hc-job-server`를 더했더니 `cmd/herdr-sync` 계약 시험이 「`config.example/sync.list`에 바이너리 줄이 있다」에서 실패했다 — 그 시험의 입력은 herdr-sync 소스가 아니라 `cmd/` 폴더 이름 목록과 `config.example`이다. 둘 다 공통 입력이라 그 커밋에서 이 조각은 건너뛰지 않는다.
- **새 시험이 저장소의 다른 곳을 읽으면 그 경로가 입력에 드는지 확인한다.** 꾸러미 폴더 밖·문서·다른 도구를 읽거나 부르면 위 (가)~(다) 어디에 드는지 보고, 안 들면 글자 상수로 경로를 적거나 `scope.go`의 공통 입력을 넓힌다(`scopeVer`를 올려 옛 기록이 안 맞게).
  다른 꾸러미 폴더의 파일을 글롭으로 읽는 것(`internal/toolcfg`의 `cmd/*/OWNER`)은 그 파일을 공통 입력으로 넣는다(`scope.go`의 OWNER 줄처럼).
- 기록은 작업 트리가 깨끗할 때만(추적 파일 변경 없음 + 문서 밖 추적 안 된 파일 없음) 읽고 쓴다 — 아니면 전부 돌고 기록을 안 쓴다(한 줄 알림).
  통과 기록은 검증 끝에 작업 트리·`HEAD^{tree}`가 처음 그대로일 때만 쓴다. 원격으로 나누지 않는다(이 기계의 같은 내용이면 작업 트리가 달라도 같은 지문).
  30일 넘은 기록과 3000개를 넘는 오래된 기록은 검증 끝에 지운다.
- 모드는 손잡이 `verify_scope`(`observe`·`on`·`off`, **기본 `on`** — [손잡이](../ops/knobs.md))다. 바꾸기: `hc-fill knob set verify_scope observe --why …` — 지휘 기계는 다음 검증부터, 다른 기계는 지휘 기계 hc-fill 다음 바퀴가 원격 참조에 올린 뒤의 검증부터 먹는다.
  - 읽는 차례: 환경 변수 `HERDR_VERIFY_SCOPE`(있으면 그것 — 옛 쓰임 호환) → 이 기계 저장 파일 `~/.local/state/herdr-ops/knobs.tsv`(지휘 기계)에 살아 있는 `verify_scope` → 검증하는 클론 origin의 `refs/herdr/knobs`(ls-remote 한 번, 원격 손잡이의 정본) → 기본 `on`. 저장 파일이 있어도 그 줄이 없으면 원격을 읽는다(워커에 `resident_reexec`용 파일을 두어도 지휘의 값을 받는다).
  - 손잡이를 못 읽으면(저장 파일이 깨짐, ls-remote 실패·origin 없음) 한 줄 알림(「알림 범위: 손잡이를 못 읽어 observe로 돈다」) 뒤 `observe` — 전부 도는 안전한 쪽이다. 참조가 없으면(손잡이를 안 둠) 기본 `on`.
  - `on`: 기록과 같은 조각은 띄우지 않고 「건너뜀 [i/n] … — 입력이 통과 기록과 같음」 한 줄.
  - `observe`: 지문을 내고 기록을 쓰되 전부 돈다. 기록과 같은 조각은 띄우는 줄에 「건너뛸 수 있었음」을 덧붙인다. 단 하나의 예외로, 모든 조각의 지문이 기록과 같으면(문서만 고친 변경 등) 전부 건너뛴다.
  - `off`: 전부 돌고 지문도 안 낸다.
  - `HERDR_VERIFY_ALL=1`이면 어떤 모드든 전부 돈다(기록은 쓴다).
  - 끝에 요약 「범위(<모드>): 조각 n개 중 k개 건너뛸 수 있었음(약 s초 — 기록에 남은 초의 합), 건너뜀 j개」. 아무 조각도 안 돌면 검증 잠금·메모리 디스크도 건너뛴다.
  - 검증 본문은 표준 라이브러리만 쓰므로(`main.go` 머리말) 손잡이 꼴을 `scopemode.go`가 직접 읽는다 — 꼴은 시험이 `internal/knob`으로 만든 입력으로 맞춘다.
  - 시험: `TestScopeMode`(손잡이 없음 → on, 손잡이 observe·off, 환경 변수가 앞섬, 못 읽음 → observe, 저장 파일 값 → 그것, 저장 파일에 없거나 기한 지남 → 원격), `TestVerifyStdlibOnly`.
- 기본을 `on`으로 바꾼 까닭(2026-11-26 ht-verify-scope-on, 사용자 2026-11-24 「병합 빠르게 하는 세 단계 — 너의 추천대로 진행」의 1단계): 2026-11-24부터 기본 `observe`로 3일 관찰했다(기계 6대 검증 로그의 「범위(observe): …」 줄).

  | 기계 | 관찰 | 건너뛸 수 있던 실행 | 건너뛸 수 있던 조각 | 아낄 수 있던 초 |
  |---|---|---|---|---|
  | 워커 1 | 46 | 3 | 84 | 6111 |
  | 워커 2 | 30 | 2 | 44 | 3099 |
  | 워커 3 | 39 | 1 | 38 | 1980 |
  | 워커 4 | 39 | 0 | 0 | 0 |
  | 워커 5 | 9 | 0 | 0 | 0 |
  | 지휘 기계(착지 로그) | 6 | 0 | 0 | 0 |

  놓친 입력(`verify-scope-misses.log`)은 여섯 기계 모두 0줄이었다. 이득은 주로 같은 기계에서 감사 지적 뒤 다시 도는 레인 검증에서 난다(약 3시간/3일).
- 지문을 못 내면(`go list`·git 실패) 한 줄 알림(「알림 범위 지문 실패(…)」) 뒤 전부 돈다 — 지문 때문에 검증이 실패하지 않는다. 조각 하나의 꾸러미를 모르면 그 조각만 늘 돈다.
- 놓친 입력: `observe`에서 건너뛸 수 있었던 조각이 실패하면 지문이 입력을 놓쳤다는 증거다 — 「놓친 입력: [i/n] … — 건너뛸 조각이 실패」 한 줄과 함께 사용자 캐시 `herdr-tools/verify-scope-misses.log`에 「시각<탭>HEAD<탭>지문<탭>이름표」 한 줄을 남긴다.
  모아 보기: `cat ~/Library/Caches/herdr-tools/verify-scope-misses.log`(리눅스는 `~/.cache/herdr-tools/…`). 줄이 쌓이면 그 HEAD에서 그 조각이 무엇을 읽었는지 찾아 입력에 넣는다.
  (지문에 안 드는 바깥 상태 — 시간·부하·네트워크 — 로 흔들리는 시험도 여기에 남는다.)
- `TestCotenantGuard` 단계도 지문으로 건너뛴다: 부하를 재는 시험이지만 가짜 HOME으로 돌고 그 결과가 기대는 코드는 지문에 다 든다 — 같은 입력으로 통과한 기록이 있으면 다시 재지 않는다.
- 시험: `TestScopeKeys`(입력 규칙 — 꾸러미 한 줄·도구·도구가 부르는 도구·주석·문장 속 이름·testdata·문서·config.example·`.claude/`·`cmd/` 새 폴더·뿌리 문서·argv·env), `TestScopeDirty`, `TestScopePass`, `TestScopeRun`(진짜 go로 ①~⑫ 실행), `TestScopeRepo`(이 저장소의 조각 모두 지문 — 시간은 단언하지 않고 기록만).
- 실측(2026-11-24, 워커 맥 10코어): 이 저장소 지문 0.3초(조각 38개). 큰 조각은 꾸러미 43개 중 20~29개에 기댄다 — hc-lane이 허브라(hc-fill·병합기가 부르고 큰 계약 시험 넷이 돌린다) hc-lane·공용 `internal`을 고치면 거의 다 돈다.

## 검증의 흔들림 — 실패한 것을 혼자 한 번 다시

2026-11-24 flaky-retry: 병합기 반송의 검증 실패(종료 1) 가운데 여럿이 진짜 문제가 아니라 부하에 흔들린 시험이었다(홀로 도는 `TestCotenantGuard`의 시간 단언, 계약 시험의 띄우기 시간 넘김, `-race` 흔들림 — 한 레인은 흔들림만으로 두 번 반송돼 1시간 반 늦었다).
- 홀로 단계(`TestCotenantGuard`)나 조각이 실패하면, 다른 조각이 모두 끝난 뒤 실패한 것을 하나씩 혼자 한 번 다시 돌린다(`tests/repo/verify/retry.go`).
- 다시 통과하면 전체는 통과이고 「흔들림: [i/n] <조각> — <실패했던 시험> · 혼자 다시 돌려 통과」 한 줄을 찍는다.
- 다시 실패하면 지금처럼 실패이고 「두 번 실패: …」 줄을 찍는다. 통과할 때까지 되풀이하지 않는다.
- 다시 안 도는 것(「다시 안 돎: … — <까닭>」 한 줄): 출력에 `WARNING: DATA RACE`(진짜 경합) · `[build failed]` · `[setup failed]` · go 시간 넘김(`panic: test timed out`) · 실패한 시험 이름이 없음 · 고아를 남김 · 싼 단계 실패 등 다시 돌 수 없는 실패가 함께 있음.
  하나라도 다시 돌 수 없으면 아무것도 다시 안 돈다(다시 돌려도 결과가 못 바뀐다).
- 실패한 것이 상한을 넘으면 흔들림이 아니라 깨진 것으로 보고 다시 안 돈다.
- 손잡이 `HERDR_VERIFY_RETRY`: 없으면 상한 3, `0`이면 끔(지금까지처럼 실패), `<수>`면 다시 돌 수 있는 실패 수의 상한.
- 실패 없는 검증은 시간이 늘지 않는다(끝에 기록 파일 하나를 읽을 뿐).
- 흔들려 통과한 조각은 통과 기록(위 「검증의 범위」)을 남기지 않는다 — 다음 검증에서 다시 돈다.
- 흔들림 기록: 사용자 캐시 `herdr-tools/verify-flaky.log`(통과 기록 곁)에 「시각<탭>트리<탭>조각<탭>시험(쉼표)<탭>그때 부하(1·5·15분 평균 / 코어 수)」 한 줄.
- 검증 끝 요약에 「이 기계에서 최근 7일 흔들림: <시험> k번, …」 한 줄(기록이 없으면 안 찍는다). `go run ./tests/repo/verify --flaky`는 기록 전부를 시험별 횟수·마지막 시각으로 보인다.
- **흔들림 기록이 쌓인 시험은 고친다.** 다시 돌기는 진짜 간헐 버그를 가릴 수 있다 — 그래서 줄·기록·요약에 남긴다. 시간 단언을 빼거나 기다림을 조건 폴링으로 바꾼다(위 「시험의 기다림」).
- 시험: `TestRetryPhase`·`TestNoRetry`·`TestFailedTests`·`TestFlakyLog`(판정·기록), `TestRetry*`·`TestVerifyFlakyArg`(가짜 go로 verify 전체 — 흔들림 통과·두 번 실패·경합·상한·끔·혼자 다시·홀로 단계), `TestRetryFlakyNoPassRecord`(진짜 go — 흔들려 통과한 조각은 통과 기록 없음).

## 변이 확인 — 저장소 사본 없이

「이 변이(제품 코드를 일부러 틀리게)에 그 절이 실패한다」는 `HERDR_BUILD_OVERLAY`로 본다(2026-11-24 contract-subtests — 전에는 도구 짓기가 빌드 옵션을 비워 `-overlay`가 지은 도구에 닿지 않아 변이마다 저장소 사본을 만들었다).
- 값은 `go build -overlay` JSON의 **절대 경로**다(상대 경로면 짓기가 오류로 멈춘다). `clitest.Bin`·`BinPlain`이 짓는 도구에만 들고, 시험 바이너리 자신의 짓기에는 안 든다.
- 시험 프로세스가 뜰 때 한 번 읽는다 — `Isolate`가 환경을 줄인 뒤에 짓는 시험도 받는다. 시험 전용이다(`internal/clitest`는 시험에만 링크된다).
- 쓰는 법: 고친 파일 사본을 작업 트리 밖에 두고 overlay에 「원래 경로 → 사본」을 적어(없는 파일을 더할 수도 있다) 그 절만 돌린다.

```sh
d=$(mktemp -d); sed 's/<원래>/<변이>/' cmd/hc-fill/<파일>.go > "$d/m.go"
printf '{"Replace":{"%s":"%s"}}' "$PWD/cmd/hc-fill/<파일>.go" "$d/m.go" > "$d/ov.json"
HERDR_BUILD_OVERLAY="$d/ov.json" go test -count=1 -run '^TestHcFill$/^k2$' ./tests/hcfill/   # 실패해야
```

- 시험: `internal/clitest` `TestBuildOverlay`(더한 파일이 지은 도구에 든다·손잡이 없으면 안 든다·상대 경로 오류).

## 시험 손잡이 — 배포 바이너리에는 없다

2026-11-24 test-knobs-buildtag: 상주하는 hc-fill이 시험 전용 환경 변수 하나로 셸 명령을 돌리거나(`HC_FILL_TEST_QSET_CMD`) 스스로 죽는(`HC_FILL_CRASH_AT`) 길이 배포 바이너리에 있었다.
그래서 시험만 쓰는 환경 변수(손잡이)를 읽는 코드는 빌드 태그 파일에만 두고, 시험 빌드만 넣는다.
운영에서도 쓰는 조정(기다림·간격·경로·끄기 스위치 — 문서에 적힌 `HC_*`·`HERDR_*`)은 손잡이가 아니다 — 그대로 둔다.

- 새 시험 손잡이는 `cmd/<도구>/testknobs_herdrtest.go`(첫 줄 `//go:build herdrtest`)에서만 환경 변수를 읽는다. 태그 없는 파일(`testknobs.go`)에는 아무것도 안 하는 기본(빈 값을 주는 함수 변수)을 두고, 태그 파일의 `init`이 그 변수를 채운다.
- 계약 시험이 부르는 바이너리(`clitest.Bin`)는 `-tags herdrtest`(`clitest.TestTag`)로 짓는다. 배포 빌드(herdr-sync — 기계마다 짓는 줄과 릴리스 자산)는 태그 없이 짓는다.
- 꾸러미 단위 시험(`go test ./cmd/<도구>`)은 태그 없이 도니, 손잡이가 필요하면 그 꾸러미의 `_test.go` `init`에서 같은 변수를 채운다(hc-fill `testknobs_unit_test.go`).
- 이름은 `…_TEST_…` 또는 `…_CRASH_AT` 꼴로 짓고 `internal/clitest/testknobs_test.go`의 `testKnobs` 목록에 더한다. 그 시험이 본다: 제품 파일(`_test.go` 아님)에서 그 꼴 이름은 태그 파일에만 있고 목록에 있다(`TestTestKnobsListed`), 태그 없이 지은 바이너리에 목록의 이름 글자가 없고 태그를 주면 있다(`TestTestKnobsNotInPlainBuild`), 배포 빌드 줄에 태그가 없다(`TestDeployBuildNoTags`). 태그 없는 hc-fill에 손잡이를 줘도 아무 일 없는 장면은 `tests/hcfill` `TestTestKnobsOffInPlainBuild`.
- herdr-hooks는 먼저 같은 꼴로 갈라 두었고 태그가 `hookstest`다(`claude/hooks/tests`가 그 태그로 짓는다).
