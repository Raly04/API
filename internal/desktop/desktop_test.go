package desktop

import (
	"strings"
	"testing"
)

const sample = `# generated
[Desktop Entry]
Name=Emdash
Name[fr]=Emdash FR

Exec=Emdash %U
Type=Application

[Desktop Action new]
Name=New window
Exec=Emdash --new
`

func TestParseRoundTrip(t *testing.T) {
	f, err := Parse([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	if got := string(f.Bytes()); got != sample {
		t.Fatalf("round trip mismatch:\n%s", got)
	}
}

func TestSetGetDelete(t *testing.T) {
	f, _ := Parse([]byte(sample))
	if v, ok := f.Get("Desktop Entry", "Name[fr]"); !ok || v != "Emdash FR" {
		t.Fatalf("Get Name[fr] = %q %v", v, ok)
	}
	f.Set("Desktop Entry", "Exec", "x")
	f.Set("Desktop Entry", "Icon", "glx-emdash")
	f.Delete("Desktop Entry", "Type")
	want := `# generated
[Desktop Entry]
Name=Emdash
Name[fr]=Emdash FR

Exec=x
Icon=glx-emdash

[Desktop Action new]
Name=New window
Exec=Emdash --new
`
	if got := string(f.Bytes()); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	if _, ok := f.Get("Desktop Entry", "Type"); ok {
		t.Fatal("Type not deleted")
	}
	if g := f.Groups(); len(g) != 2 || g[1] != "Desktop Action new" {
		t.Fatalf("Groups = %v", g)
	}
}

func TestParseRejectsNoMainGroup(t *testing.T) {
	if _, err := Parse([]byte("[Other]\nA=b\n")); err == nil {
		t.Fatal("expected error")
	}
	if _, err := Parse([]byte("")); err == nil || !strings.Contains(err.Error(), "Desktop Entry") {
		t.Fatalf("err = %v", err)
	}
}
