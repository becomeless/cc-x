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

// tierModelKeys 是四个模型档位变量（opus/sonnet/haiku/fable → 供应商真实模型名的映射）。
var tierModelKeys = []string{
	"ANTHROPIC_DEFAULT_OPUS_MODEL",
	"ANTHROPIC_DEFAULT_SONNET_MODEL",
	"ANTHROPIC_DEFAULT_HAIKU_MODEL",
	"ANTHROPIC_DEFAULT_FABLE_MODEL",
}

// ApplyModelOverride 在 ApplyManaged 之后调用（本次启用的临时覆盖，不落盘）：
//   - model 非空：四个档位和子代理（CLAUDE_CODE_SUBAGENT_MODEL）都换成它——「整个会话都走这个模型」；
//   - subagent 非空：只把子代理和 haiku 档换成它，主会话模型不动。用于「主模型推理强但不会看图，子代理要看图」。
//
// 两者都给时，先套 model 再套 subagent（subagent 覆盖子代理与 haiku 档）。model 会无条件设置四个档位和子代理（都是受管键）；subagent 只设子代理与 haiku 档。
func ApplyModelOverride(model, subagent string) {
	if m := strings.TrimSpace(model); m != "" {
		for _, k := range tierModelKeys {
			_ = os.Setenv(k, m)
		}
		_ = os.Setenv("CLAUDE_CODE_SUBAGENT_MODEL", m)
	}
	if s := strings.TrimSpace(subagent); s != "" {
		_ = os.Setenv("ANTHROPIC_DEFAULT_HAIKU_MODEL", s)
		_ = os.Setenv("CLAUDE_CODE_SUBAGENT_MODEL", s)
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
