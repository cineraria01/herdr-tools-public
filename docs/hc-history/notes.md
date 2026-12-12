# hc-history notes — 착지한 커밋에 「누가 작업·감사·병합했나」 노트 붙이기

착지한 커밋마다 git notes(`refs/notes/hc`)로 이력 한 묶음을 붙여 origin에 올린다. 커밋 자체는 바꾸지 않으니
착지 검사(패치 비교)·PR 거울·감사받은 판과 어긋나지 않는다(Gerrit이 리뷰 정보를 `refs/notes/review`에 두는 방식과 같다).

- 노트를 쓰는 쪽은 병합기가 아니라 이 명령이다(2026-12-03 지휘 결정): 병합기는 착지 관문이라 건드리지 않고, 노트에 넣을 정보(작업 기계·모델·감사 판정)는 병합기에 없고 DB의 보기 `provenance`에 다 있다.

## 참조 둘 — 쓰는 곳 `refs/notes/hc-local`, 올리는 곳 origin `refs/notes/hc`

- 노트는 원격에 없는 이 기계 전용 참조 `refs/notes/hc-local`에만 쓰고 `git push origin refs/notes/hc-local:refs/notes/hc`로 올린다.
- 까닭: 같은 저장소에서 도는 다른 fetch(레인 착지·제출, hc-fill 띄우기 — 설정된 받기를 따른다)는 노트 받기 설정(`+refs/notes/*:refs/notes/*`)이 있으면 이 기계 `refs/notes/hc`를 원격 값으로 강제로 덮는다. 붙인 뒤 올리기 전에 그 fetch가 끼면 노트가 조용히 사라졌다. 와일드카드 받기는 원격에 있는 이름만 쓰니 `hc-local`은 덮지 못한다.
  - 같은 문제를 세 번째 고치게 되어(감사 atpfj2p M-1 → atpfkde L-4 → atpflc3 M-1), 확인을 덧대지 않고 구조를 바꿨다(2026-12-03 지휘 결정, 감사 atpflc3의 구조안). 회귀 시험 `TestNotesFetchBeforePush`(push 직전에 진짜 fetch를 하는 git 대역)가 이 장면을 고정한다.

## 부르기

```
hc-history notes [--dry-run]
```

- 대상: 커밋(sha 앞 8자)마다 모아 본다. 보기 `provenance`에서 그 커밋의 착지 하나라도 **덮이지 않았으면**(표 `notes`의 그 커밋 줄이 `noted`·`pushed`이고 `lanes`에 그 레인이 있는 것이 덮임) 그 커밋의 착지 **전부**를 다시 판정한다(착지 sha와 `notes.full`을 앞자리로 맞춘다 — 직접 착지 사건은 sha 8자만 남는다).
  - 그래서 첫 레인 노트를 붙여 올린 뒤 같은 커밋의 다른 레인 착지가 다음 바퀴에 늦게 들어와도(병합기 묶음의 착지 사건은 레인마다 차례로 적힌다) 그 레인이 묶음에 든다(감사 atpfr50 M-1, `TestNotesSharedReplace` late — 둘 → 셋까지).
  - `differ`·`norepo` 커밋도 부를 때마다 다시 보지만 조용히 본다(아래 「다시 보기」).
  - 프로젝트는 커밋마다 하나다(같은 커밋 = 같은 저장소 — `TestNotesSharedProject`). 프로젝트 찾기 차례: 사건 project(그 커밋 착지가 아는 첫 프로젝트) → 저장소 칸(아래) → 커밋 있는 저장소(아래).
