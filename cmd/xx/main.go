// Command xx 是 ccx 的 Go 原生入口：解析参数 -> 分派到 CLI 路径或交互菜单。
//
// 铁律：API、密钥和模型映射只走 9 个受管环境变量（effort 走 --effort、选档走 --model 启动参数，见 env.EffortArgs / env.ModelArgs）；唯一配置写入是用户主动触发的 onboarding 布尔字段。
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"runtime"
	"strings"

	"github.com/becomeless/cc-x/internal/config"
	"github.com/becomeless/cc-x/internal/defaults"
	"github.com/becomeless/cc-x/internal/env"
	"github.com/becomeless/cc-x/internal/i18n"
	"github.com/becomeless/cc-x/internal/launch"
	"github.com/becomeless/cc-x/internal/presets"
	"github.com/becomeless/cc-x/internal/runtimeinfo"
	"github.com/becomeless/cc-x/internal/tui"
	"github.com/becomeless/cc-x/internal/update"
)

// version 在发布时通过 `-ldflags "-X main.version=x.y.z"` 注入；dev 下为占位。
var version = "dev"

type options struct {
	name         string
	session      bool
	list         bool
	showVersion  bool
	showHelp     bool
	storeDir     string
	defaultScope string
	lang         string

	// 以下是「本次启用」的非交互扩展（给脚本/自动化用），都只在 -s 下有意义：
	model         string   // --model：本次用哪个档位（已规范化为 opus/sonnet/haiku/fable；只选档，不改档位对应的模型）
	subagentModel string   // --subagent-model：子代理用哪个档位（已规范化；只设 CLAUDE_CODE_SUBAGENT_MODEL）
	effort        string   // --effort：覆盖配置里的 effort 档
	quiet         bool     // -q/--quiet：不打印启动横幅（保证 stdout 只有 claude 的输出）
	check         bool     // --check：只校验配置名存在，不启动
	jsonOut       bool     // --json：-l 输出机器可读的 JSON（不含密钥）
	passthrough   []string // `--` 之后的参数原样传给 claude
}

var validEfforts = map[string]bool{"auto": true, "low": true, "medium": true, "high": true, "xhigh": true, "max": true, "ultracode": true}

func main() {
	opts, err := parseArgs(os.Args[1:])
	// 产出任何文案前（含参数错误里的 usageError）先定语言：--lang > providers.json 的 lang（只读探测，不建文件）> 环境 > zh。
	// parseArgs 出错时同样返回已解析的部分，所以错误路径上也能拿到 --lang / --store-dir。
	earlyStoreLang := config.PeekStoreLang(config.ResolveStorePaths(opts.storeDir))
	i18n.SetLang(i18n.ResolveLang(config.Lang(opts.lang), earlyStoreLang))

	if err != nil {
		fmt.Fprintf(os.Stderr, "  %s\n", err.Error())
		os.Exit(1)
	}
	if opts.showVersion {
		fmt.Println(version)
		return
	}
	if opts.showHelp {
		printHelp()
		return
	}
	// `xx update`：自更新不需要 store，走早定语言路径即可（update 命令自带文案）。
	if opts.name == "update" {
		os.Exit(update.RunSelfUpdate(version))
	}
	os.Exit(dispatch(opts))
}

