#!/usr/bin/env node
/**
 * cc-x —— Claude Code API 切换器（命令：xx）
 *
 * 入口：解析 CLI 参数 → 分派到 CLI 路径（--list / xx <name> / -s）或交互菜单（TUI）。
 *
 * 铁律：API、密钥和模型映射只走 9 个受管环境变量（effort 走 --effort、选档走 --model 启动参数，见 env/session.ts effortArgs / modelArgs）；唯一配置写入是用户主动触发的 onboarding 布尔字段。详见 AGENTS.md / plan §2。
 */
import { createRequire } from 'node:module';
import { Command, Option } from 'commander';

import { launchSession } from './actions.js';
import { getProviderState, loadStore, peekStoreLang, resolveStorePaths, StoreError, type Provider, type Store, type StorePaths } from './config/store.js';
import { loadPresets } from './config/presets.js';
import { setDefault } from './env/default.js';
import { normalizeTier } from './env/session.js';
import { providerDisplayName, resolveLang, setLang, T } from './i18n/index.js';
import { buildListEntries } from './listjson.js';
import { currentTerminalLine } from './runtime-info.js';
import { openMenu, profileRows } from './ui/menus.js';
import { runUpdate } from './update/update.js';

const require = createRequire(import.meta.url);
const pkg = require('../package.json') as { version: string };

type DefaultScope = 'user' | 'process';
type Lang = 'zh' | 'en';

interface GlobalOpts {
  session?: boolean;
  list?: boolean;
  json?: boolean;
  quiet?: boolean;
  check?: boolean;
  /** 命令行原始值；只接受四个档位名（validateLaunchOpts 校验），启动前经 normalizeTier 规范化。 */
  model?: string;
  subagentModel?: string;
  effort?: string;
  /** `--` 之后的参数，原样传给 claude（在 main() 里先于 commander 拆出）。 */
  passthrough?: string[];
  storeDir?: string;
  defaultScope: DefaultScope;
  lang?: Lang;
}

/** 从 argv 里轻量预读一个带值参数（`--name v` 或 `--name=v`），用于 parse 前定语言。 */
function peekArg(argv: string[], name: string): string | undefined {
  for (let i = 0; i < argv.length; i++) {
    const a = argv[i];
    if (a === name) return argv[i + 1];
    if (a && a.startsWith(`${name}=`)) return a.slice(name.length + 1);
  }
  return undefined;
}

const VALID_EFFORTS = ['auto', 'low', 'medium', 'high', 'xhigh', 'max', 'ultracode'];

function main(): void {
  // help/version 在 commander parse 时就打印，故须**在建命令前**定好语言：
  // --lang > providers.json 的 lang（只读探测，不生成文件）> 环境 > 默认 zh。
  // `--` 之后全部原样传给 claude，不交给 commander（否则无名字时第一个词会被当成配置名）。
  const fullArgv = process.argv;
  const dd = fullArgv.indexOf('--', 2);
  const argv = dd === -1 ? fullArgv : fullArgv.slice(0, dd);
  const passthrough = dd === -1 ? [] : fullArgv.slice(dd + 1);
  const earlyLang = peekArg(argv, '--lang');
  const lang = earlyLang === 'en' ? 'en' : earlyLang === 'zh' ? 'zh' : undefined;
  const storeLang = peekStoreLang(resolveStorePaths(peekArg(argv, '--store-dir')));
  setLang(resolveLang(lang, storeLang));

  const program = new Command();
  program
    .name('xx')
    .description(T('cli.desc'))
    .helpOption('-h, --help', T('cli.opt.help'))
    .version(pkg.version, '-v, --version', T('cli.opt.version'))
    .argument('[name]', T('cli.arg.name'))
    .option('-s, --session', T('cli.opt.session'))
    .option('-l, --list', T('cli.opt.list'))
    .option('--json', T('cli.opt.json'))
    .option('-q, --quiet', T('cli.opt.quiet'))
    .option('--model <tier>', T('cli.opt.model'))
    .option('--subagent-model <tier>', T('cli.opt.subagentModel'))
    .addOption(new Option('--effort <level>', T('cli.opt.effort')).choices(VALID_EFFORTS))
    .option('--check', T('cli.opt.check'))
    .option('--store-dir <dir>', T('cli.opt.storeDir'))
    .addOption(
      // [P1] 严格校验：拼错（如 proces）直接报错退出，不静默回退到危险的持久化路径。
      new Option('--default-scope <scope>', T('cli.opt.defaultScope')).choices(['user', 'process']).default('user'),
    )
    .addOption(new Option('--lang <lang>', T('cli.opt.lang')).choices(['zh', 'en']))
    // 子命令优先于顶层 [name] 位置参数：`xx update` 命中这里而不是找名为 update 的配置。
    .command('update')
    .description(T('cli.cmd.update'))
    .action(async () => {
      await runUpdate(pkg.version);
    });

  program
    .action(async (name: string | undefined, raw: GlobalOpts) => {
      await dispatch(name, { ...normalizeOpts(raw), passthrough });
    });

  void program.parseAsync(argv);
}