- 붙이는 곳: 그 프로젝트의 **이 기계** 저장소 폴더 — 대기열 설정 `hc-fill.tsv`의 `repo <프로젝트> <기계> <경로>` 줄(`internal/toolcfg` `RepoLine`, hc-fill `repoOf`와 같은 규칙).
  - 이 기계 이름은 hc-lane과 같은 길이다(`toolcfg.Here`: 설정 `local` 줄이 `hc machine ls`의 원격이 아니면 그 이름, 아니면 `HC_LANE_MACHINE`·Tailscale 이름).
  - 프로젝트가 빈 착지(대기열에 없던 레인 — 프로젝트는 대기열 줄에서 온다)는 사건의 저장소 칸(hc-lane 사건 13칸, `gitx.RepoID` — 예 `github.com/<주인>/<저장소>`)으로 찾는다: DB가 아는 프로젝트(대기열·착지 장부)마다 이 기계 repo 줄 저장소의 `remote.origin.url`을 같은 식별자로 바꿔 맞춘다(hc-fill `projRepoID`와 같은 길, 두 프로젝트가 같은 저장소면 이름 차례 앞의 것 — `TestNotesProjectFromRepo`).
  - project·저장소 칸이 **다 빈** 착지(2026-11-16 ~ 12-02의 옛 사건 꼴 — 2026-12-03 실물 norepo 192개 가운데 187개가 한 저장소에만 있었다)는 같은 후보 저장소(같은 저장소는 한 번)마다 이 기계에 그 커밋이 있는지 본다(`rev-parse --verify <sha>^{commit}`, 받기 없이). **정확히 한 저장소에만** 있으면 그 프로젝트다. 둘 이상·없음·짧은 sha가 모호함은 아래 「저장소 모름」이다(ht-history-notes-norepo, `TestNotesProjectFromCommit`). 저장소 칸이 있는데 안 맞는 착지는 다른 저장소의 같은 커밋으로 붙이지 않고 이 길을 건너뛴다.
  - 그래도 이 기계 저장소를 모르는 착지는 「저장소 모름」 — 표에 `norepo`(열쇠는 사건의 sha)로 남겨 **처음 한 번만** 세고 한 줄 알린다. 다음 부름부터는 세지 않고 조용히 다시 보며, repo 줄이 생기거나 커밋이 한 저장소에만 들어오면 그때 붙이고 `norepo` 줄을 지운다(커밋 찾기 전 판이 남긴 `norepo` 줄도 새 판의 첫 부름에 이 길로 붙는다 — `TestNotesNoRepoRowRetried`).
- 상태 기다림: 프로젝트·감사는 `ingest --state`(상태 표)로, 착지는 `ingest`(로그)로 따로 들어온다. 마지막 상태 쌓기(대기열 `seen`의 가장 큰 값)가 착지 시각보다 앞이면 감사 전 판일 수 있어 그 착지는 「상태 기다림」으로 세고 다음 부름에 본다(감사 전 판으로 `Audit: none`을 박지 않게 — 감사 atpfj2p M-2, `TestNotesWaitState`).
  - 한 커밋(sha 앞 8자)의 착지 하나라도 기다리면 그 커밋의 착지가 다 기다린다 — 노트는 커밋 하나에 하나라 반쪽 묶음을 붙이지 않는다(`TestNotesSharedWait`).
  - 기다림에는 끝이 없으니, 기다리는 착지가 있는데 마지막 상태 쌓기가 한 시간(30분 바퀴 둘)보다 오래면 warn 한 줄(「상태 표를 n분째 안 쌓았다」, 대기열 표가 비었으면 「상태 표를 쌓은 적 없다」)을 남긴다(감사 atpfkde L-5·atpflc3 L-7).
- 커밋이 그 저장소에 없으면 저장소마다 한 번 `git fetch -q --no-tags --refmap= origin '+refs/heads/*:refs/remotes/origin/*'` 뒤 다시 찾는다(가지만 받는다). 그래도 없으면 「커밋 없음」 — 다음 부름에 다시.
- 쓰기 전에 받는다(감사 atpfmy1 M-1): 붙일 착지가 있는 저장소마다 붙이기 전에 `git fetch -q --no-tags --refmap= origin +refs/notes/hc:refs/notes/hc-remote`로 원격 노트를 받아 `hc-local`에 합친다(원격에 노트 참조가 없으면 건너뜀, `hc-local`이 없으면 원격 값으로 시작). 그래서 원격에만 있는 다른 노트(다른 기계·옛 DB가 올린 것)도 붙이기 전에 보인다.
  - 받기에 실패하면 출력 한 줄만 남기고 그대로 붙인다 — 올리기가 다시 받아 합치고, 거기서도 실패하면 올리기 실패 warn 한 줄이다.
- 합치기 = `git notes --ref=hc-local merge -s theirs hc-remote`: 같은 커밋에 두 쪽이 서로 다른 노트를 가지면 원격(공유 기록) 쪽을 남긴다 — 지시문 「다르면 덮지 않는다」. 한쪽에만 있거나 한쪽만 바꾼 노트는 그대로 든다. `cat_sort_uniq`는 두 노트를 줄 단위로 정렬해 한 노트로 섞어 올렸다(꼬리말이 두 줄씩·차례가 꼬임 — 그래서 쓰지 않는다).
  - 이 기계 노트가 원격 쪽으로 바뀐 커밋은 「원격 쪽을 남김」 warn 한 줄씩, 올리기가 남았던 줄은 `differ`로 적는다.
