import { expect, test, type Locator, type Page } from "@playwright/test"

const home = "lin@example.com"
const work = "studio@example.com"
const button = (scope: Page | Locator, name: string) => scope.getByRole("button", { name, exact: true })
const field = (book: Locator, name: string) => book.getByLabel(name, { exact: true })
const directory = (page: Page, name = "通讯录") => page.getByRole("region", { name, exact: true })
const row = (book: Locator, name: string) =>
  book.locator(".book-list").getByRole("button", { name: new RegExp(name + ".*@") })

async function chooseMailbox(page: Page, address: string) {
  const profile = page.getByRole("button", { name: /^切换邮箱 / })
  await expect(profile).toBeVisible()
  if ((await profile.getAttribute("aria-label")) === "切换邮箱 " + address) return
  await profile.click()
  const menu = page.getByRole("dialog", { name: "选择邮箱" })
  // Wait for the persisted sender preference before reopening the page.
  const refreshed = page.waitForResponse(
    async (r) =>
      r.url().endsWith("/omniweb/v1/call") &&
      r.request().postDataJSON().method === "app.state" &&
      (await r.json()).result.prefs.email === address,
  )
  await menu.getByRole("button").filter({ hasText: address }).click()
  await refreshed
  await expect(profile).toHaveAccessibleName("切换邮箱 " + address)
}

async function openBook(page: Page) {
  await button(page, "通讯录").click()
  const book = directory(page)
  await expect(row(book, "陈思远")).toBeVisible()
  await expect(book.locator(".book-list")).not.toContainText(/(?:lin|studio)@example\.com/)
  return book
}

async function newContact(book: Locator, name: string, email: string) {
  await button(book, "新建联系人").click()
  const dialog = book.page().getByRole("dialog", { name: "新建联系人" })
  await field(dialog, "姓名").fill(name)
  await field(dialog, "邮箱地址").fill(email)
  await expect(dialog).not.toContainText(/(?:lin|studio)@example\.com/)
  return dialog
}

async function removeContact(book: Locator, name: string, email?: string) {
  await button(book, "删除联系人 " + name).click()
  const confirm = book.page().getByRole("dialog")
  await expect(confirm).toContainText(name)
  await expect(confirm).toContainText("所有邮箱")
  if (email) await expect(confirm).toContainText(email)
  await button(confirm, "删除").click()
  await expect(confirm).toBeHidden()
  await expect(book).toBeVisible()
  const rows = row(book, name)
  await expect(email ? rows.filter({ hasText: email }) : rows).toHaveCount(0)
}

async function checkComposer(page: Page, from: string, to: string) {
  const editor = page.getByRole("region", { name: "新邮件", exact: true })
  await expect(button(editor, "发件邮箱 " + from)).toBeVisible()
  await expect(editor.getByLabel("收件人", { exact: true })).toHaveValue(to)
  await expect(editor.getByLabel("主题", { exact: true })).toHaveValue("")
}

test.beforeEach(async ({ page }) => {
  // Keep the real demo accounts and contact RPCs. Opening a letter must never send it.
  await page.route("**/omniweb/v1/call", async (route) => {
    const { method, params } = route.request().postDataJSON()
    expect(method).not.toBe("contact.list")
    if (method === "contact.update") expect(params).not.toHaveProperty("owner")
    if (method === "mail.send") {
      await route.abort()
      throw new Error("Opening a contact attempted to send mail")
    }
    if (method !== "app.state") return route.continue()
    const response = await route.fetch()
    const json = await response.json()
    Object.assign(json.result.prefs, { language: "zh", glaze: "ivory", dark: false })
    await route.fulfill({ response, json })
  })
  await page.goto("/")
})

test.afterEach(async ({ page }) => {
  expect((await page.pageErrors()).map((error) => error.message)).toEqual([])
})

