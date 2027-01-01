// Package env 是受管环境变量的纯计算 + 进程级套用（本次启用用）。
// 不做任何持久化副作用（那是 internal/platform/* 与 internal/defaults 的事）。
package env

import (
	"os"
	"strings"

	"github.com/becomeless/cc-x/internal/config"
)

// ManagedVals 是受管键 -> 值；空字符串表示「清除该键」。始终包含全部 9 个受管键。
type ManagedVals map[string]string

// ComputeManagedVals 给定配置，算出每个受管键的「设值或清除」。
// 对齐 npm 版 computeManagedVals：有非空值的写原值，否则记空（=清除）。
func ComputeManagedVals(p config.Provider) ManagedVals {
	m := config.GetProviderEnvMap(p)
	vals := make(ManagedVals, len(config.ManagedKeys()))
	for _, k := range config.ManagedKeys() {
		v := m[k]
		if strings.TrimSpace(v) != "" {
			vals[k] = v
		} else {
			vals[k] = ""
		}
	}
	return vals
}

// EffortArgs 返回该配置启动 claude 时要附加的 effort 参数（--effort <档>），无档返回 nil。
//
// 为什么不用环境变量：官方文档（code.claude.com/docs/zh-CN/env-vars）明确
// CLAUDE_CODE_EFFORT_LEVEL 优先于 /effort 和 effortLevel 设置——经环境变量注入会锁死
// 会话内切换（提示 "CLAUDE_CODE_EFFORT_LEVEL=… overrides this session"）。而 --effort 是官方
// 「会话级默认、不持久、可被 /effort 覆盖」的渠道（cli-reference），正合「每配置默认档 + 会话内自由切换」。
// auto 与留空都表示用模型默认，不传参。
func EffortArgs(p config.Provider) []string {
	v := strings.TrimSpace(config.GetProviderEnvMap(p)["CLAUDE_CODE_EFFORT_LEVEL"])
	if v == "" || v == "auto" {
		return nil
	}
	return []string{"--effort", v}
}

// ApplyManaged 把目标配置的受管变量套到当前进程（有值 Setenv、没值 Unsetenv，只动这 9 个）。
// 本次启用用：之后 exec 出的 claude 子进程会继承当前进程环境。对齐 npm 版 applyManagedEnv。
func ApplyManaged(p config.Provider) {
	m := config.GetProviderEnvMap(p)
	for _, k := range config.ManagedKeys() {
		v := m[k]
		if strings.TrimSpace(v) != "" {
			_ = os.Setenv(k, v)
		} else {
			_ = os.Unsetenv(k)
		}
	}
}

// modelTiers 是四个模型档位名（Claude Code 的档位别名）。--model / --subagent-model 只接受这四个。
//
// 命令行只选用哪个档位，绝不改档位对应的模型：档位 → 模型的映射就是配置里的四个
// ANTHROPIC_DEFAULT_*_MODEL，要换模型去编辑配置。（以前 --model <模型名> 会把四个档位和子代理全改成
// 同一个模型——官方账号下 Fable 档被改掉后，Claude Code 会报 "Your model policy only allows Fable" 并停住。）
// 与 knownKeys 同理不导出，避免被外部改动。
var modelTiers = []string{"opus", "sonnet", "haiku", "fable"}

// tierSpace 是 NormalizeTier 剥离的首尾空白，只认 ASCII 空白；大小写同样只折叠 A-Z。不做 Unicode 处理
// 是为了与 npm 版 normalizeTier 逐字一致——Go 的 TrimSpace/ToLower 与 JS 的 trim()/toLowerCase()
// 对非 ASCII 字符的规则并不相同。
const tierSpace = " \t\n\v\f\r"

// NormalizeTier 把命令行给的档位名规范化：去首尾空白、忽略大小写。不是四个档位之一返回 ok=false。
func NormalizeTier(v string) (string, bool) {
	t := strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}, strings.Trim(v, tierSpace))
	for _, tier := range modelTiers {
		if t == tier {
			return tier, true
		}
	}
	return "", false
}

// ModelArgs 返回启动 claude 时的档位参数（--model <档>），没选档返回 nil。
//
// 为什么走启动参数、不设置环境变量：命令行只选用哪个档位，不改档位对应的模型（见 modelTiers）。
// 四个 ANTHROPIC_DEFAULT_*_MODEL 原样来自配置（官方账号下映射表为空，就是 Claude Code 自己的默认），
// claude 拿 --model <档> 去查这张表——官方与第三方行为一致。
// 必须排在用户透传参数（-- 之后）前面：用户显式传的 --model 仍然优先。
func ModelArgs(tier string) []string {
	if tier == "" {
		return nil
	}
	return []string{"--model", tier}
}

// ApplySubagentTier 在 ApplyManaged 之后调用（本次启用的临时覆盖，不落盘）：只把子代理变量
// CLAUDE_CODE_SUBAGENT_MODEL 设成档位名，Claude Code 按配置的档位映射解析它。四个档位变量不动。
func ApplySubagentTier(tier string) {
	if tier != "" {
		_ = os.Setenv("CLAUDE_CODE_SUBAGENT_MODEL", tier)
	}
}

// ResolveEffortArgs 返回启动 claude 时的 effort 参数：显式覆盖（--effort）优先于配置里的档位。
// override 为空 → 退回 EffortArgs(p)；override 为 "auto" → 不传（用模型默认）。
func ResolveEffortArgs(p config.Provider, override string) []string {
	o := strings.TrimSpace(override)
	switch o {
	case "":
		return EffortArgs(p)
	case "auto":
		return nil
	default:
		return []string{"--effort", o}
	}
}
