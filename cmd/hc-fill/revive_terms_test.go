package main

import "testing"

func TestReviveShellRestoresTermsWhenNotClosed(t *testing.T) {
	sh := `{"argv":["/bin/zsh","-l"],"cwd":"/w","name":"zsh","pid":40170}`
	k := rvFx(t)
	k.shell(sh)
	// 거절(가지 다름)이면 빈 셸을 닫지 않았으니 전역 TERMS에도 남아 있어야 한다
	k.git(k.wt, "checkout", "-q", "-b", "other")
	if rc, _ := reviveRow("w1", "명령"); rc != rvNo {
		t.Fatalf("rc = %d, want rvNo", rc)
	}
	if !lalive("m/w1", "w1") {
		t.Fatalf("거절 뒤에도 빈 셸 m/w1 이 TERMS에 남아 있어야 한다: %+v", TERMS)
	}
	// dry-run도 빈 셸을 닫지 않았으니 전역 TERMS에 남아 있어야 한다
	k.git(k.wt, "checkout", "-q", "w1")
	dry, P = true, "[dry-run] "
	rc, _ := reviveRow("w1", "명령")
	dry, P = false, ""
	if rc != rvDone {
		t.Fatalf("dry-run rc = %d, want rvDone", rc)
	}
	if !lalive("m/w1", "w1") {
		t.Fatalf("dry-run 뒤에도 빈 셸 m/w1 이 TERMS에 남아 있어야 한다: %+v", TERMS)
	}
}