test("contacts open beside their details and share calendar navigation without losing chat", async ({
  page,
}, info) => {
  await chooseMailbox(page, home)
  const prompt = page.getByRole("textbox", { name: "写信要求" })
  await prompt.fill("准备周五的会议邀请")
  const book = await openBook(page)
  await expect(page.getByRole("dialog")).toHaveCount(0)
  await expect(prompt).toBeHidden()
  const list = book.locator(".book-list")
  const detail = book.locator(".book-detail")
  await expect(list).toBeInViewport()
  await expect(detail).toBeInViewport()
  const left = (await list.boundingBox())!
  const right = (await detail.boundingBox())!
  expect(left.x + left.width).toBeLessThanOrEqual(right.x + 1)
  expect(Math.max(left.y, right.y)).toBeLessThan(Math.min(left.y + left.height, right.y + right.height))
  const first = list.getByRole("button", { name: /@/ }).first()
  const address = (await first.innerText()).match(/[\w.+-]+@[\w.-]+/)![0]
  await expect(detail).toContainText(address)
  await row(book, "林夏").click()
  await expect(button(detail, "写信给 林夏")).toBeVisible()
  await expect(detail).toContainText("xia@example.com")
  await row(book, "陈思远").click()
  await expect(button(detail, "写信给 陈思远")).toBeVisible()
  await expect(button(detail, "写信给 林夏")).toHaveCount(0)
  await page.screenshot({ path: info.outputPath("contacts-desktop.png"), animations: "disabled" })

  await button(page, "日历").click()
  await expect(book).toBeHidden()
  const calendar = page.locator(".ce-calendar")
  await expect(calendar).toBeInViewport()
  await openBook(page)
  await expect(calendar).toBeHidden()
  await button(page, "返回对话").click()
  await expect(book).toBeHidden()
  await expect(prompt).toHaveValue("准备周五的会议邀请")
  await openBook(page)
  await page.keyboard.press("Escape")
  await expect(book).toBeHidden()
  await expect(prompt).toBeVisible()
  await openBook(page)
  await button(page, "通讯录").click()
  await expect(book).toBeHidden()
  await expect(prompt).toHaveValue("准备周五的会议邀请")
})

test("searches contact details, rejects duplicates and persists edits, favorites and deletion", async ({
  page,
}, info) => {
  await chooseMailbox(page, home)
  const book = await openBook(page)
  const create = await newContact(book, "林知微", "zhiwei@example.org")
  await field(create, "分组").fill("设计团队")
  await field(create, "公司").fill("青山工作室")
  await field(create, "电话").fill("010-55550128")
  await page.screenshot({ path: info.outputPath("new-contact.png"), animations: "disabled" })
  await button(create, "保存").click()
  await row(book, "林知微").click()
  await button(book, "收藏联系人 林知微").click()
  await expect(button(book, "取消收藏 林知微")).toBeVisible()

  const search = field(book, "搜索联系人")
  for (const query of ["知微", "ZHIWEI", "设计团队", "青山", "55550128"]) {
    await search.fill(query)
    await expect(row(book, "陈思远")).toHaveCount(0)
    await expect(row(book, "林知微")).toBeVisible()
  }
  await search.clear()
  await expect(row(book, "陈思远")).toBeVisible()

  await newContact(book, "林小微", "ZHIWEI@example.org")
  await button(create, "保存").click()
  await expect(create).toContainText("此邮箱已在通讯录中")
  await button(create, "取消").click()
  await expect(row(book, "林小微")).toHaveCount(0)

  await row(book, "林知微").click()
  await button(book, "编辑联系人 林知微").click()
  await field(book, "姓名").fill("林知夏")
  await field(book, "邮箱地址").fill("zhixia@example.org")
  await field(book, "电话").fill("010-55550129")
  await button(book, "保存").click()
  await expect(row(book, "林知夏")).toBeVisible()
  await page.reload()
  await openBook(page)
  await expect(row(book, "林知微")).toHaveCount(0)
  await row(book, "林知夏").click()
  await expect(button(book, "取消收藏 林知夏")).toBeVisible()
  await expect(book.locator(".book-detail")).toContainText("青山工作室")
  const details = book.locator(".book-details")
  const email = await details.getByText("zhixia@example.org", { exact: true }).boundingBox()
  const phone = await details.getByText("010-55550129", { exact: true }).boundingBox()
  expect(email!.width).toBeGreaterThan(180)
  expect(email!.height).toBeLessThan(32)
  expect(phone!.y).toBeGreaterThan(email!.y + email!.height)
  expect(Math.abs(phone!.x - email!.x)).toBeLessThan(2)
  await page.screenshot({ path: info.outputPath("contacts.png"), animations: "disabled" })

  await button(book, "编辑联系人 林知夏").click()
  await expect(field(book, "邮箱地址")).toHaveValue("zhixia@example.org")
  await expect(field(book, "分组")).toHaveValue("设计团队")
  await expect(field(book, "公司")).toHaveValue("青山工作室")
  await expect(field(book, "电话")).toHaveValue("010-55550129")
  await button(book, "取消").click()
  await button(book, "删除联系人 林知夏").click()
  await button(page.getByRole("dialog"), "取消").click()
  await expect(row(book, "林知夏")).toBeVisible()
  await expect(button(book, "写信给 林知夏")).toBeVisible()
  await removeContact(book, "林知夏")
  await page.reload()
  await openBook(page)
  await expect(row(book, "林知夏")).toHaveCount(0)
})

