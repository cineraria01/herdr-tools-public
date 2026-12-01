package main

// 넘기기 시험의 가짜 받는 기계(control_test.go에서 떼어 냄 — 줄 수 예산)

import (
	"os"
	"testing"
)

// 입력(-i)은 진짜 hc(0.1.22 실측)처럼 8MB까지만 받고 넘으면 그 오류 글·종료 6. FAKE_XLOG가 있으면 exec마다 「in=<0|1> <받은 바이트>」 한 줄
const ctlFakeHC = `#!/bin/sh
case "$1" in
machine) [ -n "${FAKE_MLS_FAIL-}" ] && exit 1; printf '%s\n' "$FAKE_MLS"; exit 0;;
ls) [ -n "${FAKE_LS_FAIL-}" ] && exit 1; printf '%s\n' "$FAKE_LS"; exit 0;;
exec) [ -n "${FAKE_EXEC_FAIL-}" ] && exit 1;;
*) exit 2;;
esac
in=0; n=0
while [ "$1" != -- ]; do [ "$1" = -i ] && in=1; shift; done; shift
if [ $in = 1 ]; then
  f=$(mktemp) || exit 1; cat >"$f"; n=$(wc -c <"$f" | tr -d ' ')
  if [ "$n" -gt 8388608 ]; then rm -f "$f"; echo '{"error":{"kind":"invalid_params","message":"at most 8 MB piped in"}}' >&2; exit 6; fi
  exec <"$f"; rm -f "$f"
fi
[ -z "${FAKE_XLOG-}" ] || echo "in=$in $n" >>"$FAKE_XLOG"
case "$in${FAKE_MODE-}" in
1corrupt) tr a b | HOME="$FAKE_HOME" "$@";;
1cut) head -c 64 | HOME="$FAKE_HOME" "$@" >/dev/null 2>&1; exit 255;;
*) HOME="$FAKE_HOME" exec "$@";;
esac
`

// ctlPeerBin: 폴더 dir에 가짜 hc-fill — --version handoff에 proto를 찍는다. 빈 값이면 옛 판: --version은 둘째 인자를 버리고 판 줄만, 그 밖
// 명령(control …)은 클라이언트 모드 판처럼 보낸 기계로 되넘겨 새 판 답(ctlProto)을 돌려준다(감사 atpc7w1 중간 1 — 그 답에 속지 않아야 한다).
// 받는 기계 sh는 PATH 앞에 ~/.local/bin을 두니(ctlPeerSh) 받는 집 ~/.local/bin에 두면 그 기계만 다른 판
func ctlPeerBin(t *testing.T, dir, proto string) {
	t.Helper()
	s := "#!/bin/sh\n[ \"$*\" = '--version handoff' ] && [ -n '" + proto + "' ] && { echo '" + proto + "'; exit 0; }\n" +
		"[ \"$1\" = --version ] && { echo 'hc-fill (Go 옛판)'; exit 0; }\n[ \"$1\" = control ] && { echo '" + ctlProto + "'; exit 0; }\n" +
		"echo '사용법: hc-fill …' >&2\nexit 2\n"
	ctlWrite(t, dir+"/hc-fill", s)
	if err := os.Chmod(dir+"/hc-fill", 0o755); err != nil {
		t.Fatal(err)
	}
}
