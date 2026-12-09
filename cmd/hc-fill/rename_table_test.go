package main

// 주소·기계 칸 표(renametable.go rnFiles)를 지킨다 — 소스에 나오는 DATA 상태 파일 이름은 표에 있거나 아래 「칸 없음」 표에 까닭과 함께
// 있어야 한다(재감사 2-마·L22: hang·revive 등이 표 밖에 생겨 넘기기·이름 바꾸기 뒤 옛 주소로 남았다). 새 상태 파일이 생기면 이 시험이
// 실패한다 — 기계 이름·터미널 주소가 든 칸이 있으면 rnFiles에, 없으면 rnNoCols에 한 줄

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/knob"
)

// rnNoCols: 기계 이름·터미널 주소 칸이 없는 상태 파일(DATA 밖 이름도) — 이름 → 까닭
var rnNoCols = map[string]string{
	"after-landed.tsv":  "프로젝트 레인 표식 출처 표식",
	"agents.tsv":        "레인 에이전트 프로필",
	"aseat.tsv":         "감사 줄 바퀴 수 처음 알림",
	"audit-proj.tsv":    "차수 프로젝트",
	"bundle.tsv":        "레인 번들 이름",
	"early-chain.tsv":   "레인 줄ID 앞레인 키",
	"hc-fill.tsv":       "DATA 밖 — 개인 설정 파일(rnConfCols가 고친다)",
	"items.json":        "운영 에이전트 실행 폴더의 그 바퀴 사본(다시 쓰지 않는다)",
	"knobs-remote.tsv":  "올린 손잡이 지문",
	"landed.tsv":        "레인 프로젝트 착지 초",
	"launch-fail.tsv":   "레인 연속횟수 시각 마지막까닭(글) 줄ID 처음 알림키 — 띄우기 연속 실패 백오프(기계 칸 없음)",
	"last.tsv":          "레인 마지막 사건(기계·주소 없음)",
	"localsync.tsv":     "프로젝트 메인 폴더 개수 까닭 뒤처짐 미커밋(로컬 맞춤 경보 — 바퀴마다 다시 씀)",
	"lows.tsv":          "넣은 초 차수 레인 후속 n",
	"runs.tsv":          "DATA 밖 — hc-lane 실행 기록(상황판 모델 배지가 읽기만, hc-fill이 다시 쓰지 않는다)",
	"machine-alias.tsv": "옛 새 기계 이름 — 이름 바꾸기가 따로 적는다(rnAliasEdit), 넘기기는 그대로",
	"need.tsv":          "레인 능력 보냄",
	"overlap-attr.tsv":  "저장소 커밋 경로 까닭",
	"pinned.tsv":        "레인 줄ID 처음 본 초 까닭",
	"pr-close.tsv":      "레인 열쇠 까닭",
	"pr-human-now.tsv":  "PR 그때 상태",
	"pr-of.tsv":         "레인 원래 레인",
	"pr-on.tsv":         "프로젝트 종류 처음 본 때",
	"pr-ops.tsv":        "종류 시각",
	"pr-sent.tsv":       "PR 사건 열쇠 값",
	"pr.tsv":            "레인 프로젝트 저장소 번호 URL 상태 연 때 연 쪽 머리 가지",
	"rowend-remote.tsv": "프로젝트 초",
	"stack.tsv":         "레인 줄ID 선행 P 큐 상태 때",
	"stall.tsv":         "레인 완료 sha 알림 초",
	"then.tsv":          "레인 줄ID 결과",
	"tick.tsv":          "바퀴 계측",
	"turn.tsv":          "레인 줄ID 먼저",
	"whysince.tsv":      "레인 줄ID 까닭종류 처음 본 초",
}

var rnNameLit = regexp.MustCompile(`"/?([a-z0-9][a-z0-9._-]*\.(?:tsv|json|jsonl))"`)

