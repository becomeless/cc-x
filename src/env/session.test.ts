import assert from 'node:assert/strict';
import { afterEach, beforeEach, describe, it } from 'node:test';

import { KNOWN_KEYS, type Provider } from '../config/store.js';
import { applyManagedEnv, applySubagentTier, effortArgs, launchArgs, MODEL_TIERS, modelArgs, normalizeTier } from './session.js';

/** 四个档位变量，顺序同 MODEL_TIERS（opus/sonnet/haiku/fable）。 */
const TIER_KEYS = ['ANTHROPIC_DEFAULT_OPUS_MODEL', 'ANTHROPIC_DEFAULT_SONNET_MODEL', 'ANTHROPIC_DEFAULT_HAIKU_MODEL', 'ANTHROPIC_DEFAULT_FABLE_MODEL'];
let saved: Record<string, string | undefined> = {};

// 全部受管键预置成陈旧值（测试结束还原）：目标配置没用到的键必须被清掉，而不是残留。
beforeEach(() => {
  saved = Object.fromEntries(KNOWN_KEYS.map((k) => [k, process.env[k]]));
  for (const k of KNOWN_KEYS) process.env[k] = 'stale';
});
afterEach(() => {
  for (const k of KNOWN_KEYS) {
    if (saved[k] === undefined) delete process.env[k];
    else process.env[k] = saved[k];
  }
});

describe('normalizeTier（对齐 Go 版，用例表逐条相同）', () => {
  const valid: Record<string, string> = {
    opus: 'opus', sonnet: 'sonnet', haiku: 'haiku', fable: 'fable',
    Opus: 'opus', OPUS: 'opus', sOnNeT: 'sonnet', FABLE: 'fable', // 忽略大小写
    ' opus': 'opus', 'opus ': 'opus', '\thaiku\n': 'haiku', ' \r\n\v\ffable \t': 'fable', '  Fable  ': 'fable', // 去首尾空白
  };
  for (const [input, want] of Object.entries(valid)) {
    it(JSON.stringify(input), () => assert.equal(normalizeTier(input), want));
  }
  const invalid = [
    'claude-opus-5-6', 'deepseek-v4-pro', 'glm-5.2', 'mimo-v2.5-pro', // 完整模型名：要换模型去配置里改
    'opusplan', 'default', 'inherit', // Claude Code 的其它别名，不属于配置的四个档位
    'sonnet[1m]', 'opus extra', 'opu', 'opusx', 'opus,', 'o-pus', 'opus_', // 形近但不是档位名
    '', '   ', '\t\n', // 空（缺值/空值另有 "requires a value" 检查，这里也不是档位）
    'opus\u00a0', '\u0085opus', '\ufeffopus', // 非 ASCII 空白不剥离（只认 ASCII 空白，两版一致）
    'ha\u0130ku', 'opus\u017f', // 非 ASCII 字母不做大小写折叠
  ];
  for (const input of invalid) {
    it(`${JSON.stringify(input)} 不合法`, () => assert.equal(normalizeTier(input), undefined));
  }
  it('没给（undefined）不是档位', () => assert.equal(normalizeTier(undefined), undefined));
});

/** 读受管键：没设置时 process.env 是 undefined，统一成空串便于比较（对齐 Go 版 os.Getenv）。 */
const envOf = (k: string): string => process.env[k] ?? '';

describe('选档位不改任何环境变量', () => {
  // fable 留空 -> 应被清除（预置的 stale 不能残留）
  const third: Provider = {
    name: 'x', note: '', env: {
      ANTHROPIC_DEFAULT_OPUS_MODEL: 'm-opus', ANTHROPIC_DEFAULT_SONNET_MODEL: 'm-sonnet', ANTHROPIC_DEFAULT_HAIKU_MODEL: 'm-haiku',
      CLAUDE_CODE_SUBAGENT_MODEL: 'haiku',
    },
  };
  const official: Provider = { name: '官方', note: '', builtin: 'official', env: {} };
  const cases: Array<[Provider, string[]]> = [
    [third, ['m-opus', 'm-sonnet', 'm-haiku', '']],
    [official, ['', '', '', '']], // 官方档映射表为空：四个档位变量全部清除
  ];
  // 这是本次修复的核心——以前 --model <名> 会把四个档位全改成同一个模型，官方账号下 Fable 档因此被顶掉。
  for (const [p, want] of cases) {
    it(`${p.name}：四个 ANTHROPIC_DEFAULT_*_MODEL 与配置逐个一致`, () => {
      for (const tier of MODEL_TIERS) {
        applyManagedEnv(p);
        applySubagentTier(); // 没给 --subagent-model：子代理变量也原样来自配置
        const args = modelArgs(tier); // 先产生启动参数、再查环境变量：modelArgs 若顺手改了环境，下面就会发现
        for (const [i, k] of TIER_KEYS.entries()) assert.equal(envOf(k), want[i], `${tier} 档后 ${k}`);
        assert.equal(envOf('CLAUDE_CODE_SUBAGENT_MODEL'), p.env.CLAUDE_CODE_SUBAGENT_MODEL ?? '', `${tier} 档后子代理变量不应被改动`);
        assert.deepEqual(args, ['--model', tier], '--model 只产生启动参数 --model <档>');
      }
    });
  }
  it('--model 没选档不传参', () => {
    assert.deepEqual(modelArgs(), []);
  });
});