// parseArgs 手写解析（Go 无 commander）：支持长短选项、`--opt val` 与 `--opt=val`，首个非选项参数为 name。
func parseArgs(argv []string) (options, error) {
	o := options{defaultScope: "user"}
	for i := 0; i < len(argv); i++ {
		a := argv[i]
		if a == "--" { // 之后全部原样传给 claude，不再解析
			o.passthrough = append([]string{}, argv[i+1:]...)
			break
		}
		takeVal := func(flag string) (string, error) {
			if i+1 >= len(argv) || argv[i+1] == "--" { // `--` 是透传分隔符，不能当选项的值
				return "", fmt.Errorf("%s requires a value", flag)
			}
			i++
			return argv[i], nil
		}
		switch {
		case a == "-s" || a == "--session":
			o.session = true
		case a == "-l" || a == "--list":
			o.list = true
		case a == "-q" || a == "--quiet":
			o.quiet = true
		case a == "--check":
			o.check = true
		case a == "--json":
			o.jsonOut = true
		case a == "--model" || a == "--subagent-model" || a == "--effort":
			v, err := takeVal(a)
			if err != nil {
				return o, err
			}
			if strings.TrimSpace(v) == "" { // 分开传的空值也要报错（与 npm 版、与 = 形式一致），否则 `--model "$M"` 里 M 为空会静默按配置启动
				return o, fmt.Errorf("%s requires a value", a)
			}
			setLaunchOpt(&o, a, v)
		case strings.HasPrefix(a, "--model=") || strings.HasPrefix(a, "--subagent-model=") || strings.HasPrefix(a, "--effort="):
			k, v, _ := strings.Cut(a, "=")
			if strings.TrimSpace(v) == "" { // 与 npm 版一致：空值报错，而不是当作没给
				return o, fmt.Errorf("%s requires a value", k)
			}
			setLaunchOpt(&o, k, v)
		case a == "-v" || a == "--version":
			o.showVersion = true
		case a == "-h" || a == "--help":
			o.showHelp = true
		case a == "--store-dir":
			v, err := takeVal(a)
			if err != nil {
				return o, err
			}
			o.storeDir = v
		case strings.HasPrefix(a, "--store-dir="):
			o.storeDir = strings.TrimPrefix(a, "--store-dir=")
		case a == "--default-scope":
			v, err := takeVal(a)
			if err != nil {
				return o, err
			}
			o.defaultScope = v
		case strings.HasPrefix(a, "--default-scope="):
			o.defaultScope = strings.TrimPrefix(a, "--default-scope=")
		case a == "--lang":
			v, err := takeVal(a)
			if err != nil {
				return o, err
			}
			o.lang = v
		case strings.HasPrefix(a, "--lang="):
			o.lang = strings.TrimPrefix(a, "--lang=")
		case strings.HasPrefix(a, "-") && a != "-":
			return o, fmt.Errorf("unknown option: %s", a)
		default:
			if o.name == "" {
				o.name = a
			}
		}
	}
	if o.defaultScope != "user" && o.defaultScope != "process" {
		return o, fmt.Errorf("--default-scope must be user or process")
	}
	if o.lang != "" && o.lang != "zh" && o.lang != "en" {
		return o, fmt.Errorf("--lang must be zh or en")
	}
	if o.effort != "" && !validEfforts[o.effort] {
		return o, fmt.Errorf("--effort must be one of auto|low|medium|high|xhigh|max|ultracode")
	}
	// --model / --subagent-model 只接受四个档位名，模型名等一律报错、不启动（命令行只选档，不改档位对应的模型）。
	// 排在「必须配合 -s」之前，与 npm 版 validateLaunchOpts 的检查顺序一致。
	for _, f := range []struct {
		flag string
		dst  *string
	}{{"--model", &o.model}, {"--subagent-model", &o.subagentModel}} {
		if *f.dst == "" {
			continue
		}
		tier, ok := env.NormalizeTier(*f.dst)
		if !ok {
			return o, &usageError{"error.modelTier", []any{f.flag, *f.dst}}
		}
		*f.dst = tier
	}
	if !o.session && (o.model != "" || o.subagentModel != "" || o.effort != "" || o.quiet || len(o.passthrough) > 0) {
		return o, fmt.Errorf("--model/--subagent-model/--effort/--quiet/-- only work with -s (session launch)")
	}
	if o.jsonOut && !o.list {
		return o, fmt.Errorf("--json only works with -l")
	}
	if o.check && (o.session || o.list) {
		return o, fmt.Errorf("--check cannot be combined with -s or -l")
	}
	return o, nil
}

func setLaunchOpt(o *options, flag, v string) {
	switch flag {
	case "--model":
		o.model = v
	case "--subagent-model":
		o.subagentModel = v
	case "--effort":
		o.effort = v
	}
}

// usageError 是要按界面语言出文案的参数错误：key/args 交给 i18n.T，等到 main 定好语言、打印时才翻译
// （parseArgs 自己不定语言）。其余参数错误沿用英文固定文案。
type usageError struct {
	key  string
	args []any
}

func (e *usageError) Error() string { return i18n.T(e.key, e.args...) }

