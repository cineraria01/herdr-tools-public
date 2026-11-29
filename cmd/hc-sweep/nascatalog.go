package main

// NAS 등록부(2026-11-30 사용자 결정 「등록부(카탈로그) 방식」, docs/hc-sweep/nas-lifecycle.md): NAS 쪽 묶음을 이름 꼴로 추측하지 않고
// 올린 쪽이 적는 <공유 폴더>/.catalog/*.tsv 줄만 본다(이름 꼴 추측이 감사 두 번 같은 결함을 냈다 — atp9pkh·atp9s5y 높음 1).
//   줄: 기계<TAB>안내파일<TAB>원래경로<TAB>NAS경로(<공유 폴더>/…, 폴더면 /로 끝)<TAB>크기<TAB>체크섬목록(<공유 폴더>/…)<TAB>옮긴날(YYYY-MM-DD).
//     NAS경로가 .tar면 짝 <NAS경로>.sha256도 그 묶음
//   쓰는 쪽마다 제 파일 하나(같은 파일을 둘이 안 씀): hc-sweep A는 .catalog/hc-sweep-<기계>.tsv(nas.lock 안), 다른 이동·손으로 옮긴 것은
//     그쪽 파일. 줄은 덧붙이기만
//   지운 기록: 보관 기계만 쓰는 .catalog/deleted.tsv(NAS경로<TAB>지운날<TAB>까닭) — 옮긴날 이후에 지운 NAS경로는 「없음」

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	catalogDir     = ".catalog"
	catalogDeleted = ".catalog/deleted.tsv"
	catalogHead    = "#기계\t안내파일\t원래경로\tNAS경로\t크기\t체크섬목록\t옮긴날"
	deletedHead    = "#NAS경로\t지운날\t까닭"
)

// catUnit: 등록된 묶음 하나
type catUnit struct {
	path string    // 공유 폴더 기준 NAS경로(폴더면 끝 / 없이)
	dir  bool      // 폴더 묶음
	sum  string    // 체크섬목록(공유 폴더 기준)
	day  time.Time // 옮긴날 — 나이는 이것으로만 센다(mtime은 안 본다)
	ps   []string  // 지금 목록에 있는 그 묶음의 파일
	size int64
	// unknown: 폴더 묶음인데 체크섬목록을 몰라 무엇이 묶음 파일인지 모름 — 통째 지킨다(ps는 그 아래 전부)
	unknown bool
}

// nasPath: NAS에 적는 꼴(<공유 폴더>/…, 폴더면 /로 끝)
func (c *nasCtx) nasPath(u *catUnit) string {
	if u.dir {
		return c.share + "/" + u.path + "/"
	}
	return c.share + "/" + u.path
}

// catPath: 등록부 칸의 「<공유 폴더>/…」를 공유 폴더 기준으로(끝 / 는 dir). 앞이 다르거나 ..·빈 조각이 있으면 ok=false
func (c *nasCtx) catPath(v string) (p string, dir, ok bool) {
	p, ok = strings.CutPrefix(v, c.share+"/")
	dir = strings.HasSuffix(p, "/")
	p = strings.TrimSuffix(p, "/")
	if !ok || p == "" || path.Clean(p) != p || p == ".." || strings.HasPrefix(p, "../") {
		return "", false, false
	}
	return p, dir, true
}

