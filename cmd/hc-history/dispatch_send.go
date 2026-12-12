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

// request: 결함 줄들 → 받은편지 요청 하나. 차례: 이름 잡기(나누기 기록 「쓰는 중」 — 장부 상태는 열림 그대로) → 파일(.req 마지막) → 장부
// (기록 「보냄」 + 열림 → 레인·fix_lane, 한 묶음). 쓰기가 실패하면 잡은 기록을 지워 흔적 없이 되돌리고(장부 열림 그대로) 한 줄·종료 1, 다른
// 요청은 계속 — 다음 부름이 다시 낸다. 놓은 뒤 장부 앞에서 멈췄으면(DB 못 씀·종료) 다음 부름의 resume이 잡아 둔 이름으로 잇는다 — 낮음 묶음
// 이름은 묶음 첫 줄 열쇠에서 나와 hits 차례가 바뀌면 달라지므로 새로 지으면 같은 결함이 두 번 나간다(감사 atpgaua 중간 1). 12-03 실물: 장부에
// 먼저 레인을 적던 옛 차례는 받은편지 칸이 틀려 쓰기가 실패해도 레인이 되어 다시 나가지 않았다
func (d *disp) request(name, title, project, sort string, rs []map[string]any) error {
	kind := sort + " " + project // 「보통|낮음:<도구> <project>」 — 결과가 와도 그대로(defectActsDDL)
	b, err := brief(name, title, rs, d.triNotes(rs))
	if err != nil {
		return fmt.Errorf("지시문 %s: %w", name, err)
	}
	if d.dry {
		d.nReq++
		fmt.Fprintf(d.out, "(dry-run) 요청 %s (%s, 결함 %d건) — %s\n", name, project, len(rs), cutLine(title, 120))
		return nil
	}
	var ks []string
	s := &stage{}
	for _, r := range rs {
		ks = append(ks, cell0(r, "k"))
		s.act(ks[len(ks)-1], "req:"+name, name, "쓰는 중", kind, "", d.now.Unix())
	}
	if err := d.flush(s); err != nil {
		return err
	}
	return d.send(name, project, kind, b, ks, d.now.Unix())
}

// send: 잡아 둔 이름(「쓰는 중」)의 요청을 놓고 장부에 — 됐으면 기록 「보냄」 + 열림 → 레인·fix_lane(옛 판이 이미 레인으로 둔 줄은 그대로),
// 쓰기가 실패하면 그 기록을 지우고 옛 판이 레인으로 둔 줄은 열림으로(받은편지에 .req가 없으니 다시 내도 두 번이 아니다). 실패는 한 줄·종료 1이고
// 오류로 올리지 않는다
func (d *disp) send(name, project, kind string, b []byte, ks []string, at int64) error {
	s := &stage{}
	if err := d.post(name, project, b); err != nil {
		d.bad++
		fmt.Fprintf(d.out, "요청 못 씀 %s(결함 %d건) — 장부 열림, 다음 부름에 다시: %v\n", name, len(ks), err)
		for _, k := range ks {
			s.drop(k, "req:"+name)
			s.move(k, "레인", "열림", name, "")
		}
		return d.flush(s)
	}
	d.nReq++
	for _, k := range ks {
		s.act(k, "req:"+name, name, "보냄", kind, "", at)
		s.move(k, "열림", "레인", "", name)
	}
	return d.flush(s)
}

