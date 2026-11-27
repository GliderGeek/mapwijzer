package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/xuri/excelize/v2"
)

const (
	defaultOutName   = "mapstructuur.xlsx"
	warningSheetName = "Waarschuwingen"
)

var defaultSkips = []string{"*Foto's*", ".*", "*.jpg", "Thumbs.db", "desktop.ini"}

// Result summarises a finished run.
type Result struct {
	Out      string
	Sheets   int // excluding the warnings sheet
	Files    int
	Skipped  int
	Warnings []warning
}

const looseSheetName = "Losse bestanden"

// Generate scans root and writes the workbook to out.
//
// With singleSheet false, every archive (subfolder) of root gets its own
// sheet, and files directly in root go to a "Losse bestanden" sheet. With
// singleSheet true, everything goes into one sheet named after root.
// progress, if non-nil, receives short Dutch status messages.
func Generate(root string, skip *skipper, out string, singleSheet bool, progress func(string)) (Result, error) {
	if progress == nil {
		progress = func(string) {}
	}
	archives, err := listArchives(root, skip)
	if err != nil {
		return Result{}, err
	}
	loose, err := listLooseFiles(root, skip)
	if err != nil {
		return Result{}, err
	}
	loose = withoutOutput(loose, root, out)
	if len(archives) == 0 && len(loose) == 0 {
		return Result{}, fmt.Errorf("geen bestanden of submappen gevonden in %s", root)
	}

	b := newBuilder(skip, progress)
	sheets := 0
	if singleSheet {
		err = b.addSheet(singleSheetName(root), func(add rowAdder) error {
			if err := b.addLooseFiles(add, root, loose); err != nil {
				return err
			}
			for _, a := range archives {
				b.progress(fmt.Sprintf("Archief %q…", a))
				if err := b.walkInto(add, filepath.Join(root, a), root); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return Result{}, err
		}
		sheets = 1
	} else {
		if len(loose) > 0 {
			err = b.addSheet(looseSheetName, func(add rowAdder) error {
				return b.addLooseFiles(add, root, loose)
			})
			if err != nil {
				return Result{}, err
			}
			sheets++
		}
		for _, a := range archives {
			b.progress(fmt.Sprintf("Archief %q…", a))
			dir := filepath.Join(root, a)
			err = b.addSheet(a, func(add rowAdder) error { return b.walkInto(add, dir, dir) })
			if err != nil {
				return Result{}, err
			}
			sheets++
		}
	}
	b.addDuplicateWarnings()
	if err := b.writeWarnings(); err != nil {
		return Result{}, err
	}
	progress("Excel-bestand opslaan…")
	if err := b.wb.SaveAs(out); err != nil {
		return Result{}, fmt.Errorf("kon %s niet opslaan. Is het bestand nog geopend in Excel? Sluit het en probeer het opnieuw.\n\n(%v)", out, err)
	}
	return Result{Out: out, Sheets: sheets, Files: b.files, Skipped: b.skipped, Warnings: b.warnings}, nil
}

// singleSheetName is the sheet name used when everything goes in one sheet.
func singleSheetName(root string) string {
	name := filepath.Base(root)
	if name == "." || name == string(filepath.Separator) || filepath.VolumeName(root)+`\` == root {
		return "Bestanden"
	}
	return sanitizeSheetName(name)
}

// ---------------------------------------------------------------- skipping

type skipper struct{ patterns []string }

func newSkipper(pats []string) (*skipper, error) {
	s := &skipper{}
	for _, p := range pats {
		if err := validatePattern(p); err != nil {
			return nil, err
		}
		s.patterns = append(s.patterns, p)
	}
	return s, nil
}

func validatePattern(p string) error {
	if _, err := filepath.Match(strings.ToLower(p), ""); err != nil {
		return fmt.Errorf("ongeldig patroon %q", p)
	}
	return nil
}

// matches reports whether name matches any pattern (case-insensitive).
func (s *skipper) matches(name string) bool {
	name = strings.ToLower(name)
	for _, p := range s.patterns {
		if ok, _ := filepath.Match(strings.ToLower(p), name); ok {
			return true
		}
	}
	return false
}

func (s *skipper) String() string {
	if len(s.patterns) == 0 {
		return "(niets)"
	}
	return strings.Join(s.patterns, ", ")
}

func listArchives(root string, skip *skipper) ([]string, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() && !skip.matches(e.Name()) {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out, nil
}

// listLooseFiles returns the non-skipped files directly in root.
func listLooseFiles(root string, skip *skipper) ([]string, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() && !skip.matches(e.Name()) {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out, nil
}

// withoutOutput drops the output workbook itself (and Excel's "~$" lock
// file for it) from a list of loose files in root.
func withoutOutput(names []string, root, out string) []string {
	if filepath.Clean(filepath.Dir(out)) != filepath.Clean(root) {
		return names
	}
	base := strings.ToLower(filepath.Base(out))
	var keep []string
	for _, n := range names {
		if l := strings.ToLower(n); l != base && l != "~$"+base {
			keep = append(keep, n)
		}
	}
	return keep
}

// ---------------------------------------------------------------- workbook

type warning struct {
	kind, name string
	details    []string
}

type builder struct {
	wb         *excelize.File
	skip       *skipper
	progress   func(string)
	sheetNames map[string]bool // lower-cased names in use
	firstSheet bool
	byName     map[string][]string // filename -> full paths
	nameOrder  []string
	warnings   []warning
	files      int
	skipped    int
}

func newBuilder(skip *skipper, progress func(string)) *builder {
	return &builder{
		wb:         excelize.NewFile(),
		skip:       skip,
		progress:   progress,
		sheetNames: map[string]bool{},
		firstSheet: true,
		byName:     map[string][]string{},
	}
}

// newSheet creates a sheet with a valid, unique version of want and
// returns the name actually used.
func (b *builder) newSheet(want string) (string, error) {
	name := sanitizeSheetName(want)
	base, n := name, 2
	for b.sheetNames[strings.ToLower(name)] {
		suffix := fmt.Sprintf("~%d", n)
		name = truncateRunes(base, 31-len(suffix)) + suffix
		n++
	}
	b.sheetNames[strings.ToLower(name)] = true

	if b.firstSheet {
		// Reuse the default "Sheet1" so the workbook has no empty sheet.
		b.firstSheet = false
		if err := b.wb.SetSheetName("Sheet1", name); err != nil {
			return "", err
		}
	} else if _, err := b.wb.NewSheet(name); err != nil {
		return "", err
	}
	return name, nil
}

func sanitizeSheetName(s string) string {
	s = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`[]:*?/\`, r) {
			return '_'
		}
		return r
	}, s)
	s = strings.Trim(truncateRunes(strings.Trim(s, "'"), 31), "'")
	if strings.TrimSpace(s) == "" {
		s = "Blad"
	}
	return s
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

// rowAdder writes one file row: the open command for path, then parts.
type rowAdder func(path string, parts []string) error

// addSheet creates a sheet (with a valid, unique name based on want) and
// calls fill with a function that appends rows to it.
func (b *builder) addSheet(want string, fill func(add rowAdder) error) error {
	sheet, err := b.newSheet(want)
	if err != nil {
		return fmt.Errorf("tabblad maken voor %q: %w", want, err)
	}
	if sheet != want {
		b.warnings = append(b.warnings, warning{"tabblad hernoemd", want,
			[]string{"tabbladnaam is \"" + sheet + "\" (Excel staat max. 31 tekens toe en geen [ ] : * ? / \\)"}})
	}
	sw, err := b.wb.NewStreamWriter(sheet)
	if err != nil {
		return err
	}
	row := 0
	add := func(path string, parts []string) error {
		cells := make([]interface{}, 0, len(parts)+1)
		cells = append(cells, openCommand(path))
		for _, p := range parts {
			cells = append(cells, p)
		}
		row++
		cell, _ := excelize.CoordinatesToCellName(1, row)
		if err := sw.SetRow(cell, cells); err != nil {
			return err
		}
		b.files++
		if b.files%100 == 0 {
			b.progress(fmt.Sprintf("%d bestanden verwerkt…", b.files))
		}
		name := filepath.Base(path)
		if _, seen := b.byName[name]; !seen {
			b.nameOrder = append(b.nameOrder, name)
		}
		b.byName[name] = append(b.byName[name], path)
		return nil
	}
	if err := fill(add); err != nil {
		return err
	}
	return sw.Flush()
}

// walkInto adds every non-skipped file below dir, with path parts relative
// to relBase.
func (b *builder) walkInto(add rowAdder, dir, relBase string) error {
	return filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			b.warnings = append(b.warnings, warning{"onleesbaar", path, []string{err.Error()}})
			return nil
		}
		if path == dir {
			return nil
		}
		if b.skip.matches(d.Name()) {
			b.skipped++
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(relBase, path)
		if err != nil {
			return err
		}
		return add(path, strings.Split(rel, string(os.PathSeparator)))
	})
}

// addLooseFiles adds the files that sit directly in root.
func (b *builder) addLooseFiles(add rowAdder, root string, names []string) error {
	for _, n := range names {
		if err := add(filepath.Join(root, n), []string{n}); err != nil {
			return err
		}
	}
	return nil
}

func (b *builder) addDuplicateWarnings() {
	for _, name := range b.nameOrder {
		if paths := b.byName[name]; len(paths) > 1 {
			b.warnings = append(b.warnings, warning{"dubbele naam", name, paths})
		}
	}
}

func (b *builder) writeWarnings() error {
	if len(b.warnings) == 0 {
		return nil
	}
	sheet, err := b.newSheet(warningSheetName)
	if err != nil {
		return err
	}
	sw, err := b.wb.NewStreamWriter(sheet)
	if err != nil {
		return err
	}
	if err := sw.SetRow("A1", []interface{}{"Soort", "Naam", "Details / paden"}); err != nil {
		return err
	}
	for i, w := range b.warnings {
		cells := []interface{}{w.kind, w.name}
		for _, d := range w.details {
			cells = append(cells, d)
		}
		cell, _ := excelize.CoordinatesToCellName(1, i+2)
		if err := sw.SetRow(cell, cells); err != nil {
			return err
		}
	}
	return sw.Flush()
}
