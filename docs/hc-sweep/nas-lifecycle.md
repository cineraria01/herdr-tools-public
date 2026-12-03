# hc-sweep: NAS 공용 자료 정리 (기계 쪽 보관·받은 사본 만료·NAS 보관 기한)

- 무엇: hc-sweep의 NAS 단계 셋(`cmd/hc-sweep/nas.go`·`nascatalog.go`·`nasretention.go`·`nasref.go`·`nascopy.go`, 새 상주 프로그램·새 launchd 없음).
- 왜(2026-11-29 사용자 결정): 「앞으로 공용으로쓰는 자료들은 나스 공간을 다같이 공용으로 쓰면 어떨까?」 → 「시범 말고 전체 서비스로」, 「여기에서 관리 되면 이제 각 컴퓨터에선 중복으로 가지고 있을 필요 없는 파일들도 자동 정리 되면 좋겠어」, 「나스도 그럼 너무 오래된거나 이런건 좀 자동 정리 되어야 할듯」 → 기한 승인 「qa 60일·archive 180일」.
- NAS 폴더 꼴·규칙(sha256 목록을 같이 두고, NAS에서 다시 읽어 대조한 뒤에만 기계에서 지움, 상시 마운트 안 함)은 개인 설정의 NAS 절과 공유 폴더 `README.md`가 정본이다.

## 어디서 도나 — 쓸기 잠금 밖 따로 된 실행

- B(받은 사본 만료)는 로컬·짧아 쓸기 바퀴 끝에서 그 자리에서 돈다.
- A·C는 올리기·되읽기가 길어(아래 실측) 쓸기 잠금 밖 `hc-sweep --nas`로 돈다. 쓸기 바퀴는 그날 안 끝났으면 곁의 `hc-launchd-guard --log <상태>/hc-sweep/nas.log hc-sweep-nas -- <이 hc-sweep> --nas`로 Herdr 터미널 `hc-sweep-nas`를 띄우고 기다리지 않는다 — 지킴이는 그 이름 터미널이 살아 있으면 안 띄운다(launchd의 hc-sweep 띄우기와 같은 도구, 터미널은 끝나면 지워짐).
- 지킴이가 없고 `systemd-run`이 있는 기계(리눅스 — systemd 사용자 타이머로 hc-sweep을 도는 기계)는 `systemd-run --user --unit=hc-sweep-nas --collect --quiet -p StandardOutput=append:<nas.log> -p StandardError=append:<nas.log> [--setenv=…] <이 hc-sweep> --nas`로 사용자 단위 `hc-sweep-nas.service`를 띄운다. 단위는 부른 쪽 환경을 안 물려받아 `PATH`·`HC_LANE_MACHINE`·`HERDR_TOOLS_CONFIG`·`XDG_STATE_HOME` 가운데 있는 것만 `--setenv`로 넘긴다. 같은 이름 단위가 살아 있으면 systemd가 종료 1(「Unit hc-sweep-nas.service was already loaded or has a fragment file.」, 옛 판 「… already exists.」)로 거절한다 — 지킴이의 「살아 있으면 안 띄움」과 같아 「이미 도는 중」을 찍고 연속은 건드리지 않는다(늘지도 줄지도 않음). `--collect`라 끝난(실패한 것도) 단위는 남지 않는다. 다른 까닭의 실패(사용자 관리자 버스에 못 닿음·옛 systemd가 속성을 모름 등)는 다음 바퀴에 다시 띄우되 실패로 센다 — 그 기계에서 늘 같아 조용히 영영 안 돌 수 있다(감사 atp9yiw 중간 1, 지킴이 실패는 일시적이라 안 센다).
- `hc-sweep --nas`는 NAS 잠금 `<상태>/hc-sweep/nas.lock` 하나로 겹침만 막는다(남이 쥐면 종료 75). 쓸기 잠금(`sweep.lock`)은 쥐지 않고, 쓸기 바퀴도 NAS 잠금을 기다리지 않는다.
- 왜(감사 atp9pkh 중간 3): 처음 판은 쓸기 바퀴 안에서 올렸다 — 지킴이는 `hc-sweep` 터미널이 살아 있으면 다음 쓸기를 안 띄우니, 올리는 동안 그 기계의 끝난 터미널 닫기·고아 정리·디스크 부족 알림이 모두 멈췄다.
- 실측(2026-11-29, 워커 한 대 → NAS, Tailscale·SMB, NAS가 다른 큰 이동을 받는 중): 5GB 날짜 폴더 한 개의 A 한 실행(묶기·올리기·되읽기 대조·로컬 지움)이 1394초(23.2분) — 올리기(`rclone copy`) 17.5분(5GB를 다 쓰기까지 9.6분, 약 8.7MB/s, 그 뒤 마무리 7.7분), 되읽기(`hashsum --download`) 약 5.7분(약 14.6MB/s). 50GB 상한 한 실행은 이 비례면 약 3.9시간 — 쓸기 잠금 밖이라 그동안 쓸기는 그대로 돈다. NAS가 한가하면 더 짧다.
- 손으로: `hc-sweep --nas`(그날 표식과 상관없이 한 번), 미리 보기는 `hc-sweep --dry-run`(A·C도 그 자리에서 찍기만).

