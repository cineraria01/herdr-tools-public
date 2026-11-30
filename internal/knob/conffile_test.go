//go:build !windows

package knob

import (
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// ht-config-knobs: 개인 설정 폴더의 손잡이 설정 파일(ConfName) — 「정해 둔 것」 층. 우선순위 손잡이 > 설정 파일 > 도구별 옛 설정 > 기본

func TestConfParse(t *testing.T) {
	src := "# 주석\n\nidle  20  # 지휘가 보기에 10분은 잦다\nseats@w1\t1\nmerger_front_wait@proj 1500 # 검증이 긴 저장소\n" +
		"no_such 1\nidle 30\nhold 99999\nhold\n"
	es, errs := ParseConf(src, "/c/knobs.tsv")
	if e := es["idle"]; e.Value != "20" || e.Why != "지휘가 보기에 10분은 잦다" || e.Line != 3 {
		t.Fatalf("idle = %+v", e)
	}
	if es["seats@w1"].Value != "1" || es["merger_front_wait@proj"].Value != "1500" {
		t.Fatalf("묶음·프로젝트별 줄 = %+v", es)
	}
	// 표에 없는 이름·같은 이름 두 번(뒤 줄 버림)·범위 밖·값 없음은 줄마다 하나씩 거절, 먹지 않는다
	if len(errs) != 4 {
		t.Fatalf("거절 %d개: %v", len(errs), errs)
	}
	for _, n := range []string{"no_such", "hold"} {
		if _, ok := es[n]; ok {
			t.Errorf("%s가 먹었다", n)
		}
	}
	if !strings.Contains(errs[0].Error(), "/c/knobs.tsv:6") {
		t.Errorf("거절 글에 경로:줄이 없다: %v", errs[0])
	}
}

func TestConfLayer(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	cf, _ := ParseConf("idle 20 # 정함\nmerger_front_wait 900\n", "/c/knobs.tsv")
	d, _ := Find("idle")
	if v, src, _ := Resolve(d, nil, cf, "15", now); v != "20" || src != FromFile {
		t.Fatalf("설정 파일이 옛 설정·기본을 덮지 않음: %s %s", v, src)
	}
	es := map[string]Entry{"idle": {Name: "idle", Value: "40", At: now.Unix()}}
	if v, src, _ := Resolve(d, es, cf, "15", now); v != "40" || src != FromKnob {
		t.Fatalf("손잡이가 설정 파일을 덮지 않음: %s %s", v, src)
	}
	h, _ := Find("hold")
	if v, src, _ := Resolve(h, nil, cf, "15", now); v != "15" || src != FromConf {
		t.Fatalf("옛 설정(hc-fill.tsv 키·환경 변수) 호환: %s %s", v, src)
	}
	if v, src, _ := Resolve(h, nil, cf, "", now); v != h.Default || src != FromDefault {
		t.Fatalf("기본: %s %s", v, src)
	}
	// 프로젝트별은 「이름@프로젝트」 → 공통 손잡이 → 설정 파일의 공통 줄
	p, _ := Find("merger_front_wait@proj")
	if v, src, _ := Resolve(p, nil, cf, "", now); v != "900" || src != FromFile {
		t.Fatalf("프로젝트별이 설정 파일 공통 줄로 안 내려감: %s %s", v, src)
	}
	if where := cf["idle"].Where("/c/knobs.tsv"); where != "/c/knobs.tsv:1" {
		t.Fatalf("출처 = %q", where)
	}
}

// 다른 기계(원격 참조로 읽는 도구)도 같은 설정 파일 값 — 참조에 없는 손잡이는 설정 파일, 그다음 기본
func TestConfRemote(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	cf, _ := ParseConf("sweep_r1 45\nsweep_r2 50\n", "/c/knobs.tsv")
	r := ParseRemote(remoteHead+"\n\nsweep_r2\t60\t-\n", now)
	if got := r.With(cf).Get("sweep_r1"); got != "45" {
		t.Fatalf("원격에 없는 손잡이 = %s, 설정 파일 45여야", got)
	}
	if got := r.With(cf).Get("sweep_r2"); got != "60" {
		t.Fatalf("원격 손잡이가 설정 파일을 못 덮음: %s", got)
	}
	if got := r.With(cf).Get("sweep_r3"); got != "360" {
		t.Fatalf("둘 다 없으면 기본: %s", got)
	}
}

// ht-knob-remote-alert: 저장 파일이 없는 기계(대기열을 제어 기계로 옮긴 뒤의 지휘 기계)의 Local은 개인 설정 sweep.knobs_repo 클론의
// 원격 참조를 읽는다 — 지휘 쪽 hc-lane 손잡이(alert_*·coord_digest*)가 실리고, alert_coord@<프로젝트>는 어느 저장소 참조에도 이름 그대로
func TestLocalRemote(t *testing.T) {
	now := time.Now()
	es := map[string]Entry{
		"alert_coord":             {Name: "alert_coord", Value: "c1,c2"},
		"alert_coord@app-b":       {Name: "alert_coord@app-b", Value: "c9"},
		"alert_escalate_min":      {Name: "alert_escalate_min", Value: "45"},
		"alert_route":             {Name: "alert_route", Value: "one"},
		"coord_digest":            {Name: "coord_digest", Value: "10"},
		"coord_digest_max":        {Name: "coord_digest_max", Value: "7"},
		"merger_front_wait@app-b": {Name: "merger_front_wait@app-b", Value: "1500"},
	}
	msg := FormatRemote(ForProject(es, "app-a", now), now) // 감시가 읽는 클론이 app-a 저장소여도 app-b 몫이 실린다
	if strings.Contains(msg, "merger_front_wait") {
		t.Fatalf("병합기 프로젝트별 값은 그 프로젝트 참조에만: %q", msg)
	}
	if b := FormatRemote(ForProject(es, "app-b", now), now); !strings.Contains(b, "alert_coord\tc1,c2\t") || !strings.Contains(b, "alert_coord@app-b\tc9\t") {
		t.Fatalf("app-b 참조에서 공통 alert_coord가 프로젝트 몫으로 접혔다: %q", b)
	}

	d := t.TempDir()
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	g := func(dir string, args ...string) string {
		c := exec.Command("git", args...)
		c.Dir = dir
		c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		o, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, o)
		}
		return strings.TrimSpace(string(o))
	}
	g(d, "init", "-q", "--bare", "o.git")
	g(d, "clone", "-q", "o.git", "r")
	g(d+"/r", "push", "-q", "origin", g(d+"/r", "commit-tree", g(d+"/r", "hash-object", "-t", "tree", "-w", "/dev/null"), "-m", msg)+":"+Ref)
	home, cfg := d+"/home", d+"/cfg"
	if err := os.MkdirAll(cfg, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HERDR_TOOLS_CONFIG", cfg)
	get := func(n string) string {
		v, err := Local(home, n, io.Discard, now)
		if err != nil {
			t.Fatalf("%s: %v", n, err)
		}
		return v
	}
	// 클론을 정하지 않은 기계는 지금과 같다(설정 파일·기본)
	if v := get("alert_coord@app-b"); v != "-" {
		t.Fatalf("클론 없음 = %q, 기본 -여야", v)
	}
	if err := os.WriteFile(cfg+"/config", []byte("sweep.knobs_repo "+d+"/r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * remoteTTL) // 위 「클론 없음」과 다른 바퀴
	for n, want := range map[string]string{"alert_coord@app-b": "c9", "alert_coord@app-c": "c1,c2", "alert_coord": "c1,c2",
		"alert_escalate_min": "45", "alert_route": "one", "coord_digest": "10", "coord_digest_max": "7"} {
		if v := get(n); v != want {
			t.Errorf("%s = %q, 원격 %q여야", n, v, want)
		}
	}
	// 저장 파일이 있는 기계(제어 기계·기계 하나인 설치)는 지금처럼 저장 파일 > 설정 파일 > 기본 — 참조를 안 본다
	if err := Set(Path(home), Entry{Name: "coord_digest", Value: "3", By: "t", At: now.Unix()}, false, now); err != nil {
		t.Fatal(err)
	}
	if v, v2 := get("coord_digest"), get("alert_coord@app-b"); v != "3" || v2 != "-" {
		t.Fatalf("저장 파일 있음 = %q %q, 3·-여야", v, v2)
	}
}

// 감사 atpbh28 중간 1·낮음 2: origin이 멈추면(상한 HERDR_TIMEOUT_REMOTE가 remoteTTL보다 길 수 있다) 같은 바퀴의 다음 읽기가 망을 다시
// 부르지 않고(기억 시각 = 망 호출이 끝난 때), 못 읽은 동안은 마지막으로 읽은 값을 쓴다(기한은 ParseRemote가 부를 때마다 다시 본다)
func TestLocalRemoteHang(t *testing.T) {
	d := t.TempDir()
	cfg := d + "/cfg"
	if err := os.MkdirAll(cfg, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HERDR_TOOLS_CONFIG", cfg)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	g := func(args ...string) {
		if o, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, o)
		}
	}
	g("init", "-q", d+"/r")
	g("-C", d+"/r", "remote", "add", "origin", "ssh://hang.invalid/x")
	if err := os.WriteFile(cfg+"/config", []byte("sweep.knobs_repo "+d+"/r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_SSH_COMMAND", "sleep 3; true")
	t.Setenv("HERDR_TIMEOUT_REMOTE", "1")
	remoteMemo.Lock()
	remoteMemo.dir, remoteMemo.at = d+"/r", time.Now().Add(-2*remoteTTL)
	remoteMemo.msg = remoteHead + "\n\nalert_coord@app-b\tc9\t-\n" // 지난 바퀴에 읽은 글
	remoteMemo.Unlock()
	start := time.Now()
	v, err := Local(d+"/home", "alert_coord@app-b", io.Discard, start)
	if err != nil || v != "c9" {
		t.Fatalf("못 읽은 바퀴 = %q %v, 마지막으로 읽은 c9여야", v, err)
	}
	if time.Since(start) < 500*time.Millisecond {
		t.Fatalf("멈춤 대역이 안 먹었다(%v) — 시험이 망 호출을 거치지 않음", time.Since(start))
	}
	// 상한(1초)이 TTL보다 긴 것과 같은 꼴: 둘째 읽기의 now는 첫 호출 시작 + TTL 넘어 — 끝난 시각 기준이면 아직 TTL 안
	second := time.Now()
	if _, err := Local(d+"/home", "alert_escalate_min", io.Discard, start.Add(remoteTTL+time.Since(start)/2)); err != nil {
		t.Fatal(err)
	}
	if el := time.Since(second); el > 500*time.Millisecond {
		t.Fatalf("같은 바퀴 둘째 읽기가 망을 다시 불렀다(%v)", el)
	}
}

// 범용 틀 config.example/knobs.tsv는 등록 표에서 만든 것과 바이트까지 같다(손으로 고치지 않는다 — 고치면 이 시험이 잡는다)
func TestConfTemplate(t *testing.T) {
	b, err := os.ReadFile("../../config.example/" + ConfName)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != Template() {
		t.Fatalf("config.example/%s가 등록 표와 다르다 — go run ./cmd/herdr-tools-config knobs-template > config.example/%s", ConfName, ConfName)
	}
	for _, d := range Defs {
		if !strings.Contains(string(b), "# "+d.Name) {
			t.Errorf("틀에 %s 줄이 없다", d.Name)
		}
	}
	es, errs := ParseConf(string(b), "틀")
	if len(es) != 0 || len(errs) != 0 {
		t.Fatalf("틀은 모두 주석이어야: %v %v", es, errs)
	}
}
