package main

// NAS 보관 기한(C, nas.go의 한 단계 — 손잡이 nas_retention_host인 한 기계에서만, 하루 한 번). docs/hc-sweep/nas-lifecycle.md.
// 등록부(nascatalog.go)에 있는 묶음만 본다 — 나이는 등록부의 옮긴날, 등록부에 없는 것은 어떤 모양이든 안 지운다:
//   qa/      옮긴날이 nas_qa_days일 넘은 묶음      archive/ nas_archive_days일 넘은 묶음
//   tools/<이름>/ 등록된 판(tools/<이름>/<판>…)을 옮긴날 새 순으로 nas_tools_keep판만 남김      media/·그 밖 자동으로 안 지움
// 지키기(nasref.go): KEEP.txt(없거나 못 읽으면 아무것도 안 지우고 알림)·문서 참조. 등록부를 하나라도 못 읽거나 칸이 틀린 줄이 있어도 아무것도
// 안 지우고 알림. 예고 두 단계: 그날 기한 넘은 파일을 .retention/pending-<날짜>.txt로 쓰고 사건 hc-nas-expire, 다음 날 이후 실행이 가장 최근
// 예고에 있었고 지금도 기한 넘었고 지키지 않는 것만 지운다(rclone delete → NAS 휴지통). 할당량 지킴은 예고 없이 등록된 qa/만(사건 hc-nas-quota).
// 묶음을 다 지우면 .catalog/deleted.tsv에 한 줄(등록부 줄은 고치지 않는다)

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/atomic"
)

type nasEntry struct {
	Path    string
	Size    int64
	ModTime time.Time
	IsDir   bool
}

var nasPendingRe = regexp.MustCompile(`^\.retention/pending-(\d{4}-\d{2}-\d{2})\.txt$`)

// retention: C 한 실행. failed = 목록·읽기·쓰기·지우기 가운데 rclone 실패(그 뒤로는 안 지움)
func (c *nasCtx) retention() (failed bool) {
	t0 := time.Now()
	res := c.rc(10*time.Minute, "lsjson", "-R", "--exclude", "/#recycle/**", c.at(""))
	var all []nasEntry
	if !rcOK(res) || json.Unmarshal([]byte(res.out), &all) != nil {
		fmt.Println("NAS 기한: 목록을 못 읽음 — 아무것도 안 지움:", rcWhy(res))
		return true
	}
	files := map[string]nasEntry{}
	for _, e := range all {
		if !e.IsDir && !strings.Contains(e.Path, "\n") {
			files[e.Path] = e
		}
	}
	// 사용량 한 장(웹 상황판 — noteUsage): 목록을 읽은 뒤로는 어느 길로 끝나든 그때까지 안 것으로
	var units map[string]*catUnit
	var pend []string
	gone := map[string]bool{}
	defer func() { c.noteUsage(files, units, gone, pend, time.Since(t0)) }()
	unknown := func(key, msg string) {
		fmt.Println(msg)
		if !c.dry {
			c.alert("막힘", "hc-nas-unknown", msg, "hc-nas-unknown:"+key+":"+c.today())
		}
	}
	keep, ok, failed := c.readKeep(files)
	if failed {
		return true
	}
	if !ok {
		unknown("keep", fmt.Sprintf("NAS 보관 기한: %s:%s/KEEP.txt가 없거나 못 읽음 — 기한·할당량 지킴 모두 아무것도 안 지움(만들어 두면 다음 날 다시 봄)", c.remote, c.share))
		return false
	}
	cat, bad, failed := c.readCatalog(files)
	if failed {
		return true
	}
	if bad == "" {
		units = cat // 틀린 줄이 있으면 묶음 수는 모름
	}
	if bad != "" {
		unknown("catalog", "NAS 보관 기한: 등록부 줄이 틀림("+bad+") — 기한·할당량 지킴 모두 아무것도 안 지움")
		return false
	}
	c.refs = map[string]map[string]bool{}
	exp, why, docHeld := c.expired(units, keep)
	prev, failed := c.lastPending(files)
	if failed {
		return true
	}
	var del []string
	for _, p := range exp {
		if prev[p] {
			del = append(del, p)
		} else {
			pend = append(pend, p)
		}
	}
	if c.dry {
		dryGone := map[string]bool{}
		for _, p := range del {
			dryGone[p] = true
		}
		in := map[string]bool{}
		for _, u := range units {
			for _, p := range u.ps {
				in[p] = true
			}
		}
		fmt.Printf("NAS 기한 (할 것): 등록된 묶음 %d개(파일 %d개, 등록 안 된 파일 %d개는 안 봄) · 지울 것 %d개 %s · 예고할 것 %d개 %s · 문서가 가리켜 지킴 %d묶음\n",
			len(units), len(in), len(files)-len(in), len(del), sizeOf(files, del), len(pend), sizeOf(files, pend), docHeld)
		for _, p := range del {
			fmt.Println("NAS 기한 (지울 것):", p)
		}
		for _, p := range pend {
			fmt.Println("NAS 기한 (예고할 것):", p)
		}
		return c.quota(files, units, keep, dryGone)
	}
	if _, done := files[".retention/pending-"+c.today()+".txt"]; !done && len(pend) > 0 {
		body := "# " + c.today() + " 기한 넘음 — 다음 날 이후 지움(KEEP.txt에 올리면 안 지움)\n" + strings.Join(pend, "\n") + "\n"
		if !c.put(".retention/pending-"+c.today()+".txt", body) {
			return true
		}
		head := pend
		if len(head) > 5 {
			head = head[:5]
		}
		c.alert("중간", "hc-nas-expire", fmt.Sprintf("NAS 보관 기한 예고: %d개 %s를 다음 날 이후 지움(%s:%s/.retention/pending-%s.txt, 지키려면 KEEP.txt · 문서가 가리켜 지킴 %d묶음) — %s",
			len(pend), sizeOf(files, pend), c.remote, c.share, c.today(), docHeld, strings.Join(head, " · ")), "hc-nas-expire:"+c.today())
	}
	if len(del) > 0 {
		if !c.deleteAll(del) {
			return true
		}
		for _, p := range del { // 실제 지움 성공 뒤에만 사용량 한 장(noteUsage)에서 뺀다
			gone[p] = true
		}
		fmt.Printf("NAS 기한: 지움 %d개 %s\n", len(del), sizeOf(files, del))
		record("nas:"+c.remote+":"+c.share, "-", "NAS 보관 기한 지움(예고 뒤)", "-", "-", fmt.Sprintf("%d개 %s", len(del), sizeOf(files, del)))
		if !c.noteDeleted(units, gone, why) {
			return true
		}
	}
	return c.quota(files, units, keep, gone)
}

