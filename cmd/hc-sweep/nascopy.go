package main

// NAS 단계 B 받은 사본 만료(nas.go에서 뗌 — 쓸기 바퀴마다 그 자리에서, docs/hc-sweep/nas-lifecycle.md)

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// expireCopies: ~/.cache/<공유 폴더> 아래 mtime이 nas_copy_days일 넘은 파일과(그 뒤) 오래된 빈 폴더를 지운다 — 쓰는 쪽이 쓸 때 touch 한다
func (c *nasCtx) expireCopies() {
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
