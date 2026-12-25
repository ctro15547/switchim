# SwitchIM Vim IME for OpenIDEA

[OpenIDEA](https://github.com/l0ng-ai/openidea) 内置 vim 模式的输入法自动切换插件，是
[switchim](../../) 的第三个客户端（macOS/Windows daemon + VSCode 扩展之后）。

> **前置条件：必须在本机运行 switchd**（托盘 App `switchim.exe` / `SwitchIM.app`）。
> 插件本身不含输入法切换能力，只负责监听 vim 模式变化并向本机 daemon 请求决策；
> daemon 不在线时插件静默降级，输入法不会切换。

离开插入模式自动切英文；进入插入模式时**按光标处的文字**智能决策——中文注释里上中文，
代码行保持英文。决策由本机 [switchd](../switchd/) 完成（`127.0.0.1:41110/v1/decide`），
与 VSCode 扩展共用同一决策大脑和策略链。

## 与 VSCode 方案的差异

| | VSCode 扩展 | OpenIDEA 插件 |
|---|---|---|
| 模式信号 | VSCodeVim 官方钩子 + 阶段握手 + 轮询 `/v1/phase` | 官方插件事件 `input-mode-changed`（API 1.4+） |
| 文本特征 | 扩展侧轮询编辑器提取 | 事件自带编辑器上下文，`document()` + `selections()` 直接读 |
| 调 daemon | HTTP（零依赖客户端） | WASM 沙箱内 `net.fetch`（loopback HTTP，权限 `net:127.0.0.1`） |

OpenIDEA 没有内置输入法切换，也没有 VSCodeVim 那样的钩子可借用——但插件 API 把
模式变化直接递给插件，所以**不需要握手、不需要轮询**，链路比 VSCode 短得多。
daemon 侧零改动。

## 行为

- 订阅 `input-mode-changed`（`{path, mode, sub}`），`insert`/`replace` 视为进入插入。
- 进入插入：`ctx.editor()` 拿全文和光标（UTF-16 列），按 `features.ts` 同款启发式
  提取特征（注释前缀检测、CJK 占比、光标前跨行回看 ≤200 字符），POST
  `{"event":"enter-insert","features":{…}}`。
- 离开插入：POST `{"event":"leave-insert"}`，daemon 无条件切英文。
- 批内状态去重：同一阶段重复事件只发一次 decide。
- daemon 不在线：静默降级（日志 Debug 级），输入法保持不变。
- 已知延迟：前端事件攒批 500ms 才到达插件，Esc 后切英文最坏慢半秒。

特征提取的默认参数与 vscode-ext 一致（注释前缀 9 个、lookBehind 200、lookAhead 80）。

## 开发

```sh
cargo test                # 逻辑测试（SDK mock host，host 目标）
openidea-plugin build     # → dist/plugin.wasm，并按安装流程校验
openidea-plugin link      # 链接到 IDE 插件目录（Settings › Plugins › Reload 生效）
```

`openidea-plugin` 工具和 SDK 依赖锁定在 tag `v0.1.40`（IDE 0.1.40 =
Plugin API 1.4，`input-mode-changed` 正是 1.4 加入的）。

## 安装

Settings › Plugins › Install Plugin from Disk…，选择 `dist/` 下的插件包
（或 `openidea-plugin link` 的开发目录）。安装时确认四项权限：

- `events` + `events.input` —— 订阅 vim 模式变化事件
- `editor.read` —— 读取光标前后文本做决策
- `net:127.0.0.1` —— **仅**访问本机回环地址 `http://127.0.0.1:41110` 的 switchd 决策服务，不访问外网

前提：托盘 App（switchim.exe）在运行；OpenIDEA 的 vim 模式已开启（Tools › Vim）。

### 获取 switchd

switchd 随 [switchim](https://github.com/ctro15547/switchim) 仓库的 GitHub Release 附件分发
（macOS 的 `SwitchIM.app` / Windows 的 `switchim.exe`），也可以从源码构建（见仓库根
README 的「快速开始」）。macOS 与 Windows 均已支持。
