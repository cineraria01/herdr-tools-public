package main

// 화면 맞춤(Herdr 창의 공간·이름 붙이기)은 주인 지휘가 있는 기계(화면 기계)에서 — launchsteps.go에서 나눔(파일 줄 한도)

import (
	"encoding/json"
	"os"
	"os/exec"
	"strings"

	"herdr-tools/internal/proc"
	"herdr-tools/internal/tri"
)

// spaceFor: herdr-app ls 출력에서 기계 on의 공간 id(「<기계>/」 뺌). 못 찾거나 못 읽으면 lanes
func spaceFor(lsOut, on string) string {
	var v struct {
		Spaces []struct {
			ID      string  `json:"id"`
			Name    *string `json:"name"`
			Machine *string `json:"machine"`
		} `json:"spaces"`
	}
	if json.Unmarshal([]byte(lsOut), &v) == nil {
		for _, s := range v.Spaces {
			if s.Machine != nil && *s.Machine == on && s.Name != nil && *s.Name == on {
				return strings.TrimPrefix(s.ID, on+"/")
			}
		}
	}
	return "lanes"
}

// herdrSpace: 다른 기계 레인의 Herdr 공간 — 화면 기계 창에서(herdr-app ls 실패면 lanes)
func herdrSpace() string {
	ob, err := proc.OutputMax(herdrCmd("ls"), uiLimit())
	if code(err) != 0 {
		return "lanes"
	}
	return spaceFor(string(ob), spaceMach())
}

// scr: 화면 기계 — 주인 지휘(HC_LANE_OWNER, 없으면 HC_LANE_COORD)가 다른 기계(<기계>/<ID>, coordOn)면 그 기계, 아니면 ""(이 기계).
// Herdr 창·herdr-balance는 지휘가 있는 기계에 있다(ht-ctl-coord-paths — 대기열을 제어 기계로 넘긴 뒤 창 없는 기계에서 창을 물었다)
var scr string

func scrOn() string {
	o := os.Getenv("HC_LANE_OWNER")
	if o == "" {
		o = os.Getenv("HC_LANE_COORD")
	}
	if !strings.Contains(o, "/") {
		return ""
	}
	if m, _, st := coordOn(o); st == tri.Yes {
		return m
	}
	return ""
}

// spaceMach: 화면 기계 창에서 이 레인이 보이는 다른 기계 이름 — 화면 기계에서 도는 레인은 ""(지휘 옆 분할은 hc-fill balanceArgs).
// shortcut: 이 기계 레인을 원격 화면에 보일 때 이름은 machineName(HC_LANE_MACHINE, 없으면 hostname) — hc 기계 이름과 다르면 공간이 lanes
func spaceMach() string {
	switch {
	case on != "" && on != scr:
		return on
	case on == "" && scr != "":
		return machineName()
	}
	return ""
}

// herdrCmd: 화면 기계의 herdr-app
func herdrCmd(a ...string) *exec.Cmd {
	if scr == "" {
		return exec.Command("herdr-app", a...)
	}
	return exec.Command("hc", append([]string{"exec", "--on", scr, "--", "zsh", "-lc", `exec herdr-app "$@"`, "herdr-app"}, a...)...)
}
