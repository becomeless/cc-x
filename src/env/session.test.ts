import assert from 'node:assert/strict';
import { afterEach, beforeEach, describe, it } from 'node:test';

import type { Provider } from '../config/store.js';
import { applyModelOverride, effortArgs } from './session.js';

const KEYS = [
  'ANTHROPIC_DEFAULT_OPUS_MODEL',
  'ANTHROPIC_DEFAULT_SONNET_MODEL',
  'ANTHROPIC_DEFAULT_HAIKU_MODEL',
  'ANTHROPIC_DEFAULT_FABLE_MODEL',
  'CLAUDE_CODE_SUBAGENT_MODEL',
];
let saved: Record<string, string | undefined> = {};

beforeEach(() => {
  saved = Object.fromEntries(KEYS.map((k) => [k, process.env[k]]));
  for (const k of KEYS) process.env[k] = 'orig';
});
afterEach(() => {
  for (const k of KEYS) {
    if (saved[k] === undefined) delete process.env[k];
    else process.env[k] = saved[k];
  }
});

describe('applyModelOverride', () => {
  it('model：四档位与子代理都换', () => {
    applyModelOverride('m1');
    for (const k of KEYS) assert.equal(process.env[k], 'm1', k);
  });
  it('subagent：只换 haiku 档与子代理，主档位不动', () => {
    applyModelOverride(undefined, 'sub');
    assert.equal(process.env.ANTHROPIC_DEFAULT_HAIKU_MODEL, 'sub');
    assert.equal(process.env.CLAUDE_CODE_SUBAGENT_MODEL, 'sub');
    for (const k of ['ANTHROPIC_DEFAULT_OPUS_MODEL', 'ANTHROPIC_DEFAULT_SONNET_MODEL', 'ANTHROPIC_DEFAULT_FABLE_MODEL']) {
      assert.equal(process.env[k], 'orig', k);
    }
  });
  it('两者都给：主档位用 model，haiku 与子代理用 subagent', () => {
    applyModelOverride('main', 'sub');
    assert.equal(process.env.ANTHROPIC_DEFAULT_OPUS_MODEL, 'main');
    assert.equal(process.env.ANTHROPIC_DEFAULT_HAIKU_MODEL, 'sub');
    assert.equal(process.env.CLAUDE_CODE_SUBAGENT_MODEL, 'sub');
  });
  it('空白值视为未给', () => {
    applyModelOverride('  ', '');
    assert.equal(process.env.ANTHROPIC_DEFAULT_OPUS_MODEL, 'orig');
  });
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
