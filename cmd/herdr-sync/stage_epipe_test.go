package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestUntarDrainsTrailingPadding: 보내는 쪽 tar가 끝 표식 뒤에 10KB 꼬리 패딩을 늦게 내더라도 untarCmd가 끝까지 비워 EPIPE(보냄 1·받음 0)를 막는다(TestContractE 간헐 실패 수정).
// 잘린(깨진) 묶음은 여전히 실패(받음 != 0)로 끝난다.
func TestUntarDrainsTrailingPadding(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "a.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 유효한 tar 뒤에 0.2초 뒤 32KB 패딩을 이어 쓰는 생산자 — 옛 tar -xf -만 쓰면 tar가 먼저 종료해 생산자가 EPIPE(종료 1+)를 맞는다
	prod := exec.Command("sh", "-c", `tar -cf - -C "$1" a.txt && sleep 0.2 && dd if=/dev/zero bs=1024 count=32 2>/dev/null`, "sh", src)
	p, c := pipeline(nil, prod, untarCmd(dst), nil)
	if p != 0 || c != 0 {
		t.Fatalf("꼬리 패딩 드레인 실패: 보냄 %d · 받음 %d", p, c)
	}
	got, err := os.ReadFile(filepath.Join(dst, "a.txt"))
	if err != nil || string(got) != "hello\n" {
		t.Fatalf("풀린 파일: %q %v", got, err)
	}
	// 깨진 묶음은 실패해야
	bad := exec.Command("sh", "-c", `printf 'not-a-tar-archive'`)
	if _, rc := pipeline(nil, bad, untarCmd(t.TempDir()), nil); rc == 0 {
		t.Fatal("깨진 묶음인데 받음이 0")
	}
}