// parseCatalog: 등록부 한 파일의 줄을 units에 더한다. 칸이 틀린 줄이 하나라도 있으면 오류(그 실행은 아무것도 안 지움).
// 같은 묶음을 두 번 적었으면 더 새 옮긴날(젊게 봐 오래 지킨다)
func (c *nasCtx) parseCatalog(name, body string, units map[string]*catUnit) error {
	for i, l := range strings.Split(body, "\n") {
		l = strings.TrimRight(l, "\r")
		if strings.TrimSpace(l) == "" || strings.HasPrefix(l, "#") {
			continue
		}
		bad := func(what string) error { return fmt.Errorf("%s %d줄: %s", name, i+1, what) }
		f := strings.Split(l, "\t")
		if len(f) != 7 {
			return bad(fmt.Sprintf("칸이 %d개(7개여야)", len(f)))
		}
		p, dir, ok := c.catPath(f[3])
		if !ok {
			return bad("NAS경로가 " + c.share + "/로 시작하는 경로가 아님")
		}
		if !depthOK(p, dir) {
			return bad("NAS경로가 너무 얕거나 모르는 자리(qa/<저장소>/<기계>/<항목>·archive/<기계>/<…>/<폴더>/·archive/<기계>/<파일>·tools/<이름>/<판>·media/<항목>)")
		}
		sum, sdir, ok := c.catPath(f[5])
		if !ok || sdir {
			return bad("체크섬목록이 " + c.share + "/로 시작하는 파일 경로가 아님")
		}
		if n, err := strconv.ParseInt(f[4], 10, 64); err != nil || n < 0 {
			return bad("크기가 0 이상 정수가 아님")
		}
		day, err := time.ParseInLocation("2006-01-02", f[6], time.Local)
		if err != nil || f[0] == "" {
			return bad("옮긴날(YYYY-MM-DD)·기계가 틀림")
		}
		if u := units[p]; u != nil && u.dir != dir {
			return bad("같은 NAS경로를 폴더·파일로 따로 적음")
		} else if u != nil && day.Before(u.day) {
			continue // 같은 NAS경로는 가장 새 옮긴날 줄의 칸을 통째로(같은 날이면 뒤 줄)
		}
		units[p] = &catUnit{path: p, dir: dir, sum: sum, day: day}
	}
	return nil
}

// depthOK: 묶음 경로가 너무 얕지 않은가 — 실수 줄 하나가 넓은 자리를 통째로 묶지 않게(감사 atp9u0s 중간 1). 모르는 맨 위 자리도 거절.
// archive 파일 묶음은 archive/<기계>/<파일>도 받는다 — 파일 하나(와 짝)만 가리켜 넓지 않고, 진짜 등록부에 그런 줄이 있다(<기계>/<이름>.tar 꼴)
func depthOK(p string, dir bool) bool {
	f := strings.Split(p, "/")
	switch f[0] {
	case "qa": // qa/<저장소>/<기계>/<항목>
		return len(f) >= 4
	case "archive": // archive/<기계>/<한 단계 이상>/<폴더> · archive/<기계>/<파일>
		return len(f) >= 4 || (!dir && len(f) == 3)
	case "tools": // tools/<이름>/<판>
		return len(f) >= 3
	case "media":
		return len(f) >= 2
	}
	return false
}

// sumMembers: 폴더 묶음에서 지울 파일 — 체크섬목록(sha256sum 꼴, 폴더 기준 상대 경로)에 적힌 파일 가운데 지금 목록에 있는 것 + 체크섬목록
// 자신. 적히지 않은 파일(옮긴날 뒤에 들어온 것·다른 자료)은 등록 안 된 것으로 지킨다(감사 atp9u0s 중간 1 — 「지금 그 폴더 아래 전부」였다).
// 체크섬목록이 없거나 못 읽거나 비었거나 꼴이 틀리면 ok=false(그 묶음은 모름 — 통째 지킴)
func (c *nasCtx) sumMembers(u *catUnit, files map[string]nasEntry) (ps []string, size int64, ok bool) {
	if _, has := files[u.sum]; !has {
		return nil, 0, false
	}
	res := c.rc(2*time.Minute, "cat", c.at(u.sum))
	if !rcOK(res) {
		return nil, 0, false
	}
	n := 0
	for _, l := range strings.Split(res.out, "\n") {
		if l = strings.TrimRight(l, "\r"); strings.TrimSpace(l) == "" {
			continue
		}
		h, rel, cut := strings.Cut(l, "  ") // 「<hex>  <경로>」, 이진 표시 꼴 「<hex> *<경로>」도
		if !cut {
			h, rel, cut = strings.Cut(l, " *")
		}
		rel = strings.TrimPrefix(rel, "./")
		if _, err := hex.DecodeString(h); !cut || err != nil || len(h) != 64 || rel == "" || path.Clean(rel) != rel || rel == ".." ||
			strings.HasPrefix(rel, "../") || strings.HasPrefix(rel, "/") {
			return nil, 0, false
		}
		n++
		if e, has := files[u.path+"/"+rel]; has {
			ps, size = append(ps, u.path+"/"+rel), size+e.Size
		}
	}
	if n == 0 {
		return nil, 0, false
	}
	ps, size = append(ps, u.sum), size+files[u.sum].Size
	sort.Strings(ps)
	return ps, size, true
}

