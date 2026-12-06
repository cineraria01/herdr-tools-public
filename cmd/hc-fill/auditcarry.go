package main

// 감사 한 바퀴가 헛돌지 않게(ht-audit-no-waste, 2026-11-30 — 레인이 앞 판정을 받기 전에 다시 완료를 보고하거나 rebase만 한 판을 다시
// 올리면 새 감사가 같은 지적을 다시 내고, 그 차수가 audit_max에 들어 지휘 판단으로 넘어왔다). docs/hc-fill/audit.md 「헛돌지 않게」.
//   - 앞 판정이 레인에 닿기 전(수거 표시 전)의 새 완료: 새 감사 없이 앞 판정을 그 새 완료에 이어 써서 먼저 전한다(통과는 레인 몫이 같을 때만)
//   - 앞 감사가 본 판과 레인 몫이 같은 새 완료(기준만 옮긴 rebase 등): 새 차수 없이 앞 판정을 이어 쓴다 — 같은지는 승인 착지의 두 확인
//     (승인 patch-id = 레인 기계의 hc-lane patch-id → gitx.PatchID, 그리고 내용 = 앞 커밋을 새 갈래점에 합친 트리 == 새 커밋 트리)
//   - 지적을 가져간(수거) 뒤에는 그 뒤의 완료만 새 차수를 연다. audit_max 셈은 레인이 수거한 지적 판정 수(이어 쓴 차수는 출처 하나로).
//     레인이 이미 새 완료를 적은 뒤 온 판정은 상한·못 읽음으로 지휘에 보내지 않는다(aStale — ht-audit-carry-safe, 2026-12-01)

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// 이어 쓴 차수는 16칸 carry=<출처 차수 ID>. 같은 출처를 레인이 이만큼 수거했는데 레인 몫이 그대로면 더 잇지 않고 새 감사(지금 셈으로 상한)
const carryTakenMax = 2

// auCarryFrom: 차수의 판정 출처 — 이어 쓴 차수면 carry=, 아니면 그 차수
func auCarryFrom(r Row) string {
	if c := flagVal(r.F(atFlags), "carry"); c != "" {
		return c
	}
	return r.F(atID)
}

// auRunRows <레인> <실행> <주소>: 그 레인 실행의 차수 줄(기록 차례)
func auRunRows(n, run, la string) []Row {
	var o []Row
	for _, r := range readRows(AT) {
		if r.NF() >= atNF && r.F(atLane) == n && r.F(atRun) == run && r.F(atAddr) == la {
			o = append(o, r)
		}
	}
	return o
}

// auNextRound <레인> <실행>: 새 차수의 차수 번호(이어 쓴 차수는 출처 하나로 센다)와 지적 수(그 실행에서 레인이 수거한 지적 판정 — audit_max 셈)
func auNextRound(n, run string) (rnd, afx string) {
	src, fix := map[string]bool{}, map[string]bool{}
	for _, r := range readRows(AT) {
		if r.NF() < atNF || r.F(atLane) != n || r.F(atRun) != run {
			continue
		}
		c := auCarryFrom(r)
		src[c] = true
		if r.F(atState) == "taken" && r.F(atVerdict) == "fix" {
			fix[c] = true
		}
	}
	return strconv.Itoa(len(src) + 1), strconv.Itoa(len(fix))
}

const (
	shaUnk = iota // 모름(다음 바퀴에)
	shaOK
	shaNone // 그 작업 트리에 그 커밋이 없다
)

// auSha40 <기계> <작업 트리> <짧은 sha>: 완료 sha를 40자로 — rev-parse 종료 1에 오류 출력이 없을 때만 없음, 그 밖은 모름
func auSha40(m, cw, s string) (string, int) {
	var so string
	var rc int
	if m == LOCAL { // 이 기계: git을 바로(sh 안의 git은 상한을 못 받는다 — Fable F3·아스트라 E01). 같은 셋 가름
		d := cw
		if strings.HasPrefix(d, "~/") {
			d = HOME + d[1:]
		}
		e, r := Cmd{Name: "git", Args: []string{"-C", d, "rev-parse", "--verify", "--quiet", s + "^{commit}"}, Err: errMerge}.Run()
		switch e = strings.TrimSpace(e); {
		case r == 0:
			so = "OK " + e
		case r == 1 && e == "":
			so = "NONE"
		default:
			rc = 2
		}
	} else {
		so, rc = onm(nil, m, `e=$(git -C "$d" rev-parse --verify --quiet "$1^{commit}" 2>&1); r=$?; if [ $r = 0 ]; then echo "OK $e"; elif [ $r = 1 ] && [ -z "$e" ]; then echo NONE; else exit 2; fi`, cw, s)
	}
	if rc != 0 {
		return "", shaUnk
	}
	switch so = sub(so); {
	case so == "NONE":
		return "", shaNone
	case strings.HasPrefix(so, "OK ") && sha40Re.MatchString(strings.TrimPrefix(so, "OK ")):
		return strings.TrimPrefix(so, "OK "), shaOK
	}
	return so, shaUnk
}