## 등록부 — NAS 쪽 묶음은 이것만 (2026-11-30 사용자 결정 「등록부(카탈로그) 방식」)

- NAS에서 무엇이 한 묶음이고 언제 들어왔는지는 **올린 쪽이 적는 등록부**로만 안다. 이름 꼴(`X.sha256`·`X.files.sha256`·날짜 이름·mtime)로 추측하지 않는다 — 추측이 감사 두 번 같은 결함을 냈다(atp9pkh·atp9s5y 높음 1: 보관한 폴더 안에 원래 있던 오래된 `Y`+`Y.sha256` 짝을 묶음으로 잡아 어제 올린 자료가 지워질 뻔했다).
- 자리: `<공유 폴더>/.catalog/*.tsv`. 맨 위 `#` 머리 줄, 줄마다 `기계<TAB>안내파일<TAB>원래경로<TAB>NAS경로<TAB>크기<TAB>체크섬목록<TAB>옮긴날`.
  - NAS경로·체크섬목록은 `<공유 폴더>/…`로 시작(폴더 묶음은 NAS경로가 `/`로 끝남), 옮긴날은 `YYYY-MM-DD`.
  - NAS경로 깊이: `qa/<저장소>/<기계>/<항목>` · `archive/<기계>/<한 단계 이상>/<폴더>/` · `archive/<기계>/<파일>`(파일 묶음만) · `tools/<이름>/<판>` · `media/<항목>`보다 얕거나(예 `archive/<기계>/` 한 줄) 그 밖 자리면 칸 틀림 — 실수 한 줄이 넓은 자리를 묶지 않게(감사 atp9u0s 중간 1). 파일 묶음은 그 파일과 짝만 가리켜 넓지 않다.
  - 묶음의 파일 = 폴더면 **체크섬목록에 적힌 파일**(sha256sum 꼴 `<hex>  <폴더 기준 상대 경로>`)과 체크섬목록 자신, 파일이면 그것(`.tar`면 짝 `<NAS경로>.sha256`도)과 체크섬목록. 폴더에 옮긴날 뒤에 들어온 파일처럼 목록에 없는 것은 등록 안 된 것이라 안 지운다(감사 atp9u0s 중간 1 — 「그 아래 전부」였다).
  - 폴더 묶음의 체크섬목록이 없거나 못 읽거나 비었거나 꼴이 틀리면(`..`·절대 경로 포함) 그 묶음은 「모름」 — 그 아래 전부를 기한·할당량 모두 지키고 사건 `hc-nas-unknown`(키 `hc-nas-unknown:sum:<경로 해시>`, 묶음마다 한 번). NAS에 그 묶음 파일이 하나도 없으면 할 것 없음(알림 없음).
  - 두 묶음이 같은 파일을 가리키면(기한 넘은 폴더 안의 젊은 tar, 체크섬목록 하나를 함께 쓰는 두 묶음) 지키는 쪽이 이긴다 — 기한 안·KEEP·문서·모름인 묶음의 파일은 다른 묶음 몫으로도 안 지운다.
  - 같은 NAS경로를 여러 줄 적었으면 가장 새 옮긴날 줄의 칸을 통째로 쓴다(체크섬목록도, 같은 날이면 뒤 줄). 폴더(`/` 끝)·파일이 줄마다 다르면 칸 틀림.
