package main

// 운영 일지(2026-11-24 ops-journal, docs/ops/journal.md): 배포·되돌림 한 번에 한 줄, 스스로 배포 켜고 끄기에 한 줄.
// 기계마다의 결과는 배포 기록(deploy.tsv, --log)이 정본이고 일지에는 그 요약만 — 두 번 적지 않는다(배포 기록 줄과 짝).
// 일지를 못 써도 배포는 그대로다(한 줄 알림). 제어 기계가 따로면 그 기계 일지에 적는다(jot — hc-fill journal이 읽는 곳).

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"herdr-tools/internal/journal"
)

// journalBy: 배포 기록의 부른 곳과 같은 값(「-」이면 사람)
func journalBy() string {
	if b := deployBy(); b != "-" {
		return b
	}
	return "사람"
}

// deploySame: 배포의 정체(되풀이를 가르는 값) — 범용 판과 개인 판의 짝. 범용 판만이면 개인 설정만 바뀐 배포가 「같은 조치 N번째」였다
func deploySame(c12, conf string) string { return c12 + " " + conf }

// deployUndo <이번 줄 붙이기 전 배포 기록> <범용 판> <개인 판> <고른 기계>: 마지막 성공 배포와 견줘 바뀐 쪽을 되돌리는 한 줄. --at은 도구
// 바이너리만 깔아(docs/herdr-sync/deploy.md 「되돌리기」) 개인 판은 git으로 되돌린 뒤 보통 배포 — 둘 다 바뀌었으면 보통 배포가 범용 판을
// 다시 까니 그 뒤에 --at. 바뀐 게 없거나 모르면 -
func deployUndo(prev []logRow, c12, conf string, picked []string) string {
	m := strings.Join(picked, " ")
	for i := len(prev) - 1; i >= 0; i-- {
		r := prev[i]
		if r.rc != "0" || r.c12 == "?" || r.c12 == "" {
			continue
		}
		at := strings.TrimSpace("herdr-sync --at " + r.c12 + " " + m)
		if conf == "?" || r.conf == "?" || r.conf == "" || r.conf == conf {
			if r.c12 == c12 {
				return "-"
			}
			return at
		}
		re := strings.TrimSpace("개인 저장소를 " + r.conf + "로 되돌린 뒤 herdr-sync " + m)
		if r.c12 == c12 {
			return re
		}
		return re + ", 그다음 " + at
	}
	return "-"
}

// deployJournal: deployEndOnce 끝에서 — prev는 이번 줄을 붙이기 전의 배포 기록(되돌리는 명령은 deployUndo)
func deployJournal(code int, sig bool, c12, conf, res string, prev []logRow) {
	target := "모든 기계"
	if len(deployPicked) > 0 {
		target = strings.Join(deployPicked, " ")
	}
	undo := deployUndo(prev, c12, conf, deployPicked)
	result := "됨"
	if code != 0 {
		result = fmt.Sprintf("실패: 종료 %d", code)
	}
	if sig {
		result = "신호로 멈춤"
	}
	e := journal.Entry{By: journalBy(), Tool: "herdr-sync", Action: deployKind, Target: target, Why: deployWhy, Result: result, Undo: undo,
		State: "판 " + c12 + " · " + res + " (자세히 herdr-sync --log)",
		Same:  deploySame(c12, conf)} // 되풀이 표시는 같은 짝을 다시 깐 때만(ht-alert-sources — 판이 다른 배포 130건 넘게 「N번째」가 붙었다)
	jot(e, sig)
}

// autoJournal: --auto on|off로 바뀐 때만
func autoJournal(on bool, why string) {
	act, undo := "auto off", "herdr-sync --auto on"
	if on {
		act, undo = "auto on", "herdr-sync --auto off"
	}
	jot(journal.Entry{By: journalBy(), Tool: "herdr-sync", Action: act, Target: "스스로 배포", Why: why, Result: "됨", Undo: undo}, false)
}

func autoPubJournal(on bool, why string) {
	act, undo := "auto-publish off", "herdr-sync --auto-publish on"
	if on {
		act, undo = "auto-publish on", "herdr-sync --auto-publish off"
	}
	jot(journal.Entry{By: journalBy(), Tool: "herdr-sync", Action: act, Target: "스스로 배포 공개 단계", Why: why, Result: "됨", Undo: undo}, false)
}

// CTL: 제어 기계가 이 기계가 아니면 그 이름(mustLocal이 ctlOf로 정한다), 아니면 ""
var CTL string

// jotSh: 제어 기계에서 도는 받는 쪽 — hc-fill _jot(표준 입력 JSON 한 줄, 적으면 「적음」). PATH는 클라이언트 넘김과 같은 꼴(control-host.md)
const jotSh = `PATH="$HOME/.local/bin:$PATH" exec hc-fill _jot`

// jot: 일지 한 줄을 hc-fill journal이 읽는 곳에(ht-ctl-smalls — 제어 기계를 넘긴 뒤 배포가 지휘 기계 일지에만 남아 hc-fill journal·상태
// 「최근 조치」에 안 보였다). 제어 기계가 따로면(CTL) 그 기계 hc-fill _jot로 보내 되풀이 알림도 그 일지로 센다. 못 보내면(닿지 않음·옛 판·
// 거절) 이 기계 일지에 적고 그 까닭 한 줄. sig(신호 처리기)는 자식을 띄우지 않으니 이 기계에 붙이기만 — 그 줄은 이 기계에 남는다
func jot(e journal.Entry, sig bool) {
	if sig {
		if err := journal.Append(e); err != nil {
			fmt.Fprintf(os.Stderr, "herdr-sync: 일지를 남기지 못했다(조치는 그대로): %v\n", err)
		}
		return
	}
	if CTL == "" {
		journal.Record(os.Stderr, e)
		return
	}
	if err := jotRemote(CTL, e); err != nil {
		fmt.Fprintf(os.Stderr, "herdr-sync: 제어 기계 %s 일지에 보내지 못해 이 기계 일지에 적는다(hc-fill journal에는 안 보인다): %v\n", CTL, err)
		journal.Record(os.Stderr, e)
	}
}

// jotRemote: 제어 기계 m의 일지에 한 줄. 누가가 이 기계 터미널 주소(tN)면 <이 기계>/tN으로(터미널 ID는 기계마다 따로 — 클라이언트 넘김과 같은 꼴).
// 표준 출력 끝 줄이 「적음」이고 종료 0일 때만 적힌 것으로 읽는다. 받는 쪽 알림(되풀이)은 표준 오류로 그대로
func jotRemote(m string, e journal.Entry) error {
	if !strings.Contains(e.By, "/") && e.By == firstField(os.Getenv("HC_TERMINAL_ID")) {
		e.By = LOCAL + "/" + e.By
	}
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	c := exec.Command("hc", "exec", "-i", "--timeout", "60", "--on", m, "--", "sh", "-c", jotSh)
	var serr bytes.Buffer
	c.Stdin, c.Stderr = bytes.NewReader(append(b, '\n')), &serr
	out, rc := output(c)
	ls := splitLines(out)
	if rc != 0 || len(ls) == 0 || ls[len(ls)-1] != "적음" {
		why := strings.TrimSpace(serr.String())
		if i := strings.IndexByte(why, '\n'); i >= 0 {
			why = why[:i]
		}
		return fmt.Errorf("hc exec 종료 %d, 「적음」 없음 — %s", rc, why)
	}
	os.Stderr.Write(serr.Bytes())
	return nil
}

func firstField(s string) string {
	if f := strings.Fields(s); len(f) > 0 {
		return f[0]
	}
	return ""
}
