package main

// hc-history dispatch의 갈래·요청 쓰기·결과 받기·하루 요약(dispatch.go가 600줄을 넘지 않게 나눴다). 요청 길은 request 한 함수다 —
// 다음 레인(분류 단계 ht-defect-triage)이 그 앞에 끼운다

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// defCols: 나누기가 읽는 장부 칸
const defCols = "k, source, sig, tool, title, evidence, status, fix_lane, fix_sha, hits, first_at, last_at, risk"

// posted: 그 이름의 요청이 받은편지에 이미 놓였거나 지나갔다(대기·접수·결과·거절)
func posted(dir, name string) bool {
	for _, p := range []string{name + ".req", "done/" + name + ".md", "rejected/" + name + ".req", "rejected/" + name + ".why"} {
		if _, err := os.Stat(filepath.Join(dir, p)); err == nil {
			return true
		}
	}
	m, _ := filepath.Glob(filepath.Join(dir, "taken", name+".*.req")) // 이름은 reqNameRe 꼴 — 글롭 글자가 없다
	return len(m) > 0
}

// post: 받은편지 꼴(docs/hc-fill/inbox.md) — 지시문 먼저, .req를 마지막에(임시 파일 → rename)
func (d *disp) post(name, project string, b []byte) error {
	if posted(d.inbox, name) {
		return nil
	}
	if err := putFile(filepath.Join(d.inbox, name+".brief.md"), b); err != nil {
		return fmt.Errorf("받은편지 지시문 %s: %w", name, err)
	}
	if err := putFile(filepath.Join(d.inbox, name+".req"), []byte("project\t"+project+"\npriority\t보통\n")); err != nil {
		return fmt.Errorf("받은편지 요청 %s: %w", name, err)
	}
	return nil
}

// defRows: 장부 줄(조건은 이 파일이 정한 글만)
func (d *disp) defRows(where string) ([]map[string]any, error) {
	rs, err := defectRead(d.db, "SELECT "+defCols+" FROM defects WHERE "+where+" ORDER BY hits DESC, first_at, k;")
	if noDefects(err) {
		return nil, nil
	}
	return rs, err
}

// projects: 감사 결함 열쇠 → 그 레인 착지의 저장소 ID 끝 마디(감사 보고서 ID = 본 것 obs)
func (d *disp) projects() (map[string]string, error) {
	rs, err := defectRead(d.db, `SELECT o.k AS k, p.repo AS repo FROM defect_obs o JOIN defects f ON f.k = o.k AND f.source = 'audit'
JOIN audits a ON a.aid = o.obs JOIN provenance p ON p.lane = a.lane WHERE p.repo NOT IN ('', '-') ORDER BY o.at, p.landed_at;`)
	if noDefects(err) {
		return nil, nil
	}
	m := map[string]string{}
	for _, r := range rs {
		repo := cell0(r, "repo")
		if p := repo[strings.LastIndex(repo, "/")+1:]; projRe.MatchString(p) {
			m[cell0(r, "k")] = p
		}
	}
	return m, err
}

// request: 결함 줄들 → 받은편지 요청 하나. 장부에 먼저(나누기 기록 「쓰는 중」 + 열림 → 레인·fix_lane), 그다음 파일, 그다음 「보냄」 —
// 파일 쓰기 앞에서 멈춰도 다음 부름이 resume으로 잇고, 이미 놓인 요청은 다시 놓지 않는다(posted)
func (d *disp) request(name, title, project, sort string, rs []map[string]any) error {
	kind := sort + " " + project // 「보통|낮음:<도구> <project>」 — 결과가 와도 그대로(defectActsDDL)
	b, err := brief(name, title, rs, d.triNotes(rs))
	if err != nil {
		return fmt.Errorf("지시문 %s: %w", name, err)
	}
	d.nReq++
	if d.dry {
		fmt.Fprintf(d.out, "(dry-run) 요청 %s (%s, 결함 %d건) — %s\n", name, project, len(rs), cutLine(title, 120))
		return nil
	}
	s := &stage{}
	for _, r := range rs {
		k := cell0(r, "k")
		s.act(k, "req:"+name, name, "쓰는 중", kind, "", d.now.Unix())
		s.move(k, "열림", "레인", "", name)
	}
	if err := d.flush(s); err != nil {
		return err
	}
	if err := d.post(name, project, b); err != nil {
		return err
	}
	s = &stage{}
	for _, r := range rs {
		s.act(cell0(r, "k"), "req:"+name, name, "보냄", kind, "", d.now.Unix())
	}
	return d.flush(s)
}

