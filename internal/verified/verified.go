// Package verified: 「이 트리는 저장소 검증을 통과했다」 원격 기록(merger-spec, 2026-11-22 사용자 「넣기 — 지금 바로」).
//
// 기록 = 원격 참조 refs/herdr/verified/<트리 SHA> → 커밋 하나. 그 커밋의 트리가 곧 검증한 트리이고(그래서 트리 객체가 원격에 남는다),
// 제목은 「herdr-verified tree=<트리> script=<검증 스크립트 blob> tool=<툴체인 열쇠> machine=<기계> at=<유닉스 초>」. 부모는 없다.
// 병합기의 추측 검증(cmd/hc-merger spec*.go)이 검증 기계에서 통과하면 쓰고, 착지(hc-lane land, HERDR_MERGER=1)가 같은 트리·같은 검증
// 스크립트 blob·같은 툴체인 열쇠(Tool)의 기록이 있을 때만 HERDR_VERIFIED_TREE=<트리>를 검증에 넘긴다. 건너뛸지는 저장소 검증 스크립트가 정한다 —
// 그 스크립트가 지금 HEAD^{tree}가 그 값과 같고 작업 트리가 깨끗할 때만 건너뛴다(docs/hc-lane/merger-spec-verify.md).
// 결과는 셋(gitx.State): 있음 · 없음 · 모름(git 실패 — 모름이면 건너뛰지 않는다).
package verified

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/gitx"
	"herdr-tools/internal/proc"
	"herdr-tools/internal/shx"
)

const (
	Prefix = "refs/herdr/verified/"
	Script = ".claude/herdr-verify.sh"
	KeyEnv = "HERDR_VERIFY_KEY" // 검증 스크립트 열쇠 모드(Tool)
	NoKey  = "-"                // 열쇠 모드가 없는 스크립트의 통과 기록 tool 칸 — 건너뛰기에 쓰지 않는다
	head   = "herdr-verified"
)

// Rec: 기록 한 건. Tool이 빈 값이면 옛 꼴(열쇠 없음 — 건너뛰기에 쓰지 않는다)
type Rec struct {
	Tree, Script, Tool, Machine string
	At                          int64
}

// Message: 기록 커밋의 제목
func (r Rec) Message() string {
	return fmt.Sprintf("%s tree=%s script=%s tool=%s machine=%s at=%d", head, r.Tree, r.Script, r.Tool, r.Machine, r.At)
}

// Parse: 제목(첫 줄)을 읽는다. 꼴이 틀리면 ok=false. 옛 꼴(tool 칸 없음, 칸 다섯)도 읽고 Tool은 빈 값
func Parse(msg string) (Rec, bool) {
	line, _, _ := strings.Cut(msg, "\n")
	f := strings.Fields(line)
	if len(f) != 5 && len(f) != 6 || f[0] != head {
		return Rec{}, false
	}
	var r Rec
	seen := map[string]bool{}
	for _, kv := range f[1:] {
		k, v, _ := strings.Cut(kv, "=")
		if seen[k] {
			return Rec{}, false
		}
		seen[k] = true
		switch k {
		case "tree":
			r.Tree = v
		case "script":
			r.Script = v
		case "tool":
			if v == "" {
				return Rec{}, false
			}
			r.Tool = v
		case "machine":
			r.Machine = v
		case "at":
			n, err := strconv.ParseInt(v, 10, 64)
			if err != nil {
				return Rec{}, false
			}
			r.At = n
		default:
			return Rec{}, false
		}
	}
	return r, seen["at"] && sha(r.Tree) && sha(r.Script) && r.Machine != ""
}

func sha(s string) bool {
	return (len(s) == 40 || len(s) == 64) && strings.Trim(s, "0123456789abcdef") == ""
}

// ScriptBlob: 그 트리의 검증 스크립트 blob. 스크립트가 없으면 없음
func ScriptBlob(dir, tree string, stderr io.Writer) (string, gitx.State) {
	return blobIn(dir, tree, Script, stderr)
}

// blobIn: 그 트리의 경로 하나의 blob. 경로가 없으면 없음, 트리가 없거나 git 실패는 모름
func blobIn(dir, tree, path string, stderr io.Writer) (string, gitx.State) {
	o, rc := gitx.Out(dir, stderr, "rev-parse", "-q", "--verify", tree+":"+path)
	if rc == 128 || rc == 1 {
		// 트리는 있는데 그 경로가 없다(rev-parse가 128) — 트리 자체가 있는지 다시 본다(없는 트리를 「스크립트 없음」으로 읽지 않게)
		if gitx.Run(dir, nil, nil, "cat-file", "-e", tree+"^{tree}") == 0 {
			return "", gitx.No
		}
		return "", gitx.Unknown
	}
	return o, gitx.Probe(o, rc)
}

