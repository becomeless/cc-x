/**
 * `xx -l --json` 的清单构建：只含元数据，**绝不含密钥**（只给「是否有 key」的布尔）。
 * 单独成模块是为了可测（index.ts 在加载时就会执行 main()）。对齐 Go 版 buildListEntries。
 */
import { getProviderEnvMap, getProviderState, isOfficial, type Store } from './config/store.js';

export interface ListEntry {
  name: string;
  note: string;
  /** 接口地址的主机名（小写、去掉 scheme 默认端口、不含 userinfo/路径/查询串）；官方档为空。 */
  host: string;
  opusModel: string;
  sonnetModel: string;
  haikuModel: string;
  fableModel: string;
  subagentModel: string;
  effort: string;
  hasKey: boolean;
  official: boolean;
  default: boolean;
}

/** 取接口地址的主机名；解析失败返回空串。对齐 Go 版 normalizeHost。 */
export function normalizeHost(raw: string): string {
  try {
    return new URL(raw).host;
  } catch {
    return '';
  }
}

export function buildListEntries(store: Store): ListEntry[] {
  return store.providers.map((p) => {
    const m = getProviderEnvMap(p);
    const official = isOfficial(p);
    return {
      name: p.name,
      note: p.note ?? '',
      host: normalizeHost(m.ANTHROPIC_BASE_URL ?? ''),
      opusModel: m.ANTHROPIC_DEFAULT_OPUS_MODEL ?? '',
      sonnetModel: m.ANTHROPIC_DEFAULT_SONNET_MODEL ?? '',
      haikuModel: m.ANTHROPIC_DEFAULT_HAIKU_MODEL ?? '',
      fableModel: m.ANTHROPIC_DEFAULT_FABLE_MODEL ?? '',
      subagentModel: m.CLAUDE_CODE_SUBAGENT_MODEL ?? '',
      effort: m.CLAUDE_CODE_EFFORT_LEVEL ?? '',
      hasKey: getProviderState(p).key !== 'noKey' && !official,
      official,
      default: p.name === store.current,
    };
  });
}