func dispatch(o options) int {
	paths := config.ResolveStorePaths(o.storeDir)
	store, err := config.Load(paths)
	if err != nil {
		var se *config.StoreError
		if errors.As(err, &se) {
			// store 不可用，按 --lang/环境定语言（拿不到 store.lang）。绝不重建、不动用户数据。
			i18n.SetLang(i18n.ResolveLang(config.Lang(o.lang), ""))
			head := "error.storeCorrupt"
			switch se.Kind {
			case config.ErrRead:
				head = "error.storeRead"
			case config.ErrFormat:
				head = "error.storeFormat"
			}
			fmt.Fprintf(os.Stderr, "  %s\n", i18n.T(head, se.File))
			fmt.Fprintf(os.Stderr, "  %s\n", i18n.T("error.storeCorruptHint"))
			if se.Kind == config.ErrParse || se.Kind == config.ErrFormat {
				fmt.Fprintf(os.Stderr, "  %s\n", i18n.T("error.storeBackupHint", backupCommand(se.File)))
			}
			return 1
		}
		fmt.Fprintf(os.Stderr, "  %s\n", err.Error())
		return 1
	}
	// 语言：--lang > providers.json lang > 环境 > zh。在产出任何文案前先定好。
	i18n.SetLang(i18n.ResolveLang(config.Lang(o.lang), store.Lang))

	if o.list {
		if o.jsonOut {
			return runListJSON(store)
		}
		runList(store)
		return 0
	}
	// 非交互：-s / --check 不给名字时用默认配置（store.current），不再弹菜单
	if o.name == "" && (o.session || o.check) {
		cur := config.FindProvider(store, store.Current)
		if cur == nil {
			fmt.Fprintf(os.Stderr, "  %s\n", i18n.T("error.notFound", store.Current))
			return 1
		}
		o.name = cur.Name
	}
	if o.name != "" {
		p := findProviderForCLI(store, o.name)
		if p == nil {
			names := make([]string, len(store.Providers))
			for i, pp := range store.Providers {
				names[i] = i18n.ProviderDisplayName(pp)
			}
			fmt.Fprintf(os.Stderr, "  %s\n", i18n.T("error.notFound", o.name))
			fmt.Fprintf(os.Stderr, "  %s\n", i18n.T("error.existing", strings.Join(names, ", ")))
			fmt.Fprintf(os.Stderr, "  %s\n", i18n.T("error.notFoundHint"))
			return 1
		}
		if o.check {
			return 0 // 配置存在即成功；不启动、不写盘、不输出
		}
		if o.session {
			return launchSession(*p, o)
		}
		return runDefault(paths, store, p, defaults.Scope(o.defaultScope))
	}
	// 无参：打开交互菜单。
	tui.OpenMenu(tui.New(), paths, store, defaults.Scope(o.defaultScope), version, presets.Load(o.storeDir))
	return 0
}

func findProviderForCLI(store *config.Store, name string) *config.Provider {
	if p := config.FindProvider(store, name); p != nil {
		return p
	}
	for i := range store.Providers {
		if i18n.ProviderDisplayName(store.Providers[i]) == name {
			return &store.Providers[i]
		}
	}
	return nil
}

// warnIfNoKey：非官方且未填密钥时给黄字提示（到 stderr，对齐 npm 版）。
func warnIfNoKey(p config.Provider) {
	if config.GetProviderState(p).Key == config.KeyNone {
		fmt.Fprintf(os.Stderr, "  %s\n", i18n.T("session.noKey", i18n.ProviderDisplayName(p)))
	}
}

func warnIfNoKeyForDefault(p config.Provider) {
	if config.GetProviderState(p).Key == config.KeyNone {
		fmt.Printf("  %s\n", i18n.T("default.noKey", i18n.ProviderDisplayName(p)))
	}
}

// runDefault：设为默认（写用户环境变量或 dry-run）+ 更新 store.current。逐行对齐 npm 版 runDefault。
func runDefault(paths config.StorePaths, store *config.Store, p *config.Provider, scope defaults.Scope) int {
	warnIfNoKeyForDefault(*p)
	name := i18n.ProviderDisplayName(*p)
	r := defaults.SetDefault(paths, store, *p, scope)

	if r.DryRun {
		fmt.Printf("  %s\n", i18n.T("default.done", name))
		fmt.Printf("  %s\n", i18n.T("default.dryRun"))
		fmt.Printf("  %s\n", i18n.T("default.hintSession", quoteArg(p.Name)))
		return 0
	}
	if r.WinOK != nil && !*r.WinOK {
		fmt.Fprintf(os.Stderr, "  %s\n", i18n.T("default.failed", r.WinErr))
		return 1
	}
	if r.Unix != nil && r.Unix.Unsupported {
		fmt.Fprintf(os.Stderr, "  %s\n", i18n.T("default.fishUnsupported"))
		return 0
	}
	fmt.Printf("  %s\n", i18n.T("default.done", name))
	if r.Unix != nil {
		fmt.Printf("  %s\n", i18n.T("default.unixWrote", r.Unix.File))
	}
	fmt.Printf("  %s\n", i18n.T("default.hintSession", quoteArg(p.Name)))
	return 0
}

