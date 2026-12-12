# hc-sweep: 디스크 쓸기

- **디스크 쓸기**(`cmd/hc-sweep/disk.go`, 터미널·고아 쓸기와 따로 돈다): `$TMPDIR`(launchd에 없으면 `getconf DARWIN_USER_TEMP_DIR`) 바로 아래 내 폴더 `go-build*`·`Test*` 가운데 안쪽 모든 항목이 `sweep.tmp_hours`시간(기본 3) 넘게 안 바뀌었고 lsof로 아무 프로세스도 열지 않은 것만 지우고 closed.log에 「임시 찌꺼기 지움」 한 줄(개수·크기).
  lsof(`cmd/hc-sweep/lsof.go`)는 한 번에 묻고 `-b`(마운트 지점·파일의 stat·readlink 같은 멈출 수 있는 커널 호출을 피함 — 응답 없는 네트워크·디스크 이미지 볼륨에 묶이지 않게)와 `-u <내 uid>`(root가 아니면 남의 프로세스 파일은 어차피 못 보고, 후보도 내 폴더뿐)로 좁힌다(2026-11-24 지휘 기계에서 lsof가 3분 넘어 바퀴마다 건너뛰었다).
  출력은 `-F fn`으로 f 줄까지 요청한다 — 출력 검사가 레코드마다 f·n 줄을 보는데, macOS lsof는 `-F n`에도 f 줄을 내지만 리눅스 lsof는 n 줄만 내 리눅스 기계에서 바퀴마다 「lsof 실패 — 건너뜀」이었다(2026-11-28 ht-sweep-lsof-linux).
  출력이 온전하다고 보는 것은 lsof를 부른 이 프로세스의 레코드에 경로 줄(`n/…`, 적어도 cwd)이 있을 때뿐이다 — `pipe`·`type=STREAM`·`[eventpoll]` 같은 경로 아닌 n 줄만으로는 모름(2026-12-12 ht-audit-fix-1212, 리눅스 lsof 4.95 실측: 부른 프로세스는 `fcwd`·`frtd`·`ftxt`마다 `n/<절대 경로>`를 낸다).
  lsof가 실패하거나 상한을 넘기면 하나도 안 지운다(모름은 쥔 프로세스 없음이 아니다). 상한은 `sweep.lsof_secs`초(기본 60, 양수가 아니면 그렇다고 찍고 60) — 프로세스가 많아 lsof가 느린 기계는 이 값을 올린다(2026-11-25 지휘 기계에서 `-b`로 좁힌 뒤에도 2분을 넘겼다).
  후보만 묻는 꼴(`+D <후보>`)은 쓰지 않는다(2026-11-25 ht-sweep-lsof 실측): `-b`와 함께 못 쓰고(lsof 사용 오류), 후보만·cwd만 물어도 전체를 묻는 것과 걸린 시간이 같다 — lsof는 이름을 주어도 내 프로세스의 모든 fd를 커널에 묻고 그 뒤에 맞추므로 비용은 출력이 아니라 열거에 있다. `--dry-run`은 「후보 n개 lsof x초」를, 실패는 걸린 시간과 상한을 찍는다 — 느린 기계에서 값을 정할 근거.
  건너뜀이 `sweep.tmp_skip_alert`바퀴(기본 3, 0이면 끔) 잇달면 `hc-lane report 중간 --name hc-sweep-tmp-skip` 사건 한 번 — 그 기계의 임시 폴더 정리가 꺼진 셈이라는 것을 지휘가 알게, 판단(lsof 손보기·손으로 지우기)은 지휘가 한다.
  표식 `<상태>/hc-sweep/tmp-skip`(횟수·처음 시각·보냄)으로 되풀이하지 않고, 키 `hc-sweep-tmp-skip:<처음 시각>`이라 보내다 끊겨 다시 보내도 한 건, lsof가 되면 표식을 지워 새로 센다.
  hc가 띄운 작업의 임시 파일은 이름이 아니라 자리로 지운다 — 작업별 임시 폴더(docs/hc-sweep/job-tmp.md), 이 이름 꼴 쓸기는 hc가 띄우지 않은 세션 몫이다(꼴을 더하지 않는다).
  **SSD 낮음**(2026-11-30 ht-auto-handle, [자동 처리](../ops/auto-handle.md)): 문턱은 손잡이 `web_ssd_crit_pct`·`web_ssd_crit_gb`·`web_ssd_warn_pct`(기본 10%·25GB·15% — 웹 상황판·`attention[]`과 같은 값·같은 판정 `opsstate.SSDLevel`, 원격 참조로 모든 기계가 읽는다). 전에는 `sweep.disk_free_gb` 10GB 하나라 화면 문턱과 따로 놀았다.
  옛 키 `sweep.disk_free_gb`는 이제 0(또는 숫자 아님)만 먹는다 — 그 기계의 SSD 정리·알림 끔. 다른 값은 문턱이 아니다.
  주의·위험이면 있는 정리만 차례로 한다(새로 지우는 종류는 없다): ① 아래 오래 안 쓴 Go 빌드 캐시 → (풀렸으면 멈춤) ② 밀린 임시 폴더 한 번 치우기(`--tmp-backlog 24`의 그 함수 — lsof·지운 이름 기록·운영체제 것 빼기 그대로)를 사람이 dry-run으로 보고 정해 둔 종류(설정 `sweep.tmp_backlog_only`, 쉼표 — 없으면 건너뜀, 레인 안에서는 dry-run만)만
  → ③ NAS 손잡이(`nas_remote`·`nas_share`·`nas_qa_repos`)가 켜진 기계면 [NAS](nas-lifecycle.md) A·C를 그날 표식과 상관없이 한 번 띄움(이번 낮음에 한 번 — 표식 `<상태>/hc-sweep/disk-low-nas`, 낮지 않으면 지움).
  한 일은 `<상태>/hc-sweep/disk-act` 한 줄 `<초> <auto|done|human> <글>`(NAS를 띄웠으면 auto · 지운 것이 있으면 done · 정리 뒤에도 위험이면 human · 아무것도 못 했으면 지난 줄 그대로, 처음이면 「더 지울 것 없음」 done) — 대기열 기계의 기계 수치 조각이 2분마다 읽어 상황판 처리 상태로 보인다. 낮지 않으면 지운다. `--dry-run`은 「SSD 판정: …」·할 것·「SSD 처리 (할 것)」을 찍기만.
  정리 뒤에도 **위험**이면 `hc-lane report 중간 --name hc-disk-low` 사건 한 번(볼륨 사용률·문턱·「자동 정리 뒤에도 낮음, 사람이 정한다」와 임시 폴더·`~/Library/Caches/go-build`·`~/.cache/go-build`·작업 임시 폴더 뿌리 크기 함께, 그 바퀴에 지운 Go 캐시 개수·크기를 글에 붙인다.
  watch 줄 끝 괄호에 기계 이름), 낮지 않게(주의도 아니게) 되면 다시 알릴 수 있게 된다 — 위험과 주의 사이가 되풀이 막이(옛 「문턱의 1.5배」 자리).
  표식 `<상태>/hc-sweep/disk-low`를 「대기」로 먼저 쓰고 `--key hc-disk-low:<표식 시각>`으로 보낸 뒤 「보냄」으로 바꾼다 — 보내다 끊기거나 실패하면 다음 바퀴가 같은 키로 다시(hc-lane이 같은 키는 한 번만 적는다).
  검증이 ENOSPC로 멈췄다(2026-11-21 워커 맥 여유 1GB).
  lsof는 launchd PATH에 없는 /usr/sbin에서도 찾는다.
  **오래 안 쓴 Go 빌드 캐시**: SSD가 낮으면(위 판정) 그 기계의 Go 캐시 자리 셋 — `GOCACHE`, `~/.cache/go-build`(병합기 기본), `~/Library/Caches/go-build`(macOS 기본) — 의 `<두 자리 16진>/` 아래 항목 가운데 mtime이 `sweep.gocache_hours`시간(기본 6, 0이면 끔) 넘은 것만 지운다(없는 자리는 조용히 넘어가고 같은 곳은 한 번).
  go는 쓰는 항목의 mtime을 1시간마다 새로 하니 go가 돌아도 지운다 — Go 자체 정리(5일 안 쓴 항목)와 같은 꼴이고, 캐시 통째 비우기(`go clean -cache`)는 하지 않는다(도는 빌드가 깨진다).
  한 일은 closed.log 「Go 캐시 줄임(N시간 넘게 안 씀)」에 자리·개수·크기·남은 여유, 남은 정리까지 한 뒤에도 위험이면 위 알림.
  **하루 정리**: 여유와 상관없이(`sweep.disk_free_gb 0`으로 알림을 꺼도) 같은 자리에서 `sweep.gocache_idle_hours`시간(기본 24, 0이면 끔) 넘게 안 쓴 항목을 지운다 — 2026-11-29 사용자 「Go 캐시 하루 넘은 것 상시 정리 (추천)」(10대 Go 캐시 326GB가 여유가 넉넉한 동안 쌓였고, 그중 24시간 넘게 안 쓴 것 101GB).
  캐시를 통째로 훑으니(파일 수백만) 하루 한 번 — 표식 `<상태>/hc-sweep/gocache-daily`(마지막으로 훑은 RFC3339 시각)가 없거나·깨졌거나·하루 넘었을 때만 훑는다. 여유 문턱 갈래는 지금처럼 바퀴마다.
  둘 다 해당하는 바퀴는 짧은 나이로 한 번 훑고(짧은 나이가 긴 쪽 몫도 덮으니 하루 표식도 쓴다), closed.log는 하루 정리 나이로 지웠으면 「Go 캐시 줄임(하루 정리, N시간 넘게 안 씀)」. `--dry-run`은 찍기만 하고 표식도 안 쓴다.
  `--only-under`(시험용)가 있으면 그 아래 캐시 자리만 훑는다 — 시험은 `GOCACHE`를 진짜 캐시로 물려받는다.
  (2026-11-26 mini-m4 `~/.cache/go-build` 48GB·여유 8.2GB — 저장소 검증·추측·워커 착지로 하루 40GB 넘게 늘었다. 그전 용량 상한 방식 `sweep.gocache_gb`는 go가 돌면 건너뛰어 일하는 워커에서는 돌지 않았고, `GOCACHE`가 없으면 `~/Library/Caches/go-build`를 「옛 자리」로 통째 비웠다 — 둘 다 걷었다.)
  NAS로 옮겨 기계의 중복 자료(`.qa` 날짜 폴더·받은 사본)를 줄이는 쓸기는 [NAS 공용 자료 정리](nas-lifecycle.md).
  시험 `tests/util/hcsweepdisk_test.go`(열린 경로는 가짜 lsof — 진짜 lsof 속도에 기대지 않는다, SSD 문턱은 설정 폴더 `knobs.tsv`로 — 진짜 디스크 여유에 기대지 않는다)·`tests/util/hcsweepssdlow_test.go`(SSD 낮음 세 정리 차례·NAS 꺼짐·정리 뒤 알림 한 번·문턱 위·끔)·`cmd/hc-sweep/lsofbound_test.go`.
