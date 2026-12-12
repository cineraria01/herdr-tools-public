// Package knob: 실행 중에 바로 먹는 공통 손잡이(2026-11-24 ops-knobs, docs/ops/knobs.md).
//
// 손잡이가 될 수 있는 값은 등록 표 Defs에 있는 것뿐이다 — 착지 판정·보호 규칙·훅·잠금 같은 안전 관문은 올리지 않는다.
// 값은 git 밖 상태 파일(Path)에 「이름·값·누가·왜·언제·언제까지·고정」으로 두고(잠깐 바꾼 값), 정해 둔 값은 개인 설정 폴더의 설정 파일
// (ConfName, conffile.go). 우선순위는 손잡이 > 설정 파일 > 도구별 옛 설정 > 기본(Resolve).
// 기한이 지난 값·범위 밖 값·표에 없는 이름은 읽을 때 버린다(설정 값으로 돌아감). 파일이 깨졌으면 손잡이가 없는 것으로 읽는다.
package knob

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/atomic"
	"herdr-tools/internal/lockx"
)

// Def: 등록 표 한 줄. Enum이 있으면 그 낱말 가운데 하나, Frac이면 양의 소수, 없으면 Min~Max 정수
type Def struct {
	Name     string   // 손잡이 이름(Tool의 설정 키와 같으면 그 키를 덮는다)
	Tool     string   // 읽는 도구
	Default  string   // 설정에도 없을 때 도구가 쓰는 값(표시용 — 도구 코드의 기본과 같게)
	Min, Max int64    // 정수 범위(닫힌 구간)
	Enum     []string // 낱말 값
	List     bool     // 쉼표로 나눈 이름 목록(글자 a-zA-Z0-9_.-), 「-」 = 비움
	Frac     bool     // 양의 소수(0 < 값 ≤ Max, Min은 안 씀)
	Unit     string   // 단위(분·시간 등, 표시용)
	Remote   bool     // 다른 기계의 도구가 읽음 — 원격 참조 Ref에 싣는다
	Desc     string
	Per      string // 묶음 손잡이: Name이 「접두@」이고 저장 이름은 「접두@<Per 값>」(예: seats@<기계>). 빈 값이면 낱개
	Proj     bool   // 낱개인데 프로젝트별 덮어쓰기 「<이름>@<프로젝트>」도 받음(병합기 손잡이는 저절로 — Find)
}

// PerProject: 병합기 손잡이(Tool hc-merger·Remote)의 프로젝트별 덮어쓰기 「<이름>@<프로젝트>」가 Find에서 받는 Per(merger-knob-per-project).
// 표에 따로 줄이 없다 — 낱개 병합기 손잡이마다 저절로 되고, 범위·기본은 그 낱개 줄 그대로
const PerProject = "프로젝트"

