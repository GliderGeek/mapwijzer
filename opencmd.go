package main

import (
	"runtime"
	"strings"
)

// openCommand returns a shell command that opens path with the default
// application on the platform this program is running on.
func openCommand(path string) string {
	return openCommandFor(runtime.GOOS, path)
}

func openCommandFor(goos, path string) string {
	switch goos {
	case "windows":
		// PowerShell: inside single quotes only ' needs escaping (as '').
		// -LiteralPath prevents [ ] in names being treated as wildcards.
		return "Invoke-Item -LiteralPath '" + strings.ReplaceAll(path, "'", "''") + "'"
	case "darwin":
		return "open " + posixQuote(path)
	default:
		return "xdg-open " + posixQuote(path)
	}
}

// posixQuote quotes s for POSIX shells, like Python's shlex.quote.
func posixQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
