package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/becomeless/cc-x/internal/config"
	"github.com/becomeless/cc-x/internal/i18n"
)

func TestParseArgsSessionExtensions(t *testing.T) {
	o, err := parseArgs([]string{"DeepSeek 2", "-s", "-q", "--model", "opus", "--subagent-model=haiku", "--effort", "low",
		"--", "--name", "w1", "--worktree", "x", "任务 文字"})
	if err != nil {
		t.Fatal(err)
	}
	if o.name != "DeepSeek 2" || !o.session || !o.quiet || o.model != "opus" || o.subagentModel != "haiku" || o.effort != "low" {
		t.Fatalf("选项解析不对：%+v", o)
	}
	want := []string{"--name", "w1", "--worktree", "x", "任务 文字"}
	if !reflect.DeepEqual(o.passthrough, want) {
		t.Fatalf("-- 之后应原样透传（含看起来像选项的）：%v", o.passthrough)
	}
}

// --model / --subagent-model 只接受四个档位名：每个档位都合法，`--opt v` 与 `--opt=v` 两种写法都行，
// 忽略大小写和首尾空白（规范化成小写档位名）。
func TestParseArgsModelTiers(t *testing.T) {
	for _, tier := range []string{"opus", "sonnet", "haiku", "fable"} {
		for _, flag := range []string{"--model", "--subagent-model"} {
			for _, argv := range [][]string{
				{"p", "-s", flag, tier},
				{"p", "-s", flag + "=" + tier},
				{"p", "-s", flag, " \t" + strings.ToUpper(tier) + " \n"},
			} {
				o, err := parseArgs(argv)
				if err != nil {
					t.Fatalf("%v 应合法：%v", argv, err)
				}
				if (o.model != "" && o.model != tier) || (o.subagentModel != "" && o.subagentModel != tier) {
					t.Fatalf("%v 应规范化成档位名 %q：model=%q subagentModel=%q", argv, tier, o.model, o.subagentModel)
				}
			}
		}
	}
	// 没给就是空串（行为与以前完全一样：不传参、不动环境变量）
	o, err := parseArgs([]string{"p", "-s"})
	if err != nil || o.model != "" || o.subagentModel != "" {
		t.Fatalf("没给 --model / --subagent-model 应为空：%+v %v", o, err)
	}
}

// 填了四个档位以外的值（包括完整模型名）一律报错，且排在「必须配合 -s」之前；文案按界面语言出。
func TestParseArgsRejectsModelNames(t *testing.T) {
	bad := []string{"claude-opus-5-6", "deepseek-v4-pro", "glm-5.2", "opusplan", "default", "sonnet[1m]"}
	for _, flag := range []string{"--model", "--subagent-model"} {
		for _, v := range bad {
			for _, argv := range [][]string{
				{"p", "-s", flag, v},
				{"p", "-s", flag + "=" + v},
				{"p", flag, v}, // 不带 -s：先报档位错误（与 npm 版一致）
			} {
				_, err := parseArgs(argv)
				if err == nil {
					t.Fatalf("%v 应报错（只接受档位名，不接受模型名）", argv)
				}
				// 说清：哪个选项、收到了什么、只能填哪四个档位、每档的模型在配置里改
				for _, want := range []string{flag, v, "opus|sonnet|haiku|fable", "配置里改"} {
					if !strings.Contains(err.Error(), want) {
						t.Fatalf("%v 的报错应含 %q，got %q", argv, want, err.Error())
					}
				}
			}
		}
	}

	// 文案走 i18n：main 在打印前定好语言，usageError 到那时才翻译
	i18n.SetLang(config.LangEN)
	defer i18n.SetLang(config.LangZH)
	_, err := parseArgs([]string{"p", "-s", "--model", "claude-opus-5-6"})
	if err == nil || !strings.Contains(err.Error(), "takes a tier name only — opus|sonnet|haiku|fable (got: claude-opus-5-6)") {
		t.Fatalf("英文文案不对，got %v", err)
	}
}

