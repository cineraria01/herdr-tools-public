package main

// 자가 점검 후보 서명을 한 뿌리로(결함 장부 열쇠 = 출처 + 서명). 자가 점검은 값을 자리 표시(<레인>·<기계>·<경로>·<sha>·N)로 가리지만
// 판 글자(Node.js v22.11.0)·임시 경로(mktemp /tmp/tmp.XXXX·macOS /var/folders/…/T/…)·GitHub 요청 ID는 그대로 두고, 줄을 잘라 서명으로 삼는다 —
// 그래서 같은 「herdr-setup.sh 실패」가 판·임시 경로·잘린 자리만 달라 여러 뿌리로 갈라졌다(ht-group-lead-hardening D-1).
// ① scSigNorm: 변하는 값만 자리 표시로(고정 길이로 자르지 않는다 — 감사 atprtzs M6: 120바이트 자르기가 원인 글이 뒤에 있는 land 실패 셋을 뭉갰다)
// ② scRoots: 잘린 꼬리만 다른 같은 뿌리(짧은 쪽이 긴 쪽의 앞부분이고 잘렸다고 보일 만큼 긺)를 먼저 본 뿌리로
// ③ scMigrate: 장부 쓰기마다 옛 줄(①② 전에 든 서명)을 맞춘 열쇠로 옮긴다(감사 atprtzs M5 — 이미 정한 결함이 새 열쇠의 「열림」으로 다시 들어왔다).
// 증거에는 받은 서명을 그대로 남긴다

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"unicode/utf8"
)

var (
	// 임시 경로 — 경로 글자 뒤가 아닌 자리에서 시작하는 /tmp/…·/var/tmp/…·/var/folders/…(앞 /private 포함)와 맨 이름 tmp.XXXXXX(mktemp 기본 꼴)
	scTmpRe = regexp.MustCompile(`(^|[^A-Za-z0-9_./-])((?:/private)?(?:/var/folders|/var/tmp|/tmp)/[^\s'"()<>,;]*|tmp\.[A-Za-z0-9]{6,})`)
	// 판 글자 후보 — 세 마디(점 둘)만 판으로 본다(1.5초·IP 네 마디는 그대로)
	scVerRe = regexp.MustCompile(`[vV]?\d+(?:\.\d+)+`)
	// GitHub 요청 ID(「Please include `C7CC:56DDA:1A2B3C:4D5E6F:65A1B2C3`」) — 16진 머리 뒤 쌍점 마디 둘 이상, 잘린 꼴도
	scReqRe = regexp.MustCompile(`\b[0-9A-F]{3,}(?::[0-9A-Za-z]+){2,}:?`)
	// 잘린 꼬리의 반쪽 자리 표시(「(<sh」)
	scHalfTag = regexp.MustCompile(`<[^<>]*$`)
)

// scCutMin: 앞부분이 같은 두 서명을 한 뿌리로 묶을 때 짧은 쪽 글(「|」 뒤, 반쪽 꼬리 뗀 것)의 최소 바이트 — 「잘렸다고 보이는」 길이.
// 자가 점검이 자른 서명 글은 표본(testdata/sample30.tsv)에서 177~196바이트였고 자리 표시로 바꾸면 더 짧아진다. 앞부분이 바이트까지 같아야
// 묶으니 서로 다른 원인(갈리는 자리가 짧은 쪽 끝보다 앞)은 이 값과 상관없이 갈린다 — 이 값은 짧은 완결 서명(「gc 실패 app」)이 더 긴 다른
// 서명의 앞부분이라는 까닭만으로 묶이지 않게 막는다
const scCutMin = 120

// scSigNorm: 서명 → 장부 서명(판 <판>, 임시 경로 <임시>, 요청 ID <요청>)
func scSigNorm(sig string) string {
	src, msg, ok := strings.Cut(sig, "|")
	if !ok {
		src, msg = "", sig
	}
	msg = scTmpRe.ReplaceAllString(msg, "$1<임시>")
	msg = scVerRe.ReplaceAllStringFunc(msg, func(v string) string {
		if strings.Count(v, ".") == 2 {
			return "<판>"
		}
		return v
	})
	msg = scReqRe.ReplaceAllString(msg, "<요청>")
	if !ok {
		return msg
	}
	return src + "|" + msg
}

// scStem: 잘린 자리를 견줄 꼴 — 끝의 반쪽 UTF-8 글자·반쪽 자리 표시·빈칸을 뗀다
func scStem(s string) string {
	for len(s) > 0 {
		r, n := utf8.DecodeLastRuneInString(s)
		if r != utf8.RuneError || n != 1 {
			break
		}
		s = s[:len(s)-1]
	}
	return strings.TrimRight(scHalfTag.ReplaceAllString(s, ""), " ")
}

// scSameRoot: 같은 뿌리 — 같거나, 같은 출처에서 짧은 쪽 꼴이 긴 쪽 꼴의 앞부분이고 짧은 쪽이 잘렸다고 보일 만큼 긺
func scSameRoot(a, b string) bool {
	if a == b {
		return true
	}
	sa, ma, _ := strings.Cut(a, "|")
	sb, mb, _ := strings.Cut(b, "|")
	if sa != sb {
		return false
	}
	ma, mb = scStem(ma), scStem(mb)
	if len(ma) > len(mb) {
		ma, mb = mb, ma
	}
	return len(ma) >= scCutMin && strings.HasPrefix(mb, ma)
}

// scRoots: 본 차례대로 쌓는 뿌리 목록 — pick은 같은 뿌리가 있으면 먼저 본 그 서명, 없으면 새 뿌리
type scRoots struct{ list []string }

