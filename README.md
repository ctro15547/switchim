# vim 输入法自动切换（switchd + VSCode 扩展 + OpenIDEA 插件）

配合 VSCodeVim 使用：离开 Insert 模式自动切英文，进入 Insert 模式时**根据光标处的文字**智能决定切中文还是英文 —— 中文注释里进插入模式自动上中文，代码行里保持英文。这是 VSCodeVim 内置 `autoSwitchInputMethod` 做不到的。支持 macOS 与 Windows，同一套决策也服务 OpenIDEA（见下文 OpenIDEA 插件一节）。

架构上按「多 IDE、多平台」设计：一个 Go 写的本地 daemon（`switchd`）独占平台相关的输入法后端和决策大脑，IDE 插件只是薄客户端。客户端各自负责模式信号——VSCode 借 VSCodeVim 官方钩子 + 握手，OpenIDEA 用官方插件事件直驱——决策逻辑只有一份。

**模式检测的分工**（重要设计）：扩展代码读不到 `vim.mode` 上下文键（VSCode 没有提供 getContext 命令，VSCodeVim 源码也明确确认过），所以模式变化信号完全借道 **VSCodeVim 官方的 `autoSwitchInputMethod` 钩子**，并做了一个握手：daemon 的 `obtainIMCmd`（vim 每次**离开**插入时必调用）返回固定标记 `__switchd_pending__` 而非真实输入法；vim 把标记存为 savedIMKey，由于标记永远 ≠ defaultIM，vim **每次进入插入都会**调 `switchIMCmd(标记)`（原版 vim 在上次输入法就是英文时是静默的）——daemon 识别标记即翻转阶段（phase=insert），离开时 obtain 把阶段翻回 normal。扩展轮询 `/v1/phase` 感知翻转，在进入插入后做文字感知的二次决策。信号 100% 全覆盖，且 daemon 不在线时 shim 自动降级为真实 im-select 行为。

## 目录结构

```
switchd/              Go daemon（决策大脑 + 平台后端 + HTTP API）
  cmd/switchd/        入口：单例管理、endpoint 文件、信号处理
  cmd/switchim/       托盘 App（macOS 菜单栏 / Windows 任务栏托盘）
  internal/ime/       平台后端接口 + macOS JXA / Windows HKL 实现
  internal/decision/  策略链（纯逻辑，有单元测试）
  internal/config/    ~/.switchd/config.json 读写
  internal/server/    /v1 HTTP API
vscode-ext/           VSCode 薄客户端（TypeScript，零运行时依赖）
  src/extension.ts    轮询 vim.mode、模式切换时调 daemon
  src/features.ts     特征提取（注释检测 / CJK 密度，纯函数）
  src/client.ts       零依赖 HTTP 客户端
openidea-ext/         OpenIDEA 插件（Rust/WASM，官方 input-mode-changed 事件直驱）
  src/lib.rs          事件处理 + 组件内派生特征（只发送布尔/比例，不发原始文本）
  dist/plugin.wasm    运行构建命令后生成的插件产物
```

## 快速开始（macOS App 版，推荐）

```bash
cd switchd && ./build_app.sh
```

产物 `dist/SwitchIM.app`：拖到「应用程序」文件夹，**双击即用**——菜单栏出现圆环图标，后台服务自动启动，VSCode 扩展自动发现（`~/.switchd/endpoint.json`），vim 钩子自动重写到 App 内二进制（`~/.switchd/bin/`，settings.json 无需改动）。

菜单栏图标功能：

- `● 服务运行中 127.0.0.1:41110` / `○ 服务已停止`
- `输入法: 英文/中文`（2 秒刷新）
- `中文输入法 ▸`（子菜单自动列出系统已启用的中文输入法——macOS 从 TIS 输入源筛选中文输入法模式，过滤 ABC / 表情与符号等键盘布局与系统项；勾选即切中文时使用的输入法，点击即改写 `~/.switchd/config.json` 的 `im.zh` 并即时生效——若系统当前正用着旧的中文输入法，会跟着切到新选的。新装或启用输入法后重启 SwitchIM 即可刷新列表）
- `停止服务 / 启动服务`
- `开机自启`（写入 `~/Library/LaunchAgents/com.switchim.app.plist`，登录时拉起；仅写文件不立即加载，不会出现第二个图标）
- `退出`

单实例保护：重复双击或 launchd 重复拉起时，后来者通过 flock 锁自动退出，永远只有一个图标。日志在 `~/.switchd/switchim-YYYY-MM-DD.log`（按天切分，保留 7 天）。