// 启动参数的顺序：xx 自己加的（--effort、--model <档>）在前，用户透传（-- 之后）在后——
// 透传里的 --model / --effort 排在后面、仍然优先。
func TestSessionArgsOrder(t *testing.T) {
	maxEffort := config.Provider{Name: "x", Env: map[string]string{"CLAUDE_CODE_EFFORT_LEVEL": "max"}}
	cases := []struct {
		name string
		p    config.Provider
		o    options
		want []string
	}{
		{"都没给：与以前完全一样", maxEffort, options{passthrough: []string{"-p", "hi"}}, []string{"--effort", "max", "-p", "hi"}},
		{"配置里没有 effort", config.Provider{Name: "x"}, options{model: "fable"}, []string{"--model", "fable"}},
		{"effort 覆盖 -> 档位 -> 透传", maxEffort, options{effort: "low", model: "opus", passthrough: []string{"-p", "hi"}},
			[]string{"--effort", "low", "--model", "opus", "-p", "hi"}},
		{"effort auto 不传", maxEffort, options{effort: "auto", model: "sonnet", passthrough: []string{"x"}},
			[]string{"--model", "sonnet", "x"}},
		{"透传的同名参数排在后面", maxEffort, options{model: "opus", passthrough: []string{"--model", "haiku", "--effort", "high"}},
			[]string{"--effort", "max", "--model", "opus", "--model", "haiku", "--effort", "high"}},
	}
	for _, c := range cases {
		if got := sessionArgs(c.p, c.o); !reflect.DeepEqual(got, c.want) {
			t.Fatalf("%s：got %v，want %v", c.name, got, c.want)
		}
	}
}

func TestParseArgsDoubleDashSwallowsXXFlags(t *testing.T) {
	// -- 之后的 -s / --lang 是 claude 的参数，xx 不能解析它们
	o, err := parseArgs([]string{"p", "-s", "--", "-s", "--lang", "xx"})
	if err != nil {
		t.Fatal(err)
	}
	if o.lang != "" || !reflect.DeepEqual(o.passthrough, []string{"-s", "--lang", "xx"}) {
		t.Fatalf("%+v", o)
	}
}

func TestParseArgsRequiresSession(t *testing.T) {
	for _, argv := range [][]string{
		{"p", "--model", "opus"},
		{"p", "--subagent-model", "haiku"},
		{"p", "--effort", "low"},
		{"p", "-q"},
		{"p", "--", "x"},
	} {
		if _, err := parseArgs(argv); err == nil || !strings.Contains(err.Error(), "-s") {
			t.Fatalf("%v 不带 -s 应报错，got %v", argv, err)
		}
	}
}

func TestParseArgsEffortAndCheck(t *testing.T) {
	if _, err := parseArgs([]string{"p", "-s", "--effort", "bogus"}); err == nil {
		t.Fatal("非法 effort 应报错")
	}
	for _, e := range []string{"auto", "low", "medium", "high", "xhigh", "max", "ultracode"} {
		if _, err := parseArgs([]string{"p", "-s", "--effort", e}); err != nil {
			t.Fatalf("%s 应合法：%v", e, err)
		}
	}
	if _, err := parseArgs([]string{"p", "--check", "-s"}); err == nil {
		t.Fatal("--check 与 -s 不能同用")
	}
	if o, err := parseArgs([]string{"--check"}); err != nil || !o.check || o.name != "" {
		t.Fatalf("--check 可不带名字（校验默认配置）：%+v %v", o, err)
	}
	if _, err := parseArgs([]string{"-s", "--model"}); err == nil {
		t.Fatal("--model 缺值应报错")
	}
}

func TestParseArgsDoubleDashIsNotAValue(t *testing.T) {
	// `xx -s --model -- glm`：-- 是透传分隔符，不能被当成 --model 的值
	if _, err := parseArgs([]string{"-s", "--model", "--", "glm"}); err == nil || !strings.Contains(err.Error(), "requires a value") {
		t.Fatalf("--model 后紧跟 -- 应报缺值，got %v", err)
	}
	// 空值（--effort= / --model=）报错，不当作没给（与 npm 版一致）
	for _, a := range []string{"--effort=", "--model=", "--subagent-model=  "} {
		if _, err := parseArgs([]string{"p", "-s", a}); err == nil {
			t.Fatalf("%q 应报错", a)
		}
	}
	// 分开传的空值同样报错（审查发现过 Go 版静默放过）
	for _, k := range []string{"--model", "--subagent-model", "--effort"} {
		for _, v := range []string{"", "  "} {
			if _, err := parseArgs([]string{"p", "-s", k, v}); err == nil || !strings.Contains(err.Error(), "requires a value") {
				t.Fatalf("%s %q 应报缺值，got %v", k, v, err)
			}
		}
	}
}

