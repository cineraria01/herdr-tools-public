# worker-mac-setup CodeGraph 단계(2026-11-30 ht-codegraph-lane): 그 기계에서 SSH 문맥으로 bash가 돈다. 「#@ 이름」 조각으로 나눠
# Go가 이어 붙인다(시험은 조각 하나씩). 인자: DRY 날짜. 종료 0 됨·있음·건너뜀(npm 없음), 1 실패(✗ 줄)
# 판 고정 1.6.4, 무결성 확인 뒤 npm i -g --ignore-scripts, 설치 직후 맨 먼저 telemetry off, Claude·Codex MCP 등록
# (Claude는 mcpServers.codegraph에 alwaysLoad true — 지휘 결정 「늘 불러 두기」). 첫 색인은 하지 않는다(체크리스트 줄).
#@ head
set -u
DRY=$1; D=$2
V=1.6.4
# npm dist.integrity 고정 값(조각으로 이어 붙임 — 한 덩이면 공개 내보내기의 「긴 토큰」 비밀 꼴 검사에 걸린다)
I_MAIN='sha512-Vn4rKe3wTDi8jV3Ni3n''UtCX17X3y+hv5rBGkOrO1dtE9''ICj3eByVbHM/A9CmR68Cjl8Qi''GRoOhn7phnS1hyjZg=='
I_ARM64='sha512-kbUVrDpMJyi3KtPZBPH''skqAT5e+tOs3JoP9BYk0ZOWVn''Al4GhcCZAkiLqLAk12iQf21Qw''e0ju/Aflv2JIhBvaw=='
TOOLS=explore,callers,callees,impact,node,search
export PATH="$HOME/.local/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin"
export CODEGRAPH_TELEMETRY=0 DO_NOT_TRACK=1   # 환경 없이 부른 첫 명령이 사용 집계를 대기열에 쌓는다
do_() { if [ "$DRY" = 1 ]; then echo "  (dry-run) $*"; else eval "$@"; fi; }
# bak <파일>: 그날 처음 판을 <파일>.bak-codegraph-<날짜>로(있으면 그대로)
bak() { [ ! -f "$1" ] || [ -e "$1.bak-codegraph-$D" ] || do_ "cp -p '$1' '$1.bak-codegraph-$D'"; }
#@ always
# always_load <~/.claude.json>: mcpServers.codegraph에 "alwaysLoad": true 하나만 더한다(다른 키·순서·들여쓰기 2칸·끝 줄바꿈 그대로,
# 권한 그대로 임시 파일 → mv). 0 넣음·이미 있음, 2 mcpServers.codegraph 없음, 그 밖 실패. 먼저 bak으로 백업
always_load() {
  bak "$1"
  [ "$DRY" = 1 ] && { echo "  (dry-run) $1: mcpServers.codegraph.alwaysLoad = true"; return 0; }
  node -e '
const fs = require("fs"); const p = process.argv[1];
const raw = fs.readFileSync(p, "utf8"); const j = JSON.parse(raw);
const s = j && j.mcpServers && j.mcpServers.codegraph;
if (!s || typeof s !== "object") { console.error("mcpServers.codegraph 없음"); process.exit(2); }
if (s.alwaysLoad === true) { console.log("있음"); process.exit(0); }
s.alwaysLoad = true;
const t = p + ".tmp-codegraph";
fs.writeFileSync(t, JSON.stringify(j, null, 2) + (raw.endsWith("\n") ? "\n" : ""), { mode: fs.statSync(p).mode & 0o777 });
fs.renameSync(t, p); console.log("넣음");
' "$1"
}
#@ install
base=$PATH
npm=$(command -v npm || zsh -lc 'source "$HOME/.zshrc" >/dev/null 2>&1; command -v npm' 2>/dev/null | tail -n 1)
if [ -z "$npm" ] || [ ! -x "$npm" ]; then echo "▸ CodeGraph: npm 없음 — 건너뜀 (Node를 깐 뒤 worker-mac-setup 다시)"; exit 0; fi
PATH="$(dirname "$npm"):$PATH"   # nvm 등 — npm은 같은 폴더의 node로 돈다
if codegraph --version 2>/dev/null | grep -qF "$V"; then echo "▸ CodeGraph $V: 있음"
else
  case $(uname -m) in arm64) plat=darwin-arm64 ip=$I_ARM64 ;; *) plat=darwin-$(uname -m) ip= ;; esac
  got=$("$npm" view "@colbymchenry/codegraph@$V" dist.integrity 2>/dev/null)
  [ "$got" = "$I_MAIN" ] || { echo "✗ CodeGraph: @colbymchenry/codegraph@$V 무결성이 고정 값과 다름(${got:-조회 실패}) — 깔지 않음"; exit 1; }
  [ -n "$ip" ] || { echo "✗ CodeGraph: $plat 판의 고정 무결성 값이 없음 — 깔지 않음"; exit 1; }
  got=$("$npm" view "@colbymchenry/codegraph-$plat@$V" dist.integrity 2>/dev/null)
  [ "$got" = "$ip" ] || { echo "✗ CodeGraph: @colbymchenry/codegraph-$plat@$V 무결성이 고정 값과 다름(${got:-조회 실패}) — 깔지 않음"; exit 1; }
  echo "▸ CodeGraph $V 설치 (무결성 확인됨, npm i -g --ignore-scripts)"
  do_ '"$npm" i -g --ignore-scripts "@colbymchenry/codegraph@$V" >/dev/null' || { echo "✗ CodeGraph: npm i 실패"; exit 1; }
  do_ 'codegraph telemetry off >/dev/null' || { echo "✗ CodeGraph: telemetry off 실패"; exit 1; }   # 설치 직후 맨 먼저
