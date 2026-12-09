package opsstate

// 그룹 레인 안쪽 칸(lane.go LaneGroup — ht-group-lead-hardening B-3): 없으면 json에 칸 없음, 있으면 sub_summary·peers[] 그대로,
// 사람용 레인 줄에는 있을 때만 꼬리표. 지문에는 넣지 않는다

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestLaneGroupJSON(t *testing.T) {
	b, err := json.Marshal(Lane{Name: "w1"})
	if err != nil {
		t.Fatal(err)
	}
	if s := string(b); strings.Contains(s, "sub_summary") || strings.Contains(s, "peers") {
		t.Fatalf("빈 그룹 칸이 json에 나옴: %s", s)
	}
	l := Lane{Name: "w1", LaneGroup: LaneGroup{SubSummary: "배경 하위 에이전트 2개 안 끝남",
		Peers: []LanePeer{{Addr: "box-1/t9", Name: "peer-a", Agent: "codex", Status: "working"}}}}
	if b, err = json.Marshal(l); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"sub_summary":"배경 하위 에이전트 2개 안 끝남"`, `"peers":[{"addr":"box-1/t9","name":"peer-a","agent":"codex","status":"working"}]`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("json에 %s 없음: %s", want, b)
		}
	}
}

func TestLaneGroupHuman(t *testing.T) {
	s := fake()
	base := Fingerprint(s)
	var plain bytes.Buffer
	if err := Human(&plain, s); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(plain.String(), "[하위") || strings.Contains(plain.String(), "[동료") {
		t.Fatalf("그룹 칸이 없는데 꼬리표:\n%s", plain.String())
	}
	s.Lanes[0].LaneGroup = LaneGroup{SubSummary: "배경 작업 1개 도는 중 · 중간: 트랙 A 끝",
		Peers: []LanePeer{{Addr: "t9", Name: "peer-a", Status: "idle"}, {Addr: "t8"}}}
	var b bytes.Buffer
	if err := Human(&b, s); err != nil {
		t.Fatal(err)
	}
	want := "  [하위 배경 작업 1개 도는 중 · 중간: 트랙 A 끝]  [동료 2: peer-a(idle)·t8(모름)]"
	for _, ln := range strings.Split(b.String(), "\n") {
		if strings.HasPrefix(ln, "  "+s.Lanes[0].Name+"  ") {
			if !strings.HasSuffix(ln, want) {
				t.Fatalf("레인 줄 꼬리표 틀림:\n%s", ln)
			}
			if Fingerprint(s) != base {
				t.Fatal("보이기 칸이 지문을 바꿈")
			}
			return
		}
	}
	t.Fatalf("레인 줄 없음:\n%s", b.String())
}
