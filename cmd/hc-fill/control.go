package main

// hc-fill control(제어 기계 넘기기, docs/ops/control-host.md 「넘기기 명령」): status는 제어 기계(설정 local)·이 기계가 그것인지·대기열이
// 도는지·상태 크기를 보이고, handoff <기계>는 멈춘 대기열의 상태를 한 묶음으로 그 기계에 보내 크기·sha256을 대조한 뒤 이 기계 사본의
// 이름만 바꾼다. 지우는 동작은 없다(받는 쪽에 있던 것도 .before-<시각>으로 이름만). 설정 파일은 고치지 않고 바꿀 한 줄을 찍는다

import (
	"archive/tar"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"herdr-tools/internal/journal"
	"herdr-tools/internal/knob"
	"herdr-tools/internal/lockx"
	"herdr-tools/internal/toolcfg"
	"herdr-tools/internal/tri"
)

func init() { register("control", controlCmd) }

// control status | control handoff <기계> [--dry-run]
func controlCmd(args []string) {
	switch {
	case len(args) == 1 && args[0] == "status":
		exit(ctlStatus())
	case len(args) >= 2 && len(args) <= 3 && args[0] == "handoff" && !strings.HasPrefix(args[1], "-"):
		dry := len(args) == 3
		if dry && args[2] != "--dry-run" {
			usage()
		}
		exit(ctlHandoff(args[1], dry))
	}
	usage()
}

// ctlItem: 넘길 상태 하나 — 이 기계 경로와 받는 기계 ~/.local 아래 자리(받는 쪽은 늘 기본 자리에 둔다)
type ctlItem struct{ src, rel string }

// ctlItems: 대기열 상태(DATA)·대기열 기록·실행 중 손잡이·운영 일지(회전본 포함). 앞서 넘기며 이름을 바꾼 사본(.moved-·.before-)은 빼고
func ctlItems() []ctlItem {
	it := []ctlItem{{DATA, "share/hc-fill"}, {HOME + "/.local/state/hc-fill", "state/hc-fill"}, {knob.Path(HOME), "state/herdr-ops/knobs.tsv"}}
	if p, err := journal.Path(); err == nil && p != os.DevNull {
		old, _ := filepath.Glob(p + ".*")
		for _, o := range append(old, p) {
			if b := filepath.Base(o); !strings.Contains(b, ".moved-") && !strings.Contains(b, ".before-") {
				it = append(it, ctlItem{o, "state/herdr-tools/" + b})
			}
		}
	}
	return it
}

// ctlIsCtl: 이 기계가 제어 기계인가(toolcfg.IsControl — client.go ctlGate와 같은 판정). 못 읽으면 모름. 둘째 값은 원격 기계 이름들
func ctlIsCtl() (tri.State, []string) {
	raw, rc := run("hc", "machine", "ls", "--json")
	var err error
	if rc != 0 {
		err = fmt.Errorf("hc machine ls 종료 %d", rc)
	}
	var names []string
	if err == nil {
		names, err = toolcfg.Remotes([]byte(raw))
	}
	return toolcfg.IsControl(LOCAL, names, err), names
}

// ctlAddrVal: 넘길 때 주소 칸 값 하나(칸 꼴은 rename.go 표). 상태 파일은 이 기계 터미널을 기계 없이 적으니(recAddr) 접두 없는 주소는
// <from>/값으로, 받는 기계 것(<to>/값)은 그 기계에서 자기 터미널이 되니 접두를 뗀다. -·빈 값·?(시도 기록의 미확정 — launch2.go가 띄우기
// 전에 적는다, 재감사 M15)·pending:<기계>·다른 기계 주소는 그대로
func ctlAddrVal(v string, how int, from, to string) string {
	switch how {
	case rnAddr, rnRelandAddr:
		if v == "" || v == "-" || v == "?" || strings.HasPrefix(v, "pending:") {
			return v
		}
		if r, ok := strings.CutPrefix(v, to+"/"); ok {
			return r
		}
		if !strings.Contains(v, "/") {
			return from + "/" + v
		}
	case rnStuck:
		xs := strings.Split(v, ",")
		for i, x := range xs {
			if m, a, ok := strings.Cut(x, "="); ok {
				xs[i] = m + "=" + ctlAddrVal(a, rnAddr, from, to)
			}
		}
		return strings.Join(xs, ",")
	case rnKey:
		return rnKeyVal(v, func(x string, h int) string { return ctlAddrVal(x, h, from, to) })
	}
	return v
}