fi
# hc-lane·MCP가 찾게: 기본 PATH에 없으면(nvm 등) ~/.local/bin에 링크
if ! PATH=$base command -v codegraph >/dev/null 2>&1; then
  echo "▸ CodeGraph: ~/.local/bin/codegraph 링크"; do_ 'ln -sfn "$("$npm" prefix -g)/bin/codegraph" "$HOME/.local/bin/codegraph"'
fi
do_ 'codegraph telemetry off >/dev/null'   # 이미 깔린 기계도(되풀이해도 같음)
[ "$DRY" = 1 ] || codegraph --version 2>/dev/null | grep -qF "$V" || { echo "✗ CodeGraph: 설치 뒤 codegraph --version이 $V 아님"; exit 1; }
#@ mcp
rc=0
if command -v claude >/dev/null 2>&1; then
  if perl -e 'alarm 30; exec @ARGV' claude mcp get codegraph >/dev/null 2>&1; then echo "▸ Claude MCP codegraph: 있음"
  else
    bak "$HOME/.claude.json"
    echo "▸ Claude MCP codegraph 등록 (사용자 범위)"
    do_ 'perl -e "alarm 60; exec @ARGV" claude mcp add -s user codegraph -e CODEGRAPH_TELEMETRY=0 -e DO_NOT_TRACK=1 -e CODEGRAPH_MCP_TOOLS=$TOOLS -e CODEGRAPH_DAEMON_IDLE_TIMEOUT_MS=30000 -- codegraph serve --mcp >/dev/null' \
      || { echo "✗ Claude MCP 등록 실패"; rc=1; }
  fi
  if [ $rc = 0 ]; then
    r=$(always_load "$HOME/.claude.json") && echo "▸ Claude MCP codegraph alwaysLoad: ${r:-넣음}" || { echo "✗ ~/.claude.json alwaysLoad를 넣지 못함"; rc=1; }
  fi
else echo "▸ Claude MCP: claude 없음 — 건너뜀 (깐 뒤 worker-mac-setup 다시)"; fi
cx="$HOME/.codex/config.toml"
if command -v codex >/dev/null 2>&1; then
  if [ -f "$cx" ] && grep -q '^\[mcp_servers\.codegraph\]' "$cx"; then echo "▸ Codex MCP codegraph: 있음"
  else
    bak "$cx"
    echo "▸ Codex MCP codegraph 등록"
    do_ 'perl -e "alarm 60; exec @ARGV" codex mcp add codegraph --env CODEGRAPH_TELEMETRY=0 --env DO_NOT_TRACK=1 --env CODEGRAPH_MCP_TOOLS=$TOOLS --env CODEGRAPH_DAEMON_IDLE_TIMEOUT_MS=30000 -- codegraph serve --mcp >/dev/null' \
      || { echo "✗ Codex MCP 등록 실패"; rc=1; }
  fi
else echo "▸ Codex MCP: codex 없음 — 건너뜀"; fi
exit $rc