// rnInTable: 이름이 표 rnFiles의 어느 줄(마지막 마디·* 꼴)에 맞나
func rnInTable(n string) bool {
	for _, f := range rnFiles {
		if m, _ := filepath.Match(filepath.Base(f.name), n); m {
			return true
		}
	}
	return false
}

func TestRenameTableCoversStateFiles(t *testing.T) {
	gs, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]string{}
	for _, g := range gs {
		if strings.HasSuffix(g, "_test.go") {
			continue
		}
		b, err := os.ReadFile(g)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range rnNameLit.FindAllStringSubmatch(string(b), -1) {
			seen[m[1]] = g
		}
	}
	if len(seen) < 30 {
		t.Fatalf("소스에서 찾은 상태 파일 이름이 %d개뿐 — 찾는 꼴이 깨졌다", len(seen))
	}
	var miss []string
	for n, g := range seen {
		_, plain := rnNoCols[n]
		if in := rnInTable(n); in == plain {
			if in {
				miss = append(miss, n+"("+g+"): 표 rnFiles와 칸 없음 표 둘 다에 있다")
			} else {
				miss = append(miss, n+"("+g+"): 표 rnFiles에도 칸 없음 표에도 없다 — 기계·주소 칸이 있으면 renametable.go rnFiles에, 없으면 rnNoCols에")
			}
		}
	}
	for n := range rnNoCols {
		if seen[n] == "" {
			miss = append(miss, n+": 칸 없음 표에 있는데 소스에 없다(지운 파일이면 표에서도)")
		}
	}
	sort.Strings(miss)
	for _, m := range miss {
		t.Error(m)
	}
}

