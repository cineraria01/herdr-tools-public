package opsstate

// 기계 수치·지금 하는 일·NAS 사용량(2026-11-30 ht-web-board, docs/ops/web.md — 웹 상황판이 같은 한 장을 그린다). 잰 값은 판단 칸이 아니라
// 지문에 넣지 않는다(시간만으로 바뀐다). 모름은 nil과 까닭

import (
	"fmt"
	"strings"
	"time"
)

// Sys: 기계 수치(hc-fill 부하 조각이 잰 것 — 마지막으로 잰 값과 그 때)와 그 기계에서 지금 도는 일. 바이트·초·%
type Sys struct {
	UptimeS    *int64     `json:"uptime_s"`
	CPUPct     *float64   `json:"cpu_pct"`
	MemTotal   *int64     `json:"mem_total"`
	MemFree    *int64     `json:"mem_free"`
	DiskTotal  *int64     `json:"disk_total"`
	DiskFree   *int64     `json:"disk_free"`
	MeasuredAt *time.Time `json:"measured_at"`
	SysWhy     string     `json:"sys_why"` // 수치를 모르는 까닭(재서 일부만 모르면 빈 값)
	// SweepAct: 그 기계 hc-sweep이 남긴 SSD 처리 한 줄(수치와 같은 조각이 읽음 — attention.go SweepAct가 풀어 attention[]의 handling으로). json 칸 아님
	SweepAct string `json:"-"`
	Work     []Work `json:"work"` // hc ls를 못 읽었으면 null
}

// Work: 그 기계의 이름 붙은 에이전트 터미널 하나 — 대기열 레인·감사·병합 검증·그 밖(루프·지휘·손 레인)
type Work struct {
	Name  string `json:"name"`
	Kind  string `json:"kind"` // lane · audit · merge · agent
	Stage string `json:"stage"`
	// Since: 이 줄의 지금 단계가 시작된 때 — agent·audit 줄(단계 = hc 상태)은 그 상태가 마지막으로 바뀐 때(hc get status_ms), lane·merge
	// 줄은 터미널을 띄운 때(대기열이 띄운 때가 곧 일을 시작한 때). 모르면 null. 며칠씩 열어 두는 지휘·사람 세션을 「작업 중 8일째」로 보이지
	// 않게 연 때(Opened)와 가른다(2026-11-30 ht-board-session-age)
	Since    *time.Time `json:"since"`
	Opened   *time.Time `json:"opened"` // 터미널을 만든 때(hc get created_ms), 모르면 null
	RunModel            // 회사·모델·추론(model.go — 이미 읽은 hc ls·get 인자에서)
}

// steer: 사람 표 기계 줄의 조정·안 띄운 까닭
func steer(m Machine) string {
	t := ""
	if m.Steer != "" {
		t += "  조정 " + m.Steer
	}
	if m.SkipWhy != "" {
		t += "  안 띄움 " + m.SkipWhy
	}
	return t
}

// WorkAge: 하는 일 한 줄의 시간 칸(사람 표 — 웹 index.html wAge와 같은 규칙). agent·audit는 「n째 · 연 지 n」(지금 상태 시간을 모르면
// 「모름」), lane·merge는 전처럼 띄운 뒤 「n째」
func WorkAge(w Work, now time.Time) string {
	if w.Kind != "agent" && w.Kind != "audit" {
		if w.Since == nil {
			return "모름"
		}
		return dur(int(now.Sub(*w.Since).Seconds())) + "째"
	}
	t := "모름"
	if w.Since != nil {
		t = dur(int(now.Sub(*w.Since).Seconds())) + "째"
	}
	if w.Opened != nil {
		t += " · 연 지 " + days(int(now.Sub(*w.Opened).Seconds()))
	}
	return t
}

// days: 하루가 넘으면 「n일」, 아니면 dur
func days(s int) string {
	if s >= 86400 {
		return fmt.Sprintf("%d일", s/86400)
	}
	return dur(s)
}