// Tool: 그 트리의 검증 결과를 트리·스크립트 밖에서 바꾸는 입력의 열쇠(ht-verified-key — 빌드 캐시 열쇠 꼴: Bazel·Go 빌드 캐시처럼
// 결과에 영향을 주는 입력을 열쇠에 넣고, 나이로 만료하지 않는다). 열쇠는 검증 환경을 꾸리는 곳 — 그 트리의 검증 스크립트 — 가 낸다
// (2026-12-03 지휘 결정 「검증 스크립트가 열쇠를 냄」: 바깥에서 폴더·GOTOOLCHAIN을 짐작하면 검증이 실제 쓴 판과 어긋났다, 감사 atpg7hm·atpgak7).
// 「열쇠 모드 계약」(docs/hc-lane/merger-spec-verify.md): 스크립트 본문에 KeyEnv 글자가 있고, 환경 KeyEnv=1로 부르면 검증 환경을 꾸린 뒤
// 빈칸 없는 한 줄을 찍고 0으로 끝난다. 그 트리의 맨 위 파일(1MiB 이하 일반 파일)과 스크립트만 둔 임시 폴더에서, 그 기계의 검증 셸 환경
// (shx.ZX — 병합기 shellCmd와 같은 길)으로 부른다 — 꺼내 둔 커밋과 상관없이 열쇠는 「트리·기계」만으로 정해진다.
// 본문에 KeyEnv가 없으면(옛 판·다른 저장소) 부르지 않고 없음 — 부르면 전체 검증이 돈다. 불렀는데 실패·꼴 틀림이면 모름.
// 로그인 셸이 앞에 섞는 출력은 스크립트 바로 앞 시작 표식(keyBegin)으로 떼고, 그 뒤 끝 표식(shx.Tail·Cut) 앞 줄은 keyLines가 읽는다
func Tool(dir, tree string, stderr io.Writer) (string, gitx.State) {
	sb, st := ScriptBlob(dir, tree, stderr)
	if st != gitx.Yes {
		return "", gitx.Unknown // 부르는 쪽(look·Record)이 스크립트 있음을 먼저 본다 — 여기 오면 git 실패
	}
	src, st := keyMode(dir, sb, stderr)
	switch st {
	case gitx.Unknown:
		return "", gitx.Unknown
	case gitx.No:
		fmt.Fprintf(stderr, "verified: 이 트리의 %s 에 열쇠 모드(%s)가 없다 — 열쇠 없음(건너뛰지 않는다)\n", Script, KeyEnv)
		return "", gitx.No
	case gitx.Yes:
	}
	tmp, err := os.MkdirTemp("", "herdr-verified-key-")
	if err != nil {
		fmt.Fprintf(stderr, "verified: 열쇠 임시 폴더를 못 만들었다(%v) — 모름\n", err)
		return "", gitx.Unknown
	}
	defer os.RemoveAll(tmp)
	if !topFiles(dir, tree, tmp, stderr) || os.MkdirAll(tmp+"/.claude", 0o755) != nil ||
		os.WriteFile(tmp+"/"+Script, src, 0o755) != nil {
		fmt.Fprintln(stderr, "verified: 열쇠 임시 폴더를 못 채웠다 — 모름")
		return "", gitx.Unknown
	}
	c := exec.Command("sh", "-c", shx.ZX, "herdr-verified", tmp, "1", "sh", "-c",
		shx.Tail("printf '"+keyBegin+"\\n'; "+KeyEnv+"=1 bash "+Script+" </dev/null || exit 1"))
	c.Dir, c.Stderr = tmp, stderr
	o, err := proc.OutputMax(c, 2*time.Minute)
	out, ok := shx.Cut(string(o), proc.Code(err))
	k := keyLines(out)
	if !ok || k == "" || k == NoKey {
		fmt.Fprintf(stderr, "verified: 열쇠 모드 출력을 못 읽었다(%v, %q) — 모름\n", err, o)
		return "", gitx.Unknown
	}
	return k, gitx.Yes
}

// keyMode: 검증 스크립트 blob 본문과, 그 본문에 열쇠 모드(KeyEnv 글자)가 있나. 못 읽으면 모름
func keyMode(dir, blob string, stderr io.Writer) ([]byte, gitx.State) {
	var src bytes.Buffer
	if gitx.Run(dir, &src, stderr, "cat-file", "blob", blob) != 0 {
		return nil, gitx.Unknown
	}
	if !bytes.Contains(src.Bytes(), []byte(KeyEnv)) {
		return src.Bytes(), gitx.No
	}
	return src.Bytes(), gitx.Yes
}

