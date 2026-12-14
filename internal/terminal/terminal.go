package terminal

import "strings"

// terminalArgv splits a terminal setting into the program and its own
// arguments, keeping quoted parts together, so a path with spaces works:
// `"C:\Program Files\Windows Terminal\wt.exe"` or `kitty -e`.
func terminalArgv(s string) []string {
	var args []string
	var word strings.Builder
	quote := rune(0)
	started := false
	for _, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				word.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote = r
			started = true
		case r == ' ' || r == '\t':
			if started {
				args = append(args, word.String())
				word.Reset()
				started = false
			}
		default:
			word.WriteRune(r)
			started = true
		}
	}
	if started {
		args = append(args, word.String())
	}
	return args
}