test("shares contacts, edits, favorites and deletions across mailboxes while keeping the selected sender", async ({
  page,
}) => {
  await chooseMailbox(page, work)
  const book = await openBook(page)
  const create = await newContact(book, "江远", "yuan@example.org")
  await button(create, "保存").click()
  await expect(row(book, "江远")).toBeVisible()
  await page.keyboard.press("Escape")
  await expect(book).toBeHidden()

  await chooseMailbox(page, home)
  const prompt = page.getByRole("textbox", { name: "写信要求" })
  await prompt.fill("写信给@江远")
  const option = page.getByRole("listbox").getByRole("option")
  await expect(option).toContainText("yuan@example.org")
  await option.click()
  await expect(prompt).toHaveValue(/^写信给 *yuan@example\.org *$/)
  await prompt.clear()
  await openBook(page)
  await row(book, "江远").click()
  await button(book, "编辑联系人 江远").click()
  await field(book, "邮箱地址").fill("jiang@example.org")
  await field(book, "分组").fill("合作伙伴")
  await button(book, "保存").click()
  await expect(row(book, "江远")).toContainText("jiang@example.org")
  await button(book, "收藏联系人 江远").click()
  await expect(button(book, "取消收藏 江远")).toBeVisible()
  await row(book, "陈思远").click()
  await expect(button(book, "写信给 陈思远")).toBeVisible()
  for (const action of ["编辑联系人", "删除联系人", "收藏联系人"]) {
    await expect(button(book, action + " 陈思远")).toHaveCount(0)
  }
  await button(book, "写信给 陈思远").click()
  await expect(book).toBeHidden()
  await checkComposer(page, home, "siyuan@example.com")

  await page.reload()
  await openBook(page)
  const search = field(book, "搜索联系人")
  await search.fill("jiang@")
  await chooseMailbox(page, work)
  await expect(search).toHaveValue("jiang@")
  await row(book, "江远").click()
  await expect(row(book, "江远")).toContainText("合作伙伴")
  await expect(button(book, "取消收藏 江远")).toBeVisible()
  await button(book, "写信给 江远").click()
  await expect(book).toBeHidden()
  await checkComposer(page, work, "jiang@example.org")
  await page.reload()
  await openBook(page)
  await row(book, "江远").click()
  await removeContact(book, "江远")
  await page.keyboard.press("Escape")
  await chooseMailbox(page, home)
  await openBook(page)
  await expect(row(book, "江远")).toHaveCount(0)
})

test("contacts with the same name remain selectable and removable by address", async ({ page }) => {
  await chooseMailbox(page, home)
  const book = await openBook(page)
  const name = "林沐"
  const emails = ["mu.one@example.org", "mu.two@example.org"]
  const people = row(book, name)
  for (const email of emails) {
    const create = await newContact(book, name, email)
    await button(create, "保存").click()
    await expect(people.filter({ hasText: email })).toBeVisible()
  }
  await expect(people).toHaveCount(2)
  await page.keyboard.press("Escape")
  await chooseMailbox(page, work)
  const prompt = page.getByRole("textbox", { name: "写信要求" })
  await prompt.fill("写信给@" + name)
  const options = page.getByRole("listbox").getByRole("option")
  await expect(options).toHaveCount(2)
  await options.filter({ hasText: emails[1] }).click()
  await expect(prompt).toHaveValue(/^写信给 *mu\.two@example\.org *$/)
  await prompt.clear()
  await openBook(page)
  for (const email of emails) {
    await people.filter({ hasText: email }).click()
    await expect(book.locator(".book-details")).toContainText(email)
    await removeContact(book, name, email)
  }
  await page.keyboard.press("Escape")
  await chooseMailbox(page, home)
})

