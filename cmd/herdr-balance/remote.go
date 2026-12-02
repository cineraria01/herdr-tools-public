package main

// 붙일 수 없는 worker 거르기(ht-balance-remote-add, 2026-12-02 — 다른 기계 터미널이 <탭>.pending.json에 남아 --watch가 2초마다
// 포커스를 옮기며 되붙였고 Herdr는 매번 거절했다). 판정은 이 파일 한 곳: 입구(--add)와 되붙이기 전(balance)이 같이 쓴다.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"herdr-tools/internal/hcjson"
)

// errForeign: --add에 다른 기계 터미널 — 종료 2(main)
var errForeign = errors.New("다른 기계 터미널은 그 기계 공간에 보인다 — 붙이지 않음")

// machineOf: 탭 id·터미널 주소의 기계 — 「기계/…」의 앞부분(Herdr 원격 공간 꼴, watch의 원격 탭 판정과 같다), 이 기계면 ""
func machineOf(addr string) string {
	if i := strings.Index(addr, "/"); i >= 0 {
		return addr[:i]
	}
	return ""
}

// foreign: ws 가운데 here(지휘가 있는 탭 id·지휘 주소) 어느 기계와도 다른 터미널. Herdr는 칸을 제 기계 공간에만 둔다(「A terminal's
// pane must stay on its own machine.」). 둘 중 하나라도 같으면 붙여 본다 — hc-fill은 이 기계 이름을 붙인 지휘 주소(「c/t1」)로도
// 부르고, 탭 id와 터미널 주소의 머리가 늘 같은지는 실측하지 못했다(틀려 Herdr가 거절하면 watch의 reattachTries가 멈춘다)
func foreign(ws []string, here ...string) []string {
	var out []string
	for _, w := range ws {
		same := false
		for _, h := range here {
			same = same || machineOf(w) == machineOf(h)
		}
		if !same {
			out = append(out, w)
		}
	}
	return out
}

// toolPath: PATH에 없으면 ~/.local/bin(launchd PATH에는 없을 수 있다 — remotePrefixes와 같은 까닭)
func toolPath(name string) string {
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	return filepath.Join(home(), ".local/bin", name)
}

// gone: hc get이 확인한 없음·끝남이면 그 까닭. 못 부르거나 답을 모르면 "" — 붙여 본다(지면 pending에 남아 다음 회차)
func gone(ctx context.Context, w string) string {
	o, e, rc, err := runLim(ctx, 10*time.Second, toolPath("hc"), "get", w, "--json")
	if err != nil {
		return ""
	}
	t, ok, err := hcjson.ParseGet([]byte(hcjson.GetOut(o, e, rc)), rc, w)
	switch {
	case err != nil:
		return ""
	case !ok:
		return "없는 터미널(hc get)"
	case t.State == "finished":
		return "끝난 터미널(hc get)"
	}
	return ""
}

// attachable: 다시 해도 붙일 수 없는 worker(다른 기계, 화면에 없고 hc get이 없음·끝남이라 한 것)를 빼고 한 줄씩 남긴다.
// 화면에 보이는 터미널은 살아 있다 — hc는 화면 밖(떼인 채·--add)만 묻는다. 이렇게 걸러 pane.focus 전에 판정한다
func attachable(ctx context.Context, tabID, main string, ws, shown []string) []string {
	var out []string
	for _, w := range ws {
		why := ""
		if len(foreign([]string{w}, tabID, main)) > 0 {
			why = "다른 기계 터미널은 그 기계 공간에 보인다"
		} else if !contains(shown, w) {
			why = gone(ctx, w)
		}
		if why == "" {
			out = append(out, w)
			continue
		}
		fmt.Fprintf(os.Stderr, "herdr-balance: %s 빼고 맞춤 — %s\n", w, why)
	}
	return out
}
