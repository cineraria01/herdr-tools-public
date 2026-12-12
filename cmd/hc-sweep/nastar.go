package main

// NAS 단계 A의 한 후보를 묶기 전·지우기 전 확인(nas.go archiveOne이 부른다 — 줄 수 예산으로 따로, 2026-12-12 ht-audit-fix-1212):
// 남은 공간(P4)과 묶은 뒤 폴더가 바뀌었나(P3)

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"herdr-tools/internal/opsstate"
)

// nasTarRoom: 묶는 임시 자리(dir)를 쓰면 줄어드는 디스크마다 (남은 바이트, 전체 바이트) — sys_*.go diskRooms(WSL은 가상 디스크와
// 바탕 C: 둘). 시험이 바꾼다
var nasTarRoom = diskRooms

// roomOK: 남은 free·전체 total인 디스크에 need바이트를 써도 되나 — 쓴 뒤에도 ① 쓴 만큼은 남고 ② 위험 등급(opsstate.SSDLevel LvCrit — 디스크
// 쓸기·상황판과 같은 문턱 web_ssd_crit_*)으로 새로 떨어지지 않을 때. 이미 위험이면 위험 안에서 ①만(감사 1차 낮음 — 여유 몫 없이 0 가까이까지
// 썼다). 주의로 떨어지는 것은 막지 않는다 — 올린 뒤 원본을 지워 곧 돌아오고, 주의 문턱 바로 위 기계가 날마다 보관을 못 하게 되지 않게
func roomOK(free, total float64, need int64, th opsstate.AttnTh) bool {
	after := free - float64(need)
	if after < float64(need) {
		return false
	}
	return opsstate.SSDLevel(int64(after), int64(total), th) != opsstate.LvCrit || opsstate.SSDLevel(int64(free), int64(total), th) == opsstate.LvCrit
}

// qaTarBound: src를 writeQATar로 묶을 때 쓸 바이트의 위 어림 — 항목마다 머리 512와 긴 이름 머리(PAX: 머리 512 + 이름 몫 512 단위),
// 일반 파일은 내용(512 단위 올림)과 .files.sha256 한 줄, 끝 1024와 .tar.sha256 한 줄
func qaTarBound(src string) (int64, error) {
	up := func(n int64) int64 { return (n + 511) / 512 * 512 }
	b := int64(1024 + 512)
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		b += 512 + 512 + up(int64(len(p))+64)
		if info.Mode().IsRegular() {
			b += up(info.Size()) + int64(len(p)) + 67
		}
		return nil
	})
	return b, err
}

// sameNameErr: NAS에 같은 이름 tar가 다른 체크섬으로 있을 때의 까닭 — 이 폴더를 앞 실행이 그 자리로 묶어 올렸다고 안내 줄(.qa/NAS-ARCHIVE.tsv
// 원래경로·NAS경로)이 말하면 「묶어 올린 뒤 폴더가 바뀜」(qaSame이 로컬을 남긴 꼴 — 감사 1차 낮음: 옛 글은 까닭을 「체크섬이 다름」으로만 냈다).
// NAS 사본은 덮지 않는다(바뀌기 전 내용의 유일한 사본일 수 있다) — 사람이 NAS 사본과 등록부 줄을 치우면 다음 실행이 새로 묶는다
func (c *nasCtx) sameNameErr(q qaCand, rel, tarName string) error {
	if b, err := os.ReadFile(filepath.Join(q.qa, "NAS-ARCHIVE.tsv")); err == nil {
		for _, l := range strings.Split(string(b), "\n") {
			if f := strings.Split(l, "\t"); len(f) >= 2 && f[0] == q.dir && f[1] == rel+"/"+tarName {
				return fmt.Errorf("앞 실행이 %s/%s로 묶어 올린 뒤 폴더가 바뀜(새·고친 파일은 그 tar에 없음) — NAS 사본은 그대로, 로컬도 안 지움. "+
					"새로 묶으려면 사람이 NAS 사본과 등록부 줄을 치운다", rel, tarName)
			}
		}
	}
	return fmt.Errorf("NAS에 같은 이름 %s/%s가 있는데 체크섬이 다름", rel, tarName)
}

// qaRoom: 묶기 전 — 남은 공간이 그 후보의 tar 어림보다 적거나 모르면 localErr(그 후보만 건너뜀, 로컬·NAS 그대로). SSD 낮음의 강제 보관이
// tar 전체를 로컬에 먼저 써 디스크를 채웠다(P4). 되면 묶기 전 폴더 모습(qaStamp — 지우기 직전 qaSame이 견준다)
func qaRoom(src, tmp string, th opsstate.AttnTh) (string, error) {
	need, err := qaTarBound(src)
	if err != nil {
		return "", &localErr{fmt.Errorf("크기를 못 셈 %s: %w", src, err)}
	}
	rooms, err := nasTarRoom(tmp)
	if err != nil || len(rooms) == 0 {
		return "", &localErr{fmt.Errorf("남은 공간을 모름 — 묶지 않음 %s: %v", src, err)}
	}
	for _, d := range rooms {
		if !roomOK(d[0], d[1], need, th) {
			return "", &localErr{fmt.Errorf("남은 공간 %.2fGB(전체 %.0fGB)에 묶을 크기 %.2fGB — 쓰면 쓴 만큼도 안 남거나 SSD 등급이 나빠져 묶지 않음 %s",
				d[0]/gb, d[1]/gb, float64(need)/gb, src)}
		}
	}
	before, err := qaStamp(src)
	if err != nil {
		return "", &localErr{fmt.Errorf("폴더를 못 읽음 %s: %w", src, err)}
	}
	return before, nil
}

// qaStamp: 폴더 모습(항목마다 상대 경로·종류·크기·바뀐 시각) — 묶기 전과 지우기 직전이 같아야 tar가 그 폴더 전부다(P3)
func qaStamp(src string) (string, error) {
	var ls []string
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		ls = append(ls, strings.Join([]string{rel, info.Mode().String(), strconv.FormatInt(info.Size(), 10), strconv.FormatInt(info.ModTime().UnixNano(), 10)}, "\t"))
		return nil
	})
	sort.Strings(ls)
	return strings.Join(ls, "\n"), err
}

// qaSame: 지우기 직전 — 폴더가 묶기 전 모습(before)과 같은가. 다르거나 못 읽으면 localErr(로컬을 안 지움 — 묶은 뒤 들어온 파일은 tar에 없다)
func qaSame(src, before string) error {
	now, err := qaStamp(src)
	if err != nil {
		return &localErr{fmt.Errorf("올리고 대조했으나 폴더를 다시 못 읽음 — 로컬 안 지움 %s: %w", src, err)}
	}
	if now != before {
		return &localErr{fmt.Errorf("묶은 뒤 폴더가 바뀜(새 파일·고친 파일은 tar에 없음) — NAS 사본은 두고 로컬 안 지움 %s", src)}
	}
	return nil
}