- 쓰는 쪽마다 제 파일 하나(같은 파일을 둘이 안 씀), 줄은 덧붙이기만: hc-sweep A는 `.catalog/hc-sweep-<기계>.tsv`(nas.lock 안), 다른 이동 레인은 그쪽 파일(예 `nas-move.tsv`), 손으로 옮긴 것은 `manual.tsv`.
- 덧붙이는 법(`appendNAS`): 목록으로 그 파일이 있는지 보고(없으면 머리 줄부터) 받아 줄을 더해 올리고, 다시 읽어 같은지 본다. NAS가 안 닿거나 다르면 오류 — 못 읽은 것을 「없음」으로 보고 덮어쓰지 않는다.
- 지운 기록: 보관 기계만 쓰는 `.catalog/deleted.tsv`(`NAS경로<TAB>지운날<TAB>까닭`). 옮긴날 이후에 지운 NAS경로는 「없음」으로 본다(다시 올려 새로 등록한 것은 그대로 센다). 등록부 줄은 고치지 않는다.
- 등록부를 하나라도 못 읽거나 칸이 틀린 줄(`deleted.tsv` 포함)이 있으면 그 실행은 아무것도 안 지우고 사건 `hc-nas-unknown`(키 `hc-nas-unknown:catalog:<날>`). 등록부가 하나도 없으면 지울 것도 없다.

## 공통

- 원격·공유 폴더·보관 기계·저장소 이름은 개인 값이라 손잡이(`internal/knob`, 기본 `-` = 끔)이고 진짜 값은 개인 설정 손잡이 파일(`knobs.tsv`)에 둔다 — 워커에는 개인 `config`가 없고 손잡이 파일은 모든 기계에 맞춰진다. 꺼진 기계에서는 개인 설정(`herdr-tools-config` 하위 프로세스)을 읽지 않는다.
- rclone은 개인 실행기 `nas`와 같은 짧은 시간 제한(`--contimeout 10s --timeout 30s --retries 2 --low-level-retries 2`)으로 부른다(PATH, 없으면 `/opt/homebrew/bin`·`/usr/local/bin`·`/usr/bin`).
- 기계 이름(NAS 경로의 `<기계>`·보관 기계 비교)은 `HC_LANE_MACHINE`, 없으면 Tailscale 자기 이름(`tailscale status --self --json`의 DNSName 첫 마디 — hc 기계 이름을 Tailscale 이름과 같게 맞췄다). 호스트 이름은 hc 이름과 다른 기계가 있어 쓰지 않는다. 모르면 NAS 단계를 건너뛴다.
- NAS가 안 닿거나 rclone이 실패한 실행은 기계 쪽·NAS 쪽 모두 아무것도 안 지운다. 실패 연속(`<상태>/hc-sweep/nas-fail`, 디스크 쓸기의 연속 실패 알림과 같은 표식 꼴)은 실패마다 하나 늘고, **A·C가 `run()`에서 실제로 끝까지 성공했을 때만** 지운다 — 띄우기 실패(지킴이·systemd-run 둘 다 없음, systemd-run의 다른 실패)와 A·C 실패가 같은 연속에 하나씩 들고, 띄우기 성공·「이미 도는 중」·lsof를 못 봐 미룬 바퀴는 늘리지도 지우지도 않는다(지휘 결정, 감사 atpa2wj 중간 1 — 「이미 도는 중」이 지우면 리눅스에서 오래 도는 A·C의 실패가 영영 1에 머물렀다). `sweep.nas_fail_alert`번째(개인 설정, 기본 3)에 사건 `hc-nas-fail` 한 번.
  글은 「NAS 단계(<원격>:<공유>, 기계 <이름>)가 n번 잇달아 실패(…)」 — 띄우기 실패는 A·C 전이라 그때 위 규칙으로 이름을 구하고, 그래도 모르면 「, 기계 …」 조각을 뺀다(2026-11-30 ht-alert-smalls — 리눅스 워커의 띄우기 실패가 이름을 구하지 않아 「기계 이 기계」로 나갔다. 사건의 기계 칸에는 보낸 기계가 있다).
