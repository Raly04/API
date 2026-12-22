package desktop

import "testing"

func TestRewriteExecLine(t *testing.T) {
	exe := "/home/u/AppImages/emdash.AppImage"
	cases := []struct{ in, wrapper, want string }{
		{"env DESKTOPINTEGRATION=1 Emdash --no-sandbox %U", "", exe + " --no-sandbox %U"},
		{"env DESKTOPINTEGRATION=1 io.github.mfat.sshpilot", "", exe},
		{"AppRun %F", "", exe + " %F"},
		{`"/opt/My App/run" --flag`, "", exe + " --flag"},
		{"Emdash %U", "appimage-run", "appimage-run " + exe + " %U"},
		{`Emdash "--title=a b" %U`, "", exe + ` "--title=a b" %U`},
	}
	for _, c := range cases {
		if got := RewriteExecLine(c.in, exe, c.wrapper); got != c.want {
			t.Errorf("RewriteExecLine(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestQuoteArg(t *testing.T) {
	cases := map[string]string{
		"/a/b":         "/a/b",
		"/a/My Apps/x": `"/a/My Apps/x"`,
		`/a/$x"y`:      `"/a/\$x\"y"`,
		"/a/b`c\\d":    "\"/a/b\\`c\\\\d\"",
	}
	for in, want := range cases {
		if got := QuoteArg(in); got != want {
			t.Errorf("QuoteArg(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRewriteExecAllGroups(t *testing.T) {
	f, _ := Parse([]byte(sample))
	RewriteExec(f, "/p/e.AppImage", "")
	if v, _ := f.Get("Desktop Entry", "Exec"); v != "/p/e.AppImage %U" {
		t.Errorf("main Exec = %q", v)
	}
	if v, _ := f.Get("Desktop Action new", "Exec"); v != "/p/e.AppImage --new" {
		t.Errorf("action Exec = %q", v)
	}
	if v, _ := f.Get("Desktop Entry", "TryExec"); v != "/p/e.AppImage" {
		t.Errorf("TryExec = %q", v)
	}
	if v, _ := f.Get("Desktop Entry", "Name"); v != "Emdash" {
		t.Errorf("Name changed: %q", v)
	}
}

func TestTryExecNotQuoted(t *testing.T) {
	f, _ := Parse([]byte(sample))
	RewriteExec(f, "/p/My Apps/e.AppImage", "")
	if v, _ := f.Get("Desktop Entry", "TryExec"); v != "/p/My Apps/e.AppImage" {
		t.Errorf("TryExec = %q", v)
	}
	if v, _ := f.Get("Desktop Entry", "Exec"); v != `"/p/My Apps/e.AppImage" %U` {
		t.Errorf("Exec = %q", v)
	}
}