// Defs: 등록 표. 새 손잡이는 여기에 한 줄 더하고, 도구는 한 함수(hc-fill은 conf, 다른 기계는 ReadRemote → Remote.Get)로 읽는다
var Defs = []Def{
	{Name: "idle", Tool: "hc-fill", Default: "10", Min: 0, Max: 1440, Unit: "분", Desc: "놀고 있음 알림(자리가 남은 채 이만큼 이어지면, 0이면 끔)"},
	{Name: "hold", Tool: "hc-fill", Default: "60", Min: 0, Max: 1440, Unit: "분", Desc: "쉰 쓰기 레인의 자리를 안 세기까지(0이면 늘 셈)"},
	{Name: "done_stall", Tool: "hc-fill", Default: "60", Min: 0, Max: 1440, Unit: "분", Desc: "완료 뒤 멈춤 알림(0이면 끔)"},
	{Name: "wake_every", Tool: "hc-fill", Default: "10", Min: 1, Max: 240, Unit: "분", Desc: "감사 판정 수거 깨우기 간격"},
	{Name: "ack_max", Tool: "hc-fill", Default: "30", Min: 1, Max: 1440, Unit: "분", Desc: "판정 수거 기다림 상한(넘으면 주인 지휘에 한 번)"},
	{Name: "early_wait", Tool: "hc-fill", Default: "5", Min: 1, Max: 48, Unit: "시간", Desc: "먼저 띄운 레인이 선행을 기다리는 기한"},
	{Name: "auto_submit", Tool: "hc-fill", Default: "-", List: true, Unit: "프로젝트", Desc: "감사 통과 뒤 쉬는 레인 대신 대기열이 제출할 프로젝트(쉼표, - = 끔)"},
	{Name: "stack", Tool: "hc-fill", Default: "-", List: true, Unit: "프로젝트", Desc: "쌓아 띄움 — 선행이 감사 통과로 제출되면 착지를 기다리지 않고 그 커밋 위에서 뒤 레인을 띄울 프로젝트(쉼표, - = 끔 — docs/hc-fill/stack.md)"},
	// 2026-12-01 사용자 「좀더 빠르게 진행 될수 있도록」 → 「가 진행」: 대기 줄 14개가 모두 앞 레인 기다림이었고 한 줄은 같은 파일 앞 레인을 5시간 40분 기다렸다
	{Name: "stack_overlap", Tool: "hc-fill", Default: "-", List: true, Unit: "프로젝트", Desc: "겹침 대기도 쌓아 띄움 — 같은 파일 때문에 기다리는 줄을, 앞 레인이 감사 통과로 제출되면 그 커밋 위에서 띄울 프로젝트(stack이 켜진 곳만 뜻, 쉼표, - = 끔 — docs/hc-fill/stack.md)"},
	// 2026-12-01 사용자 「좀더 빠르게 진행 될수 있도록 개선은 안될까?」 → 「가 진행 + 나는 세어 보기 (추천)」: 앞 레인 완료 → 착지 중앙 36분(느린 10% 130분)을 기다리지 않는다. 일주일 재서 기본값을 정한다
	{Name: "stack_at", Tool: "hc-fill", Default: "submit", Enum: []string{"submit", "done"}, Proj: true, Desc: "쌓아 띄우는 때 — submit = 앞 레인이 감사 통과·제출된 뒤, done = 앞 레인이 완료 보고를 낸 뒤 그 커밋 위에서(뒤 레인 감사는 앞 레인 승인 뒤, 바뀌면 다시 쌓음). stack_at@<프로젝트>가 그 프로젝트 몫(stack이 켜진 곳만 뜻 — docs/hc-fill/stack.md)"},
	{Name: "stack_depth", Tool: "hc-fill", Default: "2", Min: 1, Max: 5, Unit: "겹", Desc: "쌓아 띄움 사슬 깊이 — 아직 안 든 조상 수 상한(병합기 묶음 기본 3이 앞·뒤·그 뒤 한 묶음)"},
	{Name: "auto_submit_max", Tool: "hc-fill", Default: "120", Min: 10, Max: 600, Unit: "초", Desc: "대기열 제출 한 번의 시간 상한(넘으면 에이전트에 넘김)"},
	{Name: "pr", Tool: "hc-fill", Default: "-", List: true, Unit: "프로젝트", Desc: "PR 거울을 켤 프로젝트(쉼표, - = 끔 — docs/hc-fill/pr.md)"},
	{Name: "pr_max", Tool: "hc-fill", Default: "20", Min: 1, Max: 200, Unit: "번", Desc: "PR 거울의 바퀴당 gh 호출 상한(넘으면 다음 바퀴에)"},
	{Name: "pr_fail", Tool: "hc-fill", Default: "3", Min: 1, Max: 100, Unit: "바퀴", Desc: "gh 실패가 이만큼 바퀴 이어지면 운영 사건 hc-fill-pr 한 번"},
	{Name: "pr_inbox", Tool: "hc-fill", Default: "1", Min: 0, Max: 1, Desc: "완료 없이 제출하는 레인(받은편지·--no-audit)도 SHA가 든 첫 보고(중간·제출)로 PR을 연다(0이면 그 레인은 완료만)"},
	{Name: "pr_timeout", Tool: "hc-fill", Default: "20", Min: 5, Max: 120, Unit: "초", Desc: "PR 거울 gh 호출 하나의 시간 상한"},
	// 사람 리뷰 반영(2026-11-25 ht-pr-human-review, docs/hc-fill/pr.md 「사람 리뷰」)
	{Name: "pr_human", Tool: "hc-fill", Default: "-", List: true, Unit: "로그인", Desc: "PR 거울이 읽을 사람 글의 작성자(GitHub 로그인 쉼표, me = 대기열 기계 gh 로그인, - = 끔)"},
	{Name: "pr_human_block", Tool: "hc-fill", Default: "changes,line", List: true, Unit: "종류", Desc: "처리 전 착지를 막는 사람 글 종류(changes·line·review·comment, - = 막지 않음)"},
	{Name: "pr_human_approve", Tool: "hc-fill", Default: "0", Min: 0, Max: 1, Desc: "막은 착지를 사람 재승인까지 기다림(0이면 고친 커밋의 자동 감사 통과로 풂)"},
	// 부하 보고 고르기(2026-11-24 fill-load-steer, docs/hc-fill/load-steer.md). 코어당 부하는 ×100 정수(%)
	{Name: "load_band", Tool: "hc-fill", Default: "25", Min: 0, Max: 10000, Unit: "%", Desc: "코어당 부하 차이가 이 안이면 비슷함 — 설정 machine 차례"},
	{Name: "load_busy", Tool: "hc-fill", Default: "300", Min: 0, Max: 10000, Unit: "%", Desc: "후보가 모두 코어당 부하 이 값을 넘으면 그 바퀴는 안 띄움(0이면 끔)"},
	{Name: "load_starve", Tool: "hc-fill", Default: "30", Min: 0, Max: 1440, Unit: "분", Desc: "모두 바쁨이어도 이만큼 기다린 줄은 가장 덜 바쁜 기계에"},
	{Name: "skew_min", Tool: "hc-fill", Default: "10", Min: 1, Max: 1440, Unit: "분", Desc: "한 기계가 load_busy를 넘은 채 한가한 기계가 있으면 이만큼 뒤 치우침 사건"},
	{Name: "skew_every", Tool: "hc-fill", Default: "60", Min: 0, Max: 1440, Unit: "분", Desc: "치우침 사건 되풀이 간격(0이면 끔)"},
	{Name: "unreach", Tool: "hc-fill", Default: "10", Min: 0, Max: 1440, Unit: "분", Desc: "레인이 있는 기계가 이만큼 연결 안 됨이면 주인 지휘에 한 번(0이면 끔, docs/hc-fill/unreach.md)"},
	{Name: "revive_max", Tool: "hc-fill", Default: "2", Min: 0, Max: 20, Unit: "번", Desc: "기계가 다시 닿은 바퀴에 꺼져 죽은 레인을 같은 작업 트리에서 스스로 이어 띄우는 레인(줄)당 횟수 — 넘으면 주인 지휘에 막힘(0이면 스스로 안 함, hc-fill revive 명령은 그대로, docs/hc-fill/revive.md)"},
	{Name: "cordon", Tool: "hc-fill", Default: "5", Min: 0, Max: 1440, Unit: "분", Desc: "기계가 저장소 폴더를 이만큼 못 읽거나 원격 저장소가 자격을 이만큼 거절하면 격리 — 새 레인·감사·병합 검증을 안 보내고 돌아오면 스스로 풂(0이면 격리 안 하고 5분에 알리기만, docs/hc-fill/cordon.md)"},
	// 상태 한 장의 「눈에 띄는 것」 문턱(2026-11-24 ops-state, docs/ops/state.md) — 사실만 보이고 조치는 하지 않는다
	{Name: "state_stage", Tool: "hc-fill", Default: "90", Min: 0, Max: 10080, Unit: "분", Desc: "레인이 같은 단계에 이만큼 머물면 눈에 띄는 것(0이면 끔)"},
	{Name: "sibling_min", Tool: "hc-fill", Default: "120", Min: 0, Max: 10080, Unit: "분", Desc: "hc-fill add가 같은 프로젝트에 다른 지휘가 이만큼 안에 넣은 안 끝난 레인을 보인다(0이면 끔)"},
	{Name: "nudge_every", Tool: "hc-fill", Default: "10", Min: 0, Max: 1440, Unit: "분", Desc: "hc-fill nudge가 한 레인에 다시 보내기까지(0이면 막지 않음)"},
	// 멈춘 레인(2026-11-25 ht-lane-hang-detect, docs/hc-fill/hang.md)
	{Name: "hang_min", Tool: "hc-fill", Default: "15", Min: 0, Max: 1440, Unit: "분", Desc: "레인 터미널의 「생각 중」 진행 표시와 그 위 화면이 도구 실행 없이 이만큼 그대로면 멈춘 레인으로 알림(0이면 멈춘 레인 감지 끔)"},
	{Name: "hang_esc", Tool: "hc-fill", Default: "1", Min: 0, Max: 1, Desc: "「생각 중」에 멈춘 레인에 Escape 한 번 + 이어 가라는 글(한 레인에 한 시간에 한 번, 0이면 알리기만)"},
	// 웹 상황판(2026-11-30 ht-web-board, docs/ops/web.md — 사용자 「지휘컴에서는 전체 서버들 상태를 웹페이지에서 볼수 있으면 좋겠는데」 → 「Go 내장 웹 화면
	// (추천)」·「Tailscale 안 기기도 (휴대폰 포함)」, 「현재 무슨일들을 하고 있는지 … cpu 사용량, 메모리 남은것, ssd 용량 등을 데시보드에서」). 주의 문턱 기본은 승인된 시안 값
	{Name: "web_port", Tool: "hc-fill", Default: "8780", Min: 0, Max: 65535, Unit: "포트", Desc: "hc-fill web 포트 — 127.0.0.1과 이 기계 Tailscale IPv4에서 듣는다. 대기열 바퀴가 지킴이로 늘 띄운다(0이면 안 띄움)"},
	{Name: "web_deny", Tool: "hc-fill", Default: "-", List: true, Unit: "기계", Desc: "hc-fill web을 못 보게 막을 Tailscale 기계 이름(쉼표, - = 없음 — tailscale whois로 보고 403, whois를 못 하면 127.0.0.1 밖은 모두 403)"},
	// 웹 화면에서 기계 조정(2026-12-01 ht-web-machine-ctl — 사용자 「http://127.0.0.1:8780/ 에서 바로 내가 자리 수나, 이런것 지정하면 바로바로 실시간으로」)
	{Name: "web_write", Tool: "hc-fill", Default: "-", List: true, Unit: "기계", Desc: "hc-fill web 화면에서 기계 조정(받기·이번 일까지만·빼기·자리·순위·지목만)을 할 수 있는 Tailscale 기계 이름(쉼표, - = 없음 — 127.0.0.1(이 기계)에서만. whois를 못 하면 막음, web_deny가 이김)"},
	{Name: "host_only", Tool: "hc-fill", Default: "-", List: true, Unit: "기계", Remote: true, Desc: "바탕 운영체제만 있는 기계 — 상황판에 안 보이고 수치도 재지 않는다(쉼표, - = 없음). 2026-11-30 사용자 「… 실제 운영체제만 있는곳이라 그냥 안보여도 되고 실제 사용하는곳은 wsl」"},
	// SSD·메모리 문턱은 화면·hc-sweep SSD 정리·대기열 메모리 낮음이 함께 쓰는 정본 하나(2026-11-30 ht-auto-handle, docs/ops/auto-handle.md) —
	// SSD 셋은 기계마다 hc-sweep이 읽어 원격 참조에도 싣는다(Remote). 모두 0이면 SSD 낮음 판정·자동 정리가 꺼진다
	{Name: "web_ssd_crit_pct", Tool: "hc-fill", Default: "10", Min: 0, Max: 100, Unit: "%", Remote: true, Desc: "SSD 남은 공간이 이 % 아래면 위험(빨강) — 화면·attention·hc-sweep 정리 뒤 hc-disk-low(0이면 이 문턱 끔)"},
	{Name: "web_ssd_crit_gb", Tool: "hc-fill", Default: "25", Min: 0, Max: 100000, Unit: "GB", Remote: true, Desc: "SSD 남은 공간이 이 GB 아래면 위험(빨강) — web_ssd_crit_pct와 같은 쓰임(0이면 이 문턱 끔)"},
	{Name: "web_ssd_warn_pct", Tool: "hc-fill", Default: "15", Min: 0, Max: 100, Unit: "%", Remote: true, Desc: "SSD 남은 공간이 이 % 아래면 주의(노랑) — 주의·위험이면 그 기계 hc-sweep이 있는 정리를 차례로 돌림(0이면 이 문턱 끔)"},
	{Name: "web_mem_warn_pct", Tool: "hc-fill", Default: "8", Min: 0, Max: 100, Unit: "%", Desc: "메모리 남은 것이 이 % 아래면 주의(노랑) — 대기열이 그 기계에 새 레인·감사를 안 띄움(0이면 끔)"},
	{Name: "web_cpu_warn_pct", Tool: "hc-fill", Default: "85", Min: 0, Max: 100, Unit: "%", Desc: "웹 상황판: CPU 사용률이 이 %를 넘으면 노랑(주의)"},
	{Name: "state_done", Tool: "hc-fill", Default: "60", Min: 0, Max: 10080, Unit: "분", Desc: "상태 한 장 기본 출력이 끝난 레인(착지·끝남)을 남기는 시간 — 넘으면 개수 한 줄(--all은 전체)"},
	// 지금 손댈 것(2026-11-24 ops-advise, docs/ops/advise.md). 풀 수 있는 대기·사슬의 문턱은 놀고 있음 알림과 같은 idle
	{Name: "advise_wait", Tool: "hc-fill", Default: "15", Min: 0, Max: 1440, Unit: "분", Remote: true, Desc: "감사 자리 없음·병합 줄 안 움직임(가장 오래된 제출 뒤 병합기 일지 줄 없음)이 이만큼 넘으면 손댈 것(0이면 끔). hc-lane watch는 병합기 「맨 앞 못 맡김」·충돌 반송을 이만큼 보류한다(그 사이 풀리면 안 보냄)"},
	{Name: "advise_merge_slow", Tool: "hc-fill", Default: "30", Min: 0, Max: 1440, Unit: "분", Desc: "병합기의 지금 착지가 이만큼 넘으면 병합 줄이 느림(0이면 끔)"},
	{Name: "advise_pinned", Tool: "hc-fill", Default: "10", Min: 0, Max: 1440, Unit: "분", Desc: "--only로 묶인 기계가 모두 상한·멈춤이라 이만큼 못 뜬 대기 줄이 있고 다른 기계에 빈 자리가 있으면 주인 지휘에 손댈 것(0이면 끔)"},
	// 미리 검증만 계속 짐(2026-12-02 ht-spec-miss-alert). 기본 3: 한두 번은 시험 흔들림·검증 기계 부하로도 나지만 세 번 연달아면 착지
	// 검증과 다른 것을 재는 표시이고, 착지 세 번(직접 검증 10~25분씩) 안에 알려 46건·9시간을 놓친 일을 되풀이하지 않는다
	{Name: "advise_spec_miss", Tool: "hc-fill", Default: "3", Min: 0, Max: 100, Unit: "번", Desc: "한 프로젝트의 최근 착지가 이만큼 연달아 추측 실패 → 직접 검증 통과면 그 프로젝트 대표에 손댈 것(추측 통과·직접 검증 실패 한 번이면 풀림, 0이면 끔)"},
	// 오래 선 것(2026-11-30 ht-wait-age-escalate, docs/ops/advise.md 「오래 선 것」 — 사용자 「지금 처럼 이렇게 오래 된것이 있거나 하면
	// 안내해줘야 하는거 아닐까?」 → 「알림 + 겹침 줄이기 (추천)」). 기본은 최근 7일 분포(1단계 ≈ p75, 올린 단계 ≈ p90). 모두 0이면 지금과 같다
	{Name: "age_overlap1", Tool: "hc-fill", Default: "45", Min: 0, Max: 10080, Unit: "분", Desc: "겹침만으로 선 대기 줄 1단계 — 이 까닭으로 이만큼이면 주인 지휘에 손댈 것(켜면 idle 대신 이것, 0이면 그 단계 끔)"},
	{Name: "age_overlap2", Tool: "hc-fill", Default: "150", Min: 0, Max: 10080, Unit: "분", Desc: "겹침만으로 선 대기 줄 올린 단계 — 주인에 더해 그 프로젝트 대표(alert_coord@)·상황판 맨 위(0이면 끔)"},
	{Name: "age_early", Tool: "hc-fill", Default: "240", Min: 0, Max: 10080, Unit: "분", Desc: "먼저 띄움이 겹침에 막힌 줄(까닭 선행)이 이만큼이면 「준비도 못 하고 있다」 한 번 — 주인·프로젝트 대표(0이면 끔)"},
	{Name: "age_seat", Tool: "hc-fill", Default: "60", Min: 0, Max: 10080, Unit: "분", Desc: "자리 없어 선 대기 줄이 이만큼이면 주인·프로젝트 대표에 한 번(0이면 끔)"},
	{Name: "age_merge1", Tool: "hc-fill", Default: "60", Min: 0, Max: 10080, Unit: "분", Desc: "병합 줄의 가장 오래된 제출이 착지 못 하고 이만큼이면 그 레인 주인에게(0이면 끔)"},
	{Name: "age_merge2", Tool: "hc-fill", Default: "120", Min: 0, Max: 10080, Unit: "분", Desc: "같은 제출이 이만큼이면 주인 + 프로젝트 대표·상황판 맨 위(0이면 끔)"},
	{Name: "age_blocked2", Tool: "hc-fill", Default: "90", Min: 0, Max: 10080, Unit: "분", Desc: "막힘(지휘 판단 기다림)을 받고도 이만큼 안 풀리면 주인에게 다시(0이면 끔)"},
	{Name: "age_blocked3", Tool: "hc-fill", Default: "240", Min: 0, Max: 10080, Unit: "분", Desc: "막힘이 이만큼 안 풀리면 주인 + 프로젝트 대표·상황판 맨 위(0이면 끔)"},
	{Name: "age_done", Tool: "hc-fill", Default: "10", Min: 0, Max: 1440, Unit: "분", Desc: "끝났는데 보고 없는 레인: 대기열이 먼저 nudge 한 번, 그 뒤 이만큼 그대로면 주인에게(0이면 끔 — 지금처럼 바로 주인)"},
	{Name: "age_bg_left", Tool: "hc-fill", Default: "60", Min: 0, Max: 10080, Unit: "분", Desc: "끝난 레인(착지·반송 끝·정리됨) 터미널이 배경 실행 때문에 끝난 뒤 이만큼 떠 있으면 주인에게 한 번 — 닫지는 않는다(0이면 끔)"},
	{Name: "advise_every", Tool: "hc-fill", Default: "5", Min: 0, Max: 1440, Unit: "분", Desc: "바퀴가 손댈 것을 다시 보는 간격 — 새 항목이면 사건 hc-fill-advise 한 번(0이면 사건 끔 — 켜 둔 운영 에이전트는 0이면 바퀴마다 본다)"},
	{Name: "advise_flap", Tool: "hc-fill", Default: "60", Min: 0, Max: 1440, Unit: "분", Desc: "알린 손댈 것이 사라졌다 이만큼 안에 다시 생기면 새 항목이 아님 — 사건·운영 에이전트를 다시 안 냄(0이면 끔 — 사라지면 바로 잊는다)"},
	{Name: "advise_claim", Tool: "hc-fill", Default: "30", Min: 0, Max: 1440, Unit: "분", Desc: "손댈 것 대상에 이만큼 안의 다른 지휘 조치(일지)가 있으면 항목에 「조치함」, knob set이 다른 지휘가 이만큼 안에 정한 값을 덮으면 한 줄 알림(0이면 끔)"},
	{Name: "deploy_grace", Tool: "hc-fill", Default: "5", Min: 0, Max: 1440, Unit: "분", Desc: "마지막 착지 뒤 이만큼은 배포 밀림을 손댈 것으로 안 침(배포 도는 중·착지 뒤 명령 차례 남음도 안 침, 0이면 착지 시각은 안 봄)"},
	{Name: "onland_retry_wait", Tool: "hc-fill", Default: "10", Min: 0, Max: 120, Unit: "분", Desc: "착지 뒤 명령이 종료 75(일시 실패 — 다른 herdr-sync가 돎 등)면 이만큼까지 30초마다 다시 돌림(0이면 안 다시, 바로 막힘)"},
	// 운영 에이전트(2026-11-24 ops-agent, docs/ops/agent.md). 이름이 agent가 아닌 까닭: hc-fill 설정 agent(에이전트 CLI 종류)를 덮는다.
	// 운영 에이전트 실행 안에서는 ops_agent* 손잡이를 바꾸지 못한다(자기 권한 넓히기 막기 — hc-fill opsagent.go)
	{Name: "ops_agent", Tool: "hc-fill", Default: "끔", Enum: []string{"끔", "판단만", "조치"}, Desc: "운영 에이전트 — 끔 · 판단만(hc-fill 조치 명령을 일지에 「하려던 것」으로만) · 조치"},
	{Name: "ops_agent_max_hour", Tool: "hc-fill", Default: "2", Min: 1, Max: 60, Unit: "번", Desc: "운영 에이전트를 시간당 띄우는 상한(띄우기 실패도 셈)"},
	{Name: "ops_agent_timeout", Tool: "hc-fill", Default: "20", Min: 1, Max: 240, Unit: "분", Desc: "운영 에이전트 한 바퀴 상한(넘으면 끝난 것으로 보고 조치 명령을 거절)"},
	{Name: "ops_agent_tries", Tool: "hc-fill", Default: "2", Min: 1, Max: 20, Unit: "번", Desc: "같은 손댈 것으로 띄우는 상한(떠서 시간 넘김·결과 없이 끝남) — 넘으면 「사람이 정한다」 사건 한 번. 못 띄움이 이만큼 이어지면 운영 사건 한 번"},
	{Name: "ops_agent_close", Tool: "hc-fill", Default: "1", Min: 0, Max: 1, Desc: "끝난 운영 에이전트 실행의 터미널을 그 주소로 닫는다(0이면 안 닫음 — 같은 이름으로 다시 띄우면 실패한다)"},
	{Name: "ops_agent_scope", Tool: "hc-fill", Default: "-", List: true, Unit: "프로젝트", Desc: "운영 에이전트가 볼 프로젝트(쉼표, - = 전부 — 프로젝트를 모르는 항목은 늘 본다)"},
	{Name: "ops_agent_profile", Tool: "hc-fill", Default: "-", List: true, Unit: "프로필", Desc: "운영 에이전트를 띄울 config의 agent.<이름> 프로필 목록(쉼표 순차 폴백, 로컬 풀 가용 기준, - = 기존 ops_agent_launch 그대로)"},
	// 자리 자동 계산(2026-11-30 ht-seats-auto, docs/hc-fill/config.md) — 설정 machine 줄 상한이 auto인 기계만. 기본은 그날 손으로 적은 레인 수에 가장 가깝게 맞춘 실측 값
	{Name: "seat_cores", Tool: "hc-fill", Default: "3", Min: 1, Max: 256, Unit: "코어", Desc: "auto 기계 레인 하나에 드는 코어 수(레인 수 ≤ 코어 ÷ 이 값)"},
	{Name: "seat_mem_gb", Tool: "hc-fill", Default: "4", Min: 1, Max: 1024, Unit: "GB", Desc: "auto 기계 레인 하나에 드는 메모리(레인 수 ≤ (메모리 − seat_mem_reserve_gb) ÷ 이 값)"},
	{Name: "seat_mem_reserve_gb", Tool: "hc-fill", Default: "4", Min: 0, Max: 1024, Unit: "GB", Desc: "auto 기계에서 레인 몫으로 안 치는 메모리(운영체제·코어·사람 몫)"},
	{Name: "seat_max", Tool: "hc-fill", Default: "5", Min: 2, Max: 99, Unit: "자리", Desc: "auto 기계 자리 상한의 최댓값(레인 수 ≤ 이 값 − 1, 감사 여유 1 — 「기계마다 동시 5개」)"},
	// 부하 여유(2026-12-01 ht-seat-flex, docs/hc-fill/config.md 「부하 여유」 — 사용자 「wsl 의 경우 부하가 적은데도 자리 5개로 고정이라 더이상 진행 안하고
	// cpu 가 9 밖에 사용 안할때도 있는데 자리수가 5개라도 시피유가 낮다면 … 더 추가로 한 5개 정도 더 한다던지 … 90% 이상이면 갯수를 뺀다던지」 → 「WSL 두 대부터 (추천)」).
	// make -j N -l 부하 꼴 — 자리 계산 값(레인상한)이 바닥, 한가하면 천장까지 하나씩 더 받고 넘치면 새로 안 받는다(도는 레인은 그대로)
	{Name: "seat_flex@", Per: "기계", Tool: "hc-fill", Enum: []string{"0", "1"}, Remote: true, Desc: "1이면 그 기계는 자리(바닥 = 레인상한)가 차도 한가함이 이어지면 천장까지 하나씩 더 받고, 넘침이 이어지면 바닥 아래여도 새 보통 레인을 안 받음(사용자 「자리수가 5개라도 시피유가 낮다면 … 더 추가로 … 90% 이상이면 갯수를 뺀다던지」, 없거나 0이면 끔)"},
	{Name: "seat_flex_ceil", Tool: "hc-fill", Default: "200", Min: 100, Max: 1000, Unit: "%", Desc: "부하 여유 천장 — 살아 있는 쓰기 레인 수가 바닥(레인상한) × 이 값 아래일 때만 더 받음"},
	{Name: "seat_flex_low", Tool: "hc-fill", Default: "50", Min: 0, Max: 100, Unit: "%", Desc: "부하 여유 한가함 — CPU %가 이 아래(seat_flex_load를 켜면 그리고 코어당 부하가 이 값/100 아래)"},
	{Name: "seat_flex_high", Tool: "hc-fill", Default: "90", Min: 1, Max: 100, Unit: "%", Desc: "부하 여유 넘침 — CPU %가 이 이상(seat_flex_load를 켜면 또는 코어당 부하가 그 값/100 이상, 켠 기계의 등급 건너뜀·모두 바쁨도 이 판정)"},
	// 2026-12-01 ht-seat-flex-cpu: 사용자 기준은 CPU 사용률(「시피유가 낮다면 … 90% 이상이면」)이다. 리눅스 부하 평균은 디스크를 기다리는 작업(D 상태)도 세어
	// 검증이 도는 WSL이 CPU 15%·코어당 1.39로 「넘침」이 돼 새 레인을 막았다 — 부하 평균은 기본 안 보고, 켜고 싶을 때만 이 손잡이로
	{Name: "seat_flex_load", Tool: "hc-fill", Default: "0", Min: 0, Max: 1000, Unit: "%", Desc: "부하 여유에 부하 평균도 볼 때 넘침 문턱(코어당 부하 ≥ 이 값/100이면 넘침, 한가함엔 코어당 < seat_flex_low/100 추가). 0이면 CPU %만 봄(기본 — 사용자 기준은 CPU 사용률, 리눅스 부하 평균은 디스크 대기도 세어 CPU 15%에도 넘쳤다)"},
	{Name: "seat_flex_hold", Tool: "hc-fill", Default: "3", Min: 0, Max: 60, Unit: "분", Desc: "한가함·넘침이 이만큼 이어져야(그동안 잰 값이 모두) 더 받거나 막음 — CPU는 2분마다 잰 순간 값이라 2분 이상이면 표본 하나가 튀어도 안 막음"},
	{Name: "seat_flex_cool", Tool: "hc-fill", Default: "5", Min: 0, Max: 120, Unit: "분", Desc: "그 기계에 부하 여유로 띄운 뒤 다음 더 받기까지(방금 띄운 레인의 부하가 수치에 잡히게)"},
	{Name: "seats@", Per: "기계", Tool: "hc-fill", Min: 0, Max: 99, Unit: "자리", Desc: "그 기계 자리 상한(설정 machine 줄 상한을 덮음 — hc-fill machine <기계> --seats)"},
	// 받기 상태(2026-12-01 ht-machine-out — 업계의 cordon/drain 두 단계 가운데 사용자 「새 일만 막기 (추천)」: 하던 일은 끝까지 둔다). 판정은 hc-fill machHold 한 곳
	// hc-lane --on도 같은 손잡이를 knob.Local로 읽어 거른다(2026-12-03 ht-lane-on-respects-pause) — 저장 파일 없는 지휘 기계는 원격 참조로 읽으니 Remote
	{Name: "pause@", Per: "기계", Tool: "hc-fill", Enum: []string{"0", "1", "2"}, Remote: true, Desc: "그 기계 받기 상태 — 1 이번 일까지만(새 레인을 안 띄움, hc-fill machine <기계> --pause) · 2 뺌(새 레인에 더해 병합 검증·착지 실행도 안 받음, --out) · 0·없음 받는 중. 떠 있는 레인·그 레인의 감사·이미 도는 검증은 그대로(사용자 「급하게 그 컴퓨터를 워커 순위에서 빼거나, 워커로 이번 일까지만 하고 다음 일부터는 안하게」)"},
	{Name: "light_only@", Per: "기계", Tool: "hc-fill", Enum: []string{"0", "1"}, Remote: true, Desc: "1이면 그 기계에는 가벼운 레인(과 그 감사)만 띄우고, 가벼운 레인은 그 기계를 먼저 씀(느린 기계 — docs/hc-fill/load-steer.md, 없거나 0이면 끔)"},
	{Name: "pinned_only@", Per: "기계", Tool: "hc-fill", Enum: []string{"0", "1"}, Desc: "1이면 그 기계에는 그 기계를 지목한 레인(--only로 적음·능력이 그 기계에만)만 새로 띄움 — 감사·떠 있는 레인은 그대로(지휘 기계 — hc-fill machine <기계> --pinned-only, docs/hc-fill/machine-caps.md, 없거나 0이면 끔)"},
	// 기계 등급(2026-11-30 ht-machine-tier, docs/hc-fill/load-steer.md 「등급」 — Slurm 노드 Weight 꼴). hc-history 분류 배치도 knob.Local로 읽으니 Remote
	{Name: "tier@", Per: "기계", Tool: "hc-fill", Min: 0, Max: 9, Unit: "등급", Remote: true, Desc: "작을수록 먼저 — 새 레인은 후보 가운데 가장 앞 등급에서만(그 안은 부하 차례), 앞 등급이 자리 참·과부하일 때만 다음 등급(없으면 5)"},
	{Name: "tier_busy", Tool: "hc-fill", Default: "100", Min: 0, Max: 10000, Unit: "%", Remote: true, Desc: "앞 등급 기계의 코어당 부하가 이 값을 넘으면 그 바퀴는 그 기계를 건너뛰고 다음 등급(0이면 끔)"},
	// ht-config-knobs(2026-11-26): 상수로 박혀 있던 운영 정책 — 기본은 그때 값 그대로(동작 안 바뀜)
	// 합칠 수 있는 경로 빼기(2026-11-30 ht-overlap-attr, docs/hc-fill/overlap.md 「빼는 것」 — 사용자 「알림 + 겹침 줄이기 (추천)」)
	{Name: "overlap_attr", Tool: "hc-fill", Default: "1", Min: 0, Max: 1, Desc: "겹침 판정이 그 프로젝트 저장소 기본 가지 .gitattributes의 merge=union·merge=ours·linguist-generated 경로를 overlap_ignore처럼 뺌(0이면 안 읽음)"},
	{Name: "light_guess", Tool: "hc-fill", Default: "1", Enum: []string{"0", "1"}, Desc: "무게를 지정하지 않은 레인을 지시문 「파일:」 줄이 문서뿐이면 가벼움으로 추정(0이면 지정한 줄만 가벼움)"},
	{Name: "hang_shell_grace", Tool: "hc-fill", Default: "180", Min: 0, Max: 3600, Unit: "초", Desc: "「N shell still running」을 기다리는 레인의 도구 셸이 이만큼 넘게 없으면 멈춘 레인으로 알림"},
	{Name: "unsure_warn", Tool: "hc-fill", Default: "5", Min: 1, Max: 1000, Unit: "바퀴", Desc: "띄움 미확정 시도 기다림이 이만큼 이어지면 막힘 사건 한 번"},
	{Name: "orphan_alarm", Tool: "hc-fill", Default: "10", Min: 1, Max: 1000, Unit: "바퀴", Desc: "남은 무리로 바퀴를 건너뜀이 같은 까닭으로 이만큼 이어지면 막힘 사건 한 번"},
	{Name: "pr_open_max", Tool: "hc-fill", Default: "15", Min: 1, Max: 10080, Unit: "분", Desc: "착지 뒤 PR이 이만큼 넘게 OPEN이면 까닭 댓글 뒤 닫음(docs/hc-fill/pr.md)"},
	// knobs-migrate(2026-11-24): 고정으로 박혔던 hc-fill 설정 키(설정 줄보다 앞선다 — conf가 먼저 본다). 기본은 지금 코드의 값 그대로
	{Name: "gc", Tool: "hc-fill", Default: "60", Min: 0, Max: 1440, Unit: "분", Desc: "끝난 레인 정리 간격(0이면 끔)"},
	// 하루 한 번 건강 보고(ht-stats-health, docs/hc-lane/stats.md 「건강」)
	{Name: "health_at", Tool: "hc-fill", Default: "-", Enum: []string{"-", "0", "1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12", "13", "14", "15", "16", "17", "18", "19", "20", "21", "22", "23"},
		Unit: "시", Desc: "이 시(대기열 기계 시간대)가 된 그날 첫 바퀴에 한 번 hc-lane stats --all --since 1d 핵심 줄을 운영 사건 hc-fill-health 소식으로(- = 끔)"},
	{Name: "idle_empty", Tool: "hc-fill", Default: "0", Min: 0, Max: 1440, Unit: "분", Desc: "띄울 것 없는 빈 자리 묶음 알림 간격(0이면 안 보냄)"},
	{Name: "reland_max", Tool: "hc-fill", Default: "2", Min: 0, Max: 10, Unit: "번", Desc: "병합기 충돌 반송 뒤 자동 다시 맞춤 횟수(0이면 끔)"},
	{Name: "reland_wait", Tool: "hc-fill", Default: "30", Min: 0, Max: 1440, Unit: "분", Desc: "다시 맞춤 전에 원래 레인을 기다리는 시간"},
	{Name: "audit_max", Tool: "hc-fill", Default: "2", Min: 0, Max: 10, Unit: "번", Desc: "감사 지적 뒤 고침 바퀴(넘으면 주인 지휘에 막힘)"},
	{Name: "audit_close", Tool: "hc-fill", Default: "5", Min: 0, Max: 100, Unit: "바퀴", Desc: "판정을 넘긴 감사 터미널 닫기 시도 상한(0이면 끔)"},
	{Name: "audit_noverdict_wake", Tool: "hc-fill", Default: "1", Enum: []string{"0", "1"}, Desc: "감사 터미널이 판정 사건 없이 쉴 때 첫 바퀴에 한 번 hc send로 판정 보고를 깨움(1 켬 · 0 끔)"},
	{Name: "lane_agent", Tool: "hc-fill", Default: "-", List: true, Proj: true, Unit: "프로필", Desc: "쓰기 레인을 띄울 config의 agent.<이름> 프로필 목록(쉼표 순차 폴백, - = 기존 launch 틀 그대로, lane_agent@<프로젝트>가 그 프로젝트 몫)"},
	{Name: "audit_agent", Tool: "hc-fill", Default: "-", List: true, Proj: true, Unit: "프로필", Desc: "자동 감사 레인을 띄울 config의 agent.<이름> 프로필 목록(쉼표 순차 폴백, - = 기존 launch 틀 그대로, audit_agent@<프로젝트>가 그 프로젝트 몫)"},
	{Name: "audit_seat_rounds", Tool: "hc-fill", Default: "5", Min: 1, Max: 100, Unit: "바퀴", Desc: "감사 몫 자리가 이만큼 바퀴 넘게 안 나면 주인 지휘에 막힘"},
	{Name: "lows_hour", Tool: "hc-fill", Default: "3", Min: 0, Max: 100, Unit: "개", Desc: "낮음 후속 레인 시간당 상한"},
	{Name: "lows_min", Tool: "hc-fill", Default: "1", Min: 1, Max: 100, Unit: "개", Desc: "낮음 후속 레인을 넣을 최소 낮음 수"},
	// 병합기 살아 있음(merger-alive — 옛 표식 파일 <hc-fill 상태 폴더>/<이름>은 손잡이가 없을 때 그대로 먹는다)
	{Name: "merger_dead", Tool: "hc-fill", Default: "5", Min: 0, Max: 1440, Unit: "분", Desc: "제출이 기다리는데 병합기 터미널이 이만큼 없으면 주인 지휘에 막힘(0이면 끔)"},
	{Name: "merger_unknown", Tool: "hc-fill", Default: "30", Min: 0, Max: 1440, Unit: "분", Desc: "병합기 살아 있음 모름이 이만큼 이어지면 한 번(0이면 끔)"},
	{Name: "merger_restart", Tool: "hc-fill", Default: "0", Enum: []string{"0", "1"}, Desc: "병합기 터미널이 없다고 알릴 때 스스로 한 번 다시 띄움(1 켬)"},
	// 병합기(병합기 기계 — 바퀴의 ls-remote에 얹은 원격 참조로 바퀴마다 읽음). 우선순위: 손잡이 > 일지 폴더 파일(옛 길) > 환경 변수(·--tick) > 기본
	{Name: "merger_batch", Tool: "hc-merger", Default: "3", Min: 1, Max: 20, Unit: "개", Remote: true, Desc: "착지 한 번에 묶는 제출 수 상한(HC_LANE_MERGER_BATCH)"},
	{Name: "merger_tick", Tool: "hc-merger", Default: "10", Min: 1, Max: 3600, Unit: "초", Remote: true, Desc: "빈 바퀴 쉼(--tick)"},
	{Name: "merger_spec_start", Tool: "hc-merger", Default: "300", Min: 0, Max: 86400, Unit: "초", Remote: true, Desc: "추측 일꾼이 떴다는 표식을 기다리는 상한(HC_LANE_SPEC_START)"},
	{Name: "merger_spec_timeout", Tool: "hc-merger", Default: "3600", Min: 60, Max: 86400, Unit: "초", Remote: true, Desc: "추측 검증 한 번의 상한(HC_LANE_SPEC_TIMEOUT)"},
	{Name: "merger_front_wait", Tool: "hc-merger", Default: "600", Min: 60, Max: 86400, Unit: "초", Remote: true, Desc: "맨 앞 추측 기다림 상한(HC_LANE_SPEC_FRONT_WAIT)"},
	// ht-spec-overrun(2026-11-25): 상한을 넘긴 맨 앞이 진행 중이면 다른 기계로 옮기거나 직접 검증하지 않고 더 기다림
	{Name: "merger_spec_fresh", Tool: "hc-merger", Default: "10", Min: 0, Max: 1440, Unit: "분", Remote: true, Desc: "맨 앞 기다림 상한을 넘긴 추측의 spec-<아이디 8> 터미널이 살아 있고 로그·작업 트리가 이만큼 안에 갱신됐으면 merger_spec_timeout까지 더 기다림(0이면 끔 — 상한에서 직접 검증, HC_LANE_SPEC_FRESH)"},
	{Name: "merger_pre_max", Tool: "hc-merger", Default: "2700", Min: 60, Max: 86400, Unit: "초", Remote: true, Desc: "미리 줄 표식 수명(HC_LANE_PRE_MAX)"},
	{Name: "merger_pre_rebuild", Tool: "hc-merger", Default: "1", Min: 0, Max: 10, Unit: "번", Remote: true, Desc: "미리 줄 다시 짓기 횟수(HC_LANE_PRE_REBUILD)"},
	{Name: "merger_front_dispatch", Tool: "hc-merger", Default: "1", Enum: []string{"0", "1"}, Remote: true, Desc: "맨 앞 무리도 검증 기계에 맡김(0이면 병합기가 직접, HC_LANE_FRONT_DISPATCH)"},
	{Name: "merger_front_local", Tool: "hc-merger", Default: "1", Enum: []string{"0", "1"}, Remote: true, Desc: "맡길 수 없을 때 병합기 기계가 직접 검증(0이면 기다림, HC_LANE_FRONT_LOCAL)"},
	// ht-merger-culprit-parallel(2026-11-26): 묶음 실패 뒤 앞 무리 k−1…1을 한가한 검증 기계에 함께 맡겨 범인을 한 번에 가름
	{Name: "merger_culprit", Tool: "hc-merger", Default: "parallel", Enum: []string{"parallel", "serial"}, Remote: true, Desc: "묶음 실패 뒤 범인 가리기 — parallel(앞 무리 k−1…1을 한가한 검증 기계에 함께, 모자라면 이분 차례) · serial(마지막 빼고 다시, HC_LANE_MERGER_CULPRIT)"},
	// ht-merger-front-steady(2026-11-26): 도는 맨 앞 무리를 그대로 · 착지 스크립트 저장소의 추측 실패는 차례 근거(범인은 옆으로 빼 혼자 착지 검증)
	{Name: "merger_front_freeze", Tool: "hc-merger", Default: "1", Enum: []string{"0", "1"}, Remote: true, Desc: "맨 앞 무리를 기다리는 동안 그 구성원을 바꾸지 않음 — 새 제출·끼어든 제출은 다음 무리로(0이면 바퀴마다 줄 차례로 다시 고름, HC_LANE_MERGER_FRONT_FREEZE)"},
	{Name: "merger_aside", Tool: "hc-merger", Default: "1", Enum: []string{"0", "1"}, Remote: true, Desc: "착지 스크립트 저장소 — 추측 시험 실패면 직접 검증 없이 줄여 범인을 가르고, 범인은 옆으로 빼 혼자 착지 스크립트로(뒤 무리는 그 없이 추측). 0이면 추측 실패를 다른 기계에 한 번 더 뒤 묶음째 직접 검증(HC_LANE_MERGER_ASIDE)"},
	{Name: "merger_idle_load", Tool: "hc-merger", Default: "50", Min: 1, Max: 10000, Unit: "%", Remote: true, Desc: "검증 기계 고르기의 부하 상한 — 검증 0 기계 가운데 1분 부하가 코어 수의 이만큼을 넘으면 차례 뒤(거르지는 않음)(HC_LANE_SPEC_IDLE_LOAD)"},
	{Name: "merger_busy_wait", Tool: "hc-merger", Default: "30", Min: 0, Max: 3600, Unit: "초", Remote: true, Desc: "검증 일꾼이 그 기계의 도는 검증 0을 기다리는 상한, 넘으면 바쁨(HC_LANE_SPEC_BUSY_WAIT)"},
	{Name: "merger_busy_max", Tool: "hc-merger", Default: "2", Min: 0, Max: 20, Unit: "번", Remote: true, Desc: "같은 맨 앞의 바쁨이 이만큼 넘으면 다시 고르지 않음 — 착지 실행 워커의 끊김도 같은 상한(HC_LANE_SPEC_BUSY_MAX)"},
	// ht-merger-land-offload(2026-11-26): 직접 검증 착지(준비 훅·hc-lane land·착지 스크립트)를 병합기 기계 대신 워커에서
	{Name: "merger_land_on", Tool: "hc-merger", Default: "auto", List: true, Unit: "기계", Remote: true, Desc: "직접 검증 착지를 돌릴 기계 — auto(추측과 같은 고르기: 검증 0인 워커를 검증 기계 목록 차례로, 모두 검증 중이면 병합기 기계) · local(병합기 기계) · 기계 목록(쉼표, 사람이 덮어씀 — 그 안에서만)(HC_LANE_MERGER_LAND_ON)"},
	// ht-merger-round-live(2026-12-01): 워커 착지를 바퀴 밖에서 기다림 — 옛 동기 길과 이 손잡이는 2026-12-15에 지운다
	{Name: "merger_land_async", Tool: "hc-merger", Default: "1", Enum: []string{"0", "1"}, Remote: true, Desc: "워커 착지가 도는 동안에도 바퀴가 돎 — 풀이 잇기·줄 미리 훑기·뒤 제출 추측(착지 후보를 부모로)·미리 줄(0이면 옛 길: 바퀴 안에서 착지가 끝날 때까지 기다림, 2026-12-15 지움, HC_LANE_MERGER_LAND_ASYNC)"},
	// ht-merger-shards(2026-11-26): 맨 앞 추측 하나를 검증 기계 여럿에 나눠 — 검증 스크립트가 HERDR_VERIFY_SHARD 계약을 따르는 저장소만 켠다
	{Name: "merger_shards", Tool: "hc-merger", Default: "1", Min: 1, Max: 8, Unit: "몫", Remote: true, Desc: "맨 앞 추측을 이만큼의 서로 다른 검증 기계에 몫(HERDR_VERIFY_SHARD=i/K)으로 나눠 돌리고 한 기계에서 마무리(1이면 끔 — 지금 그대로, docs/hc-lane/merger-spec-verify.md 「나눠 돌리기」, HC_LANE_MERGER_SHARDS)"},
	// ht-merger-gate-slot(2026-11-26): 병합 검증 우선 자리 — 그 검증 기계에서는 병합 검증이 레인 검증 잠금·부하를 기다리지 않는다
	{Name: "merger_gate@", Per: "기계", Tool: "hc-merger", Default: "0", Enum: []string{"0", "1"}, Remote: true, Desc: "1이면 그 검증 기계는 레인 검증이 돌거나 부하가 높아도 병합 검증이 안 돌면 병합기가 맡기고(한가한 기계 다음, 코어당 부하 낮은 차례) HERDR_VERIFY_GATE=1을 준다 — 검증 스크립트가 레인 검증과 다른 잠금을 쥔다(docs/hc-lane/merger-spec-verify.md 「병합 검증 자리」)"},
	{Name: "merger_conflict", Tool: "hc-merger", Default: "agent", Enum: []string{"agent", "event", "reject"}, Remote: true, Desc: "rebase 충돌을 병합 쪽에서 풂·지휘에 사건·반송(HC_LANE_MERGER_CONFLICT)"},
	{Name: "merger_resolve_max", Tool: "hc-merger", Default: "3600", Min: 60, Max: 86400, Unit: "초", Remote: true, Desc: "충돌 풀이·풀이 감사 한 단계의 상한(HC_LANE_MERGER_RESOLVE_MAX)"},
	{Name: "merger_defer_alarm", Tool: "hc-merger", Default: "10", Min: 1, Max: 1000, Unit: "바퀴", Remote: true, Desc: "같은 까닭의 「다음 바퀴에」가 이만큼 이어지면 막힘 사건 한 번(시작 단계는 늘 기본)"},
	{Name: "merger_resolve_stuck", Tool: "hc-merger", Default: "3", Min: 0, Max: 1440, Unit: "분", Remote: true, Desc: "풀이·풀이 감사 에이전트가 blocked·error로 이만큼 머물면 운영 사건 한 번(0이면 끔, HC_LANE_MERGER_RESOLVE_STUCK)"},
	{Name: "merger_resolve_hold", Tool: "hc-merger", Default: "all", Enum: []string{"all", "conflict"}, Remote: true, Desc: "풀이 중 뒤 제출 착지 미룸 범위 — all(풀이 제출이 고친 파일 전체 — 돌아온 직후 다른 파일 연쇄 충돌 막기) · conflict(충돌 파일만, HC_LANE_MERGER_RESOLVE_HOLD)"},
	{Name: "merger_resolve_idle", Tool: "hc-merger", Default: "5", Min: 0, Max: 1440, Unit: "분", Remote: true, Desc: "풀이·풀이 감사 에이전트가 결과 파일 없이 쉼(idle·done)으로 이만큼 머물면 깨운 뒤 조기 포기, 터미널이 사라지면 1분 유예 뒤 조기 포기(0이면 끔 — merger_resolve_max까지 기다림, HC_LANE_MERGER_RESOLVE_IDLE)"},
	{Name: "merger_resolve_audit", Tool: "hc-merger", Default: "on", Enum: []string{"on", "off"}, Remote: true, Desc: "병합 쪽 충돌 풀이 뒤 풀이 감사(audit-merge) 실행 — on(감사 통과 뒤 재제출) · off(깨끗한 rebase 확인 뒤 바로 재제출, 뒤 병합 검증이 확인, HC_LANE_MERGER_RESOLVE_AUDIT)"},
	{Name: "merger_resolve_agent", Tool: "hc-merger", Default: "-", List: true, Unit: "프로필", Remote: true, Desc: "충돌 풀이(merge-<레인>)에 쓸 config의 agent.<이름> 프로필 목록(쉼표 순차 폴백, - = 기존 resolve_launch 그대로, HC_LANE_MERGER_RESOLVE_AGENT)"},
	{Name: "merger_resolve_audit_agent", Tool: "hc-merger", Default: "-", List: true, Unit: "프로필", Remote: true, Desc: "풀이 감사(audit-merge-<레인>)에 쓸 config의 agent.<이름> 프로필 목록(쉼표 순차 폴백, - = 기존 resolve_launch 그대로, HC_LANE_MERGER_RESOLVE_AUDIT_AGENT)"},
	// 지휘 알림 묶기(2026-11-24 coord-digest, docs/hc-lane/watch.md) — 지휘 기계의 hc-lane watch가 보낼 때마다 읽는다. 아래 alert_*와 함께 Remote
	// (2026-11-30 ht-knob-remote-alert): 대기열을 제어 기계로 옮기면 저장 파일이 지휘 기계에 없어, watch는 원격 참조로 읽는다(knob.Local)
	{Name: "coord_digest", Tool: "hc-lane", Default: "0", Min: 0, Max: 120, Unit: "분", Remote: true, Desc: "지휘에게 가는 묶음 사건(완료·판정·제출·착지…)을 이 주기마다 한 메시지로(0이면 하나씩 — 막힘 등 즉시 사건은 늘 바로)"},
	{Name: "coord_digest_max", Tool: "hc-lane", Default: "20", Min: 1, Max: 1000, Unit: "개", Remote: true, Desc: "모인 묶음 사건이 이만큼을 넘으면 주기 전이라도 보냄"},
	// 레인 우선순위(2026-11-30 ht-lane-nice, docs/hc-lane/launch.md) — 사용자 「그런데 지금도 그렇고 cpu 가 왜 이렇게 많이 들어가지?」: 지휘 맥 부하의
	// 절반이 레인 하나의 검증이라 자리 수로는 안 막힌다. 업계 표준 프로세스 우선순위(nice) — 한가하면 코어를 다 쓰고 보통 일이 오면 양보
	{Name: "lane_nice", Tool: "hc-lane", Default: "0", Min: 0, Max: 19, Remote: true, Desc: "hc-lane이 띄우는 레인·감사 터미널을 nice -n <값>으로(안의 빌드·시험이 물려받음, 0이면 끔 — 기계 줄 lane_nice@<기계>가 앞선다)"},
	{Name: "lane_nice@", Per: "기계", Tool: "hc-lane", Min: 0, Max: 19, Remote: true, Desc: "그 기계에서 띄우는 레인·감사의 nice 값(공통 lane_nice를 덮음, 0이면 그 기계만 끔)"},
	// 알림 받는 쪽(2026-11-27 ht-alert-route → 2026-11-28 ht-alert-gate 한 문, docs/hc-lane/watch.md) — 지휘 watch가 바퀴마다, hc-fill이 사건 보낼 때 읽는다
	{Name: "alert_route", Tool: "hc-lane", Default: "all", Enum: []string{"all", "one"}, Remote: true, Desc: "hc-fill이 운영 에이전트 사건에 글에 든 대기열 레인 주인을 --to로 싣나 — one 싣기 · all 안 싣기. hc-lane watch는 이 값과 상관없이 사건마다 받는 쪽 한 명(한 문)"},
	{Name: "alert_coord", Tool: "hc-lane", Default: "-", List: true, Proj: true, Unit: "지휘 주소", Remote: true, Desc: "대표 지휘 — 주인이 없거나 받을 수 없는 사건의 받는 쪽(쉼표면 앞에서부터 받을 수 있는 것, - = 저장소를 맡는다고 적힌 지휘 가운데 가장 먼저 뜬 것). alert_coord@<프로젝트>(저장소 ID 마지막 마디)가 그 프로젝트 몫"},
	{Name: "alert_escalate_min", Tool: "hc-lane", Default: "30", Min: 0, Max: 1440, Unit: "분", Remote: true, Desc: "놓침 막기 — 판단 필요 사건을 받는 쪽이 이만큼 안 받으면(공용 보냄 기록에 없음) 받는 쪽 차례의 다음 한 명에게 한 번(0이면 끔)"},
	// 정리 도구(모든 기계 — 지휘 기계는 저장 파일, 다른 기계는 개인 설정 sweep.knobs_repo 클론의 원격 참조로 읽음)
	{Name: "sweep_r1", Tool: "hc-sweep", Default: "30", Min: 1, Max: 10080, Unit: "분", Remote: true, Desc: "R1: 턴 0인 채 띄운 지 이만큼이면 닫음"},
	{Name: "sweep_r2", Tool: "hc-sweep", Default: "30", Min: 0, Max: 10080, Unit: "분", Remote: true, Desc: "R2: worker가 쉰 지 이만큼이면 닫음(제출했으면 0)"},
	{Name: "sweep_r3", Tool: "hc-sweep", Default: "360", Min: 1, Max: 43200, Unit: "분", Remote: true, Desc: "R3: 이만큼 쉬면 닫음"},
	// 상주 고리가 새 판으로 스스로 넘어가기(2026-11-25 ht-resident-reexec, docs/go/selfexec.md) — 그 기계의 저장 파일만 읽는다(새 판을 본 바퀴에)
	{Name: "verify_scope", Tool: "verify", Default: "on", Enum: []string{"observe", "on", "off"}, Remote: true, Desc: "검증이 통과 기록과 같은 조각을 건너뜀 — on 건너뜀 · observe 전부 돌고 알림만 · off 지문 없이 전부(환경 변수 HERDR_VERIFY_SCOPE가 앞섬, 못 읽으면 observe — docs/repo/tests.md)"},
	// 검증 부하 관문(2026-11-30 ht-verify-load-gate, docs/hc-lane/verify-load-gate.md) — 검증 스크립트가 무거운 검증 앞에 부르는 hc-lane verify-gate가 그때마다 읽는다
	{Name: "verify_load_max", Tool: "verify", Default: "200", Min: 0, Max: 10000, Unit: "%", Remote: true, Desc: "저장소 검증은 이 기계의 1분 부하가 코어 수의 이만큼 밑으로 내려올 때 시작(0이면 끔 — 바로 시작, 환경 변수 HERDR_VERIFY_LOAD_MAX가 앞섬)"},
	{Name: "verify_load_wait", Tool: "verify", Default: "20", Min: 1, Max: 1440, Unit: "분", Remote: true, Desc: "부하 관문 기다림 상한 — 넘으면 까닭 한 줄 뒤 그대로 시작(영영 못 도는 일은 없다)"},
	{Name: "resident_reexec", Tool: "selfexec", Default: "1", Min: 0, Max: 1, Desc: "상주 고리(hc-lane watch·merger, hc-fill watch, herdr-balance --watch, hc-job-server)가 새로 깔린 판으로 스스로 넘어간다(0이면 끔 — 손으로 다시 띄울 때까지 옛 판)"},
	{Name: "sweep_resident_grace", Tool: "hc-sweep", Default: "5", Min: 1, Max: 1440, Unit: "분", Remote: true, Desc: "새 판이 깔리고(상주가 뜨고) 이만큼 지나도 옛 판·판 모름인 상주에 운영 사건 hc-stale-resident"},
	{Name: "sweep_test_orphan", Tool: "hc-sweep", Default: "30", Min: 1, Max: 10080, Unit: "분", Remote: true, Desc: "부모 없는 시험 고아(시험 임시 경로 프로세스)가 이만큼 남아 있으면 운영 사건 hc-test-orphan 한 번(끄지 않음)"},
	// NAS 공용 자료 정리(2026-11-29 ht-nas-lifecycle, docs/hc-sweep/nas-lifecycle.md). 원격·공유 폴더·보관 기계·저장소 이름은 개인 값이라
	// 기본 「-」(끔)이고 진짜 값은 개인 설정 손잡이 파일에 둔다
	{Name: "nas_remote", Tool: "hc-sweep", Default: "-", List: true, Unit: "rclone 원격", Remote: true, Desc: "NAS 단계가 쓰는 rclone 원격 이름(- = NAS 단계 끔). 사용자 「앞으로 공용으로쓰는 자료들은 나스 공간을 다같이 공용으로 쓰면 어떨까?」"},
	{Name: "nas_share", Tool: "hc-sweep", Default: "-", List: true, Unit: "공유 폴더", Remote: true, Desc: "NAS 공유 폴더 이름 — 받은 사본 자리 ~/.cache/<이 이름>도(- = NAS 단계·사본 만료 끔)"},
	{Name: "nas_qa_repos", Tool: "hc-sweep", Default: "-", List: true, Unit: "저장소", Remote: true, Desc: "기계 쪽 보관: .qa 날짜 폴더를 NAS에 묶어 옮길 저장소 폴더 이름(홈 아래 한두 단계에서 찾음, - = 끔). 사용자 「각 컴퓨터에선 중복으로 가지고 있을 필요 없는 파일들도 자동 정리 되면 좋겠어」"},
	{Name: "nas_archive_skip", Tool: "hc-sweep", Default: "-", List: true, Unit: "저장소", Remote: true, Desc: "기계 쪽 보관에서 뺄 저장소 이름(손으로 옮기는 중인 저장소 — 끝나면 지운다)"},
	{Name: "nas_qa_local_days", Tool: "hc-sweep", Default: "7", Min: 1, Max: 3650, Unit: "일", Remote: true, Desc: "기계 쪽 보관: 이름 날짜와 안쪽 가장 새 파일이 이만큼 넘은 .qa 날짜 폴더를 NAS로(대조 뒤 로컬 지움)"},
	{Name: "nas_archive_max_gb", Tool: "hc-sweep", Default: "50", Min: 1, Max: 100000, Unit: "GB", Remote: true, Desc: "기계 쪽 보관 한 바퀴에 올리는 양 상한 — 망을 오래 붙잡지 않게(첫 폴더는 넘어도 올림)"},
	{Name: "nas_copy_days", Tool: "hc-sweep", Default: "14", Min: 1, Max: 3650, Unit: "일", Remote: true, Desc: "NAS에서 받은 사본(~/.cache/<nas_share>) 가운데 mtime이 이만큼 넘은 파일과 빈 폴더를 지움"},
	{Name: "nas_retention_host", Tool: "hc-sweep", Default: "-", List: true, Unit: "기계", Remote: true, Desc: "NAS 보관 기한 단계를 돌리는 한 기계(hc 기계 이름, - = 아무 데서도 안 돎). 사용자 「나스도 그럼 너무 오래된거나 이런건 좀 자동 정리 되어야 할듯」"},
	{Name: "nas_qa_days", Tool: "hc-sweep", Default: "60", Min: 1, Max: 36500, Unit: "일", Remote: true, Desc: "NAS qa/: 등록부 옮긴날이 이만큼 넘은 등록된 qa 묶음을 예고 뒤 지움. 사용자 기한 승인 「qa 60일·archive 180일」"},
	{Name: "nas_archive_days", Tool: "hc-sweep", Default: "180", Min: 1, Max: 36500, Unit: "일", Remote: true, Desc: "NAS archive/: 등록부 옮긴날이 이만큼 넘은 등록된 archive 묶음을 예고 뒤 지움. 사용자 기한 승인 「qa 60일·archive 180일」"},
	{Name: "nas_tools_keep", Tool: "hc-sweep", Default: "3", Min: 1, Max: 100, Unit: "판", Remote: true, Desc: "NAS tools/<이름>/: 등록된 판을 옮긴날 새 순으로 이만큼만 남기고 나머지는 예고 뒤 지움"},
	{Name: "nas_quota_gb", Tool: "hc-sweep", Default: "2048", Min: 1, Max: 1000000, Unit: "GB", Remote: true, Desc: "NAS 공유 폴더 할당량(DSM 값 — GiB로 셈)"},
	{Name: "nas_quota_pct", Tool: "hc-sweep", Default: "85", Min: 50, Max: 99, Unit: "%", Remote: true, Desc: "NAS 사용량이 할당량의 이만큼을 넘으면 기한 전이라도 지키지 않는(KEEP·문서 참조) 등록된 qa 묶음을 옮긴날 오래된 것부터 지워 80% 아래로(사건 hc-nas-quota)"},
	{Name: "sweep_ego_idle", Tool: "hc-sweep", Default: "120", Min: 0, Max: 10080, Unit: "분", Remote: true, Desc: "에이전트가 만들고 쥔 ego 작업 공간이 이만큼 그대로면(목록 지문이 안 바뀜) 닫음(0이면 끔 — 목록도 안 읽음)"},
	// 메모리 새는 보조 프로세스 끄기(2026-11-30 ht-sweep-leak → ht-leak-knob, docs/hc-sweep/orphans.md) — 사용자 「정해 둔 프로세스만 자동으로 끄기
	// (추천)」. 워커 맥에는 설정 파일 config가 없어 손잡이로 둔다(손잡이 설정 파일 knobs.tsv는 모든 기계에 깔린다)
	{Name: "sweep_leak_procs", Tool: "hc-sweep", Default: "-", List: true, Unit: "프로세스", Remote: true, Desc: "메모리 새는 보조 프로세스 — 이름(ps comm 끝 마디, 글자 그대로)이 같고 이 사용자 것인 프로세스 하나가 sweep_leak_gb를 넘고 이 기계에 도는 검증이 0이면 그 pid에 SIGTERM(쉼표, - = 끔 — 기계 줄 sweep_leak_procs@<기계>가 앞선다)"},
	{Name: "sweep_leak_procs@", Per: "기계", Tool: "hc-sweep", List: true, Unit: "프로세스", Remote: true, Desc: "그 기계에서 끌 새는 보조 프로세스 이름(공통 sweep_leak_procs를 덮음, -면 그 기계만 끔)"},
	{Name: "sweep_leak_gb", Tool: "hc-sweep", Default: "8", Frac: true, Max: 1024, Unit: "GB", Remote: true, Desc: "sweep_leak_procs 프로세스 하나의 메모리 문턱(소수 가능 — macOS top MEM·리눅스 VmRSS+VmSwap)"},
	// 레인 작업 트리 주인 참조로 거두기(2026-12-03 ht-wt-owner-reap, docs/hc-sweep/wt-reap.md) — 사용자 「주인 참조로 거두기 (추천)」. 지우는 일이라
	// 기본 off, 「watch」로 하루 기록을 보고 「on」. 나이 기본 360분 = R3(sweep_r3): 쓸기가 쉬는 터미널을 닫는 가장 긴 문턱이라 그보다 오래 안 바뀐 폴더에
	// 돌아올 세션은 없다
	{Name: "sweep_wt_reap", Tool: "hc-sweep", Default: "off", Enum: []string{"off", "watch", "on"}, Remote: true, Desc: "주인 없는 레인 작업 트리(<저장소>.wt/*) 거두기 — off 판정도 안 함 · watch 「거둘 것」·「못 거둠」을 기록·출력만 · on 거둠(깨끗하고 커밋이 원격에 든 것만, 변경 있으면 hc-wt-unreaped 알림)"},
	{Name: "sweep_wt_reap_age", Tool: "hc-sweep", Default: "360", Min: 60, Max: 43200, Unit: "분", Remote: true, Desc: "작업 트리의 마지막 바뀜(HEAD·index·reflog·맨 위 폴더)이 이만큼 지나야 거두기 판정(sweep_wt_reap)"},
	// 작업 이력 DB(2026-12-03 ht-history-core, docs/hc-history/README.md). 기본 90일: 원본 줄은 정리된 표가 못 담은 것을 되짚는 데만 쓰고,
	// 석 달이면 지난 감사 두세 바퀴(보통 한 달 안)를 덮으며 크기는 어림 1년 200MB 아래(설계 「지우지 않는다」)
	{Name: "history_raw_days", Tool: "hc-history", Default: "90", Min: 1, Max: 3650, Unit: "일", Desc: "작업 이력 DB의 원본 줄(raw 표)을 이만큼 지나면 ingest 끝에 지움 — 정리된 표(사건·착지·감사·조치·오류·배포·닫음)는 안 지움"},
	// 결함 장부 나누기(2026-12-03 ht-defect-dispatch, docs/hc-history/dispatch.md). 기본 6: 고침 레인 하나가 감사·착지까지 한두 시간이라
	// 하루 여섯이면 워커 자리를 고침 레인이 차지하지 않고, 지휘가 하루에 볼 결과(넘김·실패)도 손에 든다 — 넘으면 다음 날로 미룬다
	{Name: "defect_auto_day", Tool: "hc-history", Default: "6", Min: 0, Max: 100, Unit: "건", Desc: "결함 장부 나누기가 하루(이 기계 날짜)에 내는 받은편지 고침 요청 수 상한 — 넘는 결함은 열림으로 두고 다음 날(0이면 요청 끔, 위험 영역·구조 필요 알림은 그대로)"},
	// 결함 분류 단계(2026-12-03 ht-defect-triage, docs/hc-history/triage.md). 기본 12: 자가 점검이 8일에 후보 30건(하루 4건 남짓)을 냈고 감사
	// 지적 남은 것이 더해지니 그 두세 배를 덮는다. 분류는 동시에 하나라 워커 자리는 늘 하나만 쓴다 — 넘으면 열림으로 두고 다음 날
	{Name: "defect_triage_day", Tool: "hc-history", Default: "12", Min: 0, Max: 100, Unit: "건", Desc: "결함 장부 나누기가 하루(이 기계 날짜)에 띄우는 읽기 전용 분류 레인 수 상한 — 동시에는 하나, 넘는 결함은 열림으로 두고 다음 날(0이면 분류 끔 — 보통 결함은 열림으로 남음)"},
	// 결함 장부 범위(2026-12-03 ht-defect-smalls 지휘 결정): 장부에 다른 프로젝트 감사 지적이 들어왔다 — 다른 프로젝트의 고침은 그 프로젝트 지휘 몫이라
	// 자동 고침 요청을 내면 안 된다. 기본은 이 저장소 하나
	{Name: "defect_projects", Tool: "hc-history", Default: "herdr-tools", List: true, Unit: "프로젝트", Desc: "결함 장부(defect scan)가 감사 지적·흔들리는 시험을 넣는 대기열 프로젝트(쉼표, - = 없음) — 밖 프로젝트 레인의 것은 넣지 않고 이미 든 줄은 「범위 밖」(자가 점검·알림·손으로는 늘 넣음)"},
}