// NAS: NAS 정리(hc-sweep C)가 하루 한 번 쓴 사용량 한 장. 보관 기계가 이 기계가 아니면 모두 null과 까닭
type NAS struct {
	At           *time.Time `json:"at"`
	Secs         *int64     `json:"secs"`
	Total        *int64     `json:"total"`
	QA           *int64     `json:"qa"`
	Archive      *int64     `json:"archive"`
	Media        *int64     `json:"media"`
	Tools        *int64     `json:"tools"`
	Other        *int64     `json:"other"`
	Quota        *int64     `json:"quota"`
	Units        *int64     `json:"units"`
	Up           *int64     `json:"up"`
	UpBytes      *int64     `json:"up_bytes"`
	Deleted      *int64     `json:"deleted"`
	DeletedBytes *int64     `json:"deleted_bytes"`
	Pending      *int64     `json:"pending"`
	PendingBytes *int64     `json:"pending_bytes"`
	Why          string     `json:"why"`
}

// gb: 바이트 → 「9.4GB」「1.62TB」(10⁹ — 디스크·메모리 표시는 사람 눈 단위)
func gb(p *int64) string { return size(p, 1000) }

// gib: 2진(1024³) — 메모리(16GiB 기계가 「17GB」로 보였다)와 NAS(DSM 화면과 같게, ht-board-fix). 글자는 사람 눈에 익은 GB·TB
func gib(p *int64) string { return size(p, 1024) }

func size(p *int64, k float64) string {
	if p == nil {
		return "모름"
	}
	v := float64(*p) / (k * k * k)
	switch {
	case v >= k:
		return fmt.Sprintf("%.2fTB", v/k)
	case v < 10:
		return fmt.Sprintf("%.1fGB", v)
	}
	return fmt.Sprintf("%.0fGB", v)
}

// sysLines: 사람용 기계 줄 바로 아래 — 수치 한 줄(SysNote)과 하는 일마다 「일 <이름> · <단계> · <시간>」(웹 「하는 일」과 같은 값, WorkAge)
func sysLines(m Machine, now time.Time) string {
	pad := "  " + strings.Repeat(" ", len(m.Name))
	ls := []string{pad + " " + SysNote(m, now)}
	if t := SheetNote(m, now); t != "" {
		ls = append(ls, pad+"   한 장 "+t)
	}
	for _, w := range m.Work {
		ls = append(ls, pad+"   일 "+w.Name+" · "+w.Stage+" · "+WorkAge(w, now))
	}
	return strings.Join(ls, "\n")
}

// SysNote: 사람용 기계 줄에 붙이는 수치 한 칸
func SysNote(m Machine, now time.Time) string {
	if m.MeasuredAt == nil {
		return "  수치 모름(" + or(m.SysWhy, "까닭 모름") + ")"
	}
	up := "모름"
	if m.UptimeS != nil {
		up = dur(int(*m.UptimeS))
	}
	t := fmt.Sprintf("  수치 CPU %s · 메모리 남음 %s/%s · SSD 남음 %s/%s · 가동 %s · %s 전 잼",
		fval(m.CPUPct, "%.0f%%"), gib(m.MemFree), gib(m.MemTotal), gb(m.DiskFree), gb(m.DiskTotal), up, dur(int(now.Sub(*m.MeasuredAt).Seconds())))
	if m.Work != nil {
		t += fmt.Sprintf(" · 일 %d", len(m.Work))
	}
	return t
}

// NASNote: 사람용 NAS 한 줄
func NASNote(n NAS) string {
	if n.At == nil {
		return "모름(" + or(n.Why, "까닭 모름") + ")"
	}
	var parts []string
	for _, x := range []struct {
		k string
		v *int64
	}{{"qa", n.QA}, {"archive", n.Archive}, {"media", n.Media}, {"tools", n.Tools}, {"그 밖", n.Other}} {
		parts = append(parts, x.k+" "+gib(x.v))
	}
	return fmt.Sprintf("사용 %s / 할당량 %s(%s) · 등록 묶음 %s · 그날 올림 %s · 지움 %s · 예고 %s · %s",
		gib(n.Total), gib(n.Quota), strings.Join(parts, " · "), ival64(n.Units), ival64(n.Up), ival64(n.Deleted), ival64(n.Pending),
		n.At.Local().Format("01-02 15:04"))
}

func ival64(p *int64) string {
	if p == nil {
		return "모름"
	}
	return fmt.Sprint(*p)
}
