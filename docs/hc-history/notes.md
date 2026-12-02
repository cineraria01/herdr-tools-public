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

- 대상: 보기 `provenance`의 착지 가운데 표 `notes`에 아직 없는 것(착지 sha와 `notes.full`을 앞자리로 맞춘다 — 직접 착지 사건은 sha 8자만 남는다).
- 붙이는 곳: 그 프로젝트의 **이 기계** 저장소 폴더 — 대기열 설정 `hc-fill.tsv`의 `repo <프로젝트> <기계> <경로>` 줄(`internal/toolcfg` `RepoLine`, hc-fill `repoOf`와 같은 규칙).
  - 이 기계 이름은 hc-lane과 같은 길이다(`toolcfg.Here`: 설정 `local` 줄이 `hc machine ls`의 원격이 아니면 그 이름, 아니면 `HC_LANE_MACHINE`·Tailscale 이름).
  - 이 기계 repo 줄이 없거나 프로젝트를 모르는 착지는 「저장소 모름」으로 세고 다음 부름에 다시 본다.
- 상태 기다림: 프로젝트·감사는 `ingest --state`(상태 표)로, 착지는 `ingest`(로그)로 따로 들어온다. 마지막 상태 쌓기(대기열 `seen`의 가장 큰 값)가 착지 시각보다 앞이면 감사 전 판일 수 있어 그 착지는 「상태 기다림」으로 세고 다음 부름에 본다(감사 전 판으로 `Audit: none`을 박지 않게 — 감사 atpfj2p M-2, `TestNotesWaitState`).
  - 기다림에는 끝이 없으니, 기다리는 착지가 있는데 마지막 상태 쌓기가 한 시간(30분 바퀴 둘)보다 오래면 warn 한 줄(「상태 표를 n분째 안 쌓았다」, 대기열 표가 비었으면 「상태 표를 쌓은 적 없다」)을 남긴다(감사 atpfkde L-5·atpflc3 L-7).
- 커밋이 그 저장소에 없으면 저장소마다 한 번 `git fetch -q --no-tags --refmap= origin '+refs/heads/*:refs/remotes/origin/*'` 뒤 다시 찾는다(가지만 받는다). 그래도 없으면 「커밋 없음」 — 다음 부름에 다시.
- 쓰기 전에 받는다(감사 atpfmy1 M-1): 붙일 착지가 있는 저장소마다 붙이기 전에 `git fetch -q --no-tags --refmap= origin +refs/notes/hc:refs/notes/hc-remote`로 원격 노트를 받아 `hc-local`에 합친다(원격에 노트 참조가 없으면 건너뜀, `hc-local`이 없으면 원격 값으로 시작). 그래서 원격에만 있는 다른 노트(다른 기계·옛 DB가 올린 것)도 붙이기 전에 보인다.
  - 받기에 실패하면 출력 한 줄만 남기고 그대로 붙인다 — 올리기가 다시 받아 합치고, 거기서도 실패하면 올리기 실패 warn 한 줄이다.
- 합치기 = `git notes --ref=hc-local merge -s theirs hc-remote`: 같은 커밋에 두 쪽이 서로 다른 노트를 가지면 원격(공유 기록) 쪽을 남긴다 — 지시문 「다르면 덮지 않는다」. 한쪽에만 있거나 한쪽만 바꾼 노트는 그대로 든다. `cat_sort_uniq`는 두 노트를 줄 단위로 정렬해 한 노트로 섞어 올렸다(꼬리말이 두 줄씩·차례가 꼬임 — 그래서 쓰지 않는다).
  - 이 기계 노트가 원격 쪽으로 바뀐 커밋은 「원격 쪽을 남김」 warn 한 줄씩, 올리기가 남았던 줄은 `differ`로 적는다.
- 붙이기: `git notes --ref=hc-local add -m <글> <전체 sha>`.
  - 합친 뒤 `hc-local`에 이미 노트가 있으면 내용이 같을 때 건너뛰고(올리기는 한다), 다르면 덮지도 섞지도 않고 「달라서 남김」 + warn 한 줄 — 그 커밋은 다시 보지 않는다(`TestNotesRemoteDiffer` — 받기 설정 없음·와일드카드 받기 설정 둘 다, 원격 노트 그대로).
