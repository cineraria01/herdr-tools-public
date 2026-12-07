set -u
H=$HOME; U=$(id -un); I=$(id -u); L="com.$U.herdr-core-restart"; P="$H/Library/LaunchAgents/$L.plist"; S="$H/.local/state/core-restart.sh"
B="$H/.local/bin/herdr-core"; [ -x "$B" ] || { echo "✗ $B 없음"; exit 1; }
running() { launchctl print "gui/$I/$L" 2>/dev/null | grep -q '^[[:space:]]*state = running'; }
# 앞 회차 작업이 아직 돌면(코어를 다시 띄우는 중) 스크립트를 덮지도 끊지도 않는다 — 끊으면 그 작업이 멈춘 connect를 못 푼다
if running; then echo "✗ 앞 다시 띄우기($L)가 아직 돈다 — 끝난 뒤 다시"; exit 1; fi
launchctl bootout "gui/$I/$L" 2>/dev/null   # 끝나고 실려만 있는 앞 작업(그대로면 bootstrap이 실패한다)
mkdir -p "$H/.local/state" "$H/Library/LaunchAgents" "$H/Library/Logs"
cat > "$S" <<'EOF'
#!/bin/bash
pk=$(pgrep -u "$(id -u)" -f "herdr-core connect" | tr '\n' ' ')
# 끊겨도(bootout의 TERM) connect를 풀어 둔다. 재시작은 배경 + wait — 앞에서 돌면 TERM 덫이 그 명령이 끝날 때까지 미뤄져, 뒤따르는 KILL에
# 덫 없이 죽어 connect가 멈춘 채 남았다
trap '[ -n "$pk" ] && kill -CONT $pk; echo "멈췄다 푼 connect: ${pk:-없음}"' EXIT
trap 'exit 143' TERM
[ -n "$pk" ] && kill -STOP $pk
# --fresh + 로그인 셸: 그냥 restart는 코어가 처음 뜬 환경을 물려준다. SSH로 처음 뜬 코어면 ~/.zshenv만 읽은 PATH라
# hc 터미널에 brew(~/.zprofile)가 없다(2026-11-16 실측, railway·bunx 종료 127). 로그인 셸에서 --fresh로 새 터미널 환경을 바꾼다.
"${SHELL:-/bin/zsh}" -lc '"$HOME/.local/bin/herdr-core" server restart --fresh' & wait $!
sleep 4 & wait $!
EOF
cat > "$P" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>Label</key><string>$L</string>
<key>ProgramArguments</key><array><string>/bin/bash</string><string>$S</string></array>
<key>EnvironmentVariables</key><dict><key>PATH</key><string>$H/.local/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin</string><key>LANG</key><string>${LANG:-en_US.UTF-8}</string><key>HOME</key><string>$H</string></dict>
<key>RunAtLoad</key><true/>
<key>StandardOutPath</key><string>$H/Library/Logs/herdr-core-restart.log</string>
<key>StandardErrorPath</key><string>$H/Library/Logs/herdr-core-restart.log</string>
</dict></plist>
EOF
: > "$H/Library/Logs/herdr-core-restart.log"
echo "전: $(pgrep -u "$I" -lf '(herdr-core|/hc) (serve|--hc-launchd)' | cut -c1-70)"
if ! launchctl bootstrap "gui/$I" "$P"; then echo "✗ launchctl bootstrap gui/$I $L 실패 — 다시 띄우지 않았다"; rm -f "$P"; exit 1; fi
# 안쪽 작업이 끝날 때까지 기다린 뒤 내린다(옛 판은 고정 10초 뒤 끊어, 더 걸린 재시작이 connect를 멈춘 채 남겼다). 상한은 부른 쪽(ssh 상한)
sleep 1; while running; do sleep 1; done
launchctl bootout "gui/$I/$L" 2>/dev/null; rm -f "$P"
# 안전망: 안쪽이 덫 없이 죽었어도 이 사용자의 connect를 푼다(멈추지 않은 것에 CONT는 아무 일도 하지 않는다)
pc=$(pgrep -u "$I" -f "herdr-core connect" | tr '\n' ' '); [ -z "$pc" ] || kill -CONT $pc
echo "후: $(pgrep -u "$I" -lf '(herdr-core|/hc) (serve|--hc-launchd)' | cut -c1-70)"
tail -1 "$H/Library/Logs/herdr-core-restart.log"