// ctlMap: 넘길 때 칸 고침 — 주소는 보낸 기계 from·받는 기계 to 기준(ctlAddrVal), 대기열 폴더 안 절대 경로(지시문 사본 등 rnPath 칸)는
// 이 기계 DATA 접두를 받는 기계 DATA(toData — 그 기계 집 아래 기본 자리, ctlRecv가 두는 곳)로. toData가 비었으면(모름·같은 자리) 경로는 그대로
type ctlMap struct{ from, to, toData string }

func (c ctlMap) val(v string, how int) string {
	if how != rnPath {
		return ctlAddrVal(v, how, c.from, c.to)
	}
	if r, ok := strings.CutPrefix(v, DATA+"/"); ok && c.toData != "" {
		return c.toData + "/" + r
	}
	return v
}

// ctlFixed: DATA 아래 상태 파일이면(renametable.go rnFiles 표) 주소·경로 칸을 고친 내용과 바뀐 곳 수. 표에 없는 파일은 ok 거짓(바이트 그대로 보낸다)
func ctlFixed(p string, c ctlMap) (b []byte, n int, ok bool, err error) {
	rel, err := filepath.Rel(DATA, p)
	if err != nil || strings.HasPrefix(rel, "..") {
		return nil, 0, false, nil
	}
	for _, f := range rnFiles {
		if m, _ := filepath.Match(f.name, filepath.ToSlash(rel)); !m {
			continue
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return nil, 0, false, err
		}
		s, n, _ := f.apply(string(raw), c.val)
		return []byte(s), n, true, nil
	}
	return nil, 0, false, nil
}

var ctlLockNames = []string{"watch.lock", "run.lock", "queue.lock"}

// ctlBusy: 대기열 잠금 가운데 남이 쥔 것(없으면 빈 값). 없는 잠금 파일은 만들지 않는다(쥔 이가 없다)
func ctlBusy() string {
	var b []string
	for _, n := range ctlLockNames {
		if !isFile(DATA + "/" + n) {
			continue
		}
		f, busy, err := lockx.TryLock(DATA + "/" + n)
		if err == nil && !busy {
			f.Close()
			continue
		}
		b = append(b, n)
	}
	return strings.Join(b, " ")
}

// ctlSize: 경로 아래 바이트·파일 수(없으면 ok 거짓)
func ctlSize(p string) (n int64, files int, ok bool) {
	if _, err := os.Lstat(p); err != nil {
		return 0, 0, false
	}
	filepath.WalkDir(p, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if fi, e := d.Info(); e == nil {
				n, files = n+fi.Size(), files+1
			}
		}
		return nil
	})
	return n, files, true
}

func ctlStatus() int {
	say("제어 기계(설정 local): %s", LOCAL)
	st, _ := ctlIsCtl()
	switch st {
	case tri.Yes:
		say("이 기계: 제어 기계다")
	case tri.No:
		say("이 기계: 제어 기계가 아니다 — 대기열은 %s에서 돈다", LOCAL)
		if ctlReceived() && ctlMark() == "" {
			say("이 기계에 넘겨받은 대기열 상태가 있다 — 설정 local을 이 기계로 바꿔 맞추거나, 되돌리려면 이 기계에서 hc-fill control handoff %s", LOCAL)
		}
	default:
		say("이 기계: 모름(hc machine ls를 읽지 못함)")
	}
	if m := ctlMark(); m != "" {
		say("대기열: 넘김 표식 — %s", m)
		if w := ctlLaunchd(); w != "" {
			say("%s", w)
		}
	} else if b := ctlBusy(); b != "" {
		say("대기열: 돌고 있음(%s)", b)
	} else {
		say("대기열: 멈춤")
	}
	for _, it := range ctlItems() {
		if n, f, ok := ctlSize(it.src); ok {
			say("상태: %s %d바이트 %d개", it.src, n, f)
		} else {
			say("상태: %s 없음", it.src)
		}
	}
	if st == tri.Yes && ctlMark() == "" { // 지금 제어 기계라면 그 설정 명령이 이 기계에서 도는지(controlready.go)
		for _, l := range ctlReady("이 기계", LOCAL, true) {
			say("%s", l)
		}
	}
	return 0
}