- 하루 한 번: A·C가 실패 없이 끝난 실행이 `<상태>/hc-sweep/nas-day`에 날짜를 적고, 쓸기 바퀴는 그날 더 안 띄운다. 실패하거나 lsof를 못 봐 미룬 날은 안 적어 다음 쓸기 바퀴(5분 뒤)가 다시 띄운다.
- `--dry-run`은 올릴·지울·예고할 목록과 크기만 찍는다(A는 rclone도 안 부르고, C는 목록·KEEP·등록부·예고 목록만 읽고 「등록된 묶음 n개(파일 m개, 등록 안 된 파일 k개는 안 봄)」를 찍는다).
- 한 일은 closed.log에 한 줄씩(올림·로컬 지움 개수·크기, NAS 지움 개수·크기, 할당량 지킴).

## A 기계 쪽 보관 (기계 각자, 하루 한 번)

- 대상: 손잡이 `nas_qa_repos`(저장소 폴더 이름, 쉼표)마다 홈 아래 한두 단계(`~/*/<이름>`·`~/*/*/<이름>`)에서 `.qa`가 있는 폴더의 `.qa/<YYYY-MM-DD>/` 가운데 이름 날짜가 `nas_qa_local_days`(기본 7)일 넘고 안쪽 가장 새 항목도 그만큼 넘은 것.
- 날짜 아닌 폴더(2026-11-29 사용자 「.qa 날짜 아닌 폴더도 NAS로」): `.qa/` 바로 아래 날짜 꼴이 아닌 폴더(`_archive`·`archive-lanes` 등)도 한 묶음으로, 나이는 안쪽 가장 새 항목만(`nas_qa_local_days`일), NAS 자리는 `archive/<기계>/<저장소>/.qa/<폴더 이름>.tar`(+ `.tar.sha256`·`.files.sha256`), 안내는 같은 `NAS-ARCHIVE.tsv`. `.qa/` 바로 아래 낱개 파일(`NAS-ARCHIVE.tsv` 등)·링크·점으로 시작하는 숨은 폴더(`.omc` 같은 도구 상태 — 증거가 아니다, 2026-11-29 실측에서 한 저장소의 `.qa/.omc`가 후보에 잡혔다)는 건드리지 않는다.
- 레인 작업 트리(2026-12-03 ht-wt-qa-archive — 사용자 「거두기 전 NAS 보관을 도구에 (추천)」, 지우기 전 보관 archive-before-delete): 거두기 판정이 「보관 뒤 거둘 것」인 작업 트리([작업 트리 거두기](wt-reap.md) — 주인 없음·HEAD가 원격에 듦·변경이 `.qa/` 아래 추적 안 하는 폴더뿐)의 `.qa/` 바로 아래 폴더도 같은 길로 옮긴다. 거두기 손잡이 `sweep_wt_reap`이 `on`일 때만(`watch`·`--dry-run`은 아무것도 안 옮긴다 — 미리보기는 거두기 줄 「보관 뒤 거둘 것(봄)」), 판정에 모름이 하나라도 있으면 작업 트리는 하나도 안 옮긴다.
  - 묶음 이름 `<폴더>-<작업 트리 이름>`: 날짜 폴더는 `qa/<저장소>/<기계>/<날짜>-<이름>.tar`, 날짜 아닌 폴더는 `archive/<기계>/<저장소>/.qa/<폴더>-<이름>.tar` — 메인 폴더의 같은 날짜 묶음과 부딪히지 않고, 등록부 NAS경로 깊이 규칙 그대로다(C가 읽는다 — 시험 `TestWtQAArchiveThenReap`이 `parseCatalog`로 본다).
  - 나이는 메인 폴더의 `nas_qa_local_days`가 아니라 거두기 나이 `sweep_wt_reap_age`(분, 안쪽 가장 새 항목 — 이름 날짜는 안 봄): 레인이 끝났으니 더 기다릴 까닭이 없다.
  - 안내 줄은 곧 사라질 작업 트리가 아니라 그 저장소 메인 폴더 `.qa/NAS-ARCHIVE.tsv`(없으면 머리 주석과 함께 만든다 — `.qa`가 그 저장소 무시 목록에 없으면 메인 체크아웃에 추적 안 된 파일이 생기니 `.qa/`는 무시해 둔다), 원래경로는 작업 트리 안 경로. 다 옮겨 작업 트리 `.qa`가 비면 지우고(맨 위 폴더 mtime은 그대로 — 거두기 나이가 새로 시작하지 않게) 다음 쓸기 바퀴 거두기가 거둔다.
  - 문서 참조 지킴(C)은 `.qa/<이름>`과 묶음 이름의 앞머리를 견주므로, 문서가 `.qa/<날짜>/…`를 가리켜도 `<날짜>-<작업 트리 이름>` 묶음은 지키지 않는다(지킬 것은 `KEEP.txt`에 `qa/<저장소>/*/<날짜>-*`).
