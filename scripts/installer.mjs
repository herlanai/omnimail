import { chromium } from "@playwright/test"
import { join } from "node:path"

const browser = await chromium.launch({ channel: "chrome" })
try {
  for (const scale of [1, 2]) {
    const page = await browser.newPage({
      viewport: { width: 660, height: 434 },
      deviceScaleFactor: scale,
    })
    await page.goto(new URL("installer.html", import.meta.url).href)
    await page.evaluate(async () => {
      await document.fonts.ready
      await document.querySelector("img").decode()
      if (!document.fonts.check("710 46px Inter")) throw new Error("Missing Inter")
    })
    await page.screenshot({ path: join(process.argv[2], scale === 1 ? "installer.png" : "installer@2x.png") })
    await page.close()
  }
} finally {
  await browser.close()
}
