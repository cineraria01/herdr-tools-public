// Package machineos: 기계 OS 등록부 한 곳(2026-12-03 ht-machine-os, 사용자 「기계 OS 등록부 한 곳 (추천)」). 업계 「인벤토리·팩트 수집」
// (Ansible facts·Salt grains·Puppet facter)처럼 기계에 OS를 직접 한 번 물어 등록부에 적고, 「그 기계에 sh가 없다(Windows)」 같은 판단은 이
// 표만 본다 — hc의 오류 글 꼴로 거꾸로 짐작하지 않는다(옛 hcjson.NoSh는 같은 판정에 조건이 세 번 붙었다).
//
// 등록부는 부르는 기계의 상태 폴더 Path() 한 파일, 줄마다 「기계<TAB>OS<TAB>hc 기계 id<TAB>안 때(유닉스 초)」. 옛 herdr-sync 기억
// (~/.local/state/herdr-sync/machine-os.tsv, 「기계<TAB>OS」)은 새 파일이 없을 때 읽어 넘기고, 처음 적을 때 새 파일로 옮긴다(옛 파일은 그대로 둔다).
// 두 프로세스가 함께 적으면 늦게 적은 쪽이 남는다 — 잃은 줄은 다음에 다시 물을 뿐이다.
package machineos

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"herdr-tools/internal/proc"
)

// OS 값 — 등록부에 적는 것은 셋뿐. Unknown(빈 값)은 「모름」(닿지 않음·답이 꼴과 다름)이고 적지 않는다
const (
	Darwin  = "Darwin"
	Linux   = "Linux"
	Windows = "Windows"
	Unknown = ""
)

const (
	remoteSec = 15               // hc exec --timeout(그 기계에서 명령 하나의 상한)
	localMax  = 30 * time.Second // 이 기계에서 hc 하나를 기다리는 상한(proc — 넘으면 무리째 거둔다)
)

func valid(o string) bool { return o == Darwin || o == Linux || o == Windows }

// 실패 기억(negative cache, 이 프로세스 안): 답이 없던 기계를 hc-lane watch·wait 바퀴마다 다시 묻지 않는다(묻기 두 번 최대 2·localMax).
// negTTL은 그 묻기 최악이 기억 사이의 1/5을 넘지 않게. 열쇠는 기계와 그때 목록의 꼴(id·state) — 꼴이 바뀌면(연결됨·다른 기계) 바로 다시 묻는다
var (
	negTTL = 5 * 2 * localMax
	negNow = time.Now // 시험 고리
	negMu  sync.Mutex
	neg    = map[string]time.Time{}
)

func negKey(m string, info mInfo, listed bool) string {
	return fmt.Sprintf("%s\t%s\t%s\t%v", m, info.id, info.state, listed)
}

// Path: 등록부 파일 — $XDG_STATE_HOME(없으면 ~/.local/state)/herdr-tools/machine-os.tsv(운영 기록 ops.tsv와 같은 폴더)
func Path() (string, error) {
	base := os.Getenv("XDG_STATE_HOME")
	if base == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("집 폴더를 모름: %w", err)
		}
		base = filepath.Join(h, ".local", "state")
	}
	return filepath.Join(base, "herdr-tools", "machine-os.tsv"), nil
}

// oldPath: 옛 herdr-sync 기억(읽기만)
func oldPath() string {
	h, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(h, ".local", "state", "herdr-sync", "machine-os.tsv")
}

type row struct {
	os, id string
	at     int64
}

// load: 등록부(새 파일이 없으면 옛 파일). 꼴이 틀린 줄·모르는 OS는 버린다
func load() map[string]row {
	r := map[string]row{}
	b, err := readReg()
	if err != nil {
		return r
	}
	for _, l := range strings.Split(string(b), "\n") {
		f := strings.Split(l, "\t")
		if len(f) < 2 || f[0] == "" || !valid(f[1]) {
			continue
		}
		x := row{os: f[1]}
		if len(f) >= 4 {
			x.id = f[2]
			x.at, _ = strconv.ParseInt(f[3], 10, 64) // 안 때는 보이기용 — 못 읽으면 0
		}
		r[f[0]] = x
	}
	return r
}

func readReg() ([]byte, error) {
	p, err := Path()
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(p)
	if os.IsNotExist(err) {
		if op := oldPath(); op != "" {
			return os.ReadFile(op)
		}
	}
	return b, err
}

// save: 등록부 통째로(임시 파일 → 이름 바꾸기)
func save(r map[string]row) error {
	p, err := Path()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return fmt.Errorf("등록부 폴더: %w", err)
	}
	ms := make([]string, 0, len(r))
	for m := range r {
		ms = append(ms, m)
	}
	sort.Strings(ms)
	var sb strings.Builder
	for _, m := range ms {
		x := r[m]
		fmt.Fprintf(&sb, "%s\t%s\t%s\t%d\n", m, x.os, x.id, x.at)
	}
	f, err := os.CreateTemp(filepath.Dir(p), ".machine-os-*.tmp")
	if err != nil {
		return fmt.Errorf("등록부 임시 파일: %w", err)
	}
	_, werr := f.WriteString(sb.String())
	cerr := f.Close()
	if werr != nil || cerr != nil {
		os.Remove(f.Name())
		return fmt.Errorf("등록부 쓰기: %v %v", werr, cerr)
	}
	if err := os.Rename(f.Name(), p); err != nil {
		os.Remove(f.Name())
		return fmt.Errorf("등록부 바꾸기: %w", err)
	}
	return nil
}

