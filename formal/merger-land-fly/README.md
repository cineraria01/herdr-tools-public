# 형식 검증: 병합기 「착지 중 바퀴」(merger-land-fly)

2026-12-01 형식 검증(Specula)이 `cmd/hc-merger`의 워커 착지 「착지 중 바퀴」(손잡이 `merger_land_async` 1, 착지 `100c0b5`)를 본 기록이다.
이 폴더는 그 실행의 지침·분석·명세 사본이고, 고침은 ht-merger-fly-fence 레인이다(설계 글은 [병합기 「착지 중 바퀴」](../../docs/hc-lane/merger.md)).

## 무엇을 모델링했나

- 대상 질문(`guidance.md`): 한 묶음이 기본 브랜치에 두 번 들어가나, 판정이 원격 사실과 맞나, 다른 트리의 추측을 통과로 쓰나, 착지 중이 영원히 남나, 착지 중 표식의 재제출 계약이 서나.
- 상태(`spec/base.tla`): 원격 참조(기본 브랜치·큐·착지 차례·`refs/hc-landed`·착지 중 표식·반송), 병합기 로컬 파일(일지 `cur`·착지 중 기록 `landrun`·후보 가지), 워커 착지 실행 여럿(단계·생사·닿음), 완료 기록.
- 행동: 바퀴를 `round.go` 차례대로 단계로 쪼개고 단계 사이 어디서나 병합기 죽음, `landrun` 쓰기 실패, 일시 git 실패, 차례 지우기 실패, 워커 죽음·안 닿음, 바깥 push, 줄 미리 훑기 반송, 손잡이 바꿈(`spec/MC.tla` 머리말의 고장 표).
- 불변식: `NoDoubleLand`·`SingleWriter`·`LandsOnlyAudited`·`NoFalseBounce`·`NoFalseDone`·`NoUnfencedDiscard`·`DoneReachable`, 활성 `DoneComplete`·`FlightTerminates`·`ClaimReleased`, 안내 계약 `MarkContract`(어느 cfg가 무엇을 켜는지는 `spec/brief-coverage.md`).
- 모델 밖: 추측 스케줄러·범인 가리기·묶음(구성원 둘 이상)·쌓인 제출·검증 스크립트 내용(`modeling-brief.md` §3.2). 추측 트리 퇴행(T-1)은 장면 시험으로 본다.

## 파일

| 파일 | 담은 것 |
|---|---|
| `guidance.md` | 형식 검증에 준 지침(목표·범위·우선 질문·가정) |
| `analysis-report.md` | 분석 보고서(코드 읽기·이력·장면 시험, 부록 A~C) — 참고 자료 |
| `modeling-brief.md` | 모델링 브리프(시나리오 1~5, 지적 MC-1~6·T-1~5·CR-1~9) — 참고 자료 |
| `spec/base.tla`·`spec/base.cfg` | 명세 본체와 홀로 돌리는 설정 |
| `spec/MC.tla`·`spec/MC.cfg` | 고장 한도를 단 모델 검사 감싸개와 기본 설정 |
| `spec/mc_hunt_*.cfg` | 시나리오별 설정(아래 결과 표) |
| `spec/Trace.tla`·`spec/Trace.cfg`·`spec/instrumentation-spec.md` | 실행 트레이스 대조용(계측은 코드에 아직 없다) |
| `spec/brief-coverage.md` | 브리프 항목 ↔ 명세·설정 대응 |

저장소 사본은 원본과 두 가지가 다르다.
개인 값(계정·기계 이름·개인 경로)을 범용 값으로 바꿨고(저장소 개인 값 검사), `MC_hunt_*.cfg`를 `mc_hunt_*.cfg`로 바꿨다(대·소문자·숫자가 섞인 32자 넘는 경로가 공개 내보내기의 비밀 꼴 검사에 걸린다).

## 구현과 변형 상수

- `FixRebuild`(MC-2 고침 A): 착지 중 기록이 없어도 일지가 있고 부모가 후보인 착지 차례가 살아 있으면 착지 중을 다시 세운다 — 구현 `cmd/hc-merger/landfly.go` `flyFind`·`flyClaim`(바퀴의 `recover` 앞).
  모델은 `recover` 안에서 증거 없음일 때 다시 세우고, 구현은 `recover` 앞에서 차례가 있으면 다시 세운다.
  차례는 그 실행의 착지 push가 원자로 지우므로 차례가 있다는 것은 그 실행이 아직 안 넣었다는 뜻이라 두 꼴은 같다.
