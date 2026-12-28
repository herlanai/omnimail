# OmniMail

**English** · [简体中文](README.zh-CN.md)

OmniMail is a macOS email client that opens in chat. Tell it who you're writing to, what you want to say, and which account to use. OmniMail saves the message in that account's Drafts folder. You can revise it in chat. **Sending always requires your confirmation in the editor.**

The interface follows your system language by default. It uses Simplified Chinese on Chinese-language systems and English elsewhere. To override this, open **Settings → Mail accounts → Language**.

![OmniMail home screen with a chat prompt and a choice of sending accounts](docs/english.png)

[Chinese interface](docs/home.png) · [New mail](docs/en/editor.png) · [Reading and organizing mail](docs/en/reader.png) · [Narrow window](docs/en/reader-small.png) · [Reply](docs/en/reply.png) · [Account settings](docs/en/settings.png)

## Try your first draft

You can try OmniMail without connecting a mailbox or an AI model. The two demo accounts, `lin@example.com` and `studio@example.com`, use fictional messages and contacts stored on your Mac.

Choose **Meeting invite** or type a request in English or Chinese. Press **Enter** to submit it or **Shift + Enter** to add a line break.

> Write to siyuan@example.com to invite them to a meeting next Friday afternoon about the new design.

To specify the sender and subject in the same request, try this in a new chat.

> Email xia@example.com from studio@example.com with the subject "Design review" saying "Are you free on Thursday afternoon to review the mockups?"

Ask for a revision such as “Make it more formal” or “Make it shorter.” Select **Saved to Drafts** to find the latest version. Use **⌘ N** to start a new chat and **⌘ K** to search recent chats.

- Use **+** to enter an address. Add a name to save the contact in the current account's local address book. If a name matches multiple contacts or OmniMail can't identify the sender, provide the email address.
- Switching the sending account saves a new copy in that account and keeps the original draft. Deleting a chat leaves its draft in the mailbox.
- Choose Ivory, Celadon, Mist, Rose, or Lilac in the top bar. The moon and sun buttons switch between light and dark modes. [Preview Celadon in dark mode](docs/en/celadon.png).

![A draft revised in chat and saved to the selected mailbox](docs/en/draft.png)

## Compose and send

Open **New mail** or press **⌘ Shift N** to write directly in the Tiptap editor. You can add multiple recipients, Cc, and Bcc.

- Type or paste Markdown directly into the message. At the start of a line, type `#` or `##` followed by a space to create a heading. Type `/` to insert a list, quote, or table.
- Inline images can total up to 1 MiB. You can attach up to 20 files totaling 5 MiB.
- With a writing model configured, use **AI writing** to polish, shorten, or translate a selection or the entire message. You can also draft from instructions. Preview the result before applying it and undo the change if needed.
- Choose **Save draft** or **Save & close** to keep your edits.

To send a draft from chat, choose **Review & send**. Check the sender, recipients, message, and attachments, then select **Send** and **Confirm send**. Demo accounts simulate sending locally. Connected accounts submit mail over SMTP. A server can accept a message that later fails to reach the recipient.

When you update a remote draft, OmniMail saves the new version first. It removes the earlier version only when it can safely identify and replace it. For drafts created by other clients or servers without UIDPLUS support, OmniMail keeps the original and shows a notice.

## Read and organize mail

The reading toolbar lets you reply, forward, mark a message as read or unread, translate it, or open a read-only plain-text copy in a separate window. Use the star next to the subject to flag a message, or choose **Edit draft** to resume writing.

- **More actions → Use this message…** lets you draft a reply in chat, reuse the message as a template, or copy its body.
- **More actions** also lets you move a message to Spam or Trash and restore it to the Inbox. Connected accounts sync these moves, read status, and stars over IMAP.
- OmniMail sorts **Promotions** and **Subscriptions** locally by sender and subject. Changing a category affects only that message. It leaves the message on the server and keeps your subscription unchanged.

Each list shows up to 50 messages from a connected account. OmniMail filters the 100 most recent incoming messages for Inbox, Promotions, and Subscriptions. Search covers the current list. IMAP previews preserve unread status. When you open a message, OmniMail fetches up to 16 MiB of raw mail and displays HTML as plain text.

## Connect your mailbox

### Gmail and Google Workspace

