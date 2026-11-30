# 리눅스에서 도는 검증 (ht-linux-verify)

- herdr-tools 전체 검증(`.claude/herdr-verify.sh`)은 리눅스 워커에서도 종료 0이어야 한다(2026-11-30 사용자 「herdr-tools까지 (추천)」 — 리눅스 워커가 herdr-tools 레인을 받게).
- 범용 도구라 리눅스 워커·서버에서도 쓴다 — 맥 전용 명령을 부르는 제품 코드는 결함이고, 맥 꼴을 전제한 시험은 두 OS에서 도는 꼴로 고친다.
- 건너뛰는 것은 리눅스에 뜻이 없는 것(launchd·plist, 맥 파일 시스템 성질)뿐이고 아래 표에 이름·까닭을 둔다.
- 맥 갈래의 동작·출력은 바꾸지 않는다 — OS를 가르는 곳은 맥에서 옛 글자 그대로 돈다.

## 리눅스에서 실제로 깨져 있던 기능 (고침)

- 고아 판정: 리눅스(systemd)는 고아를 pid 1이 아니라 `systemd --user` 같은 자식 거두기 조상이 넘겨받는다.
  「부모가 1」만 보던 hc-sweep 고아 쓸기·시험 고아 점검과 검증의 고아 검사가 리눅스에서 고아를 하나도 못 봤다.
  `internal/proc/adopt.go`(`proc.Adopters`)가 넘겨받는 쪽을 한 번 재고, 검증 본문은 표준 라이브러리만 쓰는 규칙이라 `tests/repo/verify/adopt.go`에 같은 판정을 한 벌 더 둔다(같은 답은 `tests/repo/verify/adopt_test.go`).
- 받은편지 회신 공개(hc-fill `s_ipub`): 원격 sh가 `lockf`(macOS)만 불러, 요청자가 리눅스면 「lockf: not found」로 회신이 늘 미뤄졌다.
  lockf가 있으면 옛 글자 그대로, 없으면 `flock -w 30`(util-linux)으로 잠근다(`cmd/hc-fill/inbox.go` `inbLock`).
- hc-sweep 고아 쓸기의 keep: 리눅스 `ps comm`은 경로가 아니라 프로세스 이름(15자에서 잘림)이라 버려지고, 명령 줄 첫 낱말은 공백에서 잘렸다.
  공백 든 경로의 keep(`…/x y/herdr-core`)을 「x」로 읽어 고아로 껐다 — 리눅스에서는 그 이름을 keep과 맞춘다(잘린 이름은 앞 15자, `keepName`).

## 두 OS에서 도는 꼴로 고친 시험

- 빈 HOME의 git 신원(TestStackRestack·PredGone), gh가 `/usr/bin`에 있는 PATH(`clitest.PathWithout`), GNU tr·grep(TestCkeyBothLocales·TestCompileERELikeShell).
- 가짜 원격(맥)의 `base64 -D`: `clitest.MacBase64`가 가짜 원격 명령 폴더에 -D를 `--decode`로 옮기는 base64를 둔다(worker-mac-setup·tests/util).
- 시험 스크립트의 `/sbin/md5` → Go에서 셈한 값(cotenant_fix12), 리눅스 `ps comm` 15자 잘림 → `args`의 첫 낱말(TestWrapperKilledBeforeInput).
- 가짜 `xcode-select`가 맥의 `/usr/bin/clang`에 기대던 것 → git이 든 가짜 CLT 폴더(TestWorkerMac).
- 롤백 DB 곁의 가짜 `-wal`: 리눅스 sqlite3(3.45)는 query_only로 읽기만 해도 지워, dry-run이 곁 파일을 남기는지는 sqlite3가 남기는 기계에서만 본다(TestHcSweep).

## 리눅스에서 건너뛰는 시험