// keyBegin: 스크립트를 부르기 바로 앞에 찍는 표식(\036 — 사람이 쓰는 글에 없다). 로그인 셸이 그 앞에 섞는 출력을 떼어 낸다
const keyBegin = "\\036herdr-key-begin"

// keyLines: 끝 표식 앞, 마지막 시작 표식 뒤의 열쇠 줄들 — 빈칸 없는 줄(계약의 꼴)을 차례대로 「/」로 잇는다. 여러 줄 판(런타임마다
// 한 줄)의 앞 줄을 잃지 않게(ht-full-audit-fix — 옛 판은 마지막 줄만). 빈칸 든 줄은 bash 시작 파일(BASH_ENV) 등이 섞은 글이라 거른다.
// 시작 표식이 없으면 빈 값(모름)
func keyLines(out string) string {
	i := strings.LastIndex(out, "\036herdr-key-begin\n")
	if i < 0 {
		return ""
	}
	var ks []string
	for _, l := range strings.Split(out[i+len("\036herdr-key-begin\n"):], "\n") {
		if l = strings.TrimSpace(l); l != "" && len(strings.Fields(l)) == 1 {
			ks = append(ks, l)
		}
	}
	return strings.Join(ks, "/")
}

// topFiles: 그 트리의 맨 위 일반 파일(1MiB 이하 — 판을 정하는 파일: go.mod·package.json·.tool-versions 등)을 to에 꺼낸다
func topFiles(dir, tree, to string, stderr io.Writer) bool {
	var ls bytes.Buffer
	if gitx.Run(dir, &ls, stderr, "ls-tree", "-z", "-l", tree) != 0 {
		return false
	}
	for _, e := range strings.Split(strings.TrimSuffix(ls.String(), "\x00"), "\x00") {
		meta, name, ok := strings.Cut(e, "\t")
		f := strings.Fields(meta)
		if !ok || len(f) != 4 || f[1] != "blob" || f[0] != "100644" && f[0] != "100755" {
			continue
		}
		if n, err := strconv.Atoi(f[3]); err != nil || n > 1<<20 {
			continue
		}
		var b bytes.Buffer
		if gitx.Run(dir, &b, stderr, "cat-file", "blob", f[2]) != 0 || os.WriteFile(to+"/"+name, b.Bytes(), 0o644) != nil {
			return false
		}
	}
	return true
}

// Lookup: 원격 기록을 찾는다. 있음은 기록 커밋의 트리가 tree이고 제목이 맞고 script가 그 트리의 검증 스크립트 blob이고
// tool이 이 기계에서 읽은 열쇠(Tool)와 같을 때뿐. 기록이 있는데 맞지 않거나 옛 꼴(tool 없음)이면 없음(그 트리를 다시 검증한다),
// 열쇠를 못 읽으면 모름(건너뛰지 않는다)
func Lookup(dir, tree string, stderr io.Writer) (Rec, gitx.State) {
	r, _, st := look(dir, tree, "", false, stderr)
	return r, st
}

// PassedRec: Passed와 같되 통과한 기록(Rec)도 돌려준다 — 호출자가 r.Tool == NoKey(열쇠 모드 없는 저장소 — 추측 통과는 서되
// 착지가 검증을 건너뛰지 못함)를 git 호출을 늘리지 않고 가를 수 있게 한다.
func PassedRec(dir, tree string, stderr io.Writer) (Rec, gitx.State) {
	r, _, st := look(dir, tree, "", true, stderr)
	return r, st
}

// Passed: 병합기의 「추측 통과」 판정(cmd/hc-merger specLoad·specNoResult — 2026-12-08 ht-crossos-verify-upprobe: 참조가 「있다」만으로
// 통과로 읽어, 리눅스 워커가 올린 기록으로 맥 병합기가 가벼운 착지를 불렀고 착지가 열쇠 불일치로 31분 직접 검증했다).
// Lookup이 있음이면 있음. 더해 Record 계약대로 열쇠 모드 없는 검증 스크립트의 기록(tool=NoKey)은 그 트리의 스크립트에 지금도 열쇠 모드가
// 없으면 있음(추측 통과는 서고, 착지는 Lookup이 없음이라 건너뛰지 않는다). 다른 열쇠·옛 꼴·다른 스크립트·깨진 기록은 없음, 못 읽으면 모름
func Passed(dir, tree string, stderr io.Writer) gitx.State {
	_, st := PassedRec(dir, tree, stderr)
	return st
}

