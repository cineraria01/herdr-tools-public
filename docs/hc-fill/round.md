# hc-fill: 한 바퀴

- 바퀴 앞: 앞 바퀴(SIGKILL로 죽음)가 남긴 자식 무리를 거두고, 거두지 못했거나 모르는 것(hc-fill이 남긴 기록과 도구 칸 없는 옛 꼴만 — 다른 도구의 기록은 세지 않음)이 남으면 그 바퀴를 건너뛴다(75).
  같은 까닭(무리 번호·기록 경로)으로 10바퀴째(손잡이 `orphan_alarm`)면 주인 없는 `막힘` 사건 한 번(`<DATA>/orphan-skip`, 2026-11-23 gofix4-proc 재감사 3바퀴 fill/R-3M02).
- 바퀴 주기(2026-11-24 fill-tick-cost — 간격 중앙이 60초가 아니라 93초였다): `watch --every <초>`는 바퀴 **시작** 간격이다.
  쉼 = 주기 − 바퀴에 든 시간, 바퀴가 주기를 넘기면 설정 `rest_min`(기본 5초)만 쉰다.
- 바퀴 계측: 바퀴 끝마다 로그 한 줄 `바퀴 계측: <걸린 초> · 가장 긴 단계 <이름> <초> · 바깥 명령 <n>번 · 단계 <이름>=<ms>/<명령 수>,… · 명령 <hc get 등>=<횟수>,…`을 찍고 `<DATA>/tick.tsv`(`<끝 초>\t<ms>\t<단계>\t<명령>`, 최근 50바퀴)에 남긴다.
  `hc-fill status` 표 끝에 마지막 바퀴와 최근 바퀴들 중앙값이 보인다 — 느려지면 가장 긴 단계와 명령 횟수부터 본다.
  단계 이름: migrate inbox merger specverifiers onland conf tables prune events park reply audit lows stall reland order seats owners launch early ownfinish watchown after idle gc localsync.
- 끝난 떠 있음 줄: 이번 바퀴 터미널 표(`hc ls`, 목록 앞뒤로 연결이던 기계)에 주소가 없는 레인은 띄우기 전까지 `hc get` 없이 끝남으로 읽는다(`alive`의 「없음」과 같은 근거).
  옛 판은 끝난 떠 있음 줄마다 사건·멈춤 단계가 `hc get`을 한 번씩 불러 줄 수에 비례해 느려졌다(줄 200개에 433번 → 43번, 살아 있는 터미널 5개 시험 틀).
