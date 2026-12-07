import assert from 'node:assert/strict';
import { describe, it } from 'node:test';

import { quoteForCmd, unsafeCmdArg } from './session.js';

describe('unsafeCmdArg（经 cmd.exe 启动时 fail-closed，对齐 Go 版 UnsafeCmdArg）', () => {
  it('空格、中文、反斜杠、普通选项都安全', () => {
    assert.equal(unsafeCmdArg([]), undefined);
    assert.equal(unsafeCmdArg(['--effort', 'low']), undefined);
    assert.equal(unsafeCmdArg(['-p', '请读取 D:\\scratch\\task.txt 并严格照做', '--name', 'w1']), undefined);
  });
  it('% " ^ & | < > 与换行都被拒绝', () => {
    const bad = ['x"&calc', 'a&b', 'a|b', 'a<b', 'a>b', 'a^b', '%ANTHROPIC_AUTH_TOKEN%', 'line1\nline2', 'line1\rline2', 'say "hi"'];
    for (const b of bad) assert.equal(unsafeCmdArg(['ok', b]), b, JSON.stringify(b));
  });
});

describe('quoteForCmd', () => {
  it('无需引号的原样返回', () => assert.equal(quoteForCmd('--name'), '--name'));
  it('含空格的加双引号', () => assert.equal(quoteForCmd('a b'), '"a b"'));
  it('空串加引号', () => assert.equal(quoteForCmd(''), '""'));
  it('结尾反斜杠加倍，避免吃掉闭合引号', () => {
    assert.equal(quoteForCmd('C:\\my dir\\'), '"C:\\my dir\\\\"');
  });
  it('中间的反斜杠不动', () => assert.equal(quoteForCmd('C:\\my dir\\x'), '"C:\\my dir\\x"'));
});