// Find: 표에서 이름으로. 묶음 손잡이(「접두@값」)는 Name을 그 저장 이름으로 바꾼 사본을 돌려준다
func Find(name string) (Def, bool) {
	for _, d := range Defs {
		if d.Name == name && d.Per == "" {
			return d, true
		}
	}
	if i := strings.IndexByte(name, '@'); i > 0 && i < len(name)-1 && !strings.ContainsAny(name[i+1:], "@\t\n ") {
		for _, d := range Defs {
			if d.Per != "" && d.Name == name[:i+1] {
				d.Name = name
				return d, true
			}
		}
		for _, d := range Defs {
			if d.Per == "" && (d.Proj || d.Remote && d.Tool == "hc-merger") && d.Name == name[:i] {
				d.Name, d.Per = name, PerProject
				return d, true
			}
		}
	}
	return Def{}, false
}

// Base: 「이름@값」의 이름 부분(merger_front_wait@x → merger_front_wait). 낱개면 Name
func (d Def) Base() string {
	if i := strings.IndexByte(d.Name, '@'); i >= 0 {
		return d.Name[:i]
	}
	return d.Name
}

// Of: 묶음 손잡이 저장 이름의 값 부분(seats@x → x). 낱개면 빈 값
func (d Def) Of() string {
	if d.Per == "" {
		return ""
	}
	return d.Name[strings.IndexByte(d.Name, '@')+1:]
}

