package csslv

import "testing"

func TestGroups(t *testing.T) {
	sheet := `
 :root[data-theme="dark"] { --ink:#fff; --only-dark:yes; --bg:#222; }
 :root[data-theme='light'] { --ink:#111 !important; --ink:#000; }
 :root[data-density=compact] { --gap:4px }
 :root[data-density=normal] { --gap:8px }
 :root {--group-theme: light; --bg:#fff; --alias:var(--ink)}
 `
	p, e := Compile(fixture(sheet, "color:var(--alias);background-color:var(--bg);padding:var(--gap)"), nil)
	if e != nil {
		t.Fatal(e)
	}
	a := p.Variables()
	b := p.Variables(map[string]string{"--group-theme": "dark", "--group-density": "normal"})
	c := p.Variables(map[string]string{"--group-theme": "dark"}, map[string]string{"--group-theme": "light", "--ink": "red"})
	if a["--ink"] != "#111" || a["--gap"] != "4px" || b["--ink"] != "#fff" || b["--gap"] != "8px" || b["--only-dark"] != "yes" || c["--only-dark"] != "" || c["--bg"] != "#fff" || c["--ink"] != "red" {
		t.Fatal(a, b, c)
	}
	if _, err := p.GroupVariable("theme", "missing"); err == nil {
		t.Fatal("unknown variant")
	}
	for _, bad := range []string{`:root[data-theme=x]{color:red}`, `:root[data-x=y]{--ink:red}`, `:root[data-theme=x]{--group-density:compact}`, `:root{--group-theme:bad}`} {
		if _, err := Compile(fixture(sheet+bad, ""), nil); err == nil {
			t.Fatal(bad)
		}
	}
}
