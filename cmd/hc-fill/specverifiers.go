package main

// 추측 검증 기계 목록(merger-spec, 2026-11-22): 설정 줄 「merger_verifiers <프로젝트> <기계,…>」와 그 기계의 repo 줄을 원격 표식
// refs/herdr/spec-verifiers(빈 트리 커밋, 메시지 verified.FormatVerifiers, 날짜 0 고정 — 같은 목록이면 같은 SHA)로 올린다. 병합기가 바퀴마다
// 읽어 그 기계들에서 추측 검증을 띄운다(cmd/hc-merger/specrun.go). 줄을 지우면 표식을 지운다(추측 없음 — 지금 동작 그대로).
// 관리한 프로젝트는 ~/.local/share/hc-fill/spec-verifiers.tsv(지울 것을 알게) — 「<프로젝트>\t<원격 표식에 닿은 뺀 기계,…>」.
// 「뺌」(hc-fill machine <기계> --out, 손잡이 pause@<기계> 2 — ht-machine-out) 기계는 목록에서 뺀다: 병합기는 바퀴마다 이 표식을 읽어
// 추측·미리·나눠 검증과 착지 실행(merger_land_on auto·목록 모두 이 목록 안에서만 고름 — cmd/hc-merger/landon.go landChoose)을 고르니
// 다음 바퀴부터 그 기계에 새 병합 검증·착지가 안 간다(이미 도는 것은 그대로). 둘째 칸이 표식에 닿았는지 — 상태 한 장·기계 줄의 「병합기에 아직 안 닿음」

import (
	"sort"
	"strings"
	"time"

	"herdr-tools/internal/knob"
	"herdr-tools/internal/verified"
)

// outPendingWord: 뺌이 병합기 검증 목록 표식에 아직 안 닿음(올리기 전·실패 — 다음 바퀴에 다시)
const outPendingWord = "병합기에 아직 안 닿음"

func specVerifiersTick() {
	sf := DATA + "/spec-verifiers.tsv"
	want, out := map[string][]verified.Verifier{}, map[string][]string{}
	var ps []string
	for _, f := range confRows("merger_verifiers") {
		if len(f) < 3 {
			say("추측 검증 줄 꼴: merger_verifiers <프로젝트> <기계,…>")
			continue
		}
		p := f[1]
		ps = append(ps, p)
		for _, m := range strings.Split(f[2], ",") {
			path := strings.TrimRight(repoOf(p, m), "/")
			switch {
			case m == "":
			case machHold(m) == holdOut:
				out[p] = append(out[p], m)
			case !verified.MachineOK(m) || !strings.HasPrefix(path, "/"):
				say("추측 검증 %s: %s 기계 이름이나 repo 줄 경로가 없다 — 그 기계는 뺀다", p, m)
			default:
				want[p] = append(want[p], verified.Verifier{Machine: m, Path: path})
			}
		}
	}
	// 상황판 순위(tier@<기계>) 반영 — 작을수록 먼저, 같은 등급 안은 설정 merger_verifiers 차례 그대로(SliceStable)
	for p := range want {
		sort.SliceStable(want[p], func(i, j int) bool {
			return machTier(want[p][i].Machine) < machTier(want[p][j].Machine)
		})
	}
	had := map[string]string{} // 지난번 표식에 닿은 뺀 기계(못 고친 프로젝트는 그대로 둔다)
	for _, x := range readRows(sf) {
		ps = append(ps, x.F(kvKey))
		had[x.F(kvKey)] = x.F(kvVal)
	}
	// 미리 줄(preverify) 끄기: 「merger_preverify <프로젝트> off」 — 목록 커밋에 verified.PreOffLine 한 줄(기본 켬)
	off := map[string]bool{}
	for _, f := range confRows("merger_preverify") {
		if len(f) >= 3 && f[2] == "off" {
			off[f[1]] = true
		} else {
			say("미리 검증 줄 꼴: merger_preverify <프로젝트> off")
		}
	}
	var keep []string
	for _, p := range uniq(ps) {
		if p == "" {
			continue
		}
		row := func(o string) string { // 뺀 기계가 없으면 옛 꼴(프로젝트 한 칸) 그대로
			if o == "" {
				return p
			}
			return p + "\t" + o
		}
		switch {
		case !specVerifiersOne(p, want[p], out[p], off[p]):
			keep = append(keep, row(had[p])) // 못 고쳤다 — 다음 바퀴에 다시(닿은 뺀 기계는 지난번 그대로)
		case len(want[p]) > 0 || len(out[p]) > 0: // 모두 뺐으면 표식은 지웠어도 뺀 기계가 닿았음을 남긴다
			keep = append(keep, row(strings.Join(out[p], ",")))
		}
	}
	if dry {
		return
	}
	body := strings.Join(keep, "\n")
	if body != "" {
		body += "\n"
	}
	if old, _ := readFile(sf); old != body {
		if err := writeAtomic(sf, body); err != nil {
			say("추측 검증: 관리 기록을 쓰지 못했다: %v", err)
		}
	}
}