- 건너뜀: `nas_archive_skip`의 저장소(손으로 옮기는 중인 저장소 — 끝나면 지휘가 값을 지운다), 메인 폴더 길에서는 작업 트리(`.git`이 파일 — 작업 트리는 위 거두기 판정 길로만), lsof로 어느 프로세스가 연 것. lsof가 실패하면 하나도 안 하고 그날 표식 없이 다음에 다시(실패로 세지는 않는다).
- 순서: 옛 이름부터 → `<이름>.tar`(Go archive/tar, 압축 없음, 안의 이름 `<이름>/…`)·`<이름>.files.sha256`(파일별, 폴더 기준 상대 경로)·`<이름>.tar.sha256`(sha256sum 꼴) → `rclone copy --ignore-existing`로 NAS 자리 → `rclone hashsum sha256 --download`로 NAS에서 다시 읽어 tar sha256 대조 → 맞을 때만 제 등록부 `.catalog/hc-sweep-<기계>.tsv`에 한 줄(NAS경로는 tar, 체크섬목록은 `.files.sha256`, 옮긴날 오늘)을 덧붙여 다시 읽어 확인 → `.qa/NAS-ARCHIVE.tsv`에 한 줄 → 로컬 폴더를 지움. 등록부에 못 적으면 NAS 실패로 보고 로컬을 안 지운다(등록 안 된 NAS 사본은 C가 영영 안 지우니 안전한 쪽).
- NAS에 같은 이름이 이미 있으면 체크섬이 같을 때만 로컬을 지우고(앞 실행이 올리고 못 지운 꼴 — 등록부 줄도 다시 적음), 다르면 덮지도 지우지도 않고 사건 `hc-nas-verify`(막힘) — 그 후보만 건너뛰고 다음 후보는 이어 간다. 올린 뒤 되읽기가 틀리면 `hc-nas-verify`와 함께 그 실행을 멈춘다(전송·NAS가 의심스럽다).
- 한 실행 상한 `nas_archive_max_gb`(기본 50) — 넘으면 나머지는 다음 날(첫 폴더는 넘어도 올린다 — 큰 폴더가 영영 안 가지 않게).
- 묶는 임시 자리는 `<상태>/hc-sweep/nas-tmp`(NAS 잠금 안 — 끊긴 실행의 찌꺼기는 다음 실행이 비운다).
- `NAS-ARCHIVE.tsv`: 줄마다 `원래경로<TAB>NAS경로<TAB>크기바이트<TAB>체크섬목록 NAS경로<TAB>옮긴날`, 맨 위 「# 되살리기: rclone copy <원격>:<공유 폴더>/<NAS경로> <폴더> 뒤 sha256sum -c 로 대조하고 tar -xf」.

## B 받은 사본 만료 (기계 각자, 쓸기 바퀴마다)

- NAS에서 받아 쓰는 사본은 `~/.cache/<nas_share>/`에 둔다(맥·리눅스 같음). 쓰는 쪽은 쓸 때 `touch` 한다.
- 그 아래 mtime이 `nas_copy_days`(기본 14)일 넘은 파일과, 훑을 때 오래된 폴더 가운데 빈 것을 지운다. 받아 오는 도우미는 없다(받아 쓰는 자료가 생기면 그때).

## C NAS 보관 기한 (손잡이 `nas_retention_host`인 한 기계만, 하루 한 번)

