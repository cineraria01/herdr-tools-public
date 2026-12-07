# hc-fill: 기능 번들 (--bundle)

한 기능을 여러 하위 레인으로 나눠 병렬 구현할 때 하위 레인마다 전체 검증·감사·main 병합을 반복하지 않고, 공유 통합 브랜치 `bundle/<이름>`에 빠르게 합친 뒤 마지막 통합 레인(`bundle-<이름>`) 한 번만 전체 검증·감사·main 착지를 거친다.

## 흐름

1. 지휘가 같은 `--bundle <이름>`을 달아 하위 레인을 여러 개 넣는다(`hc-fill add <레인> <프로젝트> <지시문> --bundle <이름>`).
2. 하위 레인은 기본으로 `no-audit`이며, `HC_LANE_BUNDLE=<이름>`·`HERDR_BUNDLE_FAST=1` 환경으로 `origin/bundle/<이름>`(없으면 `origin/<기본>`에서 자동 생성)에서 뜬다. 쌓아 띄움(`stack`) 대상이 아니고, 먼저 띄움·이어 가기의 선행 판정·rebase 기준과 `--then` 단계 착지 확인은 `origin/bundle/<이름>`(아직 없으면 기본 가지)이다.
3. 하위 레인이 완료해 `hc-lane land`를 부르면 `main` 병합기 큐 대신 `origin/bundle/<이름>`에 바로 rebase + 빠른 검증(`HERDR_BUNDLE_FAST=1`)으로 착지하고 착지 표식을 남기며 레인 임대를 놓는다(`hc-lane clean`은 이 표식으로 착지를 안다). `hc-fill rm`으로 하위 레인을 빼면 그 번들 기록도 빠지고, 통합 레인을 빼면 그 번들 기록을 모두 걷는다.
4. 번들에 속한 하위 레인이 모두 착지하면 `hc-fill run`의 `bundleTick`이 통합 레인 `bundle-<이름>`을 자동으로 대기열에 넣는다(수동 실행은 `hc-fill bundle land <이름>`).
5. 통합 레인 `bundle-<이름>`은 `origin/bundle/<이름>`의 전체 변경을 `origin/<기본>` 기준으로 전체 검증·감사·병합기 제출까지 한 번에 끝내고 `main`에 착지한다. 번들 브랜치는 통합 레인이 `main`에 착지한 것을 확인한 뒤에만 `bundleTick`이 지우고 번들 기록을 걷는다(병합기 반송이면 남겨 그 위에서 다시 잇는다).

## 명령

- `hc-fill add <레인> <프로젝트> <지시문> --bundle <이름>`: 하위 레인을 번들에 묶어 넣는다.
- `hc-fill bundle status [<이름>]`: 번들별 하위 레인 착지 현황과 통합 상태를 본다.
- `hc-fill bundle land <이름>`: 하위 레인 완료를 기다리지 않고 통합 레인 `bundle-<이름>`을 지금 넣는다.

## 함께 쓰는 속도 손잡이

- `watch_every`: `hc-fill watch` 쉼 간격(초, 기본 60). `add`·`edit`·로컬 `hc-lane report`는 `wake` 표식을 갱신해 쉼 중에도 1~2초 안에 깨운다.
- `audit_block`: `high`면 감사 `높음`만 착지를 막고 `중간`은 후속 자동 수정으로 보낸다(기본 `med`).
- `audit_carry_fix`: `same`이면 바뀐 커밋에 옛 `fix` 판정을 이어 쓰지 않고 새 감사를 돌린다(기본 `always`).
- `pr_human_skip_auto`: `1`이면 자동 감사 레인의 `리뷰(헤드 ...)` 꼴 외부 댓글을 사람 리뷰로 오인해 막지 않는다(기본 `0`).
- `stack_over_no_early`: `1`이면 `--no-early`가 붙은 줄도 쌓아 띄움(`stack`)은 허용하고, 쌓아 띄움까지 끌 때만 `--no-stack`을 쓴다(기본 `0`).
- `merger_trust_worker_verify`: `1`이면 워커가 깨끗한 트리에서 전체 검증을 통과해 올린 `refs/herdr/verified/<트리>`를 병합기가 재사용해 중복 추측 검증을 생략한다(기본 `1`).
- `deploy_auto_catchup`: `1`이면 배포 기록상 밀린 기계가 `deploy_grace`분 넘게 남을 때 `hc-fill`이 자동으로 `herdr-sync <기계…>`를 배경 실행해 복구한다(실패·충돌은 15분 쿨다운, 기본 `0`).
