package findings

import (
	"errors"
	"strings"
	"testing"
)

const fence = "```"

func TestParse(t *testing.T) {
	text := "# 감사\n판정: **높음 0 · 중간 1 · 낮음 1**\n\n" + fence + "hc-findings\n중간\t./cmd/x/y.go:120\t제목 하나\n\n낮음\t-\t제목 둘\r\n" + fence + "\n"
	fs, err := Parse(text)
	if err != nil || len(fs) != 2 {
		t.Fatalf("Parse: %v %+v", err, fs)
	}
	if fs[0].Sev != "중간" || fs[0].File() != "cmd/x/y.go" || fs[0].Title != "제목 하나" || fs[1].File() != "" || fs[1].Title != "제목 둘" {
		t.Errorf("줄: %+v", fs)
	}
	if c := Count(fs); c != (Counts{0, 1, 1}) || c.String() != "높음 0·중간 1·낮음 1" {
		t.Errorf("Count: %v", c)
	}
	if c, ok := ReportVerdict(text); !ok || c != (Counts{0, 1, 1}) {
		t.Errorf("ReportVerdict: %v %v", c, ok)
	}
	if err := Check(text, Counts{0, 1, 1}); err != nil {
		t.Errorf("맞는 수: %v", err)
	}
	if err := Check(text, Counts{0, 2, 1}); err == nil || !strings.Contains(err.Error(), "높음 0·중간 1·낮음 1(2줄)") {
		t.Errorf("다른 수: %v", err)
	}
}

// 마지막 울타리만 본다(앞 안내 예시는 무시), 빈 울타리는 지적 0
func TestParseLastAndEmpty(t *testing.T) {
	text := fence + "hc-findings\n높음\ta.go:1\t예시\n" + fence + "\n본문\n" + fence + "hc-findings\n" + fence + "\n"
	fs, err := Parse(text)
	if err != nil || len(fs) != 0 {
		t.Fatalf("빈 울타리: %v %+v", err, fs)
	}
	if err := Check(text, Counts{}); err != nil {
		t.Errorf("빈 울타리 0·0·0: %v", err)
	}
}

// 감사 atprtzs L15: 보고서 전체가 CRLF여도 울타리·줄·판정 줄을 읽는다(「울타리 없음」으로 거절하지 않는다)
func TestParseCRLF(t *testing.T) {
	text := strings.ReplaceAll("# 감사\n## 판정 요약\n**높음 0 · 중간 1 · 낮음 0**\n\n"+fence+"hc-findings\n중간\ta.go:1\t제목\n"+fence+"\n", "\n", "\r\n")
	fs, err := Parse(text)
	if err != nil || len(fs) != 1 || fs[0].Title != "제목" || fs[0].File() != "a.go" {
		t.Fatalf("CRLF 보고서: %v %+v", err, fs)
	}
	if c, ok := ReportVerdict(text); !ok || c != (Counts{0, 1, 0}) {
		t.Errorf("CRLF 판정 줄: %v %v", c, ok)
	}
	if err := Check(text, Counts{0, 1, 0}); err != nil {
		t.Errorf("CRLF Check: %v", err)
	}
}

func TestParseErrors(t *testing.T) {
	if _, err := Parse("# 감사\n판정 없음\n"); !errors.Is(err, ErrNoBlock) {
		t.Errorf("울타리 없음: %v", err)
	}
	if _, err := Parse(fence + "hc-findings\n낮음\t-\t제목\n"); !errors.Is(err, ErrUnclosed) {
		t.Errorf("안 닫힘: %v", err)
	}
	_, err := Parse(fence + "hc-findings\n낮음\t-\t제목\n낮음 a.go:1 탭이 아님\n" + fence + "\n")
	var le *LineError
	if !errors.As(err, &le) || le.N != 2 || !strings.Contains(err.Error(), "2번째 줄이 탭 3칸 꼴") {
		t.Errorf("꼴이 아닌 줄: %v", err)
	}
	if _, err := Parse(fence + "hc-findings\n심각\ta.go\t제목\n" + fence); err == nil {
		t.Error("모르는 등급을 받았다")
	}
}

func TestMsgVerdict(t *testing.T) {
	if c, ok := MsgVerdict("감사 완료 atp1-abc 높음 1·중간 0·낮음 3"); !ok || c != (Counts{1, 0, 3}) {
		t.Errorf("hc-fill 꼴: %v %v", c, ok)
	}
	for _, m := range []string{"감사 완료", "높음 1 · 중간 0 · 낮음 3", "진행 중", "높음 99999999999999999999·중간 0·낮음 0"} {
		if _, ok := MsgVerdict(m); ok {
			t.Errorf("판정 수가 아닌 글을 읽었다: %q", m)
		}
	}
}
