/**
 * 本次启用（Session-Launch）—— 进程级、阅后即焚。
 *
 * 1) 对 9 个受管键：有值 set，没值 delete（只动这 9 个）。effort 不在其中，改走 --effort 启动参数
 *    （见 effortArgs）——官方机制下 CLAUDE_CODE_EFFORT_LEVEL 环境变量优先于 /effort，注入会锁死
 *    会话内切换；--effort 是官方「会话级默认、不持久、可被 /effort 覆盖」的渠道。
 *    选档同理：--model <档> 也是启动参数（见 modelArgs），不改四个档位对应的模型。
 * 2) 找到 claude（which；Windows 上是 claude.cmd，评审②）。
 * 3) spawn 且 stdio:inherit —— 子进程继承真实控制台句柄，天然没有现版 PowerShell 的
 *    「stdin 被包成管道 → claude 误判非交互」问题。
 * 4) Windows 不能直接 spawn .cmd（Node 的 EINVAL 防护），用 shell:true 经 cmd.exe 启动并对路径加引号。
 */
import { spawnSync } from 'node:child_process';
import which from 'which';

import { KNOWN_KEYS, getProviderEnvMap, type Provider } from '../config/store.js';

/** 把目标配置的受管环境变量套到当前进程（有值 set、没值 delete，只动这 9 个）。 */
export function applyManagedEnv(p: Provider): void {
  const map = getProviderEnvMap(p);
  for (const key of KNOWN_KEYS) {
    const v = map[key];
    if (typeof v === 'string' && v.trim() !== '') process.env[key] = v;
    else delete process.env[key];
  }
}

/** 四个模型档位（Claude Code 的档位别名）。--model / --subagent-model 只接受这四个。 */
export const MODEL_TIERS = ['opus', 'sonnet', 'haiku', 'fable'] as const;
export type ModelTier = (typeof MODEL_TIERS)[number];

// 档位名的规范化只按 ASCII 处理：空白只认 " \t\n\v\f\r"，大小写只折叠 A-Z。不做 Unicode 处理是为了与 Go 版
// env.NormalizeTier 逐字一致——JS 的 trim()/toLowerCase() 与 Go 的 TrimSpace/ToLower 对非 ASCII 字符的规则并不相同。
const TIER_SPACE = /^[ \t\n\v\f\r]+|[ \t\n\v\f\r]+$/g;
const ASCII_UPPER = /[A-Z]/g;

/**
 * 把命令行给的档位名规范化：去首尾空白、忽略大小写。不是四个档位之一（如完整模型名）返回 undefined。
 * 对齐 Go 版 env.NormalizeTier。
 */
export function normalizeTier(v: string | undefined): ModelTier | undefined {
  if (v === undefined) return undefined;
  const t = v.replace(TIER_SPACE, '').replace(ASCII_UPPER, (c) => c.toLowerCase());
  return (MODEL_TIERS as readonly string[]).includes(t) ? (t as ModelTier) : undefined;
}

/**
 * 启动 claude 时的档位参数（--model <档>），没选档返回空数组。对齐 Go 版 env.ModelArgs。
 *
 * 为什么走启动参数、不设置环境变量：命令行只选用哪个档位，不改档位对应的模型。四个
 * ANTHROPIC_DEFAULT_*_MODEL 原样来自配置（官方账号下映射表为空，就是 Claude Code 自己的默认），
 * claude 拿 --model <档> 去查这张表——官方与第三方行为一致。（以前 --model <模型名> 会把四个档位和
 * 子代理全改成同一个模型：官方账号下 Fable 档被改掉后，Claude Code 报 "Your model policy only allows
 * Fable" 并停住。）
 */
export function modelArgs(tier?: ModelTier): string[] {
  return tier ? ['--model', tier] : [];
}

/**
 * --subagent-model：在 applyManagedEnv 之后调用（本次启用的临时覆盖，不落盘）。只把子代理变量
 * CLAUDE_CODE_SUBAGENT_MODEL 设成档位名，Claude Code 按配置的档位映射解析它；四个档位变量不动。
 * 对齐 Go 版 env.ApplySubagentTier。
 */
export function applySubagentTier(tier?: ModelTier): void {
  if (tier) process.env.CLAUDE_CODE_SUBAGENT_MODEL = tier;
}

/**
 * 启动 claude 的完整参数：xx 自己加的（--effort、--model <档>）在前，用户透传（-- 之后）在后。
 * 用户显式传的参数优先：透传里的 --model / --effort 排在后面。
 * 对齐 Go 版 sessionArgs。
 */
export function launchArgs(p: Provider, opts: SessionOptions = {}): string[] {
  return [...effortArgs(p, opts.effort), ...modelArgs(opts.model), ...(opts.passthrough ?? [])];
}