- 붙이기: 커밋(전체 sha)마다 그 커밋으로 착지한 레인을 모아 노트 하나 — `git notes --ref=hc-local add -m <묶음 글> <전체 sha>`(아래 「노트 글」).
  - 판정은 한 곳(`attachOne`)이고, 합친 뒤 `hc-local`의 그 커밋 노트가
    - 없으면 붙인다(「붙임」).
    - 묶음 글과 같으면 건너뛴다(「같아서 건너뜀」, 올리기는 한다).
    - **자기 노트면** — `Lane: ` 줄에서 나눈 덩이마다 이 도구의 아홉 열쇠(같은 차례)뿐이고 그 레인이 지금 묶음 안이면(값은 견주지 않는다 — `ingest --state`가 모델·추론·감사를 뒤에 채운다) — 묶음 글로 바꿔 붙인다(`add -f`, 「바꿔 붙임」). 이 꼴 전 판이 같은 커밋의 첫 레인만 붙인 것, 레인이 늦게 들기 전에 붙인 것, 상태를 쌓기 전 값으로 붙인 것(`TestNotesOwnStaleNote`). 바꾼 `hc-local`은 원격을 합친 뒤의 보통 노트 커밋이라 올리기는 빨리 감기다(강제 밀기 없음, `TestNotesSharedReplace` late·legacy).
    - 그 레인의 칸(병합기 일지·감사·모델 등)이 붙인 뒤 바뀌어 바이트가 안 맞으면 부분으로 보지 않는다 — 아래 「남의 다른 노트」로 남는다(덮지 않는 쪽이 안전).
    - 그 밖이면 남의 다른 노트 — 덮지도 섞지도 않고 「달라서 남김」 + warn 한 줄, 표에 `differ`(`TestNotesRemoteDiffer` — 받기 설정 없음·와일드카드 받기 설정 둘 다, 원격 노트 그대로 · `TestNotesSharedReplace` other).
- 다시 보기: `differ`·`norepo` 커밋은 부를 때마다 같은 판정을 다시 한다. 세고 알리는 것은 그 상태로 **처음 들 때만**이다(다시 봐도 그대로면 세지도 warn하지도 않는다). 그래서 이 꼴 전 판이 `differ`로 남긴 묶음 커밋은 다음 부름에 묶음 노트로 바뀌고, 남의 노트가 지워지거나 repo 줄이 생기면 그때 붙는다. 표는 상태나 본 레인이 바뀔 때만 고친다(`at` = 바꾼 때). `--dry-run`은 이런 커밋을 「다시 볼 것(<상태>)」으로 보인다.
  - 다시 봐도 남은 `differ`가 몇 개인지는 끝 줄에 없다(알림을 되풀이하지 않으려고) — `hc-history notes --dry-run | grep -c '다시 볼 것(differ)'`로 센다.
- 맞추기: 부름 처음에 올리기가 남은(`noted`) 노트가 이 기계 `hc-local`에 아직 있는지 본다. `hc-local`은 받기가 덮지 못하니 사라지는 것은 참조가 통째로 지워진 장면뿐이다 — 사람의 `update-ref -d`·노트 지우기, 그리고 노트 받기 와일드카드 설정과 함께 쓴 `git fetch --prune`(또는 `fetch.prune=true`)도 원격에 없는 `hc-local`·`hc-remote`를 지운다(감사 atpfmy1 L-8). 사라졌으면 「사라져 다시」 warn과 함께 줄을 지워 같은 부름에 다시 붙이고, 원격과 새로 합쳐 올린다(`TestNotesLostBeforePush` — 노트 하나·참조 통째 둘 다). 사라짐은 `git notes show`의 종료 1(노트 없음)뿐이다 — 그 밖의 git 실패(저장소 없음·잠금·손상, 종료 128 등)는 「노트를 못 봄」 한 줄만 찍고 줄을 지우지 않은 채 다음 부름에 다시 맞춘다(2026-12-12 ht-audit-fix-1212).
- 올리기: 노트를 붙였거나 올리기가 남은 저장소마다 `git push -q origin refs/notes/hc-local:refs/notes/hc`. 붙이기 전에 받았으니 보통 빨리 감기다.
  - 거절되면(받은 뒤 다른 쪽이 끼어들어 올림) 다시 받아 위와 같이 `-s theirs`로 합친 뒤 한 번 더 올린다. 다른 커밋의 노트면 두 쪽이 다 남고, 같은 커밋의 다른 노트면 원격 쪽을 남기고 warn(`TestNotesRacePush`·`TestNotesRemoteAhead`).
  - 그래도 실패하면 운영 기록(ops.tsv)에 warn 한 줄을 남기고 종료 0 — 다음 부름에 다시 올린다.
  - 올리기에 성공하면 `git ls-remote origin refs/notes/hc`가 이 기계 `hc-local`과 같은 값이고 그 노트가 `hc-local`에 있을 때만 `noted`를 `pushed`로 적는다. 원격이 그새 움직였으면 `noted`로 두고 다음 부름이 다시 합쳐 올린다.
  - pre-push 관문(`hc-lane guard`)은 `refs/heads/<기본>`만 막아 노트 올리기는 지나간다(관문은 그대로).
