package trustq

import (
	"strings"
	"testing"
)

// ht-full-audit-fix 9: 작업 화면(로그·시험 파일 내용)에 저장소 믿음 창의 글 조각이 줄 가운데 찍혔다고 Repo(사람 할 일 알림)로 읽지 않는다 —
// 「No, exit」와 「Yes, I trust this folder and its repository」가 선택지 줄(커서 또는 들여쓰기만 앞에)일 때만
func TestRepoNeedsOptionLines(t *testing.T) {
	log := "Accessing workspace 를 보는 중\n" +
		"  t.Log(\"Saying yes trusts that whole repository, including anything\")\n" +
		"  want := \"Yes, I trust this folder and its repository\" // 선택지 글\n" +
		"  > 다음 작업\n"
	if v, _ := Look(log); v == Repo {
		t.Fatalf("글 조각만 찍힌 작업 화면을 저장소 믿음 창으로 읽었다")
	}
	// 대조: 실제 창(선택지 줄)은 그대로 Repo
	if v, _ := Look(RepoScreen); v != Repo {
		t.Fatalf("실제 저장소 믿음 창: %d", v)
	}
	noOpt := strings.Replace(RepoScreen, " ❯ No, exit\n", "", 1)
	if v, _ := Look(noOpt); v == Repo {
		t.Fatalf("「No, exit」 선택지 줄이 없으면 창이 아니다")
	}
}