var patchRe = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64}|-)$`)

// sSameChange: 레인 기계에서 두 커밋($1 앞·$2 새)의 레인 몫을 기준 $3에 대어 견준다. 찍는 것 OLD(옛 판 hc-lane) · 「<앞 patch-id> <새 patch-id>」
// (다름) · 「… same|tree」(patch-id가 같을 때 내용 대조 — 앞 커밋을 새 커밋의 갈래점에 3-way로 합친 트리가 새 커밋 트리와 같으면 same,
// 다르거나 합치기 충돌이면 tree). 모름은 종료 75
const sSameChange = `cd "$d" || exit 75
case "$(hc-lane -h 2>&1)" in *"hc-lane patch-id "*) ;; *) echo OLD; exit 0 ;; esac
a=$(hc-lane patch-id "$1" "$3") || exit 75; b=$(hc-lane patch-id "$2" "$3") || exit 75
[ "$a" = "$b" ] || { echo "$a $b"; exit 0; }
fa=$(git merge-base "$1" "$3") && fb=$(git merge-base "$2" "$3") && tb=$(git rev-parse --verify --quiet "$2^{tree}") || exit 75
t=$(git merge-tree --write-tree --no-messages --merge-base="$fa" "$fb" "$1" 2>/dev/null); r=$?
case $r in 0) if [ "$t" = "$tb" ]; then echo "$a $b same"; else echo "$a $b tree"; fi ;; 1) echo "$a $b tree" ;; *) exit 75 ;; esac`

// auSameChange <기계> <작업 트리> <프로젝트> <레인> <앞 sha40> <새 sha40>: 레인 몫 변경이 같은가 — 승인 착지가 보는 두 가지를 그 기계에서
// (sSameChange): ① 승인 patch-id(hc-lane patch-id — 승인 착지와 같은 갈래점·gitx.PatchID)가 같고 ② 내용이 같다(합친 트리 — 착지
// lverdictCheck와 같은 merge-tree 대조). patch-id(--stable)는 공백·줄 위치를 지우고 세니 ①만으로는 띄어쓰기만 바꾼 판·줄을 옮긴 판이 같다고
// 나온다(2026-12-01 재감사 M7 — 그 판에 통과가 이어져 감사 없이 착지할 수 있었다). 기준은 감사 지시문의 origin/{base}와 같은 값(쌓아 띄운
// 레인은 선행 커밋 P — stackRefAt).같지 않거나 모르면 거짓(그 까닭) — 부르는 쪽은 지금처럼 새 감사로 간다(옛 판 hc-lane은 patch-id를 몰라
// -h 도움말로 먼저 가린다 — 모르는 첫 인자는 레인 띄우기로 읽히니 부르지 않는다)
func auSameChange(m, cw, p, n, a, b string) (bool, string) {
	ref, ok := abase(p, m)
	if !ok {
		return false, "기본 가지 조회 실패"
	}
	ref = stackRefAt(m, cw, n, ref, b)
	o, rc := onm(nil, m, sSameChange, cw, a, b, ref)
	f := strings.Fields(sub(o))
	switch {
	case rc == 0 && len(f) == 1 && f[0] == "OLD":
		return false, m + " 의 hc-lane이 patch-id를 모른다(옛 판)"
	case rc != 0 || len(f) < 2 || len(f) > 3 || !patchRe.MatchString(f[0]) || !patchRe.MatchString(f[1]):
		return false, "레인 몫 patch-id를 못 구했다(" + m + ")"
	case f[0] != f[1]:
		return false, "레인 몫이 바뀜(patch-id " + head(f[0], 12) + " → " + head(f[1], 12) + ")"
	case len(f) != 3 || (f[2] != "same" && f[2] != "tree"):
		return false, "레인 몫 내용(트리)을 견주지 못했다(" + m + ")"
	case f[2] != "same":
		return false, "레인 몫이 바뀜(patch-id는 같고 내용(트리)이 다름 — 띄어쓰기·줄 자리)"
	}
	return true, "레인 몫 같음(patch-id " + head(f[0], 12) + ", 트리 같음)"
}

// auCarry <출처 차수 줄> <새 sha40> <까닭> <상태>: 출처 판정을 그 실행의 새 완료에 이어 쓴 차수를 연다(새 감사 없음) — 상태 deliver는 레인에
// 전하고, coord는 상한 등으로 지휘에 넘긴 차수라 줄만 남긴다(지휘 판단을 기다림 — 다음 바퀴가 같은 sha를 다시 묻지 않게). 같은 차수 번호·
// 지적 수·판정·보고, 16칸 carry=<출처>·at=<이어 쓴 그 완료 사건 시각(초)>(같은 커밋 다시 완료를 가르는 데 — auUnaudited)와 보류 표시
// (held·hw — 같은 까닭의 알림이 새 ID로 또 가지 않게). hml·lows는 싣지 않는다(앞 차수 자리와 낮음 후속은 출처 차수가 맡는다). 같은 실행에
// 그 sha 차수가 이미 있으면 그대로(두 번째 실행). 참 = 있음
func auCarry(src Row, s40, why, st, le string) bool {
	for _, r := range auRunRows(src.F(atLane), src.F(atRun), src.F(atAddr)) {
		if r.F(atSHA) == s40 {
			return true
		}
	}
	c := auCarryFrom(src)
	if dry {
		fmt.Println(P + "이어 쓸 판정 " + c + " → " + src.F(atLane) + " " + head(s40, 8) + " (" + why + ")")
		return true
	}
	aid := newid("a")
	for arow(aid) != nil || exists(DATA+"/briefs/audit/"+aid+".md") {
		aid = newid("a")
	}
	if appendLine(DATA+"/audit-proj.tsv", aid+"\t"+aproj(src.F(atID))) != nil {
		return false
	}
	fl := "carry=" + c
	if t, err := time.Parse("2006-01-02T15:04:05Z", evF(le, evTime)); err == nil && t.Unix() > 0 {
		fl += ",at=" + strconv.FormatInt(t.Unix(), 10)
	}
	if inlist("held", dash(src.F(atFlags))) {
		fl += ",held"
	}
	if hw := flagVal(src.F(atFlags), "hw"); hw != "" {
		fl += ",hw=" + hw
	}
	if aadd(aid, src.F(atLane), src.F(atRound), src.F(atRun), s40, src.F(atMach), src.F(atAddr), st, src.F(atFixes), src.F(atVerdict),
		"0", "0", "-", "-", "0", fl, auRest(src, atNote)) != nil {
		return false
	}
	if st == "coord" {
		fmt.Printf("감사 안 엶 %s ← %s %s (%s번째 지휘로 넘긴 차수, %s → %s, %s) — 지휘 판단을 기다린다\n", aid, c, src.F(atLane), src.F(atRound),
			head(src.F(atSHA), 8), head(s40, 8), why)
		return true
	}
	fmt.Printf("판정 이어 씀 %s ← %s %s (%s번째 %s, %s → %s, %s) — 새 감사 없음\n", aid, c, src.F(atLane), src.F(atRound), src.F(atVerdict),
		head(src.F(atSHA), 8), head(s40, 8), why)
	return true
}

// aCover <새 완료 사건>: 판정을 둔(deliver) 차수의 레인이 수거 전에 새 완료를 적었다(aDeliver). 지적은 레인이 아직 못 봤으니 그 새 완료에
// 이어 써서 먼저 전하고, 통과는 레인 몫이 같을 때만 잇는다. 통과인데 레인 몫이 바뀌었거나 모르면 지금처럼 취소하고 새 차수(aOpen).
// 그 커밋을 모르면 이 바퀴는 아무것도 안 한다
func aCover(le string) {
	cw := laneCwd(auPa, aproj(auAid), auAm, auLn)
	s40, st := auSha40(auAm, cw, evF(le, evSHA))
	if st == shaUnk {
		fmt.Println("판정 이어 쓰기 미룸 " + auAid + ": 새 완료 " + evF(le, evSHA) + " 를 풀지 못했다")
		return
	}
	why, carry := "앞 판정이 레인에 닿기 전에 새 완료", st == shaOK && auAv == "fix"
	if st == shaOK && (!carry || auditCarryFixSame()) {
		carry, why = auSameChange(auAm, cw, aproj(auAid), auLn, auSha, s40)
	}
	if aVoid(auAid, auLn, auAm) != avVoid { // 레인이 먼저 받았으면 aVoid가 수거로 닫는다 — 그 뒤 완료는 aOpen이 본다
		return
	}
	if carry && !auCarry(arow(auAid), s40, why, "deliver", le) {
		return
	}
	aupd(auAid, cv{atState, "superseded"})
	if !carry {
		fmt.Println("판정 취소 " + auAn + ": " + auLn + " 이 수거 전에 새 완료를 적었다(" + why + ") — 새 차수로")
	}
}

// aStale <새 완료 사건> <판정 줄을 읽었나>: 감사 중(queued)에 레인이 새 완료를 적은 차수의 판정을 받기 전에(aQueued). 참 = 받는다(뒤의
// aCover가 새 완료에 이어 쓴다). 레인이 보지 못한 판정은 상한에 들지 않으니(부르는 쪽이 상한을 세지 않는다) 지적은 늘 받고, 못 읽은 판정
// 줄은 버린다(이을 판정이 없다 — 지휘 알림 없이 새 완료로 새 차수). 통과는 레인 몫이 같을 때만 받고, 아니면 판정 수·낮음을 적기 전에
// 버린다(낮음 후속·PR 승인으로 새지 않게 — 재감사 L8). 버림·미룸은 거짓(미룸은 다음 바퀴에 같은 판정을 다시 본다). 2026-12-01 재감사
// M6: 상한 판정이 새 완료 확인보다 먼저 와 지휘 알림과 새 감사가 같은 바퀴에 함께 나갔다
func aStale(le string, read bool) bool {
	why := "판정 줄을 못 읽음"
	if read && auAv != "pass" {
		return true
	}
	if read {
		cw := laneCwd(auPa, aproj(auAid), auAm, auLn)
		s40, st := auSha40(auAm, cw, evF(le, evSHA))
		if st == shaUnk {
			fmt.Println("감사 판정 미룸 " + auAn + ": 새 완료 " + evF(le, evSHA) + " 를 풀지 못했다")
			return false
		}
		why = "새 완료 커밋이 작업 트리에 없다"
		if st == shaOK {
			var same bool
			if same, why = auSameChange(auAm, cw, aproj(auAid), auLn, auSha, s40); same {
				return true
			}
		}
	}
	if dry {
		fmt.Println(P + "버릴 판정 " + auAn + " (" + why + ")")
		return false
	}
	aupd(auAid, cv{atState, "superseded"})
	fmt.Println("판정 버림 " + auAn + ": " + auLn + " 이 판정 전에 새 완료(" + head(evF(le, evSHA), 8) + ")를 적었다(" + why + ") — 새 차수로")
	return false
}

// auLastTaken <레인> <주소>: 그 실행(PRUN)의 마지막 차수가 판정을 가진 끝 차수 — 레인이 수거한 판정(지적·통과), 또는 상한 등으로 지휘에
// 넘긴 차수(coord, 판정 수 hml이나 이어 쓴 출처가 있음)면 그 줄과 실행의 차수 줄들
func auLastTaken(n, la string) (Row, []Row) {
	rows := auRunRows(n, PRUN, la)
	if len(rows) == 0 {
		return nil, nil
	}
	last := rows[len(rows)-1]
	switch fl := last.F(atFlags); {
	case last.F(atState) == "taken" && (last.F(atVerdict) == "fix" || last.F(atVerdict) == "pass"):
	case last.F(atState) == "coord" && (flagVal(fl, "hml") != "" || flagVal(fl, "carry") != ""):
	default:
		return nil, nil
	}
	return last, rows
}

// auSeenAt <차수 줄> [<키>]: 16칸 시각 값(초 — 기본 수거 표시 시각 seen=)을 사건 시각 꼴로(없으면 빈 값). seen=·at=은 레인 기계 시계라
// 사건 시각과 견준다
func auSeenAt(r Row, k ...string) string {
	if r == nil {
		return ""
	}
	key := "seen"
	if len(k) > 0 {
		key = k[0]
	}
	s := atoi10(flagVal(r.F(atFlags), key))
	if s <= 0 {
		return ""
	}
	return time.Unix(int64(s), 0).UTC().Format("2006-01-02T15:04:05Z")
}

// aBeforeSeen <레인> <주소> <최신 완료 사건>: 참 = 새 차수를 열지 않는다 — 그 실행의 마지막 차수가 레인이 수거한 지적이고 이 완료가 수거
// 표시 시각(seen=) 전이다(판정을 보기 전의 보고 — 판정을 본 뒤의 완료를 기다린다, 고치는 동안의 멈춤은 「수거 뒤」가 본다). seen=이 없는
// 줄(옛 줄·표시 시각을 못 읽음)은 가리지 않는다. sha를 풀기 전에 본다(고치는 동안 바퀴마다 원격 git을 부르지 않게)
func aBeforeSeen(n, la, lc string) bool {
	last, _ := auLastTaken(n, la)
	s := auSeenAt(last)
	return last != nil && last.F(atState) == "taken" && last.F(atVerdict) == "fix" && s != "" && evF(lc, evTime) < s
}

// auUnaudited <차수 줄> <최신 완료 사건>: 참 = 그 sha의 차수 줄이 있어도 그 커밋은 감사를 받은 적이 없어 새 차수를 연다(aOpen) — 이어 쓴
// 지적(carry=)을 레인이 수거한 뒤(seen= 뒤) 같은 커밋으로 다시 완료했다(고칠 것이 없다고 봄 — 앞 판정은 출처 커밋 것이다. 2026-12-01
// 재감사 M5: 새 차수가 안 열려 그 커밋이 감사 없이 판정을 기다리며 섰다). 다시 완료 = 수거 표시(seen=)와 이어 쓴 그 완료(at=, 없는 옛
// 줄은 seen=만) 둘 다보다 뒤의 완료 사건. seen=이 없으면 거짓(수거 전 원래 완료와 가를 수 없다 — 그때는 「완료 뒤 멈춤」이 본다)
func auUnaudited(r Row, lc string) bool {
	s, t := auSeenAt(r), evF(lc, evTime)
	return flagVal(r.F(atFlags), "carry") != "" && r.F(atState) == "taken" && r.F(atVerdict) == "fix" && s != "" && t > s && t > auSeenAt(r, "at")
}

// aSeenGate <레인> <주소> <sha40> …: 새 차수를 열기 전에. 참 = 열지 않는다 — 판정을 가진 끝 차수와 레인 몫이 같으면 그 판정을 이어 쓴다
// (수거한 판정은 레인에 전하고, 지휘에 넘긴 차수는 줄만 — 지휘 판단을 기다린다). 같은 출처를 carryTakenMax번 수거했으면 잇지 않음 — 새
// 감사. 그 차수 sha 자신(이어 쓴 지적을 받고 같은 커밋으로 다시 완료 — auUnaudited)에는 잇지 않는다. lc = 그 새 완료 사건
func aSeenGate(n, la, s40, p, m, cw, lc string) bool {
	last, rows := auLastTaken(n, la)
	if last == nil || last.F(atSHA) == s40 {
		return false
	}
	c, k := auCarryFrom(last), 0
	for _, r := range rows {
		if auCarryFrom(r) == c && r.F(atState) == "taken" {
			k++
		}
	}
	if k >= carryTakenMax {
		return false
	}
	same, why := auSameChange(m, cw, p, n, last.F(atSHA), s40)
	if !same {
		fmt.Println("판정 잇지 않음 " + n + " " + head(s40, 8) + ": " + why + " — 새 감사")
		return false
	}
	if last.F(atState) == "coord" {
		return auCarry(last, s40, why, "coord", lc)
	}
	return auCarry(last, s40, why+", 수거 뒤", "deliver", lc)
}

// auCarryNote: 이어 쓴 차수를 깨우는 글 꼬리(아니면 빈 값)
func auCarryNote() string {
	if c := flagVal(auAfl, "carry"); c != "" {
		return "앞 감사 " + c + " 의 판정을 이 커밋에 이어 씀(새 감사 없음)"
	}
	return ""
}