function normalizeOpts(raw: GlobalOpts): GlobalOpts {
  const scope = raw.defaultScope === 'process' ? 'process' : 'user';
  const lang = raw.lang === 'en' ? 'en' : raw.lang === 'zh' ? 'zh' : undefined;
  return { ...raw, defaultScope: scope, lang };
}

/** 按参数把请求分派到对应路径。 */
async function dispatch(name: string | undefined, opts: GlobalOpts): Promise<void> {
  const bad = validateLaunchOpts(opts);
  if (bad) {
    console.error(`  ${bad}`);
    process.exitCode = 1;
    return;
  }
  const paths = resolveStorePaths(opts.storeDir);
  let store: Store;
  try {
    store = loadStore(paths);
  } catch (e) {
    if (e instanceof StoreError) {
      // store 不可用，按 --lang/环境定语言（拿不到 store.lang）。绝不重建、不动用户数据。
      setLang(resolveLang(opts.lang));
      const head = e.kind === 'read' ? 'error.storeRead' : e.kind === 'format' ? 'error.storeFormat' : 'error.storeCorrupt';
      console.error(`  ${T(head, e.file)}`);
      console.error(`  ${T('error.storeCorruptHint')}`);
      if (e.kind === 'parse' || e.kind === 'format') {
        console.error(`  ${T('error.storeBackupHint', backupCommand(e.file))}`);
      }
      process.exitCode = 1;
      return;
    }
    throw e;
  }
  // 语言：--lang > providers.json lang > 环境 > 默认 zh。在产出任何文案前先定好。
  setLang(resolveLang(opts.lang, store.lang));

  if (opts.list) {
    if (opts.json) console.log(JSON.stringify(buildListEntries(store), null, 2));
    else runList(store);
    return;
  }
  // 非交互：-s / --check 不给名字时用默认配置（store.current），不再弹菜单
  if (!name && (opts.session || opts.check)) {
    const cur = store.providers.find((p) => p.name === store.current);
    if (!cur) {
      console.error(`  ${T('error.notFound', store.current)}`);
      process.exitCode = 1;
      return;
    }
    name = cur.name;
  }
  if (name) {
    const target = findProviderForCli(store, name);
    if (!target) {
      console.error(`  ${T('error.notFound', name)}`);
      console.error(`  ${T('error.existing', store.providers.map((p) => providerDisplayName(p)).join(', '))}`);
      console.error(`  ${T('error.notFoundHint')}`);
      process.exitCode = 1;
      return;
    }
    if (opts.check) return; // 配置存在即成功；不启动、不写盘、不输出
    if (opts.session) {
      launchSession(target, {
        quiet: opts.quiet,
        model: normalizeTier(opts.model), // validateLaunchOpts 已保证给了值就是合法档位
        subagentModel: normalizeTier(opts.subagentModel),
        effort: opts.effort,
        passthrough: opts.passthrough,
      });
    } else runDefault(paths, store, target, opts.defaultScope);
    return;
  }
  await openMenu(paths, store, opts.defaultScope, pkg.version, loadPresets(opts.storeDir));
}

