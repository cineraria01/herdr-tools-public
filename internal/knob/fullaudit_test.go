package knob

import "testing"

// ht-full-audit-fix 9: 원격 참조가 없을 때(Remote{}.With) 설정 파일의 Proj 손잡이 「alert_coord@<프로젝트>」가 사라졌다 — 원격에 이름 그대로
// 실리는 손잡이(remoteLive와 같은 조건)라 설정 파일 값으로도 채워야 한다. 병합기 손잡이의 「이름@프로젝트」는 여전히 뺀다
func TestRemoteWithProjKnob(t *testing.T) {
	c := Conf{
		"alert_coord@app-a":       {Name: "alert_coord@app-a", Value: "w1/t1"},
		"merger_front_wait@app-a": {Name: "merger_front_wait@app-a", Value: "900"},
		"merger_front_wait":       {Name: "merger_front_wait", Value: "600"},
	}
	r := Remote{}.With(c)
	if r["alert_coord@app-a"] != "w1/t1" || r["merger_front_wait"] != "600" {
		t.Fatalf("설정 파일 값이 빠졌다: %v", r)
	}
	if _, ok := r["merger_front_wait@app-a"]; ok {
		t.Fatalf("병합기 프로젝트별 줄은 빼야: %v", r)
	}
	if r := (Remote{"alert_coord@app-a": "w2/t2"}).With(c); r["alert_coord@app-a"] != "w2/t2" {
		t.Fatalf("원격 값이 앞서야: %v", r)
	}
}
