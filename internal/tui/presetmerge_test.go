package tui

import (
	"testing"

	"github.com/becomeless/cc-x/internal/presets"
)

func dsPreset() presets.Preset {
	return presets.Preset{Name: "DeepSeek", Models: presets.Models{Opus: "deepseek-v4-pro", Sonnet: "deepseek-v4-pro", Haiku: "deepseek-v4-flash"}, Effort: "max"}
}

// 复现 2026-12-14 用户场景：已填全 deepseek-flash 的配置改选供应商 DeepSeek，不能静默换成预设模型。
func TestPresetConflictsListsOverwrittenFields(t *testing.T) {
	w := workCopy{opus: "deepseek-flash", sonnet: "deepseek-flash", haiku: "deepseek-flash", fable: "deepseek-flash", effort: "max"}
	got := presetConflicts(w, dsPreset())
	keys := []string{}
	for _, f := range got {
		keys = append(keys, f.key)
	}
	want := []string{"opus", "sonnet", "haiku"} // fable 预设没给、effort 相同 → 不算冲突
	if len(keys) != len(want) {
		t.Fatalf("conflicts=%v want %v", keys, want)
	}
	for i := range want {
		if keys[i] != want[i] {
			t.Fatalf("conflicts=%v want %v", keys, want)
		}
	}
}

func TestPresetConflictsEmptyFormHasNone(t *testing.T) {
	if got := presetConflicts(workCopy{}, dsPreset()); len(got) != 0 {
		t.Fatalf("empty form should have no conflicts, got %v", got)
	}
}

func TestApplyPresetModelsKeepFillsOnlyEmpty(t *testing.T) {
	w := workCopy{opus: "deepseek-flash", sonnet: "", haiku: "deepseek-flash", fable: "deepseek-flash", effort: "auto"}
	applyPresetModels(&w, dsPreset(), false)
	if w.opus != "deepseek-flash" || w.haiku != "deepseek-flash" || w.fable != "deepseek-flash" || w.effort != "auto" {
		t.Fatalf("keep mode overwrote filled values: %+v", w)
	}
	if w.sonnet != "deepseek-v4-pro" {
		t.Fatalf("keep mode should fill empty sonnet, got %q", w.sonnet)
	}
}

func TestApplyPresetModelsReplace(t *testing.T) {
	w := workCopy{opus: "deepseek-flash", sonnet: "deepseek-flash", haiku: "deepseek-flash", fable: "deepseek-flash", effort: "auto"}
	applyPresetModels(&w, dsPreset(), true)
	if w.opus != "deepseek-v4-pro" || w.sonnet != "deepseek-v4-pro" || w.haiku != "deepseek-v4-flash" || w.effort != "max" {
		t.Fatalf("replace mode: %+v", w)
	}
	if w.fable != "deepseek-flash" {
		t.Fatalf("preset without fable must keep current fable, got %q", w.fable)
	}
}