// launchSession：本次启用 —— 提示 + banner + 套环境启动 claude，阻塞至其退出。对齐 npm 版 launchSession/sessionLaunch。
// Unix/macOS：env 套好后直接 syscall.Exec 进程替换（常驻归零、退出码透传）；Windows 无 exec-replace，保持子进程等待。
func launchSession(p config.Provider, o options) int {
	warnIfNoKey(p)
	if !o.quiet { // quiet：横幅不打（也不能打到 stdout，否则会污染 `claude -p` 的 JSON 输出）
		fmt.Println("")
		fmt.Printf("  %s\n", i18n.T("session.launch", i18n.ProviderDisplayName(p)))
		fmt.Printf("  %s\n", i18n.T("session.starting"))
		fmt.Println("")
	}
	bin, ok := launch.ResolveClaude()
	if !ok {
		fmt.Fprintf(os.Stderr, "  %s\n", i18n.T("session.noClaude"))
		fmt.Fprintf(os.Stderr, "  %s\n", i18n.T("session.noClaudeHint"))
		return 1
	}
	env.ApplyManaged(p)
	env.ApplySubagentTier(o.subagentModel)
	args := sessionArgs(p, o)
	if runtime.GOOS != "windows" {
		// banner 已打印（os.Stdout 直写无缓冲）；exec 成功则永不返回，退出码由 claude 本体透传。
		if err := launch.LaunchSessionExec(bin, args...); err != nil {
			fmt.Fprintf(os.Stderr, "  %s\n", err.Error())
			return 1
		}
		return 0 // 不可达：exec 成功则进程已被替换
	}
	code, err := launch.LaunchSession(bin, args...)
	if err != nil {
		fmt.Fprintf(os.Stderr, "  %s\n", err.Error())
		return 1
	}
	return code
}

// sessionArgs 是启动 claude 的完整参数：xx 自己加的（--effort、--model <档>）在前，用户透传（-- 之后）在后。
// xx 自己加的参数不能压过用户显式传的：透传里的 --model / --effort 排在后面、仍然优先。
// 两个参数都不给时就是 EffortArgs(p) + 透传，与以前完全一样。
func sessionArgs(p config.Provider, o options) []string {
	args := append(env.ResolveEffortArgs(p, o.effort), env.ModelArgs(o.model)...)
	return append(args, o.passthrough...)
}

// listEntry 是 `xx -l --json` 的一条记录。只含元数据，**绝不含密钥**（只给「是否有 key」的布尔）。
type listEntry struct {
	Name          string `json:"name"`
	Note          string `json:"note"`
	Host          string `json:"host"` // 接口地址的主机名；官方档为空
	OpusModel     string `json:"opusModel"`
	SonnetModel   string `json:"sonnetModel"`
	HaikuModel    string `json:"haikuModel"`
	FableModel    string `json:"fableModel"`
	SubagentModel string `json:"subagentModel"`
	Effort        string `json:"effort"`
	HasKey        bool   `json:"hasKey"`
	Official      bool   `json:"official"`
	Default       bool   `json:"default"`
}

// normalizeHost 取接口地址的主机名，规则对齐 npm 版 `new URL(x).host`：小写、去掉 scheme 默认端口（https:443 / http:80）、
// 不含 userinfo / 路径 / 查询串；解析失败返回空串。
func normalizeHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return ""
	}
	h := strings.ToLower(u.Host)
	if (u.Scheme == "https" && strings.HasSuffix(h, ":443")) || (u.Scheme == "http" && strings.HasSuffix(h, ":80")) {
		h = h[:strings.LastIndex(h, ":")]
	}
	return h
}

