# hc-fill: Go 구현

- **hc-fill 구현**(2026-11-21 사용자 「모두 고로 옮기고 싶어」, hc-fill-go): `hc-fill …`은 `cmd/hc-fill`이다.
  하위 명령은 그 명령 파일의 `init()`이 `register`로 넣고 `main.go`는 등록표를 돌기만 한다(2026-11-22 go-cmd-registry, 속 명령 `_gc`·`_onland`도 같다).
  도움말은 `usage.go`의 머리(명령 줄 요약)·꼬리(설정·대기열·종료) 사이에 명령마다의 조각 `cmd/hc-fill/help/<명령>.txt`를 이름순으로 잇는다(시험 `cmd/hc-fill/registry_test.go`).
  새 하위 명령은 그 명령 파일과 `help/<명령>.txt`(첫 줄에 「        hc-fill <명령> …」 요약 줄)에서만 더하고, `main.go`·`usage.go`는 고치지 않는다.
  탭 구분 파일·줄의 칸은 `cmd/hc-fill/cols.go`의 이름(대기열 `q…`, 감사 기록 `at…`, 사건 줄 `ev…` 등 파일 종류마다 한 묶음)으로만 읽고 쓴다 — 칸을 더하면 그 묶음에 한 줄을 더하고, 숫자 칸 접근은 `cols_guard_test.go`가 막는다(2026-11-24 fill-named-cols).
  상태 파일 queue.tsv·inbox.tsv·audit.tsv·own.tsv 등. 잠금은 flock(run.lock·queue.lock·watch.lock·gc.lock — O_CLOEXEC), 상태 쓰기는 임시 → fsync → rename(10분 넘게 남은 임시 파일은 다음 바퀴가 거둠).
  ls 「떠 있음」은 주소+이름(끊긴 기계는 「모름」), 감사 틀 `-C {worktree}` 인용, 완료 뒤 멈춤 알림(설정 `done_stall` — 터미널이 닫힌 「끝남」 레인·「커밋 0」 완료·sha 없는 완료(「완료 -」, 감사·조사 레인)·완료 sha가 기본 브랜치에 든 레인·병합기가 맡은 레인(다음 줄)·대기열이 세운 정상 기다림(상태 한 장 `lanes[].wait`와 같은 한 곳 `laneWait` — 병합 줄·선행 보류·가져간 fix 고치는 중, [정상 기다림 한 칸](audit.md))은 빼고, 기본 브랜치에 들었는지 모르면 알리지 않고 병합기 참조를 못 읽으면 「(착지 판정 못 함)」을 붙여 알림, 자동 감사(감사 칸 `auto`) 줄이 아니면 글은 「감사·착지 없음」 대신 「착지 없음」), 바퀴 상한(`watch`가 한 바퀴를 `HC_FILL_ROUND_TIMEOUT`초, 기본 1200 넘기면 끝내고 다음 바퀴로).
  병합기가 맡은 레인(2026-11-22 stall-false-alarm — 묶음 착지한 d1-inbox-claim·반송 뒤 다시 맞춤이 이어받은 sv-shell-remove-reland를 멈춤으로 알렸다)은 레인 표식 `refs/hc-landed/<레인>/<초>`가 그 줄 접수 뒤이고 기본 브랜치에 들었거나(묶음도 구성원마다 `refs/merge-done/<레인>`과 함께 남는다), 큐 `refs/merge-queue/*-<레인>`·그 sha의 큐 항목이 있거나, `refs/merge-failed/*`가 그 sha이고 reland.tsv에 그 반송의 「넣음」·「보냄」이 있는 것이다.
  착지 판정은 표식에 더해 기본 브랜치의 접수 뒤 커밋 제목 머리 `<이름>:`도 보고, 이름은 레인 이름·다시 맞춤 레인이면 reland.tsv의 원래 레인·이 클론의 가지 설정 `branch.<레인>.hcLane`(이름 바꿔 낸 제출)이다 — 설정·장부를 못 읽으면 「(착지 판정 못 함)」(2026-11-22 지휘 — 착지한 clean-renamed-submit 등에 경보).
  받은편지 레인도 지시문이 「hc-fill 감사」를 요구하거나 `inbox_audit on`이면 자동 감사, 다른 기계에 띄울 때 지시문이 가리키는 지휘 기계 파일 원문을 run 지시문에 붙임(파일 64KiB·합계 256KiB를 넘거나 바이너리면 「(붙이지 않음: 큼/바이너리 — 경로만)」으로 두고 띄움, 비밀 값 꼴이면 안 띄우고 지휘에 한 번).
  붙일 폴더는 설정 `paste_dirs`(빼면 `~/.claude-tasks`, 링크를 푼 실제 경로로 봄)로 한정하고 받은편지 레인(본문을 다른 기계가 씀)에는 붙이지 않는다.
  비밀 값 꼴(2026-11-22 go-secret-fp, `cmd/hc-fill/secret.go`)은 알려진 토큰 머리(개인 키·`sk-`·`ghp_`류·`github_pat_`·`AKIA`·`xox?-`·`AIza`·JWT `eyJ…`)이거나, 비밀스러운 이름(TOKEN·SECRET·KEY·PASSWORD·AUTH·COOKIE·SESSION·CREDENTIAL, 대소문자 무관)에 무작위해 보이는 값(영숫자 16자 넘게 이어짐·글자와 숫자 섞임·엔트로피 3비트/자 이상)이 붙은 것뿐이라 `mode=block`·`token = os.environ[…]` 같은 글은 지나간다.
  막을 때 알림에는 줄 번호와 이름만, 값은 찍지 않는다.
  **바깥 명령이 시간 상한에 걸린 결과는 모름**(gofix-fill): hc-lane 띄우기가 시간을 넘기거나 주소를 못 읽으면 시도 기록(try.tsv 주소 칸 `?`)을 남기고 다른 기계에 또 띄우지 않는다 — 다음 바퀴에 그 기계에 같은 이름 터미널이 보이면 채택, 연결됐는데 없으면 안 뜬 것으로 보고 다시, 끊겼으면 기다림(띄운 직후 run이 죽은 줄도 같다).
  선행 판정의 fetch 실패·시간 넘김은 대기열에서 빠진 선행을 「끝남」으로 정하지 않고, 주인 지휘 확인(`hc-lane coord --check`)이 종료 1(없음) 말고 실패하면 주인을 풀지 않고 그 레인을 다음 바퀴로 미룬다.
  hc ls 항목에 주소가 없거나, hc get이 실패·잘린 응답이거나, 원격 작업 트리 검사가 실패하면 그 출력을 믿지 않는다(자리는 셈).
  ls는 hc machine ls를 못 읽으면 목록에 없는 원격 레인을 「모름(연결 확인 못 함)」으로. 시험: 계약 시험 `tests/hcfill/`(가짜 도구는 `tests/hcfill/testdata/`, 절마다 하위 시험 — 일부 절만 `-run '^TestHcFill$/^k2$'`).