// resume: 「쓰는 중」으로 남은 요청(이름을 잡은 뒤 멈춤 — 놓기 앞이든 뒤든, 옛 판은 장부를 먼저 레인으로 둠)을 그 이름으로 마저 놓는다(이미
// 놓였으면 posted라 다시 놓지 않고 장부만). 놓기가 실패하면 기록을 지우고 한 줄·종료 1, 나머지 단계는 돈다
func (d *disp) resume() error {
	if d.inbox == "" || d.dry {
		return nil
	}
	type held struct {
		kind string
		at   int64
		ks   []string
	}
	todo, names := map[string]*held{}, []string(nil)
	for _, a := range d.acts {
		if !strings.HasPrefix(a.act, "req:") || a.state != "쓰는 중" || !reqNameRe.MatchString(a.name) || !defectArgRe.MatchString(a.k) {
			continue
		}
		if todo[a.name] == nil {
			todo[a.name] = &held{kind: a.kind, at: a.at}
			names = append(names, a.name)
		}
		todo[a.name].ks = append(todo[a.name].ks, a.k)
	}
	for _, name := range names {
		h := todo[name]
		rs, err := d.defRows("k IN ('" + strings.Join(h.ks, "','") + "') AND (status = '열림' OR status = '레인' AND fix_lane = '" + name + "')")
		if err != nil {
			return err
		}
		sort, project, _ := strings.Cut(h.kind, " ")
		if !projRe.MatchString(project) {
			project = defectProject
		}
		if len(rs) == 0 { // 장부 줄이 그사이 다른 상태로 갔으면(사람이 정함) 놓지 않는다 — 아직 안 놓였으면 잡은 이름만 지우고,
			// 이미 놓였으면(posted) 기록을 「보냄」으로 남긴다: 지우면 다시 열릴 때 같은 이름을 다시 지어 post가 「이미 놓임」으로 아무것도
			// 안 쓰고 옛 done/<이름>.md가 새 결함을 닫았다(ht-audit-fix-1212 J1). 장부 상태는 사람이 정한 그대로
			sent := posted(d.inbox, name)
			s := &stage{}
			for _, k := range h.ks {
				if sent {
					s.act(k, "req:"+name, name, "보냄", h.kind, "", h.at)
				} else {
					s.drop(k, "req:"+name)
				}
			}
			if err := d.flush(s); err != nil {
				return err
			}
			continue
		}
		title := cell0(rs[0], "title")
		if g, low := strings.CutPrefix(sort, "낮음:"); low { // 처음 지은 제목 그대로(감사 atpfxxd L-4)
			title = lowTitle(g, len(rs))
		}
		b, err := brief(name, title, rs, d.triNotes(rs))
		if err != nil {
			return fmt.Errorf("요청 %s 다시 만들기: %w", name, err)
		}
		var ks []string // 그사이 떠난 줄의 기록은 「쓰는 중」으로 남아 다음 부름에 위(len(rs) == 0 — 놓였으니 「보냄」)로 간다
		for _, r := range rs {
			ks = append(ks, cell0(r, "k"))
		}
		if err := d.send(name, project, h.kind, b, ks, h.at); err != nil {
			return err
		}
	}
	return nil
}

// readResult: done/<이름>.md 마지막 글 줄(병합기 착지 꼬리 줄이 붙었으면 그 앞 「결과: 」 줄), 없으면 rejected/<이름>.why(「받은편지 거절: 」), 둘 다 없으면 ok=false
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
	line := ls[len(ls)-1]
	if pre == "" && strings.HasPrefix(line, "착지 ") {
		for i := len(ls) - 2; i >= 0; i-- {
			if p := strings.TrimSpace(ls[i]); p != "" {
				if strings.HasPrefix(p, "결과: ") {
					line = p
				}
				break
			}
		}
	}
	return pre + cutLine(line, noteMax), true, nil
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
		rs, err := defectRead(d.db, fmt.Sprintf("SELECT 1 AS x FROM provenance WHERE (sha LIKE '%s%%' OR '%s' LIKE sha || '%%') AND lane <> '%s' "+
			"AND %s < %d LIMIT 1;", sha, sha, name, sqlUnix("landed_at"), reqAt))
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
		if !defectArgRe.MatchString(k) {
			continue
		}
		if n := d.inFlight(k); n != "" {
			d.nLater++
			fmt.Fprintf(d.out, "결함 %s: 앞 요청 %s의 결과를 기다림 — 받은 뒤 다시 나눔\n", k[:12], n)
			continue
		}
		switch {
		case cell0(r, "risk") != "":
			if err := d.risk(r, d.nextName("dfx", k, taken), riskWhy(r)); err != nil {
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

// inFlight: 그 결함의 앞 요청이 아직 도는가 — 기록 「보냄」(결과 못 받음)이고 그 이름이 이 받은편지에 놓였거나 지나간(posted) 이름. 놓은 뒤
// 장부 적기 전에 사람이 상태를 바꿔 옮김이 무효였거나(fix_lane 빈 채 보냄) 놓인 요청을 resume이 보냄으로 남긴 결함이 다시 열려도 두 번째
// 레인을 내지 않는다(ht-audit-fix-1212 J2). 받은편지에 없는 이름은 장부 scan의 걸린 레인 되돌리기(heldLanes)와 같게 기다리지 않는다
func (d *disp) inFlight(k string) string {
	if d.inbox == "" {
		return ""
	}
	for _, a := range d.acts {
		if a.k == k && strings.HasPrefix(a.act, "req:") && a.state == "보냄" && reqNameRe.MatchString(a.name) && posted(d.inbox, a.name) {
			return a.name
		}
	}
	return ""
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

// risk: 위험 영역 — 요청을 쓰지 않고 지시문 초안(DB 옆 drafts/<열쇠>.md)만, 지휘에 막힘 한 번(키 hd:<열쇠>), 장부 「결정 필요」.
// why는 갈래를 정한 자리가 넘긴 까닭 한 토막(장부 칸 riskWhy · 분류 새결함의 고칠 파일 normal) — 알림 글에 그대로
func (d *disp) risk(r map[string]any, name, why string) error {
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
	if d.notify("막힘", fmt.Sprintf("결함 %s 위험 영역 — 결정 필요: %s · %s · 지시문 초안 %s", k[:12], cutLine(why, 200), cell0(r, "title"), p),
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