- 건드리는 참조는 이 기계 저장소의 `refs/notes/hc-local`·`refs/notes/hc-remote`, 커밋 받기의 원격 추적 참조, origin의 `refs/notes/hc`뿐이다 — main·레인 가지·태그는 그대로(모든 notes 시험이 원격 참조 전부를 앞뒤로 견준다).
- `--dry-run`: `붙일 것 <sha> <레인> <프로젝트> → <저장소>`(맞추기로 다시 붙일 것도 같은 길로)·`올릴 것 <프로젝트> → <저장소>`·`기다림 <sha> <레인> — …` 목록만 낸다(노트·올리기·DB 쓰기 없음).
- 출력 끝 줄: `노트: 붙임 n · 바꿔 붙임 n · 같아서 건너뜀 n · 달라서 남김 n · 커밋 없음 n · 저장소 모름 n · 상태 기다림 n · 붙이기 실패 n · 사라져 다시 n · 올림 n · 올리기 실패 n`.
- 종료: 0 됨(경고가 있어도 — 못 한 것은 다음 부름에) · 1 DB·설정·이 기계 이름을 모름 · 2 인자.
- 부르는 때: `ht-ops-push`의 30분 바퀴에서 `hc-history ingest`·`hc-history ingest --state` 뒤(그 한 줄은 지휘가 넣는다). 상태 쌓기가 notes보다 먼저 돌아야 착지가 「상태 기다림」에 머물지 않는다.

## 어디까지 붙였나 — 표 `notes`

| 칸 | 뜻 |
|---|---|
| `full` | 커밋 전체 sha(PRIMARY KEY) — 한 커밋에 한 줄(레인이 여럿이어도). `norepo`만 사건이 적은 sha(전체 sha를 모른다) |
| `project` | 프로젝트(저장소 칸으로 찾은 것 포함, 모르면 빈 값) |
| `state` | `noted`(이 기계 `hc-local`에 노트 있음, 올리기 남음) · `pushed`(원격 `refs/notes/hc`에 담긴 것을 확인함) · `differ`(남의 다른 노트가 있어 덮지 않음 — 조용히 다시 봄) · `norepo`(이 기계 저장소를 모름 — 조용히 다시 봄) |
| `at` | 바꾼 때(유닉스 초) |
| `lanes` | 그 판정이 본 레인(쉼표로 잇고 레인 이름 차례) — `noted`·`pushed` 커밋에 여기 없는 착지가 생기면 다시 본다 |

- `lanes` 칸 전 판의 표는 부를 때 칸을 더한다(`--dry-run`은 더하지 않고 다 다시 볼 것으로 본다). 그 판의 줄은 `lanes`가 비어 한 번씩 다시 보고 — 레인 하나 노트는 「같아서 건너뜀」 — 레인을 적는다(`TestNotesLegacyTable`).

- 커밋을 못 찾았거나 붙이기가 실패한 착지는 줄이 없어 다음 부름에 다시 본다.
- 다시 불러도 같은 노트를 두 번 붙이지 않고, 올릴 것이 없으면 push도 0번이다(`TestNotesAttachPush`).

## 노트 글

`git interpret-trailers`가 읽는 `열쇠: 값` 줄 아홉이다. 모르는 칸은 빼지 않고 `unknown`으로 적는다(값은 한 줄로 — 줄바꿈·겹 공백은 빈칸 하나).