// Range: 허용 범위 글
func (d Def) Range() string {
	if len(d.Enum) > 0 {
		return strings.Join(d.Enum, "|")
	}
	if d.List {
		return "-|이름,이름…"
	}
	if d.Frac {
		return fmt.Sprintf("0<값≤%d", d.Max)
	}
	return fmt.Sprintf("%d~%d", d.Min, d.Max)
}

// Check: 값이 허용 범위인가
func (d Def) Check(v string) error {
	if d.List {
		if v == "-" {
			return nil
		}
		for _, n := range strings.Split(v, ",") {
			// 「.」·「..」은 이름이 아니다 — 경로 한 칸으로 쓰는 nas_share(~/.cache/<값>)가 홈·~/.cache 전체가 됐다(ht-audit-fix-1212 P2)
			if n == "" || n == "-" || n == "." || n == ".." || strings.Trim(n, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_.-") != "" {
				return fmt.Errorf("%s 값은 「-」 또는 쉼표로 나눈 이름(a-zA-Z0-9_.-, 「.」·「..」 빼고)이다: %q", d.Name, v)
			}
		}
		return nil
	}
	if len(d.Enum) > 0 {
		for _, e := range d.Enum {
			if v == e {
				return nil
			}
		}
		return fmt.Errorf("%s 값은 %s 가운데 하나다: %q", d.Name, d.Range(), v)
	}
	if d.Frac {
		if f, err := strconv.ParseFloat(v, 64); err != nil || !(f > 0 && f <= float64(d.Max)) { // NaN·Inf도 여기서 거절
			return fmt.Errorf("%s 값은 %s 소수다(%s): %q", d.Name, d.Range(), d.Unit, v)
		}
		return nil
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < d.Min || n > d.Max || strconv.FormatInt(n, 10) != v {
		return fmt.Errorf("%s 값은 %s 정수다(%s): %q", d.Name, d.Range(), d.Unit, v)
	}
	return nil
}

// Suggest: 모르는 이름에 가까운 등록 이름(편집 거리 3 이하 또는 서로 포함), 가까운 차례로 셋까지
func Suggest(name string) []string {
	type c struct {
		n string
		d int
	}
	var cs []c
	for _, d := range Defs {
		e := dist(name, d.Name)
		if name != "" && (strings.Contains(d.Name, name) || strings.Contains(name, d.Name)) {
			e = -1 // 서로 포함이 먼저
		}
		if e <= 3 {
			cs = append(cs, c{d.Name, e})
		}
	}
	sort.SliceStable(cs, func(i, j int) bool { return cs[i].d < cs[j].d })
	var o []string
	for i := 0; i < len(cs) && i < 3; i++ {
		o = append(o, cs[i].n)
	}
	return o
}

func dist(a, b string) int {
	x, y := []rune(a), []rune(b)
	prev := make([]int, len(y)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(x); i++ {
		cur := make([]int, len(y)+1)
		cur[0] = i
		for j := 1; j <= len(y); j++ {
			k := 1
			if x[i-1] == y[j-1] {
				k = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+k)
		}
		prev = cur
	}
	return prev[len(y)]
}

// Entry: 저장된 손잡이 하나. Until 0 = 계속
type Entry struct {
	Name, Value, By, Why string
	At, Until            int64
	Pin                  bool
}

// Live: 기한 안이고 표에 있고 값이 범위 안인가
func (e Entry) Live(now time.Time) bool {
	d, ok := Find(e.Name)
	return ok && (e.Until == 0 || now.Unix() < e.Until) && d.Check(e.Value) == nil
}

// Path: 지휘 기계의 저장 파일(git 밖)
func Path(home string) string { return home + "/.local/state/herdr-ops/knobs.tsv" }

// StoredOnly: 저장 파일의 살아 있는 손잡이 가운데 다른 기계 도구가 원격 참조로 읽는 것(Remote)으로 값이 설정 파일·기본과 다른 이름들(정렬).
// 이 기계에서 저장 파일이 없어지면(제어 기계를 넘김) 이 기계 도구는 sweep.knobs_repo 클론의 참조로만 이 값을 읽는다 — 없으면 기본으로 돌아간다
// (재감사 2-나: 대표 지휘 alert_coord가 지휘 맥 watch에서 사라짐)
func StoredOnly(es map[string]Entry, cf Conf, now time.Time) []string {
	var ns []string
	for n, e := range es {
		d, ok := Find(n)
		if !ok || !remoteLive(n, e, now) {
			continue
		}
		if v, _, _ := Resolve(d, nil, cf, "", now); v != e.Value {
			ns = append(ns, n)
		}
	}
	sort.Strings(ns)
	return ns
}

const head = "# herdr-tools 손잡이(hc-fill knob) — 이름\t값\t누가\t왜\t언제(초)\t언제까지(초|-)\t고정(1|0)\n"

// Load: 저장 파일을 읽는다. 없으면 빈 것. 꼴이 틀린 줄이 하나라도 있으면 오류(부르는 쪽은 손잡이 없이 돌고 한 줄 알린다)
func Load(path string) (map[string]Entry, error) {
	b, _, err := atomic.Read(path)
	if err != nil {
		return nil, err
	}
	return parse(string(b), path)
}

func parse(s, path string) (map[string]Entry, error) {
	es := map[string]Entry{}
	for i, l := range strings.Split(s, "\n") {
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		f := strings.Split(l, "\t")
		bad := len(f) != 7 || f[0] == "" || (f[6] != "0" && f[6] != "1")
		var at, until int64
		if !bad {
			var e1, e2 error
			at, e1 = strconv.ParseInt(f[4], 10, 64)
			if f[5] != "-" {
				until, e2 = strconv.ParseInt(f[5], 10, 64)
			}
			bad = e1 != nil || e2 != nil
		}
		if bad {
			return nil, fmt.Errorf("손잡이 파일 %s %d줄 꼴이 틀렸다", path, i+1)
		}
		es[f[0]] = Entry{f[0], f[1], f[2], f[3], at, until, f[6] == "1"}
	}
	return es, nil
}

func format(es map[string]Entry, now time.Time) []byte {
	var ns []string
	for n, e := range es {
		// 기한 지난 줄만 지운다 — 표에 없는 이름·범위 밖 값은 먹지 않되(Live) 남긴다: 옛 판으로 되돌린 도구의 쓰기 한 번이 새 판 손잡이를
		// 지웠다(ht-audit-fix-1212 S4)
		if e.Until == 0 || now.Unix() < e.Until {
			ns = append(ns, n)
		}
	}
	sort.Strings(ns)
	var b strings.Builder
	b.WriteString(head)
	for _, n := range ns {
		e := es[n]
		u, p := "-", "0"
		if e.Until != 0 {
			u = strconv.FormatInt(e.Until, 10)
		}
		if e.Pin {
			p = "1"
		}
		fmt.Fprintf(&b, "%s\t%s\t%s\t%s\t%d\t%s\t%s\n", e.Name, e.Value, clean(e.By), clean(e.Why), e.At, u, p)
	}
	return []byte(b.String())
}

func clean(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		return "-"
	}
	return s
}

// ErrPinned: 고정된 값을 --force 없이 바꾸려 함
var ErrPinned = errors.New("고정된 값")

// update: 잠금 안에서 읽고 고쳐 원자 쓰기. 깨진 파일은 고치지 않는다(사람이 보고 지우게)
func update(path string, now time.Time, f func(es map[string]Entry) error) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	lk, err := lockx.Lock(path + ".lock")
	if err != nil {
		return err
	}
	defer lk.Close()
	return atomic.Update(path, 0o644, func(old []byte, _ bool) ([]byte, error) {
		es, err := parse(string(old), path)
		if err != nil {
			return nil, err
		}
		if err := f(es); err != nil {
			return nil, err
		}
		return format(es, now), nil
	})
}

