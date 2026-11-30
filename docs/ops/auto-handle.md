# 봐야 할 것 자동 처리 (attention · handling)

- 2026-11-30 ht-auto-handle — 사용자 「실제 상황판에 정리되는 내용대로 처리해야 하는것들 처리좀 자동으로 되도록도 진행」 → 방식(자동 복구·런북 자동화: 감지 → 판단 → 조치 → 확인 → 기록, 안전하고 되돌릴 수 있는 것만 자동·나머지는 사람)에 「셋 다 하기 (추천)」.
- 한 목록: 상태 한 장 `attention[]`([상태 한 장](state.md))이 봐야 할 것을 낸다 — 지금 손댈 것(`hc-fill advise`가 낸 그 항목 그대로, 운영 에이전트가 보는 목록)과 기계 항목(SSD 낮음·메모리 낮음·대기열 밖 기계 닿지 않음·수치 모름).
  웹 상황판([웹](web.md))은 이 목록을 그대로 그린다 — 화면에서 따로 재지 않는다(전에는 화면 JS가 문턱을 따로 재 advise와 다른 목록이었다).
- 기계 문턱은 손잡이 하나: `web_ssd_crit_pct`·`web_ssd_crit_gb`·`web_ssd_warn_pct`·`web_mem_warn_pct`(이름은 화면 것이지만 값의 정본은 이것뿐). 판정 함수도 하나(`internal/opsstate` `SSDLevel`·`MemLow`) — 화면·hc-sweep·대기열이 같은 함수를 부른다. SSD 셋은 원격 참조에도 실려 워커의 hc-sweep이 같은 값을 읽는다.
- 처리 상태 `attention[].handling`은 기록에서만 채운다 — 기록에 없으면 `none`(추측하지 않는다).

## 무엇이 자동이고 무엇이 사람인가

| 봐야 할 것 | 누가 | 하는 것 | 처리 상태(어디서) | 사람에게 넘어가는 때 |
|---|---|---|---|---|
| SSD 낮음(주의·위험) | 그 기계 hc-sweep(5분마다) | 있는 정리만 차례로: 안 쓴 Go 캐시 → 밀린 임시 폴더(사람이 고른 종류만) → NAS 보관 한 번([디스크 쓸기](../hc-sweep/disk-sweep.md) 「SSD 낮음」) | hc-sweep 한 줄 `<상태>/hc-sweep/disk-act` — 기계 수치 조각이 2분마다 함께 읽음 | 정리 뒤에도 위험 → `hc-disk-low` 사건, `human` |
| 메모리 낮음 | 대기열(hc-fill 바퀴) | 그 기계에 새 레인·감사를 안 띄움(`skip_why` 「메모리 낮음 n GB/m GB」) — 돌던 일은 그대로, 값이 돌아오면 저절로 풂([부하](../hc-fill/load-steer.md) 「메모리 낮음」) | 그 기계 `skip_why`(이번 바퀴에 건너뛰었으면 `auto`, 띄울 것이 없었으면 `none`) | 없음(값을 보고 사람이 판단) |
| 메모리 새는 보조 프로세스(손잡이 `sweep_leak_procs`·`sweep_leak_procs@<기계>`에 이름이 든 것만) | 그 기계 hc-sweep(5분마다) | 그 프로세스 하나가 `sweep_leak_gb`를 넘고 도는 검증이 0이면 그 pid에 SIGTERM([고아 프로세스](../hc-sweep/orphans.md) 「메모리 새는 보조 프로세스」) | 사건 `hc-leak`·closed.log(`attention[]`의 메모리 항목 처리 상태에는 아직 안 실림) | 같은 이름을 24시간에 세 번 넘게 끔 → `hc-leak` 「되풀이 — 사람이 본다」 |
| 닿지 않는 기계(대기열 기계) | 대기열 | 지금의 끊김 처리 그대로 — 레인은 기다리고 다시 닿으면 이어 띄움([닿지 않음](../hc-fill/unreach.md)·[이어 띄우기](../hc-fill/revive.md)) | `auto` | 손잡이 `unreach`분 넘게 끊김(`reach.tsv`) → `human` |
| 닿지 않는 기계(대기열 밖) | 없음 | — | `none` | — |
| 막힌 레인·놀고 있는 자리 등 손댈 것 | 운영 에이전트(손잡이 `ops_agent 조치`, [운영 에이전트](agent.md)) | 관문·틀의 「스스로/사람에게」 선 그대로 — 새 권한 없음 | 도는 실행이 맡은 열쇠 → `auto`, 「사람이 정한다」로 넘긴 열쇠 → `human`, 손잡이 `advise_claim`분 안 그 대상 일지 조치 → `done`, 칠 명령이 없는 항목 → `human` | 운영 에이전트가 넘길 때 |
| 바탕 운영체제만 있는 기계(손잡이 `host_only`) | — | 상태 한 장·`attention[]`·`hc-fill advise`·`hc-lane watch` 「연결 안 됨」 모두에서 뺀다 — 그 안의 워커(WSL 등)가 따로 등록돼 바탕이 꺼지면 그쪽이 드러난다 | — | — |

