import assert from 'node:assert/strict';
import test from 'node:test';

import type { Preset } from '../config/types.js';
import { applyPresetModels, presetConflicts } from './presetmerge.js';

// 镜像 Go 版 presetmerge_test.go。
const ds = { name: 'DeepSeek', auth: 'AUTH_TOKEN', urls: [], models: { opus: 'deepseek-v4-pro', sonnet: 'deepseek-v4-pro', haiku: 'deepseek-v4-flash' }, effort: 'max' } as unknown as Preset;
const flash = () => ({ opus: 'deepseek-flash', sonnet: 'deepseek-flash', haiku: 'deepseek-flash', fable: 'deepseek-flash', effort: 'max' });

test('presetConflicts：已填全 flash 改选 DeepSeek，列出被覆盖的档位', () => {
  assert.deepEqual(presetConflicts(flash(), ds).map((f) => f.key), ['opus', 'sonnet', 'haiku']);
});
test('presetConflicts：空表单无冲突', () => {
  assert.deepEqual(presetConflicts({ opus: '', sonnet: '', haiku: '', fable: '', effort: '' }, ds), []);
});
test('applyPresetModels：保留模式只填空字段', () => {
  const w = { ...flash(), sonnet: '', effort: 'auto' };
  applyPresetModels(w, ds, false);
  assert.deepEqual(w, { opus: 'deepseek-flash', sonnet: 'deepseek-v4-pro', haiku: 'deepseek-flash', fable: 'deepseek-flash', effort: 'auto' });
});
test('applyPresetModels：替换模式，预设没给 fable 时保留', () => {
  const w = { ...flash(), effort: 'auto' };
  applyPresetModels(w, ds, true);
  assert.deepEqual(w, { opus: 'deepseek-v4-pro', sonnet: 'deepseek-v4-pro', haiku: 'deepseek-v4-flash', fable: 'deepseek-flash', effort: 'max' });
});