func TestNormalizeHost(t *testing.T) {
	cases := map[string]string{
		"https://API.DeepSeek.com/anthropic":      "api.deepseek.com",
		"https://api.example.com:443/x":           "api.example.com",
		"http://api.example.com:80":               "api.example.com",
		"https://api.example.com:8443/x":          "api.example.com:8443",
		"https://user:pass@api.example.com/x?k=v": "api.example.com", // 不含 userinfo / 路径 / 查询串
		"":          "",
		"not a url": "",
	}
	for in, want := range cases {
		if got := normalizeHost(in); got != want {
			t.Fatalf("normalizeHost(%q)=%q want %q", in, got, want)
		}
	}
}

func TestBuildListEntriesNeverContainsKeys(t *testing.T) {
	const secret = "sk-SECRET-should-never-appear"
	store := &config.Store{
		Current: "A",
		Providers: []config.Provider{
			{Name: "官方", Builtin: "official", Env: map[string]string{}},
			{Name: "A", Note: "公司账号", Env: map[string]string{
				"ANTHROPIC_BASE_URL":           "https://user:" + secret + "@API.Example.com/anthropic?key=" + secret,
				"ANTHROPIC_AUTH_TOKEN":         secret,
				"ANTHROPIC_API_KEY":            secret,
				"ANTHROPIC_DEFAULT_OPUS_MODEL": "m-main",
				"CLAUDE_CODE_EFFORT_LEVEL":     "max",
				"CLAUDE_CODE_SUBAGENT_MODEL":   "m-sub",
			}},
		},
	}
	entries := buildListEntries(store)
	b, err := json.Marshal(entries)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), secret) {
		t.Fatalf("清单 JSON 不得含密钥：%s", b)
	}
	if len(entries) != 2 {
		t.Fatalf("应有 2 条：%d", len(entries))
	}
	off, a := entries[0], entries[1]
	if !off.Official || off.HasKey || off.Host != "" {
		t.Fatalf("官方档：official=true hasKey=false host 空：%+v", off)
	}
	if !a.HasKey || a.Host != "api.example.com" || !a.Default || a.OpusModel != "m-main" || a.Effort != "max" || a.SubagentModel != "m-sub" || a.Note != "公司账号" {
		t.Fatalf("第三方配置字段不对：%+v", a)
	}
}

// ── 端到端：真跑一遍 main() → launchSession → claude ────────────────────────────────