```
Lane: <레인>
Coord: <주인 지휘>
Worked-on: <작업 기계> <모델>/<추론>          (모델·추론은 실행 기록 runs의 그 레인 「작업」 줄)
Audit: <차수> <판정> 높음 <n> 중간 <n> 낮음 <n>  (감사가 없으면 none)
Merged-by: <병합기 기계>
Verified-on: <기계> (추측|직접)               (미리 검증이면 검증 기계, 직접 검증이면 병합기 기계)
Bounced: <수>[ <까닭 | 까닭 …>]
PR: #<번호>[ #<번호> …]
Landed: <착지 시각 UTC — 2006-01-02T15:04:05Z>
```

- 칸의 출처는 [표 꼴](schema.md) 「보기 provenance」 그대로다.
- **한 커밋에 여러 레인이 착지하면**(병합기 묶음·문서 접기 커밋 `docs(prd): A·B·C 문서 v… (herdr-land 자동)` 등) 노트 하나에 레인마다 위 아홉 줄을 **레인 이름 차례로 빈 줄 없이** 잇는다. 각 묶음은 `Lane:` 줄로 시작한다.
  - 빈 줄로 가르지 않는 까닭: `git interpret-trailers --parse`는 마지막 문단만 꼬리말로 읽는다 — 이어 쓰면 열쇠가 되풀이될 뿐 모든 줄을 읽는다(`TestNotesSharedCommit` — 레인 셋이면 스물일곱 줄).
  - 레인이 하나인 커밋의 노트는 이 꼴 전 판과 바이트까지 같다(이미 올린 노트가 「같아서 건너뜀」).
  - 읽을 때: `git notes --ref=hc show <sha> | git interpret-trailers --parse`의 `Lane:` 줄마다 새 레인이다(`hc-history who <sha>`는 노트가 아니라 DB `provenance`를 읽어 레인마다 한 덩이를 보인다).
- 노트는 붙일 때의 DB로 만들고 뒤에 고쳐 쓰지 않는다(바꿔 붙이는 것은 이 꼴 전 판의 한 레인 노트를 묶음으로 바꿀 때뿐 — 위 「붙이기」). 감사·프로젝트는 위 「상태 기다림」으로 착지 뒤 판을 기다리지만, 병합기 일지가 그 바퀴에 아직 안 쌓였으면 병합 칸은 `unknown`으로 남는다.
- 백필한 옛 착지 가운데 감사 기록이 처음부터 없던 것은 `Audit: none`으로 붙는다(그때 기록이 없던 것 그대로).

## 보기

```
git log --notes=hc                      # 커밋 아래에 노트가 함께 보인다
git notes --ref=hc show <sha>           # 커밋 하나의 노트
git notes --ref=hc show <sha> | git interpret-trailers --parse   # 열쇠: 값 줄만
```

- 보는 쪽은 받은 `refs/notes/hc`를 본다. 노트를 쓰는 기계에서 아직 안 올린 것까지 보려면 `git log --notes=hc-local`이다.

받는 쪽 저장소는 한 번 원격 노트를 받아 오게 설정해야 한다(기계 설정은 지휘 몫):

```
git config --add remote.origin.fetch '+refs/notes/*:refs/notes/*'
git fetch origin
```

- 와일드카드로 받는다(감사 atpfkde M-1): `+refs/notes/hc:refs/notes/hc`처럼 이름을 박은 refspec은 원격에 `refs/notes/hc`가 아직 없으면(첫 바퀴 전·착지 없는 저장소) `git fetch origin`·`git pull`을 통째로 실패시킨다(`fatal: couldn't find remote ref refs/notes/hc`). 그러면 설정된 받기를 따르는 hc-lane 착지·제출·판정 받기도 그 저장소에서 막힌다. 와일드카드는 원격에 노트가 없어도 지나간다(`TestNotesDocFetchConfig`).
- 노트를 쓰는 기계의 저장소에 이 설정이 있어도 `notes`는 노트를 잃지 않는다 — 노트는 원격에 없는 `refs/notes/hc-local`에 있어 이 받기가 덮지 못한다(위 「참조 둘」, `TestNotesFetchBeforePush`·`TestNotesFetchKeepsNotes`). 그 저장소의 `refs/notes/hc`는 받은 원격 사본일 뿐이다.
