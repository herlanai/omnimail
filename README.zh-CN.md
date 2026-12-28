# OmniMail

[English](README.md) · **简体中文**

OmniMail 是一个从对话开始的 macOS 邮件客户端。用中文或英文说出收件人、主题、正文要点和发件邮箱，OmniMail 会把草稿写入对应邮箱。在桌面端发送前，需要你在编辑器中确认。也可以[通过 CLI 让 Codex 发邮件](#通过-cli-让-codex-发邮件)。

界面默认跟随系统语言。中文环境显示简体中文，其他环境显示英文。可在「设置 → 邮箱账号 → 界面语言」固定为简体中文或 English。

![OmniMail 对话首页](docs/home.png)

[英文界面](docs/english.png) · [新邮件](docs/editor.png) · [邮件详情](docs/reader-detail.png) · [窄窗口阅读](docs/reader-small.png) · [回复邮件](docs/reply.png) · [在对话中回复](docs/reply-chat.png) · [账号设置](docs/settings.png)

## 试写一封邮件

首次打开就有两个本机示例邮箱 `lin@example.com` 和 `studio@example.com`，邮件和联系人均为虚构数据。添加真实邮箱后会隐藏示例邮箱，移除最后一个真实邮箱后会重新显示。任选一句输入并按回车，按 Shift + Enter 可换行。

> 给林夏写封邮件，主题是设计评审，问她周四下午有没有时间，用 studio@example.com 邮箱来写。

> Write to siyuan@example.com to invite them to a meeting next Friday afternoon about the new design.

核对草稿后可继续输入「语气更正式一些」「把周四改成周五」或「Make it shorter」，点「已保存至草稿箱」查看最新版本。⌘ N 开始新对话，⌘ K 查找最近的对话。

- 写信框的加号可输入地址，填写姓名即可把联系人保存到当前邮箱的本地通讯录。遇到同名联系人或无法识别的发件邮箱时，请补充地址。
- 换用另一发件邮箱会在新邮箱另存草稿。原草稿仍保留，删除对话也不会删除草稿。
- 顶栏可在象牙白、青瓷、雾蓝、胭脂和丁香之间切换，月亮按钮切换深浅模式。[查看深色青瓷](docs/celadon.png)

![对话修改草稿](docs/draft.png)

## 新邮件与发送

点击顶栏「新邮件」或按 ⌘ Shift N 打开 Tiptap 编辑器。可填写多个收件人、抄送和密送。正文支持直接输入或粘贴 Markdown。在行首输入 `#` 或 `##` 后按空格即可设置标题，也可以输入 `/` 插入列表、引用或表格。正文图片合计最多 1 MiB，附件最多 20 个、合计 5 MiB。

配置模型后，点击「AI 写作」可对选段或全文润色、缩短、翻译，也可以输入要求起草正文。润色回复和转发内容时，默认只处理新写的内容。需要处理引文时，可手动选中相应段落。预览后手动应用，可撤销。要保留修改，请点「保存草稿」或「保存并关闭」。

**在编辑器和对话之间切换回复。** 打开邮件并点「回复」，空白回复的工具栏会显示「AI 回复」。生成时会参考原信，确认插入后将回复放到引文上方。切到「对话」会保留收件人、主题、原信和正在编辑的回复。只切换界面不会调用模型。

输入回复要求后，助手会保存草稿并询问是否发送。可以接着说「再短一点」来修改这份草稿，点「暂不发送」保留草稿，或点「检查并发送」进入编辑器核对。回复对话仅在当前会话中保留。重启后可从草稿箱继续编辑回复并查看原信。

在对话中输入「发送这封邮件」或点「检查并发送」，即可打开已保存的草稿。也可以直接说「给林夏发一封邮件，约她周五下午讨论新方案」，起草后会打开编辑器供你核对。核对发件邮箱、收件人、正文和附件，依次点「发送」「确认发送」。示例邮箱只在本机模拟发送。真实邮箱通过 SMTP 提交，服务器接受邮件后仍可能投递失败。

确认后，信封飞出，邮件在后台发送。你可以继续读信或写下一封，请在看到发送结果前保持 OmniMail 运行。发送失败时，点「重新编辑」可在本次会话中恢复正文和附件。若发送结果待核实，请先在原邮箱确认，OmniMail 不会自动重发。

更新远程草稿时，OmniMail 先保存新版，再移除符合安全替换条件的旧版。第三方草稿或服务器缺少 UIDPLUS 支持时会保留原件并提示。

## 通过 CLI 让 Codex 发邮件

应用内置 CLI。无论窗口是否打开，都使用桌面端已配置的账号、系统钥匙串和本地邮件数据库。升级时请先退出旧版。安装后可以在终端运行以下命令。已打包的源码目录也可直接用 `./build/omnimail`。

```sh
omnimail=/Applications/OmniMail.app/Contents/MacOS/OmniMail
"$omnimail" --help
"$omnimail" accounts
```

可以把可执行文件的完整路径交给 Codex。如果调用工具的 PATH 已包含 `~/.local/bin`，依次执行一次 `mkdir -p ~/.local/bin` 和 `ln -s "$omnimail" ~/.local/bin/omnimail`，之后就能直接用 `omnimail`。请仅授权可信工具执行命令。能够访问当前账号的本机程序传入 `--confirm` 即可发信，桌面端不会再次弹窗。

从账号列表中选择 `canSend` 为 `true` 的发件邮箱，替换示例地址。下面的命令只在本地检查邮件，不保存草稿，也不会连接 SMTP。

```sh
"$omnimail" send --json --dry-run <<'JSON'
{"from":"me@example.org","to":"alex@example.org","subject":"周五评审","body":"周五下午三点方便吗？"}
JSON
```

明确授权发送后，让 Codex 把核对过的同一份 JSON 传给 `send --json --confirm`。如果想先在 OmniMail 里审阅，可以用 `draft --json`。每次写入都会新建邮件，要发送已经保存的草稿，请在编辑器中打开它。

也可以直接使用参数。`--body-file` 接受 UTF-8 文本文件路径，填 `-` 时从标准输入读取纯文本。

```sh
"$omnimail" draft --from me@example.org --to alex@example.org \
  --subject "周五评审" --body-file notes.txt --attach agenda.pdf
```

- 推荐让模型通过标准输入传递一个 UTF-8 JSON 对象，避免正文进入进程参数。`from`、`to`、`cc`、`bcc`、`subject` 和 `body` 使用字符串，`attachments` 是已获授权的本地文件路径数组。确认参数必须独立传递。无需提供密码或 API 密钥。
- 必须指定 `from`，发送时还需 `to` 和 `subject`。多个地址用英文逗号分隔，也可以重复传入 `--to`、`--cc` 和 `--bcc`。纯文本正文上限为 256 KiB。可重复使用 `--attach`，最多 20 个附件，合计不超过 5 MiB。
- 标准输出返回一条 JSON 结果。退出码 0 包括 `accounts`、`validated`、`draft_saved`、`simulated` 和 `submitted`。只有 `submitted` 表示 SMTP 服务器已接收邮件。出现已发送副本保存警告时无需重发。示例邮箱返回 `simulated`，只在本机模拟。
- 退出码 1 表示账号、工作区或执行出错，2 表示输入无效或缺少确认，3 表示结果待核实。若收到 `unknown` 或没有收到回执，请先核对原邮箱，避免重复发送。

## 阅读与整理

右键点击邮件，或选中邮件行后按 Shift + F10，可以回复、回复全部、转发、标记、移动或在独立窗口打开邮件。打开菜单会保留未读状态。置顶仅保存在本机，红旗与星标共用同一标记。「导出邮件」会用本机读取到的正文和附件生成 `.eml` 副本，不包含完整的原始邮件头。

在阅读工具栏打开「AI 助手」，可起草回复、生成摘要或提取行动项。起草回复时可以补充要求，例如「约明天下午两点，请对方发会议邀请」。预览后点「继续编辑」，回复会放在原信引文上方，收件人和主题由本机填写。摘要和行动项可以直接复制，不会生成草稿。

点「翻译邮件」可选择简体中文或英文，译文和原文会一起显示。

- 打开邮件正文后，未读蓝点自动消失。只浏览列表摘要不会标为已读。IMAP 邮箱会在后台同步，若同步失败，蓝点会恢复，可点「标为已读」重试。
- 阅读工具栏提供回复、转发、标记已读或未读、独立窗口和翻译。独立窗口显示只读的纯文本快照。标题旁可切换星标，草稿可直接编辑。
- 「更多操作 → 用这封邮件…」可在对话中起草回复、用作新邮件模板或复制正文。「更多操作」也可以将邮件移到「垃圾邮件」或「已删除」，再移回收件箱。IMAP 会同步这些移动以及已读和星标状态，POP3 仅在本机记录。
- 「广告邮件」和「订阅」由本机根据主题和发件人分类。在「更多操作」中调整分类只影响当前邮件，不会退订或移动服务器邮件。

点击左侧邮件即可在右侧阅读。拖动中间分隔线调整宽度，也可以选中分隔线后按左右方向键。双击分隔线可恢复默认宽度。滚动长邮件时，顶部操作栏保持固定。窄窗口自动切换为单栏。[查看双栏阅读](docs/mail-split.png) · [查看简报排版](docs/newsletter.png)

阅读时可在当前搜索结果中切换上一封和下一封，展开发件人详情，切换安全排版和纯文本，预览图片及文本附件。远程图片不会自动加载。

**新邮件提醒。** 应用运行时，各账号独立收信。IMAP 优先使用 IDLE 监听，不支持时约每 30 秒检查一次。POP3 每 5 分钟检查一次。首次同步不会提醒历史邮件。后续收件箱有新的未读邮件时，列表和未读数自动更新，点击应用内提醒可打开对应邮箱。首次发送系统通知时，macOS 可能会请求授权。通知可显示邮箱地址、发件人和主题。可在「设置 → 邮箱账号」关闭「新邮件桌面通知」，后台收信仍会继续。

**离线阅读。** 打开文件夹会先显示缓存，再刷新邮件。IMAP 同步最近 100 封收件及其分类，其他文件夹各同步最近 50 封。已有邮件只更新状态，新邮件拉取预览。较小的邮件可在预览时缓存全文，较大的邮件在打开时最多下载 16 MiB 原始邮件。同步范围内已下载的正文和附件可离线查看，同步失败会保留原缓存。列表每页 50 封，搜索作用于已加载的邮件。

## 接入自己的邮箱

打开「设置 → 邮箱账号 → 添加邮箱」，填写邮箱地址和发件人名称。确认自动填入的服务器信息，或按照邮箱服务商的说明手动填写。

| 服务 | SSL/TLS | STARTTLS | 用途 |
| --- | --- | --- | --- |
| IMAP | 993 | 143 | 多设备同步文件夹、草稿和邮件状态 |
| POP3 | 995 | 110 | 下载邮件到本机，在本机管理草稿和已发送副本 |
| SMTP | 465 | 587 | 两种收件协议均通过 SMTP 发信 |

登录用户名默认使用邮箱地址。SMTP 服务器留空时仅收件，也可以为 SMTP 单独填写密码。在「连接与存储说明」中可指定 IMAP 草稿箱文件夹。「保存并测试连接」会先验证已配置的收发服务器，通过后再保存，测试不会发邮件。「保存邮箱」仅在本机保存配置。

### Gmail 和 Google Workspace

1. 在 Google 账号中开启两步验证，创建[应用专用密码](https://support.google.com/accounts/answer/185833?hl=zh-Hans)。部分组织可能禁用此选项。之前用 Google 登录的账号可以直接编辑并填写应用专用密码，保留原有对话。
2. 需要同步文件夹时选 IMAP。需要下载到本机时，先在 [Gmail 中开启 POP](https://support.google.com/mail/answer/7104828?hl=zh-Hans)，选择保留 Gmail 副本，再点「填入 Gmail POP 配置」。收件使用 `pop.gmail.com` 和 995 端口，用户名带 `recent:` 前缀。发件使用 `smtp.gmail.com` 和 587 端口，用户名为普通邮箱地址。
3. 填写应用专用密码，点击「保存并测试连接」。

POP3 自动收信、打开或手动刷新收件箱时，每批最多收取 50 封邮件、合计 24 MiB。超过 10 MiB 的单封邮件会提示在原邮箱查看。服务器需支持 UIDL。OmniMail 不会向 POP3 服务器发送删除命令。「加载更多邮件」可翻看已下载的邮件。移除账号会删除该账号的本机邮件和草稿。

## 写作模型与数据

OmniMail 使用 [OmniX](https://github.com/herlanai/omnix) 运行 AI 任务。每次请求使用独立的内存会话，模型只能返回文字。发送由独立的 OmniX 工具执行。你可以在编辑器中确认，也可以在 CLI 中显式传入 `--confirm`。发送时不会再把邮件提交给模型。

对话默认使用本机中英文规则和模板，无需密钥。打开「设置 → 写作模型」，表单默认填入 DeepSeek 服务地址 `https://api.deepseek.com` 和模型名称 `deepseek-flash`。输入 DeepSeek API 密钥并保存即可启用，也可改用其他兼容 OpenAI Chat Completions 的服务。本机可用 `http://127.0.0.1:端口/v1`，远程服务需 HTTPS。

| 何时调用模型 | 交给所配置服务的内容 |
| --- | --- |
| 对话起草或改写 | 写信要求和当前草稿的主题、正文。模型需返回包含 `subject` 和 `body` 的 JSON，收发件地址由 Go 在本机解析 |
| 编辑器 AI 写作 | 写作要求及选段或全文的 Markdown。正文图片用占位符替换，不附带附件或收发件人字段 |
| AI 起草回复 | 原信的纯文本正文和你填写的回复要求。在对话中修改回复时还会包含已写的回复内容 |
| 生成摘要或提取行动项 | 原信的纯文本正文 |
| 阅读时主动翻译 | 纯文本正文和目标语言。未配置模型时，部分示例邮件可用自带的离线译文 |

文字本身可能含邮箱地址、引用和链接。模型只能返回文本，无法操作邮箱。

桌面版将所有邮箱配置统一保存在 `~/Library/Application Support/OmniMail/system.sqlite`。邮件、附件和收信记录由 GORM 存入同级 `mail/` 目录，每个邮箱一个 SQLite 文件。切换 IMAP 和 POP3 时沿用同一个文件，并单独保留 POP3 的本机草稿。偏好、联系人、分类和对话记录（含对话草稿文本）保存在 `workspace.json`。列表仅读取摘要，正文和附件按需加载，附件单独以 BLOB 存储。工作区与数据库文件权限为 `0600`，应用未另行加密。旧版本地邮件、草稿及 POP3 文件会自动迁移，移除邮箱时会清除对应的本机数据库。邮箱密码、授权码和模型密钥由系统钥匙串保管。浏览器预览使用独立的 `Preview` 目录和钥匙串服务名，仅供本机开发，未提供多用户身份认证。可用 `OMNIMAIL_DATA_DIR` 指定数据目录。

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
| `go vet ./...` 和 `go test -race ./...` | 静态检查和竞态检测。测试涉及本地持久化及模拟 IMAP、POP3、SMTP 和写作模型，需要允许本机回环连接 |
| `pnpm test` | 生产构建后用系统安装的 Google Chrome 运行 Playwright，测试数据与日常账号隔离 |

## 打包与安装

在 Apple Silicon Mac 上安装 Google Chrome 和带 `venv`、`pip` 的 Python 3，运行 `pnpm package`。首次打包会在 `build/package-env` 中安装 DMG 工具。脚本生成 `build/OmniMail.app` 和 `build/OmniMail-darwin-arm64.dmg`，并校验签名与磁盘映像。若只需应用，运行 `pnpm icon`、`pnpm build` 后执行 `bash scripts/package.sh --app`。

打开 DMG，把 OmniMail 拖到 Applications，推出磁盘映像后从「应用程序」启动。安装包使用本地临时签名，未使用 Developer ID 签名或公证。第三方许可位于应用包的 `Contents/Resources/licenses`。另见[应用图标与首页插图来源](docs/icon.md)。