// ctlRecv: 받는 기계에서 sh로(입력 없음). $1 크기 $2 sha256 $3 시각 $4… 자리(~/.local 아래). 조각으로 받은 .part(ctlChunk)의 크기·sha를
// 대조하고, 풀어서 자리마다 있던 것은 .before-<시각>으로 이름을 바꾼 뒤 옮긴다. 받은 묶음은 지우지 않는다. 끝까지 가면 마지막 줄 ok
const ctlRecv = `set -u
d="$HOME/.local/share/hc-fill-handoff"; p="$d/$3.tar.part"
[ -f "$p" ] || { echo "받은 묶음이 없다: $p" >&2; exit 3; }
[ "$(wc -c <"$p" | tr -d ' ')" = "$1" ] || { echo "받은 크기가 다르다: $p" >&2; exit 3; }
s=$({ shasum -a 256 "$p" 2>/dev/null || sha256sum "$p"; } | cut -d' ' -f1)
[ "$s" = "$2" ] || { echo "받은 sha256이 다르다: $p" >&2; exit 3; }
x="$d/$3"; mkdir "$x" && tar -xf "$p" -C "$x" || exit 1
t=$3; shift 3
for r in "$@"; do
  [ -e "$x/$r" ] || [ -L "$x/$r" ] || continue
  g="$HOME/.local/$r"; mkdir -p "$(dirname "$g")" || exit 1
  if [ -e "$g" ] || [ -L "$g" ]; then mv "$g" "$g.before-$t" || exit 1; fi
  mv "$x/$r" "$g" || exit 1
done
# 이 기계에서 돌던 레인 쪽 파일(run 지시문·보고·판정)은 새 대기열 자리에도 둔다(있는 것은 덮지 않음 — 원본은 .before-에 그대로)
b="$HOME/.local/share/hc-fill.before-$t"
for s in runs reports verdicts; do
  if [ -d "$b/$s" ]; then mkdir -p "$HOME/.local/share/hc-fill/$s" && cp -Rn "$b/$s/." "$HOME/.local/share/hc-fill/$s/" 2>/dev/null; fi
done
mv "$p" "$d/$t.tar" && echo ok`

// ctlCount: 쓴 바이트 수
type ctlCount struct{ n int64 }

func (c *ctlCount) Write(p []byte) (int, error) { c.n += int64(len(p)); return len(p), nil }

// ctlTar: 자리 이름으로 묶는다(보통 파일·폴더·심볼릭 링크만 — 소켓 등은 상태가 아니다, 바퀴 로그는 ctlSkip). 읽는 동안 파일이 바뀌면
// 오류(넘기지 않는다). 상태 파일의 주소·경로 칸은 받는 기계 기준으로 고쳐 싣는다(ctlFixed — 이 기계 원본은 그대로)
func ctlTar(w io.Writer, items []ctlItem, c ctlMap) error {
	tw := tar.NewWriter(w)
	for _, it := range items {
		err := filepath.WalkDir(it.src, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			fi, err := d.Info()
			if err != nil {
				return err
			}
			link := ""
			if fi.Mode()&fs.ModeSymlink != 0 {
				if link, err = os.Readlink(p); err != nil {
					return err
				}
			} else if !fi.Mode().IsRegular() && !fi.IsDir() || fi.Mode().IsRegular() && ctlSkip(it, p) {
				return nil
			}
			h, err := tar.FileInfoHeader(fi, link)
			if err != nil {
				return err
			}
			var fixed []byte
			if fi.Mode().IsRegular() {
				b, _, ok, err := ctlFixed(p, c)
				if err != nil {
					return err
				}
				if ok {
					fixed, h.Size = b, int64(len(b))
				}
			}
			r, _ := filepath.Rel(it.src, p)
			h.Name = filepath.ToSlash(filepath.Join(it.rel, r))
			if fi.IsDir() {
				h.Name += "/"
			}
			if err := tw.WriteHeader(h); err != nil {
				return err
			}
			if !fi.Mode().IsRegular() {
				return nil
			}
			if fixed != nil {
				_, err := tw.Write(fixed)
				return err
			}
			f, err := os.Open(p)
			if err != nil {
				return err
			}
			defer f.Close()
			_, err = io.Copy(tw, f)
			return err
		})
		if err != nil {
			return err
		}
	}
	return tw.Close()
}