// sumUnknown: 폴더 묶음의 체크섬목록을 몰라 통째 지킨다는 알림(묶음마다 한 번 — 키는 경로의 해시)
func (c *nasCtx) sumUnknown(u *catUnit) {
	msg := fmt.Sprintf("NAS 보관 기한: 폴더 묶음 %s의 체크섬목록(%s)이 없거나 못 읽거나 비었거나 꼴이 틀림 — 그 묶음은 통째로 지킴", u.path, u.sum)
	fmt.Println(msg)
	if !c.dry {
		h := sha256.Sum256([]byte(u.path))
		c.alert("막힘", "hc-nas-unknown", msg, "hc-nas-unknown:sum:"+hex.EncodeToString(h[:6]))
	}
}

// parseDeleted: deleted.tsv — NAS경로 → 지운날. 칸이 틀린 줄이 있으면 오류
func (c *nasCtx) parseDeleted(body string) (map[string]time.Time, error) {
	gone := map[string]time.Time{}
	for i, l := range strings.Split(body, "\n") {
		l = strings.TrimRight(l, "\r")
		if strings.TrimSpace(l) == "" || strings.HasPrefix(l, "#") {
			continue
		}
		f := strings.Split(l, "\t")
		bad := fmt.Errorf("%s %d줄: NAS경로<TAB>지운날<TAB>까닭 꼴이 아님", catalogDeleted, i+1)
		if len(f) != 3 {
			return nil, bad
		}
		p, _, ok := c.catPath(f[0])
		day, err := time.ParseInLocation("2006-01-02", f[1], time.Local)
		if !ok || err != nil {
			return nil, bad
		}
		if day.After(gone[p]) {
			gone[p] = day
		}
	}
	return gone, nil
}

// readCatalog: 목록에 있는 .catalog/*.tsv(deleted.tsv 빼고)를 모두 읽어 등록된 묶음과 그 파일. bad = 칸이 틀린 줄(아무것도 안 지움),
// failed = rclone이 못 읽음. 등록부가 하나도 없으면 묶음 0(지울 것 없음)
func (c *nasCtx) readCatalog(files map[string]nasEntry) (units map[string]*catUnit, bad string, failed bool) {
	cat := func(p string) (string, bool) {
		res := c.rc(2*time.Minute, "cat", c.at(p))
		if !rcOK(res) {
			fmt.Println("NAS 기한: 등록부를 못 읽음 — 아무것도 안 지움:", p, rcWhy(res))
			return "", false
		}
		return res.out, true
	}
	var names []string
	for p := range files {
		if d, base := path.Split(p); d == catalogDir+"/" && strings.HasSuffix(base, ".tsv") && p != catalogDeleted {
			names = append(names, p)
		}
	}
	sort.Strings(names)
	units = map[string]*catUnit{}
	for _, n := range names {
		body, ok := cat(n)
		if !ok {
			return nil, "", true
		}
		if err := c.parseCatalog(n, body, units); err != nil {
			return nil, err.Error(), false
		}
	}
	if _, has := files[catalogDeleted]; has {
		body, ok := cat(catalogDeleted)
		if !ok {
			return nil, "", true
		}
		gone, err := c.parseDeleted(body)
		if err != nil {
			return nil, err.Error(), false
		}
		for p, d := range gone {
			if u := units[p]; u != nil && !d.Before(u.day) { // 옮긴날 이후에 지움 — 다시 올려 새로 등록한 것은 그대로
				delete(units, p)
			}
		}
	}
	for _, u := range units { // 묶음의 파일: 폴더면 체크섬목록에 적힌 것, 파일이면 그것(.tar면 짝 .sha256도), 그리고 체크섬목록
		add := func(p string) {
			if e, ok := files[p]; ok {
				u.ps, u.size = append(u.ps, p), u.size+e.Size
			}
		}
		if u.dir {
			var under []string
			for p := range files {
				if strings.HasPrefix(p, u.path+"/") {
					under = append(under, p)
				}
			}
			if _, has := files[u.sum]; len(under) == 0 && !has {
				continue // NAS에 아무것도 없음 — 할 것 없음
			}
			ok := false
			if u.ps, u.size, ok = c.sumMembers(u, files); !ok {
				// 모름: 그 아래 전부를 묶음 파일로 두어(남이 지우지 못하게 alive) 통째 지킨다
				u.unknown, u.ps, u.size = true, nil, 0
				for _, p := range under {
					add(p)
				}
				if u.sum != u.path && !strings.HasPrefix(u.sum, u.path+"/") {
					add(u.sum)
				}
				sort.Strings(u.ps)
				c.sumUnknown(u)
			}
			continue
		}
		add(u.path)
		if strings.HasSuffix(u.path, ".tar") {
			add(u.path + ".sha256")
		}
		if u.sum != u.path && u.sum != u.path+".sha256" {
			add(u.sum)
		}
		sort.Strings(u.ps)
	}
	return units, "", false
}

