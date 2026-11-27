package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/xuri/excelize/v2"
)

// makeTree creates:
//
//	root/
//	  los.txt
//	  mapstructuur.xlsx      (previous output: must not be listed)
//	  A/a1.txt
//	  A/sub/a2.txt
//	  A/Foto's/skip.png      (skipped folder)
//	  B/b1.txt
//	  B/pic.JPG              (skipped file)
func makeTree(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "Financien")
	for _, f := range []string{
		"los.txt", "mapstructuur.xlsx",
		"A/a1.txt", "A/sub/a2.txt", "A/Foto's/skip.png",
		"B/b1.txt", "B/pic.JPG",
	} {
		p := filepath.Join(root, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// readSheets returns sheet name -> rows without column A (the command).
func readSheets(t *testing.T, path string) ([]string, map[string][][]string) {
	t.Helper()
	f, err := excelize.OpenFile(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	names := f.GetSheetList()
	out := map[string][][]string{}
	for _, n := range names {
		rows, err := f.GetRows(n)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			out[n] = append(out[n], r[1:])
		}
	}
	return names, out
}

func generate(t *testing.T, root string, single bool) (Result, []string, map[string][][]string) {
	t.Helper()
	skip, _ := newSkipper(defaultSkips)
	out := filepath.Join(root, defaultOutName)
	res, err := Generate(root, skip, out, single, nil)
	if err != nil {
		t.Fatal(err)
	}
	names, rows := readSheets(t, out)
	return res, names, rows
}

func TestGeneratePerSubfolder(t *testing.T) {
	root := makeTree(t)
	res, names, rows := generate(t, root, false)

	if want := []string{"Losse bestanden", "A", "B"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("sheets = %v, want %v", names, want)
	}
	if res.Sheets != 3 || res.Files != 4 || res.Skipped != 2 {
		t.Errorf("result = %+v", res)
	}
	check := map[string][][]string{
		"Losse bestanden": {{"los.txt"}},
		"A":               {{"a1.txt"}, {"sub", "a2.txt"}},
		"B":               {{"b1.txt"}},
	}
	for sheet, want := range check {
		if !reflect.DeepEqual(rows[sheet], want) {
			t.Errorf("%s rows = %v, want %v", sheet, rows[sheet], want)
		}
	}
}

func TestGenerateSingleSheet(t *testing.T) {
	root := makeTree(t)
	res, names, rows := generate(t, root, true)

	if want := []string{"Financien"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("sheets = %v, want %v", names, want)
	}
	if res.Sheets != 1 || res.Files != 4 {
		t.Errorf("result = %+v", res)
	}
	want := [][]string{{"los.txt"}, {"A", "a1.txt"}, {"A", "sub", "a2.txt"}, {"B", "b1.txt"}}
	if !reflect.DeepEqual(rows["Financien"], want) {
		t.Errorf("rows = %v, want %v", rows["Financien"], want)
	}
}

func TestGenerateEmpty(t *testing.T) {
	skip, _ := newSkipper(defaultSkips)
	root := t.TempDir()
	if _, err := Generate(root, skip, filepath.Join(root, "x.xlsx"), false, nil); err == nil {
		t.Error("expected error for empty folder")
	}
}