- 목록은 `rclone lsjson -R --exclude '/#recycle/**'` 한 번(공유 폴더 기준 경로·크기), 그다음 등록부(위)를 읽어 **등록된 묶음만** 본다. 나이는 등록부의 옮긴날로만 센다(파일 mtime·이름 날짜는 안 본다).
  - `qa/` 묶음: 옮긴날이 `nas_qa_days`(기본 60)일 넘은 것.
  - `archive/` 묶음: `nas_archive_days`(기본 180)일 넘은 것.
  - `tools/<이름>/`: 등록된 판(`tools/<이름>/<판>…` 묶음)을 판마다 가장 새 옮긴날 순으로 `nas_tools_keep`(기본 3)판만 남긴다.
  - `media/`·그 밖: 자동으로 안 지운다.
  - **등록부에 없는 것은 어떤 모양이든 안 지운다** — 끊긴 올리기 찌꺼기(`*.part`·rclone의 `<이름>.<해시>.partial`)도 사람이 정리한다.
  - 등록부·KEEP.txt·README.md·`.retention/`은 어느 묶음에 들어도 안 지운다. 지키는 묶음(기한 안·KEEP·문서 참조)과 겹치는 파일도 안 지운다.
- 지키기 — `KEEP.txt`: 줄마다 공유 폴더 기준 경로나 glob(`#` 주석, `*`는 경로 조각 하나 — 예 `qa/<저장소>/*/<날짜>*`). 묶음 경로(끝 `/` 없이)나 그 파일 가운데 하나라도 걸리면(그 위 폴더 포함) 묶음째 지킨다. 파일이 없거나 못 읽거나 무늬가 틀리면 아무것도 안 지우고 사건 `hc-nas-unknown`(모름은 지켜도 됨이 아니다).
- 지키기 — 문서 참조(2026-11-29 지휘 합의): 묶음이 `qa/<저장소>/<기계>/<이름>(.tar)`이나 `archive/<기계>/<저장소>/.qa/<이름>(.tar)`이고 저장소 문서(PRD·감사·이슈 등)가 `.qa/<이름>/…`를 근거로 가리키면 지우지 않는다(할당량 지킴에서도). 보관 기계의 개인 설정 `sweep.nas_ref_repo`(「<저장소> <클론 경로>」 쌍을 빈칸으로, `~`는 집)의 클론에서 `git fetch` 뒤 `git grep -h -o -E '\.qa/[A-Za-z0-9_.-]+' origin/<기본 브랜치>`(기본 브랜치는 `gitx.DefaultBase`) 한 번으로 가리키는 이름을 모은다 — 모은 이름이 묶음 이름으로 시작하면 가리킴(「.qa/_archive.」처럼 뒤에 글자가 붙어도 지키는 쪽). 설정이 없는 저장소·fetch·grep 실패는 그 저장소 묶음을 하나도 안 지우고 사건 `hc-nas-unknown` 한 번(키 저장소·날). 예고 글에 「문서가 가리켜 지킴 N묶음」.
- 예고 두 단계: D일에 기한 넘은 파일을 `.retention/pending-<D>.txt`로 쓰고 사건 `hc-nas-expire`(중간, 개수·크기·앞 다섯). 다음 날 이후 실행이 **오늘 전 가장 최근 예고에 있었고 지금도 기한 넘었고 지키지 않는 것만** `rclone delete --files-from-raw`로 지운다(NAS 휴지통 — 30일 되살릴 수 있음). 빈 목록으로는 delete를 부르지 않는다(거르개 없는 delete는 전부를 지운다). 파일을 모두 지운 묶음은 `deleted.tsv`에 한 줄(까닭 「기한 qa 60일」·「기한 archive 180일」·「tools 최근 3판 밖」).
- 할당량 지킴: 목록 크기 합(이번에 지운 것 뺌)이 `nas_quota_gb`(기본 2048, DSM 값이라 GiB로 셈)의 `nas_quota_pct`(기본 85)%를 넘으면 지키지 않는(KEEP·문서 참조) **등록된** qa 묶음을 옮긴날 오래된 것부터 80% 아래까지 예고 없이 지우고 사건 `hc-nas-quota`(중간, 지운 묶음), `deleted.tsv`에 까닭 「할당량」. media·archive·등록 안 된 것은 할당량 때문에 안 지운다 — 그래도 넘으면 `hc-nas-quota`(막힘)만. 크기 합에 NAS 휴지통은 안 든다.

## 손잡이 (`hc-fill knob ls`, 기본값은 사용자 결정)