func sizeOf(files map[string]nasEntry, ps []string) string {
	var n int64
	for _, p := range ps {
		n += files[p].Size
	}
	return fmt.Sprintf("%.2fGB", float64(n)/gb)
}

// readKeep: KEEP.txt의 무늬. ok=false = 없음·꼴이 틀림(아무것도 안 지움), failed = 있는데 rclone이 못 읽음
func (c *nasCtx) readKeep(files map[string]nasEntry) (pats []string, ok, failed bool) {
	if _, has := files["KEEP.txt"]; !has {
		return nil, false, false
	}
	res := c.rc(2*time.Minute, "cat", c.at("KEEP.txt"))
	if !rcOK(res) {
		fmt.Println("NAS 기한: KEEP.txt를 못 읽음 — 아무것도 안 지움:", rcWhy(res))
		return nil, false, true
	}
	for _, l := range strings.Split(res.out, "\n") {
		l = strings.Trim(strings.TrimSpace(l), "/")
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		if _, err := path.Match(l, ""); err != nil {
			fmt.Println("NAS 기한: KEEP.txt 무늬가 틀림 —", l)
			return nil, false, false
		}
		pats = append(pats, l)
	}
	return pats, true, false
}

// kept: p나 그 위 폴더가 KEEP 무늬에 걸리나(path.Match — * 는 경로 조각 하나)
func kept(pats []string, p string) bool {
	for q := p; q != "." && q != "/" && q != ""; q = path.Dir(q) {
		for _, pat := range pats {
			if m, _ := path.Match(pat, q); m {
				return true
			}
		}
	}
	return false
}

// tooling: 어떤 묶음에 들어도 지우지 않는 자리 — 등록부·KEEP·README·예고 목록
func tooling(p string) bool {
	return strings.HasPrefix(p, catalogDir+"/") || strings.HasPrefix(p, ".retention/") || p == "KEEP.txt" || p == "README.md"
}