- 자동으로 절대 하지 않는 것: 위 세 정리 말고 지우기, 재부팅, 프로세스 강제 종료(단 하나의 예외: 위 「메모리 새는 보조 프로세스」 — 정해 둔 이름 하나에 SIGTERM), 선행(`--after`) 풀기, 손잡이 영구 변경(`knob save`), 외부 공개, 다른 기계의 설정 바꾸기.

## 상황판

- 「봐야 할 것」 줄마다 둘째 줄에 처리 상태 꼬리: 「자동 처리 중 · hc-sweep — NAS 보관 한 번 띄움」·「처리됨 12분 전 · Go 캐시 31.0GB 줄임 (hc-sweep)」·「사람이 정해야 함 · …」(빨강). `none`이면 꼬리 없음.
- 옆 칸 「최근 자동 조치」: 운영 일지 마지막 8줄(`recent_acts[]` — 시각·누가·무엇·대상), 누르면 왜·결과·되돌리는 명령. 읽기만 — 화면에서 조치를 누르는 단추는 없다.

## 끄는 법

- 운영 에이전트: `hc-fill knob set ops_agent 끔 --why …`.
- SSD 자동 정리: 그 기계 설정 `sweep.disk_free_gb 0`(옛 키 — 0만 먹는다, 그 기계의 SSD 정리·알림 끔) 또는 문턱 손잡이 `web_ssd_crit_pct`·`web_ssd_crit_gb`·`web_ssd_warn_pct`를 모두 0(모든 기계·화면의 SSD 항목도 꺼짐). 밀린 임시 폴더만 끄려면 설정 `sweep.tmp_backlog_only`를 비운다.
- 메모리: `hc-fill knob set web_mem_warn_pct 0 --why …`(대기열 건너뜀·화면 항목 모두).
- 메모리 새는 보조 프로세스 끄기: 손잡이 설정 파일 `knobs.tsv`의 `sweep_leak_procs` 줄을 지우거나 `-`, 한 기계만 `sweep_leak_procs@<기계> -`, 잠깐 켠 것은 `hc-fill knob unset sweep_leak_procs`(기본이 끔 — 시험 `cmd/hc-sweep/leak_test.go` `TestLeakDefaultOff`·`TestLeakKnobs`).
- 꺼 두면 지금과 같다 — 시험 `tests/util/hcsweepssdlow_test.go`(「sweep.disk_free_gb 0이면 끔」)·`cmd/hc-fill/memlow_test.go`(「손잡이 0이면 끔」).

## 시험

- `internal/opsstate/attention_test.go`: 문턱 판정(`TestSSDLevel`), 손댈 것 몫 = advise 목록·기계 항목·차례·문턱을 바꾸면 함께(`TestAttentionList`), 처리 상태 일지→done·운영 에이전트→auto·넘김·명령 없음·오래 끊김→human·기록 없음→none(`TestAttentionHandling`), hc-sweep 한 줄(`TestSweepAct`).
- `cmd/hc-fill/attn_test.go`: 상태 한 장 `attention[]` = `hc-fill advise` 항목 + 기계 항목, 손잡이 하나 바꾸면 등급도(`TestStateAttention`), 기계 수치 조각이 hc-sweep 한 줄을 실음(`TestSysSnipSweepAct`), 화면이 따로 재지 않고 조치 단추가 없음(`TestWebPageAttention`).
- `cmd/hc-fill/memlow_test.go`: 메모리 낮은 기계에 레인·감사 안 띄움·까닭·돌아오면 띄움·모름·묵은 값·손잡이 0.
- `tests/util/hcsweepssdlow_test.go`: 세 정리 차례·NAS 꺼진 기계는 안 부름·정리 뒤에도 위험이면 알림 한 번·문턱 위는 아무것도 안 함·끔.
- `cmd/hc-lane/unreach_test.go`: `host_only` 기계는 「연결 안 됨」을 안 냄, 기본 `-`면 지금과 같다.
