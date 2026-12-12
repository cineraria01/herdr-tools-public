package main

// 상태 파일의 기계·주소 칸 표 — 기계 이름 바꾸기(rename.go rnVal)와 제어 기계 넘기기(control.go ctlMap.val)가 같은 표로 칸을 고른다.
// DATA 아래 새 상태 파일에 기계 이름·터미널 주소(「<종류>:<주소>」 열쇠 포함)가 들면 여기에 한 줄, 없으면 rename_table_test.go의
// 「칸 없음」 표에 한 줄 — 둘 다 없는 파일 이름이 소스에 나오면 그 시험이 실패한다(재감사 2-마: revive·hang 등이 표 밖에 남아 넘긴 뒤
// 「꺼져 죽음」 덧말이 사라졌다)

import (
	"encoding/json"
	"fmt"
	"strings"
)

// 칸 바꾸는 꼴: 같음 · 쉼표 목록 항목 · 주소(<기계>/… · pending:<기계>) · 남긴것(<기계>=<주소>,…) · 되돌릴곳(<기계>:<경로>#…) ·
// 주소이되 다시 맞춤 장부의 보냄·다시 냄 줄만(그 밖 줄의 그 칸은 레인 이름·결과 글) · 「<종류>:<값>」 열쇠(rnKeyHow) ·
// 대기열 폴더(DATA) 안 절대 경로(넘기기만 받는 기계 DATA로 — 이름 바꾸기는 그대로)
const (
	rnEq = iota
	rnList
	rnAddr
	rnStuck
	rnReply
	rnRelandAddr
	rnKey
	rnPath
)

type rnFix struct{ col, how int }

// rnFn: 칸 값 하나 바꾸기(이름 바꾸기·넘기기가 각자)
type rnFn func(v string, how int) string

// rnFile: DATA 아래 상태 파일(* 꼴이면 그 폴더의 맞는 파일 전부). min칸 미만 줄은 옛 꼴이라 칸 뜻이 달라 안 본다.
// text가 있으면 줄 칸이 아닌 파일(JSON)이라 fix 대신 그것으로 고친다
type rnFile struct {
	name string
	min  int
	fix  []rnFix
	text func(s string, fn rnFn) (string, int)
}