App 内置同一 daemon 核心（`internal/daemon` 包），与 CLI 版 `./bin/switchd` 完全等价，可互换使用。

> **分发与首次打开（macOS）**
>
> 当前构建为 ad-hoc 签名（无 Apple 开发者证书），且仅支持 **Apple Silicon（M 系列）** 芯片，Intel Mac 无法运行。
>
> 从网络下载后 Gatekeeper 会拦截，请任选其一：
>
> - 在「应用程序」里右键 `SwitchIM.app` → 打开 → 确认打开
> - 终端执行：`xattr -dr com.apple.quarantine /Applications/SwitchIM.app`

## 快速开始（Windows App 版）

前提：机器上要有英文键盘和中文输入法两个 HKL。Windows 默认预装美式键盘（`04090409`）+ 微软拼音（`08040804`），通常无需把英语加进语言列表即可互切；若 daemon 启动日志警告「未检测到英文键盘」（列表里只有微软拼音的极简系统），再去 设置 → 时间和语言 → 语言和区域 添加「英语(美国)」。装了搜狗的话其 ID 为 `E0200804`，托盘菜单里选一下即改绑。

```bat
cd switchd && build_win.bat
```

产物 `dist\switchim.exe`（托盘 App）：放到固定位置（如 `D:\Tools\`），**双击即用**——任务栏托盘出现圆环图标，后台服务自动启动，VSCode 扩展自动发现（`%USERPROFILE%\.switchd\endpoint.json`），vim 钩子自动复制到 `%USERPROFILE%\.switchd\bin\vim-im.exe`（每次启动刷新，settings.json 无需改动）。`dist\switchd.exe` 是不带托盘的 CLI 版，二者等价可互换。可在 Windows 上运行 `build_win.bat` 从源码构建。

托盘图标功能与 macOS 菜单栏一致（服务状态 / 当前输入法 / 中文输入法子菜单 / 停止-启动 / 开机自启 / 退出）。中文输入法子菜单自动列出系统已启用的中文输入法——遍历当前加载的 HKL 列表并按语言过滤掉英文布局；勾选即切中文时使用的输入法，点击即改写 `~/.switchd/config.json` 的 `im.zh` 并即时生效（新装或启用输入法后重启 SwitchIM 刷新列表）。开机自启写入注册表 `HKCU\...\CurrentVersion\Run`；单实例用独占打开的锁文件保护，重复双击自动退出。日志在 `%USERPROFILE%\.switchd\switchim-YYYY-MM-DD.log`（按天切分，保留 7 天）。

### 配置 VSCodeVim（Windows，一次性）

```json
"vim.autoSwitchInputMethod.enable": true,
"vim.autoSwitchInputMethod.defaultIM": "04090409",
"vim.autoSwitchInputMethod.obtainIMCmd": "C:\\Users\\<用户名>\\.switchd\\bin\\vim-im.exe im get",
"vim.autoSwitchInputMethod.switchIMCmd": "C:\\Users\\<用户名>\\.switchd\\bin\\vim-im.exe im switch {im}"
```

`defaultIM` 必须是英文键盘的 HKL `04090409`：握手依赖「标记 ≠ defaultIM」保证每次进入插入都会通知 daemon。

## 快速开始（CLI 版）

### 1. 运行 daemon

```bash
cd switchd
go build -o bin/switchd ./cmd/switchd
./bin/switchd
```

Windows 上等价为 `go build -o bin\switchd.exe ./cmd/switchd` 再运行 `bin\switchd.exe`（或直接用 `build_win.bat` 的产物）。

监听 `127.0.0.1:41110`，并把端口写进 `~/.switchd/endpoint.json` 供客户端发现。再次运行同一命令会探测到已有实例并直接退出（单例）。`Ctrl-C` 停止并清理。

首次运行会在 `~/.switchd/config.json` 生成默认配置（各平台默认输入源不同：macOS 为 ABC / 搜狗，Windows 为 `04090409` 英文 / `08040804` 微软拼音）：

```json
{
  "im": {
    "en": "com.apple.keylayout.ABC",
    "zh": "com.sogou.inputmethod.sogou.pinyin"
  },
  "strategy": {
    "commentCJK": true,
    "lineCJKThreshold": 0.3,
    "fileTypes": { "markdown": "zh", "txt": "zh", "plaintext": "zh" },
    "defaultTarget": "en"
  },
  "blur": { "enable": true, "watch": ["openidea"], "leaveTarget": "zh" },
  "port": 41110
}
```

daemon 启动时还会生成两个 vim 钩子脚本：`~/.switchd/bin/vim-im-get` 和 `~/.switchd/bin/vim-im-switch`（内部调 `switchd im get/switch`，daemon 不在线时自动降级为直连系统接口）。

### 2. 配置 VSCodeVim（一次性）

VSCode 用户 `settings.json`：

```json
"vim.autoSwitchInputMethod.enable": true,
"vim.autoSwitchInputMethod.defaultIM": "com.apple.keylayout.ABC",
"vim.autoSwitchInputMethod.obtainIMCmd": "~/.switchd/bin/vim-im-get",
"vim.autoSwitchInputMethod.switchIMCmd": "~/.switchd/bin/vim-im-switch {im}"
```

这四行让 VSCodeVim 在每次模式切换时通知 daemon：离开 Insert 切英文、进入 Insert 恢复上次输入法，全部由 VSCodeVim 自己触发，可靠性等同其内置功能。

### 3. 安装 VSCode 扩展（文字感知层）

```bash
cd vscode-ext
npm install && npm run compile
```

然后在 VSCode 里：`F5` 启动扩展开发主机测试，或打包安装：

```bash
npx @vscode/vsce package
code --install-extension vim-ime-switcher-0.2.7.vsix
```

扩展轮询 daemon 的 `/v1/phase`（100ms，可在设置调）感知 vim 阶段；进入 Insert 后立即提取特征（注释检测 / CJK 密度 / 文件类型）发给 daemon 二次决策——若决策与 VSCodeVim 刚恢复的输入法不同，再切一次；相同则零开销跳过。状态栏右侧显示当前状态；daemon 不在线时显示 `⚠ switchd`（此时 VSCodeVim 的基础切换仍然工作）。

## 决策链（daemon 内，`/v1/decide`）

进入 Insert 时按顺序匹配，命中即停：

1. **手动覆盖**（`/v1/override` 设置，清除前始终生效）
2. **光标前字符是中文** → 中文（光标前最后一个非空白字符是 CJK —— 「接着光标处继续打字」的信号，macOS 原生自动切换同款模型。行首时向前跨行回看、空行截断，默认回看 200 字符，扩展设置 `vimIme.lookBehindChars` 可调）
3. **注释含中文** → 中文（光标前缀是注释且其中含 CJK）
4. **光标前字符是英文/数字** → 英文（与上一条对称：接着代码或英文段落继续写，压过 markdown 等文件类型的中文默认）
5. **光标前文本 CJK 密度** ≥ 0.3 → 中文；若光标前没有任何有效内容（`I`、行首，只有空白/注释符），改按**整行**密度判断（`line-cjk-context`），光标前有真实代码内容时此兜底不生效
6. **整行没有任何中文字符** → 英文（`line-no-cjk`，保护 markdown 里的英文段落/代码块/链接行不被文件类型规则强切中文）
7. **文件类型规则** → 如 markdown/txt/plaintext 默认中文（只对「有部分中文痕迹」或「完全无信号」（如空行新起段落）的行生效）
8. **默认** → 英文

离开 Insert 时无条件切英文。所有文本特征都以**光标为界**——光标后面的内容不参与判断。

## 焦点感知（失焦/回归）

扩展跟踪编辑器焦点（`onDidChangeActiveTextEditor` + `onDidChangeWindowState`）：

- **焦点离开编辑器**（点去终端、输出面板、其他应用）：清掉变色描边，并把输入法切到**中文**（`source:"blur"` 的切换不影响 vim 阶段）——在外面打字符合中文语境；
- **焦点回到编辑器**：切回**英文**（回来先跑 normal 命令），若 vim 仍处于插入模式则显示绿色描边，下次进入插入时照常按文字决策；
- 回到的是终端/输出面板（而非编辑器）时不算回归，保持中文。

已知盲区：点到**侧边栏**（资源管理器、搜索框）时 VSCode 不认为编辑器失焦，无事件可订阅。整个行为可用 `vimIme.blurSwitchIM` 关闭。

注释检测目前是行前缀启发式（`//` `#` `/*` `*` `<!--` `--` `%` `;`，可在扩展设置里改）；块注释中间的非前缀行识别不到，后续可升级为 TextMate token 判定，daemon 契约不变。