// ctlHandoff <기계> [--dry-run]: 0 넘김(또는 dry-run), 1 못 함(이 기계 상태는 그대로), 75 대기열이 돎·제어 기계인지 모름
func ctlHandoff(to string, dry bool) int {
	knobLoad() // 손잡이 저장 파일은 넘기며 옮겨진다 — 끝의 준비 줄(pr_human·nas_retention_host)이 옮기기 전 값을 읽게(감사 atpbd7b 중간 1)
	st, names := ctlIsCtl()
	// 되돌려 보냄(재감사 M14): 넘겨받은 기계가 설정 local을 바꾸기 전(아직 클라이언트로 판정)에 받은 상태를 local로 돌려보낸다 — 이 기계
	// 이름(from)은 Self로, 설정은 그대로다
	from, back := LOCAL, st == tri.No && to == LOCAL && ctlReceived()
	if back {
		from = toolcfg.Self(LOCAL, names, nil, toolcfg.TailscaleSelf)
	}
	switch {
	case st == tri.Unknown:
		fmt.Fprintln(os.Stderr, "hc-fill: hc machine ls를 읽지 못해 이 기계가 제어 기계인지 모른다 — 넘기지 않는다")
		return 75
	case st == tri.No && !back:
		fmt.Fprintf(os.Stderr, "hc-fill: 이 기계는 제어 기계가 아니다 — 넘기기는 제어 기계 %s에서 한다(넘겨받은 상태를 설정을 바꾸기 전에 돌려보낼 때만 이 기계에서 control handoff %s)\n", LOCAL, LOCAL)
		return 1
	case back && from == "":
		fmt.Fprintln(os.Stderr, "hc-fill: 이 기계 이름을 모른다(HC_LANE_MACHINE·Tailscale 자기 이름 모두 없음) — 돌려보내지 않는다")
		return 75
	case to == LOCAL && !back || !has(names, to):
		fmt.Fprintf(os.Stderr, "hc-fill: %s는 이 기계의 원격 기계(hc machine ls)가 아니다\n", to)
		return 1
	}
	if m := ctlMark(); m != "" {
		fmt.Fprintf(os.Stderr, "hc-fill: 이미 넘겼다 — %s\n", m)
		return 1
	}
	if fi, err := os.Stat(DATA); err != nil || !fi.IsDir() {
		fmt.Fprintf(os.Stderr, "hc-fill: 넘길 대기열 상태가 없다: %s\n", DATA)
		return 1
	}
	// 받는 기계의 집 경로·hc-fill 판(재감사 2-가·2-바) — 넘겨받기를 모르는 판이면 넘기지 않고, 묶음 안 대기열 폴더 절대 경로(지시문
	// 사본·쓰기 소유·운영 에이전트 실행 폴더)는 그 기계 DATA(ctlRecv가 늘 ~/.local/share/hc-fill에 둔다)로 고쳐 싣는다
	home, proto, prc := ctlPeer(to)
	cm := ctlMap{from: from, to: to}
	if home != "" {
		cm.toData = home + "/.local/share/hc-fill"
	}
	if why, rc := ctlPeerWhy(to, proto, prc); why != "" {
		if !dry {
			fmt.Fprintf(os.Stderr, "hc-fill: %s — 넘기지 않는다\n", why)
			return rc
		}
		say("%s — 실제 넘기기는 거절된다", why)
	}
	// 넘기면 이 기계 도구가 잃는 손잡이(재감사 2-나 — 저장 파일만 옮겨 가고 이 기계 sweep.knobs_repo가 없으면 대표 지휘 지정이 기본으로)
	if why := ctlKnobLoss(); why != "" {
		if !dry {
			fmt.Fprintf(os.Stderr, "hc-fill: %s — 넘기지 않는다\n", why)
			return 1
		}
		say("%s — 실제 넘기기는 거절된다", why)
	}
	// 두 기계에서 떠 있는 줄(레인·감사)이 있으면 넘기지 않는다 — 그 레인의 보고·판정 파일 자리(~/.local/share/hc-fill)가 넘기며
	// .moved-·.before-로 이름이 바뀐다(감사 atpasb9 중간 1). 다른 기계의 레인은 그 기계 자리를 안 건드리니 그대로 돈다. 떠 있음은
	// status·ls와 같은 사실(liveOn — 터미널 목록에 그 주소·이름), 모르면 떠 있는 것으로 센다
	live := func() string {
		l, u := liveOn(nil, from, to)
		return ctlLiveText(from, to, l, u)
	}
	if dry {
		if b := ctlBusy(); b != "" {
			say("대기열이 돌고 있다(%s) — 실제 넘기기는 거절된다", b)
		}
		if l := live(); l != "" {
			say("%s — 실제 넘기기는 거절된다", l)
		}
	} else {
		// 셋 다 쥔 채로 묶고 보내고 이름을 바꾼다 — 그동안 watch·run·add가 상태를 바꾸지 못한다
		for _, n := range ctlLockNames {
			f, busy, err := lockx.TryLock(DATA + "/" + n)
			if err != nil || busy {
				fmt.Fprintf(os.Stderr, "hc-fill: 대기열이 돌고 있다(%s) — 이 기계의 대기열 지킴이와 hc-fill-watch 터미널을 먼저 멈춘다(docs/ops/control-host.md)\n", n)
				return 75
			}
			defer f.Close()
		}
		if l := live(); l != "" {
			fmt.Fprintf(os.Stderr, "hc-fill: %s — 끝나거나 거둔 뒤 넘긴다(그 레인 보고·판정 파일 자리가 이름이 바뀌고, 도는 착지 뒤 명령·운영 에이전트 실행은 받는 기계가 한 번 더 돌린다)\n", l)
			return 75
		}
		// 넘김 줄은 묶기 전에 — 일지가 묶음에 들어 새 제어 기계의 일지에 남는다(감사 atpasb9 낮음 1)
		ctlJot(to, "시작", "시작", "hc-fill control handoff "+from+" (그 기계에서)", "")
	}
	var items []ctlItem
	for _, it := range ctlItems() {
		if _, err := os.Lstat(it.src); err == nil {
			items = append(items, it)
		}
	}
	stamp := time.Now().UTC().Format("20060102T150405Z")
	line := fmt.Sprintf("바꿀 설정 한 줄(%s): local %s → local %s", CONF, LOCAL, to)
	if back {
		line = fmt.Sprintf("설정은 그대로 둔다(%s — 이미 local %s)", CONF, to)
	} else if c := confRaw("coord"); c != "" {
		if v := ctlAddrVal(c, rnAddr, from, to); v != c {
			line += fmt.Sprintf(", coord %s → coord %s", c, v)
		}
	}
	if dry {
		for _, it := range items {
			n, f, _ := ctlSize(it.src)
			say("보냄: %s → %s:~/.local/%s (%d바이트 %d개)", it.src, to, it.rel, n, f)
		}
		switch {
		case cm.toData == "":
			say("경로: 받는 기계 집 경로를 몰라 묶음 안 대기열 폴더 경로를 고치지 못한다 — 실제 넘기기는 다시 묻는다")
		case cm.toData != DATA:
			say("경로: 묶음 안 %s/… → %s/…(지시문 사본·쓰기 소유·운영 에이전트 실행 폴더 칸)", DATA, cm.toData)
		}
		for _, f := range rnFiles {
			ps, _ := filepath.Glob(DATA + "/" + f.name)
			for _, p := range ps {
				if _, n, _, err := ctlFixed(p, cm); err != nil {
					say("칸 고침: %s 못 읽음(%v) — 실제 넘기기는 실패한다", p, err)
				} else if n > 0 {
					say("칸 고침: %s %d곳(접두 없는 주소 → %s/…, %s/… → 접두 뗌, 대기열 폴더 경로 → 받는 기계)", p, n, from, to)
				}
			}
		}
		cw := &ctlCount{}
		if err := ctlTar(cw, items, cm); err != nil {
			say("묶음: 못 묶음(%v) — 실제 넘기기는 실패한다", err)
		} else {
			ctlBundleSay(cw.n)
		}
		say("받는 쪽: ~/.local/share/hc-fill-handoff/%s.tar.part로 받아 크기·sha256 대조 뒤 풂, 같은 자리에 있던 것은 .before-%s", stamp, stamp)
		say("이 기계: 대조가 맞으면 보낸 것마다 이름을 <경로>.moved-%s로 바꿈(지우지 않음)", stamp)
		say("%s", line)
		ctlAfterSay(to)
		say("dry-run — 아무것도 바꾸지 않았다")
		return 0
	}
	tf, err := os.CreateTemp("", "hc-fill-handoff-*.tar")
	if err != nil {
		fmt.Fprintf(os.Stderr, "hc-fill: 묶음 임시 파일: %v\n", err)
		return 1
	}
	defer os.Remove(tf.Name()) // 보낸 묶음의 이 기계 쪽 임시 사본(상태 원본은 그대로)
	defer tf.Close()
	h, cw := sha256.New(), &ctlCount{}
	if err := ctlTar(io.MultiWriter(tf, h, cw), items, cm); err != nil {
		fmt.Fprintf(os.Stderr, "hc-fill: 상태를 묶지 못했다 — 이 기계 상태는 그대로다: %v\n", err)
		return 1
	}
	if _, err := tf.Seek(0, io.SeekStart); err != nil {
		fmt.Fprintf(os.Stderr, "hc-fill: 묶음 임시 파일: %v\n", err)
		return 1
	}
	size, sha := cw.n, hex.EncodeToString(h.Sum(nil))
	var rels []string
	for _, it := range items {
		rels = append(rels, it.rel)
	}
	// 조각마다 hc exec -i(한 번 한도 8MB — controlxfer.go), --timeout은 hc exec 상한 600초(그 위는 hc가 거절)
	if rc := ctlSend(to, tf, size, sha, stamp, rels); rc != 0 {
		fmt.Fprintln(os.Stderr, ctlFailText(to, rc, stamp))
		ctlJot(to, "결과", fmt.Sprintf("실패(종료 %d) — 이 기계 상태 그대로", rc), "", "")
		return 1
	}
	for _, it := range items {
		if err := os.Rename(it.src, it.src+".moved-"+stamp); err != nil {
			fmt.Fprintf(os.Stderr, "hc-fill: %s는 받았으나 이 기계 사본의 이름을 바꾸지 못했다: %v — 두 곳에 상태가 있다. 설정 줄을 바꾸기 전에 이 사본을 손으로 치운다\n", to, err)
			return 1
		}
	}
	// 넘김 표식: 빈 대기열 폴더 안 파일 하나(DATA/handed-off). 폴더는 폴더라 이 기계에서 도는 레인 쪽 파일(runs·reports·verdicts·after.tsv)은
	// 그대로 쓰고, 대기열 명령은 입구 ctlGate가 표식을 보고 막는다(지휘 t3yx 결정 — 감사 atpasb9 중간 2·atpat2b 중간 1). 되돌려 받으면
	// ctlRecv가 폴더째 .before-로 비켜 표식이 사라진다
	mark := fmt.Sprintf("제어 기계를 %s로 넘겼다(%s). 다음: 설정 %s의 local %s 줄을 local %s로 바꿔 모든 기계에 맞춘다. 되돌리기: %s",
		to, stamp, CONF, LOCAL, to, ctlUndoText(from, to))
	if back {
		mark = fmt.Sprintf("제어 기계 상태를 %s로 돌려보냈다(%s). 설정은 그대로(local %s) — 바꿀 것 없다. 다시 넘기려면 %s에서 hc-fill control handoff %s", to, stamp, to, to, from)
	}
	err = os.MkdirAll(DATA, 0o755)
	if err == nil {
		err = os.WriteFile(ctlMarkPath(), []byte(mark+"\n"), 0o644)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "hc-fill: 넘김 표식을 못 씀(%v) — 설정 줄을 바꾸기 전에 이 기계에서 대기열 명령을 치지 않는다\n", err)
	}
	// 넘김 끝 줄은 이 기계 새 일지에(옛 일지는 묶음째 갔다 — 그 기계 일지에는 「시작」)
	ctlJot(to, "결과", "됨", "hc-fill control handoff "+from+" ("+to+"에서)", fmt.Sprintf("%d바이트 sha256 %s", size, sha))
	say("넘김 끝: %d곳 %d바이트 sha256 %s → %s", len(items), size, sha, to)
	say("이 기계 사본: 이름 끝에 .moved-%s, 넘김 표식 %s", stamp, ctlMarkPath())
	say("%s", line)
	ctlAfterSay(to)
	if back {
		say("다음: %s에서 대기열 지킴이를 다시 띄운다(설정은 그대로)", to)
		return 0
	}
	say("다음: 이 기계의 대기열 지킴이는 내린 채로 두고, 설정 줄을 바꿔 깐 뒤 %s에서 대기열 지킴이를 띄운다. 그때까지 이 기계의 대기열 명령은 표식에 막힌다(75). 되돌리기: %s", to, ctlUndoText(from, to))
	return 0
}