// expired: 등록된 묶음 가운데 기한이 넘었고 지키지 않는 것의 파일(이름순), 묶음 → 까닭, 문서가 가리켜 지킨 묶음 수.
// 지키는 묶음(기한 안·KEEP·문서 참조·모름)과 겹치는 파일은 뺀다
func (c *nasCtx) expired(units map[string]*catUnit, keep []string) ([]string, map[string]string, int) {
	day0, _ := time.ParseInLocation("2006-01-02", c.today(), time.Local)
	age := func(u *catUnit) int { return int(day0.Sub(u.day).Hours() / 24) }
	vers := map[string]map[string]time.Time{} // tools/<이름> → 판 → 그 판 묶음의 가장 새 옮긴날
	for _, u := range units {
		if f := strings.SplitN(u.path, "/", 4); f[0] == "tools" && len(f) >= 3 {
			n := f[0] + "/" + f[1]
			if vers[n] == nil {
				vers[n] = map[string]time.Time{}
			}
			if u.day.After(vers[n][f[2]]) {
				vers[n][f[2]] = u.day
			}
		}
	}
	oldVer := map[string]bool{} // tools/<이름>/<판> — 새 순으로 nas_tools_keep판 밖
	for n, vs := range vers {
		var ks []string
		for v := range vs {
			ks = append(ks, v)
		}
		sort.Slice(ks, func(i, j int) bool {
			if !vs[ks[i]].Equal(vs[ks[j]]) {
				return vs[ks[i]].After(vs[ks[j]])
			}
			return ks[i] > ks[j]
		})
		for _, v := range ks[min(len(ks), c.toolsKeep):] {
			oldVer[n+"/"+v] = true
		}
	}
	why, alive, docHeld := map[string]string{}, map[string]bool{}, 0
	var cand []*catUnit
	for _, u := range units {
		if len(u.ps) == 0 {
			continue
		}
		reason := ""
		switch f := strings.SplitN(u.path, "/", 4); f[0] {
		case "qa":
			if age(u) > c.qaDays {
				reason = fmt.Sprintf("기한 qa %d일", c.qaDays)
			}
		case "archive":
			if age(u) > c.archiveDays {
				reason = fmt.Sprintf("기한 archive %d일", c.archiveDays)
			}
		case "tools":
			if len(f) >= 3 && oldVer[f[0]+"/"+f[1]+"/"+f[2]] {
				reason = fmt.Sprintf("tools 최근 %d판 밖", c.toolsKeep)
			}
		}
		if reason != "" {
			if held, w := c.unitHeld(u, keep); held {
				if w == "문서" {
					docHeld++
				}
				reason = ""
			}
		}
		if reason == "" {
			for _, p := range u.ps {
				alive[p] = true
			}
			continue
		}
		why[u.path] = reason
		cand = append(cand, u)
	}
	out := map[string]bool{}
	for _, u := range cand {
		for _, p := range u.ps {
			if !alive[p] && !tooling(p) {
				out[p] = true
			}
		}
	}
	var r []string
	for p := range out {
		r = append(r, p)
	}
	sort.Strings(r)
	return r, why, docHeld
}

// lastPending: 오늘 전 가장 최근 예고 목록(없으면 빈 것)
func (c *nasCtx) lastPending(files map[string]nasEntry) (map[string]bool, bool) {
	last, day := "", ""
	for p := range files {
		if m := nasPendingRe.FindStringSubmatch(p); m != nil && m[1] < c.today() && m[1] > day {
			last, day = p, m[1]
		}
	}
	set := map[string]bool{}
	if last == "" {
		return set, false
	}
	res := c.rc(2*time.Minute, "cat", c.at(last))
	if !rcOK(res) {
		fmt.Println("NAS 기한: 예고 목록을 못 읽음 — 아무것도 안 지움:", rcWhy(res))
		return nil, true
	}
	for _, l := range strings.Split(res.out, "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			set[l] = true
		}
	}
	return set, false
}

// put: 글 body를 공유 폴더 안 p에(로컬 파일을 copyto)
func (c *nasCtx) put(p, body string) bool {
	f := filepath.Join(c.state, "nas-put.txt")
	if os.MkdirAll(c.state, 0o755) != nil || os.WriteFile(f, []byte(body), 0o644) != nil {
		fmt.Println("NAS: 임시 파일을 못 씀 —", f)
		return false
	}
	if res := c.rc(2*time.Minute, "copyto", f, c.at(p)); !rcOK(res) {
		fmt.Println("NAS: 쓰기 실패 —", p, rcWhy(res))
		return false
	}
	return true
}

