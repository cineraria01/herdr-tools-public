package main

import "testing"

// I2: 닫힌 반송 뒤의 열린 줄(보냄·다시 띄움 — 경합·옛 판 줄)은 상태를 바꾸지 않는데, 옛 판은 닫힘 검사 전에 What·Arg·LastAt를 그 줄로 덮어
// stFix가 닫힌 반송을 「반송 고치는 중」으로 보였다. 닫힌 뒤 무시하는 줄은 What·Arg·LastAt도 바꾸지 않는다(닫힘 줄은 마지막 것이 까닭 — 그대로)
func TestFixFBounceClosedKeeps(t *testing.T) {
	for _, late := range []string{"보냄", "다시 띄움", "기다림", "주인", "다시 냄"} {
		rows := []Row{
			splitRow("9-a\ta\tmain\t보냄\tm/t1\t2026-01-01T00:00:00Z"),
			splitRow("9-a\ta\tmain\t끝\tabc\t2026-01-01T01:00:00Z"),
			splitRow("9-a\ta\tmain\t" + late + "\tm/t2\t2026-01-01T02:00:00Z"),
		}
		bs := bnLedger(rows)
		if len(bs) != 1 {
			t.Fatalf("반송 하나여야: %+v", bs)
		}
		b := bs[0]
		if b.St != bsClosed || b.What != "끝" || b.Arg != "abc" || b.LastAt != "2026-01-01T01:00:00Z" {
			t.Fatalf("닫힌 뒤 %s 줄이 덮음: 상태 %s · What %q · Arg %q · LastAt %q", late, b.St, b.What, b.Arg, b.LastAt)
		}
	}
	// 닫힘 줄 둘 — 마지막 것이 까닭(그대로)
	b := bnLedger([]Row{
		splitRow("9-a\ta\tmain\t상한\t-\t2026-01-01T00:00:00Z"),
		splitRow("9-a\ta\tmain\t끝\tdef\t2026-01-01T03:00:00Z"),
	})[0]
	if b.What != "끝" || b.Close != bcLand || b.LastAt != "2026-01-01T03:00:00Z" {
		t.Fatalf("닫힘 뒤 닫힘 줄: %+v", b)
	}
}
