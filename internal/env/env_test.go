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

// tierKeys 是四个档位变量，顺序同 modelTiers（opus/sonnet/haiku/fable）。
var tierKeys = []string{
	"ANTHROPIC_DEFAULT_OPUS_MODEL",
	"ANTHROPIC_DEFAULT_SONNET_MODEL",
	"ANTHROPIC_DEFAULT_HAIKU_MODEL",
	"ANTHROPIC_DEFAULT_FABLE_MODEL",
}

// staleManaged 把全部受管键预置成陈旧值（测试结束由 t.Setenv 还原）：
// 目标配置没用到的键必须被清掉，而不是残留。
func staleManaged(t *testing.T) {
	t.Helper()
	for _, k := range config.ManagedKeys() {
		t.Setenv(k, "stale")
	}
}

// 档位名规范化：四个档位都合法，忽略大小写与首尾空白；模型名等其它值一律不合法。
// 用例与 npm 版 session.test.ts 的 normalizeTier 表逐条相同（两版行为必须一致）。
func TestNormalizeTier(t *testing.T) {
	valid := map[string]string{
		"opus": "opus", "sonnet": "sonnet", "haiku": "haiku", "fable": "fable",
		"Opus": "opus", "OPUS": "opus", "sOnNeT": "sonnet", "FABLE": "fable", // 忽略大小写
		" opus": "opus", "opus ": "opus", "\thaiku\n": "haiku", " \r\n\v\ffable \t": "fable", "  Fable  ": "fable", // 去首尾空白
	}
	for in, want := range valid {
		if got, ok := NormalizeTier(in); !ok || got != want {
			t.Errorf("NormalizeTier(%q)=(%q,%v)，want (%q,true)", in, got, ok, want)
		}
	}
	invalid := []string{
		"claude-opus-5-6", "deepseek-v4-pro", "glm-5.2", "mimo-v2.5-pro", // 完整模型名：要换模型去配置里改
		"opusplan", "default", "inherit", // Claude Code 的其它别名，不属于配置的四个档位
		"sonnet[1m]", "opus extra", "opu", "opusx", "opus,", "o-pus", "opus_", // 形近但不是档位名
		"", "   ", "\t\n", // 空（缺值/空值另有 "requires a value" 检查，这里也不是档位）
		"opus\u00a0", "\u0085opus", "\ufeffopus", // 非 ASCII 空白不剥离（只认 ASCII 空白，两版一致）
		"ha\u0130ku", "opus\u017f", // 非 ASCII 字母不做大小写折叠
	}
	for _, in := range invalid {
		if got, ok := NormalizeTier(in); ok {
			t.Errorf("NormalizeTier(%q) 不应合法，got %q", in, got)
		}
	}
}

// 选档位不改任何环境变量：四个 ANTHROPIC_DEFAULT_*_MODEL 逐个等于配置里的值，官方档（映射表为空）则全部清除。
// 这是本次修复的核心——以前 --model <名> 会把它们全改成同一个模型，官方账号下 Fable 档因此被顶掉。
func TestTierSelectKeepsTierModels(t *testing.T) {
	staleManaged(t)
	third := config.Provider{Name: "x", Env: map[string]string{
		"ANTHROPIC_DEFAULT_OPUS_MODEL":   "m-opus",
		"ANTHROPIC_DEFAULT_SONNET_MODEL": "m-sonnet",
		"ANTHROPIC_DEFAULT_HAIKU_MODEL":  "m-haiku", // fable 留空 -> 应被清除
		"CLAUDE_CODE_SUBAGENT_MODEL":     "haiku",
	}}
	official := config.Provider{Name: "官方", Builtin: "official", Env: map[string]string{}}
	cases := []struct {
		p    config.Provider
		want []string // 四个档位变量应有的值，顺序同 tierKeys
	}{
		{third, []string{"m-opus", "m-sonnet", "m-haiku", ""}},
		{official, []string{"", "", "", ""}},
	}
	for _, c := range cases {
		for _, tier := range modelTiers {
			ApplyManaged(c.p)
			ApplySubagentTier("")   // 没给 --subagent-model：子代理变量也原样来自配置
			args := ModelArgs(tier) // 先产生启动参数、再查环境变量：ModelArgs 若顺手改了环境，下面就会发现
			for i, k := range tierKeys {
				if got := os.Getenv(k); got != c.want[i] {
					t.Fatalf("%s 选 %s 档后 %s=%q，应与配置一致（%q）", c.p.Name, tier, k, got, c.want[i])
				}
			}
			if got := os.Getenv("CLAUDE_CODE_SUBAGENT_MODEL"); got != c.p.Env["CLAUDE_CODE_SUBAGENT_MODEL"] {
				t.Fatalf("%s 选 %s 档不应动子代理变量：CLAUDE_CODE_SUBAGENT_MODEL=%q", c.p.Name, tier, got)
			}
			if !reflect.DeepEqual(args, []string{"--model", tier}) {
				t.Fatalf("--model %s 应只产生启动参数，got %v", tier, args)
			}
		}
	}
	if ModelArgs("") != nil {
		t.Fatalf("没选档不应传参：%v", ModelArgs(""))
	}
}

// --subagent-model 只动子代理这一个变量，设成的是档位名（不是该档位的模型名）；四个档位变量与其余受管键不动。
func TestApplySubagentTier(t *testing.T) {
	staleManaged(t)
	third := config.Provider{Name: "x", Env: map[string]string{
		"ANTHROPIC_DEFAULT_OPUS_MODEL":   "m-opus",
		"ANTHROPIC_DEFAULT_SONNET_MODEL": "m-sonnet",
		"ANTHROPIC_DEFAULT_HAIKU_MODEL":  "m-haiku",
		"ANTHROPIC_DEFAULT_FABLE_MODEL":  "m-fable",
	}}
	official := config.Provider{Name: "官方", Builtin: "official", Env: map[string]string{}}
	for _, p := range []config.Provider{third, official} {
		for _, tier := range modelTiers {
			ApplyManaged(p)
			ApplySubagentTier(tier)
			for _, k := range config.ManagedKeys() {
				want := p.Env[k] // 没给 --subagent-model 时的值：ApplyManaged 的结果
				if k == "CLAUDE_CODE_SUBAGENT_MODEL" {
					want = tier
				}
				if got := os.Getenv(k); got != want {
					t.Fatalf("%s 用 --subagent-model %s 后 %s=%q，应仍为 %q（只该动 CLAUDE_CODE_SUBAGENT_MODEL）", p.Name, tier, k, got, want)
				}
			}
		}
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
