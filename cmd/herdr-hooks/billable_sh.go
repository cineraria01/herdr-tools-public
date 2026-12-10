package main

// billable-guard의 셸 낱말 가르기 — 명령 줄을 단순 명령(낱말 목록 + 그 명령에 붙은 heredoc·here-string 글)으로 가르고,
// 실행되는 속 글($(…)·`…`)은 따로 돌려준다. bash 문법 전부가 아니라 「돈이 나가는 명령을 낱말로 찾기」에 드는 만큼:
// 따옴표·\ 벗김, ; & | 줄바꿈 ( ) 경계, # 주석, << heredoc 본문, <<< here-string.

import "strings"

// shCmd: 단순 명령 하나의 낱말(따옴표를 벗긴 값)과 그 명령의 표준 입력으로 들어가는 글(heredoc 본문·here-string)
type shCmd struct {
	words []string
	docs  []string
}

// shPend: 줄바꿈에서 본문을 읽을 heredoc
type shPend struct {
	cmd   int // 붙은 명령의 cmds 자리(-1 = 지금 명령, -2 = 버림)
	delim string
	strip bool // <<- (앞 탭 무시)
}

// shSplitter: shSplit의 진행 상태
type shSplitter struct {
	s       string
	cmds    []shCmd
	nested  []string
	cur     shCmd
	w       strings.Builder
	inWord  bool
	hereStr bool // 다음 낱말은 <<< 글
	pending []shPend
}

// shSplit: s를 단순 명령으로 가른다. 실행되는 속 글($(…)·`…`)은 nested — 부른 쪽이 다시 가른다
func shSplit(s string) (cmds []shCmd, nested []string) {
	p := &shSplitter{s: s}
	for i := 0; i < len(s); i++ {
		i = p.step(i)
	}
	p.endCmd()
	return p.cmds, p.nested
}

func (p *shSplitter) endWord() {
	if !p.inWord {
		return
	}
	if p.hereStr {
		p.cur.docs = append(p.cur.docs, p.w.String())
		p.hereStr = false
	} else {
		p.cur.words = append(p.cur.words, p.w.String())
	}
	p.w.Reset()
	p.inWord = false
}

func (p *shSplitter) endCmd() {
	p.endWord()
	p.hereStr = false
	keep := len(p.cur.words) > 0 || len(p.cur.docs) > 0
	for i := range p.pending {
		if p.pending[i].cmd == -1 {
			p.pending[i].cmd = len(p.cmds)
			if !keep {
				p.pending[i].cmd = -2
			}
		}
	}
	if keep {
		p.cmds = append(p.cmds, p.cur)
	}
	p.cur = shCmd{}
}

// sub: $( 또는 ` 로 여는 속 글을 nested에 넣고 그 끝 자리(닫는 글자)
func (p *shSplitter) sub(i int) int {
	s := p.s
	if s[i] == '`' {
		e := strings.IndexByte(s[i+1:], '`')
		if e < 0 {
			e = len(s) - i - 1
		}
		p.nested = append(p.nested, s[i+1:i+1+e])
		return i + 1 + e
	}
	e := parenEnd(s, i+2)
	p.nested = append(p.nested, s[i+2:e])
	p.w.WriteString(s[i:min(e+1, len(s))])
	return e
}

