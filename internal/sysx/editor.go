package sysx

import (
	"os"
	"os/exec"
	"strings"
)

func splitCommand(s string) (string, []string) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	if st, err := os.Stat(s); err == nil && !st.IsDir() {
		return s, nil
	}
	if s[0] == '"' {
		if i := strings.Index(s[1:], `"`); i >= 0 {
			return s[1 : 1+i], strings.Fields(s[2+i:])
		}
	}
	f := strings.Fields(s)
	return f[0], f[1:]
}

func RunEditor(editor, path string) error {
	prog, args := splitCommand(editor)
	if prog == "" {
		prog = "notepad.exe"
	}
	exe, err := exec.LookPath(prog)
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, append(args, path)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}
