package tui

import (
	"strings"

	"github.com/becomeless/cc-x/internal/presets"
)

// presetField 是「改选供应商」时预设可能带来的一项模型设置（四个档位模型 + effort）。
type presetField struct {
	key       string // i18n 字段名后缀：opus/sonnet/haiku/fable/effort
	cur, want string
}

func presetFields(w workCopy, pp presets.Preset) []presetField {
	return []presetField{
		{"opus", w.opus, pp.Models.Opus},
		{"sonnet", w.sonnet, pp.Models.Sonnet},
		{"haiku", w.haiku, pp.Models.Haiku},
		{"fable", w.fable, pp.Models.Fable},
		{"effort", w.effort, pp.Effort},
	}
}

// presetConflicts 列出预设会覆盖掉的已填值：当前非空、预设非空且两者不同。
// 空字段直接用预设填，不算冲突（新建配置走这条，体验不变）。
func presetConflicts(w workCopy, pp presets.Preset) []presetField {
	var out []presetField
	for _, f := range presetFields(w, pp) {
		if strings.TrimSpace(f.cur) != "" && f.want != "" && f.cur != f.want {
			out = append(out, f)
		}
	}
	return out
}

// applyPresetModels 把预设的模型/effort 写进表单。overwrite=false 时只填空字段，已填的保留。
func applyPresetModels(w *workCopy, pp presets.Preset, overwrite bool) {
	set := func(dst *string, v string) {
		if v == "" {
			return
		}
		if overwrite || strings.TrimSpace(*dst) == "" {
			*dst = v
		}
	}
	set(&w.opus, pp.Models.Opus)
	set(&w.sonnet, pp.Models.Sonnet)
	set(&w.haiku, pp.Models.Haiku)
	set(&w.fable, pp.Models.Fable)
	set(&w.effort, pp.Effort)
}
