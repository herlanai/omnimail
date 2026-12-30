// Only backend notifications and assistant replies belong here. Message bodies,
// subjects, contact names and user turns must keep their original text.
const sentCopy = "SMTP 服务器已接受邮件，未能确认已发送副本。请勿重复发送"
const localRecord = "邮箱操作已完成，但本地记录保存失败，请勿重复提交"
export const gmailCategoryWarning = "Gmail 分类暂时无法同步，已保留上次分类"

const messages = new Map(
  Object.entries({
    "无法更新邮件状态，请刷新列表后重试": "Unable to update this message. Refresh and try again.",
    "服务器不支持安全移动邮件，原邮件已保留":
      "Your server cannot safely move this message. The original was kept.",
    "未能确认邮件移动结果，请刷新文件夹后核对":
      "The move could not be confirmed. Refresh your folders to check.",
    "服务器不支持安全彻底删除，邮件已保留":
      "Your server doesn’t support safe permanent deletion. Your messages were kept.",
    "未能确认邮件删除结果，请刷新文件夹后核对":
      "Deletion could not be confirmed. Refresh your folders to check.",
    当前文件夹不支持此操作: "This action is unavailable for this folder.",
    "操作已取消，请刷新后重试": "Action canceled. Refresh and try again.",
    "请检查日程标题、地点和备注的长度或格式": "Check the event title, location and notes.",
    请检查日程日期和起止时间: "Check the dates and times of this event.",
    "这封邮件已加入日程，请刷新后查看": "This message is already on your calendar. Refresh to see it.",
    "日程已删除或不属于当前邮箱，请刷新后重试":
      "This event was deleted or belongs to another account. Refresh and try again.",
    "无法打开独立阅读窗口，请重试": "Couldn’t open a separate reader. Try again.",
    此链接无效或不受支持: "This link is invalid or unsupported.",
    "无法打开链接，请检查默认浏览器": "Couldn’t open the link. Check your default browser.",
    "服务器上找不到这封原信或身份不符，已保留本地邮件":
      "The original is missing or doesn’t match. Your local copy is unchanged.",
    "无法导出邮件，请检查保存位置并重试": "Couldn’t export this email. Check the destination and try again.",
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
    邮件摘要无效: "Invalid email summary.",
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
    "分组和电话最多 32 个字符，公司最多 80 个字符，均需填写为单行":
      "Use a single line for each field. Group and phone can have up to 32 characters each, and company up to 80.",
    "联系人已变更或已移除，请刷新后重试": "This contact changed or was removed. Refresh and try again.",
    示例联系人只能查看: "Demo contacts are read-only.",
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

    "请编辑此邮箱并填写 Gmail 应用专用密码": "Edit this account and enter a Gmail app password.",
    "请选择 IMAP 或 POP3 收信协议": "Select IMAP or POP3 for incoming mail.",
    请检查收信服务器地址和端口: "Check the incoming server address and port.",
    "请检查 SMTP 服务器地址和端口": "Check the SMTP server address and port.",
    "无法连接 POP3 服务器，请检查主机、TLS 设置和网络":
      "Can’t connect to POP3. Check the host, TLS settings and network.",
    "POP3 登录失败，请确认已开启 POP3 并使用客户端授权码":
      "POP3 sign-in failed. Check that POP is enabled and use an app password.",
    "POP3 服务器必须支持 UIDL，才能避免重复收取":
      "This POP3 server must support UIDL to avoid duplicate downloads.",
    "POP3 邮件标识列表无效或过大": "The POP3 message list is invalid or too large.",
    "POP3 邮件读取失败，请稍后重试": "Couldn’t download POP3 mail. Try again later.",
    "邮件超过 10 MB，请在原邮箱查看": "This message exceeds 10 MB. Open it in webmail.",
    "IMAP 同步失败，正在显示本机邮件": "Couldn’t sync IMAP. Showing cached messages.",
    "无法读取此邮箱的本机缓存，请检查磁盘空间与文件权限":
      "Can’t open this account’s mail cache. Check disk space and file permissions.",
    "POP3 收取失败，正在显示本机邮件": "Couldn’t refresh POP3. Showing local mail.",
    [gmailCategoryWarning]: "Couldn’t sync Gmail categories. Your previous categories are still available.",
    "无法读取本机邮件，请刷新收件箱或在原邮箱查看":
      "Can’t open this local message. Refresh the Inbox or check webmail.",
    "邮件过大，请在原邮箱查看完整正文和附件":
      "This message is too large. Open it in webmail to see the full text and attachments.",
    "账号已移除，但未能清除本机邮件缓存": "Account removed, but the local mail cache could not be cleared.",

    // Mail folders and reading
    "文件夹名称应为 1 至 48 个字符": "Use 1 to 48 characters for the folder name.",
    该文件夹名称已存在: "A folder with this name already exists.",
    "文件夹不存在，请刷新后重试": "Folder not found. Refresh and try again.",
    "移动规则不存在，请刷新后重试": "Rule not found. Refresh and try again.",
    "请输入 1 至 120 个字符的关键词": "Enter a keyword of 1 to 120 characters.",
    这封邮件缺少有效的发件人或主题: "This message has no valid sender or subject.",
    "匹配结果已变化，请重新预览": "The matches have changed. Preview them again.",
    "请输入有效的发件人邮箱地址（最多 320 个字符）":
      "Enter a valid sender email address of up to 320 characters.",
    "请输入 1 至 420 个字符的邮件主题": "Enter a subject of 1 to 420 characters.",
    该移动规则已存在: "This rule already exists.",
    该规则已保存在其他文件夹: "This rule already applies to another folder.",
    未找到匹配邮件: "No matching messages.",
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
    "发送任务过多，请稍后再发送": "Too many messages are being sent. Try again later.",
    "这封邮件正在发送，请勿重复提交": "This message is already being sent. Don’t send it again.",
    "邮件已提交，账号已变更，请在原邮箱查看发送结果":
      "Message submitted. The account has changed. Check your original mailbox.",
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
    "请先准备一封完整的草稿，或从草稿箱打开要发送的邮件。":
      "Prepare a complete draft first, or open one from Drafts.",
    "请在编辑器中核对收件人和正文，确认后才会发送。":
      "Review the recipient and message in the editor. Sending requires your confirmation.",
    "请移除内嵌图片或文件后再使用 AI 写作。": "Remove inline images or files before using AI writing.",
    "请先在设置中配置 AI 模型。": "Set up an AI model in Settings first.",
    "写作已取消或超时。": "Writing was canceled or timed out.",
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
