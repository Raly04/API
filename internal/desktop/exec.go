package desktop

import "strings"

// QuoteArg quotes s for an Exec value per the Desktop Entry specification.
func QuoteArg(s string) string {
	if s != "" && !strings.ContainsAny(s, " \t\n\"'\\><~|&;$*?#()`") {
		return s
	}
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		if r == '"' || r == '`' || r == '$' || r == '\\' {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	b.WriteByte('"')
	return b.String()
}

// tokens splits an Exec value on unquoted whitespace, keeping each token's raw text.
func tokens(value string) []string {
	var toks []string
	var cur strings.Builder
	inQuote, escaped, has := false, false, false
	for _, r := range value {
		switch {
		case escaped:
			escaped = false
		case inQuote && r == '\\':
			escaped = true
		case r == '"':
			inQuote = !inQuote
		case !inQuote && (r == ' ' || r == '\t'):
			if has {
				toks = append(toks, cur.String())
				cur.Reset()
				has = false
			}
			continue
		}
		cur.WriteRune(r)
		has = true
	}
	if has {
		toks = append(toks, cur.String())
	}
	return toks
}

func isEnvAssign(tok string) bool {
	k, _, ok := strings.Cut(tok, "=")
	return ok && k != "" && !strings.ContainsAny(k, `"/ `)
}

// RewriteExecLine replaces the program of an Exec value (and any leading
// `env VAR=val` prefix) by exe, optionally preceded by wrapper, keeping the arguments.
func RewriteExecLine(value, exe, wrapper string) string {
	toks := tokens(value)
	i := 0
	if i < len(toks) && toks[i] == "env" {
		i++
		for i < len(toks) && isEnvAssign(toks[i]) {
			i++
		}
	}
	if i < len(toks) {
		i++ // the program itself
	}
	out := []string{}
	if wrapper != "" {
		out = append(out, wrapper)
	}
	out = append(out, QuoteArg(exe))
	out = append(out, toks[i:]...)
	return strings.Join(out, " ")
}

// RewriteExec rewrites Exec in every group that has one and sets TryExec.
func RewriteExec(f *File, exe, wrapper string) {
	for _, g := range f.Groups() {
		if v, ok := f.Get(g, "Exec"); ok {
			f.Set(g, "Exec", RewriteExecLine(v, exe, wrapper))
		}
	}
	f.Set(MainGroup, "TryExec", exe) // TryExec is a plain path, never quoted
}
