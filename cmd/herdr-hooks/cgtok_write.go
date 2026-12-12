package main

// cotenant-guard 셸 낱말 가르기 — 셸 판 awk 뒤에 더한 쓰기 명령 알아보기(ht-audit-fix-1212 H2). 셸 판은 git·sed -i·cp·mv·rm·tee·
// unlink·리다이렉트만 보아 perl -pi·truncate·dd of=·find -delete·ln -sf·rsync·patch가 남의 미커밋 파일을 덮거나 지워도 통과했다.
// 여기서 낸 줄은 모두 ext(골든 대조에서 빠지는 의도된 차이)다. 원리상 못 보는 것(python3 -c·node -e 같은 임의 코드, 변수로 받은 경로)은
// docs/herdr-hooks/hooks.md 「cotenant-guard가 못 보는 것」에 적었다

import "strings"

// dynWrite: 지우거나 옮기는 명령의 대상이 명령 치환($(…)·`…`)이나 xargs 입력이라 글자로 모른다 — DYN(동거면 막음).
// 셸 판은 rm $(…)·… | xargs rm을 대상 없음으로 읽어 통과시켰다(git add는 이미 DYN)
func (k *cgTok) dynWrite(name string) {
	if (k.subnext || k.viax) && (name == "rm" || name == "rmdir" || name == "unlink" || name == "mv" || name == "truncate" || name == "shred") {
		k.emitX("DYN", k.cwd, name+" (대상이 명령 치환·xargs 입력)")
	}
}

// moreWriters: cmd()가 따로 보지 않는 명령 가운데 파일을 덮거나 지우는 것(xon이 켜진 채 불린다 — 낸 줄은 ext)
func (k *cgTok) moreWriters(at int, name string) {
	switch name {
	case "perl":
		k.perlInPlace(at)
	case "truncate", "shred":
		k.operands(at, " -s -r -n --size --reference --iterations ")
		k.dynWrite(name)
	case "dd":
		for j := at + 1; j <= k.nt; j++ {
			if v, ok := strings.CutPrefix(k.t[j], "of="); ok {
				k.emit("WRITE", k.cwd, k.tilde(v))
			}
		}
	case "ln":
		if k.hasOpt(at, 'f', "--force") { // -f 없이는 있는 파일을 덮지 않는다
			k.nonopt(at, true)
		}
	case "rsync":
		k.rsyncWrite(at)
	case "find":
		k.findWrite(at)
	case "patch":
		k.patchWrite(at)
	}
}

// perlInPlace: perl -i(제자리 편집)일 때만 입력 파일을 WRITE. 스위치는 첫 비옵션 낱말(또는 --)까지 글자 묶음을 앞에서부터 걷는다.
// 글자마다 인자 규칙(perl 5.38.2 실측 — 이 기계에 perlrun pod가 없어 원문 대신 실행으로 확인, 감사 atpxkcs 중간 3·낮음):
// i = 제자리 편집(나머지는 백업 꼬리) · l·0 = 뒤 8진 숫자만 먹고 이어 감(-lpi·-0777pi, -0x…의 x는 -x 스위치) ·
// d = 뒤 t는 함께 먹고, 그다음이 : = 이면 나머지가 모듈, 아니면 이어 감(-dpi가 파일을 고친다) · x = 나머지가 폴더, -e·-E와 함께면
// 「No Perl script found」로 돌지 않음 · e·E·I = 나머지가 값(묶음 끝이면 다음 낱말) · m·M = 나머지가 모듈(묶음 끝이면 「Missing
// argument」로 죽음) · F·D·C·V = 나머지가 그 인자(-D는 낱말 글자 모두, -C는 유니코드 글자 — 모르는 글자면 죽음). -e·-E가 없으면
// 첫 비옵션이 스크립트 파일. 감사 atpxhk7 중간 1: sed용 ^-[A-Za-z]*i 를 그대로 써 -Mstrict·-Ilib를 -i로 읽었다
func (k *cgTok) perlInPlace(at int) {
	ip, code, xs, dead := false, false, false, false
	j := at + 1
	for ; j <= k.nt; j++ {
		o := k.t[j]
		if o == "--" {
			j++
			break
		}
		if len(o) < 2 || o[0] != '-' {
			break
		}
		end, empty := perlCluster(o)
		ip, xs = ip || end == 'i', xs || end == 'x'
		code = code || end == 'e' || end == 'E'
		dead = dead || (empty && (end == 'm' || end == 'M'))
		if empty && (end == 'e' || end == 'E' || end == 'I') {
			j++
		}
	}
	if !ip || dead || (xs && code) {
		return
	}
	if !code {
		j++ // 스크립트 파일
	}
	for ; j <= k.nt; j++ {
		k.emit("WRITE", k.cwd, k.tilde(k.t[j]))
	}
}

