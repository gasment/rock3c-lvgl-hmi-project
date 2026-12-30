import chromium from "@sparticuz/chromium";
import { chromium as pw } from "playwright";
import assert from "node:assert/strict";
const browser = await pw.launch({
  args: chromium.args,
  executablePath: await chromium.executablePath(),
});
const page = await browser.newPage(),
  url = process.argv[2],
  errors = [];
page.setDefaultTimeout(5000);
page.on("pageerror", (e) => errors.push(e.message));
try {
  assert.equal(
    (
      await page.request.post(url + "/api/login", {
        data: { username: "admin", password: "integration-password" },
      })
    ).status(),
    200,
  );
  await page.goto(url + "/editor");
  await page.locator("#add").click();
  await page.getByText("＋ 新增资源并引用").click();
  await page.fill("#assetId", "blue");
  await page.fill("#assetPath", "blue.png");
  await page.click("#assetForm button");
  await page.click("#assetCheck");
  await page.waitForSelector("#assetList img");
  await page.click("#assetApply");
  await page.waitForFunction(
    () => document.querySelector('[name="src"]')?.value === "blue",
  );
  const loaded = () =>
    page.waitForFunction(() =>
      document
        .getElementById("stage")
        .shadowRoot.querySelector("div")
        ?.style.backgroundImage.includes("/api/editor/resources/"),
    );
  await loaded();
  await page.click("#assets");
  await page.fill(
    "#assetYaml",
    "resources:\n  blue: {path: blue.png}\n  red: {path: red.svg}",
  );
  await page.click("#assetApply");
  await page.selectOption('[name="src"]', "red");
  await page.waitForFunction(() => {
    const d=document.querySelector("#stage").shadowRoot.querySelector("div");
    return d.style.backgroundImage.includes("?w="+d.clientWidth+"&h="+d.clientHeight+"&");
  });
  await page.click("#yaml");
  assert.match(await page.inputValue("#fields textarea"), /src: red/);
  const response = page.waitForResponse(
    (r) => r.url().endsWith("/api/layout") && r.request().method() !== "GET",
  );
  await page.click("#save");
  assert.equal((await response).status(), 200);
  await page.reload();
  await loaded();
  await page.click("#preview");
  await loaded();
  await page.click("#preview");
  assert(
    await page.evaluate(
      () =>
        document.querySelector("#assets").offsetLeft <
        document.querySelector("#css").offsetLeft,
    ),
  );
  const ask = async (selector, value) => {
    page.once("dialog", (dia) =>
      value === false ? dia.dismiss() : dia.accept(value),
    );
    await page.click(selector);
  };
  await page.click("#css");
  await ask('dialog[open] [aria-label="新增标签"]', "test");
  await ask('dialog[open] button:text("重命名")', "theme");
  await page.fill("#sheet", ".box {");
  await page.press("#sheet", "Enter");
  assert.equal(await page.inputValue("#sheet"), ".box {\n  ");
  await page.waitForSelector("dialog[open] .lint:visible");
  await page.fill("#sheet", ".box {\n  color: red;\n}");
  await page.click("#apply");
  await page.click("#assets");
  await ask('#assetDialog [aria-label="新增标签"]', "symbols");
  await page.fill("#assetYaml", "resources:\n  spin: {path: multi.svg}\n  fade: {path: fade.svg}");
  await page.click("#assetCheck");
  const poster = page.locator("#assetList div").filter({hasText:"fade.svg"}).locator("img");
  await poster.waitFor();
  assert.equal(await poster.evaluate(async (img) => {
    await img.decode();
    const ctx = document.createElement("canvas").getContext("2d");
    ctx.drawImage(img, 0, 0);
    return ctx.getImageData(20,20,1,1).data[3];
  }), 255);
  await ask('#assetDialog button:text("删除")', false);
  assert.equal(await page.locator("#assetDialog .tablist button").count(), 2);
  await ask('#assetDialog [aria-label="新增标签"]', "temp");
  await ask('#assetDialog button:text("删除")');
  assert.equal(await page.locator("#assetDialog .tablist button").count(), 2);
  await page.click("#assetApply");
  await page.click("#tree div");
  await page.click("#yaml");
  const y = "#fields textarea";
  await page.fill(y, "width: 200\nheight: 160\nsrc: spin\nanimation:");
  await page.press(y, "Enter");
  assert((await page.inputValue(y)).endsWith("\n  "));
  await page.keyboard.insertText("playing: true");
  await page.waitForSelector("#stage canvas");
  await page.click("#save");
  await page.waitForSelector('#status:text("已保存")');
  await page.reload();
  await page.waitForSelector("#stage canvas");
  await page.click("#css");
  assert.equal(
    await page.locator("dialog[open] .tablist button").last().textContent(),
    "theme",
  );
  await page.click("#cancel");
  await page.click("#assets");
  assert.equal(
    await page.locator("#assetDialog .tablist button").last().textContent(),
    "symbols",
  );
  await page.click("#assetCancel");
  if (process.env.HMI_RESOURCE_FONT) {
    await page.selectOption("#widgetType", "label");
    await page.click("#add");
    await page.getByText("＋ 新增资源并引用").click();
    await page.fill("#assetId", "main");
    await page.fill("#assetPath", "main.ttf");
    await page.click("#assetForm button");
    await page.click("#assetApply");
    await page.waitForFunction(() =>
      document
        .querySelector("#stage")
        .shadowRoot.querySelector("#label_1")
        ?.style.fontFamily.startsWith("hmi_"),
    );
    assert.equal(await page.locator('[name="font"]').inputValue(), "main");
    assert.equal(
      await page.evaluate(async () => {
        await document.fonts.ready;
        return [...document.fonts].some(
          (f) => f.family.startsWith("hmi_") && f.status === "loaded",
        );
      }),
      true,
    );
  }
  await page.selectOption("#widgetType", "image");
  await page.click("#add");
  await page.click("#props");
  await page.waitForSelector("#image_1");
  assert.equal(await page.locator("#image_1 [data-widget]").count(),0);
  for (const name of [
    "layer",
    "width",
    "style.border-radius",
    "tap_action",
    "hold_action",
    "show_container",
  ]) {
    assert.ok(await page.locator('[name="' + name + '"]').count(), name);
  }
  await page.selectOption('[name="src"]', "blue");
  await page.waitForFunction(() =>
    document
      .querySelector("#stage")
      .shadowRoot.querySelector("#image_1")
      ?.style.backgroundImage.includes("/api/editor/resources/"),
  );
  await page.selectOption('[name="src_source"]', "template");
  assert.match(await page.locator('[name="src"]').inputValue(), /return/);
  await page.selectOption('[name="src_source"]', "id");
  await page.selectOption('[name="enabled_source"]', "binding");
  assert.match(
    await page.locator('[name="animation.enabled"]').inputValue(),
    /var\(/,
  );
  await page.selectOption('[name="enabled_source"]', "switch");
  await page.uncheck('[name="animation.autoplay"]');
  await page.uncheck('[name="animation.enabled"]');
  await page.check('[name="fitWidth"]');
  await page.check('[name="fitHeight"]');
  await page.selectOption('[name="src"]', "fade");
  await page.waitForSelector("#image_1 canvas");
  const alphaAt = async (ms) => page.evaluate(async (ms) => {
    const d = document.querySelector("#stage").shadowRoot.getElementById("image_1");
    Movies.command(d, 13, ms);
    await new Promise(requestAnimationFrame);
    return d.querySelector("canvas").getContext("2d").getImageData(20, 20, 1, 1).data[3];
  }, ms);
  for (const [ms, alpha] of [[0,0],[250,132],[1000,255],[1817,128],[2000,0]]) {
    assert.ok(Math.abs(await alphaAt(ms) - alpha) <= 1, "SVG opacity at " + ms);
  }
  const fadeCanvas = await page.locator("#image_1 canvas").elementHandle();
  await page.selectOption('[name="src"]', "spin");
  await page.waitForFunction((canvas) => !canvas.isConnected, fadeCanvas);
  await page.waitForSelector("#image_1 canvas");
  const check = async () =>
    page.evaluate(async () => {
      const d = document
        .querySelector("#stage")
        .shadowRoot.getElementById("image_1");
      const canvas = d.querySelector("canvas");
      await new Promise((r) => setTimeout(r, 80));
      const first = canvas.toDataURL();
      await new Promise((r) => setTimeout(r, 250));
      return [d.offsetWidth, d.offsetHeight, first === canvas.toDataURL()];
    });
  assert.deepEqual(await check(), [40, 40, true]);
  await page.click("#save");
  await page.waitForSelector('#status:text("已保存")');
  await page.reload();
  await page.waitForSelector("#image_1 canvas");
  assert.deepEqual(await check(), [40, 40, true]);
  await page.evaluate(() =>
    Movies.command(
      document.querySelector("#stage").shadowRoot.getElementById("image_1"),
      8,
      0,
    ),
  );
  assert.deepEqual(await check(), [40, 40, true]);
  await page.evaluate(() =>
    Movies.configure(
      document.querySelector("#stage").shadowRoot.getElementById("image_1"),
      "enabled",
      true,
    ),
  );
  assert.deepEqual(await check(), [40, 40, false]);
  assert.deepEqual(errors, []);
  console.log("resource browser OK");
} finally {
  console.log((await page.locator("body").innerText()).slice(-320), errors);
  await browser.close();
}
