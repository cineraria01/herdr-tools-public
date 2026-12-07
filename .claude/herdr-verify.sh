#!/bin/bash
# herdr-tools 저장소 검증 — hc-lane land·병합기가 `bash .claude/herdr-verify.sh`로 부른다(종료 0만 통과). 저장소 간 계약이라 파일은 남기고,
# 본문은 Go(tests/repo/verify): go vet ./... · go test ./tests/repo/(gofmt·셸 문법·줄 수 예산·개인 값·비밀 꼴) → go test -race
# (Go 계약 시험 전부 — TestCotenantGuard 홀로, 그다음 조각 여럿 함께: 2026-11-23 verify-shard, 한 꾸러미 안 차례 실행이 검증 시간의
# 거의 전부였다), 단계마다 고아 검사. 인자 --cheap-only는 싼 검사까지(.claude/herdr-precheck.sh). 환경 HERDR_VERIFY_ALL·
# HERDR_VERIFY_JOBS(함께 도는 시험 바이너리 자리 수, 없으면 코어 수, 자리가 모자란 조각 뒤의 들어가는 조각을 먼저 띄운다)·
# HERDR_VERIFY_NO_LOCK=1(기계 단위 검증 잠금 — 사용자 캐시 herdr-tools/verify.lock, 무거운 단계 앞, 30분 상한 뒤 그대로 진행 — 을 안 본다)·
# HERDR_VERIFY_GATE=1(병합기가 병합 검증 자리를 받은 기계에 띄운 검증 — 레인 잠금 대신 같은 폴더의 verify-gate.lock을 쥐어 레인 검증과
# 함께 돌고, 홀로 단계는 조각 뒤로: docs/hc-lane/merger-spec-verify.md 「병합 검증 자리」의 계약)·
# HERDR_VERIFY_RAMTMP(macOS에서 조각 단계의 TMPDIR을 메모리 디스크로 — 없으면 켬·0 끔·<MB> 크기, 기계 메모리의 1/4을 넘으면 안 켬,
# 못 만들면 알림 한 줄 뒤 보통 임시 폴더로: 2026-11-24 verify-ramdisk, 디스크의 작은 쓰기가 병목이었다)·
# HERDR_VERIFY_SCOPE(조각마다 입력 지문과 이 기계의 통과 기록 — 사용자 캐시 herdr-tools/verify-pass: on은 기록과 같은 조각을 건너뜀,
# observe는 전부 돌되 건너뛸 수 있었던 조각을 알리고 모든 조각이 기록과 같을 때만 건너뜀, off는 지문 없이 전부. 없으면 손잡이 verify_scope,
# 그것도 없으면 on — 2026-11-26 ht-verify-scope-on, docs/repo/tests.md 「검증의 범위」)·HERDR_VERIFY_RETRY(실패한 홀로 단계·조각을 다른 조각이 다 끝난 뒤 혼자 한 번 다시 — 없으면 상한 3·
# 0 끔·<수> 상한, 흔들림 기록 사용자 캐시 herdr-tools/verify-flaky.log, 2026-11-24 flaky-retry, docs/repo/tests.md 「검증의 흔들림」)·HERDR_VERIFY_NO_LINT는 tests/repo/verify/main.go·
# tests/repo/secrets_test.go 머리말, 조각 표는 docs/repo/tests.md 「검증의 조각 실행」.
set -u
cd "$(dirname "$0")/.." || exit 1
command -v go >/dev/null 2>&1 || PATH=/opt/homebrew/bin:/usr/local/go/bin:/usr/local/bin:$PATH   # launchd의 짧은 PATH
export GOTOOLCHAIN=local
# 툴체인 열쇠 모드(docs/hc-lane/merger-spec-verify.md 「열쇠 모드 계약」, 2026-12-03 ht-verified-key): 환경 HERDR_VERIFY_KEY가 있으면 위에서
# 꾸린 검증 환경(PATH·GOTOOLCHAIN=local)의 판을 한 줄(빈칸 없음)로 찍고 끝 — 검증 통과 기록(refs/herdr/verified)과 착지 건너뛰기가 이 값을
# 맞춰 본다. 저장소 맨 위 파일과 이 스크립트만 있는 임시 폴더에서 불린다(git·다른 폴더를 읽지 않는다)
if [ -n "${HERDR_VERIFY_KEY-}" ]; then
  k_=$(go env GOVERSION GOOS GOARCH) || exit 1
  k_=${k_// /_}
  k_=${k_//$'\n'//}
  printf '%s\n' "$k_"
  exit 0
fi
# 추측 검증 기록(docs/hc-lane/merger-spec-verify.md): hc-lane land는 같은 트리·같은 이 스크립트 blob의 원격 기록 refs/herdr/verified/<트리>가 있을 때만
# HERDR_VERIFIED_TREE=<트리>를 넘긴다. 지금 HEAD^{tree}가 그 값이고, 추적 파일이 깨끗하고, 원격에 그 기록이 아직 있을 때만 건너뛴다
# (--cheap-only는 늘 돈다). 하나라도 아니거나 조회가 실패하면 그대로 검증한다
if [ -n "${HERDR_VERIFIED_TREE-}" ] && [ "${1-}" != --cheap-only ]; then
  vt_=$(git rev-parse -q --verify 'HEAD^{tree}' 2>/dev/null) || vt_=
  if [ "$vt_" = "$HERDR_VERIFIED_TREE" ] && vs_=$(git status --porcelain --untracked-files=no 2>/dev/null) && [ -z "$vs_" ] &&
    vr_=$(git ls-remote origin "refs/herdr/verified/$vt_" 2>/dev/null) && [ -n "$vr_" ]; then
    echo "건너뜀 검증 — 이 트리($vt_)는 이미 통과(refs/herdr/verified)"
    exit 0
  fi
  echo "HERDR_VERIFIED_TREE가 지금 트리·작업 트리·원격 기록과 맞지 않다 — 그대로 검증한다"
fi
# 부하 관문(2026-11-30 ht-verify-load-gate, docs/hc-lane/verify-load-gate.md): 무거운 검증은 이 기계의 1분 부하가 코어 수의 손잡이
# verify_load_max %(환경 HERDR_VERIFY_LOAD_MAX가 앞섬) 밑일 때 시작 — hc-lane verify-gate가 기다렸다 0으로 끝난다. 끊기면(128+신호) 검증도
# 끝, hc-lane이 없거나 옛 판(그 명령을 모름 — 종료 1)이면 그대로 진행
case ${1-} in --cheap-only | --flaky) ;; *)
  g_=$(command -v hc-lane 2>/dev/null) || g_=$HOME/.local/bin/hc-lane
  if [ -x "$g_" ]; then "$g_" verify-gate; r_=$?; [ "$r_" -lt 128 ] || exit "$r_"; fi ;;
