package main

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/becomeless/cc-x/internal/config"
)

func TestParseArgsSessionExtensions(t *testing.T) {
	o, err := parseArgs([]string{"DeepSeek 2", "-s", "-q", "--model", "m1", "--subagent-model=sub", "--effort", "low",
		"--", "--name", "w1", "--worktree", "x", "任务 文字"})
	if err != nil {
		t.Fatal(err)
	}
	if o.name != "DeepSeek 2" || !o.session || !o.quiet || o.model != "m1" || o.subagentModel != "sub" || o.effort != "low" {
		t.Fatalf("选项解析不对：%+v", o)
	}
	want := []string{"--name", "w1", "--worktree", "x", "任务 文字"}
	if !reflect.DeepEqual(o.passthrough, want) {
		t.Fatalf("-- 之后应原样透传（含看起来像选项的）：%v", o.passthrough)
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
		{"p", "--model", "m"},
		{"p", "--subagent-model", "m"},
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