// appendNAS: 공유 폴더 안 텍스트 파일 p(등록부·지운 기록)에 줄들을 덧붙인다 — 있는지 목록으로 보고(없으면 머리 줄부터), 받아 더해
// 올리고, 다시 읽어 같은지 본다. NAS가 안 닿거나 다르면 오류(덮어쓰지 않는다 — 못 읽은 것을 「없음」으로 보지 않는다)
func (c *nasCtx) appendNAS(p, head, lines string) error {
	ls := c.rc(2*time.Minute, "lsjson", "--files-only", c.at(path.Dir(p)))
	var have []struct{ Path string }
	switch {
	case rcOK(ls):
		if err := json.Unmarshal([]byte(ls.out), &have); err != nil {
			return fmt.Errorf("%s 목록 꼴이 틀림", path.Dir(p))
		}
	case ls.err == nil && ls.rc == 3: // 폴더 없음 — 처음
	default:
		return fmt.Errorf("%s 목록 실패: %s", path.Dir(p), rcWhy(ls))
	}
	body := head + "\n"
	for _, h := range have {
		if h.Path != path.Base(p) {
			continue
		}
		res := c.rc(2*time.Minute, "cat", c.at(p))
		if !rcOK(res) {
			return fmt.Errorf("%s 못 읽음: %s", p, rcWhy(res))
		}
		if body = res.out; body != "" && !strings.HasSuffix(body, "\n") {
			body += "\n"
		}
	}
	body += lines + "\n"
	if !c.put(p, body) {
		return fmt.Errorf("%s 못 씀", p)
	}
	if back := c.rc(2*time.Minute, "cat", c.at(p)); !rcOK(back) || back.out != body {
		return fmt.Errorf("%s 다시 읽어 보니 다름", p)
	}
	return nil
}

// catalogLine: A가 제 등록부에 적는 한 줄(NAS경로는 tar, 체크섬목록은 .files.sha256)
func (c *nasCtx) catalogLine(q qaCand, rel string, size int64) string {
	return strings.Join([]string{c.machine, q.qa + "/NAS-ARCHIVE.tsv", q.dir, c.share + "/" + rel + "/" + q.date + ".tar",
		strconv.FormatInt(size, 10), c.share + "/" + rel + "/" + q.date + ".files.sha256", c.today()}, "\t")
}

// catalogFile: 이 기계 hc-sweep A의 등록부(쓰는 쪽마다 제 파일 하나)
func (c *nasCtx) catalogFile() string { return catalogDir + "/hc-sweep-" + c.machine + ".tsv" }