### daemon 前台监视 —— OpenIDEA 失焦/回归（Windows + macOS）

OpenIDEA 的插件 API（v0.1.40）拿不到编辑器失焦和窗口失焦事件，所以 daemon 自己盯着前台应用（500ms 轮询，按进程可执行名判断；判定规则与轮询循环跨平台共享，取前台应用的方式各平台实现：Windows 用 `GetForegroundWindow`，macOS 用 `lsappinfo`——直接问 LaunchServices，**不需要**辅助功能/自动化授权）：

- **切出被监视应用**（Windows 默认 `openidea.exe`，macOS 默认 `openidea`）：记录当前输入法，切到**中文**（`source:"blur"`，不碰 vim 阶段）——在外面打字符合中文语境；
- **切回被监视应用**：恢复离开前记录的那个输入法（insert 模式中途切走再回来还是中文，normal 回来还是英文）；未记录时不动作；
- 被监视应用之间互切算「回归」；锁屏/无前台窗口只更新状态不切换；`/v1/override` 手动覆盖期间监视器完全让路（不记录、不切换、不恢复）。

配置段（`~/.switchd/config.json`，改动需重启 daemon；`watch` 按平台写可执行名）：

```json
"blur": {
  "enable": true,
  "watch": ["openidea.exe"],
  "leaveTarget": "zh"
}
```