| 시험 | 까닭 |
|---|---|
| `cmd/hc-launchd-guard` TestPlists | launchd plist(plutil로 읽음)는 macOS 전용 |
| `claude/hooks/tests` TestCotenantPathKeys/R-H03 뿌리 대소문자·하위 폴더 대소문자 | 대소문자를 가리지 않는 파일 시스템 전제 — OS가 아니라 시험 폴더를 재서(`needFoldFS`) |
| `claude/hooks/tests` TestCotenantPathKeys/R-H03 디렉터리에서 읽은 NFD·옛 철자 임대 보존 | NFD·NFC를 같은 파일로 보는 파일 시스템 전제(재서) |
| `claude/hooks/tests` TestCotenantLegacyKeyLookup/뿌리를 다른 대소문자로 적은 편집도 옛 열쇠 | 대소문자 전제(재서) |
| `claude/hooks/tests` TestCotenantNFDFolder | NFD 전제(재서) |
| `cmd/hc-fill` TestSysSnipMacCPU | macOS iostat 길(이번 레인 전부터) |
| `cmd/hc-sweep` TestResidentRealPS | macOS ps 꼴(이번 레인 전부터) |
| `internal/jobtmp` TestWrapTMPDIRConcat | macOS 기본 TMPDIR 끝 「/」(이번 레인 전부터) |
| `tests/hcfill` TestKitLoadPinned | 가짜 sysctl은 macOS 길만 고정(이번 레인 전부터) |

## 리눅스에서 흔들리던 시험 (시험 틀 결함 — 고침, ht-s15-sigkill)

- 둘 다 제품(hc-lane·internal/proc·hc-fill) 결함도 기계 설정도 아니고 시험 틀의 가정이었다. 계약(130·HANDED)은 그대로다.

### s15s-16: 시험 감독이 그룹 Ctrl-C에 끼어들었다

- `tests/hclane` TestHcLane/s15s-16(착지 스크립트 도중 그룹 Ctrl-C)이 130이 아니라 137로 졌다(`rc=137 rdyf=false ksig=true sgl=false`). hc-lane은 SIGKILL로 죽었다(종료 상태 원값 0x9).
- 시험 감독 `(sleep N; kill -9 0) & read _; kill -9 0`의 배경 셸은 INT·QUIT를 무시하지만(비대화 셸의 `&`), 그 안의 `sleep`은 기본값이라 그룹 SIGINT에 죽는다.
  그러면 살아남은 배경 셸이 곧바로 `kill -9 0`을 돌아 무리째(hc-lane 포함) 죽인다. 우두머리 sh는 SIGINT로 죽어 `read` 뒤 줄은 돌지 않는다.
- 감독의 KILL은 그룹 SIGINT 뒤 1ms 안쪽(0.36~0.65ms)이라, hc-lane이 처리기로 130에 먼저 닿느냐는 스케줄링에 달렸다 — 기계·때에 따라 갈렸다(한 기계는 홀로도 늘 졌고 같은 날 앞서는 통과했다).
- 고침: 감독이 INT·QUIT·TERM·HUP을 무시한다(`trap '' …` — 자식 sleep에 물려 감). 시험 TestBgSupervisorIgnoresGroupSignals.

### AutoSubmit 둘: 넘기기의 pgrep이 다른 시험 패키지의 land를 봤다

- `cmd/hc-fill` TestAutoSubmitConflictHandsOff(「넘겼으면 거짓」)·TestAutoSubmitMarkScripts(넘기기 → BUSY, 기대 HANDED)는 기계에 따라 지는 시험이 아니라, 부하 속(전체 검증)에서 지고 혼자 돌리면 통과하는 시험이었다.
- 넘기기 조각 `s_ahand`의 `pgrep -f "hc-lane land .*--verdict <판정>$"`는 기계 전체를 본다(제품은 그대로 — 진짜 판정 ID는 겹치지 않는다).
  시험 판정 ID `a1`을 `tests/merger`도 진짜 `hc-lane land main --verdict a1`로 쓰니, 패키지가 함께 돌 때 그 land가 잡혀 BUSY가 됐다. 명령 줄이 같은 프로세스 하나만 띄워도 두 시험이 같은 줄에서 진다.
- 고침: 시험 틀의 pgrep이 그 시험이 띄운 자식만 본다(`-P <시험 pid>`, 패턴 맞추기는 진짜 pgrep). 시험 TestAutoSubmitHandIgnoresOtherLands.

- herdr-sync·tests/hcfill·tests/merger·hc-merger(TestBad·TestLandFetch)는 둘째 레인(ht-linux-verify-b) 몫이라, 그 레인이 맥 전용으로 표시한 것은 그 레인이 이 표에 더한다.