var rnFiles = []rnFile{
	{"queue.tsv", 0, []rnFix{{qBrief, rnPath}, {qOnly, rnList}, {qMach, rnEq}, {qAddr, rnAddr}, {qStuck, rnStuck}, {qReply, rnReply}, {qOwner, rnAddr}}, nil},
	{"inbox.tsv", 0, []rnFix{{ldReply, rnReply}}, nil},
	{"audit.tsv", atNF, []rnFix{{atMach, rnEq}, {atAddr, rnAddr}}, nil},
	{"try.tsv", 0, []rnFix{{trMach, rnEq}, {trAddr, rnAddr}, {trGot, rnAddr}}, nil},
	{"reject.tsv", 0, []rnFix{{rjMach, rnEq}}, nil},
	{"own.tsv", 0, []rnFix{{owMach, rnEq}, {owAddr, rnAddr}, {owBrief, rnPath}}, nil},
	{"overlap.tsv", 0, []rnFix{{wtOnly, rnList}}, nil},
	{"merger.tsv", 0, []rnFix{{mgMach, rnEq}}, nil},
	{"merger-alive.tsv", 0, []rnFix{{maMach, rnEq}, {maAddr, rnAddr}}, nil},
	{"load.tsv", 0, []rnFix{{loMach, rnEq}}, nil},
	{"reach.tsv", 0, []rnFix{{rcMach, rnEq}}, nil},
	{"idle.tsv", 0, []rnFix{{idMach, rnEq}}, nil},
	{"held.tsv", 0, []rnFix{{hdAddr, rnAddr}}, nil},
	{"seen.tsv", 0, []rnFix{{snMach, rnEq}, {snAddr, rnAddr}}, nil},
	{"nudge.tsv", 0, []rnFix{{nuAddr, rnAddr}}, nil},
	{"onland.tsv", 0, []rnFix{{olOwner, rnAddr}}, nil},
	{"onland/*.pending", 0, []rnFix{{opOwner, rnAddr}}, nil},
	{"reland.tsv", 0, []rnFix{{rlOwner, rnAddr}, {rlArg, rnRelandAddr}}, nil},
	{"revive.tsv", 0, []rnFix{{rvOld, rnAddr}, {rvNew, rnAddr}}, nil},
	{"hang.tsv", 0, []rnFix{{hgAddr, rnAddr}}, nil},
	{"sentclose.tsv", 0, []rnFix{{scAddr, rnAddr}}, nil}, // 「레인 줄ID 주소 본초 까닭」(sentclose.go)
	{"rest.tsv", 0, []rnFix{{rsAddr, rnAddr}}, nil},
	{"hang-esc.tsv", 0, []rnFix{{nuAddr, rnAddr}}, nil},
	{"watchdead.tsv", 0, []rnFix{{kvKey, rnAddr}}, nil}, // 「주인 지휘 지문」
	{"upstream.tsv", 0, []rnFix{{usMach, rnEq}}, nil},
	{"cordon*.tsv", 0, []rnFix{{cdMach, rnEq}}, nil},
	{"pool-status.tsv", 0, []rnFix{{psMach, rnEq}}, nil},
	{"pool-holds.tsv", 0, []rnFix{{plMach, rnEq}, {plAddr, rnAddr}}, nil},
	{"seatflex.tsv", 0, []rnFix{{sfMach, rnEq}}, nil},
	{"host.tsv", 0, []rnFix{{hoMach, rnEq}}, nil},
	{"spec-verifiers.tsv", 0, []rnFix{{kvVal, rnList}}, nil}, // 「프로젝트 뺀 기계,…」
	{"advise.tsv", 0, []rnFix{{kvKey, rnKey}}, nil},          // 첫 줄은 본 초, 그다음 「열쇠[ 사라진 초]」
	{"pr-human.tsv", 0, []rnFix{{phHow, rnKey}}, nil},        // hand 줄의 send:<주소>(다른 줄의 그 칸은 시각·큐 — 종류 표에 없어 그대로)
	{"deploy-auto.tsv", 0, []rnFix{{kvKey, rnEq}}, nil},      // 자동 배포 복구 쿨다운(기계 초)
	{"ops-agent/state.json", 0, nil, oaFixText},
}

// rnKeyHow: 「<종류>:<값>」 열쇠의 종류마다 값 꼴 — 운영 사건 열쇠(advise.tsv·운영 에이전트 상태, internal/opsstate)와 pr-human.tsv의
// send:. 표에 없는 종류(lane:·tell·pinned: …)는 값이 기계·주소가 아니라 그대로. unknown:은 판정 못 한 열쇠를 감싼다(unknown:watch:t5)
var rnKeyHow = map[string]int{"watch": rnAddr, "send": rnAddr, "machine": rnEq, "cordon": rnEq, "deploy": rnEq, "unknown": rnKey}

// rnKeyVal: 열쇠 하나의 값 쪽을 fn으로(종류 표에 없으면 그대로)
func rnKeyVal(v string, fn rnFn) string {
	k, r, ok := strings.Cut(v, ":")
	if h, in := rnKeyHow[k]; ok && in {
		return k + ":" + fn(r, h)
	}
	return v
}

// rnVal: 칸 값 하나를 옛 → 새(정확히 같은 기계 이름일 때만 — 앞부분만 같은 이름은 그대로)
func rnVal(v string, how int, o, n string) string {
	switch how {
	case rnEq:
		if v == o {
			return n
		}
	case rnList:
		xs := strings.Split(v, ",")
		for i, x := range xs {
			if x == o {
				xs[i] = n
			}
		}
		return strings.Join(xs, ",")
	case rnAddr, rnRelandAddr:
		if r, ok := strings.CutPrefix(v, "pending:"); ok {
			if r == o {
				return "pending:" + n
			}
			return "pending:" + rnVal(r, rnAddr, o, n)
		}
		if r, ok := strings.CutPrefix(v, o+"/"); ok {
			return n + "/" + r
		}
	case rnStuck:
		xs := strings.Split(v, ",")
		for i, x := range xs {
			if m, a, ok := strings.Cut(x, "="); ok {
				xs[i] = rnVal(m, rnEq, o, n) + "=" + rnVal(a, rnAddr, o, n)
			}
		}
		return strings.Join(xs, ",")
	case rnReply:
		if r, ok := strings.CutPrefix(v, o+":"); ok {
			return n + ":" + r
		}
	case rnKey:
		return rnKeyVal(v, func(x string, h int) string { return rnVal(x, h, o, n) })
	}
	return v
}