// step: i의 글자 하나(또는 따옴표·속 글·heredoc 머리 한 덩이)를 먹고 마지막으로 먹은 자리
func (p *shSplitter) step(i int) int {
	s := p.s
	c := s[i]
	switch {
	case c == ' ' || c == '\t':
		p.endWord()
	case c == '\n':
		p.endCmd()
		for _, h := range p.pending {
			body, next := heredocBody(s, i+1, h.delim, h.strip)
			if h.cmd >= 0 && h.cmd < len(p.cmds) {
				p.cmds[h.cmd].docs = append(p.cmds[h.cmd].docs, body)
			}
			i = next - 1
		}
		p.pending = nil
	case c == ';' || c == '&' || c == '|' || c == '(' || c == ')':
		p.endCmd()
	case c == '#' && !p.inWord:
		for i+1 < len(s) && s[i+1] != '\n' {
			i++
		}
	case c == '\\':
		if i+1 < len(s) {
			if s[i+1] != '\n' {
				p.w.WriteByte(s[i+1])
				p.inWord = true
			}
			i++
		}
	case c == '\'':
		j := strings.IndexByte(s[i+1:], '\'')
		if j < 0 {
			j = len(s) - i - 1
		}
		p.w.WriteString(s[i+1 : i+1+j])
		p.inWord = true
		i += j + 1
	case c == '"':
		i = p.dquote(i)
	case c == '$' && i+1 < len(s) && s[i+1] == '(' || c == '`':
		p.inWord = p.inWord || c == '$'
		i = p.sub(i)
	case strings.HasPrefix(s[i:], "<<<"):
		p.endWord()
		p.hereStr = true
		i += 2
	case strings.HasPrefix(s[i:], "<<"):
		i = p.heredocHead(i)
	case c == '<' || c == '>':
		p.endWord()
	default:
		p.w.WriteByte(c)
		p.inWord = true
	}
	return i
}

// dquote: 큰따옴표 덩이 — \" \\ \$ \` 벗김, 안의 $(…)·`…`는 속 글. 닫는 " 자리
func (p *shSplitter) dquote(i int) int {
	s := p.s
	p.inWord = true
	j := i + 1
	for ; j < len(s) && s[j] != '"'; j++ {
		switch {
		case s[j] == '\\' && j+1 < len(s) && strings.IndexByte("\"\\$`\n", s[j+1]) >= 0:
			if s[j+1] != '\n' {
				p.w.WriteByte(s[j+1])
			}
			j++
		case s[j] == '$' && j+1 < len(s) && s[j+1] == '(' || s[j] == '`':
			j = p.sub(j)
		default:
			p.w.WriteByte(s[j])
		}
	}
	return j
}

// heredocHead: << 또는 <<- 와 끝 낱말 — 본문은 다음 줄바꿈에서 읽는다. 끝 낱말의 마지막 자리
func (p *shSplitter) heredocHead(i int) int {
	s := p.s
	p.endWord()
	j := i + 2
	strip := j < len(s) && s[j] == '-'
	if strip {
		j++
	}
	for j < len(s) && (s[j] == ' ' || s[j] == '\t') {
		j++
	}
	k := j
	for k < len(s) && strings.IndexByte(" \t\n;&|()<>", s[k]) < 0 {
		k++
	}
	if delim := strings.NewReplacer(`'`, "", `"`, "", `\`, "").Replace(s[j:k]); delim != "" {
		p.pending = append(p.pending, shPend{cmd: -1, delim: delim, strip: strip})
	}
	return k - 1
}

// heredocBody: from부터 delim 줄까지의 본문과 그 다음 자리
func heredocBody(s string, from int, delim string, strip bool) (string, int) {
	var b strings.Builder
	for p := from; p < len(s); {
		e := strings.IndexByte(s[p:], '\n')
		line, next := s[p:], len(s)
		if e >= 0 {
			line, next = s[p:p+e], p+e+1
		}
		t := line
		if strip {
			t = strings.TrimLeft(t, "\t")
		}
		if t == delim {
			return b.String(), next
		}
		b.WriteString(line + "\n")
		p = next
	}
	return b.String(), len(s)
}

// parenEnd: $( 다음 자리부터 짝 맞는 ) 자리(없으면 len(s)) — 따옴표 안의 괄호는 세지 않는다
func parenEnd(s string, from int) int {
	depth := 1
	for j := from; j < len(s); j++ {
		switch s[j] {
		case '\\':
			j++
		case '\'':
			if e := strings.IndexByte(s[j+1:], '\''); e >= 0 {
				j += e + 1
			}
		case '"':
			for j++; j < len(s) && s[j] != '"'; j++ {
				if s[j] == '\\' {
					j++
				}
			}
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return j
			}
		}
	}
	return len(s)
}