// outReached: 뺌인 기계가 그 기계를 적은 merger_verifiers 줄마다 원격 표식에서 빠졌나(지난 바퀴에 올렸거나 이미 맞음 — spec-verifiers.tsv).
// 검증 기계 목록에 없는 기계는 닿을 것이 없어 참
func outReached(m string) bool {
	had := map[string]string{}
	for _, x := range readRows(DATA + "/spec-verifiers.tsv") {
		had[x.F(kvKey)] = x.F(kvVal)
	}
	for _, f := range confRows("merger_verifiers") {
		if len(f) >= 3 && has(strings.Split(f[2], ","), m) && !has(strings.Split(had[f[1]], ","), m) {
			return false
		}
	}
	return true
}

// landOnNamed: 사람이 손잡이 merger_land_on(프로젝트별이 먼저)에 글자로 적어 둔 기계 가운데 뺀 기계 — 표식에서 빠져 병합기가 못 고르니 뺌이 이긴다
func landOnNamed(p string, out []string) []string {
	d, ok := knob.Find("merger_land_on@" + p)
	if !ok {
		return nil
	}
	v, _, _ := knob.Resolve(d, knobEntries(), knobFile(), "", time.Now())
	var hit []string
	for _, m := range out {
		if has(strings.Split(v, ","), m) {
			hit = append(hit, m)
		}
	}
	return hit
}

// specVerifiersOne: 한 프로젝트의 원격 표식을 맞춘다(out: 뺌이라 목록에서 뺀 기계 — 바퀴 로그 글만). 맞췄으면(또는 이미 맞으면) true
func specVerifiersOne(p string, vs []verified.Verifier, out []string, preOff bool) bool {
	r := repoOf(p, LOCAL)
	if r == "" {
		say("추측 검증 %s: 설정에 %s repo 줄이 없다 — 표식을 못 고침", p, LOCAL)
		return false
	}
	ref := verified.VerifiersRef
	cur, rc := run("git", "-C", r, "ls-remote", "origin", ref)
	if rc != 0 {
		say("추측 검증 %s: 원격을 못 읽음 — 다음 바퀴에", p)
		return false
	}
	cur = firstField(cur)
	want := ""
	if len(vs) > 0 {
		et, rc := run("git", "-C", r, "hash-object", "-t", "tree", "-w", "/dev/null")
		if rc != 0 {
			return false
		}
		env := []string{"GIT_AUTHOR_NAME=hc-fill", "GIT_AUTHOR_EMAIL=hc-fill@localhost", "GIT_AUTHOR_DATE=@0 +0000",
			"GIT_COMMITTER_NAME=hc-fill", "GIT_COMMITTER_EMAIL=hc-fill@localhost", "GIT_COMMITTER_DATE=@0 +0000"}
		msg := verified.FormatVerifiers(vs)
		if preOff {
			msg += verified.PreOffLine + "\n"
		}
		o, rc := Cmd{Name: "git", Args: []string{"-C", r, "commit-tree", sub(et), "-m", msg}, Env: env}.Run()
		if rc != 0 {
			return false
		}
		want = sub(o)
	}
	if cur == want {
		return true
	}
	src := ""
	if want != "" {
		src = want
	}
	if dry {
		say("%s추측 검증 %s: git push origin %s:%s", P, p, src, ref)
		return true
	}
	if _, rc := run("git", "-C", r, "push", "-q", "--force-with-lease="+ref+":"+cur, "origin", src+":"+ref); rc != 0 {
		say("추측 검증 %s: 표식 push 실패 — 다음 바퀴에", p)
		return false
	}
	note := ""
	if len(out) > 0 {
		note = " · 뺌 " + strings.Join(out, ",") + "(hc-fill machine --out — 병합기 다음 바퀴부터 안 고름, 도는 검증은 그대로)"
		if hit := landOnNamed(p, out); len(hit) > 0 {
			note += " · 손잡이 merger_land_on에 적힌 " + strings.Join(hit, ",") + "도 뺌이 이김"
		}
	}
	if want == "" {
		say("추측 검증 %s: 끔%s", p, note)
	} else {
		ms := make([]string, len(vs))
		for i, v := range vs {
			ms[i] = v.Machine
		}
		say("추측 검증 %s: 켬 → %s%s", p, strings.Join(ms, ","), note)
	}
	return true
}

func firstField(s string) string {
	if f := strings.Fields(s); len(f) > 0 {
		return f[0]
	}
	return ""
}
