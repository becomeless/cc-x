import assert from 'node:assert/strict';
import { describe, it } from 'node:test';

import type { Store } from './config/store.js';
import { buildListEntries, normalizeHost } from './listjson.js';

const SECRET = 'sk-SECRET-should-never-appear';

function store(): Store {
  return {
    current: 'A',
    providers: [
      { name: '官方', note: '', builtin: 'official', env: {} },
      {
        name: 'A',
        note: '公司账号',
        env: {
          ANTHROPIC_BASE_URL: `https://user:${SECRET}@API.Example.com/anthropic?key=${SECRET}`,
          ANTHROPIC_AUTH_TOKEN: SECRET,
          ANTHROPIC_API_KEY: SECRET,
          ANTHROPIC_DEFAULT_OPUS_MODEL: 'm-main',
          CLAUDE_CODE_EFFORT_LEVEL: 'max',
          CLAUDE_CODE_SUBAGENT_MODEL: 'm-sub',
        },
      },
    ],
  } as Store;
}

describe('normalizeHost（对齐 Go 版）', () => {
  const cases: Record<string, string> = {
    'https://API.DeepSeek.com/anthropic': 'api.deepseek.com',
    'https://api.example.com:443/x': 'api.example.com',
    'http://api.example.com:80': 'api.example.com',
    'https://api.example.com:8443/x': 'api.example.com:8443',
    'https://user:pass@api.example.com/x?k=v': 'api.example.com', // 不含 userinfo / 路径 / 查询串
    '': '',
    'not a url': '',
  };
  for (const [input, want] of Object.entries(cases)) {
    it(JSON.stringify(input), () => assert.equal(normalizeHost(input), want));
  }
});

describe('buildListEntries', () => {
  it('JSON 里绝不含密钥', () => {
    const json = JSON.stringify(buildListEntries(store()));
    assert.ok(!json.includes(SECRET), json);
  });
  it('官方档 official=true hasKey=false host 空；第三方字段正确', () => {
    const entries = buildListEntries(store());
    assert.equal(entries.length, 2);
    const off = entries[0]!;
    const a = entries[1]!;
    assert.equal(off.official, true);
    assert.equal(off.hasKey, false);
    assert.equal(off.host, '');
    assert.equal(a.hasKey, true);
    assert.equal(a.host, 'api.example.com');
    assert.equal(a.default, true);
    assert.equal(a.opusModel, 'm-main');
    assert.equal(a.effort, 'max');
    assert.equal(a.subagentModel, 'm-sub');
    assert.equal(a.note, '公司账号');
  });
});
