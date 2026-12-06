package main

// watch 빠른 깨우기·주기 조정(2026-12-06): add·edit·report 뒤 wake 파일을 건드리면 watch가 다음 주기까지 60초를 기다리지 않고 곧바로 돈다.

import (
	"os"
	"strconv"
	"time"

	"herdr-tools/internal/knob"
)

func wakeFile() string { return DATA + "/wake" }

// wakeTouch: 대기열 변경 뒤 watch를 깨운다(실패는 무시 — 다음 주기에 돈다)
func wakeTouch() {
	if dry || DATA == "" {
		return
	}
	_ = os.MkdirAll(DATA, 0o755)
	_ = writeAtomic(wakeFile(), strconv.FormatInt(time.Now().UnixNano(), 10)+"\n")
}

// watchSec <CLI 초>: 상주 watch 부모가 바퀴마다 live 손잡이·설정 파일에서 watch_every를 다시 읽는다(없으면 CLI --every 초)
func watchSec(cliSec int) int {
	if es, err := knob.Load(knob.Path(HOME)); err == nil {
		if e, ok := es["watch_every"]; ok && e.Live(time.Now()) && isDigits(e.Value) {
			if n := atoi10(e.Value); n >= 5 {
				return n
			}
		}
	}
	if cf := knob.LoadConf(knob.ConfPath(), nil); cf != nil {
		if e, ok := cf["watch_every"]; ok && isDigits(e.Value) {
			if n := atoi10(e.Value); n >= 5 {
				return n
			}
		}
	}
	if text, ok := readFile(CONF); ok {
		for _, l := range lines(text) {
			if f := fields(l); len(f) == 2 && f[0] == "watch_every" && isDigits(f[1]) {
				if n := atoi10(f[1]); n >= 5 {
					return n
				}
			}
		}
	}
	return cliSec
}

// watchSleep <쉴 시간> <바퀴 시작 시각> <최소 쉼>: d 동안 쉬되, 최소 쉼이 지난 뒤 wake 파일이 바퀴 시작보다 새로우면 곧바로 깬다
func watchSleep(d time.Duration, roundStart time.Time, minRest time.Duration) {
	if d <= 0 {
		return
	}
	if d <= time.Second {
		time.Sleep(d)
		return
	}
	deadline := time.Now().Add(d)
	minAt := time.Now().Add(minRest)
	if minAt.After(deadline) {
		minAt = deadline
	}
	wf := wakeFile()
	for {
		now := time.Now()
		if !now.Before(deadline) {
			return
		}
		if !now.Before(minAt) {
			if fi, err := os.Stat(wf); err == nil && fi.ModTime().After(roundStart) {
				return
			}
		}
		step := time.Second
		if rem := time.Until(deadline); rem < step {
			step = rem
		}
		time.Sleep(step)
	}
}