// look: Lookup·Passed 본체. key가 빈 값이면 여기서 Tool로 읽는다(기록이 있을 때만 — 없는 트리에 셸을 띄우지 않는다).
// noKey면 열쇠 모드 없는 스크립트의 tool=NoKey 기록도 있음(Passed). c = 원격 기록 커밋(없으면 빈 값 — 맞지 않는 기록도 c는 채운다:
// Record가 그 값을 lease로 다시 쓴다)
func look(dir, tree, key string, noKey bool, stderr io.Writer) (r Rec, c string, st gitx.State) {
	if !sha(tree) {
		return Rec{}, "", gitx.No
	}
	ls, rc := gitx.Out(dir, stderr, "ls-remote", "origin", Prefix+tree)
	if rc != 0 {
		return Rec{}, "", gitx.Unknown
	}
	c, _, _ = strings.Cut(ls, "\t")
	if c == "" {
		return Rec{}, "", gitx.No
	}
	if gitx.Run(dir, nil, nil, "cat-file", "-e", c+"^{commit}") != 0 &&
		gitx.Run(dir, nil, stderr, "fetch", "-q", "--no-write-fetch-head", "origin", Prefix+tree) != 0 {
		return Rec{}, c, gitx.Unknown
	}
	body, rc := gitx.Out(dir, stderr, "cat-file", "commit", c)
	if rc != 0 {
		return Rec{}, c, gitx.Unknown
	}
	hdr, msg, _ := strings.Cut(body, "\n\n")
	r, ok := Parse(msg)
	if !ok || r.Tree != tree || !strings.HasPrefix(hdr, "tree "+tree+"\n") {
		fmt.Fprintf(stderr, "verified: %s%s 기록 꼴이 맞지 않다 — 기록 없음으로 본다\n", Prefix, tree)
		return Rec{}, c, gitx.No
	}
	if r.Tool == "" {
		fmt.Fprintf(stderr, "verified: %s%s 는 옛 꼴 기록(툴체인 열쇠 없음) — 기록 없음으로 본다\n", Prefix, tree)
		return Rec{}, c, gitx.No
	}
	b, st := ScriptBlob(dir, tree, stderr)
	if st != gitx.Yes {
		return Rec{}, c, st
	}
	if b != r.Script {
		return Rec{}, c, gitx.No
	}
	if key == "" { // Lookup(건너뛰기 판정) — 열쇠 없는 기록·열쇠 모드 없는 스크립트는 없음, 못 읽으면 모름
		if r.Tool == NoKey && noKey {
			switch _, st := keyMode(dir, b, stderr); st {
			case gitx.No:
				return r, c, gitx.Yes
			case gitx.Yes: // 본문에 열쇠 모드가 있는데 NoKey 기록 — 맞지 않는 기록
				return Rec{}, c, gitx.No
			default:
				return Rec{}, c, gitx.Unknown
			}
		}
		if r.Tool == NoKey {
			fmt.Fprintf(stderr, "verified: %s%s 는 열쇠 모드 없는 검증 스크립트의 기록 — 기록 없음으로 본다\n", Prefix, tree)
			return Rec{}, c, gitx.No
		}
		if key, st = Tool(dir, tree, stderr); st != gitx.Yes {
			return Rec{}, c, st
		}
	}
	if r.Tool != key {
		fmt.Fprintf(stderr, "verified: %s%s 기록의 툴체인 열쇠 %s 가 여기(%s)와 다르다 — 기록 없음으로 본다\n", Prefix, tree, r.Tool, key)
		return Rec{}, c, gitx.No
	}
	return r, c, gitx.Yes
}