// runListJSON 输出配置清单 JSON（给脚本/技能用，替代它们直接去读 providers.json 而碰到明文密钥）。
func runListJSON(store *config.Store) int {
	out := buildListEntries(store)
	// 不转义 & < >，与 npm 版 JSON.stringify 的输出逐字节一致
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(out); err != nil {
		fmt.Fprintf(os.Stderr, "  %s\n", err.Error())
		return 1
	}
	fmt.Print(buf.String())
	return 0
}

// buildListEntries 把配置转成清单条目：只含元数据，**绝不含密钥**（只给「是否有 key」的布尔）。
func buildListEntries(store *config.Store) []listEntry {
	out := make([]listEntry, 0, len(store.Providers))
	for _, p := range store.Providers {
		m := config.GetProviderEnvMap(p)
		host := normalizeHost(m["ANTHROPIC_BASE_URL"])
		out = append(out, listEntry{
			Name: p.Name, Note: p.Note, Host: host,
			OpusModel: m["ANTHROPIC_DEFAULT_OPUS_MODEL"], SonnetModel: m["ANTHROPIC_DEFAULT_SONNET_MODEL"],
			HaikuModel: m["ANTHROPIC_DEFAULT_HAIKU_MODEL"], FableModel: m["ANTHROPIC_DEFAULT_FABLE_MODEL"],
			SubagentModel: m["CLAUDE_CODE_SUBAGENT_MODEL"], Effort: m["CLAUDE_CODE_EFFORT_LEVEL"],
			HasKey:   config.GetProviderState(p).Key != config.KeyNone && !config.IsOfficial(p),
			Official: config.IsOfficial(p), Default: p.Name == store.Current,
		})
	}
	return out
}

// runList 列出所有配置及状态。官方档显示名走 i18n（评审①），其余原样。逐行对齐 npm 版 runList。
func runList(store *config.Store) {
	var cur *config.Provider
	for i := range store.Providers {
		if store.Providers[i].Name == store.Current {
			cur = &store.Providers[i]
			break
		}
	}
	fmt.Println("")
	curName := store.Current
	if cur != nil {
		curName = i18n.ProviderDisplayName(*cur)
	}
	fmt.Printf("  %s\n", i18n.T("list.default", curName))
	fmt.Printf("  %s\n", runtimeinfo.CurrentTerminalLine(store))
	for _, line := range tui.ProfileRows(store.Providers, store.Current) {
		fmt.Printf("  %s\n", line)
	}
	fmt.Println("")
}

func printHelp() {
	// 每行 `  <选项，补齐到 27 列>   <说明>`，说明列全部对齐（27 = 最长的一行 `    --subagent-model <tier>`；
	// 长选项前补 4 个空格，让 -- 和短选项行的 -- 对齐）。出现更长的选项时调这个宽度。
	row := func(flag, key string) { fmt.Printf("  %-27s   %s\n", flag, i18n.T(key)) }

	fmt.Println("Usage: xx [options] [name]")
	fmt.Println("")
	fmt.Println("  " + i18n.T("cli.desc"))
	fmt.Println("")
	fmt.Println("Commands:")
	row("update", "cli.cmd.update")
	fmt.Println("")
	fmt.Println("Arguments:")
	row("name", "cli.arg.name")
	fmt.Println("")
	fmt.Println("Options:")
	row("-s, --session", "cli.opt.session")
	row("-l, --list", "cli.opt.list")
	row("    --json", "cli.opt.json")
	row("-q, --quiet", "cli.opt.quiet")
	row("    --model <tier>", "cli.opt.model")
	row("    --subagent-model <tier>", "cli.opt.subagentModel")
	row("    --effort <level>", "cli.opt.effort")
	row("    --check", "cli.opt.check")
	row("    -- <claude args...>", "cli.opt.passthrough")
	row("    --store-dir <dir>", "cli.opt.storeDir")
	row("    --default-scope <s>", "cli.opt.defaultScope")
	row("    --lang <zh|en>", "cli.opt.lang")
	row("-v, --version", "cli.opt.version")
	row("-h, --help", "cli.opt.help")
}

func backupCommand(file string) string {
	dst := file + ".bak"
	if runtime.GOOS == "windows" {
		return fmt.Sprintf("Copy-Item -LiteralPath %s -Destination %s", psQuote(file), psQuote(dst))
	}
	return fmt.Sprintf("cp %s %s", shQuote(file), shQuote(dst))
}

func psQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func shQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'"
}

func quoteArg(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
}