| 손잡이 | 기본 | 뜻 |
|---|---|---|
| `nas_remote` · `nas_share` | `-` | rclone 원격 이름·공유 폴더(둘 다 있어야 A·C가 돈다, `nas_share`만으로도 B는 돈다) |
| `nas_qa_repos` · `nas_archive_skip` | `-` | A가 볼 저장소·뺄 저장소 |
| `nas_qa_local_days` · `nas_archive_max_gb` | 7 · 50 | A의 나이·한 실행 상한 |
| `nas_copy_days` | 14 | B의 나이 |
| `nas_retention_host` | `-` | C를 돌리는 기계 |
| `nas_qa_days` · `nas_archive_days` · `nas_tools_keep` | 60 · 180 · 3 | C의 기한(옮긴날 기준) |
| `nas_quota_gb` · `nas_quota_pct` | 2048 · 85 | 할당량 지킴 |

- 개인 설정 `config`: `sweep.nas_fail_alert`(기본 3, 0이면 끔) · `sweep.nas_ref_repo`(보관 기계만).

## 켜기

- 새 판이 모든 기계에 깔린 뒤(옛 판 `herdr-tools-config knobs-lint`는 새 손잡이 이름을 모른다) 개인 설정 손잡이 파일에 한꺼번에 넣는다: `nas_remote`·`nas_share`(원격·공유 폴더), `nas_qa_repos`(보관할 저장소), `nas_archive_skip`(손으로 옮기는 중인 저장소 — `nas_qa_repos`에 넣는 저장소가 다른 레인이 옮기는 중이면 꼭 같이), `nas_retention_host`(보관 기계 하나).
- 보관 기계의 개인 설정 `config`에 `sweep.nas_ref_repo <저장소> <클론 경로> …`(문서가 `.qa`를 가리키는 저장소마다 — 없으면 그 저장소 묶음은 하나도 안 지우고 알림).
- 손으로·다른 레인이 옮긴 자료를 C가 기한대로 지우게 하려면 그쪽이 제 등록부(`.catalog/<이름>.tsv`)에 줄을 적는다 — 적지 않은 자료는 영영 자동으로 안 지워진다.
- A·C는 곁에 `hc-launchd-guard`가 있는 기계(launchd 지킴이로 hc-sweep을 도는 맥) 또는 systemd 사용자 단위를 띄울 수 있는 기계(`systemd-run`이 있는 리눅스)에서만 저절로 돈다 — 둘 다 없으면 쓸기 바퀴가 「hc-launchd-guard·systemd-run이 곁에 없음」을 찍고 실패로 세어 `sweep.nas_fail_alert`번째에 `hc-nas-fail` 한 번(감사 atp9s5y 낮음 3 — 켜 두고 영영 안 돌아도 알림이 없었다) — 그런 기계는 켜지 않거나 손으로 `hc-sweep --nas`.
- 켠 뒤 그 기계에서 `hc-sweep --dry-run`으로 올릴·예고할 목록과 등록된 묶음 수를 본다.

## 되돌리기

- 멈추기: 손잡이 `nas_remote`를 지우거나 `-`로(A·C 끔), `nas_share`도 지우면 B도 끔. 한 단계만: `nas_qa_repos`를 `-`로(A), `nas_retention_host`를 `-`로(C). 도는 실행은 터미널 `hc-sweep-nas`.
- 리눅스는 `systemctl --user stop hc-sweep-nas`(도는 사용자 단위를 멈춘다).
- 로컬로 되살리기: `.qa/NAS-ARCHIVE.tsv`의 머리 주석대로 받아 `sha256sum -c`(맥 `shasum -a 256 -c`)로 대조하고 `tar -xf`.
- NAS에서 지운 것: DSM 휴지통에서 30일 안에 되살린다. 지운 목록은 `.catalog/deleted.tsv`·closed.log·`.retention/pending-*.txt`. 되살린 묶음을 다시 기한에 넣으려면 등록부에 새 옮긴날로 한 줄 더 적는다.

## 시험