test("a sender is saved only after review and can be found from chat and the reader", async ({
  page,
}, info) => {
  await chooseMailbox(page, home)
  const from = "alex.park@example.org"
  const writes: string[] = []
  await page.route("**/omniweb/v1/call", async (route) => {
    const { method } = route.request().postDataJSON()
    if (method === "contact.update") writes.push(method)
    if (method !== "mail.read") return route.fallback()
    const response = await route.fetch()
    const json = await response.json()
    for (const m of json.result.messages) Object.assign(m, { from, fromName: "Alex Park" })
    return route.fulfill({ response, json })
  })
  await page
    .getByRole("navigation")
    .getByRole("button", { name: /^收件箱/ })
    .click()
  await page.locator(".mail-row").first().click()
  const subject = page.locator(".reading h2")
  await expect(subject).toBeVisible()
  const original = await subject.innerText()
  await button(page, "添加到通讯录").click()
  const book = directory(page)
  const detail = book.locator(".book-detail")
  const create = page.getByRole("dialog", { name: "新建联系人" })
  await expect(field(create, "姓名")).toHaveValue("Alex Park")
  await expect(field(create, "邮箱地址")).toHaveValue(from)
  await expect(create).not.toContainText(home)
  await field(create, "分组").fill("产品团队")
  await page.screenshot({ path: info.outputPath("from-message.png"), animations: "disabled" })
  await button(create, "取消").click()
  await expect(create).toBeHidden()
  await expect(subject).toHaveText(original)
  expect(writes).toHaveLength(0)
  await button(page, "添加到通讯录").click()
  await field(create, "分组").fill("产品团队")
  await button(create, "保存").click()
  await expect(create).toBeHidden()
  await expect(subject).toHaveText(original)
  await button(page, "查看联系人").click()
  await expect(button(detail, "写信给 Alex Park")).toBeVisible()
  await expect(detail).toContainText(from)
  await expect(detail).toContainText("产品团队")
  await button(page, "返回邮件").click()
  await expect(book).toBeHidden()
  await expect(subject).toHaveText(original)
  expect(writes).toHaveLength(1)
  await page.getByRole("radio", { name: "对话", exact: true }).click()
  await chooseMailbox(page, work)
  await page
    .getByRole("navigation")
    .getByRole("button", { name: /^收件箱/ })
    .click()
  await page.locator(".mail-row").first().click()
  await button(page, "查看联系人").click()
  await expect(detail).toContainText(from)
  await expect(detail).toContainText("产品团队")
  await button(page, "返回邮件").click()
  await page.getByRole("radio", { name: "对话", exact: true }).click()
  await button(page, "添加收件人").click()
  const picker = page.getByRole("dialog", { name: "添加收件人" })
  await expect(picker.getByText(from)).toBeVisible()
  await button(picker, "管理联系人").click()
  await expect(picker).toBeHidden()
  await expect(row(book, "陈思远")).toBeVisible()
  await field(book, "按分组筛选").selectOption("产品团队")
  await expect(row(book, "陈思远")).toHaveCount(0)
  await row(book, "Alex Park").click()
  await expect(button(book, "写信给 Alex Park")).toBeVisible()
  await removeContact(book, "Alex Park")
  await page.keyboard.press("Escape")
  await chooseMailbox(page, home)
})

test("opening shared contacts from the editor or chat preserves a different reply sender", async ({
  page,
}) => {
  await chooseMailbox(page, home)
  await page
    .getByRole("navigation")
    .getByRole("button", { name: /^收件箱/ })
    .click()
  await page.locator(".mail-row").first().click()
  await button(page.getByRole("toolbar", { name: "邮件操作" }), "回复").click()
  await button(page, "发件邮箱 " + home).click()
  await page.getByRole("dialog", { name: "选择邮箱" }).getByRole("button").filter({ hasText: work }).click()
  await expect(button(page, "发件邮箱 " + work)).toBeVisible()
  const book = await openBook(page)
  await expect(book).not.toContainText(work)
  await button(page, "返回写信").click()
  await expect(button(page, "发件邮箱 " + work)).toBeVisible()
  await page.getByRole("radio", { name: "对话", exact: true }).click()
  await expect(page.locator(".reply-from")).toContainText(work)
  await openBook(page)
  await expect(book).not.toContainText(work)
  await button(page, "返回对话").click()
  await expect(page.locator(".reply-from")).toContainText(work)
  await expect(button(page, "切换邮箱 " + home)).toBeVisible()
})

