// mapwijzer writes the file structure of a folder to an Excel workbook.
//
//   - the user chooses a root folder; every subfolder is an "archive"
//   - each archive becomes one worksheet
//   - every file in an archive (recursively) becomes one row:
//     column A is a command that opens the file on this platform,
//     the remaining columns are the path parts, the last one the filename
//   - files and folders matching the skip patterns are left out
//   - duplicate filenames and other problems are listed in a "Waarschuwingen" sheet
//
// Without arguments the user interface opens in the default browser
// (webui.go, web/index.html). With --root it runs without a user interface,
// which is mainly useful for testing.
//
// User-facing text is Dutch; code and comments are English.
package main

import (
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

//go:embed icon.png
var iconPNG []byte

var errCancelled = errors.New("geannuleerd")

func main() {
	var (
		root   = flag.String("root", "", "map waarvan de submappen de archieven zijn; zonder deze optie opent Mapwijzer in de browser")
		out    = flag.String("out", "", "uitvoerbestand .xlsx (standaard: <root>/"+defaultOutName+")")
		skip   = flag.String("skip", strings.Join(defaultSkips, ","), "overslaan-patronen, gescheiden door komma's")
		single = flag.Bool("single-sheet", false, "alles in één tabblad in plaats van één tabblad per submap")
	)
	flag.Parse()

	if *root == "" {
		runGUI()
		return
	}
	if err := runHeadless(*root, *out, *skip, *single); err != nil {
		fmt.Fprintln(os.Stderr, "FOUT:", err)
		os.Exit(1)
	}
}

func runHeadless(root, out, skipList string, single bool) error {
	root, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	skip, err := newSkipper(splitList(skipList))
	if err != nil {
		return err
	}
	if out == "" {
		out = filepath.Join(root, defaultOutName)
	}
	res, err := Generate(root, skip, out, single, func(s string) { fmt.Println(s) })
	if err != nil {
		return err
	}
	fmt.Println(summary(res))
	return nil
}

func summary(r Result) string {
	s := fmt.Sprintf("Klaar: %d %s, %d bestanden, %d overgeslagen, %d waarschuwingen.",
		r.Sheets, plural(r.Sheets, "tabblad", "tabbladen"), r.Files, r.Skipped, len(r.Warnings))
	if len(r.Warnings) > 0 {
		s += fmt.Sprintf("\nZie het tabblad %q voor details.", warningSheetName)
	}
	return s
}

// normalizeOutName turns user input into a plain .xlsx file name.
func normalizeOutName(name string) string {
	name = filepath.Base(strings.TrimSpace(name))
	if name == "" || name == "." || name == string(filepath.Separator) {
		name = defaultOutName
	}
	if !strings.HasSuffix(strings.ToLower(name), ".xlsx") {
		name += ".xlsx"
	}
	return name
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
