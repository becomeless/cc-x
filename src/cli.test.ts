/**
 * CLI 端到端（子进程跑 src/index.ts）：--model / --subagent-model 在命令行层的接线。
 * 单元层（normalizeTier / launchArgs / applySubagentTier）见 env/session.test.ts；用例对齐 Go 版 cmd/xx/main_test.go。
 *
 * 安全：子进程的 PATH 换成一个临时目录——里面要么是空的，要么只有假 claude——测试绝不会启动真的 Claude Code。
 * store 目录也是临时目录（用完删除），不碰 ~/.cc-mini。
 */
import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { after, describe, it } from 'node:test';

import type { Provider } from './config/store.js';
import { MODEL_TIERS } from './env/session.js';

const ROOT = join(dirname(fileURLToPath(import.meta.url)), '..');
const CLI = join(ROOT, 'src', 'index.ts');
const storeDirs: string[] = [];
after(() => {
  for (const d of storeDirs) rmSync(d, { recursive: true, force: true });
});

interface Result {
  status: number | null;
  stdout: string;
  stderr: string;
}

function tmpDir(): string {
  const dir = mkdtempSync(join(tmpdir(), 'ccx-cli-'));
  storeDirs.push(dir);
  return dir;
}

/** 子进程的环境：PATH 换成 dir（Windows 的环境变量名不区分大小写，先去掉已有的 Path/PATH）。 */
function envWithDirOnPath(dir: string, extra: NodeJS.ProcessEnv = {}): NodeJS.ProcessEnv {
  const env: NodeJS.ProcessEnv = {};
  for (const k of Object.keys(process.env)) {
    if (k.toUpperCase() !== 'PATH') env[k] = process.env[k];
  }
  return { ...env, ...extra, PATH: dir };
}

/** 子进程跑一次 CLI：store 用 dir，界面语言固定 en（断言的文案不随环境变）。 */
function spawnCli(args: string[], dir: string, env: NodeJS.ProcessEnv): Promise<Result> {
  return new Promise((resolve, reject) => {
    const child = spawn(process.execPath, ['--import', 'tsx', CLI, '--store-dir', dir, '--lang', 'en', ...args], { cwd: ROOT, env });
    let stdout = '';
    let stderr = '';
    child.stdout.setEncoding('utf8').on('data', (d: string) => (stdout += d));
    child.stderr.setEncoding('utf8').on('data', (d: string) => (stderr += d));
    child.on('error', reject);
    child.on('close', (status) => resolve({ status, stdout, stderr }));
  });
}

/** PATH 里只有一个空目录（没有 claude）：合法输入只会走到「找不到 claude」，不会启动任何东西。 */
function runCli(args: string[]): Promise<Result> {
  const dir = tmpDir();
  return spawnCli(args, dir, envWithDirOnPath(dir));
}

const tierError = (flag: string, v: string) => `${flag} takes a tier name only — opus|sonnet|haiku|fable (got: ${v})`;
/** 合法输入通过校验、走到启动这一步的标志（PATH 里没有 claude）。 */
const NO_CLAUDE = 'claude not found on PATH.';

interface Case {
  name: string;
  args: string[];
  /** stderr 必须包含的片段。 */
  stderr: string[];
  /** true = 连启动横幅都没打（stdout 为空），即没有启动 claude。 */
  stdoutEmpty?: boolean;
}

