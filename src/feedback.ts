// Only backend notifications and assistant replies belong here. Message bodies,
// subjects, contact names and user turns must keep their original text.
const sentCopy = "SMTP 服务器已接受邮件，未能确认已发送副本。请勿重复发送"
const localRecord = "邮箱操作已完成，但本地记录保存失败，请勿重复提交"

const messages = new Map(
  Object.entries({
    "无法更新邮件状态，请刷新列表后重试": "Unable to update this message. Refresh and try again.",
    "服务器不支持安全移动邮件，原邮件已保留":
      "Your server cannot safely move this message. The original was kept.",
    "未能确认邮件移动结果，请刷新文件夹后核对":
      "The move could not be confirmed. Refresh your folders to check.",
    当前文件夹不支持此操作: "This action is unavailable for this folder.",
    "操作已取消，请刷新后重试": "Action canceled. Refresh and try again.",
    "无法打开独立阅读窗口，请重试": "Couldn’t open a separate reader. Try again.",
    // Connection and local storage
    "请插入有效的 PNG、JPEG、GIF 或 WebP 图片": "Choose a valid PNG, JPEG, GIF or WebP image.",
    "正文图片总大小不能超过 1 MB": "Inline images cannot exceed 1 MB in total.",
    "操作失败，请稍后重试": "Something went wrong. Please try again later.",
    "邮件内容过长，请精简后再试。": "Shorten the message and try again.",
    "与 OmniMail 的连接已中断，请检查服务后重试。若刚刚写信，请先查看草稿箱。":
      "Lost connection to OmniMail. Check the service and try again. If you just wrote a message, check Drafts first.",
    无效的邮箱配置: "Invalid account settings.",
    "无法写入本地数据，请检查磁盘空间与文件权限":
      "Couldn’t save locally. Check disk space and file permissions.",
    "无法访问系统钥匙串，请检查授权": "Can’t access Keychain. Check your permissions.",
    未知釉色: "Unknown glaze color.",
    "邮件传输已中断，请重新打开邮件或重试": "Transfer interrupted. Reopen the message or try again.",
    "邮件过大，无法在此打开": "This message is too large to open here.",

    // Accounts, contacts and authentication
    该邮箱已经添加: "This account is already connected.",
    请填写真实邮箱地址: "Enter a real email address.",
    请检查发件人名称: "Check the sender name.",
    修改服务器后请重新填写授权码: "Re-enter your app password after changing servers.",
    "账号已移除，请在钥匙串中手动清除该邮箱的授权码":
      "Account removed. Delete its app password from Keychain.",
    "未找到发件邮箱，请重新选择": "Sending account not found. Select it again.",
    请填写正确的姓名和邮箱地址: "Enter a valid name and email address.",
    此姓名或邮箱已在当前通讯录中: "This name or email address is already in your contacts.",
    请填写有效的邮箱地址和客户端授权码: "Enter a valid email address and app password.",
    "无法连接 IMAP 服务器，请检查主机、TLS 端口和网络":
      "Can’t connect to IMAP. Check the host, TLS port and network.",
    "IMAP 登录失败，请确认已开启 IMAP 并使用客户端授权码":
      "IMAP sign-in failed. Enable IMAP and use an app password.",
    "邮箱服务器拒绝了客户端身份（IMAP ID），请检查客户端访问设置":
      "The server rejected OmniMail’s IMAP ID. Check your mail client access settings.",
    "无法建立安全的 SMTP 连接，请检查服务器、端口和 TLS 设置":
      "Can’t open a secure SMTP connection. Check the server, port and TLS settings.",
    "SMTP 验证失败，请检查发件账号、授权码及 SMTP 服务是否开启":
      "SMTP sign-in failed. Check the sending account, app password and whether SMTP is enabled.",
    "请先在邮箱设置中配置 SMTP 服务器": "Set up an SMTP server in account settings first.",

    // Google OAuth and Gmail
    "请先配置 Google 桌面应用": "Set up the Google desktop app first.",
    "更换 OAuth 应用前请先移除已授权的 Google 账号":
      "Remove connected Google accounts before switching OAuth apps.",
    "请填写 Google Client Secret": "Enter the Google client secret.",
    "请填写 Google 桌面应用的 OAuth Client ID": "Enter your Google desktop app’s OAuth client ID.",
    "请检查 Google 桌面应用的 Client Secret": "Check your Google desktop app’s client secret.",
    "已有 Google 授权正在进行": "Google sign-in is already in progress.",
    "请选择原 Google 账号重新授权": "Use the original Google account to reconnect.",
    "Google 授权已取消，请重试": "Google authorization canceled. Try again.",
    "Google 邮箱授权无效，请重新连接 Google 账号":
      "Gmail authorization is invalid. Reconnect your Google account.",
    无法打开系统浏览器: "Can’t open the default browser.",
    "无法启动本地 Google 登录回调，请检查系统网络权限":
      "Can’t start the local Google sign-in callback. Check your system’s network permissions.",
    "登录校验失败，请返回 OmniMail 重新登录":
      "Sign-in verification failed. Return to OmniMail and sign in again.",
    无效的授权响应: "Invalid authorization response.",
    "本地 Google 登录服务已停止，请重试": "The local Google sign-in service stopped. Try again.",
    "无法打开系统浏览器，请检查默认浏览器设置":
      "Can’t open your browser. Check your default browser settings.",
    "已取消 Google 授权，请重新登录": "Google authorization canceled. Sign in again.",
    "Google 授权已失效，请重新登录": "Google authorization expired. Sign in again.",
    "Google 授权操作已超时或取消": "Google authorization timed out or was canceled.",
    "无法创建 Google 授权请求": "Can’t create the Google authorization request.",
    "无法连接 Google 服务，请检查网络后重试": "Can’t reach Google. Check your connection and try again.",
    "Google 返回的内容无效，请重试": "Google returned an invalid response. Try again.",
    "Google 拒绝了应用凭据，请检查桌面应用的 Client ID 和 Client Secret":
      "Google rejected the app credentials. Check the desktop app’s client ID and client secret.",
    "无法刷新 Google 授权，请重新登录": "Can’t refresh Google authorization. Sign in again.",
    "Google 授权码交换失败，请检查桌面应用配置后重新登录":
      "Google’s authorization code exchange failed. Check the desktop app settings and sign in again.",
    "Google 未返回有效的访问令牌，请重新登录": "Google didn’t return a valid access token. Sign in again.",
    "请重新登录 Google 并勾选完整的 Gmail 邮件权限": "Sign in to Google again and grant full Gmail access.",
    "未获得 Gmail 离线授权，请重新登录 Google":
      "Gmail offline access wasn’t granted. Sign in to Google again.",
    "Gmail 拒绝访问，请确认该 Google Cloud 项目已启用 Gmail API，且账号允许邮件访问":
      "Gmail denied access. Enable the Gmail API in your Google Cloud project and check the account’s mail permissions.",
    "Gmail 请求过于频繁，请稍后重试": "Too many Gmail requests. Try again later.",
    "暂时无法读取 Gmail 账号，请稍后重新登录":
      "Can’t access the Gmail account right now. Sign in again later.",
    "Gmail 账号响应无效，请检查网络后重试":
      "Invalid Gmail account response. Check your connection and try again.",
    "Google 未返回有效的 Gmail 邮箱地址": "Google didn’t return a valid Gmail address.",
    "Google 授权撤销失败，请稍后重试": "Can’t revoke Google access. Try again later.",

    // Mail folders and reading
    "无法打开此文件夹，请检查网页版邮箱的 IMAP 访问设置":
      "Can’t open this folder. Check IMAP access in your webmail settings.",
    "找不到草稿箱，请检查邮箱的草稿箱文件夹名称":
      "Drafts folder not found. Check the folder name for this account.",
    "这封邮件已变更或不属于当前邮箱，请刷新列表后重试":
      "This message changed or belongs to a different account. Refresh the list and try again.",
    "找不到这封邮件，请刷新列表": "Message not found. Refresh the list.",
    "读取邮件失败，请刷新后重试": "Can’t read this message. Refresh and try again.",
    "邮件内容不完整，请在原邮箱查看完整正文和附件":
      "This message is incomplete. Open it in webmail to see the full text and attachments.",
    "邮件内容无法解析，请在原邮箱查看": "Can’t read this message format. Open it in webmail.",
    "邮件内容不完整，请在原邮箱查看": "This message is incomplete. Open it in webmail.",
    "附件超过 5 MB 或内容不完整，请在原邮箱查看":
      "Attachments exceed 5 MB or are incomplete. Open the message in webmail.",
    "邮件正文过大，请在原邮箱查看": "The message body is too large. Open it in webmail.",
    "邮件正文不完整，请在原邮箱查看": "The message body is incomplete. Open it in webmail.",

    // Writing and validation
    请先核对收件人并确认发送: "Review the recipients and confirm before sending.",
    请检查邮件内容或长度: "Check the message content and length.",
    请检查主题与正文内容或长度: "Check the subject and body for invalid characters or excessive length.",
    请填写收件人邮箱地址: "Enter a recipient’s email address.",
    请先填写收件人邮箱地址: "Enter a recipient’s email address first.",
    请填写有效的收件人地址: "Enter a valid recipient address.",
    请先填写主题或正文: "Enter a subject or write a message first.",
    请填写邮件主题: "Enter a subject.",
    "请检查收件人、抄送和密送的邮箱地址": "Check the addresses in To, Cc and Bcc.",
    "请检查收件人、抄送和密送邮箱地址": "Check the addresses in To, Cc and Bcc.",
    "附件名称或数据无效，或附件合计超过 5 MB":
      "Check attachment names and data. The total size can’t exceed 5 MB.",
    "无法生成邮件，请检查邮件内容和收件人": "Can’t prepare this message. Check the content and recipients.",
    "邮件地址、姓名和主题不能包含换行符": "Email addresses, names and subjects can’t contain line breaks.",
    发件邮箱地址无效: "Invalid sender address.",
    "邮件过长，请缩短正文、主题或收件人列表": "Shorten the message, subject or recipient list.",
    收件邮箱地址无效: "Invalid recipient address.",
    "邮件内容过大，请减少正文或附件": "This message is too large. Shorten it or remove attachments.",
    发件邮箱与当前账号不一致: "The sender address doesn’t match the current account.",
    请确认草稿的发件邮箱与当前账号一致: "Check that the draft’s sender matches the current account.",

    // Drafts and submission status
    "原草稿不存在，请刷新草稿箱": "The original draft no longer exists. Refresh Drafts.",
    "草稿已变更，请重新打开": "The draft has changed. Reopen it.",
    "草稿已写入远程邮箱，但本地记录保存失败。请刷新草稿箱，避免重复保存":
      "Saved the draft to your mail server, but couldn’t save the local record. Refresh Drafts to avoid duplicates.",
    "未能确认草稿写入，请先刷新草稿箱，避免重复保存":
      "Couldn’t confirm the save. Refresh Drafts before trying again to avoid duplicates.",
    "已写入新草稿，但服务器未返回可用编号。请刷新草稿箱后再编辑":
      "New draft saved, but the server didn’t return a usable ID. Refresh Drafts before editing.",
    "新草稿已保存，未能确认旧版本已移除，请刷新草稿箱":
      "New draft saved. Couldn’t confirm removal of the old version. Refresh Drafts.",
    "已另存为新草稿，原草稿保留在邮箱中": "Saved as a new draft. The original is still in your mailbox.",
    "无法安全移除原草稿，已保留在草稿箱": "Couldn’t safely remove the original draft. It’s still in Drafts.",
    "未能确认原草稿已移除，请刷新草稿箱": "Couldn’t confirm removal of the original draft. Refresh Drafts.",
    "SMTP 服务器拒绝提交，请检查收件地址和邮箱发送限制":
      "The SMTP server rejected this message. Check the recipient addresses and sending limits.",
    "发送结果未确认，请先在原邮箱核实，避免重复发送":
      "Couldn’t confirm sending. Check your mailbox before retrying to avoid sending twice.",
    [sentCopy]:
      "The SMTP server accepted your message, but the Sent copy couldn’t be confirmed. Don’t resend it.",
    [localRecord]:
      "The mailbox action succeeded, but the local record couldn’t be saved. Don’t submit again.",

    // Model and assistant replies
    请填写有效的模型地址和模型名称: "Enter a valid model URL and name.",
    "远程模型地址需使用 HTTPS": "Remote model URLs require HTTPS.",
    "设置已更新，请在钥匙串中清除原模型密钥":
      "Settings updated. Remove the previous model key from Keychain.",
    请检查模型服务地址和模型名称: "Check your model URL and name.",
    "远程模型服务需要使用 HTTPS": "Remote model servers require HTTPS.",
    模型服务地址无效: "Invalid model URL.",
    "暂时无法连接模型服务，请检查设置后重试":
      "Could not reach the model server. Check your settings and try again.",
    "模型没有返回完整的邮件草稿，请重试": "The model returned an incomplete draft. Please try again.",
    找不到这段对话: "Conversation not found.",
    "找不到这段对话，请重新开始": "Conversation not found. Start a new one.",
    请先输入写信要求: "Describe the email you’d like to write.",
    "这看起来是示例地址。要存入真实邮箱，请提供收件人的实际邮箱地址。":
      "That looks like a sample address. To save this in a connected account, enter the recipient’s real email address.",
    "写好了，已保存到草稿箱。": "Your email is ready in Drafts.",
    "已按你的要求更新草稿。": "I’ve updated your draft.",
    "想写给谁？也可以告诉我主题和想说的内容。":
      "Who would you like to write to? Tell me the subject and what you'd like to say.",
    "内容太长，请精简后再试": "Please shorten your message and try again.",
    "我只会帮你写草稿。请在邮箱里核对内容后手动发送。":
      "I can prepare a draft. Please review and send it in your mail app.",
    "邮件内容过长或包含无效字符，请修改后重试":
      "Please shorten the draft or remove invalid characters and try again.",
    "请先添加发件邮箱，再告诉我用哪个地址写信。": "Please connect the account you'd like to write from.",
    "用哪个邮箱写这封信？请告诉我发件邮箱地址。": "Which email address should I write from?",
    "这封信写给谁？请告诉我收件人邮箱，或点加号选择通讯录里的联系人。":
      "Who should receive this email? Enter their address or use the plus button to pick a contact.",
    "想和对方说些什么？告诉我主题或几个要点就好。":
      "What would you like to say? A subject or a few key points will do.",
    "草稿没有改动。可以试试「语气更正式一些」「加一句……」或「主题改成……」。":
      "The draft is unchanged. Try “Make it more formal”, “Add a sentence…” or “Change the subject to…”.",
    "草稿已写好。": "Your draft is ready.",
  }),
)

export function feedback(message: string, en: boolean): string {
  if (!en) return message
  const translated = messages.get(message)
  if (translated) return translated

  const status = /^模型服务返回 HTTP (\d{3})，请检查模型设置后重试$/.exec(message)
  if (status) return `Model server returned HTTP ${status[1]}. Check your settings and try again.`
  const sender =
    /^没找到唯一匹配的发件邮箱「([^「」\r\n]+)」。请提供已添加的邮箱地址，或先添加这个账号。$/.exec(message)
  if (sender)
    return `I couldn't identify a sending account for “${sender[1]}”. Please give me a connected email address or add this account first.`

  // writeLetter can join a Sent-copy warning, a draft cleanup error and a
  // local storage warning without separators. Translate only known combinations.
  const sent = message.startsWith(sentCopy)
  const local = message.endsWith(localRecord)
  if (!sent && !local) return message
  const detail = message.slice(sent ? sentCopy.length : 0, local ? -localRecord.length : undefined)
  if (detail && !messages.has(detail)) return message
  return [sent && messages.get(sentCopy), messages.get(detail), local && messages.get(localRecord)]
    .filter(Boolean)
    .join(" ")
}
