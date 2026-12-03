package main

import (
	"os"
	"strings"
	"testing"
)

// hc-fill replyTick(inbMerge)이 병합기 착지 뒤 done/<이름>.md 끝에 「착지 …」 줄을 붙여도
// 앞 줄의 「결과: 고침 <sha>」를 읽어 「레인」 상태를 유지해야 한다(거짓 「결정 필요」·막힘 알림 금지).
func TestDispatchResultWithMergerLandingLine(t *testing.T) {
	r := newDRig(t)
	sigs := []string{"m1", "m2", "m3", "m4"}
	for _, s := range sigs {
		r.add(man(s))
	}
	r.through(allNew)
	name := map[string]string{}
	for _, s := range sigs {
		_, name[s] = r.status(s)
	}
	done := func(s, body string) { writeFile(t, r.inbox+"/done/"+name[s]+".md", body) }
	done("m1", "# 보고\n\n결과: 고침 fedcba98\n착지 0123456789ab (병합기 mg, 제출 ID box-20261203T010203-1)\n")
	done("m2", "# 보고\n\n결과: 고침 11223344\n착지 — 반송(refs/merge-failed/1700000000-x) 뒤 착지 x\n")
	done("m3", "# 보고\n\n결과: 고침 55667788\n결과: 실패 병합기 막힘 — 검증 실패\n")
	done("m4", "# 보고\n\n본문만 있음\n착지 0123456789ab (병합기 mg, 제출 ID box-20261203T010203-2)\n")
	r.run()
	want := map[string]string{"m1": "레인", "m2": "레인", "m3": "결정 필요", "m4": "결정 필요"}
	for s, w := range want {
		if st, _ := r.status(s); st != w {
			t.Errorf("%s: 상태 %s (바람 %s)", s, st, w)
		}
	}
	if len(r.lane()) != 2 {
		t.Errorf("막힘 알림은 실패·꼴 틀림 둘뿐이어야: %v", r.lane())
	}
}

// 분류 레인이 끝남(laneGone)을 확인한 직후 결과 파일을 다시 읽다가 일시 오류(err != nil)가 나면
// 「결과 없이 레인이 끝남」으로 결정 필요에 보내지 않고 다음 부름에 다시 읽어야 한다.
func TestTriageReadErrorAfterLaneGoneRetries(t *testing.T) {
	r := newDRig(t)
	r.add(man("re1"))
	r.run()
	open := r.triOpen()
	if len(open) != 1 {
		t.Fatalf("분류 하나: %v", open)
	}
	var triName string
	for n := range open {
		triName = n
	}
	triPath := os.Getenv("HOME") + "/" + triRel(triName)
	oldGone := laneGone
	laneGone = func(string) bool {
		// 첫 read(없음) 뒤 laneGone 시점에 경로를 폴더로 만들어 두 번째 read가 오류(EISDIR)를 내게 함
		if err := os.MkdirAll(triPath, 0o755); err != nil {
			t.Fatal(err)
		}
		return true
	}
	t.Cleanup(func() { laneGone = oldGone })

	out := r.run()
	if st, _ := r.status("re1"); st != "분류" {
		t.Fatalf("일시 읽기 오류는 분류 그대로여야 한다: 상태 %s\n%s", st, out)
	}
	if len(r.lane()) != 0 {
		t.Fatalf("일시 읽기 오류에 막힘 알림이 나갔다: %v", r.lane())
	}
	if !strings.Contains(out, "다음에 다시") {
		t.Fatalf("재시도 안내 없음:\n%s", out)
	}
}
