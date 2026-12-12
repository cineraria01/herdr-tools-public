// peerpend.go: 동료에게 맡긴 일의 기억(2026-12-12 ht-audit-fix-1212 L7) — peer read --wait가 보낸 직후 아직 idle인 동료의 옛 화면을
// 답으로 주던 경쟁을 막는다. hc 문서(hc --skill의 hc wait --children 규칙): 맡긴 일은 「turn이 전달을 지나 오르거나, done·blocked·error를
// 알리거나, 끝날 때까지」 일하는 중으로 치고 「막 뜬 idle은 그 일을 끝내지 않는다」 — 그 판정을 send에도 쓴다. hc wait <t>(한 터미널)는
// 문서상 「it stops working or exits」에 돌아오니 보낸 직후 idle이면 같은 경쟁이 있다.
// 그래서 send·spawn이 맡기는 때의 turn(과 그 터미널 created_ms)을 기억하고, read --wait는 turn이 그보다 오르거나 blocked·error·끝남이
// 될 때까지 기다린다. turn은 hc 스키마 Terminal.turn 「Goes up each time the status leaves `working`」(hc schema) — 맡긴 일을 받아 working이
// 됐다가 떠나면(done·idle·blocked·error) 오르니 「turn이 맡길 때보다 오름」이 곧 그 일의 턴이 끝남이다(감사 1차: 옛 주석은 「턴이 끝날 때
// 오른다」라 적었다 — 결론은 같고 정의를 스키마대로 바로잡음). 한계: 일하는 중인 동료에게 send하면 그 앞 일이 working을 떠날 때도 오른다
package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"herdr-tools/internal/atomic"
	"herdr-tools/internal/hcjson"
)

// peerPend: 맡기기 직전 turn과 그 터미널의 created_ms(0 = 모름 — 견주지 않음)
type peerPend struct {
	Turn, Created int64
}

// peerPendPath: 그 동료 주소에 맡긴 일의 기억 파일
func peerPendPath(addr string) string { return filepath.Join(peerStateDir(), "pending", ckey(addr)) }

// peerPendKey: 기억 열쇠 — hc get 주소, 원격(<기계>/…)으로 물었는데 주소에 기계가 없으면 그 기계를 붙인다
func peerPendKey(target, addr string) string {
	if i := strings.Index(target, "/"); i > 0 && !strings.Contains(addr, "/") {
		return target[:i] + "/" + addr
	}
	return addr
}

// hcTurnOf: hc get의 turn(없거나 숫자가 아니면 거짓)
func hcTurnOf(t hcjson.Terminal) (int64, bool) {
	r, ok := t.Raw["turn"]
	if !ok {
		return 0, false
	}
	n, err := strconv.ParseInt(strings.TrimSpace(string(r)), 10, 64)
	return n, err == nil
}

// peerPendSave: 맡기기 직전 turn을 기억한다. turn을 모르면 기억하지 않는다(그 동료는 옛 동작 — 기다림을 가를 근거가 없다)
func peerPendSave(key string, turn, created int64) error {
	if err := os.MkdirAll(filepath.Dir(peerPendPath(key)), 0o700); err != nil {
		return fmt.Errorf("기다림 기억 폴더를 못 만듦: %w", err)
	}
	return atomic.WriteFileMode(peerPendPath(key), []byte(fmt.Sprintf("%d\t%d\n", turn, created)), 0o600)
}

// peerPendLoad: 기억(없으면 거짓). 깨진 파일은 없음으로(옛 동작) — 지우고 넘어간다
func peerPendLoad(key string) (peerPend, bool, error) {
	b, ok, err := atomic.Read(peerPendPath(key))
	if err != nil || !ok {
		return peerPend{}, false, err
	}
	f := strings.Fields(string(b))
	var p peerPend
	var e1, e2 error
	if len(f) == 2 {
		p.Turn, e1 = strconv.ParseInt(f[0], 10, 64)
		p.Created, e2 = strconv.ParseInt(f[1], 10, 64)
	}
	if len(f) != 2 || e1 != nil || e2 != nil {
		return peerPend{}, false, peerPendDrop(key)
	}
	return p, true, nil
}

// peerPendDrop: 받은 뒤 기억을 지운다
func peerPendDrop(key string) error {
	if err := os.Remove(peerPendPath(key)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("기다림 기억을 못 지움: %w", err)
	}
	return nil
}

// over: 맡긴 일이 끝났나(또는 그 기억이 이 터미널 것이 아니다) — 끝남·다른 터미널(created_ms 다름)·blocked·error(보낼 때는 막혀 있지 않았다 —
// hc send는 blocked면 거절)·turn 모름·turn이 맡기기 직전보다 오름
func (p peerPend) over(t hcjson.Terminal) bool {
	if t.State != "live" || p.Created > 0 && t.Created > 0 && t.Created != p.Created || t.Status == "blocked" || t.Status == "error" {
		return true
	}
	n, ok := hcTurnOf(t)
	return !ok || n > p.Turn
}
