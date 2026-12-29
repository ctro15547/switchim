# SwitchIM Vim IME for OpenIDEA

[OpenIDEA](https://github.com/l0ng-ai/openidea) 内置 vim 模式的输入法自动切换插件，是
[switchim](../../) 的第三个客户端（macOS/Windows daemon + VSCode 扩展之后）。

> **前置条件：必须在本机运行 switchd**（托盘 App `switchim.exe` / `SwitchIM.app`）。
> 插件本身不含输入法切换能力，只负责监听 vim 模式变化并向本机 daemon 请求决策；
> daemon 不在线时插件静默降级，输入法不会切换。

离开插入模式自动切英文；进入插入模式时**按光标处的文字**智能决策——中文注释里上中文，
代码行保持英文。决策由本机 [switchd](../switchd/) 完成（`127.0.0.1:41110/v1/decide`），
与 VSCode 扩展共用同一决策大脑和策略链。

## 快速使用

1. 到 [https://github.com/ctro15547/switchim](https://github.com/ctro15547/switchim) 的 **Releases** 下载对应平台的客户端（macOS：`SwitchIM.app.zip`；Windows：`switchim-windows-v*.zip`），解压并运行，确认托盘出现圆环图标且服务运行中。
2. 在 OpenIDEA 中打开 Settings › Plugins，安装 `SwitchIM Vim IME` 并同意四项权限。
3. 打开项目，启用 Vim 模式（Tools › Vim）。
4. 开始编辑：离开插入模式自动切英文，进入插入模式根据光标处文字自动切中文或英文。

## 与 VSCode 方案的差异

| | VSCode 扩展 | OpenIDEA 插件 |
|---|---|---|
| 模式信号 | VSCodeVim 官方钩子 + 阶段握手 + 轮询 `/v1/phase` | 官方插件事件 `input-mode-changed`（API 1.4+） |
| 文本特征 | 扩展侧轮询编辑器提取，随请求发送文本字段 | WASM 组件内提取并只发送派生布尔/比例（`signals`），原始文本不出组件 |
| 调 daemon | HTTP（零依赖客户端） | WASM 沙箱内 `net.fetch`（loopback HTTP，权限 `net:127.0.0.1`） |

OpenIDEA 没有内置输入法切换，也没有 VSCodeVim 那样的钩子可借用——但插件 API 把
模式变化直接递给插件，所以**不需要握手、不需要轮询**，链路比 VSCode 短得多。
0.1.1 起请求携带 `signals` 派生字段，需要配套的 switchd（本仓库同步版本，见根
README 的 `/v1/decide` 字段说明）；VSCode / nvim 客户端仍走旧文本字段路径。

## 行为

- 订阅 `input-mode-changed`（`{path, mode, sub}`），`insert`/`replace` 视为进入插入。
- 进入插入：`ctx.editor()` 拿全文和光标（UTF-16 列），在 WASM 组件内按
  `features.ts` 同款启发式计算**派生特征**（注释前缀检测、CJK 占比、光标前跨行
  回看 ≤200 字符），POST `{"event":"enter-insert","features":{…}}`。
  **原始编辑器文本（`lineText` / `fullLineText` / `afterCursorText` /
  `beforeCursorText`）只留在组件内，不通过回环 HTTP 发送。**
- 离开插入：POST `{"event":"leave-insert"}`，daemon 无条件切英文。
- 不去重：每个 `input-mode-changed` 事件都发一次 decide（WASM 实例空闲即被回收，
  跨事件状态可能丢；daemon 对“已在目标上”的 decide 幂等跳过）。
- daemon 不在线：静默降级（日志 Debug 级），输入法保持不变。
- 已知延迟：前端事件攒批 500ms 才到达插件，Esc 后切英文最坏慢半秒。

特征提取的默认参数与 vscode-ext 一致（注释前缀 9 个、lookBehind 200、lookAhead 80）。

### 发送的字段

请求体只含布尔值、比例和语言 ID，没有原始文本：

```json
{
  "fileType": "go",
  "inComment": true,
  "commentHasCJK": true,
  "lineCJKRatio": 0.67,
  "signals": {
    "charBeforeCJK": true,
    "charBeforeAlnum": false,
    "linePrefixHasCJK": true,
    "linePrefixHasAlnum": false,
    "lineEmpty": false,
    "lineHasCJK": true,
    "afterCursorHasText": false,
    "afterCursorCJKRatio": 0,
    "fullLineCJKRatio": 0.67
  }
}
```

- `lineCJKRatio`：当前行光标前缀的 CJK 密度（非空白字符口径）。
- `signals.charBeforeCJK` / `signals.charBeforeAlnum`：光标前最后一个非空白字符
  （跨行回看、空行截断）是 CJK / 英文数字下划线。
- `signals.linePrefixHasCJK` / `signals.linePrefixHasAlnum`：当前行光标前缀是否
  含 CJK / 代码字母（英文数字下划线）。
- `signals.lineEmpty` / `signals.lineHasCJK`：整行是否为空 / 整行是否含 CJK。
- `signals.afterCursorHasText` / `signals.afterCursorCJKRatio` /
  `signals.fullLineCJKRatio`：光标后窗口（≤80 字符）是否有内容及其 CJK 密度、
  整行 CJK 密度，用于 line-context 兜底。

旧版 daemon 不认识 `signals` 会退化（只剩注释/前缀密度等有限策略），所以升级
顺序是先更新 switchd，再安装新插件。

## 开发

```sh
cargo test                # 特征派生与事件处理测试（SDK mock host，host 目标）
openidea-plugin build     # → dist/plugin.wasm，并按安装流程校验
openidea-plugin link      # 链接到 IDE 插件目录（Settings › Plugins › Reload 生效）
```

`openidea-plugin` 工具和 SDK 依赖锁定在 tag `v0.1.40`（IDE 0.1.40 =
Plugin API 1.4，`input-mode-changed` 正是 1.4 加入的）。

## 安装

Settings › Plugins › Install Plugin from Disk…，选择 `dist/` 下的插件包
（或 `openidea-plugin link` 的开发目录）。安装时确认四项权限：

- `events` + `events.input` —— 订阅 vim 模式变化事件
- `editor.read` —— 在 WASM 组件内读取编辑器文本计算派生特征（原始文本不发送）
- `net:127.0.0.1` —— **仅**访问本机回环地址 `http://127.0.0.1:41110` 的 switchd 决策服务，不访问外网

前提：托盘 App（switchim.exe）在运行；OpenIDEA 的 vim 模式已开启（Tools › Vim）。

### 获取 switchd

switchd 随 [switchim](https://github.com/ctro15547/switchim) 仓库的 GitHub Release 附件分发
（macOS 的 `SwitchIM.app` / Windows 的 `switchim.exe`），也可以从源码构建（见仓库根
README 的「快速开始」）。macOS 与 Windows 均已支持。