// ctlUndoText: 넘긴 뒤 되돌리는 법 — 같은 명령을 반대로. 설정 local을 이미 바꿨으면 되돌린 뒤 local도 옛 이름으로
func ctlUndoText(from, to string) string {
	return fmt.Sprintf("%s에서 hc-fill control handoff %s — 설정 local을 바꾸기 전이면 그것뿐, 바꾼 뒤면 이어서 local을 %s로 되돌려 모든 기계에 맞춘다", to, from, from)
}

// ctlLiveText: 넘김을 막는 줄의 글(없으면 빈 글) — 「<이 기계>·<받는 기계>에 떠 있는 줄 n개(…) · 모름 n줄(…)」, 이름은 앞 다섯과 「외 N」
func ctlLiveText(from, to string, live, unk []string) string {
	names := func(xs []string) string {
		if len(xs) <= 5 {
			return strings.Join(xs, ",")
		}
		return strings.Join(xs[:5], ",") + fmt.Sprintf(" 외 %d", len(xs)-5)
	}
	var p []string
	if len(live) > 0 {
		p = append(p, fmt.Sprintf("떠 있는 줄 %d개(%s)", len(live), names(live)))
	}
	if len(unk) > 0 {
		p = append(p, fmt.Sprintf("모름 %d줄(%s)", len(unk), names(unk))) // 떠 있는 것으로 센다 — 모를 때 넘기면 안 된다
	}
	if len(p) == 0 {
		return ""
	}
	return from + "·" + to + "에 " + strings.Join(p, " · ")
}

// ctlMarkPath: 넘김 표식 자리(대기열 폴더 안)
func ctlMarkPath() string { return DATA + "/handed-off" }

// ctlMark: 넘김 표식의 글(없으면 빈 글)
func ctlMark() string {
	b, err := os.ReadFile(ctlMarkPath())
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}
