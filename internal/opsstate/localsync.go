package opsstate

// 로컬 메인 폴더 경보(ht-cross-model-bus 4절, docs/hc-fill/round.md 「이 기계 메인 폴더 맞추기」): 제어 기계 메인 폴더에 원격에 없는 로컬 커밋이 남았는데
// 자동 출고 레인을 넣지 못했을 때(추적 파일 미커밋 변경·백업 push 실패·같은 출고 레인이 이미 끝남), 또는 원격보다 뒤처졌는데 오래된 추적 파일 미커밋
// 변경 때문에 앞당기지 못할 때 — hc-fill localsync가 바퀴마다 적는다

import "fmt"

// LocalAhead: 경보 하나 — 프로젝트·메인 폴더·원격 미반영 커밋 수·까닭. Dirty>0이면 추적 파일 미커밋 변경 Dirty개로 Behind커밋 뒤처져 못 앞당긴 경보다
type LocalAhead struct {
	Project, Dir string
	N            int
	Why          string
	Behind       int
	Dirty        int
}

// localItems: 경보마다 손댈 것 하나(열쇠 local-ahead:<프로젝트>). 커밋을 버리거나 변경을 치우는 명령은 내지 않는다 — 사람이 정한다
func localItems(ls []LocalAhead) []Item {
	var o []Item
	for _, l := range ls {
		it := Item{Key: "local-ahead:" + l.Project, Kind: "local-ahead", What: fmt.Sprintf("로컬 미출고 커밋 %d개: %s", l.N, l.Project),
			Evidence: l.Dir + " — " + l.Why, Cost: "메인 폴더의 커밋이 원격에 안 들어가 다른 기계·병합기가 모르고, 폴더가 원격과 갈라진 채 남는다",
			Next: []string{"git -C " + l.Dir + " log --oneline @{upstream}..HEAD"}, Sure: SureHuman}
		if l.Dirty > 0 {
			it.What = fmt.Sprintf("메인 폴더 미커밋 변경 %d개로 %d커밋 뒤처짐: %s", l.Dirty, l.Behind, l.Project)
			it.Cost = "메인 폴더가 원격보다 뒤처져 그 폴더의 코드·문서가 옛 판이고, 자동 맞추기가 바퀴마다 건너뛴다"
			it.Next = []string{"git -C " + l.Dir + " status --short"}
		}
		o = append(o, it)
	}
	return o
}