// TestMain 让测试可执行文件兼演端到端用例（TestLaunchSessionEndToEnd）里的两个角色，都靠环境变量/文件名识别：
//   - 带 XX_E2E=xx 启动：直接跑 main()，走真实的参数解析 → dispatch → launchSession；
//   - 可执行文件名是 claude / claude.exe（被复制到 PATH 上的那份）：当假 claude，
//     把收到的参数和模型相关环境变量写进 XX_E2E_OUT 指的文件。
//
// 这样测试里不用另外编译 xx；Unix 上也绕开了 launchSession 的 syscall.Exec 会把测试进程本身替换掉的问题。
func TestMain(m *testing.M) {
	switch {
	case isFakeClaude():
		os.Exit(fakeClaude())
	case os.Getenv("XX_E2E") == "xx":
		main() // 只有 --help / --version 会返回
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func isFakeClaude() bool {
	b := filepath.Base(os.Args[0])
	return b == "claude" || b == "claude.exe"
}

// modelEnvKeys 是端到端用例核对的模型相关环境变量：四个档位 + 子代理。
var modelEnvKeys = []string{
	"ANTHROPIC_DEFAULT_OPUS_MODEL", "ANTHROPIC_DEFAULT_SONNET_MODEL",
	"ANTHROPIC_DEFAULT_HAIKU_MODEL", "ANTHROPIC_DEFAULT_FABLE_MODEL",
	"CLAUDE_CODE_SUBAGENT_MODEL",
}

// claudeReport 是假 claude 的输出：args 逐个一行，后面是模型相关环境变量（没设置的写 <unset>）。
// 期望值也用它拼。对齐 npm 版 src/cli.test.ts 的 report。
func claudeReport(args []string, lookup func(string) string) string {
	var b strings.Builder
	for _, a := range args {
		fmt.Fprintf(&b, "ARG %s\n", a)
	}
	for _, k := range modelEnvKeys {
		v := lookup(k)
		if v == "" {
			v = "<unset>"
		}
		fmt.Fprintf(&b, "ENV %s %s\n", k, v)
	}
	return b.String()
}

func fakeClaude() int {
	if err := os.WriteFile(os.Getenv("XX_E2E_OUT"), []byte(claudeReport(os.Args[1:], os.Getenv)), 0o644); err != nil {
		return 2
	}
	return 0
}

// TestLaunchSessionEndToEnd 端到端：store 指向临时目录、PATH 里只有假 claude，真跑一遍
// main() → launchSession → claude，核对 claude 收到的启动参数和模型相关环境变量。
// 单元测试只能证明各个函数自己是对的；有没有接上（launchSession 调没调、参数传没传下去）靠这里。
func TestLaunchSessionEndToEnd(t *testing.T) {
	dir := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	self, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	// PATH 上唯一的 claude = 本测试可执行文件的副本（被 xx 启动后按文件名认出自己是假 claude，见 TestMain）。
	// 绝不会启动真的 Claude Code。
	fake := filepath.Join(dir, "claude")
	if runtime.GOOS == "windows" {
		fake += ".exe"
	}
	if err := os.WriteFile(fake, self, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	out := filepath.Join(dir, "claude-out.txt")
	t.Setenv("XX_E2E_OUT", out)

	third := map[string]string{
		"ANTHROPIC_DEFAULT_OPUS_MODEL": "m-opus", "ANTHROPIC_DEFAULT_SONNET_MODEL": "m-sonnet",
		"ANTHROPIC_DEFAULT_HAIKU_MODEL": "m-haiku", "ANTHROPIC_DEFAULT_FABLE_MODEL": "m-fable",
		"CLAUDE_CODE_SUBAGENT_MODEL": "sonnet", "CLAUDE_CODE_EFFORT_LEVEL": "high",
	}
	official := config.Provider{Name: "Official", Builtin: "official", Env: map[string]string{}}
	store := &config.Store{Current: official.Name, Providers: []config.Provider{official, {Name: "Third", Env: third}}}
	if err := config.Save(config.StorePaths{Dir: dir, File: filepath.Join(dir, "providers.json")}, store); err != nil {
		t.Fatal(err)
	}
	want := func(args []string, env map[string]string) string {
		return claudeReport(args, func(k string) string { return env[k] })
	}
	thirdWithSub := func(sub string) map[string]string {
		e := maps.Clone(third)
		e["CLAUDE_CODE_SUBAGENT_MODEL"] = sub
		return e
	}
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"官方 --model fable：只传档位；映射表为空，四个档位变量都不设",
			[]string{"Official", "-s", "--model", "fable"},
			want([]string{"--model", "fable"}, nil)},
		{"官方 --subagent-model：只设子代理变量；透传的 --model 排在后面",
			[]string{"Official", "-s", "--model", "sonnet", "--subagent-model", "haiku", "--", "--model", "opus", "-p", "hi there"},
			want([]string{"--model", "sonnet", "--model", "opus", "-p", "hi there"}, map[string]string{"CLAUDE_CODE_SUBAGENT_MODEL": "haiku"})},
		{"第三方 --model opus：四个档位变量等于配置，子代理变量也照配置",
			[]string{"Third", "-s", "--model", "opus"},
			want([]string{"--effort", "high", "--model", "opus"}, third)},
		{"第三方 --subagent-model haiku：只动子代理变量，haiku 档不变",
			[]string{"Third", "-s", "--subagent-model", "haiku"},
			want([]string{"--effort", "high"}, thirdWithSub("haiku"))},
		{"第三方全给：--effort、--model 在前，透传在后",
			[]string{"Third", "-s", "--model", "opus", "--subagent-model", "fable", "--effort", "low", "--", "--model", "haiku", "-p", "hi there"},
			want([]string{"--effort", "low", "--model", "opus", "--model", "haiku", "-p", "hi there"}, thirdWithSub("fable"))},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			os.Remove(out)
			cmd := exec.Command(exe, append([]string{"--store-dir", dir}, c.args...)...)
			cmd.Env = append(os.Environ(), "XX_E2E=xx")
			if b, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("xx 运行失败：%v\n%s", err, b)
			}
			got, err := os.ReadFile(out)
			if err != nil {
				t.Fatalf("假 claude 没被启动：%v", err)
			}
			if string(got) != c.want {
				t.Fatalf("claude 收到：\n%s\n应为：\n%s", got, c.want)
			}
		})
	}
}