// resume: 「쓰는 중」으로 남은 요청(앞 부름이 파일 쓰기 앞에서 멈춤)을 마저 놓는다
func (d *disp) resume() error {
	if d.inbox == "" || d.dry {
		return nil
	}
	todo := map[string]string{}
	for _, a := range d.acts {
		if strings.HasPrefix(a.act, "req:") && a.state == "쓰는 중" && reqNameRe.MatchString(a.name) {
			todo[a.name] = a.kind
		}
	}
	for name, kind := range todo {
		rs, err := d.defRows("fix_lane = '" + name + "'")
		if err != nil {
			return err
		}
		sort, project, _ := strings.Cut(kind, " ")
		if !projRe.MatchString(project) {
			project = defectProject
		}
		if len(rs) > 0 { // 장부 줄이 레인을 떠났으면(사람이 바꿈) 놓지 않고 기록만 「보냄」으로
			title := cell0(rs[0], "title")
			if g, low := strings.CutPrefix(sort, "낮음:"); low { // 처음 지은 제목 그대로(감사 atpfxxd L-4)
				title = lowTitle(g, len(rs))
			}
			b, err := brief(name, title, rs, d.triNotes(rs))
			if err != nil {
				return fmt.Errorf("요청 %s 다시 만들기: %w", name, err)
			}
			if err := d.post(name, project, b); err != nil {
				return err
			}
		}
		s := &stage{}
		for _, a := range d.acts {
			if a.name == name && strings.HasPrefix(a.act, "req:") {
				s.act(a.k, a.act, name, "보냄", a.kind, "", a.at)
			}
		}
		if err := d.flush(s); err != nil {
			return err
		}
	}
	return nil
}

// readResult: done/<이름>.md 마지막 글 줄, 없으면 rejected/<이름>.why(「받은편지 거절: 」), 둘 다 없으면 ok=false
func readResult(dir, name string) (string, bool, error) {
	b, err := os.ReadFile(filepath.Join(dir, "done", name+".md"))
	pre := ""
	if errors.Is(err, fs.ErrNotExist) {
		b, err = os.ReadFile(filepath.Join(dir, "rejected", name+".why"))
		pre = "받은편지 거절: "
	}
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	ls := strings.Split(strings.TrimSpace(string(b)), "\n")
	return pre + cutLine(ls[len(ls)-1], noteMax), true, nil
}

// verdict: 결과 줄 → 장부 상태(「」 = 그대로 — 착지는 장부 scan이 fix_lane으로). 고침 <sha>는 그 sha가 요청 앞에 다른 레인으로 이미 착지했으면 닫힘
func (d *disp) verdict(line, name string, reqAt int64) (string, error) {
	rest, ok := strings.CutPrefix(line, "결과: ")
	switch {
	case !ok:
		return "결정 필요", nil
	case strings.HasPrefix(rest, "넘김 이미 됨"):
		return "닫힘", nil
	case strings.HasPrefix(rest, "넘김 구조 필요"):
		return "구조 필요", nil
	case strings.HasPrefix(rest, "고침 "):
		f := strings.Fields(rest)
		if len(f) < 2 || !hexRe.MatchString(strings.ToLower(f[1])) {
			return "결정 필요", nil
		}
		sha := strings.ToLower(f[1])
		rs, err := defectRead(d.db, fmt.Sprintf("SELECT 1 AS x FROM provenance WHERE sha LIKE '%s%%' AND lane <> '%s' "+
			"AND CAST(strftime('%%s', landed_at) AS INTEGER) < %d LIMIT 1;", sha, name, reqAt))
		if err != nil {
			return "", err
		}
		if len(rs) > 0 {
			return "닫힘", nil
		}
		return "", nil
	}
	return "결정 필요", nil
}

// results: 「보냄」 요청마다 결과를 읽어 장부로. 결정 필요는 지휘에 막힘 한 번(키 hd:r:<이름>) — 알림이 안 되면 다음 부름에 다시 읽는다
func (d *disp) results() error {
	if d.inbox == "" {
		return nil
	}
	type req struct {
		at int64
		ks []string
	}
	reqs, names := map[string]*req{}, []string(nil)
	for _, a := range d.acts {
		if !strings.HasPrefix(a.act, "req:") || a.state != "보냄" || !reqNameRe.MatchString(a.name) {
			continue
		}
		if reqs[a.name] == nil {
			reqs[a.name] = &req{at: a.at}
			names = append(names, a.name)
		}
		reqs[a.name].ks = append(reqs[a.name].ks, a.k)
	}
	s := &stage{}
	for _, name := range names {
		line, ok, err := readResult(d.inbox, name)
		if err != nil {
			return fmt.Errorf("결과 %s: %w", name, err)
		}
		if !ok {
			continue
		}
		to, err := d.verdict(line, name, reqs[name].at)
		if err != nil {
			return err
		}
		if to == "결정 필요" && d.notify("막힘", fmt.Sprintf("결함 고침 요청 %s(결함 %d건) — 결정 필요: %s · hc-history defect ls --state 결정 필요",
			name, len(reqs[name].ks), line), "hd:r:"+name) != nil {
			continue
		}
		fmt.Fprintf(d.out, "결과 %s: %s → %s\n", name, line, cmpOr(to, "그대로(착지는 장부 scan)"))
		for _, k := range reqs[name].ks {
			if to != "" {
				s.move(k, "레인", to, name, "")
			}
			s.act(k, "req:"+name, name, "받음", "", line, reqs[name].at)
		}
	}
	return d.flush(s)
}