const CASES: Case[] = [
  // 填了四个档位以外的值（包括完整模型名）：报错退出、不启动
  {
    name: '--model 完整模型名',
    args: ['-s', '--model', 'claude-opus-5-6'],
    stderr: [tierError('--model', 'claude-opus-5-6')],
    stdoutEmpty: true,
  },
  {
    name: '--model= 第三方模型名',
    args: ['-s', '--model=deepseek-v4-pro'],
    stderr: [tierError('--model', 'deepseek-v4-pro')],
    stdoutEmpty: true,
  },
  {
    name: '--subagent-model 模型名',
    args: ['-s', '--subagent-model', 'deepseek-flash'],
    stderr: [tierError('--subagent-model', 'deepseek-flash')],
    stdoutEmpty: true,
  },
  {
    name: '不带 -s：也先报档位错误（检查顺序与 Go 版一致）',
    args: ['--model', 'claude-opus-5-6'],
    stderr: [tierError('--model', 'claude-opus-5-6')],
    stdoutEmpty: true,
  },
  // 每个档位都合法：通过校验，走到启动
  ...MODEL_TIERS.flatMap((tier): Case[] => [
    { name: `--model ${tier} 合法`, args: ['-s', '--model', tier], stderr: [NO_CLAUDE] },
    { name: `--subagent-model ${tier} 合法`, args: ['-s', `--subagent-model=${tier}`], stderr: [NO_CLAUDE] },
  ]),
  { name: '忽略大小写和首尾空白', args: ['-s', '--model', ' \tFable  ', '--subagent-model', 'HAIKU'], stderr: [NO_CLAUDE] },
  { name: '两个都不给：行为不变（照常走到启动）', args: ['-s'], stderr: [NO_CLAUDE] },
  // 原有的缺值 / 空值 / `--` 分隔 / 必须配合 -s 检查都保留
  { name: '空值报 requires a value', args: ['-s', '--model', '  '], stderr: ['--model requires a value'], stdoutEmpty: true },
  {
    name: '不带 -s 报 only work with -s',
    args: ['--subagent-model', 'haiku'],
    stderr: ['--subagent-model/--effort/--quiet/-- only work with -s (session launch)'],
    stdoutEmpty: true,
  },
  {
    name: '-- 是透传分隔符，不能当 --model 的值',
    args: ['-s', '--model', '--', 'x'],
    stderr: ["option '--model <tier>' argument missing"],
    stdoutEmpty: true,
  },
];

describe('CLI：--model / --subagent-model 只选档位', () => {
  it('各用例的退出码与文案', async (t) => {
    // 并行跑完（每次启动都要过 tsx，串行太慢），再逐个用例出子测试，失败时能看出是哪一条
    const results = await Promise.all(CASES.map((c) => runCli(c.args)));
    for (const [i, c] of CASES.entries()) {
      await t.test(c.name, () => {
        const r = results[i]!;
        assert.equal(r.status, 1, `exit code（stdout=${JSON.stringify(r.stdout)} stderr=${JSON.stringify(r.stderr)}）`);
        if (c.stdoutEmpty) assert.equal(r.stdout, '', '不应有启动横幅');
        for (const s of c.stderr) assert.ok(r.stderr.includes(s), `stderr 应含 ${JSON.stringify(s)}，实际：${JSON.stringify(r.stderr)}`);
      });
    }
  });
});

// ── 端到端：PATH 上只有假 claude，核对它收到的启动参数与模型环境变量 ──────────────────
// 单元测试只能证明各个函数自己是对的；有没有接上（index.ts 传没传、sessionLaunch 调没调）靠这里。

const MODEL_ENV_KEYS = [
  'ANTHROPIC_DEFAULT_OPUS_MODEL',
  'ANTHROPIC_DEFAULT_SONNET_MODEL',
  'ANTHROPIC_DEFAULT_HAIKU_MODEL',
  'ANTHROPIC_DEFAULT_FABLE_MODEL',
  'CLAUDE_CODE_SUBAGENT_MODEL',
];

/** 假 claude：node 脚本，把收到的参数和模型相关环境变量写进 FAKE_CLAUDE_OUT。 */
const FAKE_CLAUDE = `import { writeFileSync } from 'node:fs';
const keys = ${JSON.stringify(MODEL_ENV_KEYS)};
writeFileSync(process.env.FAKE_CLAUDE_OUT, [
  ...process.argv.slice(2).map((a) => 'ARG ' + a),
  ...keys.map((k) => 'ENV ' + k + ' ' + (process.env[k] || '<unset>')),
].join('\\n') + '\\n');
`;

/** 假 claude 应有的输出（与 FAKE_CLAUDE 同格式，对齐 Go 版 claudeReport）。 */
function report(args: string[], env: Record<string, string>): string {
  return [...args.map((a) => `ARG ${a}`), ...MODEL_ENV_KEYS.map((k) => `ENV ${k} ${env[k] || '<unset>'}`)].join('\n') + '\n';
}

