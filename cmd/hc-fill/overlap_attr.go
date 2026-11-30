package main

// 합칠 수 있는 경로는 겹침에서 뺀다(ht-overlap-attr, docs/hc-fill/overlap.md 「빼는 것」): 설정 overlap_ignore glob에 더해, 그 프로젝트의
// 이 기계 저장소(설정 repo 줄) 기본 가지 판 .gitattributes에서 merge=union·merge=ours·linguist-generated인 경로. 판정은 git check-attr에
// 맡긴다(glob·폴더·부정 꼴의 뜻이 git과 같다). 결과는 <DATA>/overlap-attr.tsv에 기본 가지 커밋과 함께 두고, 그 커밋이 바뀔 때만 다시 묻는다.
// 못 읽으면 빼지 않는다(모름은 「겹쳐도 됨」이 아니다). 손잡이 overlap_attr 0이면 .gitattributes를 안 읽는다

import (
	"fmt"
	"os"
	"sort"
	"strings"
)

const ovAttrFile = "overlap-attr.tsv" // 저장소<TAB>기본 가지 커밋<TAB>경로<TAB>까닭(- = 안 뺌)

type ovAttrMemo struct {
	repo     string
	sha, why string            // 기본 가지 커밋(빈 값 = 못 읽음, 그 까닭 why)
	got      map[string]string // 경로 → 까닭(빈 값 = 안 뺌)
}

var (
	ovAttrs     = map[string]*ovAttrMemo{} // 저장소 → 이 프로세스(한 바퀴)에서 읽은 것
	ovAttrSaid  = map[string]bool{}        // 못 읽음·dry-run 뺌 표시는 한 번만
	ovAttrCalls int                        // git check-attr 부른 수(시험)
)

var ovAttrWrites int // 기억 파일 쓴 수(시험)

func ovAttrReset() { ovAttrs, ovAttrSaid = map[string]*ovAttrMemo{}, map[string]bool{} }

// rowKeys: 키 줄(R|M<TAB>키)의 키들
func rowKeys(o []Row) []string {
	xs := make([]string, len(o))
	for i, r := range o {
		xs[i] = r.F(kyKey)
	}
	return xs
}

// ovKeep: 거름(ovDropped 결과)에 든 키를 뺀 줄들
func ovKeep(o []Row, drop map[string]string) []Row {
	var keep []Row
	for _, r := range o {
		if _, ok := drop[r.F(kyKey)]; !ok {
			keep = append(keep, r)
		}
	}
	return keep
}

// ovDropped <프로젝트> <경로…>: 겹침으로 안 셀 경로 → 까닭. 예약·언급 키(lkeys)와 실제 변경(actTick)이 함께 쓰는 하나뿐인 거름
func ovDropped(p string, xs []string) map[string]string {
	o := map[string]string{}
	igs := ovIgnores(p)
	on := knobInt("overlap_attr") != 0
	var ask []string
	for _, x := range xs {
		if ovIgnored(igs, x) {
			o[x] = "설정 overlap_ignore"
		} else if ovAttrable(x) {
			ask = append(ask, x)
		}
	}
	if len(ask) > 0 && on {
		m := ovAttrLoad(strings.TrimSuffix(repoOf(p, LOCAL), "/"))
		if m.sha != "" {
			ovAttrFill(m, ask) // 실패면 m.sha를 비워 이 프로세스에선 다시 안 부른다(재감사 L3)
		}
		if m.sha == "" {
			if !ovAttrSaid["!"+p] {
				ovAttrSaid["!"+p] = true
				say("겹침 .gitattributes 못 읽음 %s: %s — 빼지 않음", p, m.why)
			}
		} else {
			for _, x := range ask {
				if w := m.got[x]; w != "" {
					o[x] = ".gitattributes " + w
				}
			}
		}
	}
	if dry && on { // 손잡이 0이면 그 전과 같은 출력(재감사 L4)
		ks := make([]string, 0, len(o))
		for x := range o {
			ks = append(ks, x)
		}
		sort.Strings(ks)
		for _, x := range ks {
			if !ovAttrSaid[p+"\t"+x] {
				ovAttrSaid[p+"\t"+x] = true
				say("%s겹침 뺌 %s: %s (%s)", P, p, x, o[x])
			}
		}
	}
	return o
}

