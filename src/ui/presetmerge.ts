// 「改选供应商」时预设模型/effort 与已填值的合并规则（镜像 Go 版 internal/tui/presetmerge.go）。
import type { Preset } from '../config/types.js';

export interface ModelFields {
  opus: string;
  sonnet: string;
  haiku: string;
  fable: string;
  effort: string;
}

export interface PresetField {
  key: keyof ModelFields;
  cur: string;
  want: string;
}

function presetFields(w: ModelFields, pp: Preset): PresetField[] {
  return [
    { key: 'opus', cur: w.opus, want: pp.models.opus ?? '' },
    { key: 'sonnet', cur: w.sonnet, want: pp.models.sonnet ?? '' },
    { key: 'haiku', cur: w.haiku, want: pp.models.haiku ?? '' },
    { key: 'fable', cur: w.fable, want: pp.models.fable ?? '' },
    { key: 'effort', cur: w.effort, want: pp.effort ?? '' },
  ];
}

/** 预设会覆盖掉的已填值：当前非空、预设非空且两者不同。空字段直接填，不算冲突。 */
export function presetConflicts(w: ModelFields, pp: Preset): PresetField[] {
  return presetFields(w, pp).filter((f) => f.cur.trim() !== '' && f.want !== '' && f.cur !== f.want);
}

/** 把预设的模型/effort 写进表单。overwrite=false 时只填空字段，已填的保留。 */
export function applyPresetModels(w: ModelFields, pp: Preset, overwrite: boolean): void {
  for (const f of presetFields(w, pp)) {
    if (!f.want) continue;
    if (overwrite || f.cur.trim() === '') w[f.key] = f.want;
  }
}
