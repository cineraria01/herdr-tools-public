package main

import (
	"os"
	"strings"
	"testing"
	"time"
)

// M6: 다시 돈 상주가 풀림을 내기 전에 또 멈추면(시작 중 die·풀림 쓰기 실패 뒤 멈춤) 표식이 앞 멈춤의 열쇠를 덮지 않는다 — 다시 돌 때
// 두 멈춤 모두 같은 열쇠 + :up 한 번씩
func TestFixMStopUpKeepsEarlierStop(t *testing.T) {
	_, failf, log := upFx(t)
	top := t.TempDir()
	stopNote(top, "병합기 멈춤: 첫째 (클론 x)")
	time.Sleep(1100 * time.Millisecond) // 열쇠는 초 단위
	os.WriteFile(failf, nil, 0o666)     // 다시 돎 풀림을 못 적은 채
	stopUp(top)
	os.Remove(failf)
	stopNote(top, "병합기 멈춤: 둘째 (클론 x)") // 또 멈춤
	stopUp(top)
	stopUp(top)
	b := readS2(log)
	ks := upKeys(b)
	if len(ks) != 4 || strings.Count(b, "report|막힘|") != 2 || strings.Count(b, "report|중간|") != 2 {
		t.Fatalf("멈춤 둘·풀림 둘: %q", ks)
	}
	ups := map[string]bool{ks[2]: true, ks[3]: true}
	if !ups[ks[0]+":up"] || !ups[ks[1]+":up"] {
		t.Fatalf("두 멈춤 모두 풀림: %q", ks)
	}
	if _, err := os.Stat(stopFile(top)); err == nil {
		t.Fatal("모두 풀면 표식을 지운다")
	}
}