- `cmd/hc-sweep/nas_test.go`(가짜 rclone·lsof·git·hc-lane·지킴이 runner 대역): 보관 정상·되살리기·제 등록부에 한 줄(C가 읽는 꼴) · 날짜 아닌 폴더 보관·7일 안 된 것·낱개 파일·숨은 폴더 안 건드림 · 대조 불일치는 안 지움(올린 뒤 틀림은 멈춤, 이미 있던 다른 체크섬은 그것만 건너뜀) · NAS 안 닿으면 안 지움 · 7일 안·안쪽 새것·열린 것·작업 트리·skip 건너뜀 · lsof 실패면 그날 표식 없이 다음에 다시 · dry-run·상한 · 사본 만료 · 쓸기 바퀴는 지킴이로 `--nas`만 띄움(그날 끝났으면 안 띄움, 지킴이가 있으면 systemd-run 안 부름, 둘 다 없으면 실패로 세어 알림) · 리눅스는 systemd-run 사용자 단위(인자·환경 넘김, 「이미 있음」 거절 두 글은 연속 그대로·그날 표식 없음, 다른 실패는 세어 세 번째에 알림) · 실패 연속은 run() 성공에서만 지움(띄움→이미 도는 중→run() 실패 세 번이면 알림 한 번, 이미 도는 중·lsof 미룸은 그대로, `TestNasStreakRunOnly`) · 보관 기계가 아니면 C 안 함·실패면 그날 표식 없음.
- `cmd/hc-sweep/wtqa_test.go`(임시 저장소·임시 bare 원격·가짜 rclone·임시 NAS 폴더): 작업 트리 `.qa` 보관 — 판정 셋째 갈래(`TestWtQAJudge`), 보관→등록부·메인 `NAS-ARCHIVE.tsv`→로컬 지움→다음 바퀴 거둠(`TestWtQAArchiveThenReap`), watch·dry-run·off는 안 옮김(`TestWtQAWatchDryNoMove`), 같은 이름 다른 체크섬은 덮지 않고 `hc-nas-verify`(`TestWtQAMismatchKeeps`), 끊긴 실행은 같은 체크섬을 보고 지움(`TestWtQAInterruptedResumes`).
- `cmd/hc-sweep/nasretention_test.go`: 예고 두 단계(옮긴날 기준·mtime 무시, 그사이 KEEP에 오르면 안 지움, 지운 묶음은 deleted.tsv, 사흘째 그대로) · 등록 안 된 것은 안 지움(감사 재현 둘·`.part`·`.partial`) · 등록부 칸 틀림·못 읽음·deleted.tsv 틀림 = 안 지움 · deleted.tsv의 지운날과 옮긴날 · 쓰는 쪽 파일 나뉨·NAS 안 닿으면 안 씀 · KEEP 묶음째(tar 셋·폴더·체크섬목록) · KEEP 없음·틀림·NAS 안 닿음 · 할당량 지킴(등록된 qa만, 옮긴날 오래된 것부터, KEEP·문서 참조 지킴, 등록 안 된 것 안 지움, 그래도 넘음 알림) · `--nas` 잠금을 남이 쥐면 75.
- `cmd/hc-sweep/nasaudit_test.go`(감사 atp9u0s): 폴더에 나중에 든 파일은 안 지움·체크섬목록 없음·빔·꼴 틀림·`..`·절대 경로면 통째 지키고 같은 키로 알림 · 너무 얕은·모르는 자리 줄은 칸 틀림 · 겹친 파일은 지키는 쪽이 이김(폴더 안 젊은 tar·함께 쓰는 체크섬목록) · 같은 경로 여러 줄은 가장 새 줄 통째·폴더/파일 섞임은 칸 틀림 · `--dry-run`은 파일·예고·지운 기록·알림 그대로에 「지울 것」 줄만. 규칙마다 꺼 보면 이 시험이 실패한다(변이 확인).
- `cmd/hc-sweep/nasref_test.go`: 문서 참조 걸림·설정 없음·fetch 실패·설정 못 읽음 · archive .qa 묶음 문서 참조.
- `tests/util/hcsweepnas_test.go`(바이너리, 진짜 `hc-launchd-guard`): 손잡이 파일 → 쓸기 바퀴가 rclone 없이 지킴이로 `hc run … --name hc-sweep-nas … hc-sweep --nas`, dry-run은 그 자리에서, `--nas`는 NAS 안 닿음 세 번째에 `hc-nas-fail` 한 번.