// plan: 열린 결함마다 갈래 — 위험 영역 → 초안·결정 필요, 감사 낮음 → 도구별 묶음, 그 밖 → 분류 레인(동시에 하나, triage.go normal) —
// 분류가 새결함이라 한 것만 요청 하나. 구조 필요는 알림 한 번
func (d *disp) plan() error {
	if err := d.structure(); err != nil {
		return err
	}
	rs, err := d.defRows("status = '열림'")
	if err != nil {
		return err
	}
	proj, err := d.projects()
	if err != nil {
		return err
	}
	taken := map[string]bool{}
	left := d.capDay(io.Discard) - d.today()
	groups, gnames := map[string][]map[string]any{}, []string(nil)
	for _, r := range rs {
		k := cell0(r, "k")
		switch {
		case !defectArgRe.MatchString(k):
			continue
		case cell0(r, "risk") != "":
			if err := d.risk(r, d.nextName("dfx", k, taken)); err != nil {
				return err
			}
		case isLow(r):
			g := toolGroup(cell0(r, "tool"))
			if groups[g] == nil {
				gnames = append(gnames, g)
			}
			groups[g] = append(groups[g], r)
		default:
			if err := d.normal(r, cmpOr(proj[k], defectProject), taken, &left); err != nil {
				return err
			}
		}
	}
	sort.Strings(gnames)
	for _, g := range gnames {
		rs := groups[g]
		if d.inbox == "" || left <= 0 || d.lowToday(g) {
			d.nLater += len(rs)
			continue
		}
		if len(rs) > lowBatchMax {
			d.nLater += len(rs) - lowBatchMax
			rs = rs[:lowBatchMax]
		}
		k := cell0(rs[0], "k")
		if err := d.request(d.nextName("dfx", k, taken), lowTitle(g, len(rs)), cmpOr(proj[k], defectProject), "낮음:"+g, rs); err != nil {
			return err
		}
		left--
	}
	if d.inbox == "" && d.nLater > 0 {
		d.bad++
		fmt.Fprintf(d.out, "받은편지 없음 — 설정 hc-fill.tsv에 이 기계의 inbox 줄이 없어 요청 %d건을 미룸\n", d.nLater)
	}
	return nil
}

// lowTitle: 감사 낮음 묶음 지시문 제목(처음 낼 때와 이어 쓸 때 같은 한 곳)
func lowTitle(g string, n int) string { return fmt.Sprintf("%s 감사 낮음 %d건", g, n) }

// lowToday: 그 도구의 낮음 묶음을 오늘 이미 냈다(요청 기록 kind — 결과가 와도 그대로)
func (d *disp) lowToday(g string) bool {
	s := dayStart(d.now)
	for _, a := range d.acts {
		if strings.HasPrefix(a.act, "req:") && a.at >= s && strings.HasPrefix(a.kind, "낮음:"+g+" ") {
			return true
		}
	}
	return false
}

// risk: 위험 영역 — 요청을 쓰지 않고 지시문 초안(DB 옆 drafts/<열쇠>.md)만, 지휘에 막힘 한 번(키 hd:<열쇠>), 장부 「결정 필요」
func (d *disp) risk(r map[string]any, name string) error {
	k := cell0(r, "k")
	b, err := brief(name, cell0(r, "title"), []map[string]any{r}, d.triNotes([]map[string]any{r}))
	if err != nil {
		return err
	}
	p := filepath.Join(filepath.Dir(d.db), "drafts", k+".md")
	if !d.dry {
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			return fmt.Errorf("초안 폴더: %w", err)
		}
		if err := putFile(p, b); err != nil {
			return fmt.Errorf("초안 %s: %w", k, err)
		}
	}
	if d.notify("막힘", fmt.Sprintf("결함 %s 위험 영역(%s) — 결정 필요: %s · 지시문 초안 %s", k[:12], cell0(r, "risk"), cell0(r, "title"), p),
		"hd:"+k) != nil {
		return nil
	}
	d.nRisk++
	s := &stage{}
	s.act(k, "draft", "", "", "", p, d.now.Unix())
	s.move(k, "열림", "결정 필요", "", "")
	return d.flush(s)
}