// perlCluster: perl 스위치 낱말 하나(-로 시작)를 걸어, 묶음을 끝낸 글자(나머지를 인자로 먹는 글자 — 없으면 0)와 그 글자가
// 묶음 끝이라 값이 비었는지. 규칙은 perlInPlace 머리 주석
func perlCluster(o string) (byte, bool) {
	for q := 1; q < len(o); q++ {
		switch c := o[q]; c {
		case 'l', '0':
			for q+1 < len(o) && o[q+1] >= '0' && o[q+1] <= '7' {
				q++
			}
		case 'd':
			if q+1 < len(o) && o[q+1] == 't' {
				q++
			}
			if q+1 < len(o) && (o[q+1] == ':' || o[q+1] == '=') {
				return c, false
			}
		case 'i', 'x', 'e', 'E', 'I', 'm', 'M', 'F', 'D', 'C', 'V':
			return c, q == len(o)-1
		}
	}
	return 0, false
}

// operands: 옵션(vals에 든 것은 값을 하나 먹는다 — 「--x=값」은 한 낱말)을 건너뛴 피연산자마다 WRITE
func (k *cgTok) operands(at int, vals string) {
	dd := false
	for j := at + 1; j <= k.nt; j++ {
		a := k.t[j]
		switch {
		case !dd && a == "--":
			dd = true
		case !dd && strings.HasPrefix(a, "-"):
			if strings.Contains(vals, " "+a+" ") {
				j++
			}
		default:
			k.emit("WRITE", k.cwd, k.tilde(a))
		}
	}
}

// hasOpt: 짧은 옵션 묶음(-sf)에 c가 있거나 긴 옵션 long이 있다(-- 앞까지)
func (k *cgTok) hasOpt(at int, c byte, long string) bool {
	for j := at + 1; j <= k.nt && k.t[j] != "--"; j++ {
		o := k.t[j]
		if o == long || (awkShortOpt.MatchString(o) && strings.IndexByte(o[1:], c) >= 0) {
			return true
		}
	}
	return false
}

// rsyncVals: 값을 다음 낱말로 받는 rsync 옵션 — rsync 3.2.8 `rsync --help`의 「=값」 긴 옵션 전부(감사 atpxkcs 낮음: --max-alloc·
// --copy-as 등이 빠져 피연산자 뒤에 오면 그 값을 받는 쪽으로 읽었다 · 값이 소문자 「e|a|c」인 --stderr도 — 감사 atpxmah 낮음 3). 「--x=값」은 한 낱말이라 따로 안 센다. 짧은 것은 rsyncWrite의 efTBM@
const rsyncVals = " --info --debug --backup-dir --suffix --confine-root --chmod --checksum-choice --block-size --rsh --rsync-path " +
	"--max-delete --max-size --min-size --max-alloc --partial-dir --usermap --groupmap --chown --timeout --contimeout " +
	"--modify-window --temp-dir --compare-dest --copy-dest --link-dest --compress-choice --compress-level --skip-compress --filter " +
	"--exclude --exclude-from --include --include-from --files-from --copy-as --address --port --sockopts --outbuf --remote-option " +
	"--out-format --log-file --log-file-format --password-file --early-input --bwlimit --stop-after --stop-at --write-batch " +
	"--only-write-batch --read-batch --protocol --iconv --checksum-seed --stderr "

// rsyncWrite: 옵션(값 먹는 것은 rsyncVals, 짧은 묶음 끝의 e·f·T·B·M·@도)을 건너뛴 피연산자 가운데 마지막(받는 쪽)을 WRITE —
// 옵션이 피연산자 뒤에 와도(rsync -a src/ ./ --delete, 감사 atpxhk7 낮음 3). 원격(기계:경로)은 이 트리가 아니다.
// --read-batch면 보내는 쪽이 묶음 파일이라 피연산자 하나가 받는 쪽(감사 atpxkcs 중간 4 — 3.2.8 실측으로 받는 쪽에 쓴다).
// -n·--dry-run·--list-only·--only-write-batch(받는 쪽을 바꾸지 않음)는 읽기만. --delete면 받는 폴더 안 파일도 지운다(폴더 판정이 본다)
func (k *cgTok) rsyncWrite(at int) {
	var ops []string
	dd, dry, rb := false, false, false
	for j := at + 1; j <= k.nt; j++ {
		o := k.t[j]
		switch {
		case !dd && o == "--":
			dd = true
		case !dd && strings.HasPrefix(o, "--"):
			name, _, eq := strings.Cut(o, "=")
			dry = dry || name == "--dry-run" || name == "--list-only" || name == "--only-write-batch"
			rb = rb || name == "--read-batch"
			if !eq && strings.Contains(rsyncVals, " "+name+" ") {
				j++
			}
		case !dd && awkShortOpt.MatchString(o):
			for q := 1; q < len(o); q++ {
				if o[q] == 'n' {
					dry = true
				}
				if strings.IndexByte("efTBM@", o[q]) >= 0 {
					if q == len(o)-1 {
						j++
					}
					break
				}
			}
		default:
			ops = append(ops, o)
		}
	}
	if l := len(ops); !dry && (l >= 2 || rb && l == 1) && !rsyncRemote(ops[l-1]) {
		k.emit("WRITE", k.cwd, k.tilde(ops[l-1]))
	}
}