function findProviderForCli(store: Store, name: string): Provider | undefined {
  return store.providers.find((p) => p.name === name) ?? store.providers.find((p) => providerDisplayName(p) === name);
}

/** 选项组合校验（对齐 Go 版 parseArgs，检查顺序也一致）。返回错误文案，合法返回 undefined。 */
function validateLaunchOpts(o: GlobalOpts): string | undefined {
  // 与 Go 版一致：--model= / --subagent-model= / --effort= 给了空值是错误，不当作没给
  for (const [flag, v] of [['--model', o.model], ['--subagent-model', o.subagentModel], ['--effort', o.effort]] as const) {
    if (v !== undefined && v.trim() === '') return `${flag} requires a value`;
  }
  // --model / --subagent-model 只接受四个档位名，模型名等一律报错、不启动（命令行只选档，不改档位对应的模型）。
  // 文案走 i18n：这是不兼容改动的迁移提示，按界面语言出。
  for (const [flag, v] of [['--model', o.model], ['--subagent-model', o.subagentModel]] as const) {
    if (v !== undefined && normalizeTier(v) === undefined) return T('error.modelTier', flag, v);
  }
  if (!o.session && (o.model || o.subagentModel || o.effort || o.quiet || (o.passthrough?.length ?? 0) > 0)) {
    return '--model/--subagent-model/--effort/--quiet/-- only work with -s (session launch)';
  }
  if (o.json && !o.list) return '--json only works with -l';
  if (o.check && (o.session || o.list)) return '--check cannot be combined with -s or -l';
  return undefined;
}

/** `--list`：列出所有配置及状态。官方档显示名走 i18n（评审①），其余原样。 */
function runList(store: Store): void {
  const cur = store.providers.find((p) => p.name === store.current);
  console.log('');
  console.log(`  ${T('list.default', cur ? providerDisplayName(cur) : store.current)}`);
  console.log(`  ${currentTerminalLine(store)}`);
  for (const line of profileRows(store.providers, store.current)) {
    console.log(`  ${line}`);
  }
  console.log('');
}

/** 设为默认：写用户环境变量（或 dry-run）+ 更新 store.current。 */
function runDefault(paths: StorePaths, store: Store, p: Provider, scope: DefaultScope): void {
  warnIfNoKeyForDefault(p);
  const name = providerDisplayName(p);
  const r = setDefault(paths, store, p, scope);

  if (r.dryRun) {
    console.log(`  ${T('default.done', name)}`);
    console.log(`  ${T('default.dryRun')}`);
    console.log(`  ${T('default.hintSession', quoteArg(p.name))}`);
    return;
  }
  if (r.windows && !r.windows.ok) {
    console.error(`  ${T('default.failed', r.windows.error ?? '')}`);
    process.exitCode = 1;
    return;
  }
  if (r.unix?.unsupported) {
    console.error(`  ${T('default.fishUnsupported')}`);
    return;
  }
  console.log(`  ${T('default.done', name)}`);
  if (r.unix) console.log(`  ${T('default.unixWrote', r.unix.file)}`);
  console.log(`  ${T('default.hintSession', quoteArg(p.name))}`);
}

function warnIfNoKeyForDefault(p: Provider): void {
  if (getProviderState(p).key === 'noKey') {
    console.log(`  ${T('default.noKey', providerDisplayName(p))}`);
  }
}

function backupCommand(file: string): string {
  const dst = `${file}.bak`;
  if (process.platform === 'win32') {
    return `Copy-Item -LiteralPath ${psQuote(file)} -Destination ${psQuote(dst)}`;
  }
  return `cp ${shQuote(file)} ${shQuote(dst)}`;
}

function psQuote(s: string): string {
  return `'${s.replaceAll("'", "''")}'`;
}

function shQuote(s: string): string {
  return `'${s.replaceAll("'", `'"'"'`)}'`;
}

function quoteArg(s: string): string {
  return `"${s.replaceAll('"', '\\"')}"`;
}

main();
