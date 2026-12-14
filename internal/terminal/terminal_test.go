package terminal

import (
	"reflect"
	"testing"
)

func TestTerminalArgv(t *testing.T) {
	for _, c := range []struct {
		in   string
		want []string
	}{
		{"", nil},
		{"  ", nil},
		{"wt.exe", []string{"wt.exe"}},
		{"alacritty -e", []string{"alacritty", "-e"}},
		{`"C:\Program Files\Windows Terminal\wt.exe" -w 0`, []string{`C:\Program Files\Windows Terminal\wt.exe`, "-w", "0"}},
		{`open -a iTerm`, []string{"open", "-a", "iTerm"}},
		{`wezterm start --`, []string{"wezterm", "start", "--"}},
	} {
		if got := terminalArgv(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("terminalArgv(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