func (r *scRoots) pick(s string) string {
	for _, c := range r.list {
		if c == s {
			return c
		}
	}
	for _, c := range r.list {
		if scSameRoot(c, s) {
			return c
		}
	}
	r.list = append(r.list, s)
	return s
}

// scMove: 옛 줄 옮기기 하나 — 옛 열쇠 → 맞춘 서명·열쇠
type scMove struct{ from, sig, to string }

// scMigrate: 장부의 자가 점검 줄(먼저 든 차례)을 맞춘 서명으로 다시 묶어 옮길 것과, 새 봄 ss의 자가 점검 서명을 그 뿌리로 바꾼 것.
// 장부가 없으면(처음) 옮길 것 없음. 읽기 실패는 오류(옮기지 않은 채 쓰면 옛 결정과 새 줄이 갈린다)
func scMigrate(db string, ss []sighting) ([]scMove, []sighting, error) {
	var rows []map[string]any
	if _, err := os.Stat(db); err == nil {
		r, err := defectRead(db, "SELECT k, sig FROM defects WHERE source = 'selfcheck' ORDER BY first_at, k")
		if err != nil && !noDefects(err) {
			return nil, nil, fmt.Errorf("자가 점검 줄 읽기(서명 맞추기): %w", err)
		}
		rows = r
	} else if !os.IsNotExist(err) {
		return nil, nil, fmt.Errorf("DB 보기: %w", err)
	}
	var roots scRoots
	var mv []scMove
	for _, r := range rows {
		k, _ := r["k"].(string)
		sig, _ := r["sig"].(string)
		n := roots.pick(scSigNorm(sig))
		if to := defectKey("selfcheck", n); to != k {
			mv = append(mv, scMove{from: k, sig: n, to: to})
		}
	}
	out := make([]sighting, len(ss))
	for i, s := range ss {
		if s.source == "selfcheck" {
			s.sig = roots.pick(scSigNorm(s.sig))
		}
		out[i] = s
	}
	return mv, out, nil
}

// scRank: 합칠 때 「더 나아간」 상태 — 사람·분류가 정한 것(잡음·둠)이 가장 위, 그다음 고침이 나아간 차례. 같으면 먼저 든 줄
func scRank(col string) string {
	return "CASE " + col + " WHEN '열림' THEN 0 WHEN '범위 밖' THEN 1 WHEN '요청함' THEN 2 WHEN '분류' THEN 3 WHEN '결정 필요' THEN 4" +
		" WHEN '레인' THEN 5 WHEN '착지' THEN 6 WHEN '닫힘' THEN 7 WHEN '구조 필요' THEN 8 WHEN '잡음' THEN 9 WHEN '둠' THEN 9 ELSE 0 END"
}

// scMigrateSQL: stage의 r 줄(k 옛 열쇠, title 새 열쇠, sig 맞춘 서명)대로 옛 줄을 새 열쇠로 합친다 — 상태·고침 칸은 더 나아간 쪽,
// 횟수 합, 처음·마지막은 넓게, 증거·제목은 늦게 본 쪽, 봄(defect_obs)·조치(defect_acts)도 새 열쇠로. 같은 묶음(BEGIN … COMMIT) 안
func scMigrateSQL() string {
	up := scRank("excluded.status") + " > " + scRank("status")
	pick := func(c string) string { return c + " = CASE WHEN " + up + " THEN excluded." + c + " ELSE " + c + " END" }
	moving := "(SELECT k FROM hc_dstage WHERE w = 'r')"
	return "INSERT INTO defects(k, source, sig, tool, title, evidence, status, fix_lane, fix_sha, fix_at, hits, first_at, last_at, risk)\n" +
		"  SELECT r.title, d.source, r.sig, d.tool, d.title, d.evidence, d.status, d.fix_lane, d.fix_sha, d.fix_at, d.hits, d.first_at, d.last_at, d.risk\n" +
		"  FROM hc_dstage r JOIN defects d ON d.k = r.k WHERE r.w = 'r' ORDER BY d.first_at, d.k\n" +
		"  ON CONFLICT(k) DO UPDATE SET " + pick("fix_lane") + ", " + pick("fix_sha") + ", " + pick("fix_at") + ", " + pick("status") + ",\n" +
		"    hits = hits + excluded.hits, first_at = min(first_at, excluded.first_at), last_at = max(last_at, excluded.last_at),\n" +
		"    evidence = CASE WHEN excluded.last_at > last_at THEN excluded.evidence ELSE evidence END,\n" +
		"    title = CASE WHEN excluded.last_at > last_at THEN excluded.title ELSE title END,\n" +
		"    risk = CASE WHEN risk = '' THEN excluded.risk ELSE risk END;\n" +
		"INSERT OR IGNORE INTO defect_obs(k, obs, at, evidence) SELECT r.title, o.obs, o.at, o.evidence FROM defect_obs o\n" +
		"  JOIN hc_dstage r ON r.w = 'r' AND r.k = o.k;\n" +
		"INSERT OR IGNORE INTO defect_acts(k, act, at, name, state, kind, note) SELECT r.title, a.act, a.at, a.name, a.state, a.kind, a.note\n" +
		"  FROM defect_acts a JOIN hc_dstage r ON r.w = 'r' AND r.k = a.k;\n" +
		"DELETE FROM defect_obs WHERE k IN " + moving + ";\nDELETE FROM defect_acts WHERE k IN " + moving + ";\n" +
		"DELETE FROM defects WHERE k IN " + moving + ";\nDELETE FROM hc_dstage WHERE w = 'r';\n"
}