test("starting a message from contacts protects the open draft", async ({ page }) => {
  await chooseMailbox(page, home)
  await page.getByRole("radio", { name: "新邮件" }).click()
  const subject = field(page.getByRole("region", { name: "新邮件" }), "主题")
  await subject.fill("未保存的主题")
  const book = await openBook(page)
  await row(book, "林夏").click()
  await button(book, "写信给 林夏").click()
  const confirm = page.getByRole("dialog", { name: "替换正在编辑的邮件？" })
  await button(confirm, "取消").click()
  await expect(subject).toHaveValue("未保存的主题")
  await expect(page.locator("#to")).toHaveValue("")
})

test("English contacts fit short and narrow windows, including the empty and filtered views", async ({
  page,
}, info) => {
  await page.route("**/omniweb/v1/call", async (route) => {
    if (route.request().postDataJSON().method !== "app.state") return route.fallback()
    const r = await route.fetch()
    const json = await r.json()
    Object.assign(json.result.prefs, { language: "en", dark: true })
    json.result.contacts = [
      {
        email: "alice.summers@example.org",
        name: "Alice Summers",
        example: false,
        group: "Product design",
        company: "Ash Studios",
        phone: "+1 212 555 0123",
        favorite: true,
      },
      { email: "ben@example.org", name: "Ben Zhao", example: false, group: "Friends" },
      { email: "charlie.jensen@example.org", name: "Charlie Jensen", example: false, group: "Clients" },
    ]
    return route.fulfill({ response: r, json })
  })
  await page.setViewportSize({ width: 360, height: 740 })
  await page.reload()
  await button(page, "Contacts").click()
  const book = directory(page, "Contacts")
  const list = book.locator(".book-list")
  const detail = book.locator(".book-detail")
  await expect(row(book, "Alice Summers")).toBeInViewport()
  await expect(row(book, "Ben Zhao")).toBeInViewport()
  await expect(detail).not.toBeInViewport()
  await page.screenshot({ path: info.outputPath("mobile-contacts.png"), animations: "disabled" })
  const favorites = book.getByRole("radio", { name: /Favorites/ })
  await favorites.click()
  await expect(row(book, "Ben Zhao")).toHaveCount(0)
  await row(book, "Alice Summers").click()
  await expect(list).not.toBeInViewport()
  await expect(button(detail, "Write to Alice Summers")).toBeInViewport()
  await expect(detail).toContainText("Ash Studios")
  await page.screenshot({ path: info.outputPath("mobile-detail.png"), animations: "disabled" })
  await button(book, "Back to list").click()
  await expect(detail).not.toBeInViewport()
  await expect(favorites).toBeChecked()
  await field(book, "Filter by group").selectOption("Friends")
  await expect(book).toContainText("No matching contacts")
  await button(book, "Clear filters").click()
  await expect(row(book, "Ben Zhao")).toBeVisible()
  const checkLayout = async () => {
    for (const [width, height] of [
      [320, 640],
      [390, 740],
      [780, 550],
      [360, 740],
    ]) {
      await page.setViewportSize({ width, height })
      expect(
        await page
          .locator(".topbar, .contact-book, .book-list, .book-detail, .book-results")
          .evaluateAll((els) =>
            els.filter((el) => el.scrollWidth > el.clientWidth + 1).map((el) => el.className),
          ),
      ).toEqual([])
    }
  }
  await checkLayout()
  await row(book, "Alice Summers").click()
  await button(detail, "Edit contact Alice Summers").click()
  await expect(field(detail, "Company")).toHaveValue("Ash Studios")
  await checkLayout()
  await page.screenshot({ path: info.outputPath("mobile-editor.png"), animations: "disabled" })
  await button(detail, "Cancel").click()
})