- 한 바퀴: 대기 레인을 우선순위 높은 것부터, 같으면 기다리는 줄이 많은 것(아래 「선행 사슬」), 그다음 넣은 차례대로 본다.
  선행이 안 풀린 레인은 건너뛰고 다음 레인을 본다.
  `--after` 레인이 모두 local 기계 저장소의 `origin/<기본>`에 들어갔으면 풀린다(판정 줄을 찍는다).
  들어갔다는 것은 제목 머리가 레인 이름인 커밋이 있다는 뜻이다: 제목이 `<레인>…` 또는 `<종류>(<범위>): <레인>…`(단어 경계).
  괄호·문장 안 언급과 본문은 세지 않는다.
  또는 **착지 표식**(2026-11-20 — carousel-save-race가 선행 main-split의 착지를 제목 「feat(frontend): main-split-1 …」 때문에 못 알아봐 먼저 띄움 기한을 넘겼다): 그 선행이 대기열에 있으면 그 줄을 넣은 시각(분) 이후의 `refs/hc-landed/<선행>/<초>`(hc-lane land가 둠) 가운데 sha가 `origin/<기본>`의 조상인 것이 있으면 들어감(판정 줄 「들어감 (<sha> — 착지 표식)」).
  `ls-remote`·`merge-base` 가운데 하나라도 git 오류면 아직이다.
  선행 판정의 읽기는 바퀴에 저장소마다 한 번이다(2026-11-24 fill-after-cost — 대기 줄 23개쯤에서 띄우기·선행 단계가 각각 바깥 명령 170번쯤을 불렀다): 기본 가지 확인, 제목 이력(`git log`), 표식 목록(`git ls-remote origin 'refs/hc-landed/*'`), 표식 조상 확인용 커밋 목록(`git rev-list`, 표식을 처음 견줄 때)을 한 번 읽어 모든 줄과 띄우기·먼저 띄움·선행 상태(`after.tsv`) 단계가 함께 쓴다.
  목록에 없는 표식 sha만 `merge-base`로 묻는다(이 저장소에 없는 커밋의 오류를 판정 못 함으로 두는 옛 판정 그대로).
  fetch가 그 저장소를 다시 받으면 이력·표식 읽기를 버리고 새로 읽는다. 바퀴 사이에는 들고 다니지 않는다 — 「아직」은 바퀴마다 다시 보고, 읽기 실패는 그 바퀴에서만 모름이다.
  시험 틀(대기 줄 30개·선행 60개 + 먼저 띄운 줄 15개·선행 30개, 자리 0)에서 launch·after 단계 바깥 명령 181·69번 → 5·1번, 줄 60개에서도 같다.
  한계: 시각이 분 단위라 같은 분에 착지한 같은 이름의 옛 실행 표식도 센다.
  표식이 없는 옛 착지·대기열에 없는 선행은 제목 규칙만. 그래서 `add`·받은편지는 커밋 종류와 같은 이름(`feat` `fix` `docs` `style` `refactor` `perf` `test` `build` `ci` `chore` `revert`)을 레인 이름·`--after`(`after`)로 받지 않는다 — 종류 자리가 이름이 빈 채로도 맞아 아무 `fix: …` 커밋에나 맞는다(`fix-login`처럼 그 낱말로 시작하는 이름은 받음, 받은편지는 `rejected/<이름>.why`에 사유).
  자리가 남는 기계 가운데 코어당 부하가 낮은 기계부터(모르거나 비슷하면 설정의 machine 차례 — [부하](load-steer.md)) `hc-lane --on <기계> --repo <그 기계 경로> -- <launch 틀>`로 띄운다.
  지시문에 `hc-lane --print-steps` 착지 줄을 붙인 run 지시문은 그 기계 `~/.local/share/hc-fill/runs/<레인>-run.md`에 둔다.
  화면 맞춤은 지휘(주인 지휘, 없으면 설정 coord)가 있는 기계에서 한다: 지휘 기계에 띄운 것은 `herdr-balance --main <지휘> --add`로 지휘 옆에 붙이고(지휘가 다른 기계 `<기계>/<ID>`면 `hc exec --on <기계>`로 그 기계의 herdr-balance), 다른 기계에 띄운 것은 hc-lane이 지휘 기계 창의 그 기계 공간에 탭으로 보이게 한다(공간 조회·이름 붙이기도 지휘 기계의 `herdr-app` — 2026-11-30 ht-ctl-coord-paths, 대기열을 제어 기계로 넘긴 뒤 지휘 기계 레인이 지휘 옆에 안 붙고 레인마다 「Herdr 창이 없어」 알림이 났다).

## 이 기계 메인 폴더 맞추기 (localsync)

