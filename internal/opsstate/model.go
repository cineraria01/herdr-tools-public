package opsstate

// 실행 모델 칸(ht-cross-model-bus, 2026-12-07 사용자 승인 — 웹 상황판 인라인 배지): 어느 회사(에이전트 종류)·모델·추론으로 도는가.
// 이미 읽은 hc ls·get 인자와 실행 기록(runs.tsv)에서 채운다 — 원격 조회를 늘리지 않는다. 판단 칸이 아니라 지문(Fingerprint)에 넣지 않는다

// RunModel: 한 실행의 에이전트 종류(claude·codex·agy·grok·cursor)·모델·추론. 모르는 칸은 빈 값(json에 칸 없음)
type RunModel struct {
	Agent  string `json:"agent,omitempty"`
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
}

// AuditRun: 레인의 감사 실행 모델
type AuditRun struct {
	AuditAgent  string `json:"audit_agent,omitempty"`
	AuditModel  string `json:"audit_model,omitempty"`
	AuditEffort string `json:"audit_effort,omitempty"`
}

// LaneModels: 레인 한 줄의 작업 모델과 감사 모델
type LaneModels struct {
	RunModel
	AuditRun
}

// Fill: 빈 칸만 o로 채운다(살아 있는 터미널 값이 먼저, 실행 기록이 뒤)
func (m RunModel) Fill(o RunModel) RunModel {
	if m.Agent == "" {
		m.Agent = o.Agent
	}
	if m.Model == "" {
		m.Model = o.Model
	}
	if m.Effort == "" {
		m.Effort = o.Effort
	}
	return m
}

// Audit: 같은 값을 감사 칸으로
func (m RunModel) Audit() AuditRun { return AuditRun{m.Agent, m.Model, m.Effort} }