describe('--subagent-model 只动子代理这一个变量', () => {
  const third: Provider = {
    name: 'x', note: '', env: {
      ANTHROPIC_DEFAULT_OPUS_MODEL: 'm-opus', ANTHROPIC_DEFAULT_SONNET_MODEL: 'm-sonnet',
      ANTHROPIC_DEFAULT_HAIKU_MODEL: 'm-haiku', ANTHROPIC_DEFAULT_FABLE_MODEL: 'm-fable',
    },
  };
  const official: Provider = { name: '官方', note: '', builtin: 'official', env: {} };
  // 设成的是档位名（不是该档位的模型名）；四个档位变量与其余受管键保持 applyManagedEnv 的结果。
  for (const p of [third, official]) {
    it(`${p.name}：设成档位名，其余受管键不动`, () => {
      for (const tier of MODEL_TIERS) {
        applyManagedEnv(p);
        applySubagentTier(tier);
        for (const k of KNOWN_KEYS) {
          assert.equal(envOf(k), k === 'CLAUDE_CODE_SUBAGENT_MODEL' ? tier : (p.env[k] ?? ''), `--subagent-model ${tier} 后 ${k}`);
        }
      }
    });
  }
});

describe('launchArgs：启动参数的顺序（对齐 Go 版 sessionArgs）', () => {
  const maxEffort: Provider = { name: 'x', note: '', env: { CLAUDE_CODE_EFFORT_LEVEL: 'max' } };
  const none: Provider = { name: 'x', note: '', env: {} };
  const cases: Array<[string, Provider, Parameters<typeof launchArgs>[1], string[]]> = [
    ['都没给：与以前完全一样', maxEffort, { passthrough: ['-p', 'hi'] }, ['--effort', 'max', '-p', 'hi']],
    ['配置里没有 effort', none, { model: 'fable' }, ['--model', 'fable']],
    ['effort 覆盖 -> 档位 -> 透传', maxEffort, { effort: 'low', model: 'opus', passthrough: ['-p', 'hi'] }, ['--effort', 'low', '--model', 'opus', '-p', 'hi']],
    ['effort auto 不传', maxEffort, { effort: 'auto', model: 'sonnet', passthrough: ['x'] }, ['--model', 'sonnet', 'x']],
    // 透传的 --model / --effort 排在后面、仍然优先
    ['透传的同名参数排在后面', maxEffort, { model: 'opus', passthrough: ['--model', 'haiku', '--effort', 'high'] }, ['--effort', 'max', '--model', 'opus', '--model', 'haiku', '--effort', 'high']],
  ];
  for (const [name, p, opts, want] of cases) {
    it(name, () => assert.deepEqual(launchArgs(p, opts), want));
  }
});

describe('effortArgs', () => {
  const p: Provider = { name: 'x', note: '', env: { CLAUDE_CODE_EFFORT_LEVEL: 'max' } };
  it('无覆盖沿用配置', () => assert.deepEqual(effortArgs(p), ['--effort', 'max']));
  it('显式覆盖优先', () => assert.deepEqual(effortArgs(p, 'low'), ['--effort', 'low']));
  it('覆盖为 auto 不传参', () => assert.deepEqual(effortArgs(p, 'auto'), []));
  it('配置里 auto/留空不传参', () => {
    assert.deepEqual(effortArgs({ name: 'x', note: '', env: { CLAUDE_CODE_EFFORT_LEVEL: 'auto' } }), []);
    assert.deepEqual(effortArgs({ name: 'x', note: '', env: {} }), []);
  });
});
