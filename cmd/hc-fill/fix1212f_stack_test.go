package main

import (
	"fmt"
	"os"
	"testing"
	"time"
)

// I3: 쌓기 사슬 위 조상이 병합 줄에 없으면 옛 판은 「들었다」로 보고 사슬을 끊었다 — 반송·거둠으로 대기열에 대기로 돌아온 조상도 착지로 셈해
// 깊이(stack_depth = 아직 안 든 조상 수)를 덜 세고, 병합기가 곧 주차할 앞 레인 위에 쌓았다. 대기열에 대기로 남은 조상은 착지가 아니다
func TestFixFStackAncestorBack(t *testing.T) {
	s := skSetup(t, true)
	z := s.commit(s.base, "Z: 맨 앞", 1, "z")
	a := s.commit(z, "A: 가운데", 2, "a")
	s.submit("merge-queue", "A", a, z, " verdict=a1 patch="+s.patch(z, a)+" stack=Z@"+z, s.st+1)
	s.row("Z", "-", "wait", mBounced.val()) // 반송돼 병합 줄에서 빠지고 대기열이 다시 띄울 차례
	s.row("A", "Z", "up", "stacked")
	s.row("C", "A", "wait", "-")
	if s.pick("C") {
		t.Fatalf("반송된 조상 Z를 착지로 보고 A 위에 쌓음: %q", STACK)
	}
	// 조상이 대기열에 없으면(들었거나 지휘가 뺌) 지금 그대로 사슬 끝 — A 위로 쌓는다
	s.q = s.q[1:]
	s.row("Y", "-", "up", "-") // 줄 수만 맞춤(Z 없음)
	if !s.pick("C") || STACK != "A@"+a {
		t.Fatalf("조상이 대기열에 없으면 쌓아야: %q", STACK)
	}
}

// 감사 atpxhk7 낮음: 반송 뒤 같은 이름으로 다시 띄워진(up) 조상도 들지 않았다 — 그 줄의 반송(다시 맞춤 장부)이 열려 있으면 쌓지 않는다.
// 반송이 닫혔거나(착지) 장부에 없으면 지금처럼(병합 줄에 없음 = 들었다)
func TestFixFStackAncestorRelaunch(t *testing.T) {
	s := skSetup(t, true)
	z := s.commit(s.base, "Z: 맨 앞", 1, "z")
	a := s.commit(z, "A: 가운데", 2, "a")
	s.submit("merge-queue", "A", a, z, " verdict=a1 patch="+s.patch(z, a)+" stack=Z@"+z, s.st+1)
	s.row("Z", "-", "up", "-") // 반송 뒤 다시 띄워져 고치는 중
	s.row("A", "Z", "up", "stacked")
	s.row("C", "A", "wait", "-")
	n := fmt.Sprintf("%d-Z", s.st+3)
	at := time.Unix(s.st+3, 0).UTC().Format("2006-01-02T15:04:05Z")
	led := "#since\t2000-01-01T00:00:00Z\n" + n + "\tZ\tmain\t옴\tmg/t1\t" + at + "\n" + n + "\tZ\tmain\t다시 띄움\tZ\t" + at + "\n"
	if err := os.WriteFile(DATA+"/reland.tsv", []byte(led), 0o644); err != nil {
		t.Fatal(err)
	}
	if s.pick("C") {
		t.Fatalf("반송이 열린 채 다시 띄워진 조상 Z를 착지로 보고 A 위에 쌓음: %q", STACK)
	}
	// 그 반송이 닫힘 착지면 들었다 — 쌓는다
	if err := os.WriteFile(DATA+"/reland.tsv", []byte(led+n+"\tZ\tmain\t끝\tabc\t"+at+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !s.pick("C") || STACK != "A@"+a {
		t.Fatalf("조상 반송이 착지로 닫혔으면 쌓아야: %q", STACK)
	}
}