// Set: 값을 둔다(이름·값은 부르는 쪽이 Find·Check로 먼저 본다). 살아 있는 고정 값은 force 없이 ErrPinned
func Set(path string, e Entry, force bool, now time.Time) error {
	return update(path, now, func(es map[string]Entry) error {
		if o, ok := es[e.Name]; ok && o.Pin && o.Live(now) && !force {
			return fmt.Errorf("%w: %s(누가 %s, 왜 %s) — 바꾸려면 --force", ErrPinned, o.Name, o.By, o.Why)
		}
		es[e.Name] = e
		return nil
	})
}

// Unset: 값을 지운다(설정 값으로 돌아감). 없었으면 had=false
func Unset(path, name string, force bool, now time.Time) (had bool, err error) {
	err = update(path, now, func(es map[string]Entry) error {
		o, ok := es[name]
		if ok && o.Pin && o.Live(now) && !force {
			return fmt.Errorf("%w: %s(누가 %s, 왜 %s) — 지우려면 --force", ErrPinned, o.Name, o.By, o.Why)
		}
		had = ok && o.Live(now)
		delete(es, name)
		return nil
	})
	return had, err
}

// Source: 지금 먹는 값의 출처
type Source string

const (
	FromDefault Source = "기본"
	FromConf    Source = "설정"
	FromKnob    Source = "손잡이"
)