// rsyncRemote: rsync의 원격 자리(기계:경로·rsync://) — 첫 / 앞에 : 가 있다
func rsyncRemote(s string) bool {
	c := strings.IndexByte(s, ':')
	return c >= 0 && (strings.IndexByte(s, '/') < 0 || c < strings.IndexByte(s, '/'))
}

// findWrite: find … -delete, 또는 -exec·-execdir·-ok·-okdir 뒤 명령이 지우거나 옮기는 것(rm·rmdir·unlink·mv·truncate·shred)이면
// 찾을 시작 경로(없으면 .)를 WRITE — 폴더라 bashWrite가 그 아래 남의 미커밋 파일을 본다. 다른 -exec 명령(grep 등)은 읽기로 둔다
func (k *cgTok) findWrite(at int) {
	j := at + 1
	for j <= k.nt && (k.t[j] == "-H" || k.t[j] == "-L" || k.t[j] == "-P" || strings.HasPrefix(k.t[j], "-O") || k.t[j] == "-D") {
		if k.t[j] == "-D" {
			j++
		}
		j++
	}
	var starts []string
	for ; j <= k.nt && !strings.HasPrefix(k.t[j], "-") && k.t[j] != "(" && k.t[j] != "!"; j++ {
		starts = append(starts, k.t[j])
	}
	del := false
	for q := j; q <= k.nt; q++ {
		switch k.t[q] {
		case "-delete":
			del = true
		case "-exec", "-execdir", "-ok", "-okdir":
			x := k.tt(q + 1)
			x = x[strings.LastIndexByte(x, '/')+1:]
			del = del || x == "rm" || x == "rmdir" || x == "unlink" || x == "mv" || x == "truncate" || x == "shred"
		}
	}
	if !del {
		return
	}
	if len(starts) == 0 {
		starts = []string{"."}
	}
	for _, s := range starts {
		k.emit("WRITE", k.cwd, k.tilde(s))
	}
}

// patchWrite: patch [옵션] [원래 파일 [패치 파일]] — 원래 파일이 있으면 그것, 없으면 패치가 고를 파일을 미리 모르니 -d 폴더(없으면
// 지금 폴더)를 WRITE(폴더 판정). -o 파일이면 결과는 그 파일에만(원래 파일은 읽기, -o - 는 표준 출력 — 감사 atpxhk7 낮음 4).
// --dry-run(GNU)과 -C·--check(BSD patch의 dry-run — 문서 기준, 맥에서 실측 못 함. GNU에는 없는 옵션이라 거기선 실패)는 읽기만
func (k *cgTok) patchWrite(at int) {
	dir, file, out := ".", "", ""
	for j := at + 1; j <= k.nt; j++ {
		o := k.t[j]
		switch {
		case o == "--dry-run" || o == "-C" || o == "--check":
			return
		case o == "-o" || o == "--output":
			out = k.tt(j + 1)
			j++
		case strings.HasPrefix(o, "--output="):
			out = o[len("--output="):]
		case len(o) > 2 && strings.HasPrefix(o, "-o"):
			out = o[2:]
		case o == "-d" || o == "--directory":
			dir = k.tt(j + 1)
			j++
		case strings.HasPrefix(o, "--directory="):
			dir = o[len("--directory="):]
		case len(o) > 2 && strings.HasPrefix(o, "-d"):
			dir = o[2:]
		case o == "-i" || o == "-r" || o == "-D" || o == "-B" || o == "-Y" || o == "-z" || o == "-V" || o == "-F" || o == "-p":
			j++
		case strings.HasPrefix(o, "-"):
		case file == "":
			file = o
		}
	}
	switch {
	case out == "-": // 표준 출력
		return
	case out != "":
		k.emit("WRITE", k.cwd, k.tilde(awkJoin(dir, out)))
		return
	case file != "":
		k.emit("WRITE", k.cwd, k.tilde(awkJoin(dir, file)))
		return
	}
	k.emit("WRITE", k.cwd, k.tilde(dir))
}
