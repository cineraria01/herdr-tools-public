package main

// 착지 실행 기계 선점(m.lp)의 수명(결함 e2c4e51e, 2026-12-09 ht-group-lead-hardening D-2.4): 한 바퀴 안에서 landFirst가 채우고 그 바퀴의
// landExec가 꺼내 쓴다. 착지 없는 바퀴 뒤에 남지 않게 landFirst는 시작에 비우고, landExec는 어느 길(가벼운 착지 포함)로 가든 lpTake로 꺼낸다.
// 실제 흐름에서는 이미 막혀 있었다(감사 L17): specDecide(specrun.go)가 d8955d27(2026-11-30)부터 바퀴마다 landOff{}로 선점을 비우고 착지(landGo)는
// 늘 m.spec() 뒤다 — 이 수명 규칙은 그 순서에 기대지 않는 방어다(옛 코드에서 실패하는 것은 landFirst를 따로 부르는 단위 시험뿐)

// lpTake: 이 바퀴의 선점을 꺼내고 비운다(없으면 set 거짓 — landExec가 그때 고른다)
func (m *M) lpTake() landChoice {
	lp := m.lp
	m.lp = landChoice{}
	return lp
}
