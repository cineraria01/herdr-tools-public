package main

// statemodel.go: 상태 한 장의 실행 모델 칸(ht-cross-model-bus, docs/ops/state.md — 웹 상황판 인라인 배지). 원격 조회를 늘리지 않는다:
// 살아 있는 터미널은 상황판이 이미 부르는 hc get(statesys.go)의 status.app·foreground.argv·argv에서, 정리된 터미널은 이 기계 hc-lane
// 실행 기록(runs.tsv — hc-fill이 부르는 hc-lane이 띄울 때마다 적는다)에서. 감사 모델은 감사 실행(audit-<ID>)을 그 구현 레인에 잇는다

import (
	"cmp"
	"encoding/json"
	"strings"

	"herdr-tools/internal/hcjson"
	"herdr-tools/internal/opsstate"
	"herdr-tools/internal/workermac"
)

// noDash: 「-」(모름)는 빈 값
func noDash(s string) string {
	if s == "-" {
		return ""
	}
	return s
}

// termModel: hc get 한 번의 터미널에서 회사·모델·추론 — 종류는 상태 보고 앱(status.app) → 전경 argv → 띄운 argv → hc의 agent 칸 차례,
// 모델·추론은 전경 argv → 띄운 argv(풀 래퍼만 떠 모델 인자가 없으면 모델 칸은 비고 종류만 남는다)
func termModel(t hcjson.Terminal) opsstate.RunModel {
	var argv []string
	if r, ok := t.Raw["argv"]; !ok || json.Unmarshal(r, &argv) != nil {
		argv = nil
	}
	var fg struct {
		Argv []string `json:"argv"`
	}
	if r, ok := t.Raw["foreground"]; !ok || json.Unmarshal(r, &fg) != nil {
		fg.Argv = nil
	}
	var st struct {
		App string `json:"app"`
	}
	if r, ok := t.Raw["status"]; !ok || len(r) == 0 || r[0] != '{' || json.Unmarshal(r, &st) != nil {
		st.App = ""
	}
	return opsstate.RunModel{
		Agent:  cmp.Or(workermac.AgentNorm(st.App), workermac.AgentKind(fg.Argv), workermac.AgentKind(argv), workermac.AgentNorm(t.Agent)),
		Model:  cmp.Or(noDash(workermac.ModelArg(fg.Argv)), noDash(workermac.ModelArg(argv))),
		Effort: cmp.Or(noDash(workermac.EffortArg(fg.Argv)), noDash(workermac.EffortArg(argv))),
	}
}

// transcriptKind: runs.tsv 대화 기록 자리 → 에이전트 종류(cmd/hc-lane/runs.go runTranscript의 거꾸로)
func transcriptKind(p string) string {
	for _, k := range [][2]string{{"/.codex/", "codex"}, {"/antigravity", "agy"}, {"/.grok/", "grok"}, {"/.cursor/", "cursor"}, {"/.claude/", "claude"}} {
		if strings.Contains(p, k[0]) {
			return k[1]
		}
	}
	return ""
}

// runsModels: 이 기계 실행 기록에서 실행 이름 → 마지막 모델, 감사 실행 이름(기록 차례)
func runsModels() (map[string]opsstate.RunModel, []string) {
	out := map[string]opsstate.RunModel{}
	var audits []string
	for _, r := range readRows(hcLaneDir() + "/runs.tsv") {
		n := r.F(rnLane)
		if n == "" || n == "-" {
			continue
		}
		out[n] = opsstate.RunModel{Agent: transcriptKind(r.F(rnTranscript)), Model: noDash(r.F(rnModel)), Effort: noDash(r.F(rnEffort))}
		if r.F(rnRole) == "감사" {
			audits = append(audits, n)
		}
	}
	return out, audits
}

// stateModels: 기계의 하는 일·레인·오늘 착지에 모델 칸을 채운다(살아 있는 값이 먼저, 빈 칸만 실행 기록으로)
func stateModels(s *opsstate.State, rows []Row) {
	runs, audits := runsModels()
	impl := map[string]string{} // 감사 실행 이름 → 구현 레인
	for _, r := range readRows(AT) {
		if r.F(atID) != "" && r.F(atLane) != "" {
			impl["audit-"+r.F(atID)] = r.F(atLane)
		}
	}
	for _, r := range rows {
		if l, ok := strings.CutPrefix(r.F(qAudit), "audit="); ok && l != "" {
			impl[r.F(qName)] = l
		}
	}
	live := map[string]opsstate.RunModel{}
	for i := range s.Machines {
		for j := range s.Machines[i].Work {
			w := &s.Machines[i].Work[j]
			w.RunModel = w.RunModel.Fill(runs[w.Name])
			if w.Kind == "lane" || w.Kind == "audit" {
				live[w.Name] = w.RunModel
			}
		}
	}
	aud := map[string]opsstate.RunModel{}
	for _, n := range audits { // 기록 차례 — 뒤 차수가 앞 차수를 덮는다
		if l := impl[n]; l != "" {
			aud[l] = runs[n]
		}
	}
	for n, m := range live { // 지금 도는 감사가 가장 앞선다
		if l := impl[n]; l != "" {
			aud[l] = m
		}
	}
	for i := range s.Lanes {
		l := &s.Lanes[i]
		l.RunModel = live[l.Name].Fill(runs[l.Name])
		l.AuditRun = aud[l.Name].Audit()
	}
	for i := range s.LandedToday {
		s.LandedToday[i].RunModel = runs[s.LandedToday[i].Lane]
	}
}
