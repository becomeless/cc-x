package env

import (
	"os"
	"reflect"
	"testing"

	"github.com/becomeless/cc-x/internal/config"
)

func TestComputeManagedVals(t *testing.T) {
	p := config.Provider{Name: "x", Env: map[string]string{
		"ANTHROPIC_BASE_URL":   "https://e.x",
		"ANTHROPIC_AUTH_TOKEN": "  ", // 仅空白 -> 视为清除
		"ANTHROPIC_API_KEY":    "k",
		// CLAUDE_CODE_EFFORT_LEVEL 刻意不在受管键里：effort 走 --effort 启动参数，不再注入环境变量。
		"CLAUDE_CODE_EFFORT_LEVEL": "max",
	}}
	vals := ComputeManagedVals(p)
	if len(vals) != len(config.ManagedKeys()) {
		t.Fatalf("应含全部 %d 键，got %d", len(config.ManagedKeys()), len(vals))
	}
	if vals["ANTHROPIC_BASE_URL"] != "https://e.x" || vals["ANTHROPIC_API_KEY"] != "k" {
		t.Fatalf("有值键未保留：%+v", vals)
	}
	if _, ok := vals["CLAUDE_CODE_EFFORT_LEVEL"]; ok {
		t.Fatalf("effort 不应出现在受管 vals 里（改走 --effort）：%+v", vals)
	}
	for _, k := range []string{"ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_DEFAULT_OPUS_MODEL", "ANTHROPIC_DEFAULT_SONNET_MODEL", "ANTHROPIC_DEFAULT_HAIKU_MODEL"} {
		if vals[k] != "" {
			t.Fatalf("空/缺键应为清除(\"\")，%s=%q", k, vals[k])
		}
	}
}

func TestEffortArgs(t *testing.T) {
	cases := []struct {
		env  map[string]string
		want []string
	}{
		{map[string]string{"CLAUDE_CODE_EFFORT_LEVEL": "max"}, []string{"--effort", "max"}},
		{map[string]string{"CLAUDE_CODE_EFFORT_LEVEL": "  high  "}, []string{"--effort", "high"}}, // trim
		{map[string]string{"CLAUDE_CODE_EFFORT_LEVEL": "auto"}, nil},                              // auto=模型默认，不传参
		{map[string]string{"CLAUDE_CODE_EFFORT_LEVEL": "  "}, nil},                                // 留空=不设
		{map[string]string{}, nil},
	}
	for _, c := range cases {
		got := EffortArgs(config.Provider{Name: "x", Env: c.env})
		if !reflect.DeepEqual(got, c.want) {
			t.Fatalf("EffortArgs(%v)=%v，want %v", c.env, got, c.want)
		}
	}
}

func TestApplyManaged(t *testing.T) {
	// 预置一个受管键，验证目标配置没用它时会被清除。
	os.Setenv("ANTHROPIC_AUTH_TOKEN", "stale")
	defer os.Unsetenv("ANTHROPIC_AUTH_TOKEN")
	defer os.Unsetenv("ANTHROPIC_BASE_URL")

	ApplyManaged(config.Provider{Name: "x", Env: map[string]string{"ANTHROPIC_BASE_URL": "https://e.x"}})

	if got := os.Getenv("ANTHROPIC_BASE_URL"); got != "https://e.x" {
		t.Fatalf("BASE_URL 应被设置，got %q", got)
	}
	if _, ok := os.LookupEnv("ANTHROPIC_AUTH_TOKEN"); ok {
		t.Fatalf("AUTH_TOKEN 应被清除")
	}
}

func TestApplyModelOverride(t *testing.T) {
	keys := append([]string{"CLAUDE_CODE_SUBAGENT_MODEL"}, tierModelKeys...)
	reset := func() {
		for _, k := range keys {
			t.Setenv(k, "orig") // 注册还原；随后各用例自行改值
		}
	}

	reset()
	ApplyModelOverride("m1", "")
	for _, k := range keys {
		if os.Getenv(k) != "m1" {
			t.Fatalf("-model 应覆盖四档位与子代理：%s=%q", k, os.Getenv(k))
		}
	}

	reset()
	ApplyModelOverride("", "sub")
	if os.Getenv("ANTHROPIC_DEFAULT_HAIKU_MODEL") != "sub" || os.Getenv("CLAUDE_CODE_SUBAGENT_MODEL") != "sub" {
		t.Fatalf("-subagent-model 应换 haiku 档和子代理")
	}
	for _, k := range []string{"ANTHROPIC_DEFAULT_OPUS_MODEL", "ANTHROPIC_DEFAULT_SONNET_MODEL", "ANTHROPIC_DEFAULT_FABLE_MODEL"} {
		if os.Getenv(k) != "orig" {
			t.Fatalf("-subagent-model 不应动主会话档位：%s=%q", k, os.Getenv(k))
		}
	}

	reset()
	ApplyModelOverride("main", "sub")
	if os.Getenv("ANTHROPIC_DEFAULT_OPUS_MODEL") != "main" || os.Getenv("ANTHROPIC_DEFAULT_HAIKU_MODEL") != "sub" || os.Getenv("CLAUDE_CODE_SUBAGENT_MODEL") != "sub" {
		t.Fatalf("两者都给：主档位用 model，haiku 与子代理用 subagent")
	}

	reset()
	ApplyModelOverride("  ", "")
	if os.Getenv("ANTHROPIC_DEFAULT_OPUS_MODEL") != "orig" {
		t.Fatalf("空白值应视为未给")
	}
}

func TestResolveEffortArgs(t *testing.T) {
	p := config.Provider{Name: "x", Env: map[string]string{"CLAUDE_CODE_EFFORT_LEVEL": "max"}}
	if got := ResolveEffortArgs(p, ""); !reflect.DeepEqual(got, []string{"--effort", "max"}) {
		t.Fatalf("无覆盖应沿用配置：%v", got)
	}
	if got := ResolveEffortArgs(p, "low"); !reflect.DeepEqual(got, []string{"--effort", "low"}) {
		t.Fatalf("显式覆盖应优先：%v", got)
	}
	if got := ResolveEffortArgs(p, "auto"); got != nil {
		t.Fatalf("auto 不应传参：%v", got)
	}
}