// Record: 기록을 원격에 만든다. 같은 열쇠의 맞는 기록이 이미 있으면 바꾸지 않는다(lease 「없음」으로 먼저 쓴다).
// 맞지 않는 기록(옛 꼴·다른 툴체인 열쇠·다른 스크립트)이 있으면 본 값 lease로 이 통과의 기록으로 다시 쓴다 — 기록은 트리마다 하나라
// 다시 쓰지 않으면 열쇠가 다른 기계의 통과가 모름이 된다. 있음 = 기록됨(또는 같은 트리의 맞는 기록이 이미 있음).
// 열쇠 모드가 없는 스크립트(Tool 없음)면 tool=NoKey로 기록한다 — 병합기의 「추측 통과」는 그대로 서고, 착지는 그 기록으로 건너뛰지 않는다
// (기록하지 않으면 병합기가 그 저장소의 모든 추측 통과를 모름으로 보고 다른 기계에 다시 맡긴다). 열쇠 모드를 못 돌리면 모름(기록하지 않는다)
func Record(dir string, r Rec, stderr io.Writer) gitx.State {
	if !sha(r.Tree) {
		return gitx.Unknown
	}
	b, st := ScriptBlob(dir, r.Tree, stderr)
	if st != gitx.Yes {
		return st // 검증 스크립트 없는 트리는 기록하지 않는다
	}
	k, st := Tool(dir, r.Tree, stderr)
	switch st {
	case gitx.Unknown:
		return gitx.Unknown
	case gitx.No:
		k = NoKey
	case gitx.Yes:
	}
	r.Script, r.Tool = b, k
	c := exec.Command("git", "commit-tree", r.Tree, "-m", r.Message())
	c.Dir = dir
	c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=herdr-verified", "GIT_AUTHOR_EMAIL=herdr-verified@localhost",
		"GIT_COMMITTER_NAME=herdr-verified", "GIT_COMMITTER_EMAIL=herdr-verified@localhost")
	var o bytes.Buffer
	c.Stdout, c.Stderr = &o, stderr
	if proc.Code(proc.Run(c)) != 0 {
		return gitx.Unknown
	}
	cm := strings.TrimSpace(o.String())
	ref := Prefix + r.Tree
	was := "" // 먼저 「없음」 lease — 맞는 기록이 이미 있으면 덮지 않는다
	for range 2 {
		if gitx.Run(dir, nil, stderr, "push", "-q", "--force-with-lease="+ref+":"+was, "origin", cm+":"+ref) == 0 {
			return gitx.Yes
		}
		// 거절이면 누가 먼저 썼거나 맞지 않는 기록이 있다 — 맞는 기록이면 있음, 못 읽으면 모름, 맞지 않으면 본 값 lease로 한 번 다시
		_, c, st := look(dir, r.Tree, k, false, stderr)
		if st != gitx.No {
			return st
		}
		if c == "" || c == was {
			return gitx.Unknown // 기록이 없거나 본 값 그대로인데 거절 — push 자체가 안 된다
		}
		was = c
	}
	return gitx.Unknown
}

// Remove: 기록을 지운다(본 값 조건). 없으면 그대로 있음
func Remove(dir, tree, was string, stderr io.Writer) bool {
	return gitx.Run(dir, nil, stderr, "push", "-q", "--force-with-lease="+Prefix+tree+":"+was, "origin", ":"+Prefix+tree) == 0
}

// FreshSh: 추측 검증(또는 워커 착지)이 진행 중인가(ht-spec-overrun — 병합기 맨 앞 기다림 상한과 병합기 상태 기록의 진행 시각이 같은
// 판정을 쓴다. 병합기만 부른다 — ht-merger-state-record부터 hc-fill은 병합기 기록만 읽는다, 지킴 cmd/hc-fill staterec_test.go). sh 본문 조각이고, 앞에서 n(분)과 k(폴더 종류 — spec 기본, 워커 착지는 land: hc-merger landon.go <클론>.land-wt/<차례 12>)를
// 정한 뒤 인자 「주소 클론 아이디8」 셋씩: <클론>.<k>-wt/<아이디8>로 시작하는 로그(<…>.log)나 작업 트리(node_modules·.git 빼고)에 n분
// 안에 쓴 파일이 있으면 그 주소 한 줄. 없는 경로의 find 오류는 「갱신 없음」 — 끝까지 오면 종료 0이라, 종료가 0이 아니면 그 기계에서
// 못 돌았다(모름). <클론>은 일꾼처럼 git 최상위(링크를 푼 경로, hc-merger specverify.go top)와 터미널 폴더 그대로 둘 다(워커 착지
// 폴더는 검증 기계 목록의 경로 그대로 — landon.go runRemote)
// ponytail: 멈춘 검증이면 작업 트리 전체를 훑는다(갱신 중이면 첫 파일에서 -quit) — 너무 느려지면 검증 스크립트가 진행 표식을 한 곳에
const FreshSh = `while [ $# -ge 3 ]; do c=$(cd "$2" 2>/dev/null && git rev-parse --show-toplevel 2>/dev/null) || c=$2; k=${k:-spec}; ` +
	`if [ -n "$(find "$c.$k-wt/$3"* "$2.$k-wt/$3"* \( -name node_modules -o -name .git \) -prune -o -type f -mmin -"$n" -print -quit 2>/dev/null)" ]; then echo "$1"; exit 0; fi; ` +
	`shift 3; done; exit 0`
