package main

import "testing"

func TestOpenCommandFor(t *testing.T) {
	cases := []struct{ goos, path, want string }{
		{"darwin", "/a/it's [x].pdf", `open '/a/it'\''s [x].pdf'`},
		{"windows", `C:\Archief\it's [x].pdf`, `Invoke-Item -LiteralPath 'C:\Archief\it''s [x].pdf'`},
		{"linux", "/a/b c.txt", `xdg-open '/a/b c.txt'`},
	}
	for _, c := range cases {
		if got := openCommandFor(c.goos, c.path); got != c.want {
			t.Errorf("%s: got %s, want %s", c.goos, got, c.want)
		}
	}
}

func TestSkipper(t *testing.T) {
	s, err := newSkipper(defaultSkips)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{
		"Foto's 2020": true, ".DS_Store": true, "pic.JPG": true, "THUMBS.DB": true,
		"doc.pdf": false, "Fotos": false,
	} {
		if got := s.matches(name); got != want {
			t.Errorf("matches(%q) = %v, want %v", name, got, want)
		}
	}
	if _, err := newSkipper([]string{"[abc"}); err == nil {
		t.Error("expected error for invalid pattern")
	}
}

func TestSanitizeSheetName(t *testing.T) {
	if got := sanitizeSheetName("a:b/c?d*e[f]g\\h"); got != "a_b_c_d_e_f_g_h" {
		t.Errorf("got %q", got)
	}
	if got := sanitizeSheetName("1234567890123456789012345678901234"); len(got) != 31 {
		t.Errorf("not truncated: %q", got)
	}
}