// Known: 등록부에 적힌 기계 OS(묻지 않는다) — 꺼진 기계도 예전에 안 OS로 보는 자리(herdr-sync 릴리스)
func Known() map[string]string {
	o := map[string]string{}
	for m, x := range load() {
		o[m] = x.os
	}
	return o
}

type mInfo struct {
	id, state string
}

// Of: 기계 m의 OS. 등록부에 있고 hc 기계 id가 그대로면 그 값, 아니면 묻는다(ask) — 답이 있으면 적고, 없으면 모름(적지 않음, 다음에 다시).
// hc machine ls가 그 기계를 연결 끊김(state != "" && state != "connected")으로 알면 닿지 않으므로 묻지 않고 모름
func Of(ctx context.Context, m string) string {
	if m == "" {
		return Unknown
	}
	all, listOK := infos(ctx)
	info, listed := all[m]
	// 목록을 못 읽은 때(hc 일시 실패)는 id를 모른다 — 등록부 그대로(옛 판은 「id가 바뀜」으로 읽어 다시 물었다)
	if x, ok := load()[m]; ok && (x.id == info.id || !listOK) {
		return x.os
	}
	if listed && info.state != "" && info.state != "connected" {
		return Unknown
	}
	k := negKey(m, info, listed)
	negMu.Lock()
	at, failed := neg[k]
	negMu.Unlock()
	if failed && negNow().Sub(at) < negTTL {
		return Unknown
	}
	o := ask(ctx, m)
	negMu.Lock()
	if o == Unknown {
		neg[k] = negNow()
	} else {
		delete(neg, k)
	}
	negMu.Unlock()
	if o == Unknown {
		return Unknown
	}
	r := load()
	r[m] = row{o, info.id, time.Now().Unix()}
	if err := save(r); err != nil { // 이번 답은 그대로 쓴다 — 못 적으면 다음에 다시 물을 뿐
		fmt.Fprintf(os.Stderr, "machineos: 기계 OS 등록부를 적지 못했다 (%v)\n", err)
	}
	return o
}

// Note: 다른 길로 양성 확인한 OS(herdr-sync 조회의 uname 등)를 적는다 — 모르는 값은 건너뛴다
func Note(ctx context.Context, seen map[string]string) error {
	r, now, n := load(), time.Now().Unix(), 0
	inf, listOK := infos(ctx)
	for m, o := range seen {
		if m == "" || !valid(o) {
			continue
		}
		id := inf[m].id
		if x, ok := r[m]; ok && x.os == o && (x.id == id || !listOK) { // 목록을 못 읽었으면 적힌 id를 지우지 않는다
			continue
		}
		r[m] = row{o, id, now}
		n++
	}
	if n == 0 {
		return nil
	}
	return save(r)
}

// infos: hc machine ls의 기계마다 id·state와 읽었는지(못 읽으면 빈 지도·false — 등록부의 id 빈 줄과 맞는다)
func infos(ctx context.Context) (map[string]mInfo, bool) {
	o := map[string]mInfo{}
	out, ok := hc(ctx, "machine", "ls", "--json")
	if !ok {
		return o, false
	}
	var v struct {
		Machines []struct{ Name, ID, State string }
	}
	if json.Unmarshal([]byte(out), &v) != nil {
		return o, false
	}
	for _, x := range v.Machines {
		o[x.Name] = mInfo{id: x.ID, state: x.State}
	}
	return o, true
}

// ask: 묻기(양성 확인) — uname -s가 Darwin·Linux면 그것, 아니면 cmd /c ver에 「Microsoft Windows」가 있으면 Windows, 그 밖은 모름.
// 오류 글은 보지 않는다(답한 표준 출력만)
func ask(ctx context.Context, m string) string {
	if out, ok := hc(ctx, "exec", "--on", m, "--timeout", strconv.Itoa(remoteSec), "--", "uname", "-s"); ok {
		if o := strings.TrimSpace(out); o == Darwin || o == Linux {
			return o
		}
	}
	if out, ok := hc(ctx, "exec", "--on", m, "--timeout", strconv.Itoa(remoteSec), "--", "cmd", "/c", "ver"); ok && strings.Contains(out, "Microsoft Windows") {
		return Windows
	}
	return Unknown
}

// hc: hc 하나의 표준 출력과 종료 0인지(상한 localMax — 넘으면 거두고 실패)
func hc(ctx context.Context, args ...string) (string, bool) {
	c := exec.Command("hc", args...)
	var b bytes.Buffer
	c.Stdout = &b
	if err := proc.RunCtx(ctx, c, localMax); err != nil {
		return "", false
	}
	return b.String(), true
}
