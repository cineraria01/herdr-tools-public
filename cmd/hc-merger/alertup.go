package main

// alertup.go: 병합기가 낸 막힘의 풀림 짝(ht-alert-sources, 2026-11-28) — 그 상태가 끝날 때 같은 이름(merger)·같은 열쇠 + :up 중간을
// 한 번 적는다. 지휘 watch의 한 문(hc-lane gate.go opsKeyDone)이 그 막힘을 풀림으로, 이 사건을 소식으로 본다.
// 같은 까닭 쉼의 짝은 defer.go deferNote, 풀이 감사 통과는 resolve.go

import (
	"fmt"
	"hash/crc32"
	"os"
	"slices"
	"strings"
	"time"
)

// stopFile: 병합기 멈춤 막힘의 열쇠를 다시 돈 상주가 읽을 표식(상태 폴더, 클론마다)
func stopFile(top string) string { return gEvdir + "/merger-stop." + ckey(top) }

// stopNote: 병합기 멈춤 막힘(열쇠 hc-merger-stop:<초>)을 적고 표식에 그 열쇠를 한 줄 덧붙인다 — 풀림을 내기 전에 또 멈춰도 앞 멈춤의
// 열쇠를 덮지 않는다(2026-12-12 ht-audit-fix-1212 M6). 클론을 모르면(?) 표식 없이 사건만
func stopNote(top, msg string) {
	key := fmt.Sprintf("hc-merger-stop:%d", time.Now().Unix())
	if reportBlockedKey(msg, key) && top != "?" {
		f, err := os.OpenFile(stopFile(top), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o666)
		if err == nil {
			_, err = f.WriteString(key + "\n")
			if cerr := f.Close(); err == nil {
				err = cerr
			}
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "hc-lane merger: 멈춤 표식을 쓰지 못했다(다시 돌 때 풀림을 못 냄): %v\n", err)
		}
	}
}

// stopUp: 앞서 멈춤을 알린 클론의 병합기가 다시 돎 — 표식의 열쇠마다 같은 열쇠 + :up 한 번. 모두 적으면 표식을 지우고, 못 적은 열쇠만
// 남겨 다음 바퀴에(같은 열쇠는 report가 한 번만 적는다)
func stopUp(top string) {
	var keys, left []string
	for _, k := range strings.Fields(readS(stopFile(top))) {
		if strings.HasPrefix(k, "hc-merger-stop:") && !slices.Contains(keys, k) {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return
	}
	for _, k := range keys {
		if !reportKey("중간", "병합기 다시 돎 — 앞서 알린 멈춤이 풀림 (클론 "+top+")", k+":up") {
			left = append(left, k)
		}
	}
	if len(left) == 0 {
		removeQuiet(stopFile(top))
		return
	}
	if len(left) < len(keys) {
		if err := writeVia(stopFile(top), strings.Join(left, "\n")+"\n"); err != nil {
			fmt.Fprintf(os.Stderr, "hc-lane merger: 멈춤 표식을 줄이지 못했다(다음 바퀴에 풀림을 또 적는다 — 열쇠가 겹침을 막는다): %v\n", err)
		}
	}
}

// startKey: 시작 단계 n번 모름 막힘의 열쇠(이 상주 실행·그 단계마다 하나 — 풀림은 + :up)
func startKey(what string) string {
	return fmt.Sprintf("hc-merger-start:%08x:%d", crc32.ChecksumIEEE([]byte(what)), os.Getpid())
}

// startDone: 시작 단계가 됨 — 모름 막힘을 냈던 단계면(n이 deferAlarm 이상) 같은 열쇠 + :up 한 번(못 적어도 경고만 — 상주 시작을 막지 않는다)
func startDone(what string, n int) {
	if n >= deferAlarm {
		reportKey("중간", fmt.Sprintf("병합기 시작 단계 %s 됨 — %d번 이어 모름이 풀림", what, n), startKey(what)+":up")
	}
}
