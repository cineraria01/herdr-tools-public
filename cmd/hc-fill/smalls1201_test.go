package main

// ht-smalls-1201 2: 꺼진 기계에서 이미 착지·정리된 옛 줄이 「모름(연결 안 됨)」으로 보였다(2026-11-30 19:4x, hyeongsu-wsl 꺼짐 — 그때는 줄의
// 끝 칸 전). 끝 칸(rowend.go, 12-01 ht-row-end-state)이 생긴 뒤에는 연결과 상관없이 끝이어야 한다 — 그 레인은 착지 뒤 정리됨을 마지막으로
// 보고했다(TestRowEndOldQueue의 xland 줄은 마지막 보고가 착지인 꼴만 본다). 판정(rowEndJudge)과 단계 글(stStep — status·ls 한 곳)을 함께 본다

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestSmallsDisconnectedLandedCleaned(t *testing.T) {
	setData(t)
	now := time.Now().Truncate(time.Second)
	add := now.Add(-20 * time.Hour)
	since := add.Truncate(time.Minute).Unix()
	r := reRow("ht-linux-verify", "up", "x", "x/t31", fmt.Sprintf("r%d-1-1", since), add)
	f := reFacts()
	f.Live = func(string, string) string { return "?연결 안 됨" }
	f.Pos = func(Row) int { return 0 }
	cleaned := Row{"ht-linux-verify", "정리됨", "-", "19:40", "정리", "-", "old", r.F(qRID), itoa(now.Unix() - 3600)}

	// ① 착지 사건이 있고 마지막 보고는 정리됨 — 착지
	f.Land["ht-linux-verify"] = endLand{now.Unix() - 4000, "abcdef1234"}
	f.Last["ht-linux-verify"] = cleaned
	e, ok := rowEndJudge(r, f)
	if !ok || e.Kind != endLanded || e.Ref != "abcdef12" {
		t.Fatalf("꺼진 기계·착지 사건·정리됨: %+v %v", e, ok)
	}
	// ② 사건 파일을 갈아 착지 사건이 없고 정리됨만 — 끝남(병합기 줄에 없음)
	f.Land = map[string]endLand{}
	if e2, ok := rowEndJudge(r, f); !ok || e2.Kind != endCleaned {
		t.Errorf("꺼진 기계·정리됨만: %+v %v", e2, ok)
	}

	// 단계 글: 끝 칸이 연결보다 앞선다(status·ls가 같은 stViews → stStage)
	w := rowEndSet(r, e)
	got, _ := rowEnd(w)
	st, kind := stStep(stIn{State: "up", Live: "?연결 안 됨", End: got, Lane: "ht-linux-verify", Last: cleaned})
	if kind != kDone || !strings.HasPrefix(st, "착지 abcdef12 ") || strings.Contains(st, "모름") {
		t.Errorf("꺼진 기계의 끝난 줄 단계: %q %s", st, kind)
	}
}