/** 临时目录里放测试 store 和 PATH 上唯一的「假 claude」（上面的 node 脚本 + 平台 shim），
 *  跑一次 xx，返回假 claude 的输出。 */
async function launchAndCapture(args: string[], providers: Provider[]): Promise<string> {
  const dir = tmpDir();
  writeFileSync(join(dir, 'providers.json'), JSON.stringify({ current: providers[0]!.name, providers }));
  writeFileSync(join(dir, 'fake-claude.mjs'), FAKE_CLAUDE);
  const run = `"${process.execPath}" "${join(dir, 'fake-claude.mjs')}"`;
  if (process.platform === 'win32') {
    writeFileSync(join(dir, 'claude.cmd'), `@echo off\r\n${run} %*\r\n`);
  } else {
    writeFileSync(join(dir, 'claude'), `#!/bin/sh\nexec ${run} "$@"\n`, { mode: 0o755 });
  }
  const out = join(dir, 'claude-out.txt');
  const r = await spawnCli(args, dir, envWithDirOnPath(dir, { FAKE_CLAUDE_OUT: out }));
  assert.equal(r.status, 0, `stdout=${JSON.stringify(r.stdout)} stderr=${JSON.stringify(r.stderr)}`);
  return readFileSync(out, 'utf8');
}

const THIRD: Provider = {
  name: 'Third',
  note: '',
  env: {
    ANTHROPIC_DEFAULT_OPUS_MODEL: 'm-opus',
    ANTHROPIC_DEFAULT_SONNET_MODEL: 'm-sonnet',
    ANTHROPIC_DEFAULT_HAIKU_MODEL: 'm-haiku',
    ANTHROPIC_DEFAULT_FABLE_MODEL: 'm-fable',
    CLAUDE_CODE_SUBAGENT_MODEL: 'sonnet',
    CLAUDE_CODE_EFFORT_LEVEL: 'high',
  },
};
const OFFICIAL: Provider = { name: 'Official', note: '', builtin: 'official', env: {} };

describe('端到端：假 claude 收到的启动参数与模型环境变量', () => {
  it('第三方和官方配置', async (t) => {
    const withSub = (sub: string): Record<string, string> => ({ ...THIRD.env, CLAUDE_CODE_SUBAGENT_MODEL: sub });
    const cases: Array<[string, string[], string]> = [
      ['官方 --model fable：只传档位；映射表为空，四个档位变量都不设', ['Official', '-s', '--model', 'fable'], report(['--model', 'fable'], {})],
      [
        '官方 --subagent-model：只设子代理变量；透传的 --model 排在后面',
        ['Official', '-s', '--model', 'sonnet', '--subagent-model', 'haiku', '--', '--model', 'opus', '-p', 'hi there'],
        report(['--model', 'sonnet', '--model', 'opus', '-p', 'hi there'], { CLAUDE_CODE_SUBAGENT_MODEL: 'haiku' }),
      ],
      ['第三方 --model opus：四个档位变量等于配置，子代理变量也照配置', ['Third', '-s', '--model', 'opus'], report(['--effort', 'high', '--model', 'opus'], THIRD.env)],
      ['第三方 --subagent-model haiku：只动子代理变量，haiku 档不变', ['Third', '-s', '--subagent-model', 'haiku'], report(['--effort', 'high'], withSub('haiku'))],
      [
        '第三方全给：--effort、--model 在前，透传在后',
        ['Third', '-s', '--model', 'opus', '--subagent-model', 'fable', '--effort', 'low', '--', '--model', 'haiku', '-p', 'hi there'],
        report(['--effort', 'low', '--model', 'opus', '--model', 'haiku', '-p', 'hi there'], withSub('fable')),
      ],
    ];
    const results = await Promise.all(cases.map(([, args]) => launchAndCapture(args, [OFFICIAL, THIRD])));
    for (const [i, [name, , want]] of cases.entries()) {
      await t.test(name, () => assert.equal(results[i], want));
    }
  });
});
