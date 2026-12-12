package main

// NAS 단계 B 받은 사본 만료(nas.go에서 뗌 — 쓸기 바퀴마다 그 자리에서, docs/hc-sweep/nas-lifecycle.md)

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// nasShareName: 손잡이 nas_share가 한 칸 폴더 이름인가 — B가 지우는 뿌리 ~/.cache/<값>과 NAS 쪽 <값>/…이 그 폴더 안에 머문다.
// 빈 값·「.」·「..」·「/」나 「\」가 든 값(절대 경로 포함)은 아니다: 「..」이면 B의 뿌리가 $HOME, 「.」이면 ~/.cache 전체가 되어
// 오래된 파일을 lsof 확인 없이 지웠다(P2, 2026-12-12 ht-audit-fix-1212)
func nasShareName(s string) bool {
	return s != "" && s != "." && s != ".." && !strings.ContainsAny(s, `/\`)
}

// shareBad: nas_share가 있는데 한 칸 이름이 아니면 참 — 화면 한 줄과 NAS 실패 연속(sweep.nas_fail_alert번째에 hc-nas-fail 한 번)으로 알린다.
// 참이면 부른 쪽은 B(사본 만료)도 A·C도 하지 않는다
func (c *nasCtx) shareBad() bool {
	if c.share == "" || nasShareName(c.share) {
		return false
	}
	why := "손잡이 nas_share 값 " + strconv.Quote(c.share) + "이 한 칸 폴더 이름이 아님(빈 값·.·..·/·\\ 안 됨)"
	fmt.Println("NAS 단계 건너뜀(사본 만료·보관 모두):", why)
	c.streak(true, why)
	return true
}

// expireCopies: ~/.cache/<공유 폴더> 아래 mtime이 nas_copy_days일 넘은 파일과(그 뒤) 오래된 빈 폴더를 지운다 — 쓰는 쪽이 쓸 때 touch 한다.
// 공유 폴더가 한 칸 이름이 아니면 아무것도 안 지운다(nasShareName)
func (c *nasCtx) expireCopies() {
	if !nasShareName(c.share) {
		return
	}
	root := filepath.Join(c.home, ".cache", c.share)
	if st, err := os.Lstat(root); err != nil || !st.IsDir() {
		return
	}
	cutoff := c.now.Add(-time.Duration(c.copyDays) * 24 * time.Hour)
	var dirs []string
	n, nd, freed := 0, 0, int64(0)
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == root {
			return nil
		}
		st, err := os.Lstat(p)
		if d.IsDir() { // 폴더 나이는 안의 파일을 지우기 전(지금) 본다 — 지우면 폴더 mtime이 새로워진다
			if err == nil && !st.ModTime().After(cutoff) {
				dirs = append(dirs, p)
			}
			return nil
		}
		if err != nil || st.ModTime().After(cutoff) {
			return nil
		}
		if c.dry {
			fmt.Println("NAS 사본 (지울 것):", p)
		} else if os.Remove(p) != nil {
			return nil
		}
		n, freed = n+1, freed+blocks(st)
		return nil
	})
	for i := len(dirs) - 1; i >= 0 && !c.dry; i-- { // 깊은 것부터 — 빈 폴더만 지워진다(os.Remove)
		if os.Remove(dirs[i]) == nil {
			nd++
		}
	}
	if n+nd > 0 && !c.dry {
		msg := fmt.Sprintf("파일 %d개 %.2fGB · 빈 폴더 %d개", n, float64(freed)/gb, nd)
		fmt.Println("NAS 사본 만료:", msg)
		record("nas-copy:"+root, "-", fmt.Sprintf("NAS 받은 사본 만료(%d일 넘음)", c.copyDays), root, "-", msg)
	}
}