- `FixLostOrder`(MC-2 고침 B): 끊김 판정은 차례를 지운 뒤에 `landrun`을 지운다 — 구현 `cmd/hc-merger/landon.go` `landLost`, `landfly.go` `flyTick`.
- 구현은 그 밖에 `flyLoad`가 일시 git 실패(종료 1이 아닌 것)로 기록을 버리지 않고 쉰다.
  모델의 `FlyLoadFlake`는 기록을 버리는 옛 행동 그대로 두었다 — `FixRebuild`가 그 경우도 차례에서 다시 세우므로 모델이 더 나쁜 쪽을 본다.
- 기본값은 구현과 같다: `spec/base.cfg`·`spec/MC.cfg`·`spec/Trace.cfg`는 `FixRebuild = TRUE`·`FixLostOrder = TRUE`.
  `mc_hunt_s1_fix.cfg` 밖의 `mc_hunt_*.cfg`는 `100c0b5`(둘 다 FALSE)를 재현하는 설정이라 그대로다(`mc_hunt_s1_fixorder.cfg`는 B만).

## TLC 돌리는 법

TLA+ 도구(`tla2tools.jar`)와 Java 11 이상이 있는 기계에서, `spec/` 안에서:

```sh
java -XX:+UseParallelGC -cp tla2tools.jar tlc2.TLC -workers auto -config mc_hunt_s1_fix.cfg MC.tla
java -XX:+UseParallelGC -cp tla2tools.jar tlc2.TLC -workers auto -config base.cfg base.tla
```

다른 설정은 `-config <파일>`만 바꾼다(`base.cfg`만 `base.tla`, 나머지는 `MC.tla` — `Trace.cfg`는 `Trace.tla`와 계측 트레이스가 있어야 한다).
레인 기계에는 TLC가 없을 수 있다 — 그때는 돌리지 않고 지휘 기계에서 돌린다.

## 2026-12-01 결과

| 설정 | 변형 | 결과 |
|---|---|---|
| `mc_hunt_s1_fix.cfg` | `FixRebuild`+`FixLostOrder` | 위반 없이 끝까지(약 267만 상태) — 지금 구현의 구조 |
| `mc_hunt_s1_fixorder.cfg` | `FixLostOrder`만 | E4ⓑ(끊김 뒤 차례 지우기 실패)만 닫힘 — E1~E3은 그대로 고아 착지 |
| `mc_hunt_s1_orphan.cfg`·`_e1`~`_e4`·`_live` | 둘 다 끔(`100c0b5`) | 브리프의 예상 위반(`NoUnfencedDiscard`·`DoneReachable`·`DoneComplete`) — 이 사본에 TLC 출력이 없어 숫자는 착지 뒤 지휘가 다시 돌려 붙인다 |
| 그 밖(`s2_*`·`s3_prescan`·`s4_terminate`·`q5_marks`·`MC.cfg`·`base.cfg`) | — | 이 사본에 출력 없음 — 위와 같이 다시 돌려 붙인다 |

같은 결함은 장면 시험으로도 재현·고침을 보였다: `cmd/hc-merger/landfence_test.go`(E1~E4·다시 세움 × 워커 죽음·옛 꼴 차례·CR-7·T-1·T-2·CR-2·CR-5·T-5).

## 가정과 경계

- 병합기는 저장소마다 하나(상주 잠금), 바퀴는 겹치지 않는다.
- 원격 참조 갱신은 원자이고 기본 브랜치는 CAS push로만 바뀐다. 착지 스크립트 저장소는 스크립트가 함께 실을 참조를 원자로 싣는다(병합기 밖 신뢰 경계).
- 한도: 제출 1~3, 워커 1~2, 차례 커밋 2~4, 병합기 죽음 1, 워커 죽음 1, 바깥 push 1, 시계 `MaxTime` 3~7(설정마다 — `spec/brief-coverage.md`).
- 같은 초에 같은 차례 커밋이 다시 생기는 ABA는 모델에 없다(분석 Q1 — 실제로는 같은 초 다시 착지가 필요).
