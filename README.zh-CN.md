# OmniMail

[English](README.md) · **简体中文**

OmniMail 是一个从对话开始的 macOS 邮件客户端。用中文或英文说出收件人、主题、正文要点和发件邮箱，OmniMail 会把草稿写入对应邮箱。**对话只起草和修改邮件，发送需要你在编辑器中单独确认。**

界面默认跟随系统语言。中文环境显示简体中文，其他环境显示英文。可在「设置 → 邮箱账号 → 界面语言」固定为简体中文或 English。

![OmniMail 对话首页](docs/home.png)

[英文界面](docs/english.png) · [新邮件](docs/editor.png) · [阅读与整理](docs/reader.png) · [窄窗口阅读](docs/reader-small.png) · [回复邮件](docs/reply.png) · [账号设置](docs/settings.png)

## 试写一封邮件

首次打开就有两个本机示例邮箱 `lin@example.com` 和 `studio@example.com`，邮件和联系人均为虚构数据。任选一句输入并按回车，按 Shift + Enter 可换行。

> 给林夏写封邮件，主题是设计评审，问她周四下午有没有时间，用 studio@example.com 邮箱来写。

> Write to siyuan@example.com to invite them to a meeting next Friday afternoon about the new design.

核对草稿后可继续输入「语气更正式一些」「把周四改成周五」或「Make it shorter」，点「已保存至草稿箱」查看最新版本。⌘ N 开始新对话，⌘ K 查找最近的对话。

- 写信框的加号可输入地址，填写姓名即可把联系人保存到当前邮箱的本地通讯录。遇到同名联系人或无法识别的发件邮箱时，请补充地址。
- 换用另一发件邮箱会在新邮箱另存草稿。原草稿仍保留，删除对话也不会删除草稿。
- 顶栏可在象牙白、青瓷、雾蓝、胭脂和丁香之间切换，月亮按钮切换深浅模式。[查看深色青瓷](docs/celadon.png)

![对话修改草稿](docs/draft.png)

## 新邮件与发送

点击顶栏「新邮件」或按 ⌘ Shift N 打开 Tiptap 编辑器。可填写多个收件人、抄送和密送。正文支持直接输入或粘贴 Markdown。在行首输入 `#` 或 `##` 后按空格即可设置标题，也可以输入 `/` 插入列表、引用或表格。正文图片合计最多 1 MiB，附件最多 20 个、合计 5 MiB。

配置模型后，点击「AI 写作」可对选段或全文润色、缩短、翻译，也可以输入要求起草正文。预览后手动应用，可撤销。要保留修改，请点「保存草稿」或「保存并关闭」。

从对话点「检查并发送」进入编辑器。核对发件邮箱、收件人、正文和附件，依次点「发送」「确认发送」。示例邮箱只在本机模拟发送。真实邮箱通过 SMTP 提交，服务器接受邮件后仍可能投递失败。

更新远程草稿时，OmniMail 先保存新版，再移除符合安全替换条件的旧版。第三方草稿或服务器缺少 UIDPLUS 支持时会保留原件并提示。

## 阅读与整理

- 阅读工具栏提供回复、转发、标记已读或未读、独立窗口和翻译。独立窗口显示只读的纯文本快照。标题旁可切换星标，草稿可直接编辑。
- 「更多操作 → 用这封邮件…」可在对话中起草回复、用作新邮件模板或复制正文。「更多操作」也可以将邮件移到「垃圾邮件」或「已删除」，再移回收件箱。真实邮箱通过 IMAP 同步这些移动以及已读和星标状态。
- 「广告邮件」和「订阅」由本机根据主题和发件人分类。在「更多操作」中调整分类只影响当前邮件，不会退订或移动服务器邮件。

真实邮箱每个列表最多显示 50 封，收件箱及其分类从最近 100 封中筛选。搜索仅作用于当前列表。IMAP 预览不会自动标为已读，读取正文最多抓取 16 MiB 原始邮件，HTML 转为文字展示。

## 接入自己的邮箱

