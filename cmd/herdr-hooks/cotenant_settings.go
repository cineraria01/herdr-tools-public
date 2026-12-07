package main

// cotenant-guard — 설정·훅 파일 보호: 상대 경로도 정리해 알아보고, 가드 훅을 지우거나 그것 없는 내용으로 덮어쓰지 못하게(cotenant.go에서 나눔 — 파일 줄 한도)

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// guardHook: 설정·훅 파일에서 지우거나 덮어써 없애지 못하게 지키는 훅 이름
const guardHook = "cotenant-guard"

func guardMsg(p string) string {
	return p + " 은 가드 훅(" + guardHook + ")을 담은 설정·훅 파일이다. 가드 훅을 지우거나 그것 없는 내용으로 통째로 덮어쓰는 일은 사람만 한다. 다른 키는 Edit로 그 부분만 고쳐라."
}

// settingsAbs: 적은 경로를 훅의 cwd 기준 절대 경로로 정리해 설정·훅 파일이면 그 경로, 아니면 "" — 슬래시 없는 상대 경로(hooks.json 등)도
func settingsAbs(p, cwd string) string {
	if p == "" {
		return ""
	}
	if !strings.HasPrefix(p, "/") {
		if cwd == "" {
			cwd, _ = os.Getwd()
		}
		p = cwd + "/" + p
	}
	if p = filepath.Clean(p); settingsPath.MatchString(p) {
		return p
	}
	return ""
}

// guardFile: 설정·훅 파일 p의 지금 내용(없으면 "") — 읽지 못하면 가드가 남는지 모르니 막는다
func (g *cg) guardFile(p string) string {
	b, err := os.ReadFile(p)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		g.block(p + " 을 읽지 못해(" + err.Error() + ") 가드 훅이 남는지 판정할 수 없어 막았다.")
	}
	return string(b)
}