// rnRowBy: 탭 줄 하나의 표 칸을 fn으로(바뀌었으면 참). 고칠 칸 말고는 바이트 그대로
func rnRowBy(l string, f rnFile, fn rnFn) (string, bool) {
	if l == "" || strings.HasPrefix(l, "#") {
		return l, false
	}
	c := strings.Split(l, "\t")
	if len(c) < f.min {
		return l, false
	}
	ch := false
	for _, x := range f.fix {
		if x.col > len(c) {
			continue
		}
		if x.how == rnRelandAddr && (rlWhat > len(c) || !inlist(c[rlWhat-1], "보냄,다시 냄,주인,옴")) { // 주인: 반송 주인 실행 주소, 옴: 보낸 병합기 주소(bounce_state.go)
			continue
		}
		if v := fn(c[x.col-1], x.how); v != c[x.col-1] {
			c[x.col-1], ch = v, true
		}
	}
	return strings.Join(c, "\t"), ch
}

// rnLines: 줄마다 fn — 바뀐 내용·바뀐 줄 수·첫 바뀐 줄 보기
func rnLines(s string, fn func(string) (string, bool)) (string, int, string) {
	ls, n, sample := strings.Split(s, "\n"), 0, ""
	for i, l := range ls {
		if v, ch := fn(l); ch {
			if n == 0 {
				sample = flat1(l) + " → " + flat1(v)
			}
			ls[i], n = v, n+1
		}
	}
	return strings.Join(ls, "\n"), n, sample
}

// apply: 상태 파일 내용 하나의 기계·주소 칸을 fn으로 — 바뀐 내용·바뀐 곳 수(줄 파일은 줄 수)·보기 한 줄
func (f rnFile) apply(s string, fn rnFn) (string, int, string) {
	if f.text != nil {
		t, n := f.text(s, fn)
		return t, n, fmt.Sprintf("%s 칸 %d곳", f.name, n)
	}
	return rnLines(s, func(l string) (string, bool) { return rnRowBy(l, f, fn) })
}

// oaFixText: 운영 에이전트 상태(ops-agent/state.json, opsagent.go oaState)의 실행 주소·못 닫은 터미널·실행 폴더·사건 열쇠.
// 깨진 파일은 그대로(읽는 쪽 oaLoad가 알린다), 바뀐 것이 없으면 바이트 그대로
func oaFixText(s string, fn rnFn) (string, int) {
	var st oaState
	if json.Unmarshal([]byte(s), &st) != nil {
		return s, 0
	}
	n := 0
	set := func(p *string, how int) {
		if v := fn(*p, how); v != *p {
			*p, n = v, n+1
		}
	}
	keys := func(ks []string) {
		for i := range ks {
			set(&ks[i], rnKey)
		}
	}
	if r := st.Run; r != nil {
		set(&r.Addr, rnAddr)
		set(&r.Dir, rnPath)
		keys(r.Keys)
	}
	set(&st.Left, rnAddr)
	for i := range st.Recent {
		keys(st.Recent[i].Keys)
	}
	if len(st.Keys) > 0 {
		m := make(map[string]*oaKey, len(st.Keys))
		for k, v := range st.Keys {
			nk := k
			set(&nk, rnKey)
			m[nk] = v
		}
		st.Keys = m
	}
	if n == 0 {
		return s, 0
	}
	b, err := json.MarshalIndent(st, "", "  ") // oaSave와 같은 꼴
	if err != nil {
		return s, 0
	}
	return string(b) + "\n", n
}