**Gmail / Google Workspace**　在 Google Cloud 启用 Gmail API，创建[桌面应用 OAuth 客户端](https://developers.google.com/identity/protocols/oauth2/native-app)。到「设置 → 邮箱账号 → 配置 Google 登录」导入客户端 JSON，或填写 Client ID 和 Client Secret。保存后点「使用 Google 登录」，在系统浏览器中完成授权。应用通过本机随机端口接收回调，使用 PKCE，等待上限为 5 分钟。IMAP 和 SMTP 使用 [Gmail 完整邮件权限](https://developers.google.com/workspace/gmail/imap/xoauth2-protocol) `https://mail.google.com/`。移除账号时可选择撤销授权。

**IMAP / SMTP**　在服务商处开启 IMAP，到「设置 → 邮箱账号 → 添加邮箱」填写邮箱、授权码或应用专用密码。IMAP 默认使用隐式 TLS 和 993 端口。SMTP 可选 TLS 465 或 STARTTLS 587，服务器留空则只能通过 IMAP 读写邮箱。可自定义登录名、SMTP 独立密码和草稿箱路径。「测试连接」不会发送邮件。

## 写作模型与数据

对话默认使用本机中英文规则和模板，无需密钥。在「设置 → 写作模型」填写兼容 OpenAI Chat Completions 的服务地址、模型 ID 和所需密钥。本机可用 `http://127.0.0.1:端口/v1`，远程服务需 HTTPS。

| 何时调用模型 | 交给所配置服务的内容 |
| --- | --- |
| 对话起草或改写 | 写信要求和当前草稿的主题、正文。模型需返回包含 `subject` 和 `body` 的 JSON，收发件地址由 Go 在本机解析 |
| 编辑器 AI 写作 | 写作要求及选段或全文的 Markdown。正文图片用占位符替换，不附带附件或收发件人字段 |
| 阅读时主动翻译 | 邮件正文和翻译要求。部分示例邮件自带离线译文 |

文字本身可能含邮箱地址、引用和链接。模型只能返回文本，无法操作邮箱。

桌面版将账号配置、联系人、示例邮件、本地分类、对话和草稿文本保存在 `~/Library/Application Support/OmniMail/workspace.json`，文件权限为 `0600`。邮箱密码和授权码、Google 客户端密钥和令牌、模型密钥由系统钥匙串保管。浏览器预览使用独立的 `Preview` 目录和钥匙串服务名，仅供本机开发，未提供多用户身份认证。可用 `OMNIMAIL_DATA_DIR` 指定数据目录。

## 构建与开发

项目使用 [OmniGo](https://github.com/herlanai/omnigo) 原生窗口和 OmniWeb 类型化 RPC。TanStack Start 预渲染首页，Go 嵌入 `dist/client`，安装后不需要 Node 服务。前端使用 OpenVibeKit CeraUI 的 CeraProvider、Surface、Button、Dialog、Popover 和表单组件等。仓库附带其 MIT 授权的 0.1.0 安装包。账号、邮件列表、详情和草稿工作流参考 Feo，不会导入 Feo 的私有配置。

使用 Apple Silicon Mac、Go 1.26.6 或更高版本、Node.js 24 和 pnpm 10.33。Go 模块与前端 SDK 共用同级的 `../omnigo`。本次验证的提交为 `76bee35598f2`。若本机尚无该仓库，可在 OmniMail 目录执行以下两条命令。

```sh
git clone https://github.com/herlanai/omnigo.git ../omnigo
git -C ../omnigo checkout 76bee35598f2
```

```sh
pnpm install --frozen-lockfile
pnpm build
pnpm start
```

| 命令 | 用途 |
| --- | --- |
| `pnpm dev` | 同时启动本机 Go 接口和 Vite，打开 http://127.0.0.1:5186 |
| `pnpm preview` | 在构建后用 Go 托管静态页面，打开 http://127.0.0.1:7386 |
| `pnpm contracts` | 修改 RPC 类型后从 Go 重新生成 src/services.gen.ts |
| `pnpm check` | TypeScript 类型检查与 Go 单元测试 |
| `go vet ./...` 和 `go test -race ./...` | 静态检查和竞态检测。测试涉及本地持久化及模拟 IMAP、SMTP、Google OAuth 和写作模型，需要允许本机回环连接 |
| `pnpm test` | 生产构建后用系统安装的 Google Chrome 运行 Playwright，测试数据与日常账号隔离 |

## 打包与安装

在 Apple Silicon Mac 上安装 Google Chrome 和带 `venv`、`pip` 的 Python 3，运行 `pnpm package`。首次打包会在 `build/package-env` 中安装 DMG 工具。脚本生成 `build/OmniMail.app` 和 `build/OmniMail-darwin-arm64.dmg`，并校验签名与磁盘映像。若只需应用，运行 `pnpm icon`、`pnpm build` 后执行 `bash scripts/package.sh --app`。

打开 DMG，把 OmniMail 拖到 Applications，推出磁盘映像后从「应用程序」启动。安装包使用本地临时签名，未使用 Developer ID 签名或公证。第三方许可位于应用包的 `Contents/Resources/licenses`。另见[应用图标与首页插图来源](docs/icon.md)。