// deleteAll: 공유 폴더 기준 경로들을 rclone delete --files-from-raw로(빈 목록이면 부르지 않는다 — 거르개 없는 delete는 전부를 지운다)
func (c *nasCtx) deleteAll(ps []string) bool {
	if len(ps) == 0 {
		return true
	}
	f := filepath.Join(c.state, "nas-delete.txt")
	body := strings.Join(ps, "\n") + "\n"
	if os.MkdirAll(c.state, 0o755) != nil || os.WriteFile(f, []byte(body), 0o644) != nil {
		fmt.Println("NAS 기한: 지울 목록을 못 씀 — 안 지움")
		return false
	}
	if b, err := os.ReadFile(f); err != nil || string(b) != body {
		fmt.Println("NAS 기한: 지울 목록을 다시 읽어 보니 다름 — 안 지움")
		return false
	}
	if res := c.rc(30*time.Minute, "delete", "--files-from-raw", f, c.at("")); !rcOK(res) {
		fmt.Println("NAS 기한: 지우기 실패:", rcWhy(res))
		return false
	}
	return true
}

// noteDeleted: 파일을 모두 지운 묶음마다 .catalog/deleted.tsv에 한 줄(NAS경로·지운날·까닭) — 등록부 줄은 고치지 않는다
func (c *nasCtx) noteDeleted(units map[string]*catUnit, gone map[string]bool, why map[string]string) bool {
	var lines []string
	for p, u := range units {
		all := why[p] != "" && len(u.ps) > 0
		for _, f := range u.ps {
			all = all && gone[f]
		}
		if all {
			lines = append(lines, c.nasPath(u)+"\t"+c.today()+"\t"+why[p])
		}
	}
	if len(lines) == 0 {
		return true
	}
	sort.Strings(lines)
	if err := c.appendNAS(catalogDeleted, deletedHead, strings.Join(lines, "\n")); err != nil {
		fmt.Println("NAS 기한: 지운 기록을 못 씀(다음 실행은 그 묶음 파일이 없어 건너뜀):", err)
		return false
	}
	return true
}

// quota: 사용량(목록 크기 합 − 이번에 지운 것)이 할당량(GiB)의 nas_quota_pct%를 넘으면 지키지 않는(KEEP·문서 참조) 등록된 qa/ 묶음을 옮긴날 오래된
// 것부터 80% 아래까지 지운다(예고 없이, 사건 hc-nas-quota, 지운 기록 deleted.tsv). media/·archive/·등록 안 된 것은 할당량 때문에 안 지운다 —
// 그래도 넘으면 알림만
func (c *nasCtx) quota(files map[string]nasEntry, units map[string]*catUnit, keep []string, gone map[string]bool) (failed bool) {
	var used int64
	for p, e := range files {
		if !gone[p] {
			used += e.Size
		}
	}
	full := quotaFull(c.quotaGB)
	limit, target := full*int64(c.quotaPct)/100, full*80/100
	if used <= limit {
		return false
	}
	var us []*catUnit
	for _, u := range units {
		touched := len(u.ps) == 0 || !strings.HasPrefix(u.path, "qa/")
		for _, p := range u.ps {
			touched = touched || gone[p] || tooling(p)
		}
		if held, _ := c.unitHeld(u, keep); !touched && !held {
			us = append(us, u)
		}
	}
	sort.Slice(us, func(i, j int) bool {
		if !us[i].day.Equal(us[j].day) {
			return us[i].day.Before(us[j].day)
		}
		return us[i].path < us[j].path
	})
	var del, names []string
	why, cut := map[string]string{}, map[string]bool{}
	after := used
	for _, u := range us {
		if after < target {
			break
		}
		del, names, after = append(del, u.ps...), append(names, u.path), after-u.size
		why[u.path] = "할당량"
		for _, p := range u.ps {
			cut[p] = true
		}
	}
	gib := func(n int64) string { return fmt.Sprintf("%.2fGB", float64(n)/float64(1<<30)) }
	msg := fmt.Sprintf("NAS 할당량 지킴: 사용 %s > %d%%(%s) — 등록된 오래된 qa/ %d묶음 %s 지워 %s로", gib(used), c.quotaPct, gib(limit), len(names),
		gib(used-after), gib(after))
	if c.dry {
		fmt.Println(msg + " (할 것)")
		for _, p := range del {
			fmt.Println("NAS 할당량 (지울 것):", p)
		}
		return false
	}
	if len(del) > 0 {
		if !c.deleteAll(del) {
			return true
		}
		for p := range cut { // 사용량 한 장(noteUsage)의 그날 지움에도
			gone[p] = true
		}
		fmt.Println(msg)
		record("nas:"+c.remote+":"+c.share, "-", "NAS 할당량 지킴(등록된 qa/ 오래된 것부터, 예고 없음)", "-", "-", msg)
		c.alert("중간", "hc-nas-quota", msg+" — "+strings.Join(names, " · "), "hc-nas-quota:"+c.today())
		if !c.noteDeleted(units, cut, why) {
			return true
		}
	}
	if after > limit {
		c.alert("막힘", "hc-nas-quota", fmt.Sprintf("NAS 사용 %s가 할당량 %d%%(%s)를 넘는데 지울 수 있는 등록된 qa/가 없다 — media·archive·KEEP·문서가 가리킨 것·등록 안 된 것은 자동으로 안 지움, 사람이 정한다",
			gib(after), c.quotaPct, gib(limit)), "hc-nas-quota:over:"+c.today())
	}
	return false
}

