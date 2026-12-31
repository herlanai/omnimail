# OmniMail

**English** · [简体中文](README.zh-CN.md)

OmniMail is a macOS email client that opens in chat. Tell it who you're writing to, what you want to say, and which account to use. OmniMail saves the message in that account's Drafts folder. You can revise it in chat. Confirm delivery in the editor or use the [CLI with Codex](#cli-for-codex-and-other-tools) to send a message from the terminal.

The interface follows your system language by default. It uses Simplified Chinese on Chinese-language systems and English elsewhere. To override this, open **Settings → Mail accounts → Language**.

![OmniMail home screen with a chat prompt and a choice of sending accounts](docs/english.png)

[Chinese interface](docs/home.png) · [New mail](docs/en/editor.png) · [Reading and organizing mail](docs/en/reader.png) · [Narrow window](docs/en/reader-small.png) · [Reply](docs/en/reply.png) · [Account settings](docs/en/settings.png)

## Try your first draft

You can try OmniMail without connecting a mailbox or an AI model. The two demo accounts, `lin@example.com` and `studio@example.com`, use fictional messages and contacts stored on your Mac. Adding a mailbox hides both demo accounts. Removing your last connected mailbox brings them back.

Choose **Meeting invite** or type a request in English or Chinese. Press **Enter** to submit it or **Shift + Enter** to add a line break.

> Write to siyuan@example.com to invite them to a meeting next Friday afternoon about the new design.

To specify the sender and subject in the same request, try this in a new chat.

> Email xia@example.com from studio@example.com with the subject "Design review" saying "Are you free on Thursday afternoon to review the mockups?"

Ask for a revision such as “Make it more formal” or “Make it shorter.” Select **Saved to Drafts** to find the latest version. Use **⌘ N** to start a new chat and **⌘ K** to search recent chats.

- Use **+** to enter an address. Add a name to save the contact in the shared local address book. If a name matches multiple contacts or OmniMail can't identify the sender, provide the email address.
- Switching the sending account saves a new copy in that account and keeps the original draft. Deleting a chat leaves its draft in the mailbox.
- Choose Ivory, Celadon, Mist, Rose, or Lilac under **Settings → Mail accounts → Theme color**. The moon and sun buttons in the top bar switch between light and dark modes. [Preview Celadon in dark mode](docs/en/celadon.png).

![A draft revised in chat and saved to the selected mailbox](docs/en/draft.png)

## Contacts

Select **Contacts** next to the calendar in the top bar. Search the list on the left by name, email, company, phone or group. On the right, view and edit a contact, mark a favorite or start a new message. Select **+** beside search to open the new contact dialog. Choose or type a group when creating or editing a contact. Deleting a contact keeps existing messages and drafts.

All mailboxes in this workspace share one local address book. Switching or removing a mailbox keeps your contacts. On upgrade, OmniMail merges existing entries by email address, retaining favorites and filling in missing details. When values conflict, the selected mailbox takes precedence. People with the same name and different addresses stay separate. Built-in examples appear only in demo mode.

In chat, type `@` or `＠` to search contacts. Click a result or use ↑ ↓ and Enter or Tab to insert its email address at the cursor. Esc dismisses suggestions.

**Add to contacts** beside a sender opens a form for review. Only **Save** adds the sender. In the editor, use **Choose recipients from contacts** to select multiple people for **To**, **Cc** or **Bcc**. Addresses already in any of those fields are skipped. Demo contacts are read-only.

## Compose and send

Open **New mail** or press **⌘ Shift N** to write directly in the Tiptap editor. You can add multiple recipients, Cc, and Bcc.

- Type or paste Markdown directly into the message. At the start of a line, type `#` or `##` followed by a space to create a heading. Type `/` to insert a list, quote, or table.
- Inline images can total up to 1 MiB. You can attach up to 20 files totaling 5 MiB.
- With a writing model configured, use **AI writing** to polish, shorten, or translate a selection or the entire message. You can also draft from instructions. By default, AI writing leaves the quoted original in a reply or forward untouched and excludes it from the request. You can explicitly select a passage to edit it. Preview the result before applying it and undo the change if needed.
- Choose **Save draft** or **Save & close** to keep your edits.

**Reply in the editor or chat.** Select **Reply** on a message. When the reply is empty, **AI reply** uses the original message to draft text above the quote. After you start writing, **AI writing** can revise your text without including the quote. Select **Chat** to continue the same reply with its recipient, subject and original message. Tell OmniMail what to say or change. It saves the updated draft, then asks whether you want to send it. **Not now** keeps the draft. **Review & send** opens the editor for confirmation. Switching modes alone makes no model request.

You can keep revising the same draft by asking for changes like “Make it shorter.” The reply conversation lasts for the current session. After restarting OmniMail, open **Drafts** to resume editing the saved reply with its original quote.

In chat, type “Send this email” or choose **Review & send** to open the saved draft in the editor. A request such as “Send an email to xia@example.com about the meeting on Friday” drafts the message and opens it for review. Check the sender, recipients, message, and attachments, then select **Send** and **Confirm send**. Demo accounts simulate sending locally. Connected accounts submit mail over SMTP. A server can accept a message that later fails to reach the recipient.

After confirmation the envelope flies out and you can keep working. Leave OmniMail running until you see the result. If sending fails, **Edit again** restores the message and attachments during this session. If the result is uncertain, check the original mailbox before sending again. OmniMail never resends automatically.

When you update a remote draft, OmniMail saves the new version first. It removes the earlier version only when it can safely identify and replace it. For drafts created by other clients or servers without UIDPLUS support, OmniMail keeps the original and shows a notice.

## CLI for Codex and other tools

The app includes a CLI. It works with the window open or closed and uses the same accounts, keychain and local mail databases. Quit any older version before using the new binary. After installation, run the commands below in a terminal. From a packaged checkout, you can use `./build/omnimail` instead.

```sh
omnimail=/Applications/OmniMail.app/Contents/MacOS/OmniMail
"$omnimail" --help
"$omnimail" accounts
```

Give Codex the full executable path. To make the shorter command available to tools with `~/.local/bin` on their PATH, run `mkdir -p ~/.local/bin` and `ln -s "$omnimail" ~/.local/bin/omnimail` once. Only grant execution access to trusted tools. A local caller with access to your account can submit mail with `--confirm` without another dialog.

Select a sender with `canSend: true` and replace the example addresses. This command validates a message locally without saving it or contacting SMTP.

```sh
"$omnimail" send --json --dry-run <<'JSON'
{"from":"me@example.org","to":"alex@example.org","subject":"Friday review","body":"Does 3 pm work for you?"}
JSON
```

To send, have the caller pass the same reviewed JSON to `send --json --confirm` after explicit authorization. For a draft to review in OmniMail, use `draft --json`. Each command creates a new message. To send an existing saved draft, open it in the editor.

You can also pass flags directly. Use `--body-file -` for plain text on stdin or a filename for a UTF-8 file.

```sh
"$omnimail" draft --from me@example.org --to alex@example.org \
  --subject "Friday review" --body-file notes.txt --attach agenda.pdf
```

- For agents, pass one UTF-8 JSON object on stdin to keep private text out of process arguments. Use strings for `from`, `to`, `cc`, `bcc`, `subject` and `body`, and an array of approved local paths for `attachments`. Keep authorization outside JSON. Never pass credentials.
- Always specify `from`. Sending also requires `to` and `subject`. Separate addresses with commas or repeat `--to`, `--cc` and `--bcc`. Plain text supports 256 KiB. Repeat `--attach` for up to 20 files totaling 5 MiB.
- Read the single JSON result from stdout. Exit code 0 covers `accounts`, `validated`, `draft_saved`, `simulated` and `submitted`. Only `submitted` means SMTP accepted the message. A warning about the Sent copy does not require another submission. Demo accounts return `simulated` and deliver nothing externally.
- Exit code 1 indicates an account, workspace or operation error. Code 2 indicates invalid input or missing confirmation. Code 3 means the outcome is uncertain. If you see `unknown` or lose the response, check the original mailbox before retrying.

## Read and organize mail

Right-click a message or focus its row and press Shift + F10 to reply, reply all, forward, flag, move, or open it in a separate window. Opening the menu preserves unread status. Pins stay on this device. Flags use the same setting as stars. **Export message** creates an `.eml` copy from the available body and attachments. It omits the original transport headers.

Click **+** next to **Mail** to create a folder. Drag a custom folder anywhere below Inbox, or focus it and press Option + Up or Down. Each account remembers its own folder order.

In Inbox, any inbox category or a custom folder, right-click a message or open **More actions** in the reader and choose **Move to folder…**. Move one message or preview all synced messages in the current folder that match the sender address, subject or a keyword. Subject matching ignores reply and forward prefixes. Keywords match subjects and message previews.

Right-click a custom folder, click **…** beside it or focus it and press Shift + F10 to open the menu.

- **Edit folder** lets you rename it. **Delete folder** asks for confirmation and returns its messages to Inbox.
- **Mark all as read** covers all synced unread messages in that folder, including other pages and messages hidden by a search. IMAP syncs read status with the server. POP3 updates it locally.
- **Manage rules** lets you add, edit and remove rules for the sender, subject or a keyword. You can also save a rule by selecting **Apply to new mail** when moving messages. If several folders match an incoming message, the first matching folder in the sidebar wins. Rule changes leave existing messages in place.

Custom folders, their order and their rules are local to each account on this device. Filing messages leaves them in place on the server.

Open **AI assistant** in the reading toolbar to draft a reply, summarize the message or extract action items. You can give the assistant instructions such as “Ask if we can meet at 2 pm instead.” Preview the reply and choose **Open in editor** to edit it above the quoted original. OmniMail fills in the recipient and subject locally.

Choose **Summary → Summarize** to display a collapsible summary between the sender details and the message body. The reader brings it into view automatically. You can copy it or return to **Summary** to regenerate it.

OmniMail saves the summary and its source links alongside the cached message in the account’s local SQLite database. After restarting the app, open the message to see the summary without another model request. A new summary replaces the previous one once saved. Removing the cached message also removes its summary. Summaries stay separate from the original message, replies and forwards.

In the main reader, click an underlined phrase to see the original passage highlighted. For example, if a meeting moved from Tuesday to Thursday, click **Thursday at 4** to open the message announcing the change. Choose **Back to summary** or close the source email to return. Copying the summary copies just its text.

By default, OmniMail summarizes the current message. To include earlier discussion, select the messages you want before generating the summary. OmniMail follows reply headers to find up to seven earlier messages with cached bodies in the same account. Viewing a source leaves its read status unchanged. Phrases stay plain text when the model supplies no quote or the quote cannot be matched uniquely.

Choose **Translate message** for an English or Simplified Chinese translation alongside the original. The reading toolbar also lets you reply, forward, mark a message as read or unread, or open a read-only copy in a separate window using the current layout or plain text. Use the star next to the subject to flag a message, or choose **Edit draft** to resume writing.

Sidebar badges count unread messages in each folder across all cached pages of the selected account. Inbox excludes messages counted in separate categories and custom folders. Drafts shows the total number of saved drafts. Zero counts stay hidden.

Drag a folder’s unread count until **Release to mark all as read** appears, then release to mark all synced messages in that folder as read. Drag back or press Esc to cancel. You can also right-click the folder or press Shift + F10 and choose **Mark all as read**. The draft count stays unchanged.

Right-click any built-in folder, even when its unread count is zero, and choose **Delete messages…**. Preview all, read or unread messages across all synced pages of that folder in the selected account. Drafts only offers **All**. Check the count and sample subjects before moving the messages to Trash. Permanent deletion is available only in Trash and requires an extra confirmation. For POP3 accounts these changes apply to local copies.

Opening a message clears its unread dot and updates the folder count. List previews leave unread flags alone. OmniMail syncs the change with IMAP in the background. If the update fails, both the dot and count return and you can retry with **Mark as read**.

- **More actions → Use this message…** lets you draft a reply in chat, reuse the message as a template, or copy its body.
- **More actions** also lets you move a message to Spam or Trash and restore it to the Inbox. IMAP syncs these moves, read status, and stars. POP3 keeps them on this Mac.
- Gmail accounts use [Gmail’s inbox categories](#gmail-and-google-workspace). For other accounts, OmniMail identifies **Promotions** and **Subscriptions** locally by sender and subject. Changing a category leaves your subscriptions and server folders unchanged.

In [split view](docs/en/mail-split.png), select a message on the left to read it on the right. Drag the divider or focus it and use the arrow keys to resize the list. Double-click to reset its width. The toolbar stays in place as the message scrolls. Narrow windows show one pane at a time.

Use the arrows to read the previous or next message in the current results. Expand the sender details, switch to plain text, or preview supported image and text attachments.

Under **Settings → Mail accounts → Message layout**, **Original** preserves the sender’s colors, columns and spacing where supported. This is the default. Choose **Reflow** to remove background colors, use the app’s typography and fit the text to the reading pane. Both modes keep data tables and embedded images and block scripts. The choice applies across accounts without changing stored messages.

OmniMail loads remote images automatically when you open a formatted message. Image hosts may learn you opened the email. Background sync and browsing the message list do not request remote images. Open **More actions** in the top toolbar and choose **Hide images** or **Load images**. If any images fail to load, the menu also offers **Retry images** to fetch just those images again. Downloads stay in memory for the current reading view. OmniMail supports PNG, JPEG, GIF and WebP files up to 1 MiB per remote image.

Click a web link or linked button to open it in your default browser on desktop or in a new tab on the web. Links to sections of the current message scroll within the reader. Reading a message never follows these links automatically.

If an older cached message is missing images, styles or links, choose **More actions → Reload original formatting, links and images**. For IMAP messages and identifiable POP3 deliveries, OmniMail retrieves just that message and refreshes its formatting, links and image references. The local copy stays intact if the original is missing or cannot be verified.

**New mail.** While OmniMail runs, it monitors each connected Inbox independently. IMAP uses IDLE where available and otherwise checks about every 30 seconds. POP3 checks every five minutes. The first sync establishes a baseline without alerting you about old messages. Later unread arrivals in the primary Inbox update the list and unread count.

A red dot on the sidebar avatar and sender menu marks new Inbox mail received during this session. Open that Inbox to clear the highlight. A blue dot means another account has unread mail. In either menu, click the account name to switch accounts or its unread count to view the Inbox. If the Inbox has no unread mail, the shortcut opens the first category or custom folder with unread mail in sidebar order. Opening the list preserves your draft, sending account and unread flags.

Click a macOS notification to open the message in a separate reader, or click the in-app alert to read it in the main window. A grouped alert opens the newest message in that group. Your draft and its sending account stay intact. macOS may ask for permission the first time a notification is due. Notifications can show the account address, sender and subject. Turn off **Settings → Mail accounts → Desktop notifications for new mail** to keep syncing without system alerts.

**Offline mail.** Open a folder to see cached messages while it refreshes. IMAP checks the latest 100 Inbox messages and 50 for each other server folder. It also checks older messages in custom folders and keeps them as long as they remain in the server Inbox. It updates flags and downloads previews for new IDs. Small messages can be cached in full with their preview. After syncing, OmniMail reuses the read-only connection to fetch missing bodies among the newest eight messages, up to 256 KiB each and 1 MiB per batch. This leaves unread flags unchanged. Opening another uncached message downloads up to 16 MiB of raw mail. The reader shows the subject and preview immediately. Cached attachments totaling over 128 KiB load after the body. Previously downloaded bodies and attachments remain available offline within this window. A failed sync keeps the previous cache. Lists page through 50 items at a time and search covers loaded items.

## Calendar and mail

Select the calendar icon in the top bar to open the current account’s [calendar](docs/en/calendar.png). Switch between week and month views. Dots mark days with events. Pick a date and select **+** to add an event, including all-day and multi-day plans. Select an event to edit its time, location or notes, or to delete it.

Select the start or end date to open the calendar inside the event dialog. Enter hours and minutes separately, click the arrows beside each value or use the Up and Down keys. For events that cross midnight, check the end date before saving.

When you open a message, OmniMail checks its subject, body and calendar invitations (.ics) on this Mac. Choose **Add event** on a suggestion to review the details, then save to confirm. You can also dismiss the suggestion or use **Add to calendar** in the reading toolbar to enter the details yourself.

Each message can link to one event. Choose **View event** in the message to find it on the calendar, or select the envelope beside an event to reopen the email. Events remain available if the original message disappears. OmniMail stores events locally per account without syncing to external calendars or sending invitations. Removing the account also deletes its local events.

## Connect your mailbox

Open **Settings → Mail accounts → Add account**. Enter your email address and sender name. Check the suggested servers or enter your provider's settings.

| Service | SSL/TLS | STARTTLS | Purpose |
| --- | --- | --- | --- |
| IMAP | 993 | 143 | Sync folders, drafts and message status across devices |
| POP3 | 995 | 110 | Download mail to this Mac and manage drafts and sent copies locally |
| SMTP | 465 | 587 | Send mail from either account type |

Leave SMTP blank for a receive-only account. Login names default to your email address. You can enter a separate SMTP password and set an IMAP Drafts folder under **Connection and storage**. **Save and test connection** checks the configured servers before saving and sends no mail. **Save account** saves locally without connecting.

### Gmail and Google Workspace

1. Enable 2-Step Verification and create a [Google app password](https://support.google.com/accounts/answer/185833?hl=en). Your organization may restrict this option. If you previously used Google sign-in, edit the existing account and enter the app password to keep your chats.
2. Use IMAP for synchronized folders. For local downloads, [enable POP in Gmail](https://support.google.com/mail/answer/7104828?hl=en), choose to keep Gmail's copy, then select **Use Gmail POP settings**. This fills in `pop.gmail.com` on port 995 with `recent:` before the incoming username and `smtp.gmail.com` on port 587 with your regular address.
3. Enter the app password and select **Save and test connection**.

**Gmail categories.** Refresh Inbox or open **Promotions**, **Social** or **Updates** to sync Gmail’s [categories](https://support.google.com/mail/answer/7190?hl=en). Manual filing and local rules take priority. Changes you make to categories in OmniMail stay on this device.

IMAP checks the messages in the current sync window. If you use POP3, OmniMail continues to download mail over POP3 and uses the same Google app password for a separate read-only IMAP connection (`EXAMINE INBOX`). It matches local copies against up to 2,000 of the newest messages in Gmail’s inbox. If the lookup fails or a match is uncertain, OmniMail keeps the last known category. For messages without one, it uses the sender and subject.

Automatic POP3 checks and manual Inbox refreshes each download up to 50 new messages per batch (24 MiB total). Messages over 10 MiB show a notice to open them in webmail. The server must support UIDL. OmniMail never sends POP3 deletion commands. **Load more messages** pages through downloaded mail. Removing the account deletes its local messages and drafts.

## Writing models and data

[OmniX](https://github.com/herlanai/omnix) runs model tasks inside OmniMail. Each request gets a separate in-memory agent session. Chat, editing, replies, summaries, action items and translations stream as plain-text previews. Only completed, validated results can be applied or saved. Models that respond with ordinary JSON show the complete result at once.

Chat drafts, custom writing and replies include the local date, time, weekday and time zone. OmniX v0.1.10 provides the read-only `get_current_time` tool. The model can call it once per request to check the current time in Go, using the system time zone by default or an explicitly requested IANA time zone. A calendar date alone does not confirm company holidays or leave arrangements.

A separate OmniX tool handles delivery after you confirm in the editor or pass `--confirm` to the CLI. It does not send the message to the model again.

Chat uses local English and Chinese rules and templates by default, with no API key required. For AI writing, replies, summaries and translation, open **Settings → Writing model**. The form defaults to DeepSeek (`https://api.deepseek.com`, `deepseek-flash`). Enter your DeepSeek API key and save, or enter the URL, model ID and credentials for another OpenAI Chat Completions-compatible service. Local services can use `http://127.0.0.1:<port>/v1`. Remote services require HTTPS.

| Action | What the configured service receives |
| --- | --- |
| Draft or revise in chat | Your request plus the current subject and body. The model returns JSON with `subject` and `body`. Go resolves sender and recipient addresses locally. |
| Use AI writing in the editor | Your instructions and the selected text or full body in Markdown. Placeholders replace inline images. Attachments and address fields stay local. |
| Draft an AI reply | The original plain-text body and your optional reply instructions. Revising a reply in chat also includes the text you have written so far. |
| Summarize | The plain-text bodies of the current message and any earlier messages you select. Message identifiers, subjects and address fields stay local. |
| Extract action items | The current message’s plain-text body. |
| Translate while reading | The plain-text body and target language. Some demo messages include an offline translation when no model is configured. |

The text itself may contain email addresses, quotes, or links. The model returns text and has no direct access to your mailbox.

The desktop app keeps all mailbox configurations in `~/Library/Application Support/OmniMail/system.sqlite`. GORM stores messages, attachments, calendar events and sync checkpoints in one SQLite file per account under `mail/`. Switching between POP3 and IMAP keeps the same file and preserves local POP3 drafts separately. Preferences, contacts, categories, custom folders, automatic rules and conversation history including chat draft text remain in `workspace.json`. Lists use summaries. Message bodies and attachment BLOBs are loaded on demand. Account databases and the workspace use file permissions `0600`. Local storage is not encrypted by the app. On upgrade, existing local mail, drafts and POP3 files are imported automatically. Removing a connected account removes its local mail database. The system keychain holds mailbox passwords, authorization codes, and model API keys.

The browser preview uses a separate `Preview` directory and keychain service. It is intended for local development and has no multi-user authentication. Set `OMNIMAIL_DATA_DIR` to override the data directory.

## Build and develop

[OmniGo](https://github.com/herlanai/omnigo) provides native windows and typed OmniWeb RPC. TanStack Start prerenders the home page. Go embeds `dist/client`, so the installed app runs without a Node.js server.

The interface uses OpenVibeKit CeraUI components including CeraProvider, Surface, Button, Dialog, Popover, ScrollArea, and form controls. The repository includes the [MIT-licensed CeraUI 0.1.0 package](packages/openvibekit-ceraui-0.1.0.tgz). Feo inspired the account, message list, reading, and draft workflows. OmniMail keeps its configuration separate from Feo.

Use a Mac with Go 1.26.6 or later, Node.js 24, and pnpm 10.33. The desktop host and the OmniWeb TypeScript client both use OmniGo v0.2.2 from `go.mod`. The install, dev, build and check scripts copy the client from that module to `build/omniweb-client.ts`.

Install the dependencies, build the frontend, and start the desktop app.

```sh
pnpm install --frozen-lockfile
pnpm build
pnpm start
```

| Command | Purpose |
| --- | --- |
| `pnpm dev` | Run the local Go API and Vite at [127.0.0.1:5186](http://127.0.0.1:5186). |
| `pnpm preview` | Serve the built frontend with Go at [127.0.0.1:7386](http://127.0.0.1:7386). |
| `pnpm contracts` | Regenerate `src/services.gen.ts` from Go after changing RPC types. |
| `pnpm check` | Run TypeScript checks and Go unit tests. |
| `go vet ./...` and `go test -race ./...` | Run static analysis and race detection. Tests cover local persistence and simulated IMAP, POP3, SMTP, and model services. Allow loopback connections. |
| `pnpm test` | Build for production and run Playwright in the installed Google Chrome browser with isolated test data. |

## Package and install

On macOS, install Google Chrome and Python 3 with `venv` and `pip`, then run `pnpm package`. The first run installs the disk image tools in `build/package-env`. One build produces a universal `build/OmniMail.app` and three installers. Choose the universal installer if you are unsure which Mac you have.

| Mac | Installer |
| --- | --- |
| Intel and Apple Silicon | `build/OmniMail-darwin-universal.dmg` |
| Intel (x86_64) | `build/OmniMail-darwin-amd64.dmg` |
| Apple Silicon (arm64) | `build/OmniMail-darwin-arm64.dmg` |

The script checks each disk image and verifies the architecture and app signature inside it. To build only the universal app, run `pnpm icon`, `pnpm build`, then `bash scripts/package.sh --app`.

Open the DMG, drag OmniMail into Applications, eject the disk image, and launch OmniMail from Applications. The app uses an ad hoc signature. It has no Developer ID signature or Apple notarization.

The app bundle includes third-party licenses under `Contents/Resources/licenses`. The [icon and illustration credits](docs/icon.md) are available in Chinese.