1. Enable the Gmail API in Google Cloud and create a [desktop OAuth client](https://developers.google.com/identity/protocols/oauth2/native-app).
2. Open **Settings → Mail accounts → Set up Google sign-in**. Import the client JSON file or enter the client ID and client secret, then choose **Save configuration**.
3. Choose **Sign in with Google** and complete authorization in your system browser.

OmniMail uses PKCE and listens on a random loopback port for up to five minutes. IMAP and SMTP use the [full Gmail mail scope](https://developers.google.com/workspace/gmail/imap/xoauth2-protocol) (`https://mail.google.com/`). You can revoke access when removing the account.

### IMAP and SMTP

Enable IMAP with your provider, then open **Settings → Mail accounts → Add account**. Enter your address and the authorization code or app password issued by your provider.

| Service | Connection |
| --- | --- |
| IMAP | Implicit TLS on port 993 by default |
| SMTP | Implicit TLS on port 465 or STARTTLS on port 587 |

Leave the SMTP server blank to read mail and manage drafts without sending. You can set a custom login name, a separate SMTP password, and a Drafts folder path. **Test connection** checks the settings without sending mail.

## Writing models and data

Chat uses local English and Chinese rules and templates by default, with no API key required. To use a model, open **Settings → Writing model** and enter an OpenAI Chat Completions-compatible service URL, model ID, and API key if required. Local services can use `http://127.0.0.1:<port>/v1`. Remote services require HTTPS.

| Action | What the configured service receives |
| --- | --- |
| Draft or revise in chat | Your request plus the current subject and body. The model returns JSON with `subject` and `body`. Go resolves sender and recipient addresses locally. |
| Use AI writing in the editor | Your instructions and the selected text or full body in Markdown. Placeholders replace inline images. Attachments and address fields stay local. |
| Request a translation while reading | The message body and translation instructions. Some demo messages include an offline translation. |

The text itself may contain email addresses, quotes, or links. The model returns text and has no direct access to your mailbox.

The desktop app stores account settings, contacts, demo mail, local categories, chats, and draft text in `~/Library/Application Support/OmniMail/workspace.json` with file permissions `0600`. The system keychain holds mailbox passwords and authorization codes, Google client secrets and tokens, and model API keys.

The browser preview uses a separate `Preview` directory and keychain service. It is intended for local development and has no multi-user authentication. Set `OMNIMAIL_DATA_DIR` to override the data directory.

## Build and develop

[OmniGo](https://github.com/herlanai/omnigo) provides native windows and typed OmniWeb RPC. TanStack Start prerenders the home page. Go embeds `dist/client`, so the installed app runs without a Node.js server.

The interface uses OpenVibeKit CeraUI components including CeraProvider, Surface, Button, Dialog, Popover, ScrollArea, and form controls. The repository includes the [MIT-licensed CeraUI 0.1.0 package](packages/openvibekit-ceraui-0.1.0.tgz). Feo inspired the account, message list, reading, and draft workflows. OmniMail keeps its configuration separate from Feo.

Use an Apple Silicon Mac with Go 1.26.6 or later, Node.js 24, and pnpm 10.33. The Go module and frontend SDK both use a sibling checkout of OmniGo at `../omnigo`. If you don't have that checkout, run these commands from the OmniMail directory to get the tested revision.

```sh
git clone https://github.com/herlanai/omnigo.git ../omnigo
git -C ../omnigo checkout 76bee35598f2
```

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
| `go vet ./...` and `go test -race ./...` | Run static analysis and race detection. Tests cover local persistence and simulated IMAP, SMTP, Google OAuth, and model services. Allow loopback connections. |
| `pnpm test` | Build for production and run Playwright in the installed Google Chrome browser with isolated test data. |

## Package and install

On an Apple Silicon Mac, install Google Chrome and Python 3 with `venv` and `pip`, then run `pnpm package`. The first run installs the disk image tools in `build/package-env`. The script produces `build/OmniMail.app` and `build/OmniMail-darwin-arm64.dmg` and verifies the app signature and disk image.

To build only the app, run `pnpm icon`, `pnpm build`, then `bash scripts/package.sh --app`.

Open the DMG, drag OmniMail into Applications, eject the disk image, and launch OmniMail from Applications. The app uses an ad hoc signature. It has no Developer ID signature or Apple notarization.

The app bundle includes third-party licenses under `Contents/Resources/licenses`. The [icon and illustration credits](docs/icon.md) are available in Chinese.