// 표에 새로 든 파일들 — 넘기기(ctlFixed)는 접두 없는 주소에 보낸 기계를 붙이고, 이름 바꾸기(rnVal)는 옛 이름만 새 이름으로
func TestRenameTableNewRows(t *testing.T) {
	oldD, oldL := DATA, LOCAL
	t.Cleanup(func() { DATA, LOCAL = oldD, oldL })
	DATA, LOCAL = t.TempDir(), "aa"
	w := func(n, s string) {
		if err := os.MkdirAll(filepath.Dir(DATA+"/"+n), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(DATA+"/"+n, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	w("revive.tsv", "lane2\trid2\tt5\t죽음(재시동)\t-\t1\t-\n")
	w("hang.tsv", "lane2\tt5\ta\t1\tfp\n")
	w("hang-esc.tsv", "lane2\tt5\t1\n")
	w("watchdead.tsv", "t0\t에이전트/x/-\n")
	w("upstream.tsv", "aa\tok\t-\t0\t0\t-\t-\n")
	w("cordon-write.tsv", "aa\tbad\t1\t1\t-\t-\t-\n")
	w("seatflex.tsv", "aa\t0\t0\t1\t0\n")
	w("spec-verifiers.tsv", "app\taa,cc\n")
	w("advise.tsv", "100\nwatch:t0\nmachine:aa\t50\nunknown:watch:t3\npinned:x\n")
	w("pr-human.tsv", "hand\to/r#1\tr1\tx1\tsend:t4\t2026-12-01T00:00:00Z\t1\nhand\to/r#1\tr2\tx1\tlane:t9\t2026-12-01T00:00:00Z\t1\n")
	want := map[string]string{
		"revive.tsv":         "lane2\trid2\taa/t5\t죽음(재시동)\t-\t1\t-\n",
		"hang.tsv":           "lane2\taa/t5\ta\t1\tfp\n",
		"hang-esc.tsv":       "lane2\taa/t5\t1\n",
		"watchdead.tsv":      "aa/t0\t에이전트/x/-\n",
		"upstream.tsv":       "aa\tok\t-\t0\t0\t-\t-\n", // 기계 칸 — 넘기기는 기계 이름을 안 바꾼다
		"advise.tsv":         "100\nwatch:aa/t0\nmachine:aa\t50\nunknown:watch:aa/t3\npinned:x\n",
		"pr-human.tsv":       "hand\to/r#1\tr1\tx1\tsend:aa/t4\t2026-12-01T00:00:00Z\t1\nhand\to/r#1\tr2\tx1\tlane:t9\t2026-12-01T00:00:00Z\t1\n",
		"spec-verifiers.tsv": "app\taa,cc\n",
	}
	for n, wt := range want {
		b, _, ok, err := ctlFixed(DATA+"/"+n, ctlMap{from: "aa", to: "bb"})
		if err != nil || !ok || string(b) != wt {
			t.Errorf("넘기기 %s: ok=%v err=%v\n%q\n원함 %q", n, ok, err, b, wt)
		}
	}
	// 이름 바꾸기 aa → zz: 기계 칸·목록·열쇠의 기계(machine:)와 <aa>/ 주소
	ren := map[string]string{
		"upstream.tsv":       "zz\tok\t-\t0\t0\t-\t-\n",
		"cordon-write.tsv":   "zz\tbad\t1\t1\t-\t-\t-\n",
		"seatflex.tsv":       "zz\t0\t0\t1\t0\n",
		"spec-verifiers.tsv": "app\tzz,cc\n",
		"advise.tsv":         "100\nwatch:t0\nmachine:zz\t50\nunknown:watch:t3\npinned:x\n",
	}
	for n, wt := range ren {
		f := rnFile{}
		for _, x := range rnFiles {
			if m, _ := filepath.Match(x.name, n); m {
				f = x
			}
		}
		e, err := rnStateEdit(DATA+"/"+n, f, "aa", "zz")
		if err != nil || e == nil || e.after != wt {
			t.Errorf("이름 바꾸기 %s: err=%v edit=%+v 원함 %q", n, err, e, wt)
		}
	}
}

// 설정 파일이 herdr-sync가 깐 사본이면(그 기계 base.tsv에 적힘 — 제어 기계를 넘긴 뒤 클라이언트가 넘긴 명령, 재감사 3-다) knob save·
// machine --rename은 그 파일에 쓰지 않고 원본에 넣을 줄을 찍는다. 실행 중 손잡이·상태 파일 바꿈은 그대로
func TestConfSyncCopyNotWritten(t *testing.T) {
	reround := knobFix(t)
	h := t.TempDir()
	t.Setenv("HOME", h)
	cd := h + "/.config/herdr-tools"
	t.Setenv("HERDR_TOOLS_CONFIG", cd)
	cp := cd + "/" + knob.ConfName
	ctlWrite(t, cp, "# 사본\n")
	ctlWrite(t, cd+"/hc-fill.tsv", "local box-a\nmachine box-a 3 - -\n")
	ctlWrite(t, h+"/.local/state/herdr-sync/base.tsv", ".config/herdr-tools/knobs.tsv\tabc\n.config/herdr-tools/hc-fill.tsv\tdef\n")
	confLines = []string{"local here"}
	reround()
	now := time.Now()
	if err := knobSet([]string{"idle", "40", "--why", "밤"}, now); err != nil {
		t.Fatal(err)
	}
	reround()
	var err error
	var out string
	se := ctlStderr(t, func() { out = captured(t, func() { err = knobSave([]string{"idle"}, now) }) })
	if err == nil || !strings.Contains(out, "사본이라 쓰지 않았다") || !strings.Contains(se, "idle\t40\t# 밤") {
		t.Fatalf("사본에 save: err=%v\n%s\n%s", err, out, se)
	}
	if b := ctlRead(t, cp); b != "# 사본\n" {
		t.Errorf("사본이 바뀌었다: %q", b)
	}
	if _, ok := knobEntries()["idle"]; !ok {
		t.Error("쓰지 않았는데 실행 중 손잡이를 지웠다")
	}
	// 이름 바꾸기: 설정 사본 바꿈은 표시만(쓰지 않음), 바꿀 줄을 든다. 원본 기계(base.tsv에 없음)는 그대로 쓴다
	e, err := rnEditOf(cd+"/hc-fill.tsv", func(l string) (string, bool) { return rnConfLine(l, "box-a", "box-b") })
	if err != nil || e == nil {
		t.Fatalf("바꿈: %v %v", e, err)
	}
	rnCopies([]*rnEdit{e})
	if !e.Copy || len(e.Changes) != 2 || e.Changes[0] != "local box-a → local box-b" {
		t.Fatalf("사본 표시·바꿀 줄: %+v", e)
	}
	if err := rnApply([]*rnEdit{e}); err != nil || ctlRead(t, cd+"/hc-fill.tsv") != "local box-a\nmachine box-a 3 - -\n" {
		t.Fatalf("사본을 썼다: %v %q", err, ctlRead(t, cd+"/hc-fill.tsv"))
	}
	ctlWrite(t, h+"/.local/state/herdr-sync/base.tsv", "")
	e.Copy, e.Changes = false, nil
	if rnCopies([]*rnEdit{e}); e.Copy {
		t.Error("base.tsv에 없는데 사본으로 봤다")
	}
}

// 이름 바꾸기가 손잡이 값의 기계 이름도(재감사 L33) — 저장 파일(탭)·설정 파일(공백·# 까닭) 모두, 앞부분만 같은 이름·다른 손잡이는 그대로
func TestRenameKnobValues(t *testing.T) {
	for in, want := range map[string]string{
		"host_only\tbox-a,box-b\t지휘\t왜\t1\t-\t0": "host_only\tbox-z,box-b\t지휘\t왜\t1\t-\t0",
		"nas_retention_host box-a  # 보관":         "nas_retention_host box-z  # 보관",
		"merger_land_on\tauto\t지휘\t-\t1\t-\t0":   "",
		"web_deny box-ab":                        "",
		"seats@box-a 3":                          "seats@box-z 3",
		"idle box-a":                             "",
	} {
		got, ch := rnKnobLine(in, "box-a", "box-z")
		if want == "" && (ch || got != in) || want != "" && (!ch || got != want) {
			t.Errorf("%q → %q(%v), 원함 %q", in, got, ch, want)
		}
	}
}

// 운영 에이전트 상태(JSON) — 실행 주소·못 닫은 터미널·열쇠(실행·끝난 것·항목 표)를 고치고 그 밖은 그대로
func TestRenameTableOpsAgentState(t *testing.T) {
	oldD := DATA
	t.Cleanup(func() { DATA = oldD })
	DATA = t.TempDir()
	st := oaState{Run: &oaRun{ID: "oa1", Addr: "t7", Mode: "조치", Keys: []string{"watch:t5", "pinned:x"}},
		Keys: map[string]*oaKey{"watch:t5": {Tries: 2}}, Left: "t6", Recent: []oaDone{{ID: "oa0", Keys: []string{"machine:aa"}}}}
	b, _ := json.MarshalIndent(st, "", "  ")
	if err := os.MkdirAll(oaDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(oaStatePath(), append(b, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	out, n, ok, err := ctlFixed(oaStatePath(), ctlMap{from: "aa", to: "bb"})
	if err != nil || !ok || n != 4 {
		t.Fatalf("ok=%v n=%d err=%v", ok, n, err)
	}
	var got oaState
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	if got.Run.Addr != "aa/t7" || got.Left != "aa/t6" || got.Run.Keys[0] != "watch:aa/t5" || got.Run.Keys[1] != "pinned:x" ||
		got.Keys["watch:aa/t5"] == nil || got.Keys["watch:aa/t5"].Tries != 2 || got.Recent[0].Keys[0] != "machine:aa" || got.Run.Mode != "조치" {
		t.Fatalf("고친 상태가 다르다:\n%s", out)
	}
	// 바뀐 것이 없으면 바이트 그대로, 깨진 파일도 그대로
	if s, k := oaFixText("{깨짐", func(v string, _ int) string { return v + "x" }); s != "{깨짐" || k != 0 {
		t.Fatalf("깨진 파일: %q %d", s, k)
	}
}
