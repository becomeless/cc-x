package launch

import "testing"

func TestUnsafeCmdArg(t *testing.T) {
	safe := [][]string{
		nil,
		{"--effort", "low"},
		{"-p", `请读取 D:\scratch\task.txt 并严格照做`, "--name", "w1"}, // 空格、中文、反斜杠都可以
	}
	for _, a := range safe {
		if bad, ok := UnsafeCmdArg(a); !ok {
			t.Fatalf("%v 应安全，却拒绝了 %q", a, bad)
		}
	}
	unsafe := []string{`x"&calc`, "a&b", "a|b", "a<b", "a>b", "a^b", "%ANTHROPIC_AUTH_TOKEN%", "line1\nline2", "line1\rline2", `say "hi"`}
	for _, u := range unsafe {
		if _, ok := UnsafeCmdArg([]string{"ok", u}); ok {
			t.Fatalf("%q 应被拒绝", u)
		}
	}
}
