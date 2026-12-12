package main

// 지휘 옆 worker 입증: 지휘가 `hc run --bg --name … -- <에이전트>`로 띄우고 `herdr-balance --add`로 붙인 칸은 parent도 hc-lane 라벨도
// 없고 where가 있어 「사람이 연 칸」 보호에 영영 남았다(2026-12-12). herdr-balance 상태 파일·탭 목록·자식 유무로 입증될 때만 worker로
// 본다 — 하나라도 모르면 보존(사람이 이름 붙여 연 칸도 상태 파일 배열에 들 수 있어 배열 소속만으로는 입증 아님)

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"herdr-tools/internal/hcjson"
)

// balancedWorker: parent도 hc-lane 라벨도 없는 일반 칸이 herdr-balance가 지휘 옆에 붙인 worker인가. 아니면 (false, 까닭 한 줄)
func balancedWorker(t map[string]any, r runner) (bool, string) {
	addr, status, tab := str(t, "address"), obj(t, "status"), str(obj(t, "labels"), "herdr.tab")
	turn, _ := num(t, "turn")
	created, _ := num(t, "created_ms")
	switch { // 값싼 것 먼저(hc 부르기 전)
	case str(t, "name") == "":
		return false, "이름 없음"
	case truthy(t["shell"]):
		return false, "셸 칸"
	case !truthy(status["app"]):
		return false, "에이전트 아님(status.app 없음)"
	case str(status, "state") != "done":
		return false, "done 아님(" + str(status, "state") + ")"
	case t["task_arg"] != true:
		return false, "첫 작업을 인자로 받은 명령 실행 아님(사람이 연 에이전트 창일 수 있음)"
	case turn < 1:
		return false, "실행한 턴 없음(turn 0)"
	case tab == "":
		return false, "탭 라벨(herdr.tab) 없음"
	case created <= 0:
		return false, "created_ms 없음"
	case addr != "" && os.Getenv("HC_TERMINAL_ID") == addr:
		return false, "이 쓸기를 부른 터미널 자신"
	}
	if why := leadRegistered(t); why != "" {
		return false, why
	}
	// herdr-balance 상태 파일(<탭>.json — 주소 글 배열, main 빼고). 맞추는 중(<탭>.pending.json)이면 모름
	base := filepath.Join(home, ".local/state/herdr-balance", strings.ReplaceAll(tab, "/", "__"))
	if _, err := os.Lstat(base + ".pending.json"); err == nil || !os.IsNotExist(err) {
		return false, "herdr-balance 맞추는 중(pending) 또는 확인 못 함"
	}
	st, err := os.Stat(base + ".json")
	if err != nil {
		return false, "herdr-balance 상태 파일 없음·못 읽음"
	}
	b, err := os.ReadFile(base + ".json")
	if err != nil {
		return false, "herdr-balance 상태 파일 못 읽음"
	}
	ws, ok := strList(b)
	if !ok {
		return false, "herdr-balance 상태 파일 판독 실패"
	}
	if !ws[addr] {
		return false, "herdr-balance 상태 파일(탭 " + tab + ")에 없음"
	}
	if st.ModTime().UnixMilli() <= int64(created) { // 옛 실행의 낡은 기록·주소 재사용
		return false, "상태 파일이 이 터미널이 뜨기 전 것(주소 재사용 의심)"
	}
	// 지금 그 탭에 자신과 지휘(배열 밖 이 기계 에이전트)가 함께 있나
	res := r(2*time.Minute, nil, "hc", "ls", "--json", "--label", "herdr.tab="+tab)
	if res.err != nil || res.rc != 0 {
		return false, "hc ls --label 실패 — 탭 구성 모름"
	}
	l, err := hcjson.ParseList([]byte(res.out))
	if err != nil {
		return false, "hc ls --label 판독 실패 — 탭 구성 모름"
	}
	self, lead := false, false
	for _, x := range l.Terminals {
		if x.Unknown != "" {
			return false, "탭 목록에 읽지 못한 터미널 " + x.Address
		}
		switch {
		case x.State != "live" || strings.Contains(x.Address, "/"):
		case x.Address == addr:
			self = true
		case !ws[x.Address] && x.Agent != "" && !shellName(x.Agent) && x.Status != "":
			lead = true
		}
	}
	if !self {
		return false, "지금 탭 " + tab + " 목록에 없음(탭 옮김)"
	}
	if !lead {
		return false, "탭에 지휘(배열 밖 에이전트)가 없음"
	}
	return openChildren(addr, r)
}

