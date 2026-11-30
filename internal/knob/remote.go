package knob

// 다른 기계의 도구가 읽는 길: 원격 참조 Ref → 빈 트리 커밋(날짜 0 — 같은 내용이면 같은 SHA), 제목 remoteHead, 빈 줄 뒤
// 줄마다 「이름\t값\t언제까지(초|-)」. 표에서 Remote인 손잡이만 싣고, 지휘 기계의 hc-fill이 바퀴마다 바뀐 때만 올린다.
// 읽는 쪽은 기한·표·범위를 다시 보고, 못 읽으면 기본값으로 돈다(모르는 값으로 돌지 않는다)

import (
	"io"
	"sort"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/gitx"
)

const (
	Ref        = "refs/herdr/knobs"
	remoteHead = "hc-knobs"
	// CordonPre: 「cordon@<기계>\t1\t<기한>」 줄 — hc-fill이 저장소 읽기 막힘으로 격리한 기계(실행 상태, docs/hc-fill/cordon.md).
	// 등록 표에 없다(사람이 거는 손잡이가 아니다 — 설정 파일·knob set은 안 받는다). 기한이 늘 있어 hc-fill이 안 돌면 저절로 낡는다
	CordonPre = "cordon@"
)

// remoteLive: 원격에 싣고 읽는 줄 — 등록 표의 Remote 손잡이로 살아 있는 값(병합기 프로젝트별 덮어쓰기는 뺌 — ForProject가 푼다), 또는 기한 안의 격리 줄.
// Proj 손잡이(alert_coord@<프로젝트>)는 이름 그대로 싣는다 — 읽는 지휘 기계의 hc-lane watch는 저장소 하나에 묶이지 않고 모든 프로젝트 몫을 본다
func remoteLive(n string, e Entry, now time.Time) bool {
	if m, ok := strings.CutPrefix(n, CordonPre); ok {
		return m != "" && e.Value == "1" && now.Unix() < e.Until
	}
	d, ok := Find(n)
	return ok && d.Remote && (d.Per != PerProject || d.Proj) && e.Live(now)
}

// FormatRemote: 원격 커밋 메시지. 실을 것이 없으면 빈 글(참조를 지움). 병합기 손잡이의 「이름@<프로젝트>」 줄은 싣지 않는다 — 프로젝트별 값은
// ForProject로 먼저 푼다. Proj 손잡이(alert_coord@<프로젝트>)는 모든 저장소 참조에 이름 그대로 실린다(remoteLive).
// 기계별 묶음 손잡이(merger_gate@<기계>)는 그 이름 그대로 싣는다
func FormatRemote(es map[string]Entry, now time.Time) string {
	var ns []string
	for n, e := range es {
		if remoteLive(n, e, now) {
			ns = append(ns, n)
		}
	}
	if len(ns) == 0 {
		return ""
	}
	sort.Strings(ns)
	var b strings.Builder
	b.WriteString(remoteHead + "\n\n")
	for _, n := range ns {
		u := "-"
		if es[n].Until != 0 {
			u = strconv.FormatInt(es[n].Until, 10)
		}
		b.WriteString(n + "\t" + es[n].Value + "\t" + u + "\n")
	}
	return b.String()
}

// ForProject: 프로젝트 p의 저장소 원격에 올릴 몫 — 살아 있는 「<이름>@p」가 공통 「<이름>」을 덮는다(기한은 그 줄 것).
// 다른 프로젝트의 「<이름>@…」은 FormatRemote가 싣지 않으니 새지 않고, 프로젝트별 값이 없으면 es 그대로(원격 내용이 바이트까지 같다).
// Proj 손잡이(alert_coord)는 접지 않는다 — 공통 값이 그 저장소 몫으로 바뀌면 참조를 읽는 지휘가 전역 대표를 잘못 읽는다(remoteLive가 이름 그대로 싣는다)
func ForProject(es map[string]Entry, p string, now time.Time) map[string]Entry {
	o := make(map[string]Entry, len(es))
	for n, e := range es {
		o[n] = e
	}
	for n, e := range es {
		if d, ok := Find(n); ok && d.Per == PerProject && !d.Proj && d.Of() == p && e.Live(now) {
			e.Name = d.Base()
			o[e.Name] = e
		}
	}
	return o
}

// Remote: 원격에서 읽은 값(기한 안·표에 있음·범위 안만)
type Remote map[string]string

// ParseRemote: 원격 커밋 메시지를 읽는다. 꼴이 틀린 줄은 버린다
func ParseRemote(msg string, now time.Time) Remote {
	r := Remote{}
	ls := strings.Split(strings.TrimRight(msg, "\n"), "\n")
	if len(ls) == 0 || ls[0] != remoteHead {
		return r
	}
	for _, l := range ls[1:] {
		f := strings.Split(l, "\t")
		if len(f) != 3 {
			continue
		}
		e := Entry{Name: f[0], Value: f[1]}
		if f[2] != "-" {
			u, err := strconv.ParseInt(f[2], 10, 64)
			if err != nil {
				continue
			}
			e.Until = u
		}
		if remoteLive(e.Name, e, now) {
			r[e.Name] = e.Value
		}
	}
	return r
}

// Get: 그 손잡이 값, 없으면 표의 기본
func (r Remote) Get(name string) string {
	if v, ok := r[name]; ok {
		return v
	}
	d, _ := Find(name)
	return d.Default
}

// ReadRemote: dir 클론의 origin에서 Ref를 읽는다(ls-remote → fetch → cat-file). 참조가 없으면 빈 Remote와 gitx.No,
// 못 읽으면 빈 Remote와 gitx.Unknown — 어느 쪽이든 Get은 기본값. 이미 바퀴마다 ls-remote를 하는 도구는 그 SHA로 ReadCommit을 부른다
func ReadRemote(dir string, stderr io.Writer, now time.Time) (Remote, gitx.State) {
	m, st := gitx.LsRemote(dir, "origin", stderr, Ref)
	if st != gitx.Yes {
		return Remote{}, st
	}
	return ReadCommit(dir, m[Ref], stderr, now)
}

// ReadCommit: 원격 참조가 가리키는 SHA의 메시지를 받아 읽는다
func ReadCommit(dir, sha string, stderr io.Writer, now time.Time) (Remote, gitx.State) {
	msg, st := ReadMsg(dir, sha, stderr)
	if st != gitx.Yes {
		return Remote{}, st
	}
	return ParseRemote(msg, now), gitx.Yes
}

// ReadMsg: 그 SHA 커밋의 메시지(없으면 origin에서 Ref를 받는다). 기한을 나중에 다시 보려고 글 그대로 두는 쪽(병합기 바퀴 사이)이 쓴다
func ReadMsg(dir, sha string, stderr io.Writer) (string, gitx.State) {
	if !gitx.ObjID(sha) {
		return "", gitx.Unknown
	}
	if _, rc := gitx.Out(dir, io.Discard, "cat-file", "-e", sha+"^{commit}"); rc != 0 { // 없음은 오류가 아니다(받으면 됨)
		if gitx.Run(dir, io.Discard, stderr, "fetch", "-q", "origin", "+"+Ref+":"+Ref) != 0 {
			return "", gitx.Unknown
		}
	}
	body, rc := gitx.Out(dir, stderr, "cat-file", "commit", sha)
	if rc != 0 {
		return "", gitx.Unknown
	}
	_, msg, _ := strings.Cut(body, "\n\n")
	return msg, gitx.Yes
}
