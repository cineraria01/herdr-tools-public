package main

// hc-fill machine — 기계 줄 보기와 실행 중 조정(자리·멈춤 손잡이). 고르기는 loadsteer.go(줄 수 예산으로 2026-11-26 나눔)

import (
	"fmt"
	"strings"
	"time"
)

// machine [<기계> (--seats <n>|- | --tier <n>|- | --pause | --out | --resume | --pinned-only | --all-lanes) [--for <분>] [--why <글>] [--force]]
// — 인자 없으면 기계 줄. 본체는 machineAct(machineact.go — 웹 화면도 그것만 부른다)
func machineCmd(args []string) {
	if len(args) == 1 && args[0] == "--json" {
		machineJSON()
		exit(0)
	}
	if len(args) > 0 && args[0] == "--rename" { // 기계 이름 바꾸기(rename.go)
		machineRename(args[1:])
	}
	args, dryM := takeDry(args)
	if len(args) == 0 {
		for _, l := range machineLines(true) {
			fmt.Println(l)
		}
		exit(0)
	}
	m := args[0]
	if strings.HasPrefix(m, "-") {
		usage()
	}
	r := machReq{M: m, Dry: dryM}
	for i := 1; i < len(args); i++ {
		a := args[i]
		switch {
		case (a == "--seats" || a == "--tier") && i+1 < len(args) && r.Act == "":
			r.Act, r.Val = a[2:], args[i+1]
			i++
		case (a == "--pause" || a == "--resume" || a == "--out" || a == "--pinned-only" || a == "--all-lanes") && r.Act == "":
			r.Act = a[2:]
		case (a == "--why" || a == "--for") && i+1 < len(args):
			if a == "--why" {
				r.Why = args[i+1]
			} else {
				r.For = args[i+1]
			}
			i++
		case a == "--force":
			r.Force = true
		default:
			usage()
		}
	}
	if r.Act == "" {
		usage()
	}
	if err := machineAct(r, time.Now()); err != nil {
		die("%v", err)
	}
	exit(0)
}
