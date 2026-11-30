package main

// 운영 일지(opsjournal.go, 2026-11-24 ops-journal): 배포 한 번에 일지 한 줄(배포 기록 deploy.tsv 한 줄과 짝 — 기계마다 줄을 더 적지
// 않는다), --why는 왜 칸으로, --check는 적지 않음, 되돌리는 명령은 앞 성공 배포 판으로 --at. --auto on|off는 바뀐 때만 한 줄.

import (
	"encoding/json"
	"strings"
	"testing"

	ct "herdr-tools/internal/clitest"
	"herdr-tools/internal/journal"
)

func TestContractJournal(t *testing.T) {
	s := newSX(t)
	jf := s.MAC + "/.local/state/herdr-tools/journal.jsonl"
	t.Setenv(journal.Env, jf) // 시험 바이너리는 일지를 /dev/null로 돌려 자식에 물려준다 — 이 시험만 파일로
	s.synced()
	read := func() []journal.Entry {
		var es []journal.Entry
		for _, l := range ct.Lines(ct.Read(jf)) {
			var e journal.Entry
			if err := json.Unmarshal([]byte(l), &e); err != nil {
				t.Fatalf("깨진 일지 줄 %q: %v", l, err)
			}
			es = append(es, e)
		}
		return es
	}
	n0, d0 := len(read()), logRows(s.T)
	s.ok("준비의 배포마다 일지 한 줄(배포 기록과 같은 수)", n0 == d0 && n0 > 0)

	land := func(subj string) string { // 범용 저장소 판만 바꾼다(레인 착지 흉내)
		ct.Append(s.t, s.T+"/repo/journal-note.txt", subj+"\n")
		s.git(s.T+"/repo", "add", "journal-note.txt")
		s.git(s.T+"/repo", "commit", "-qm", subj)
		s.gitLand(s.T+"/repo", "push", "-q", "origin", "main")
		return ct.Git(s.T+"/repo", "rev-parse", "HEAD")[:12]
	}
	c0 := ct.Git(s.T+"/repo", "rev-parse", "HEAD")[:12]
	c := land("ln-journal")
	s.run("--why", "새 판 시험")
	es := read()
	conf := ct.Git(s.T+"/conf", "rev-parse", "HEAD")[:12]
	s.ok("배포: 종료 0, 일지·배포 기록 한 줄씩", s.r.RC == 0 && len(es) == n0+1 && logRows(s.T) == d0+1)
	e := es[len(es)-1]
	s.ok("배포 줄: 도구·조치·대상·왜·결과·되돌리기(앞 성공 배포의 범용 판)·상태", e.Tool == "herdr-sync" && e.Action == "배포" && e.Target == "모든 기계" &&
		e.Why == "새 판 시험" && e.Result == "됨" && e.Undo == "herdr-sync --at "+c0 && e.By != "" &&
		strings.HasPrefix(e.State, "판 "+c+" · 맥=") && strings.Contains(e.State, "w1=") && strings.HasSuffix(e.State, "(자세히 herdr-sync --log)"))
	s.ok("배포 줄: 되풀이를 가르는 값은 (범용 판, 개인 판) 짝(ht-smalls-1130)", e.Same == c+" "+conf)

	s.run("--check")
	s.ok("--check는 일지에 적지 않음", len(read()) == n0+1)

	s.run("w1")
	es = read()
	s.ok("같은 짝을 다시 깖: 되돌릴 것 없음 -", len(es) == n0+2 && es[len(es)-1].Target == "w1" && es[len(es)-1].Undo == "-" && es[len(es)-1].Same == e.Same)
	land("ln-journal-2")
	s.run("w1")
	es = read()
	s.ok("고른 기계: 대상·되돌리기에 그 기계", len(es) == n0+3 && es[len(es)-1].Undo == "herdr-sync --at "+c+" w1")
	n0++ // 아래 --auto 줄 수는 배포 한 줄을 더 센다

	s.run("--auto", "on", "--why", "밤사이 착지 따라")
	s.run("--auto", "on")
	s.run("--auto")
	es = read()
	a := es[len(es)-1]
	s.ok("--auto on: 바뀐 때만 한 줄, 되돌리기는 off", s.r.RC == 0 && len(es) == n0+3 && a.Action == "auto on" && a.Why == "밤사이 착지 따라" &&
		a.Undo == "herdr-sync --auto off")
	s.run("--auto", "off")
	s.ok("--auto off: 한 줄", len(read()) == n0+4 && read()[n0+3].Action == "auto off")
}