- 맞추기: 부름 처음에 올리기가 남은(`noted`) 노트가 이 기계 `hc-local`에 아직 있는지 본다. `hc-local`은 받기가 덮지 못하니 사라지는 것은 참조가 통째로 지워진 장면뿐이다 — 사람의 `update-ref -d`·노트 지우기, 그리고 노트 받기 와일드카드 설정과 함께 쓴 `git fetch --prune`(또는 `fetch.prune=true`)도 원격에 없는 `hc-local`·`hc-remote`를 지운다(감사 atpfmy1 L-8). 사라졌으면 「사라져 다시」 warn과 함께 줄을 지워 같은 부름에 다시 붙이고, 원격과 새로 합쳐 올린다(`TestNotesLostBeforePush` — 노트 하나·참조 통째 둘 다).
- 올리기: 노트를 붙였거나 올리기가 남은 저장소마다 `git push -q origin refs/notes/hc-local:refs/notes/hc`. 붙이기 전에 받았으니 보통 빨리 감기다.
  - 거절되면(받은 뒤 다른 쪽이 끼어들어 올림) 다시 받아 위와 같이 `-s theirs`로 합친 뒤 한 번 더 올린다. 다른 커밋의 노트면 두 쪽이 다 남고, 같은 커밋의 다른 노트면 원격 쪽을 남기고 warn(`TestNotesRacePush`·`TestNotesRemoteAhead`).
  - 그래도 실패하면 운영 기록(ops.tsv)에 warn 한 줄을 남기고 종료 0 — 다음 부름에 다시 올린다.
  - 올리기에 성공하면 `git ls-remote origin refs/notes/hc`가 이 기계 `hc-local`과 같은 값이고 그 노트가 `hc-local`에 있을 때만 `noted`를 `pushed`로 적는다. 원격이 그새 움직였으면 `noted`로 두고 다음 부름이 다시 합쳐 올린다.
  - pre-push 관문(`hc-lane guard`)은 `refs/heads/<기본>`만 막아 노트 올리기는 지나간다(관문은 그대로).
- 건드리는 참조는 이 기계 저장소의 `refs/notes/hc-local`·`refs/notes/hc-remote`, 커밋 받기의 원격 추적 참조, origin의 `refs/notes/hc`뿐이다 — main·레인 가지·태그는 그대로(모든 notes 시험이 원격 참조 전부를 앞뒤로 견준다).
- `--dry-run`: `붙일 것 <sha> <레인> <프로젝트> → <저장소>`(맞추기로 다시 붙일 것도 같은 길로)·`올릴 것 <프로젝트> → <저장소>`·`기다림 <sha> <레인> — …` 목록만 낸다(노트·올리기·DB 쓰기 없음).
- 출력 끝 줄: `노트: 붙임 n · 같아서 건너뜀 n · 달라서 남김 n · 커밋 없음 n · 저장소 모름 n · 상태 기다림 n · 붙이기 실패 n · 사라져 다시 n · 올림 n · 올리기 실패 n`.
- 종료: 0 됨(경고가 있어도 — 못 한 것은 다음 부름에) · 1 DB·설정·이 기계 이름을 모름 · 2 인자.
- 부르는 때: `ht-ops-push`의 30분 바퀴에서 `hc-history ingest`·`hc-history ingest --state` 뒤(그 한 줄은 지휘가 넣는다). 상태 쌓기가 notes보다 먼저 돌아야 착지가 「상태 기다림」에 머물지 않는다.

## 어디까지 붙였나 — 표 `notes`

| 칸 | 뜻 |
|---|---|
| `full` | 커밋 전체 sha(PRIMARY KEY) |
| `project` | 프로젝트 |
| `state` | `noted`(이 기계 `hc-local`에 노트 있음, 올리기 남음) · `pushed`(원격 `refs/notes/hc`에 담긴 것을 확인함) · `differ`(다른 노트가 이미 있어 덮지 않음) |
| `at` | 바꾼 때(유닉스 초) |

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
- 노트는 붙일 때의 DB로 만들고 뒤에 고쳐 쓰지 않는다. 감사·프로젝트는 위 「상태 기다림」으로 착지 뒤 판을 기다리지만, 병합기 일지가 그 바퀴에 아직 안 쌓였으면 병합 칸은 `unknown`으로 남는다.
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
