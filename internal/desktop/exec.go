package desktop

import "strings"

// QuoteArg encodes s as one Exec argument per the Desktop Entry spec.
// Exec values are string-unescaped before the quoting rules apply, so inside
// quotes `"`, backtick and `$` become `\\X` and a backslash becomes four;
// `%` is doubled everywhere.
func QuoteArg(s string) string {
	s = strings.ReplaceAll(s, "%", "%%")
	if s != "" && !strings.ContainsAny(s, " \t\n\"'\\><~|&;$*?#()`") {
		return s
	}
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\\\`)
		case '"', '`', '$':
			b.WriteString(`\\`)
			b.WriteRune(r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// tokens splits an Exec value on unquoted whitespace, keeping each token's raw
// text. Inside quotes it skips both spec escapes (`\\X`, `\\\\\\\\`) and the
// single-backslash form other tools write.
func tokens(value string) []string {
	var toks []string
	var cur strings.Builder
	inQuote := false
	flush := func() {
		if cur.Len() > 0 {
			toks = append(toks, cur.String())
			cur.Reset()
		}
	}
	for i := 0; i < len(value); i++ {
		c := value[i]
		switch {
		case inQuote && c == '\\':
			n := 2 // single-backslash escape: \X
			if i+1 < len(value) && value[i+1] == '\\' {
				n = 3 // \\X
				if i+3 < len(value) && value[i+2] == '\\' && value[i+3] == '\\' {
					n = 4 // \\\\ (literal backslash)
				}
			}
			end := min(i+n, len(value))
			cur.WriteString(value[i:end])
			i = end - 1
			continue
		case c == '"':
			inQuote = !inQuote
		case !inQuote && (c == ' ' || c == '\t'):
			flush()
			continue
		}
		cur.WriteByte(c)
	}
	flush()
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
	// TryExec is a plain string: no Exec quoting, only string escaping.
	f.Set(MainGroup, "TryExec", strings.ReplaceAll(exe, `\`, `\\`))
}