// noteUsage: 사용량 한 장 <상태>/hc-sweep/nas-usage(「키<TAB>값」, 모름 「-」) — 보관 기계의 hc-fill state가 읽는다(웹 상황판, docs/ops/web.md,
// cmd/hc-fill/statesys.go nasParse). 크기는 이번 목록(휴지통 뺌)에서 이번에 지운 것을 뺀 것, 맨 위 폴더별(qa·archive·media·tools·그 밖).
// 올림 = 등록부의 옮긴날이 오늘인 묶음(어느 기계가 올렸든), 등록부를 못 읽었거나 틀린 줄이 있으면 묶음 수·올림은 모름. 지움 = 이번 실행이 지운 파일
func (c *nasCtx) noteUsage(files map[string]nasEntry, units map[string]*catUnit, gone map[string]bool, pend []string, took time.Duration) {
	if c.dry {
		return
	}
	n := func(v int64) string { return strconv.FormatInt(v, 10) }
	top := map[string]int64{}
	var total, delB, pendB int64
	for p, e := range files {
		if gone[p] {
			delB += e.Size
			continue
		}
		total += e.Size
		k, _, _ := strings.Cut(p, "/")
		if k != "qa" && k != "archive" && k != "media" && k != "tools" || !strings.Contains(p, "/") {
			k = "other"
		}
		top[k] += e.Size
	}
	for _, p := range pend {
		pendB += files[p].Size
	}
	unitsN, up, upB, quota := "-", "-", "-", "-"
	if units != nil {
		var k, b int64
		for _, u := range units {
			if u.day.Format("2006-01-02") == c.today() {
				k, b = k+1, b+u.size
			}
		}
		unitsN, up, upB = n(int64(len(units))), n(k), n(b)
	}
	if c.quotaGB > 0 {
		quota = n(quotaFull(c.quotaGB))
	}
	var b strings.Builder
	for _, kv := range [][2]string{{"at", n(time.Now().Unix())}, {"secs", n(int64(took.Seconds()))}, {"total", n(total)},
		{"qa", n(top["qa"])}, {"archive", n(top["archive"])}, {"media", n(top["media"])}, {"tools", n(top["tools"])}, {"other", n(top["other"])},
		{"quota", quota}, {"units", unitsN}, {"up", up}, {"up_bytes", upB}, {"deleted", n(int64(len(gone)))}, {"deleted_bytes", n(delB)},
		{"pending", n(int64(len(pend)))}, {"pending_bytes", n(pendB)}} {
		b.WriteString(kv[0] + "\t" + kv[1] + "\n")
	}
	err := os.MkdirAll(c.state, 0o755)
	if err == nil {
		err = atomic.WriteFile(filepath.Join(c.state, "nas-usage"), []byte(b.String()), 0o644)
	}
	if err != nil {
		fmt.Println("NAS 사용량 한 장을 못 씀(웹 상황판만 모름):", err)
	}
}

// quotaFull: 할당량 바이트 — DSM의 「GB」는 GiB다. 시험이 작은 할당량을 쓰려 바꾼다
var quotaFull = func(gbs int) int64 { return int64(gbs) << 30 }