```json
"blur": {
  "enable": true,
  "watch": ["openidea"],
  "leaveTarget": "zh"
}
```

已知边界：**应用内部焦点变化（编辑器 → 终端/侧栏）不切**——OS 只看得到前台窗口切换；VSCode 不在默认监视列表（扩展自己管理 blur），需要可加进 `watch`；macOS 锁屏时前台是 loginwindow，属于「切出」语义——锁屏会记录编辑器输入法并切中文，解锁回到编辑器时恢复，与普通切出一致。

## OpenIDEA 插件（第三客户端）

OpenIDEA（内置 vim 模式的开源 IDE）没有 VSCodeVim 那样的钩子可借，但官方插件 API（1.4+）把模式变化直接递给插件：`input-mode-changed` 事件自带 `{path, mode, sub}`，进插入时 `document()` + `selections()` 直接读光标上下文——**不需要握手、不需要轮询**，链路比 VSCode 短得多。

### 使用步骤

1. 到 [GitHub Releases](https://github.com/ctro15547/switchim/releases) 下载对应平台的客户端（macOS：`SwitchIM.app.zip`；Windows：`switchim-windows-v*.zip`），解压并运行，确认托盘出现圆环图标且服务运行中；
2. 在 OpenIDEA 中打开 Settings › Plugins，安装 `SwitchIM Vim IME`（从 Release 附件 `.oiplugin` 或插件市场），并同意四项权限；
3. 打开项目并启用 Vim 模式（Tools › Vim）；
4. 开始编辑：离开插入模式自动切英文，进入插入模式根据光标处文字自动切中文或英文。

- 进入插入：在 WASM 组件内按 vscode-ext 同款启发式提取**派生特征**（注释前缀 / CJK 密度 / 跨行回看，默认参数一致），只发送布尔值与比例（`lineCJKRatio` + `signals`），**原始编辑器文本不通过回环 HTTP 发送**，POST `/v1/decide` 二次决策；
- 离开插入：POST `leave-insert`，daemon 无条件切英文；
- 失焦/回归：插件 API 拿不到失焦事件，由 daemon 前台监视兜底（OpenIDEA 在默认监视列表，见上一节）；
- 已知延迟：前端事件攒批 500ms 才到达插件，Esc 后切英文最坏慢半秒。

0.1.1 起插件依赖 `signals` 派生字段，需先更新 switchd（本仓库同步版本）再安装插件；旧版 daemon 会忽略未知字段导致部分策略退化。0.1.2 更新插件说明，直接提供客户端下载地址与使用步骤。

从 [Releases](https://github.com/ctro15547/switchim/releases) 下载 `switchim.vim-ime-*.oiplugin` 后，选择 OpenIDEA › Settings › Plugins › Install Plugin from Disk… 安装；或在 Settings › Plugins › Available 中搜索 `SwitchIM Vim IME` 安装。也可自行构建插件（`openidea-ext/dist/` 下生成插件包，或在开发时运行 `openidea-plugin link` 并 Reload）。安装时确认四项权限：`events` / `events.input`（订阅 vim 模式变化）、`editor.read`（在 WASM 组件内读编辑器文本计算派生特征，**原始文本不发送**）、`net:127.0.0.1`（**仅**访问本机 `http://127.0.0.1:41110` 的 switchd 决策服务，不访问外网）。前提：daemon 在运行，OpenIDEA 的 vim 模式已开启（Tools › Vim）。daemon 随本仓库 GitHub Release 附件分发（`SwitchIM.app.zip` / `switchim-windows-v*.zip`），也可从源码构建。开发与构建细节见 `openidea-ext/README.md`。

## HTTP API（仅 127.0.0.1）

| 端点 | 说明 |
|---|---|
| `GET /v1/health` | 存活检查，返回版本和后端名 |
| `GET /v1/current` | 当前输入源 `{"id","logical"}` |
| `GET /v1/phase` | vim 阶段 `{"phase":"insert"\|"normal","seq":N}`（seq 单调递增，客户端据此感知变化） |
| `GET /v1/sources` | 已启用的输入源列表（配置校验与托盘菜单用；macOS 条目额外带 `type` / `languages` 元数据） |
| `POST /v1/switch` | `{"logical":"zh"}` 或 `{"id":"..."}`，直接切换；`"source":"vim"` 时同步更新阶段 |
| `POST /v1/decide` | `{"event":"enter-insert"\|"leave-insert","features":{...}}`，决策并切换；`"switch":false` 只决策不切；目标与当前一致时零开销跳过 |
| `POST /v1/override` | `{"target":"zh"\|"en"\|"auto"}`，手动覆盖 |

features 字段：

- 通用字段（所有客户端）：`fileType`（languageId）、`inComment`、`commentHasCJK`、`lineCJKRatio`（当前行光标前缀的 CJK 密度）。
- 旧版文本字段（VSCode / nvim 客户端发送，daemon 保留兼容）：`lineText`（当前行光标前缀）、`fullLineText`（整行）、`afterCursorText`（光标后窗口）、`beforeCursorText`（光标前文本，可跨行回看）。
- 派生信号（OpenIDEA 插件发送，只含布尔值/比例、不含原始文本；`signals` 存在时优先于旧版文本字段）：
  - `signals.charBeforeCJK` / `signals.charBeforeAlnum`：光标前最后一个非空白字符（跨行回看、空行截断）是 CJK / 英文数字下划线；
  - `signals.linePrefixHasCJK` / `signals.linePrefixHasAlnum`：当前行光标前缀是否含 CJK / 代码字母；
  - `signals.lineEmpty` / `signals.lineHasCJK`：整行是否为空（长度 0） / 整行是否含 CJK；
  - `signals.afterCursorHasText` / `signals.afterCursorCJKRatio` / `signals.fullLineCJKRatio`：光标后窗口是否有内容及其 CJK 密度、整行 CJK 密度（line-context 兜底用）。

curl 自测示例：

```bash
curl -s http://127.0.0.1:41110/v1/health
curl -s -X POST http://127.0.0.1:41110/v1/decide \
  -d '{"event":"enter-insert","features":{"inComment":true,"commentHasCJK":true}}'
```

## 测试

```bash
cd switchd && go test ./...            # 决策链 / 阶段握手 / blur 判定 / HTTP API
cd openidea-ext && cargo test          # 插件特征提取与事件处理（host 目标，mock host）
```

## 已知边界

- **搜狗的 Shift 中英切换**是搜狗内部状态，macOS/Windows 都不可编程。本方案用的是「英文键盘 ↔ 中文输入法」两个 HKL 互切的通行模型（Windows 默认预装美式键盘，无需改语言列表）。
- 建议关闭 macOS 系统设置里的「自动切换到文稿的输入法」，避免和 daemon 打架。
- Windows 已知边界：前台窗口提权（管理员）而 daemon 未提权时，切换会被 UIPI 拦下并在日志报错；不要在「中文(简体，中国)」下再添加第二个「美式键盘」输入法 —— 它和微软拼音共享同一个 HKL（`08040804`），切换无法区分。
- osascript 每次切换约 85ms（进程启动为主），实测 Esc 后立即进入正常打字无感。以后需要更快可换 cgo 原生 TIS 实现，接口不变。
- `vim.mode` 上下文键只能用于 `when` 条件，扩展 JS 代码读不到（无 getContext 命令）——所以模式信号走 VSCodeVim 官方钩子 + daemon 阶段推断，见架构说明。

## 路线图

1. ✅ macOS daemon + VSCode 扩展（本仓库现状）
2. ✅ Windows 后端（user32 HKL + `WM_INPUTLANGCHANGEREQUEST`，托盘 App 同步支持）
3. ✅ OpenIDEA 插件（Rust/WASM 薄客户端，官方 `input-mode-changed` 事件直驱；失焦由 daemon 前台监视覆盖）
4. daemon 二进制随插件捆绑分发（插件包内嵌 + 单例锁抢占），用户零安装
5. JetBrains IDEA 插件（Kotlin 薄客户端：IdeaVim 模式监听 + 特征提取 + 调同一 daemon）
