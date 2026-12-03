# 기계 OS 등록부 (internal/machineos)

「그 기계에 sh가 없다(Windows)」를 정하는 곳은 기계 OS 등록부 한 곳이다(2026-12-03 ht-machine-os, 사용자 「기계 OS 등록부 한 곳 (추천)」).
업계 「인벤토리·팩트 수집」(Ansible facts·Salt grains·Puppet facter)처럼 기계에 OS를 직접 한 번 물어 적고, 판단은 그 표만 본다.
hc 오류 글(띄우기 실패 `spawn_failed`·`cannot start …`)은 판단 근거가 아니다 — 옛 `hcjson.NoSh`는 오류 글 꼴로 거꾸로 짐작해 같은 판정에 조건이 세 번 붙었고 네 번째 지적(ht-dfx-4498a2)이 나와 걷었다.

## 등록부

- 파일: 부르는 기계의 `$XDG_STATE_HOME`(없으면 `~/.local/state`)`/herdr-tools/machine-os.tsv`(운영 기록 `ops.tsv`와 같은 폴더).
- 줄마다 `기계<TAB>OS<TAB>hc 기계 id<TAB>안 때(유닉스 초)`. OS는 `Darwin`·`Linux`·`Windows` 셋뿐이다.
- 옛 herdr-sync 기억 `~/.local/state/herdr-sync/machine-os.tsv`(`기계<TAB>OS`)는 새 파일이 없을 때 읽어 넘기고, 처음 적을 때 새 파일로 옮긴다(옛 파일은 그대로 둔다).
- 임시 파일에 쓰고 이름을 바꿔 통째로 적는다. 두 프로세스가 함께 적으면 늦게 적은 쪽이 남고, 잃은 줄은 다음에 다시 물을 뿐이다.

## 묻기 (`machineos.Of`)

- 등록부에 있고 `hc machine ls --json`의 그 기계 `id`가 적힌 값과 같으면 묻지 않고 그 OS다.
- 없거나 id가 바뀌었으면(같은 이름의 다른 기계) 묻는다(양성 확인 — 답한 표준 출력만 본다):
  1. `hc exec --on <기계> --timeout 15 -- uname -s`가 `Darwin`·`Linux`면 그 OS.
  2. 아니면 `hc exec --on <기계> --timeout 15 -- cmd /c ver`에 `Microsoft Windows`가 있으면 `Windows`.
  3. 둘 다 아니면(닿지 않음·시간 넘김·꼴이 다름) **모름**이고 적지 않는다 — 다음에 다시 묻는다.
- hc 하나는 이 기계에서 30초 상한(`proc.RunCtx` — 넘으면 무리째 거둔다).
- `machineos.Note`는 다른 길로 양성 확인한 OS(herdr-sync 조회의 `uname`)를 적고, `machineos.Known`은 묻지 않고 등록부만 읽는다(꺼진 기계의 릴리스 OS).

## 판단

- 「sh 없음 — 건너뜀」은 `Of == Windows`일 때뿐이다. 모름은 연결 실패다(건너뜀 아님).
- 쓰는 곳은 모두 「hc 명령이 실패했을 때」만 묻는다 — 닿는 기계는 평소에 hc를 더 부르지 않는다.

| 쓰는 곳 | Windows | 그 밖 실패 |
|---|---|---|
| herdr-sync 조회(`agent.go` `noShOn` — 배포·`--check`·`--pull`·`--take`·되돌리기) | `<기계>: 건너뜀 (sh 없음 — Windows 등)` | 연결 실패(`다름 (연결)`, 종료 1) |
| herdr-sync `--status`(`status.go` `machineBins`) | 건너뜀 줄 | `모름 (닿지 않음·읽지 못함)` |
| herdr-sync 릴리스(`relos.go` — `Known`·`Note`) | 릴리스 자산 OS가 아니다(Darwin·Linux만 본다) | — |
| hc-fill 기계 수치(`sysm.go` `sysMeasure`) | PowerShell 조각 | 「재기 실패(hc exec 종료 n)」 |
| hc-history backfill(`backfill.go`) | 건너뜀(대수 밖) | 못 넣음·종료 1 |
| hc-core-relaunch 검증 중(`update.go` `verifying`) | 「없음(hc-lane 없음)」 | 「검증 중인지 모른다」 |
| hc-lane 원격 실행(`evpick.go` `rexec` — logs·stats·events·wait·watch·멈춘 레인 ps) | 종료 값 `rcWindows`(-9): 대수 밖·`모름` 없음·프로세스 없음 | 그 종료 그대로(`모름`) |
| omc-update(`main.go` `run`) | `건너뜀 (sh를 못 띄움·OS)` | 실패 |

hc-core-relaunch의 「hc-lane이 없는 기계(Herdr 코어만 있는 리눅스 서버)」도 오류 글이 아니라 그 기계 sh의 답(`command -v hc-lane`이 없으면 `no-hc-lane` 한 줄)으로 가린다.

## 시험

- `internal/machineos`(가짜 hc): uname이 Darwin·Linux면 그 OS·등록부에 적음·다음에는 안 물음, uname 못 띄움 + `cmd /c ver` Microsoft Windows면 Windows, 둘 다 실패·꼴 다름이면 모름·안 적음·다음에 다시, id가 바뀌면 다시 묻고 답 없으면 모름, 옛 herdr-sync 파일 읽어 넘김, 기계 목록 실패.
- `cmd/herdr-sync` `TestContractE`(gofix4): 띄우기 실패 글 넷(부재 os error 2 포함)이 모두 연결 실패, `--status`도 모름, 등록부 Windows면 건너뜀, id가 바뀌면 다시 묻고 연결 실패. `TestContractA`(otherOS)·`TestContractArgs`: Windows 기계 건너뜀.
- `tests/hclane` `TestHcLane/s20b`(Windows 기계는 `모름` 없이 0줄, 띄우기 실패 글인데 uname이 답하는 기계는 `모름`)·`s20c`·`s21a`, `cmd/omc-update` `TestAllSkipOnlyWindows`.
- `cmd/hc-fill` `TestSysMeasureNoQueue`, `cmd/hc-history` `TestBackfillWindowsSkipped`·`TestBackfillSpawnFailOnLinuxIsBad`, `cmd/hc-core-relaunch` `TestVerifyingWindowsByMachineOS`·`TestUpdateCoreOnlyMachine`.