// openChildren: 이 기계 live 터미널 가운데 parent가 addr인 것이 없으면 (true, ""). 하나라도 있거나 모르면 (false, 까닭) — 지휘다
func openChildren(addr string, r runner) (bool, string) {
	res := r(2*time.Minute, nil, "hc", "ls", "--json")
	if res.err != nil || res.rc != 0 {
		return false, "hc ls 실패 — 자식 터미널 모름"
	}
	l, err := hcjson.ParseList([]byte(res.out))
	if err != nil {
		return false, "hc ls 판독 실패 — 자식 터미널 모름"
	}
	for _, x := range l.Terminals {
		if x.Address == addr || x.State != "live" || strings.Contains(x.Address, "/") {
			continue
		}
		g := r(30*time.Second, nil, "hc", "get", x.Address, "--json")
		if g.err != nil {
			return false, "hc get " + x.Address + " 실패 — 자식인지 모름"
		}
		c, found, err := hcjson.ParseGet([]byte(hcjson.GetOut(g.out, g.errs, g.rc)), g.rc, x.Address)
		switch {
		case err != nil:
			return false, "hc get " + x.Address + " 실패 — 자식인지 모름"
		case !found || c.State != "live": // 그사이 끝남·사라짐
		case c.Parent == addr:
			return false, "열린 자식 " + x.Address + " 이 있음(지휘)"
		}
	}
	return true, ""
}

// whereWhy: 사람이 연 칸(where) 보호 줄 — worker 입증을 못 한 까닭이 있으면 붙인다(--dry-run·남김 기록이 그대로 보인다)
func whereWhy(balwhy string) string {
	if balwhy == "" {
		return "보호: 사람이 연 칸(where)"
	}
	return "보호: 사람이 연 칸(where) — worker 입증 못 함: " + balwhy
}

// leadRegistered: 이 실행(<주소>@<created_ms>)이 hc-lane 사건에 레인의 지휘(주인 칸)로, 또는 주소가 받는 쪽(--to)으로 적혔으면 그 까닭
// (지휘 등록 — 닫지 않는다). 사건 파일을 못 읽으면 모름(없는 파일은 등록 없음)
func leadRegistered(t map[string]any) string {
	rows, err := eventRows("")
	if err != nil && !os.IsNotExist(err) {
		return "hc-lane 사건 못 읽음 — 지휘 등록 모름"
	}
	addr := str(t, "address")
	run := addr + "@" + pyStr(t["created_ms"])
	for _, y := range rows {
		if y.Owner == run || strings.HasSuffix(y.Owner, "/"+run) {
			return "hc-lane 레인 " + y.Lane + " 의 지휘로 등록됨"
		}
		for _, to := range strings.Split(y.To, ",") {
			if to = strings.TrimSpace(to); to == addr || strings.HasSuffix(to, "/"+addr) {
				return "hc-lane 사건의 받는 지휘(--to)로 적힘"
			}
		}
	}
	return ""
}

// memoRunner: 한 바퀴 안에서 같은 명령(이름·인자)의 결과를 한 번만 묻는다 — 지휘 옆 worker 여럿이 같은 hc ls·hc get을 되풀이하지 않게
// (restMain도 같은 재료를 나눠 쓴다). 닫기 직전 재확인(closeTerm의 hc get)은 이 실행기를 쓰지 않는다
func memoRunner(r runner) runner {
	memo := map[string]result{}
	return func(d time.Duration, env []string, name string, args ...string) result {
		k := name + " " + strings.Join(args, " ")
		if x, ok := memo[k]; ok {
			return x
		}
		x := r(d, env, name, args...)
		memo[k] = x
		return x
	}
}

// strList: 글 배열 JSON만(null·글 아닌 원소·찌꺼기는 실패) — 원소 집합으로
func strList(b []byte) (map[string]bool, bool) {
	var a []any
	if s := strings.TrimSpace(string(b)); !strings.HasPrefix(s, "[") || json.Unmarshal(b, &a) != nil {
		return nil, false
	}
	m := map[string]bool{}
	for _, x := range a {
		s, ok := x.(string)
		if !ok {
			return nil, false
		}
		m[s] = true
	}
	return m, true
}