- 2026-12-07 ht-cross-model-bus 사용자 승인: 병합기·레인이 다른 기계에서 돌아도 제어 기계(`local`)의 메인 폴더(설정 `repo <프로젝트> <local> <경로>`)가 사람 손 없이 `origin/<기본>`과 맞게 한다(`cmd/hc-fill/localsync.go`).
- 바퀴 단계 `localsync`는 바퀴 끝(띄우기 뒤 — 메인 폴더 fetch가 띄우기를 늦추지 않게, 대기열이 비어 일찍 끝나는 바퀴는 gc 앞)에서, 마지막으로 돈 뒤 150초가 지났거나 착지 장부(`<DATA>/landed.tsv`) 내용이 바뀌었을 때만 돈다(`<DATA>/localsync.at`), dry-run은 안 돈다.
- 폴더마다 `git fetch -q origin`(상한 안) 뒤, 체크아웃이 원격 기본 브랜치이고 진행 중인 merge·rebase·cherry-pick·revert가 없고, git 공용 폴더 `agent-leases`(편집 가드)에 주인 pid가 살아 있으며 그 파일에 미커밋 변경이 있는 임대가 없을 때만 아래를 한다.
- ① 단순 뒤처짐(앞섬 0·뒤처짐 N)이고 추적 파일이 깨끗하면 `git merge --ff-only --no-squash --no-overwrite-ignore -q origin/<기본>`으로 앞당긴다 — 그 폴더에 쉬는 지휘 터미널이 열려 있어도 앞당긴다. 앞당긴 뒤 `.codegraph`와 `codegraph`가 있으면 `codegraph sync <폴더>`(30초 상한).
- ② 앞섬·뒤처짐이 둘 다 있고 `git cherry origin/<기본> HEAD`에 `+` 줄이 없으면(로컬 커밋이 출고 레인 등으로 이미 원격에 들어감) `refs/hc-local-merged/<유닉스 초>`에 옛 HEAD를 남기고 `git reset --keep origin/<기본>`으로 맞춘다(되돌리기 `git reset --keep <그 참조>`).
- ③ `+` 줄(원격에 없는 로컬 커밋)이 있으면 커밋을 버리지 않는다. 마지막 로컬 커밋 뒤 15분(방금 사람이 만드는 커밋 보호)이 지났고 추적 파일이 깨끗하고 같은 프로젝트의 `*-auto-land-*` 줄이 대기열에서 안 끝났으면 아무것도 안 한다.
  그런 줄이 없으면 HEAD를 원격 `refs/heads/lane/<프로젝트>-local-ahead-<sha8>`로 push하고, 그 미반영 커밋을 `origin/<기본>` 위에 차례로 cherry-pick·검증하는 지시문(`<DATA>/briefs/auto-land/<레인>.md`)으로 `hc-fill add --name <프로젝트>-auto-land-<sha8> --priority 높음`을 넣는다(레인 이름 꼴 32자에 맞게 프로젝트 쪽을 줄인다).
  출고가 착지하면 다음 맞추기에서 ②가 폴더를 0/0으로 맞춘다.
- 추적 파일에 미커밋 변경이 섞였거나 백업 push·투입이 실패했거나 같은 이름 출고 줄이 끝났는데 커밋이 아직 원격에 없으면 `<DATA>/localsync.tsv`에 경보를 적고, 상태 한 장·`hc-fill advise`의 손댈 것 `local-ahead`(「로컬 미출고 커밋 N개: <프로젝트>」, 사람이 정한다)로 보인다.
- 기본 브랜치가 아닌 체크아웃은 조용히 건너뛴다(사람이 일하는 가지).
- 추적 파일 미커밋 변경이 있는 뒤처짐(①·②)은 앞당기지 않는다(stash·reset 같은 자동 치우기도 없다). 변경 파일(`git diff --name-only HEAD`)의 가장 최근 수정 시각(지운 파일은 그 폴더 수정 시각)이 15분 안이면 조용히 건너뛰고(사람이 일하는 중), 그보다 오래면 `localsync.tsv`에 경보를 적어 손댈 것 `local-ahead`(「메인 폴더 미커밋 변경 N개로 M커밋 뒤처짐: <프로젝트>」, 다음 명령 `git -C <폴더> status --short`, 사람이 정한다)로 보인다 — 커밋하거나 치우면 다음 맞추기가 앞당긴다(2026-12-08 ht-localsync-dirty-alert — 한 프로젝트 메인 폴더가 사흘 묵은 미커밋 변경 8개로 16커밋 뒤처졌는데 어디에도 안 보였다).
- 경보 줄은 「프로젝트\t폴더\t미출고 커밋 수\t까닭\t뒤처짐\t미커밋 변경 수」 6칸이다(옛 판 4칸 줄도 읽는다).