// structure: 구조 필요(고친 뒤 다시 보임·고침 레인이 「넘김 구조 필요」) — 요청을 쓰지 않고 지휘에 한 번(앞 고침 레인마다)
func (d *disp) structure() error {
	rs, err := d.defRows("status = '구조 필요'")
	if err != nil {
		return err
	}
	for _, r := range rs {
		k, fl := cell0(r, "k"), cell0(r, "fix_lane")
		if !defectArgRe.MatchString(k) || !(fl == "" || reqNameRe.MatchString(fl)) || d.hasAct(k, "struct:"+fl) {
			continue
		}
		res := ""
		for _, a := range d.acts {
			if a.k == k && a.act == "req:"+fl && a.state == "받음" {
				res = " · 그 레인 결과 " + a.note
			}
		}
		sha := cell0(r, "fix_sha")
		msg := fmt.Sprintf("결함 %s 구조 필요 — %s · 앞 고침 레인 %s · 착지 %s%s · 다시 본 증거: %s", k[:12], cell0(r, "title"),
			cmpOr(fl, "없음"), cmpOr(sha[:min(8, len(sha))], "없음"), res, cell0(r, "evidence"))
		if d.notify("막힘", msg, "hd:"+k+":s:"+fl) != nil {
			continue
		}
		d.nStruct++
		s := &stage{}
		s.act(k, "struct:"+fl, fl, "", "", "", d.now.Unix())
		if err := d.flush(s); err != nil {
			return err
		}
	}
	return nil
}

// summary: 하루 한 번(이 기계 날짜가 바뀐 뒤 첫 부름) 어제 것을 대표 지휘에 소식으로. 나누기를 켠 첫날은 보내지 않는다(어제가 없다).
// 결정 필요·구조 필요는 지금 장부의 수(defect ls 첫 줄과 같다)
func (d *disp) summary() error {
	ts := dayStart(d.now)
	ys := dayStart(time.Unix(ts-1, 0))
	day := time.Unix(ys, 0).Format("2006-01-02")
	if !d.hasAct("", "start") {
		s := &stage{}
		s.act("", "start", "", "", "", "", d.now.Unix())
		return d.flush(s)
	}
	for _, a := range d.acts {
		if a.k == "" && a.act == "start" && a.at >= ts || a.k == "" && a.act == "summary:"+day {
			return nil
		}
	}
	rs, err := defectRead(d.db, fmt.Sprintf(`SELECT
 (SELECT count(*) FROM defects WHERE first_at >= %[1]d AND first_at < %[2]d) AS found,
 (SELECT count(DISTINCT name) FROM defect_acts WHERE act LIKE 'req:%%' AND at >= %[1]d AND at < %[2]d) AS req,
 (SELECT count(*) FROM defect_acts WHERE act LIKE 'tri:%%' AND at >= %[1]d AND at < %[2]d) AS tri,
 (SELECT count(*) FROM defects WHERE status = '잡음') AS noise,
 (SELECT count(*) FROM defects WHERE fix_at >= %[1]d AND fix_at < %[2]d) AS landed,
 (SELECT count(*) FROM defects WHERE status = '결정 필요') AS decide,
 (SELECT count(*) FROM defects WHERE status = '구조 필요') AS struct,
 (SELECT count(*) FROM defects f WHERE f.status = '레인' AND EXISTS (SELECT 1 FROM defect_acts a WHERE a.k = f.k
   AND a.act = 'req:' || f.fix_lane AND a.state = '받음')) AS wait;`, ys, ts))
	if err != nil {
		return err
	}
	r := rs[0]
	// 착지 기다림: 고침 레인이 결과(고침 <sha>)를 냈는데 그 이름의 착지가 아직 없는 결함 — 반송 등으로 끝내 안 오면 여기 남아 보인다(감사 atpfxxd L-1)
	msg := fmt.Sprintf("결함 장부(%s): 새로 찾음 %d · 분류 %d · 자동 요청 %d · 착지 %d · 결정 필요 %d · 구조 필요 %d · 잡음 %d · 착지 기다림 %d — "+
		"hc-history defect ls", day, num(r, "found"), num(r, "tri"), num(r, "req"), num(r, "landed"), num(r, "decide"), num(r, "struct"), num(r, "noise"), num(r, "wait"))
	if d.notify("중간", msg, "hd:sum:"+day) != nil {
		return nil
	}
	fmt.Fprintln(d.out, msg)
	s := &stage{}
	s.act("", "summary:"+day, "", "", "", msg, d.now.Unix())
	return d.flush(s)
}