esac
# 본문을 지은 임시 폴더는 끝날 때 지운다(옛 판은 exec로 넘겨 매번 남았다 — ht-full-audit-fix). exec 대신 자식으로 띄우고, INT·TERM·HUP을
# 받으면 그 신호를 본문에 넘겨(본문이 도는 시험 무리를 끄고 128+신호로 끝낸다) 본문이 끝날 때까지 기다린 뒤 그 종료 코드로 끝난다.
# 배경(&)으로 띄우는 것은 셸이 앞쪽 명령을 기다리는 동안에는 trap을 미루기 때문이다. 표준 입력은 그대로 물려준다(<&0 — 배경의 기본은 /dev/null)
d=$(mktemp -d "${TMPDIR:-/tmp}/herdr-verify.XXXXXX") || exit 1
trap 'rm -rf "$d"' EXIT
go build -o "$d/verify" ./tests/repo/verify || { echo "실패 검증 본문(tests/repo/verify)을 못 지음"; exit 1; }
"$d/verify" "$@" <&0 &
p_=$!
for s_ in INT TERM HUP; do trap 'kill -'"$s_"' "$p_" 2>/dev/null' "$s_"; done
wait "$p_"
while kill -0 "$p_" 2>/dev/null; do wait "$p_"; done # 신호로 wait가 먼저(128+신호) 돌아왔다 — 본문이 끝날 때까지
wait "$p_"; r_=$? # bash는 끝난 배경 자식의 종료 상태를 기억한다 — 본문의 종료 코드
exit "$r_"