// ovAttrable: check-attr에 물을 키 — 폴더 키(끝 /)는 그 아래가 모두 합칠 수 있는지 몰라 안 뺀다. 저장소 밖·줄바꿈 든 것도 안 묻는다
func ovAttrable(x string) bool {
	return x != "" && !strings.HasSuffix(x, "/") && !strings.HasPrefix(x, "/") && !strings.ContainsAny(x, "\t\n\r\x00") &&
		x != ".." && !strings.HasPrefix(x, "../") && !strings.Contains(x, "/../")
}

// ovAttrLoad <저장소>: 기본 가지 커밋을 읽고 그 커밋으로 적어 둔 판정을 데이터 폴더에서 불러온다(바퀴에 저장소마다 한 번)
func ovAttrLoad(repo string) *ovAttrMemo {
	if m := ovAttrs[repo]; m != nil {
		return m
	}
	m := &ovAttrMemo{repo: repo, got: map[string]string{}}
	ovAttrs[repo] = m
	if repo == "" {
		m.why = "이 기계 저장소 없음(설정 repo 줄)"
		return m
	}
	ref, ok := projectRef(repo)
	if !ok {
		m.why = "기본 가지 모름 " + repo
		return m
	}
	out, rc := run("git", "-C", repo, "rev-parse", "--verify", "-q", ref+"^{commit}")
	if rc != 0 {
		m.why = fmt.Sprintf("git rev-parse %s 종료 %d", ref, rc)
		return m
	}
	m.sha = sub(out)
	for _, l := range readLines(DATA + "/" + ovAttrFile) {
		if f := strings.Split(l, "\t"); len(f) == 4 && f[0] == repo && f[1] == m.sha {
			m.got[f[2]] = strings.TrimPrefix(f[3], "-")
		}
	}
	return m
}

// ovAttrFill: 아직 안 물은 경로를 git check-attr 한 번으로 묻고 데이터 폴더에 적는다(dry-run은 안 적음). 실패면 그 경로들은 안 뺌
func ovAttrFill(m *ovAttrMemo, xs []string) {
	var ask []string
	for _, x := range xs {
		if _, ok := m.got[x]; !ok {
			ask = append(ask, x)
		}
	}
	if len(ask) == 0 {
		return
	}
	repo := m.repo
	ovAttrCalls++
	out, rc := (Cmd{Name: "git", Args: []string{"-C", repo, "check-attr", "--source", m.sha, "-z", "--stdin", "merge", "linguist-generated"},
		In: strings.NewReader(strings.Join(ask, "\x00") + "\x00")}).Run()
	if rc != 0 {
		m.sha, m.why = "", fmt.Sprintf("git check-attr 종료 %d (%s)", rc, repo)
		return
	}
	got := map[string]string{}
	for _, x := range ask {
		got[x] = ""
	}
	f := strings.Split(out, "\x00") // 경로 NUL 속성 NUL 값 NUL …
	for i := 0; i+2 < len(f); i += 3 {
		x, a, v := f[i], f[i+1], f[i+2]
		if _, ok := got[x]; !ok {
			continue
		}
		switch {
		case a == "merge" && (v == "union" || v == "ours"):
			got[x] = "merge=" + v
		case a == "linguist-generated" && (v == "set" || v == "true") && got[x] == "":
			got[x] = a
		}
	}
	for x, w := range got {
		m.got[x] = w
	}
	if dry {
		return
	}
	var b strings.Builder
	for _, l := range readLines(DATA + "/" + ovAttrFile) {
		if f := strings.Split(l, "\t"); len(f) == 4 && f[0] != repo {
			b.WriteString(l + "\n")
		}
	}
	ks := make([]string, 0, len(m.got))
	for x := range m.got {
		ks = append(ks, x)
	}
	sort.Strings(ks)
	for _, x := range ks {
		b.WriteString(repo + "\t" + m.sha + "\t" + x + "\t" + dash(m.got[x]) + "\n")
	}
	ovAttrWrites++
	if err := writeAtomic(DATA+"/"+ovAttrFile, b.String()); err != nil {
		fmt.Fprintf(os.Stderr, "hc-fill: %v\n", err)
	}
}