/**
 * 启动 claude 时的 effort 参数（--effort <档>）：显式覆盖优先于配置里的档位。
 * override 为空 → 用配置；override 为 auto → 不传（用模型默认）；配置里 auto 与留空同理。
 */
export function effortArgs(p: Provider, override?: string): string[] {
  const o = (override ?? '').trim();
  if (o === 'auto') return [];
  if (o !== '') return ['--effort', o];
  const v = (getProviderEnvMap(p).CLAUDE_CODE_EFFORT_LEVEL ?? '').trim();
  return v !== '' && v !== 'auto' ? ['--effort', v] : [];
}

/** 本次启用的非交互扩展（给脚本/自动化用），对齐 Go 版 launchSession 的 options。 */
export interface SessionOptions {
  /** --model：本次用哪个档位（已规范化；只选档，不改档位对应的模型）。 */
  model?: ModelTier;
  /** --subagent-model：子代理用哪个档位（已规范化）。 */
  subagentModel?: ModelTier;
  /** --effort：覆盖配置里的 effort。 */
  effort?: string;
  /** `--` 之后的参数，原样传给 claude。 */
  passthrough?: string[];
}

/**
 * 经 cmd.exe 启动（.cmd/.bat）时的参数安全检查：返回第一个不安全的参数，全部安全返回 undefined。
 * 不安全字符：% " ^ & | < > 以及换行——cmd.exe 会二次解析且无法可靠转义（& | < > ^ 当操作符；%VAR% 会展开，
 * 而环境里刚套了 API key，展开会把明文塞进提示词和会话记录；引号和换行会截断命令）。所以 fail-closed：直接拒绝。
 * 对齐 Go 版 launch.UnsafeCmdArg。
 */
export function unsafeCmdArg(args: string[]): string | undefined {
  return args.find((a) => /[%"^&|<>\r\n]/.test(a));
}

/**
 * 给 cmd.exe 的单个参数加引号（仅 .cmd/.bat 经 shell 启动时用，且已通过 unsafeCmdArg，所以参数里没有 `"`）：
 * 含空白或括号等需要引号的字符时用双引号包裹；结尾的反斜杠要加倍，否则会吃掉闭合引号（CRT 解析规则）。
 */
export function quoteForCmd(a: string): string {
  if (a !== '' && !/[\s()!]/.test(a)) return a;
  const trailing = /\\+$/.exec(a)?.[0].length ?? 0;
  return `"${a}${'\\'.repeat(trailing)}"`;
}

/** 在 PATH 中定位 claude；找不到返回 null。Windows 下通常解析到 claude.cmd。 */
export function resolveClaude(): string | null {
  return which.sync('claude', { nothrow: true });
}

export interface LaunchResult {
  /** claude 不在 PATH。 */
  claudeMissing?: boolean;
  /** spawn 自身失败（非 claude 的退出码）。 */
  spawnError?: Error;
  /** claude 的退出码（正常退出时）。 */
  status: number | null;
}

/**
 * 套环境 + 启动 claude，阻塞直到其退出。调用方负责在前后打印 banner / 处理 claudeMissing。
 * @param claudePath 可注入（测试用）；缺省走 resolveClaude()。
 */
export function sessionLaunch(p: Provider, claudePath?: string, opts: SessionOptions = {}): LaunchResult {
  applyManagedEnv(p);
  applySubagentTier(opts.subagentModel);
  const bin = claudePath ?? resolveClaude();
  if (!bin) return { claudeMissing: true, status: null };

  const args = launchArgs(p, opts);
  // Windows 上只有 .cmd/.bat 包装才必须经 cmd.exe（Node 的 EINVAL 防护）；原生 claude.exe 直接 spawn，
  // 参数原样传递，不经 shell 二次解析。Unix：直接 exec 解析后的真实路径。
  const needShell = process.platform === 'win32' && /\.(cmd|bat)$/i.test(bin);
  if (needShell) {
    const bad = unsafeCmdArg(args);
    if (bad !== undefined) {
      return {
        spawnError: new Error(
          `claude 是 ${bin}（经 cmd.exe 启动），参数 ${JSON.stringify(bad)} 含 cmd.exe 会二次解析的字符（% " ^ & | < > 或换行），已拒绝。请改用原生 claude.exe，或去掉这些字符`,
        ),
        status: null,
      };
    }
  }
  const file = needShell ? `"${bin}"` : bin;
  const res = spawnSync(file, needShell ? args.map(quoteForCmd) : args, { stdio: 'inherit', shell: needShell });
  if (res.error) return { spawnError: res.error, status: null };
  return { status: res.status };
}
