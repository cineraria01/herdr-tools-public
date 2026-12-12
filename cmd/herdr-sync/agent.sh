S=$HOME/.local/state/herdr-sync
B=${HSB:-$S/base.tsv}
T=$(mktemp -d "${TMPDIR:-/tmp}/herdr-sync.XXXXXX") || exit 1
G=$T
MARK='<!-- User customizations -->'
CS='<!-- codex-shared:start -->'
CE='<!-- codex-shared:end -->'
tab=$(printf '\t')
trap 'rm -rf "$T" "$G"' EXIT
trap 'exit 1' HUP INT TERM
at() { p=${1%%#*}; p=${p%@}; f=$HOME/$p; }
mark() { n=$(grep -n -x -F -- "$MARK" "$f" | head -n 1 | cut -d: -f1); [ -n "$n" ]; }
# gone <경로>: 그 자리에 일반 파일이 없음이 확정인가 — 무엇이 있거나(폴더·링크), 가장 가까운 있는 위 폴더를 뒤질 수 있거나, 위가 일반 파일.
# 위 폴더를 뒤질 수 없으면(권한) 있는지 모른다 — 「없음」으로 답하면 모음이 저장소 파일을 지운다(R-01)
gone() {
  { [ -e "$1" ] || [ -L "$1" ]; } && return 0
  g=${1%/*}
  while [ -n "$g" ] && [ ! -e "$g" ] && [ ! -L "$g" ]; do g=${g%/*}; done
  [ -z "$g" ] || [ ! -d "$g" ] || [ -x "$g" ]
}
val() {
  at "$1"
  case $1 in
    *'#body') [ -f "$f" ] || { gone "$f" || return 6; return 1; }; [ -r "$f" ] || return 6; mark || return 3; tail -n +"$((n + 1))" "$f" || return 6 ;;
    *'#codex-shared') [ -f "$f" ] || { gone "$f" || return 6; return 4; }; [ -r "$f" ] || return 6; grep -q -x -F -- "$CS" "$f" && grep -q -x -F -- "$CE" "$f" || return 5
      awk -v s="$CS" -v e="$CE" '$0==e{k=0} k; $0==s{k=1}' "$f" || return 6 ;;
    *) [ -f "$f" ] || { gone "$f" || return 6; return 1; }; cat "$f" || return 6 ;;
  esac
}
sum() { cksum < "$1" | awk '{print $1"."$2}'; }
sig() {
  case $1 in *@) at "$1"; if [ -L "$f" ]; then readlink "$f"; elif [ -e "$f" ]; then echo '!'; elif gone "$f"; then echo -; else echo "읽지 못했다: $f" >&2; return 1; fi; return ;; esac
  val "$1" > "$T/v"
  case $? in 0) ;; 3) echo '!'; return ;; 4) echo '~'; return ;; 5) echo '?'; return ;; 6) echo "읽지 못했다: $f" >&2; return 1 ;; *) echo -; return ;; esac
  x=-; case $1 in *'#'*) ;; *) [ -x "$f" ] && x=x ;; esac
  echo "$(sum "$T/v").$x"
}
# held <키> <조회 때 서명>: 그 자리의 지금 값이 조회 때와 같은가 — 0 같음(서명을 안 받았으면 보지 않는다), 1 다름, 2 못 읽음.
# 내용(crc.크기)만 본다(실행 권한만 바뀐 것은 3-way처럼 따로 고침이 아니다). 조회~쓰기 사이 그 기계에서 고친 파일을 덮지 않게(S1)
held() {
  [ -n "$2" ] || return 0
  hn=$(sig "$1") || return 2
  [ "${hn%.*}" = "${2%.*}" ] || return 1
}
# bhas: base 파일 — 0 있음(일반 파일), 1 없음 확정, 2 모름(그 자리에 다른 것·끊긴 링크, 위 폴더를 못 뒤짐). 모름을 빈 이력으로 읽으면
# 따로 고친 기계를 「같음」으로 덮는다(ops/R-206)
bhas() {
  [ "$B" = - ] && return 1
  [ -f "$B" ] && return 0
  { [ -e "$B" ] || [ -L "$B" ]; } && return 2
  gone "$B" && return 1
  return 2
}
# bsig <키>: 그 키의 base 서명(없으면 -). 못 읽으면 종료 1 — 부르는 쪽이 조회를 멈춘다
bsig() {
  bhas; case $? in 1) echo -; return 0 ;; 2) echo "base를 읽지 못했다: $B" >&2; return 1 ;; esac
  awk -F'\t' -v k="$1" '$1==k{s=$2} END{print (s=="" ? "-" : s)}' "$B" || { echo "base를 읽지 못했다: $B" >&2; return 1; }
}
setbf() {   # setbf <파일>: 그 파일의 「키 서명」 줄들로 base를 한 번에 고친다
  [ "$B" = - ] && return 0
  [ -s "$1" ] || return 0
  mkdir -p "${B%/*}" && { [ -f "$B" ] || : > "$B"; } || return 1
  awk -F'\t' -v p="$1" 'BEGIN { while ((getline l < p) > 0) { sub(/\t.*/, "", l); v[l] = 1 } } !($1 in v)' "$B" > "$B.$$" \
    && cat "$1" >> "$B.$$" && mv -f "$B.$$" "$B" || { rm -f "$B.$$"; return 1; }
}
# 백업은 한 실행(시각 $2) 안에서 처음 원본만 — 같은 파일을 두 줄이 맡아 두 번 써도 앞서 쓴 값으로 덮지 않는다
bak() { at "$1"; [ -f "$f" ] || return 0; o=$S/bak/$2/$p; { [ -e "$o" ] || [ -L "$o" ]; } && return 0; mkdir -p "$(dirname "$o")" && cp -p "$f" "$o"; }
# 나무 걷기. 링크는 따라가지 않고(L로 알린다), 이름이 .으로 시작하는 것·__pycache__·node_modules와 제외 파일의 상대 경로는 들어가지 않는다.
# 7MB(512바이트 블록 14336개, hc exec 입출력 한도 8MB 아래 묶음 상한) 넘는 파일은 cksum하지 않고 G로 알린다. cksum·find는 폴더마다 몇 번만 돈다. 걷기·cksum이 하나라도 실패하면 종료 1(B08)
# ponytail: 이름에 탭·줄바꿈이 든 파일, 제외 경로의 glob 글자([*?)는 다루지 않는다
lt() {
  ld=$1 lp=$2 lx=$3
  if [ -L "$ld" ]; then printf 'L\t%s\n' "$lp"; return 0; fi
  [ -d "$ld" ] || { gone "$ld" && return 0; echo "나무를 읽지 못했다: $lp" >&2; return 1; }
  set -- \( -name '.*' -o -name __pycache__ -o -name node_modules
  if [ -f "$lx" ]; then while IFS= read -r e; do [ -n "$e" ] && set -- "$@" -o -path "./$e"; done < "$lx"; fi
  set -- "$@" \)
  ( cd "$ld" || exit 1
    find . ! -name . "$@" -prune -o -type l -exec printf 'L\t%s\n' {} + -o -type f -size +14336 -exec printf 'G\t%s\n' {} + \
      -o -type f -perm -100 -exec printf 'X\t%s\n' {} + &&
    find . ! -name . "$@" -prune -o -type f ! -size +14336 -exec cksum {} + ) > "$T/lw" || { echo "나무를 읽지 못했다: $lp" >&2; return 1; }
  awk -v p="$lp" '
      /^[LGX]\t/ { t = substr($0, 1, 1); f = substr($0, 3) }
      !/^[LGX]\t/ { t = "F"; c = $1 "." $2; f = $0; sub(/^[^ ]+ [^ ]+ /, "", f) }
      { sub(/^\.\//, "", f); f = p "/" f
        if (t == "X") x[f] = 1; else if (t == "F") printf "F\t%s\t%s.%s\n", f, c, ((f in x) ? "x" : "-"); else printf "%s\t%s\n", t, f }' "$T/lw"
}
q() {
  for s in k r t x y; do : > "$T/$s"; done
  s=k
  for a in "$@"; do
    if [ "$a" = -- ]; then case $s in k) s=r ;; r) s=t ;; t) s=x ;; x) s=y ;; esac; continue; fi
    printf '%s\n' "$a" >> "$T/$s"
  done
  while IFS= read -r a; do s=$(sig "$a") || exit 1; b=$(bsig "$a") || exit 1; printf 'U\t%s\t%s\n' "$s" "$b"; done < "$T/k"
  while IFS= read -r a; do if [ -e "$HOME/$a" ] || [ -L "$HOME/$a" ]; then printf 'R\t%s\n' "$a"; fi; done < "$T/r"
  while IFS= read -r a; do if [ -e "$HOME/$a" ]; then printf 'Y\t%s\n' "$a"; fi; done < "$T/y"
  while IFS= read -r a; do
    awk -v r="$a/" 'index($0, r) == 1 { print substr($0, length(r) + 1) }' "$T/x" > "$T/ex"
    lt "$HOME/$a" "$a" "$T/ex" || exit 1
  done < "$T/t"
  if [ -s "$T/t" ]; then   # 나무 줄의 base: 못 읽으면 조회 실패(빈 이력으로 읽지 않는다, ops/R-206)
    bhas; case $? in
      0) awk -F'\t' -v t="$T/t" 'BEGIN { while ((getline l < t) > 0) r[l "/"] = 1 } { for (p in r) if (index($1, p) == 1) { print "B\t" $0; next } }' "$B" \
           || { echo "base를 읽지 못했다: $B" >&2; exit 1; } ;;
      2) echo "base를 읽지 못했다: $B" >&2; exit 1 ;;
    esac
  fi
  printf 'H\t%s\nO\t%s\n' "$HOME" "$(uname -s)"
}
W() {   # 받은 원본을 같은 파일 시스템의 임시 폴더에 풀고, cksum이 맞는 것만 백업한 뒤 바꿔 넣는다. 키마다 「W 키」·「E 키 까닭」·
  # 「C 키」(목록 다섯째 칸 = 조회 때 서명이 있고 지금 값이 그와 다르다 — 쓰지 않음, held)
  for o in "$S"/w.*; do   # hc --timeout이 KILL로 끝낸 지난 W가 남긴 임시 폴더 (그 pid가 이제 없으면)
    [ -d "$o" ] && ! kill -0 "${o##*.}" 2> /dev/null && rm -rf "$o"
  done
  G=$S/w.$$
  rm -rf "$G" && mkdir -p "$G" || return 1
  : > "$T/m"
  l=
  while IFS= read -r l; do [ "$l" = . ] && break; printf '%s\n' "$l" >> "$T/m"; done
  [ "$l" = . ] || { echo "받은 내용이 깨졌다: 목록" >&2; return 1; }
  tar -xf - -C "$G" 2> "$T/te" || sed 's/^/tar: /' "$T/te" >&2   # 일부만 풀렸어도 아래 cksum이 가른다
  (cd "$G" && find . -type f -exec cksum {} +) | awk '{ c = $1 "." $2; sub(/^[^ ]+ [^ ]+ \.\//, ""); print $0 "\t" c }' > "$T/s"
  awk -F'\t' -v s="$T/s" 'BEGIN { while ((getline l < s) > 0) { n = split(l, a, "\t"); h[a[1]] = a[n] } }
    { w = $3; sub(/\.[^.]*$/, "", w); print ((($4 in h) && h[$4] == w) ? "ok" : "bad") "\t" $0 }' "$T/m" > "$T/v2"
  : > "$T/p"
  while IFS=$tab read -r ok k x want src cur; do
    f=$HOME/$k
    if [ "$ok" != ok ]; then printf 'E\t%s\t받은 내용이 깨졌다\n' "$k"; continue; fi
    held "$k" "$cur"; case $? in 0) ;; 1) printf 'C\t%s\n' "$k"; continue ;; *) printf 'E\t%s\t지금 값을 읽지 못했다\n' "$k"; continue ;; esac
    if [ -d "$f" ] && [ ! -L "$f" ]; then printf 'E\t%s\t그 자리에 폴더가 있다\n' "$k"; continue; fi
    g=$G/$src
    if [ "$x" = x ]; then [ -x "$g" ] || chmod +x "$g"; elif [ -x "$g" ]; then chmod a-x "$g"; fi
    [ -d "${f%/*}" ] || mkdir -p "${f%/*}" || { printf 'E\t%s\t폴더를 만들지 못했다\n' "$k"; continue; }
    o=$S/bak/$1/$k
    if [ -f "$f" ] && [ ! -e "$o" ] && [ ! -L "$o" ]; then
      { [ -d "${o%/*}" ] || mkdir -p "${o%/*}"; } && cp -p "$f" "$o" || { printf 'E\t%s\t백업하지 못했다\n' "$k"; continue; }
    fi
    mv -f "$g" "$f" || { printf 'E\t%s\t바꿔 넣지 못했다\n' "$k"; continue; }
    printf '%s\t%s\n' "$k" "$want" >> "$T/p"
    printf 'W\t%s\n' "$k"
  done < "$T/v2"
  setbf "$T/p"
}
T() {   # 있는 일반 파일만. bsdtar는 확장 속성을 빼고, 이름을 바이트 그대로 둔다(기본 꼴은 macOS에서 한글 이름을 NFD로 바꿔 푼다)
  while IFS= read -r k; do if [ -f "$HOME/$k" ]; then printf '%s\n' "$k"; fi; done > "$T/l"
  set --
  tar --version 2> /dev/null | grep -q bsdtar && set -- --no-xattrs --no-acls --no-mac-metadata --format=pax --options=hdrcharset=BINARY
  cd "$HOME" && COPYFILE_DISABLE=1 tar "$@" -cf - -T "$T/l"
}
w() {   # w <키> <x> <서명> <시각> [조회 때 서명]: 조회 때 서명을 받았고 지금 값이 다르면 쓰지 않고 종료 7(held)
  held "$1" "$5"; case $? in 0) ;; 1) cat > /dev/null; return 7 ;; *) cat > /dev/null; return 6 ;; esac
  k=$1 x=$2 want=$3
  cat > "$T/c"
  [ "$(sum "$T/c")" = "${want%.*}" ] || { echo "받은 내용이 깨졌다: $k" >&2; return 1; }
  at "$k"
  t=$f.hsync.$$
  case $k in
    *'#body') if [ -f "$f" ]; then mark || return 3; cp -p "$f" "$t" && { head -n "$n" "$f"; cat "$T/c"; } > "$t"
      elif [ -e "$f" ] && [ ! -L "$f" ]; then return 3
      else gone "$f" || return 6; mkdir -p "$(dirname "$f")" && { echo "$MARK"; cat "$T/c"; } > "$t"; fi ;;   # 새 기계: 바탕이 없으면 표식 줄부터
    *'#codex-shared') [ -f "$f" ] || return 4
      if grep -q -x -F -- "$CS" "$f" && grep -q -x -F -- "$CE" "$f"; then
        cp -p "$f" "$t" && awk -v body="$T/c" -v s="$CS" -v e="$CE" '$0==s{print; while ((getline l < body) > 0) print l; skip=1; next} $0==e{skip=0} !skip' "$f" > "$t"
      else
        cp -p "$f" "$t" && { echo "$CS"; cat "$T/c"; echo "$CE"; } > "$t"
      fi ;;
    *) mkdir -p "$(dirname "$f")" && cat "$T/c" > "$t" && if [ "$x" = x ]; then chmod +x "$t"; else chmod a-x "$t"; fi ;;
  esac || { rm -f "$t"; return 1; }
  bak "$k" "$4" || { rm -f "$t"; return 1; }
  # 살아 있는 링크는 가리키는 파일에 쓰고, 끊긴 링크는 새 파일로 바꾼다(가리킬 곳의 폴더가 없으면 쓸 수 없다)
  if [ -L "$f" ] && [ -e "$f" ]; then cat "$t" > "$f" && rm -f "$t"; else mv -f "$t" "$f"; fi && printf '%s\t%s\n' "$k" "$want" > "$T/p" && setbf "$T/p"
}
d() { at "$1"; { [ -e "$f" ] || [ -L "$f" ]; } || return 0; o=$S/bak/$2/$p
  if [ -e "$o" ] || [ -L "$o" ]; then rm -f "$f"; else mkdir -p "$(dirname "$o")" && mv "$f" "$o"; fi; }   # 처음 원본 백업은 덮지 않는다
l() { at "$1"; { [ -e "$f" ] || [ -L "$f" ]; } && return 1; [ -e "$HOME/$2" ] || return 3; mkdir -p "$(dirname "$f")" && ln -s "$HOME/$2" "$f"; }
op=$1; shift
case $op in
  q) q "$@" ;; t) lt "$@" ;; r) val "$1" ;; w) w "$@" ;; W) W "$@" ;; T) T ;; d) d "$@" ;; l) l "$@" ;; B) cat > "$T/p" && setbf "$T/p" ;; *) exit 2 ;;
esac
