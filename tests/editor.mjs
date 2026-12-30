import chromium from "@sparticuz/chromium";
import { chromium as pw } from "playwright";
import assert from "node:assert/strict";
import {readFileSync} from "node:fs";
const browser = await pw.launch({
  args: chromium.args,
  executablePath: await chromium.executablePath(),
});
const page = await browser.newPage(),
  url = process.argv[2];
page.setDefaultTimeout(4000);
const errors = [];
page.on("pageerror", (e) => {
  errors.push(e.message);
  console.log(e.message);
});
page.on("response", async (r) => {
  if (r.status() === 409 && r.request().headers()["x-editor-draft"]) return;
  if (r.status() >= 400)
    console.log(r.url(), r.status(), (await r.text()).slice(0, 150));
});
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
  await page.click("#addRoot");
  const paint = page.locator("[data-background=true]");
  const editPaint = async (value) => {
    await paint.fill(value);
    await paint.blur();
  };
  const checkGradient = async (angle) => page.waitForFunction(angle => {
    const box = document.getElementById("stage").shadowRoot.getElementById("box_1");
    if (!box) return false;
    const bg = getComputedStyle(box).backgroundImage;
    return bg.includes(angle) && bg.includes("18, 52, 86") && bg.includes("171, 205, 239");
  }, angle);
  await editPaint("linear-gradient(136deg, #123456, #abcdef)");
  await checkGradient("136deg");
  assert.deepEqual(await page.evaluate(()=> {
    const s=cfg(current().n).style;
    return [s.background,Object.hasOwn(s,"background-color")];
  }),["linear-gradient(136deg, #123456, #abcdef)",false]);
  await editPaint('[[[ return "linear-gradient(42.5deg, var(--gradient-test, #123456), #abcdef)"; ]]]');
  await checkGradient("42.5deg");
  await page.click("#preview");
  await checkGradient("42.5deg");
  await page.click("#preview");
  await editPaint("#28415c");
  await page.waitForFunction(()=> {
    const d=document.getElementById("stage").shadowRoot.getElementById("box_1");
    return d && getComputedStyle(d).backgroundImage==="none" && getComputedStyle(d).backgroundColor==="rgb(40, 65, 92)";
  });
  console.log("Gradient editor, template preview and solid reset OK");
  await page.selectOption("[name=tap_action_type]", "gpio-command");
  await page.fill('[name="tap_action.target.entity_id"]', "panel.output_gpio97");
  await page.locator('[name="tap_action.target.entity_id"]').blur();
  await page.fill('[name="tap_action.data"]', "[[[ return trigger.button.id; ]]]");
  await page.locator('[name="tap_action.data"]').blur();
  assert.deepEqual(await page.evaluate(() => cfg(current().n).tap_action), {
    action: "call-service", service: "gpio_output", target: {entity_id:"panel.output_gpio97"}, data: "[[[ return trigger.button.id; ]]]",
  });
  await page.reload();
  if(process.env.HMI_RESOURCE_IMPORT){await testImageTint();await page.reload();}
  await testSizeTransitions();
  await page.reload();
  await testTextCarousel();
  await page.reload();
  await testBackgroundLoops();
  await page.reload();
  await testMatrixPages();
  await page.reload();
  await testSwipeEndInside();
  await page.reload();
  await testEntitySelector();
  await page.reload();
  await testObjectMatrix();
  await testImplicitOptimistic();
  await testOptimisticMatrix();
  await page.reload();
  await testIncrementalEditing();
  await page.reload();
  await testFixedMatrixScroll();
  await page.reload();
  await testResumePreview();
  await testDragRace();
  await testEditorTheme();
  await testToast();
  await page.reload();
  await testKeyboard();
  await page.reload();
  await page.selectOption("#widgetType", "dynamic_buttonmatrix");
  await page.click("#add");
  await page.check("[name=reset_on_hide]");
  assert.equal(await page.evaluate(()=>cfg(current().n).reset_on_hide),true);
  const networks = page.locator("#dynamic_buttonmatrix_1 button:visible");
  await networks.filter({hasText:"Guest"}).waitFor();
  assert.equal(await networks.count(), 2);
  assert.match(await networks.first().textContent(), /Lobby.*80%/);
  assert.ok(await networks.evaluateAll(rows => rows.length === 2 &&
    rows[1].getBoundingClientRect().y > rows[0].getBoundingClientRect().y));
  assert.equal(await networks.first().evaluate(b=>b.offsetHeight),56);
  const emptyLabel=page.locator("#dynamic_buttonmatrix_1 [data-empty-label]");
  assert.equal(await emptyLabel.isVisible(),false);
  const setListField=async(name,value)=>{
    const field=page.locator('[name="'+name+'"]');
    await field.fill(value);
    await field.blur();
  };
  const slots = page.locator("#dynamic_buttonmatrix_1 button[data-key]");
  assert.equal(await page.inputValue("[name=capacity]"),"64");
  assert.equal(await slots.count(),64);
  await setListField("capacity","1");
  assert.equal(await page.evaluate(()=>cfg(current().n).capacity),1);
  const checkCapacity=async()=>{
    await networks.filter({hasText:"Lobby"}).waitFor();
    await page.waitForFunction(()=>document.getElementById("stage").shadowRoot
      .querySelectorAll("#dynamic_buttonmatrix_1 button[data-key]").length===1);
    assert.equal(await networks.count(),1);
  };
  await checkCapacity();
  await page.click("#preview");
  await checkCapacity();
  await page.click("#preview");
  await setListField("capacity","2");
  await networks.filter({hasText:"Guest"}).waitFor();
  assert.equal(await slots.count(),2);
  await setListField("items_path","entity.attributes.missing");
  await emptyLabel.filter({hasText:"暂无列表数据"}).waitFor();
  await setListField("empty_text","暂无可用网络");
  await emptyLabel.filter({hasText:"暂无可用网络"}).waitFor();
  await setListField("styles.empty","{color: '#147abc', font-size: 18px, text-align: left}");
  await setListField("empty_text",'[[[ return entity?.attributes?.networks?.length === 2 ? "Waiting" : "Offline"; ]]]');
  const checkEmpty=async()=>{
    await emptyLabel.filter({hasText:"Waiting"}).waitFor();
    assert.deepEqual(await emptyLabel.evaluate(d=>{
      const css=getComputedStyle(d);
      return [css.color,css.fontSize,css.textAlign,css.pointerEvents,d.offsetHeight,d.offsetWidth];
    }),["rgb(20, 122, 188)","18px","left","none",320,380]);
    assert.equal(await networks.count(),0);
  };
  await checkEmpty();
  await page.click("#preview");
  await checkEmpty();
  await page.click("#preview");
  await setListField("empty_text","");
  await emptyLabel.waitFor({state:"detached"});
  await setListField("items_path","entity.attributes.networks");
  await networks.filter({hasText:"Guest"}).waitFor();
  console.log("Matrix empty label OK");
  await page.fill("[name=row_height]", "200");
  await page.locator("[name=row_height]").blur();
  const checkNetworkScroll=()=>page.waitForFunction(()=>{
    const d=document.getElementById("stage").shadowRoot.getElementById("dynamic_buttonmatrix_1");
    if(!d || d.querySelector("button")?.offsetHeight!==200 || getComputedStyle(d).overflowX!=="hidden")return false;
    d.scrollTop=70;
    return d.scrollTop===70;
  });
  const networkBar=page.locator("#dynamic_buttonmatrix_1 > [data-scrollbar=y]");
  await checkNetworkScroll();
  await networkBar.waitFor();
  assert.equal(await networkBar.evaluate(b=>getComputedStyle(b).backgroundColor),"rgba(148, 163, 184, 0.6)");
  await page.uncheck("[name=show_scrollbar]");
  await networkBar.waitFor({state:"hidden"});
  await checkNetworkScroll();
  await page.click("#preview");
  await checkNetworkScroll();
  assert.equal(await networkBar.isVisible(),false);
  await page.click("#preview");
  await page.click("#css");
  await page.fill("#sheet",`:root[data-theme="dark"] { --container-bg: #182638; --sub-container-bg: #10151c; }
:root[data-theme="light"] { --container-bg: #edf2fe; --sub-container-bg: #dee5eb; }`);
  await page.click("#apply");
  await page.click("#yaml");
  const dynamicYaml=page.locator("#fields textarea");
  await dynamicYaml.fill(`entity: panel.wifi_scan
width: 180
height: 130
row_height: 56
reset_on_hide: true
one_checked: true
transition:
  checked: {effect: [fade, scale], duration: 300, easing: ease-in-out, scale: 0.85}
common_row:
  text: '[[[ return item.ssid.repeat(12); ]]]'
  text2: '[[[ return item.signal + "%"; ]]]'
  text3: '[[[ return "N"+index; ]]]'
  text4: '[[[ return "S"+item.signal; ]]]'
  styles:
    text4:
      checked: {color: '[[[ return index === 0 ? "#ee12ac" : "#ae3070"; ]]]'}
  tap_action: {action: set_css_variable, variable: --selected, value: '[[[ const b=trigger.button; return b.key===b.index && b.to.key===b.key && b.item.ssid.repeat(12)===b.text && b.text2===b.item.signal+"%" && b.text3==="N"+b.index && b.to.text3===b.text3 && b.text4==="S"+b.item.signal && b.to.text4===b.text4 && b.checked && b.to.id===b.id ? "ok-"+b.index : "bad"; ]]]'}
styles:
  container: {background-color: var(--sub-container-bg), padding: 10px, row-gap: 10px}
  items:
    layout: {display: flex, justify-content: space-between, align-items: center}
    container:
      default: {padding: 10px, border-radius: 12px, background-color: var(--container-bg)}
      checked: {background-color: '[[[ return index===0 ? "#125566" : "#247ADE"; ]]]'}
      pressed: {background-color: var(--container-bg)}
    text4:
      default: {background-color: '[[[ return index===0 ? "#112233" : "#123456"; ]]]', color: '[[[ return item.signal===80 ? "#69CB91" : "#E63838"; ]]]'}
    text:
      default: {white-space: nowrap, text-overflow: ellipsis}
      checked: {text-overflow: scroll-circular}
    text2:
      default: {text-overflow: clip}`);
  await networks.first().locator('[data-mode="dots"]').waitFor();
  assert.equal(await networks.first().locator('[data-run="text3"]').textContent(),"N0");
  assert.equal(await networks.first().locator('[data-run="text4"]').textContent(),"S80");
  const rowBg=key=>key.locator('[data-run="text4"]').evaluate(n=>getComputedStyle(n).backgroundColor);
  assert.equal(await rowBg(networks.first()),"rgb(17, 34, 51)");
  assert.equal(await rowBg(networks.last()),"rgb(18, 52, 86)");
  const rowColor=key=>key.locator('[data-run="text4"]').evaluate(n=>getComputedStyle(n).color);
  assert.equal(await rowColor(networks.first()),"rgb(105, 203, 145)");
  assert.equal(await rowColor(networks.last()),"rgb(230, 56, 56)");
  const themeSync={id:"network_theme",scope:"session",entity:"panel.theme_current",trigger_on_initial_state:true,
    on_value:[{action:"js",code:'[[[ setCssGroup("theme", trigger.to); ]]]'}]};
  assert.ok((await page.request.put(url+"/api/automation",{data:{automations:[themeSync]}})).ok());
  await page.click("#preview");
  await page.waitForSelector("#status:text('实时预览')");
  if(await page.locator("#previewTheme").textContent()==="切换至深色")await page.click("#previewTheme");
  const checkBase=async (key,rgb)=>assert.equal(await key.evaluate(b=>getComputedStyle(b).backgroundColor),rgb);
  const deviceSwitch=page.getByRole("switch",{name:"允许设备操作"});
  assert.equal(await deviceSwitch.getAttribute("aria-checked"),"false");
  const networkGesture=async(key,real)=>{
    const action=page.waitForRequest(r=>r.url().endsWith("/api/actions/preview"));
    await key.click();
    const req=await action;
    assert.equal(!!req.postDataJSON().deviceKey,real);
    const g=req.postDataJSON().gesture;
    assert.ok(g.revision>0 && g.current.checked);
    assert.equal(g.previous,real?1:0);
    assert.equal((await req.response()).status(),200);
    await page.waitForFunction(v=>document.getElementById("stage").style.getPropertyValue("--selected").trim()===v,"ok-"+(req.postDataJSON().item-1));
  };
  await page.waitForFunction(()=>getComputedStyle(root.querySelector("#dynamic_buttonmatrix_1 button")).backgroundColor==="rgb(24, 38, 56)");
  await networkGesture(networks.first(),false);
  await page.waitForSelector("#dynamic_buttonmatrix_1 [data-indicator]");
  await checkBase(page.locator("#dynamic_buttonmatrix_1 [data-indicator]").first(),"rgb(18, 85, 102)");
  assert.equal(await rowColor(networks.first()),"rgb(238, 18, 172)");
  assert.equal(await rowColor(networks.last()),"rgb(230, 56, 56)");
  await checkBase(networks.first(),"rgb(24, 38, 56)");
  await page.waitForFunction(()=>root.querySelector('#dynamic_buttonmatrix_1 [data-mode="scroll_circular"]')?.getAnimations().length===1);
  await networks.first().locator('[data-mode="clip"]').waitFor();
  await deviceSwitch.click();
  await page.waitForSelector('#previewDevices[aria-checked="true"]:enabled');
  await networkGesture(networks.last(),true);
  await checkBase(networks.last(),"rgb(24, 38, 56)");
  await page.waitForSelector("#dynamic_buttonmatrix_1 [data-indicator]",{state:"detached"});
  await checkBase(networks.last(),"rgb(36, 122, 222)");
  await page.selectOption("#visMode","off");
  await networks.last().waitFor({state:"hidden"});
  await page.selectOption("#visMode","auto");
  await networks.last().waitFor();
  assert.equal(await networks.last().getAttribute("aria-pressed"),"false");
  await checkBase(networks.last(),"rgb(24, 38, 56)");
  await deviceSwitch.click();
  await page.waitForSelector('#previewDevices[aria-checked="false"]:enabled');
  await page.click("#previewTheme");
  await page.waitForFunction(()=>getComputedStyle(root.querySelector("#dynamic_buttonmatrix_1 button")).backgroundColor==="rgb(237, 242, 254)");
  await networkGesture(networks.first(),false);
  await checkBase(networks.first(),"rgb(237, 242, 254)");
  await deviceSwitch.click();
  await page.waitForSelector('#previewDevices[aria-checked="true"]:enabled');
  await page.click("#preview");
  assert.equal(await page.locator("#previewDevices").isVisible(),false);
  await page.click("#preview");
  await page.waitForSelector('#previewDevices[aria-checked="false"]:enabled');
  await page.click("#preview");
  assert.ok((await page.request.put(url+"/api/automation",{data:{automations:[]}})).ok());
  await page.reload();
  await testWidgetClipboard();
  await page.reload();
  await testPopups();
  await testLayers();
  await testLine();
  await testLineChart();
  await testSwitch();
  await testSlider();
  await testCircularSlider();
  await testRoller();
  await testDropdown();
  await testButton();
  if(process.env.HMI_RESOURCE_IMPORT) await testVerticalGeometry();
  await testFit();
  await testLayout();
  await testLayoutTools();
  await testFlexSlots();
  await testPreviewTheme();
  await testMatrix();
  await testTree();
  const widths = () =>
    page
      .locator("main aside")
      .evaluateAll((els) => els.map((e) => e.offsetWidth));
  assert.deepEqual(await widths(), [332, 406]);
  const bars = page.locator(".split");
  const rect = await bars.first().boundingBox();
  await page.mouse.move(rect.x + 4, rect.y + 20);
  await page.mouse.down();
  await page.mouse.move(rect.x + 44, rect.y + 20);
  await page.mouse.up();
  await bars.last().press("ArrowRight");
  assert.deepEqual(await widths(), [372, 394]);
  await page.waitForSelector("#widgetType option", { state: "attached" });
  assert.equal(await page.locator("#widgetType").inputValue(), "blank");
  assert.equal(await page.locator("#widgetType").isVisible(), true);
  assert.equal(await page.locator("#add").innerText(), "＋ 新增");
  await page.click("#add");
  await page.waitForSelector("#box_1");
  const inspectorTop=await checkInspectorScroll("exitEffect","fade");
  await page.click("#yaml");
  await page.click("#props");
  assert.equal(await page.locator("#fields").evaluate(f=>f.scrollTop),inspectorTop);
  await page.click("#undo");
  assert.equal(await page.locator("#fields").evaluate(f=>f.scrollTop),inspectorTop);
  assert.equal(await page.inputValue("[name=overflow_x]"), "hidden");
  await page.selectOption("[name=overflow_x]", "visible");
  await page.selectOption("[name=overflow_y]", "scroll");
  await page.waitForFunction(() => {
    const box = document.getElementById("stage").shadowRoot.getElementById("box_1");
    if (!box) return false;
    const s = getComputedStyle(box);
    return s.overflowX === "auto" && s.overflowY === "scroll";
  });
  await page.locator("#box_1 > [data-scrollbar=y]").waitFor();
  await page.selectOption("[name=overflow_x]", "scroll");
  await page.waitForFunction(()=>{
    const host=root.getElementById("box_1");
    const x=host?.querySelector(":scope > [data-scrollbar=x]");
    const y=host?.querySelector(":scope > [data-scrollbar=y]");
    return x?.offsetHeight===4 && y?.offsetWidth===4 &&
      x.offsetWidth===host.clientWidth-5 && y.offsetHeight===host.clientHeight-5;
  });
  await page.selectOption("[name=overflow_x]", "hidden");
  await page.selectOption("[name=overflow_y]", "hidden");
  await page.selectOption("[name=overflow_y]", "auto");
  await page.click("#add");
  await page.waitForSelector("#box_1 #box_2");
  assert.equal(await page.locator("#fields").evaluate(f=>f.scrollTop),0);
  await page.fill("[name=height]", "450");
  await page.locator("[name=height]").blur();
  await page.waitForFunction(() => {
    const box = root.getElementById("box_1");
    if (!box || box.scrollHeight < 450) return false;
    box.scrollTop = 90;
    return box.scrollTop === 90;
  });
  const boxBar = page.locator("#box_1 > [data-scrollbar=y]");
  await boxBar.waitFor();
  await page.fill("[name=height]", "400");
  await page.locator("[name=height]").blur();
  await page.waitForFunction(() => root.getElementById("box_2")?.offsetHeight === 400);
  assert.equal(await page.locator("#box_1").evaluate((box) => box.scrollTop), 90);
  await page.fill("[name=height]", "60");
  await page.locator("[name=height]").blur();
  await page.waitForFunction(() => root.getElementById("box_1")?.scrollTop === 0);
  await boxBar.waitFor({state:"hidden"});
  await page.reload();
  await page.waitForSelector("#widgetType option", { state: "attached" });
  await page.click("#add");
  await page.waitForSelector("#box_1");
  await page.fill('[name="style.border-radius"]', "32px 0 20px 4px");
  await page.locator('[name="style.border-radius"]').blur();
  await page.waitForFunction(
    () =>
      document.getElementById("stage").shadowRoot.getElementById("box_1")?.style
        .borderRadius === "32px 0px 20px 4px",
  );
  await page.fill('[name="style.box-shadow"]', "10px 10px 5px #888888");
  await page.locator('[name="style.box-shadow"]').blur();
  await page.waitForFunction(() =>
    document
      .getElementById("stage")
      .shadowRoot.getElementById("box_1")
      ?.style.boxShadow.includes("10px 10px 5px"),
  );
  assert.equal(await page.inputValue("[name=hold_trigger_time]"), "500");
  await page.selectOption("[name=tap_action_type]", "if");
  assert.match(await page.inputValue("[name=tap_action]"), /if:[\s\S]*condition:[\s\S]*then:[\s\S]*else:/);
  await page.selectOption("[name=hold_action_type]", "wait_until");
  assert.match(await page.inputValue("[name=hold_action]"), /wait_until:[\s\S]*on_timeout:/);
  await page.fill("[name=hold_trigger_time]", "180");
  await page.locator("[name=hold_trigger_time]").blur();
  for (const [event, value] of [
    ["tap", "tap"],
    ["hold", "hold"],
  ]) {
    const name = event + "_action";
    await page.selectOption("[name=" + name + "_type]", "set-css-variable");
    if (event === "tap") {
      await page.fill('[name="tap_action.variable"]', "--gesture");
      await page.fill('[name="tap_action.value"]', value);
      await page.check('[name="tap_action.persist"]');
      assert.match(
        await page.inputValue("[name=tap_action]"),
        /variable: --gesture/,
      );
    } else {
      await page.fill(
        "[name=" + name + "]",
        "action: set_css_variable\nvariable: --gesture\nvalue: " +
          value +
          "\npersist: true",
      );
      await page.locator("[name=" + name + "]").blur();
    }
  }
  await page.click("#yaml");
  assert.match(
    await page.inputValue("#fields textarea"),
    /hold_trigger_time: 180/,
  );
  await page.click("#preview");
  await page.waitForSelector("#status:text('实时预览')");
  const gesture = (v) =>
    page.waitForFunction(
      (expected) =>
        document
          .querySelector("#stage")
          .style.getPropertyValue("--gesture")
          .trim() === expected,
      v,
    );
  await page.click("#box_1");
  await gesture("tap");
  await page.locator("#box_1").hover();
  await page.mouse.down();
  await gesture("hold");
  await page.mouse.up();
  await page.waitForTimeout(150);
  assert.equal(
    await page
      .locator("#stage")
      .evaluate((s) => s.style.getPropertyValue("--gesture").trim()),
    "hold",
  );
  await page.click("#preview");
  await page.waitForSelector("#status:text('转译通过')");
  assert.equal(
    await page
      .locator("#stage")
      .evaluate((s) => s.style.getPropertyValue("--gesture")),
    "",
  );
  await page.click("#yaml");
  await page.fill(
    "#fields textarea",
    "action_role: page\ntap_action: {action: navigate, navigation_path: box_2}",
  );
  await page.click("#addRoot");
  await page.click("#yaml");
  await page.fill(
    "#fields textarea",
    "action_role: page\ntap_action: {action: open-popup, popup: box_3}",
  );
  await page.click("#addRoot");
  await page.click("#yaml");
  await page.fill(
    "#fields textarea",
    "top: true\naction_role: popup\ntap_action: {action: close-popup}",
  );
  await page.click("#preview");
  await page.waitForSelector("#status:text('实时预览')");
  await page.click("#box_3"); // selected legacy popup
  await page.click("#box_1");
  await page.click("#box_2");
  await page.click("#box_3");
  await page.waitForSelector("#box_3", { state: "hidden" });
  await page.reload();
  await page.click("#add");
  await page.waitForSelector("#box_1");
  await page.click("#yaml");
  await page.fill(
    "#fields textarea",
    "width: 240 # keep\nstyle: {padding: 1px}\nstyles:\n  container:\n    width: 360px\n    padding: 8px\n",
  );
  await page.click("#props");
  await page.fill('[name="width"]', "280");
  await page.fill('[name="style.padding"]', "3px");
  await page.selectOption('[name="visibilityMode"]', "stagger");
  await page.fill('[name="visibilityGroup"]', "test");
  await page.fill('[name="staggerMs"]', "80");
  await page.click("#yaml");
  const params = await page.locator("#fields textarea").inputValue();
  assert.match(params, /staggerMs: 80/);
  assert.match(params, /padding: 3px/);
  await page.waitForFunction(
    () =>
      document.querySelector("#stage").shadowRoot.querySelector("#box_1")?.style
        .width === "360px",
  );
  await page.click("#props");
  await page.click("#add");
  await page.waitForSelector("#box_2");
  await page.click("#yaml");
  await page.fill(
    "#fields textarea",
    "name: 详情\nwidth: 52%\nshow_container: var(--test-visible)\nenterEffect: fade\nexitEffect: rise",
  );
  const liveVariable = async (value) => {
    const res = await page.request.post(url + "/api/css-variables", {
      data: { name: "--test-visible", value },
    });
    assert.equal(res.status(), 200);
  };
  await liveVariable("false");
  await page.click("#preview");
  await page.waitForSelector("#status:text('实时预览已连接')");
  await page.waitForSelector("#box_2", { state: "hidden" });
  const original = await page.locator("#box_2").elementHandle();
  await liveVariable("true");
  await page.waitForSelector("#box_2");
  await page.waitForFunction(() => preview.active.size === 0);
  await liveVariable("false");
  await page.waitForSelector("#box_2", { state: "hidden" });
  await page.selectOption("#visMode", "on");
  await page.waitForSelector("#box_2");
  await page.selectOption("#visMode", "auto");
  await page.waitForSelector("#box_2", { state: "hidden" });
  assert.equal(await original.evaluate((e) => e.isConnected), true);
  // Deterministic SCN3 timing vectors match tests/visibility.c.
  const times = await page.evaluate(() => {
    const p = new VisibilityPreview();
    const host = document.createElement("div");
    document.body.append(host);
    p.schedule = () => {};
    for (let i = 1; i <= 9; ++i) {
      const el = document.createElement("div");
      el.id = String(i);
      const parent = i === 8 ? p.nodes.get("7").el : host;
      parent.append(el);
      const mode = i <= 2 ? 1 : i >= 4 && i <= 6 ? 2 : 0;
      p.add(
        {
          id: el.id,
          options: [
            0,
            1,
            400,
            0,
            0,
            256,
            1,
            360,
            0,
            0,
            256,
            120,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            mode,
            mode,
            i === 9 ? 200 : 0,
            0,
            60,
          ],
        },
        el,
        parent,
      );
    }
    const set = (t, on, off) =>
      p.commit(
        Object.fromEntries(
          [...on, ...off].map((k) => [k, { value: on.includes(k) }]),
        ),
        "auto",
        t,
      );
    const n = (i) => p.nodes.get(String(i));
    set(0, [1, 7], [2, 3, 4, 5, 6, 8, 9]);
    set(1000, [2, 3, 6, 5, 4], [1]);
    const result = [2, 3, 4, 5, 6].map((i) => n(i).start);
    set(1800, [], [2]);
    set(1980, [2], []);
    result.push(n(2).pose[3], n(2).end);
    set(2200, [9], []);
    set(2300, [], [9]);
    set(2400, [], [7]);
    set(2500, [8], []);
    set(2900, [7], []);
    p.tick(3500);
    result.push(n(8).occupies, n(9).occupies, p.active.size);
    p.stop();
    host.remove();
    return result;
  });
  assert.deepEqual(times, [
    1240,
    1000,
    1000,
    1060,
    1120,
    0.5,
    2180,
    true,
    false,
    0,
  ]);
  await page.click("#preview");
  await page.click("#tree div:first-child .tree-item");
  await page.click("#props");
  await page.selectOption("[name=layer]", "top");
  await page.selectOption("[name=layoutMode]", "flex");
  await page.click("#save");
  await page.waitForSelector('#rev:text("r1")');
  const old = await page.request.put(url + "/api/layout", {
    data: { revision: 0, layout: { version: 4, children: [], css: "" } },
  });
  assert.equal(old.status(), 409);
  await page.reload();
  assert.deepEqual(await widths(), [372, 394]);
  await page.waitForSelector("#box_2");
  assert.equal(await page.locator("#tree div").count(), 2);
  await page.click('#tree [data-id="box_2"] .tree-eye');
  await page.click('#tree [data-id="box_1"] .tree-fold');
  assert.equal(await page.locator("#tree .tree-row").count(), 1);
  await page.click('#tree [data-id="box_1"] .tree-eye');
  await page.reload();
  await page.waitForSelector("#box_1[data-tree-hidden]", {state:"attached"});
  assert.equal(await page.locator("#tree .tree-row").count(), 1);
  // The folded background subtree must stay hidden even when the selected
  // tree has no nodes, and when a popup and mask are added to the canvas.
  await page.click("#popupTab");
  await page.waitForFunction(()=>mountedEdit?.popupMode && mountedEdit.token===seq);
  assert.equal(await page.isVisible("#box_1"),false);
  await page.click("#addRoot");
  await page.waitForSelector("#popup_1");
  await page.waitForSelector("#box_1[data-tree-hidden] > #box_2[data-tree-hidden]",{state:"attached"});
  await page.click("#undo");
  await page.click("#treeTab");
  await page.waitForSelector("#popup_1",{state:"detached"});
  assert.equal(await page.locator("#tree .tree-row").count(), 1);
  await page.click('#tree [data-id="box_1"] .tree-fold');
  assert.ok(await page.locator('#tree [data-id="box_2"] .tree-eye').isDisabled());
  await page.click('#tree [data-id="box_1"] .tree-eye');
  await page.waitForSelector("#box_1");
  await page.waitForSelector("#box_2[data-tree-hidden]", {state:"attached"});
  await page.click("#popupTab");
  await page.waitForFunction(()=>mountedEdit?.popupMode && mountedEdit.token===seq);
  assert.equal(await page.isVisible("#box_1"),true);
  assert.equal(await page.isVisible("#box_2"),false);
  await page.click("#treeTab");
  await page.click('#tree [data-id="box_2"] .tree-eye');
  await page.reload();
  await page.waitForSelector("#box_2");
  assert.equal(await page.locator("#tree .tree-row").count(), 2);
  await page.click("#automation");
  const autoYaml = page.locator("#automationYaml");
  const networkYaml = "automations:\n  - id: network\n    entity: panel.theme_current\n    on_value:\n      action: {action: delay, duration: 10}";
  const timerYaml =
    "interval:\n  - id: timer\n    interval: 5s\n    action: {action: delay, duration: 50}";
  const rankYaml = "computed:\n  - id: rank  # 排行\n    source: |\n      [[[\n        return {name: 'A'};\n      ]]]\n  - id: second\n    source: 'B'";
  const autoFold = label => page.locator('#automationDialog [aria-label="' + label + '"]');
  await autoYaml.fill([rankYaml, networkYaml, timerYaml].join("\n"));
  assert.equal(await page.locator("#automationDialog .fold-child").count(), 4);
  await autoFold("折叠 computed.项 1").click();
  await autoFold("折叠 automations.项 1").click();
  await autoFold("折叠 interval.项 1").click();
  assert.equal(await autoYaml.inputValue(),
    "computed:\n  - id: rank  # 排行\n  - id: second\n    source: 'B'\nautomations:\n  - id: network\ninterval:\n  - id: timer");
  await autoFold("折叠 computed").click();
  assert.equal(await autoFold("展开 computed.项 1").count(), 0);
  await autoFold("展开 computed").click();
  await autoFold("展开 computed.项 1").click();
  await autoFold("全部展开").click();
  assert.equal(await autoYaml.inputValue(), [rankYaml, networkYaml, timerYaml].join("\n"));
  await autoYaml.fill(networkYaml);
  await autoFold("折叠 automations.项 1").click();
  await page.click('#automationDialog [aria-label="折叠 automations"]');
  assert.equal(await page.inputValue("#automationYaml"),"automations:");
  page.once("dialog", (d) => d.accept("定时"));
  await page.click('#automationDialog [aria-label="新增标签"]');
  await page.fill("#automationYaml", timerYaml.replace("timer", "network"));
  await page.click("#automationSave");
  await page.waitForSelector('#automationError:text("重复")');
  await page.fill("#automationYaml", timerYaml);
  await autoFold("折叠 interval.项 1").click();
  await page.locator("#automationDialog .tablist button").first().click();
  await autoFold("展开 automations").click();
  assert.equal(await autoYaml.inputValue(), "automations:\n  - id: network");
  await page.click('#automationDialog button:text("定时")');
  assert.equal(await autoYaml.inputValue(), "interval:\n  - id: timer");
  await page.click("#automationSave");
  await page.waitForSelector("#automationDialog", { state: "hidden" });
  await page.reload();
  await page.click("#automation");
  await autoYaml.waitFor({state: "visible"});
  assert.equal(await autoYaml.inputValue(), networkYaml);
  await page.click('#automationDialog button:text("定时")');
  assert.equal(await page.inputValue("#automationYaml"), timerYaml);
  await page.click("#automationCancel");
  await page.click("#add");
  const downloading = page.waitForEvent("download", { timeout: 4000 });
  await page.click("#export");
  const download = await downloading;
  const config = JSON.parse(
    await (
      await import("node:fs/promises")
    ).readFile(await download.path(), "utf8"),
  );
  assert.equal(config.gestures.tabs[0].text,"gestures: []");
  assert.equal(config.automation.tabs[1].name, "定时");
  assert.equal(config.automation.interval[0].id, "timer");
  assert.equal(config.automation.automations[0].id, "network");
  const countNodes = (nodes) =>
    nodes.reduce((sum, n) => sum + 1 + countNodes(n.children || []), 0);
  assert.equal(countNodes(config.layout.children), 3);
  assert.equal(config.baseRevision, 1);
  await page.click("#undo");
  const uploadConfig = async data => {
    await page.setInputFiles("#importFile", {
      name: "backup.json", mimeType: "application/json", buffer: Buffer.from(JSON.stringify(data)),
    });
    await page.waitForSelector("#importApply:enabled");
  };
  const writes = [];
  const trackWrites = r => { if (r.method() === "PUT") writes.push(r.url()); };
  page.on("request", trackWrites);
  await page.click("#import");
  await page.keyboard.press("Control+s");
  await page.setInputFiles("#importFile", {name:"bad.json",mimeType:"application/json",buffer:Buffer.from("{")});
  await page.waitForSelector('#importError:text("JSON 格式错误")');
  assert.ok(await page.isDisabled("#importApply"));
  const broken = structuredClone(config);
  broken.layout.children[0].yaml = "x: [";
  await uploadConfig(broken);
  await page.click("#importApply");
  await page.waitForFunction(() => !document.querySelector("#importDialog").inert);
  assert.ok(await page.isVisible("#importDialog"));
  assert.equal(await page.locator("#tree .tree-row").count(), 2);
  const restore = structuredClone(config);
  restore.baseRevision = 999;
  restore.automation.tabs[1].text = timerYaml.replace("timer", "network");
  await uploadConfig(restore);
  await page.check("#importAutomation");
  await page.click("#importApply");
  await page.waitForSelector('#importError:text("重复")');
  assert.equal(await page.locator("#tree .tree-row").count(), 2);
  restore.automation.tabs[1].text = timerYaml.replace("timer", "restored");
  await uploadConfig(restore);
  await page.check("#importGestures");
  await page.click("#importApply");
  await page.click('#automationDialog button:text("定时")');
  assert.match(await page.inputValue("#automationYaml"), /restored/);
  assert.ok(await page.isVisible("#automationImportNotice"));
  await page.click("#automationCancel");
  await page.waitForSelector("#gesturesImportNotice");
  await page.click("#gesturesCancel");
  assert.equal(await page.locator("#tree .tree-row").count(), 3);
  assert.match(await page.innerText("#rev"), /^r1 · 未保存/);
  await page.click("#undo");
  assert.equal(await page.locator("#tree .tree-row").count(), 2);
  await page.click("#automation");
  await page.click('#automationDialog button:text("定时")');
  assert.equal(await page.inputValue("#automationYaml"), timerYaml);
  assert.ok(await page.isHidden("#automationImportNotice"));
  await page.click("#automationCancel");
  await page.click("#import");
  await uploadConfig(config);
  await page.click("#importApply");
  await page.waitForSelector("#importDialog", {state:"hidden"});
  assert.ok(await page.isHidden("#automationDialog"));
  assert.equal(await page.locator("#tree .tree-row").count(), 3);
  await page.click("#undo");
  page.off("request", trackWrites);
  assert.deepEqual(writes, []);
  console.log("Configuration import OK");
  await page.goto(url + "/#overview");
  await page.waitForSelector('#panel-state:text("未启用")');
  assert.deepEqual(await page.locator("#panel-status dt").allTextContents(), [
    "LVGL 版本",
    "显示后端",
    "运行布局",
    "运行时长",
  ]);
  assert.equal(await page.locator("#panel-runtime").innerText(), "—");
  assert.equal(
    await page.evaluate(() => panelDuration(90061)),
    "1 天 01:01:01",
  );
  await page.click('#tabs a[href="#display-settings"]');
  await page.waitForSelector('#backlight [name="wake_touch"]');
  assert.equal(await page.locator('[name="wake_home"]').count(), 0);
  const prefs = await (await page.request.get(url+"/api/display/backlight")).json();
  assert.ok(!("wake_home" in prefs.settings));
  await page.click('#tabs a[href="#sensors"]');
  await page.waitForSelector('#diag-rows tr:nth-child(4)');
  assert.deepEqual(await page.locator("#diag-rows td:first-child").allTextContents(),
    ["光照","温度","湿度","雷达"]);
  assert.match(await page.innerText("#diag-state"), /更新于/);
  assert.equal(await page.innerText("#climate-temperature-raw"), "—");
  assert.equal(await page.innerText("#climate-humidity-raw"), "—");
  await page.goto(url + "/editor");
  await page.selectOption("#widgetType", "label");
  await page.click("#add");
  const label = page.locator("#label_1 span[data-mode]");
  await label.waitFor();
  assert.equal(await label.textContent(), "文本");
  assert.equal(await page.locator("#add").innerText(), "＋ 同级");
  assert.equal(await page.locator('[name="layoutMode"]').count(), 0);
  const edit = async (name, value) => {
    const e = page.locator('[name="' + name + '"]');
    await e.fill(value);
    await e.blur();
  };
  await edit("text", "  <b>中文</b>\n第二行 ");
  await page.waitForFunction(
    () =>
      document
        .querySelector("#stage")
        .shadowRoot.querySelector("#label_1 span[data-mode]")?.textContent ===
      "  <b>中文</b>\n第二行 ",
  );
  assert.equal(await page.locator("#label_1 b").count(), 0);
  assert.deepEqual(await page.evaluate(()=>cfg(current().n).styles), {
    text: {color:"#ffffff","text-align":"left"}, container:{},
  });
  await page.click("#yaml");
  const oldLabel = "width: 240\nheight: 40\nfont_size: 16\nstyle: {color: '#aaaaaa'}\nstyles: {container: {color: '#ffffff', text-align: left}}";
  await page.fill("#fields textarea", oldLabel);
  await page.click("#props");
  assert.equal(await page.inputValue('[name="styles.text.font-size"]'),"16");
  assert.equal(await page.inputValue('[name="styles.text.color"]'),"#ffffff");
  await edit("text", "文本");
  assert.ok(await page.evaluate(()=>!!cfg(current().n).styles.container));
  await edit("styles.text.font-size", "20px");
  await edit("styles.text.font-weight", "650");
  assert.ok(await page.evaluate(()=>!cfg(current().n).style && !cfg(current().n).font_size));
  await edit("styles.container.padding", "2px");
  await page.selectOption('[name="styles.text.text-align"]', "center");
  await page.waitForFunction(()=> {
    const css=getComputedStyle(root.getElementById("label_1"));
    return css.fontWeight==="650" && css.fontSize==="20px" && css.paddingLeft==="2px";
  });
  assert.deepEqual(await page.evaluate(()=>cfg(current().n).styles), {
    text: {color:"#ffffff","text-align":"center","font-size":"20px","font-weight":"650"}, container:{padding:"2px"},
  });
  await page.selectOption('[name="long_mode"]', "dots");
  await page.waitForSelector('#label_1 span[data-mode="dots"]');
  assert.equal(
    await label.evaluate((e) => getComputedStyle(e).textAlign),
    "center",
  );
  await page.selectOption('[name="text_source"]', "template");
  await edit("text", '[[[ return "ABCDEFGHIJK".repeat(10); ]]]');
  for (const mode of ["scroll", "scroll_circular"]) {
    await page.selectOption('[name="long_mode"]', mode);
    await page.waitForFunction(
      (m) =>
        document
          .querySelector("#stage")
          .shadowRoot.querySelector('#label_1 span[data-mode="' + m + '"]')
          ?.getAnimations().length === 1,
      mode,
    );
  }
  await page.selectOption('[name="long_mode"]', "clip");
  await page.selectOption('[name="styles.text.text-overflow"]',"ellipsis");
  await page.waitForSelector('#label_1 span[data-mode="dots"]');
  await page.selectOption('[name="styles.text.text-overflow"]',"");
  await page.waitForSelector('#label_1 span[data-mode="clip"]');
  await page.selectOption('[name="text_source"]', "entity");
  assert.equal(
    await page.locator('[name="text.entity"]').inputValue(),
    "panel.theme_current",
  );
  await page.selectOption('[name="text_source"]', "css");
  await edit("text", "var(--demo, fallback)");
  await page.waitForFunction(
    () =>
      document
        .querySelector("#stage")
        .shadowRoot.querySelector('#label_1 span[data-mode="clip"]')
        ?.textContent === "fallback",
  );
  await page.click("#copy");
  assert.equal(await page.locator('[name="id"]').inputValue(), "label_2");
  await page.click("#save");
  await page.waitForSelector('#status:text("已保存")');
  await page.reload();
  await page.waitForSelector('#label_2 span[data-mode="clip"]');
  assert.equal(await label.textContent(), "fallback");
  await page.click("#preview");
  await page.waitForSelector('#status:text("实时预览已连接")');
  assert.equal(await label.textContent(), "fallback");
  await page.click("#preview");
  await testIconEscapes();
  await page.selectOption("#widgetType","textarea");
  await page.click("#addRoot");
  await page.waitForSelector("#textarea_1 .entry");
  await page.click("#props");
  await page.selectOption("[name=layer]", "top");
  await page.click("#keySettings");
  await page.fill("#keyYaml","keyboard: {height: 260, popover: false}");
  await page.click("#keyApply");
  await page.waitForSelector("#keyDialog",{state:"hidden"});
  await page.click("#save");
  await page.waitForSelector('#status:text("已保存")');
  await page.reload();
  await page.waitForSelector("#textarea_1 .entry");
  await page.click("#preview");
  await page.waitForSelector("#previewDevices:enabled");
  await page.click("#textarea_1 .entry");
  await page.waitForSelector("#__hmi_keyboard button");
  assert.equal(await page.locator("#__hmi_keyboard").evaluate(d=>d.offsetHeight),260);
  assert.equal(await page.locator("#__hmi_keyboard button[data-pop]").count(),0);
  await testFixedFlexSlots();
  await testFixedFlexSpans();
  await testFixedSlotDimensions();
  await testMixedSlotDimensions();
  await testAdaptiveRows();
  await testFixedColumnWidths();
  await testCanvasStability();
  assert.deepEqual(errors, []);
  console.log("Editor browser OK");
} finally {
  console.log((await page.locator("body").innerText().catch(()=>"")).slice(-250));
  await browser.close();
}

async function testToast(){
  await page.click("#toastSettings");
  const defaults=await page.inputValue("#toastYaml");
  await page.fill("#toastYaml",defaults.replace("#137553","#127650")
    .replace("offset_x: 0","offset_x: 64").replace("offset_y: 0","offset_y: -24"));
  await page.click("#toastApply");
  await page.waitForSelector("#toastDialog",{state:"hidden"});
  await page.click("#addRoot");
  await page.waitForSelector("#box_1");
  await page.selectOption('[name="tap_action_type"]',"toast");
  await page.selectOption('[name="tap_action.type"]',"warning");
  await page.fill('[name="tap_action.offset_x"]',"-32");
  await page.locator('[name="tap_action.offset_x"]').blur();
  await page.click("#yaml");
  assert.match(await page.inputValue("#fields textarea"),/type: warning/);
  assert.match(await page.inputValue("#fields textarea"),/offset_x: -32/);
  await page.fill("#fields textarea",`x: 440
y: 350
width: 400
height: 100
tap_action:
  - {action: toast, type: success, message: '[[[ return "Hello"; ]]]', position: center, offset_x: -32, duration: 0}
  - {action: toast, type: warning, message: Next, mode: queue, offset_y: 10, duration: 550}
  - {action: widget_disabled, target: box_2, value: false}`);
  await page.click("#addRoot");
  await page.fill("#fields textarea",`x: 20
y: 10
width: 200
height: 100
tap_action: {action: toast_close}`);
  await page.click("#preview");
  const toast=page.locator("#__hmi_toast");
  await toast.waitFor({state:"attached"});
  assert.equal(await toast.isVisible(),false);
  await page.click("#box_1");
  await toast.waitFor();
  assert.equal(await toast.textContent(),"Hello");
  assert.equal(await toast.evaluate(e=>getComputedStyle(e).backgroundColor),"rgb(18, 118, 80)");
  await page.waitForTimeout(250);
  const beneath=await page.locator("#box_1").boundingBox(), above=await toast.boundingBox();
  const scale=beneath.width/400;
  assert.ok(Math.abs(above.x+above.width/2-beneath.x-beneath.width/2+32*scale)<2);
  assert.ok(Math.abs(above.y+above.height/2-beneath.y-beneath.height/2+24*scale)<2);
  await page.click("#box_1");
  await page.click("#box_2");
  await toast.filter({hasText:"Next"}).waitFor();
  await page.waitForTimeout(250);
  const next=await toast.boundingBox();
  assert.ok(Math.abs(next.x+next.width/2-beneath.x-beneath.width/2-64*scale)<2);
  assert.ok(Math.abs(next.y+next.height-beneath.y-beneath.height/2-370*scale)<2);
  await toast.waitFor({state:"hidden"});
  await page.click("#preview");
  await page.click("#toastSettings");
  await page.fill("#toastYaml",`toast:
  width: auto
  height: auto
  min_width: 140
  max_width: 270
  min_height: 48
  max_height: 96
  styles:
    container: {padding: 8px 20px}`);
  await page.click("#toastApply");
  await page.waitForSelector("#toastDialog",{state:"hidden"});
  await page.click("#preview");
  await page.waitForSelector("#previewTheme:enabled");
  await page.click("#box_1");
  await toast.waitFor();
  assert.deepEqual(await toast.evaluate(d=>[d.offsetWidth,d.offsetHeight]),[140,48]);
  const dimensions=await page.evaluate(()=>{
    const box=root.getElementById("__hmi_toast");
    return ["Some more words","First\nSecond","A very long message ".repeat(20),"OK"].map(message=>{
      preview.toast({message,kind:0,position:1,offset:0,offset_x:0,offset_y:0},new Map());
      return [box.offsetWidth,box.offsetHeight];
    });
  });
  assert.ok(dimensions[0][0]>140 && dimensions[0][0]<=270);
  assert.ok(dimensions[1][1]>48);
  assert.deepEqual(dimensions.slice(2),[[270,96],[140,48]]);
  console.log("Toast preview OK");
  await page.click("#preview");
}
async function testKeyboard(){
  await page.selectOption("#widgetType","textarea");
  await page.click("#addRoot");
  await page.waitForSelector("#textarea_1 .entry");
  const alignField='[name="styles.text.default.align-self"]';
  assert.equal(await page.inputValue(alignField),"center");
  for(const pos of ["end","start","center"]){
    await page.selectOption(alignField,pos);
    await page.waitForFunction(pos=>{
      const e=document.getElementById("stage").shadowRoot.querySelector("#textarea_1 .entry");
      if(!e)return false;
      const parent=e.parentNode,style=getComputedStyle(parent);
      const top=e.offsetTop-parseFloat(style.paddingTop);
      const bottom=parent.clientHeight-e.offsetTop-e.offsetHeight-parseFloat(style.paddingBottom);
      return top+bottom>2 && Math.abs(pos==="center"?top-bottom:pos==="start"?top:bottom)<=1;
    },pos,{timeout:4000});
  }
  await page.click("#keySettings");
  await page.click("#keyApply");
  await page.waitForSelector("#keyDialog",{state:"hidden"});
  await page.click("#yaml");
  await page.fill("#fields textarea",`x: 30
y: 660
width: 330
height: 60
keyboard: {enter_key: next}
on_change: {action: set-css-variable, variable: --typed, value: '[[[ return trigger.text; ]]]'}`);
  await page.click("#addRoot");
  await page.fill("#fields textarea",`x: 400
y: 50
width: 320
height: 55
password: true
placeholder: Password
expose_password: true
keyboard: {mode: number}
on_change: {action: set-css-variable, variable: --wifi-password, scope: session, value: '[[[ return trigger.text; ]]]'}`);
  await page.click("#addRoot");
  await page.fill("#fields textarea","x: 400\ny: 180\ntext: {entity: panel.dark_end}\nkeyboard: {mode: number}");
  await page.selectOption("#widgetType","button");
  await page.click("#addRoot");
  await page.fill("#fields textarea","x: 50\ny: 160\ntext: Login\ndisabled: true");
  await page.selectOption("#widgetType","pinpad");
  await page.click("#addRoot");
  await page.waitForSelector("#pinpad_1 button");
  await page.fill("#fields textarea",`x: 840
y: 50
width: 340
height: 390
password_id: admin
length: 4
on_error: {action: widget_disabled, target: textarea_1, value: '[[[ return true; ]]]'}
on_success:
  - {action: widget_disabled, target: button_1, value: false}
  - {action: widget_disabled, target: textarea_1, value: false}
  - {action: show-keyboard, target: textarea_1}`);
  await page.waitForSelector("#pinpad_1 .dot:nth-child(4):last-child");
  assert.match(await page.locator('#widgetType option[value="pinpad"]').textContent(),/加密数字密码键盘/);
  assert.equal(await page.locator('#widgetType option[value="numpad"]').count(),0);
  await page.click("#keySettings");
  await page.click("#keyDialog summary");
  await page.fill("#pinNew","0123");
  await page.fill("#pinAdmin","integration-password");
  page.once("dialog",d=>d.accept());
  await page.click("#pinForm button:first-of-type");
  await page.waitForSelector('#keyError:text("已保存")');
  await page.click("#keyCancel");
  await page.click("#preview");
  await page.waitForSelector("#previewDevices:enabled");
  const entry=page.locator("#textarea_1 .entry"), kb=page.locator("#__hmi_keyboard");
  const key=name=>kb.getByRole("button",{name,exact:true}).click();
  assert.equal(await entry.evaluate(el=>getComputedStyle(el).userSelect),"text");
  await entry.click();
  await key("Shift");await key("Q");await key("a");
  assert.equal(await entry.inputValue(),"Qa");
  await key("123");await key("5");await key("ABC");await key("Del");
  assert.equal(await entry.inputValue(),"Qa");
  await key("Del");await key("Next");
  await key("3");
  assert.equal(await page.inputValue("#textarea_2 .entry"),"3");
  assert.equal(await page.getAttribute("#textarea_2 .entry","type"),"password");
  await page.waitForFunction(()=>getComputedStyle(document.getElementById("stage").shadowRoot.querySelector("#textarea_2")).getPropertyValue("--wifi-password").trim()==="3");
  await key("Hide");await kb.waitFor({state:"hidden"});
  const password=page.locator("#textarea_2 .entry");
  assert.equal(await password.inputValue(),"3");
  const clock=page.locator("#textarea_3 .entry");
  await clock.click();
  assert.equal(await clock.inputValue(),"0700");
  await clock.fill("2560");
  await clock.press("Enter");
  await kb.waitFor({state:"hidden"});
  await clock.click();
  assert.equal(await clock.inputValue(),"0700");
  await clock.fill("9999");
  await key("Hide");
  await page.selectOption("#visMode","off");
  await password.waitFor({state:"hidden"});
  await page.selectOption("#visMode","auto");
  await password.waitFor();
  assert.equal(await password.inputValue(),"");
  assert.ok(await password.evaluate(e=>e.matches(":placeholder-shown")));
  assert.equal(await entry.inputValue(),"Q");
  assert.equal(await clock.inputValue(),"0700");
  assert.equal(await password.evaluate(e=>getComputedStyle(e).getPropertyValue("--wifi-password").trim()),"3");
  const padBusy = page.locator("#pinpad_1");
  const waitBar=padBusy.locator(".pin-wait");
  assert.equal(await waitBar.isVisible(),false);
  await padBusy.evaluate(el => {
    const obs = new MutationObserver(() => {
      const track = el.querySelector(".pin-wait");
      if (el.ariaBusy !== "true" || track.hidden) return;
      const anim=track.lastElementChild.getAnimations()[0];
      const timing=anim?.effect.getTiming();
      if (timing?.direction==="alternate" && timing.iterations===Infinity &&
          !el.querySelector(".dot").getClientRects().length && track.offsetWidth===72) {
        el.dataset.sawProgress = "yes";
        obs.disconnect();
      }
    });
    obs.observe(el,{attributes:true,attributeFilter:["aria-busy"]});
  });
  for(const k of "9999")await page.locator("#pinpad_1").getByRole("button",{name:k,exact:true}).click();
  await page.waitForSelector("#pinpad_1 .dot.error");
  assert.equal(await padBusy.getAttribute("data-saw-progress"),"yes");
  assert.equal(await padBusy.getAttribute("aria-busy"),"false");
  assert.equal(await waitBar.isVisible(),false);
  assert.equal(await waitBar.evaluate(el=>el.lastElementChild.getAnimations().length),0);
  await page.waitForSelector("#textarea_1 .entry:disabled");
  for(const k of "0123")await page.locator("#pinpad_1").getByRole("button",{name:k,exact:true}).click();
  await kb.waitFor({state:"visible"});
  assert.equal(await kb.count(),1);
  assert.equal(await page.locator('#button_1 button').isDisabled(),true);
  await key("Hide");await kb.waitFor({state:"hidden"});
  await page.click("#preview");
  console.log("Keyboard preview OK");
}

async function testIconEscapes() {
  const icon = String.fromCodePoint(0xf16be);
  const escaped = 'text: "\\U000F16BE"';
  const source = page.locator("#fields textarea");
  const select = async id => {
    await page.click('#tree [data-id="' + id + '"] .tree-item');
    await page.click("#yaml");
  };
  await select("label_1");
  await source.fill("width: 240\nheight: 40\n" + escaped);
  await page.click("#props");
  assert.equal(await page.inputValue("[name=text]"), icon);
  // A nested property forces the full YAML writer instead of in-place substitution.
  await page.fill('[name="styles.text.font-size"]', "21px");
  await page.locator('[name="styles.text.font-size"]').blur();
  await page.click("#yaml");
  assert.ok((await source.inputValue()).includes(escaped));
  await select("label_2");
  await source.fill("width: 230\nheight: 40\ntext: " + icon + " # old");
  await page.click("#save");
  await page.waitForSelector('#status:text("已保存")');
  await page.reload();
  await page.waitForSelector("#label_2 span[data-mode]");
  assert.doesNotMatch(await page.innerText("#rev"), /未保存/);
  for (const id of ["label_1", "label_2"]) {
    await select(id);
    const text = await source.inputValue();
    assert.ok(text.includes(escaped), text);
    if (id === "label_2") assert.ok(text.endsWith(" # old"));
    assert.equal(await page.locator("#"+id+" span[data-mode]").textContent(), icon);
  }
  const result = await page.evaluate(icon => {
    const mixed = '中文 😀 "' + icon + '"\\path\n' + String.fromCodePoint(0xe123);
    const tree = {rows:[[{text:icon, text2:mixed}]],literal:"\\U000F16BE"};
    const dumped = Y.dump(tree);
    const old = "rows: [[{text: '" + icon + "', text2: \"前" + icon + "后\"}]] # " + icon +
      "\ncode: |-\n  [[[ return '" + icon + "'; ]]]\n";
    const restored = Y.readable(old);
    return {dumped, restored, old, ok:JSON.stringify(Y.load(dumped))===JSON.stringify(tree) &&
      JSON.stringify(Y.load(restored))===JSON.stringify(Y.load(old)) && Y.readable(restored)===restored};
  }, icon);
  assert.ok(result.ok, result.dumped);
  assert.ok(result.dumped.includes(escaped) && result.dumped.includes("\\uE123") && !result.dumped.includes(icon));
  assert.ok(result.restored.includes(escaped) && result.restored.includes('text2: "前\\U000F16BE后"'));
  assert.equal(result.restored.slice(result.restored.indexOf("#")), result.old.slice(result.old.indexOf("#")));
}

async function testWidgetClipboard() {
  await page.waitForSelector("#widgetType option",{state:"attached"});
  const item = id => page.locator('#tree .tree-row[data-id="'+id+'"] .tree-item');
  const source = await page.evaluate(()=>{
    const box=(id,children=[],yaml="width: 240\nheight: 120")=>({uid:id,id,type:"blank",yaml,children});
    const inner=box("clip_inner",[box("clip_target",[],"width: 60\nheight: 30")],
      "name: clip_target\nwidth: 120\nheight: 60\ntap_action:\n"+
      "  - {action: widget_disabled, target: clip_target, value: true}\n"+
      "  - {action: widget_disabled, target: clip_external, value: false}");
    doc.children=[box("clip_source",[inner]),box("clip_external",[],"x: 350\nwidth: 300\nheight: 180")];
    const close={uid:"clip_close",id:"clip_close",type:"button",
      yaml:"x: 350\ny: 20\nwidth: 90\nheight: 48\ntext: Close\ntap_action: {action: close-popup, popup: clip_dialog}"};
    doc.popups=[{uid:"clip_dialog",id:"clip_dialog",type:"popup",yaml:"layer: top",children:[close]}];
    selected="clip_source";raw=false;update();
    return JSON.stringify(doc.children[0]);
  });
  await page.waitForSelector("#clip_source > #clip_inner > #clip_target");
  await item("clip_source").click();
  await page.keyboard.press("Control+c");
  await page.click("#popupTab");
  await item("clip_dialog").click();
  // The search box and the YAML editor retain native clipboard shortcuts.
  const nativeKeys = selector=>page.locator(selector).evaluate(el=>{
    el.focus();
    return ["c","v"].map(key=>el.dispatchEvent(new KeyboardEvent("keydown",
      {key,ctrlKey:true,cancelable:true,bubbles:true})));
  });
  assert.deepEqual(await nativeKeys("#treeSearch"),[true,true]);
  await page.click("#yaml");
  assert.deepEqual(await nativeKeys("#fields textarea"),[true,true]);
  await page.click("#props");
  assert.equal(await page.evaluate(()=>doc.popups[0].children.length),1);
  await item("clip_dialog").click();
  await page.keyboard.press("Control+v");
  const checkCopy=async parent=>{
    const [id,inner,target,refs,name,owner,unique,original]=await page.evaluate(()=>{
      const {n,p}=current(),inner=n.children[0],target=inner.children[0];
      const all=entries().map(e=>e.n);
      return [n.id,inner.id,target.id,cfg(inner).tap_action.map(a=>a.target),cfg(inner).name,p.id,
        ["id","uid"].every(k=>new Set(all.map(n=>n[k])).size===all.length),JSON.stringify(doc.children[0])];
    });
    assert.equal(owner,parent);
    assert.deepEqual(refs,[target,"clip_external"]);
    assert.equal(name,"clip_target");
    assert.ok(unique);
    assert.equal(original,source);
    await page.waitForSelector(`#${parent} > #${id} > #${inner} > #${target}`);
    return id;
  };
  const first=await checkCopy("clip_dialog");
  await page.click("#pasteTree");
  const second=await checkCopy("clip_dialog");
  assert.notEqual(first,second);
  await page.click("#undo");
  await page.waitForSelector("#"+second,{state:"detached"});
  await page.click("#redo");
  assert.equal(await checkCopy("clip_dialog"),second);
  await item(first).click();
  await page.click("#copyTree");
  await page.click("#treeTab");
  await item("clip_external").click();
  await page.click("#pasteTree");
  await checkCopy("clip_external");
  // Popup roots stay in their own layer. A rejected paste must not consume
  // the clipboard, modify the document or add a spurious undo step.
  await page.click("#popupTab");
  await item("clip_dialog").click();
  await page.click("#copyTree");
  await page.click("#treeTab");
  await item("clip_external").click();
  const before=await page.evaluate(()=>[snapshot(),back.length]);
  await page.keyboard.press("Control+v");
  assert.deepEqual(await page.evaluate(()=>[snapshot(),back.length]),before);
  await page.click("#popupTab");
  await page.click("#pasteTree");
  const [dialog,close,ref,original,count]=await page.evaluate(()=>{
    const [a,b]=doc.popups;
    return [b.id,b.children[0].id,cfg(b.children[0]).tap_action.popup,
      cfg(a.children[0]).tap_action.popup,b.children.length];
  });
  assert.notEqual(dialog,"clip_dialog");
  assert.notEqual(close,"clip_close");
  assert.equal(ref,dialog);
  assert.equal(original,"clip_dialog");
  assert.equal(count,3);
  await page.waitForSelector("#"+dialog+" > #"+close);
  // A copied navigation matrix must not compete with the original owner.
  await page.click("#treeTab");
  await page.evaluate(()=>{
    doc.css=":root{--clip-tab:a;}";
    doc.cssTabs=[];
    const node=(id,type,yaml)=>({id,uid:id,type,yaml});
    const panel=node("tab_panel","blank","width: 400\nheight: 240");
    panel.children=[
      node("page_a","blank","visibilityGroup: slides\nvisibilityMode: exclusive\nshow_container: {variable: --clip-tab, equals: a}"),
      node("tab_owner","buttonmatrix","page_group: slides\none_checked: true\nchecked_button: var(--clip-tab)\nrows: [[{id: a, text: A}]]")
    ];
    doc.children=[panel,node("slot","blank","x: 500\nwidth: 200\nheight: 90\nlayoutMode: flex\nlayout: {slots: {compact: false, rows: 1, columns: 1}}")];
    doc.popups=[];
    selected=panel.uid;
    update();
  });
  await page.waitForSelector("#tab_owner[data-guide]");
  await page.click("#copy");
  const [group,owner,old,nav]=await page.evaluate(()=>{
    const [a,b]=current().n.children;
    return [cfg(a).visibilityGroup,cfg(b).page_group,cfg(doc.children[0].children[1]).page_group,b.id];
  });
  assert.equal(group,owner);
  assert.notEqual(group,old);
  assert.equal(old,"slides");
  await page.waitForSelector("#"+nav+"[data-guide]");
  await item("tab_owner").click();
  await page.click("#copyTree");
  await item("slot").click();
  await page.click("#pasteTree");
  const single=await page.evaluate(()=>current().n.id);
  await page.waitForSelector("#slot > #"+single);
  assert.equal(await page.evaluate(()=>cfg(current().n).page_group),undefined);
  const full=await page.evaluate(()=>[snapshot(),back.length]);
  await page.click("#pasteTree");
  assert.deepEqual(await page.evaluate(()=>[snapshot(),back.length]),full);
  assert.match(await page.innerText("#status"),/槽位已满/);
  console.log("Widget clipboard cross-tree snapshots, repeated paste, ID references and native shortcuts OK");
}

async function testPopups() {
  const row = id => page.locator('#tree .tree-row[data-id="'+id+'"]');
  await page.click("#addRoot");
  await page.click("#yaml");
  await page.fill("#fields textarea", "x: 20\ny: 20\nwidth: 150\nheight: 120\ntap_action: {action: open-popup, popup: popup_1}");
  await page.click("#props");
  await row("box_1").locator(".tree-eye").click();
  await page.click("#popupTab");
  assert.equal(await row("box_1").count(),0);
  await page.click("#addRoot");
  await page.waitForSelector("#popup_1");
  assert.equal(await page.locator("#box_1").evaluate(d=>getComputedStyle(d).visibility),"hidden");
  assert.deepEqual(await page.locator("#popup_1").evaluate(d=>[d.offsetLeft,d.offsetTop,d.offsetWidth,d.offsetHeight]),[390,250,500,300]);
  const at = async (x,y)=>page.waitForFunction(([x,y])=>{
    const d=root.getElementById("popup_1");
    return d?.offsetLeft===x && d.offsetTop===y;
  },[x,y]);
  const position = async (key,value)=>{
    await page.fill('#fields [name="'+key+'"]',value);
    await page.press('#fields [name="'+key+'"]',"Tab");
  };
  await position("x","25%");
  await position("y","80");
  await at(70,80);
  await position("x","33%");
  await position("width","501");
  await at(172,80);
  await position("x","25%");
  await position("y","50%");
  await position("width","600");
  await at(20,250);
  await position("x","50%");
  await at(340,250);
  await page.click("button:text('铺满屏幕')");
  await page.waitForFunction(()=>root.getElementById("popup_1").offsetWidth===1280 && root.querySelector("[data-mask-for]").hidden);
  await page.click("button:text('恢复默认尺寸和位置')");
  await position("x","50%");
  await position("y","50%");
  await page.check("[name=close_on_mask]");
  await page.fill('[name="mask.blur"]',"8");
  await page.click("#add");
  await page.waitForSelector("#popup_1 > #box_2");
  await page.click("#yaml");
  await page.fill("#fields textarea", "name: 网络设置入口\nwidth: 120\nheight: 60\ntap_action: {action: set-css-variable, scope: session, variable: --modal, value: next}");
  await page.click("#props");
  await row("popup_1").locator(".tree-eye").click();
  await page.waitForSelector('[data-mask-for="popup_1"]',{state:"hidden"});
  assert.equal(await page.isVisible("#box_1"),false);
  await row("popup_1").locator(".tree-eye").click();
  await row("popup_1").locator(".tree-fold").click();
  assert.equal(await row("box_2").count(),0);
  await page.click("#treeTab");
  await page.click("#popupTab");
  assert.equal(await row("box_2").count(),0);
  const search = page.locator("#treeSearch");
  const matches = page.locator("#treeSearchList [role=option]");
  await search.fill("BOX_");
  assert.equal(await matches.count(), 2);
  assert.match(await matches.first().innerText(), /容器树/);
  assert.match(await matches.last().innerText(), /弹窗层 › /);
  await search.press("ArrowDown");
  assert.equal(await matches.last().getAttribute("aria-selected"), "true");
  await search.press("ArrowUp");
  await search.press("Enter");
  assert.equal(await row("box_1").locator(".tree-item.active").count(), 1);
  await search.fill("设置入");
  assert.match(await matches.innerText(), /网络设置入口/);
  await matches.click();
  assert.equal(await page.getAttribute("#popupTab", "aria-selected"), "true");
  assert.equal(await row("box_2").locator(".tree-item.active").count(), 1);
  await row("popup_1").locator(".tree-fold").click();
  await page.click("#addRoot");
  await page.waitForSelector("#popup_2");
  await page.click("#yaml");
  await page.fill("#fields textarea", `show_container: '[[[ return cssVar("--modal", "off") === "next"; ]]]'
enterEffect: fade
enterDuration: 80
exitEffect: zoom
exitDuration: 80
mask: {opacity: 0, blur: 5}
tap_action: {action: close-popup}`);
  await page.click("#props");
  await page.selectOption("#widgetType","slider");
  await page.click("#add");
  await page.waitForSelector("#popup_2 > #slider_1");
  await row("popup_2").locator(".tree-item").dragTo(row("popup_1"), {targetPosition:{x:65,y:2}});
  assert.deepEqual(await page.evaluate(()=>doc.popups.map(p=>p.id)),["popup_2","popup_1"]);
  await page.click("#treeTab");
  assert.equal(await row("popup_1").count(),0);
  await page.waitForSelector("#popup_2",{state:"detached"});
  await page.click("#popupTab");
  await row("popup_1").locator(".tree-item").click();
  await page.click("#preview");
  await page.waitForSelector("#previewTheme:enabled");
  await page.waitForSelector("#popup_1 > #box_2");
  assert.equal(await page.isVisible("#box_1"),true);
  await page.click("#preview");
  await page.waitForSelector("#popup_1[data-guide]");
  assert.equal(await page.isVisible("#box_1"),false);
  await page.click("#preview");
  await page.waitForSelector("#previewTheme:enabled");
  await page.waitForSelector("#popup_1 > #box_2");
  await page.click("#previewReset");
  await page.waitForSelector("#previewTheme:enabled");
  await page.waitForSelector("#popup_1",{state:"hidden"});
  await page.waitForSelector("#status:text('实时预览')");
  await page.click("#box_1");
  await page.waitForSelector("#popup_1 > #box_2");
  await at(390,250);
  const mask=page.locator('[data-mask-for="popup_1"]');
  assert.equal(await mask.evaluate(m=>getComputedStyle(m).backdropFilter),"blur(8px)");
  await mask.click({position:{x:10,y:10}});
  await page.waitForSelector("#popup_1",{state:"hidden"});
  await mask.waitFor({state:"hidden"});
  await page.click("#box_1");
  await page.click("#box_2");
  await page.waitForSelector("#popup_2");
  await page.waitForSelector("#popup_1",{state:"hidden"});
  const other=page.locator('[data-mask-for="popup_2"]');
  await other.click({position:{x:10,y:10}});
  await page.waitForFunction(()=>!preview.active.size);
  assert.ok(await page.isVisible("#popup_2"));
  assert.ok(await mask.isHidden());
  await page.click("#popup_2");
  await page.waitForSelector("#popup_2",{state:"hidden"});
  await other.waitFor({state:"hidden"});
  await page.click("#box_1");
  await page.waitForSelector("#popup_1");
  assert.ok(await other.isHidden());
  // Sample the preview scheduler at deterministic times, without real-time
  // sleeps or relying on how quickly Chromium sends click events.
  const phases = await page.evaluate(()=>{
    const start=performance.now(), d=root.getElementById("popup_1");
    const sample=()=>[!!d.getClientRects().length, d.popupMask.shield.hidden, preview.maskValue[4]];
    const set=(value,t)=>preview.commit({popup_1:{value}},"auto",start+t);
    const samples=[];
    set(false,0);
    samples.push(sample());
    preview.tick(start+60);
    samples.push(sample());
    set(true,60);
    samples.push(sample());
    preview.tick(start+180);
    samples.push(sample());
    set(false,180);
    preview.tick(start+300);
    samples.push(sample());
    return samples;
  });
  assert.deepEqual(phases,[[false,false,8],[false,false,4],[false,false,4],[true,false,8],[false,true,0]]);
  assert.deepEqual(await page.evaluate(()=>{
    const start=performance.now()+1000, meter=root.getElementById("slider_1");
    const sample=t=>{
      preview.tick(start+t);
      const dialog=root.getElementById("popup_2");
      return [getComputedStyle(meter).visibility, meter.offsetWidth>0, Number(getComputedStyle(dialog).opacity)<1];
    };
    preview.commit({popup_2:{value:true}},"auto",start);
    const result=[sample(160),sample(210)];
    preview.commit({popup_2:{value:false}},"auto",start+220);
    result.push(sample(260));
    preview.commit({popup_2:{value:true}},"auto",start+260);
    result.push(sample(270),sample(500));
    return result;
  }),[["visible",true,true],["visible",true,false],["visible",true,true],["visible",true,true],["visible",true,false]]);
  await page.reload();
}
async function testLayers() {
  await page.waitForSelector("#widgetType option", { state: "attached" });
  for (const [layer, z] of [["top",-100], ["main",0], ["bottom",100]]) {
    await page.click("#addRoot");
    await page.click("#yaml");
    await page.fill("#fields textarea", "x: 10\ny: 10\nz: " + z + (layer === "bottom" ? "\ntop: true" : ""));
    await page.click("#props");
    if (layer === "bottom") assert.equal(await page.inputValue("[name=layer]"), "top");
    await page.selectOption("[name=layer]", layer);
  }
  assert.equal(await page.evaluate(() => cfg(current().n).top), undefined);
  for (const live of [false, true]) {
    if (live) {
      await page.click("#preview");
      await page.waitForSelector("#status:text('实时预览')");
    }
    await page.waitForSelector('#box_3[data-layer="bottom"]');
    const order = await page.locator("#box_3").evaluate(el => {
      const r = el.getBoundingClientRect();
      return el.getRootNode().elementsFromPoint(r.x+10, r.y+10)
        .map(e=>e.dataset.layer).filter(Boolean);
    });
    assert.deepEqual(order, ["top", "main", "bottom"]);
  }
  await page.reload();
}
async function testButton(){
  if(process.env.HMI_RESOURCE_IMPORT){
    await page.click("#assets");
    await page.fill("#assetYaml","resources:\n  still: {path: still.svg}");
    await page.click("#assetApply");
    await page.waitForSelector("#assetDialog",{state:"hidden"});
  }
  await page.selectOption("#widgetType","button");
  await page.click("#add");
  const b=page.locator("#button_1 button");
  await b.waitFor();
  assert.match(await b.textContent(),/按钮/);
  await page.fill('[name="text4"]',"four");
  await page.locator('[name="text4"]').blur();
  await page.waitForFunction(()=>root.querySelector('#button_1 [data-run="text4"]')?.textContent==="four");
  await page.fill('[name="text3"]',"unit");
  await page.locator('[name="text3"]').blur();
  await page.waitForFunction(()=>root.querySelector('#button_1 [data-run="text3"]')?.textContent==="unit");
  await page.fill('[name="text2"]',"42");
  await page.locator('[name="text2"]').blur();
  await page.waitForFunction(()=>root.querySelector('#button_1 [data-run="text2"]')?.textContent==="42");
  if(process.env.HMI_RESOURCE_IMPORT){
    await page.selectOption('[name="image.src"]',"still");
    await b.locator("[data-asset]").waitFor();
    await page.click("#yaml");
    await page.fill("#fields textarea",`width: 200
height: 80
text: Title
text2: Value
text3: Unit
text4: Info
image: {src: still, width: 32, height: 32}
line: {direction: vertical, length: 36}
layout_item: {image: icon, text: title, text2: value, text3: unit, text4: info, line: divider}
styles:
  image: {default: {background: '#123456', padding: 2px, border: '1px solid #456789'}}
  text3: {default: {background-color: red, width: 52px, border-radius: 6px, padding: 0px 3px}}
  line: {default: {stroke-width: 3px, stroke: '#ef4411', padding: 2px, background: '#112233'}}
  layout:
    display: grid
    grid-template-columns: 48px 8px 1fr 56px
    grid-template-rows: 1fr 1fr
    grid-template-areas: '"icon divider title info" "icon divider value unit"'`);
    await page.waitForFunction(()=>root.querySelector('#button_1 [data-run="text2"]')?.textContent==="Value");
    const icon=await b.locator("[data-asset]").boundingBox();
    const title=await b.locator('[data-run="text"]').boundingBox();
    const value=await b.locator('[data-run="text2"]').boundingBox();
    const unit=await b.locator('[data-run="text3"]').boundingBox();
    assert.deepEqual(await b.locator('[data-part-box="image"]').evaluate(n=>[n.offsetWidth,n.offsetHeight,getComputedStyle(n).backgroundColor]),[38,38,"rgb(18, 52, 86)"]);
    assert.deepEqual(await b.locator('[data-run="text3"]').evaluate(n=>[n.offsetWidth,getComputedStyle(n).backgroundColor]),[52,"rgb(255, 0, 0)"]);
    assert.equal(await b.locator('[data-part-box="line"]').evaluate(n=>n.offsetWidth),7);
    const divider=b.locator('[data-run="line"]');
    assert.deepEqual(await divider.evaluate(el=>[el.offsetWidth,el.offsetHeight,getComputedStyle(el).stroke,el.querySelector("polyline").getAttribute("points")]),[3,36,"rgb(239, 68, 17)","1,0 1,36"]);
    const info=await b.locator('[data-run="text4"]').boundingBox();
    assert.ok(info.x>title.x && info.y<unit.y);
    assert.ok(unit.x>value.x && Math.abs(unit.y-value.y)<1);
    assert.ok(icon.x<title.x && title.y<value.y && title.y<icon.y && icon.y<value.y);
  } else {
    await page.click("#yaml");
  }
  await page.fill("#fields textarea",`width: 180
height: 64
text: Title
text2: Status
text3: '[[[ return "OK"; ]]]'
checkable: true
text4: '[[[ return "1"; ]]]'
layout_item: {text2: {order: -1}, text3: {order: -2}, text4: {order: -3}}
styles:
  layout: {display: flex, gap: 6px}
  container:
    checked: {background-color: '[[[ return "#123456"; ]]]'}
  text2:
    checked: {color: '[[[ return "#00ff00"; ]]]'}`);
  await page.locator("#fields textarea").blur();
  await page.click("#preview");
  await page.waitForSelector('#status:text("实时预览")');
  await b.click();
  assert.equal(await b.getAttribute("aria-pressed"),"true");
  assert.equal(await b.evaluate(n=>getComputedStyle(n).backgroundColor),"rgb(18, 52, 86)");
  const secondary=b.locator('[data-run="text2"]');
  assert.equal(await secondary.evaluate(n=>getComputedStyle(n).color),"rgb(0, 255, 0)");
  assert.ok((await b.locator('[data-run="text4"]').boundingBox()).x<(await b.locator('[data-run="text3"]').boundingBox()).x);
  assert.ok((await b.locator('[data-run="text3"]').boundingBox()).x<(await secondary.boundingBox()).x);
  assert.ok((await secondary.boundingBox()).x<(await b.locator('[data-run="text"]').boundingBox()).x);
  await page.reload();
}
async function testDropdown(){
  const host=page.locator("#dropdown_1"), layer=page.locator('[data-dropdown="dropdown_1"]');
  const list=layer.locator('[role=listbox]');
  const event=name=>page.waitForResponse(r=>r.url().endsWith("/actions/preview") &&
    r.request().postDataJSON()?.dropdown?.event===name).then(r=>{
      assert.equal(r.status(),200);
      return r.request().postDataJSON().dropdown;
    });
  const start=async yaml=>{
    await page.fill("#fields textarea",yaml);
    await page.click("#preview");
    await page.waitForSelector('#status:text("实时预览")');
  };
  await page.selectOption("#widgetType","dropdown");
  await page.click("#add");
  await host.waitFor();
  assert.equal(await page.inputValue("[name=_source]"),"固定列表");
  await page.fill("[name=_optionId]","auto");
  await page.fill("[name=_optionText]","自动调节");
  await page.locator("#fields .matrix-tools").getByText("应用",{exact:true}).click();
  assert.deepEqual(await page.evaluate(()=>cfg(current().n).options[0]),{id:"auto",text:"自动调节"});
  await page.check("[name=_expanded]");
  await list.waitFor();
  assert.equal(await list.locator('[role=option]').count(),4);
  assert.equal(await list.locator('[data-option=auto]').innerText(),"自动调节");
  assert.equal(await page.evaluate(()=>cfg(current().n)._expanded),undefined);
  await page.uncheck("[name=_expanded]");
  await page.click("#yaml");
  await start(`x: 50
y: 690
width: 190
height: 50
row_height: 46
visible_rows: 2
list_width: 240
placeholder: 请选择风速
options: [自动, 低风, 中风, 高风, 强力]
styles:
  container:
    opened: {background: '#123456'}
  list:
    default: {background: '#ffffff', padding: 2px}
  items:
    selected: {background: '#245bea'}
symbol: {opened: ↑, closed: ↓}
on_open: {action: none}
on_change: {action: none}
on_close: {action: none}`);
  await host.locator('[data-part=text]:text("请选择风速")').waitFor();
  const opened=event("open");
  await host.click();
  assert.equal((await opened).from.index,-1);
  await list.waitFor();
  assert.equal(await list.getAttribute("data-direction"),"top");
  assert.equal(await list.evaluate(el=>el.offsetWidth),240);
  assert.equal(await host.evaluate(el=>getComputedStyle(el).backgroundColor),"rgb(18, 52, 86)");
  assert.equal(await host.locator("[data-part=indicator]").innerText(),"↑");
  await list.locator('[data-scrollbar=y]').waitFor();
  const box=await list.boundingBox();
  await page.mouse.move(box.x+15,box.y+box.height*.85);
  await page.mouse.down();
  await page.mouse.move(box.x+15,box.y+box.height*.15,{steps:5});
  await page.mouse.up();
  assert.ok(await list.evaluate(el=>el.scrollTop>0));
  const scroll=await list.evaluate(el=>el.scrollTop);
  await page.evaluate(()=>variableSurfaces.get(root.getElementById("dropdown_1"))());
  assert.equal(await list.evaluate(el=>el.scrollTop),scroll);
  assert.equal(await host.getAttribute("data-selected"),"");
  const chosen=event("change"), closed=event("close");
  await list.locator('[data-option="强力"]').click();
  const change=await chosen;
  assert.equal(change.from.index,-1);
  assert.equal(change.to.id,"强力");
  assert.equal((await closed).source,"select");
  await layer.waitFor({state:"detached"});
  assert.equal(await host.getAttribute("data-selected"),"强力");
  await host.click();
  await list.locator('[aria-selected=true]').waitFor();
  assert.equal(await list.locator('[aria-selected=true]').evaluate(el=>getComputedStyle(el).backgroundColor),"rgb(36, 91, 234)");
  const outside=event("close");
  await layer.click({position:{x:6,y:6}});
  assert.equal((await outside).source,"outside");
  await layer.waitFor({state:"detached"});
  await page.reload();
  await page.selectOption("#widgetType","dropdown");
  await page.click("#add");
  page.once("dialog",d=>d.accept());
  await page.selectOption('[name="_source"]',"数值范围");
  await page.waitForSelector('[name="range.min"]');
  await page.click("#yaml");
  await start(`range: {min: 20, max: 25, step: 0.5}
selected: '[[[ return 23; ]]]'
optimistic: true
sync_timeout: 500
close_on_select: false
show_scrollbar: false
list_animation: {enterEffect: zoom, exitEffect: none}
on_change: {action: none}`);
  await host.click();
  assert.equal(await host.getAttribute("data-selected"),"23.0");
  const numeric=event("change");
  await list.locator('[data-option="23.5"]').click();
  assert.equal((await numeric).to.id,"23.5");
  assert.equal(await host.getAttribute("data-selected"),"23.5");
  await page.waitForFunction(()=>root.getElementById("dropdown_1")?.dataset.selected==="23.0");
  assert.ok(await list.isVisible());
  assert.ok(await list.locator('[data-scrollbar=y]').isHidden());
  await page.evaluate(()=>applyBindings({"dropdown_1/disabled":{value:true}},new Map()));
  await layer.waitFor({state:"detached"});
  assert.equal(await host.getAttribute("aria-disabled"),"true");
  await page.reload();
  await page.selectOption("#widgetType","dropdown");
  await page.click("#add");
  page.once("dialog",d=>d.accept());
  await page.selectOption('[name="_source"]',"动态列表");
  await page.waitForSelector('[name="items_path"]');
  await page.click("#yaml");
  await start(`entity: panel.wifi_scan
items_path: entity.attributes.networks
common_row:
  id: '[[[ return item.ssid; ]]]'
  text: '[[[ return item.ssid; ]]]'
selected: Lobby
on_change: {action: none}`);
  await host.click();
  const dyn=event("change");
  await list.locator('[data-option="Guest"]').click();
  assert.equal((await dyn).from.id,"Lobby");
  assert.equal(await host.getAttribute("data-selected"),"Guest");
  await layer.waitFor({state:"detached"});
  await host.click();
  await list.waitFor();
  await page.evaluate(()=>applyBindings({
    "dropdown_1/roller_id_0":{value:""},
    "dropdown_1/roller_id_1":{value:""}
  },new Map()));
  await layer.waitFor({state:"detached"});
  await host.locator('[data-part=text]:text("暂无选项")').waitFor();
  await host.click();
  assert.equal(await host.getAttribute("aria-expanded"),"false");
  await page.reload();
  if(process.env.HMI_RESOURCE_IMPORT) {
    await page.click("#assets");
    await page.fill("#assetYaml","resources:\n  mdi: {path: mdi.ttf}");
    await page.click("#assetApply");
    await page.waitForSelector("#assetDialog",{state:"hidden"});
    await page.selectOption("#widgetType","dropdown");
    await page.click("#add");
    await host.waitFor();
    await page.click("#yaml");
    await start(String.raw`width: 70
height: 50
row_height: 40
placeholder: "\U000F146D"
symbol: {enabled: false}
options: ["\U000F1472", "\U000F1473", "\U000F1474"]
styles:
  container:
    default: {padding: 0px}
  text:
    default: {font-family: mdi, font-size: 35px, text-align: center}
  items:
    default: {font-family: mdi, font-size: 35px, text-align: center}
    selected: {color: white, background: '#267ADA'}`);
    const caption=host.locator("[data-part=text]");
    await caption.waitFor();
    assert.equal(await caption.textContent(),"\u{F146D}");
    const family=await caption.evaluate(el=>getComputedStyle(el).fontFamily);
    assert.match(family,/^hmi_/);
    await host.click();
    await list.waitFor();
    const options=list.locator('[role=option]');
    assert.deepEqual(await options.allTextContents(),["\u{F1472}","\u{F1473}","\u{F1474}"]);
    const readStyle=el=>{const s=getComputedStyle(el);return [s.fontFamily,s.fontSize,s.textAlign]};
    assert.deepEqual(await options.first().evaluate(readStyle),[family,"35px","center"]);
    assert.deepEqual(await list.evaluate(el=>[el.offsetWidth,el.offsetHeight]),[70,120]);
    await options.nth(1).click();
    await layer.waitFor({state:"detached"});
    assert.equal(await caption.textContent(),"\u{F1473}");
    await host.click();
    assert.deepEqual(await list.locator('[aria-selected=true]').evaluate(readStyle),[family,"35px","center"]);
    await page.reload();
  }
  console.log("Dropdown editing, overlay, actions, numeric rollback and dynamic options OK");
}
async function testRoller(){
  await page.selectOption("#widgetType","roller");
  await page.click("#add");
  const roller=page.locator("#roller_1");
  await roller.waitFor();
  await page.waitForFunction(()=>root.getElementById("roller_1")?.dataset.selected==="自动");
  assert.equal(await page.inputValue('[name="_source"]'),"固定列表");
  assert.equal(await page.inputValue('[name="tick_sound"]'),"false");
  await page.selectOption('[name="tick_sound"]',"ratchet");
  await page.waitForFunction(()=>document.querySelector('[name="tick_sound"]')?.value==="ratchet");
  page.once("dialog",d=>d.accept());
  await page.selectOption('[name="_source"]',"数值范围");
  await page.waitForFunction(()=>root.getElementById("roller_1")?.dataset.selected==="00");
  await page.click("#yaml");
  await page.fill("#fields textarea",`x: 60
y: 100
width: 240
height: 220
visible_rows: 5
range: {min: 17, max: 30, step: 0.5}
tick_sound: ratchet
selected: 24
styles:
  items:
    selected: {color: '#247ADE', font-size: 22px}
  indicator:
    default: {background: '#247ADE24', border-radius: 12px}
on_change: {action: none}
tap_action: {action: none}`);
  await page.waitForFunction(()=>root.getElementById("roller_1")?.dataset.selected==="24.0");
  await page.click("#preview");
  await page.waitForSelector('#status:text("实时预览")');
  const mockTouch=route=>route.fulfill({json:{config:{touch_enabled:true,touch_volume:37,sd_enabled:true}}});
  await page.route("**/api/audio",mockTouch);
  const sound=page.waitForResponse(r=>r.url().endsWith("/editor/roller-tick.wav"));
  await page.evaluate(()=>{
    window.rollerLevels=[];
    const orig=AudioBufferSourceNode.prototype.connect;
    AudioBufferSourceNode.prototype.connect=function(g,...args){
      if(g instanceof GainNode){
        window.rollerLevels.push(g.gain.value);
        g.gain.value=0; // keep the automatic burst silent
      }
      return orig.call(this,g,...args);
    };
    window.restoreRollerProbe=()=>AudioBufferSourceNode.prototype.connect=orig;
  });
  const box=await roller.boundingBox(),x=box.x+box.width/2,y=box.y+box.height/2;
  const received=()=>page.waitForResponse(r=>r.url().endsWith("/actions/preview"));
  const tap=received();
  await page.mouse.click(x,y+box.height/5);
  const event=await tap;
  assert.equal(event.status(),200);
  assert.equal(event.request().postDataJSON().roller.to.id,"24.5");
  assert.equal((await sound).status(),200);
  await page.waitForTimeout(150);
  assert.equal(await page.evaluate(()=>window.rollerLevels.length),0);
  assert.equal(await roller.getAttribute("data-selected"),"24.5");
  const prefs=page.waitForResponse(r=>r.url().endsWith("/api/audio"));
  await page.mouse.move(x,y);await page.mouse.down();
  await prefs;
  await page.mouse.move(x,y-box.height*0.4,{steps:10});
  const drag=received();
  await page.mouse.up();
  const commit=await drag;
  assert.equal(commit.status(),200);
  assert.equal(commit.request().postDataJSON().roller.source,"drag");
  await page.waitForFunction(()=>window.rollerLevels.length>0 && window.rollerLevels.every(x=>Math.abs(x-.37)<.0001));
  // Use the same Web Audio context in a single turn to prove that a
  // previous node's onended event does not gate the next detent.
  const rapid=await page.evaluate(()=>{
    const start=window.rollerLevels.length;
    const old=performance.now.bind(performance);
    let at=old()+100;
    Object.defineProperty(performance,"now",{configurable:true,value:()=>at});
    try{
      for(let i=0;i<8;i++){
        rollerFeedback.tick(preview,2);
        at+=17;
      }
    }finally{delete performance.now}
    return window.rollerLevels.length-start;
  });
  assert.equal(rapid,8);
  await page.evaluate(()=>window.restoreRollerProbe());
  await page.unroute("**/api/audio",mockTouch);
  assert.equal(await roller.getAttribute("data-selected"),"25.5");
  await page.reload();
  await page.selectOption("#widgetType","roller");
  await page.click("#add");
  await page.click("#yaml");
  await page.fill("#fields textarea",`entity: panel.wifi_scan
items_path: entity.attributes.networks
common_row:
  text: '[[[ return item.ssid; ]]]'
  id: '[[[ return item.ssid; ]]]'
selected: Lobby
on_change: {action: none}`);
  await page.waitForFunction(()=>root.getElementById("roller_1")?.dataset.selected==="Lobby");
  await page.click("#preview");
  await page.waitForSelector('#status:text("实时预览")');
  const area=await roller.boundingBox();
  const choice=received();
  await page.mouse.click(area.x+area.width/2,area.y+area.height*.7);
  const response=await choice;
  assert.equal(response.status(),200);
  assert.equal(response.request().postDataJSON().roller.to.id,"Guest");
  await page.reload();
  console.log("Roller gestures OK");
}
async function testSlider(){
  await page.selectOption("#widgetType","slider");
  await page.click("#add");
  const slide=page.locator("#slider_1");
  await slide.waitFor();
  assert.equal(await slide.getAttribute("role"),"progressbar");
  await page.selectOption('[name="mode"]',"readwrite");
  await page.waitForSelector('[name="bubble.enabled"]',{state:"attached"});
  assert.equal(await page.locator('[name="knob.enabled"]').isChecked(),true);
  assert.equal(await page.locator('[name="knob.inside"]').isChecked(),false);
  assert.equal(await page.inputValue('[name="knob.inset"]'),"0");
  await page.click("#yaml");
  await page.fill("#fields textarea",`x: 150
y: 180
width: 400
height: 24
mode: readwrite
min: 16
max: 30
step: 0.5
value: 20
bubble: {gap: 6, text: '[[[ return trigger.value.toFixed(1) + "%"; ]]]'}
knob: {inside: true, inset: 10}
styles:
  knob:
    default: {padding: -2px -7px}
    pressed: {padding: 0px -2px}
  bubble:
    pressed: {background-color: '#443322'}
tap_action: {action: none}
hold_action: {action: none}
hold_trigger_time: 300
slide_action: {action: none}`);
  await page.waitForFunction(()=>root.getElementById("slider_1")?.offsetWidth===400);
  await page.click("#preview");
  await page.waitForSelector('#status:text("实时预览")');
  const box=await slide.boundingBox(),x=box.x,y=box.y+box.height/2;
  const gesture=()=>page.waitForResponse(r=>r.url().endsWith("/actions/preview"));
  const tap=gesture();
  await slide.click();
  assert.equal((await tap).status(),200);
  assert.equal(await slide.getAttribute("aria-valuenow"),"20");
  const interrupted=[];
  const record=r=>{if(r.url().endsWith("/actions/preview"))interrupted.push(r.postDataJSON().event);};
  page.on("request",record);
  await page.mouse.down();
  await page.mouse.move(x+box.width*.85,y);
  await page.waitForSelector('[data-part="bubble"]');
  await page.evaluate(()=>window.dispatchEvent(new Event("blur")));
  await page.mouse.up();
  await page.waitForSelector('[data-part="bubble"]',{state:"detached"});
  await page.waitForTimeout(350);
  page.off("request",record);
  // Caption evaluation can already be in flight. No tap/hold/slide may commit.
  assert.ok(interrupted.every(event=>event==="slider_bubble"));
  assert.equal(await slide.getAttribute("aria-valuenow"),"20");
  const hold=gesture();
  await page.mouse.down();
  assert.equal((await hold).request().postDataJSON().event,"hold");
  await page.mouse.up();
  await page.mouse.move(x+5,y);
  await page.mouse.down();
  const z=box.width/400;
  const bubble=page.locator('[data-part="bubble"]');
  const handle=slide.locator('[data-part="knob"]');
  let widest=0;
  for(const [pos,val] of [[380,"30.0"],[20,"16.0"],[290,"26.5"]]){
    await page.mouse.move(x+pos*z,y);
    await page.waitForFunction(text=>root.querySelector('[data-part="bubble"]')?.textContent===text,val+"%");
    assert.equal(await slide.locator('[data-part="fill-clip"]').evaluate(e=>getComputedStyle(e).overflow),"hidden");
    const k=await handle.boundingBox(),b=await bubble.boundingBox();
    assert.ok(b.width>=widest);
    widest=b.width;
    if(pos===380)await bubble.evaluate(el=>{
      window.captions=[];
      new MutationObserver(()=>window.captions.push(el.textContent)).observe(el,{childList:true});
    });
    assert.ok(Math.abs(k.width/z-20)<1 && Math.abs((k.x+k.width/2-x)/z-pos)<1);
    assert.ok(Math.abs(b.x+b.width/2-k.x-k.width/2)<1);
    assert.ok(Math.abs((k.y-b.y-b.height)/z-6)<1);
    if(pos===380)assert.ok(Math.abs((await slide.locator('[data-part="fill"]').boundingBox()).width-box.width)<1);
  }
  assert.equal(await bubble.innerText(),"26.5%");
  assert.deepEqual(await page.evaluate(()=>window.captions),["16.0%","26.5%"]);
  assert.equal(await bubble.evaluate(b=>getComputedStyle(b).backgroundColor),"rgb(68, 51, 34)");
  const write=gesture();
  await page.mouse.up();
  const result=await write;
  assert.equal(result.status(),200);
  assert.deepEqual(result.request().postDataJSON().slider,{phase:3,from:200,value:265});
  assert.equal(await bubble.count(),0);
  await page.click("#preview");
  await page.click("#props");
  await page.uncheck('[name="knob.enabled"]');
  await handle.waitFor({state:"detached"});
  await page.click("#preview");
  await page.waitForSelector('#status:text("实时预览")');
  assert.equal(await handle.count(),0);
  assert.equal(await slide.getAttribute("role"),"slider");
  const plain=await slide.boundingBox(), mid=plain.y+plain.height/2;
  await page.mouse.move(plain.x+5,mid);
  await page.mouse.down();
  await page.mouse.move(plain.x+plain.width*.75,mid);
  await page.waitForFunction(()=>root.querySelector('[data-part="bubble"]')?.textContent==="26.5%");
  const tip=await bubble.boundingBox();
  assert.ok(Math.abs(tip.x+tip.width/2-plain.x-plain.width*.75)<1);
  const commit=gesture();
  await page.mouse.up();
  assert.equal((await commit).request().postDataJSON().slider.value,265);
  await page.reload();
  console.log("Slider gestures OK");
}
async function testCircularSlider(){
  await page.selectOption("#widgetType","slider");
  await page.click("#add");
  await page.selectOption('[name="orientation"]',"circular");
  await page.waitForSelector("#slider_1[data-slider=circular]");
  for(const [param,v] of [["start_angle","135"],["sweep_angle","270"],["thickness","16"]])
    assert.equal(await page.inputValue('[name="arc.'+param+'"]'),v);
  assert.ok(await page.locator('[name="arc.rounded"]').isChecked());
  await page.fill('[name="arc.sweep_angle"]',"360");
  await page.locator('[name="arc.sweep_angle"]').blur();
  await page.waitForFunction(()=>cfg(current().n).arc?.sweep_angle===360);
  await page.selectOption('[name="mode"]',"readwrite");
  await page.waitForSelector('[name="knob.enabled"]');
  assert.equal(await page.locator('[name="knob.inside"]').count(),0);
  await page.evaluate(()=>{
    const widget=(id,type,x,yaml)=>({uid:id,id,type,yaml:"x: "+x+"\ny: 100\nwidth: 280\nheight: 240\n"+yaml});
    const rw="mode: readwrite\norientation: circular\nslide_action: {action: none}\ntap_action: {action: none}\n";
    doc.css=":root{ --ring: #e05030; }";
    doc.cssTabs=[];
    doc.children=[
      widget("under","blank",30,"tap_action: {action: none}\nstyle: {background: '#378540'}"),
      widget("adjust","slider",30,rw+`min: 16
max: 30
step: 0.5
value: 23
arc: {thickness: 20}
bubble: {text: '[[[ return trigger.value + "°C"; ]]]'}
styles:
  track: {default: {background: '#123456'}}
  fill:
    default: {background: var(--ring)}
    pressed: {background: '#00ffff'}
  knob: {default: {padding: 5px, border-radius: 50%}}`),
      widget("full","slider",360,rw+`value: 95
arc: {start_angle: 0, sweep_angle: 360, rounded: false}
knob: {enabled: false}`),
      widget("reversedRing","slider",690,rw+`value: 100
reverse: true
arc: {start_angle: 0, sweep_angle: 180}`),
      widget("meter","slider",1000,`orientation: circular
value: 75
arc: {sweep_angle: 360}
grow: {duration: 350, interval: 0}`),
      {uid:"thick",id:"thick",type:"slider",yaml:rw+"x: 30\ny: 400\nwidth: 40\nheight: 40\narc: {thickness: 25}"},
    ];
    selected="adjust";raw=false;update();
  });
  const slide=page.locator("#adjust"), knob=slide.locator('[data-part="knob"]');
  await knob.waitFor();
  assert.equal(await page.locator("#meter").getAttribute("role"),"progressbar");
  assert.equal(await page.locator('#meter [data-part="knob"]').count(),0);
  assert.equal(await page.locator('#adjust [data-part="arc-hit"]').count(),0);
  await page.click("#preview");
  await page.waitForSelector('#status:text("实时预览")');
  const at=async(id,deg,r=110)=>{
    const b=await page.locator("#"+id).boundingBox(),k=b.width/280;
    return [b.x+b.width/2+Math.cos(deg*Math.PI/180)*r*k,b.y+b.height/2+Math.sin(deg*Math.PI/180)*r*k];
  };
  const point=async(...args)=>page.mouse.move(...await at(...args));
  const hit=async(...args)=>page.evaluate(([x,y])=>root.elementFromPoint(x,y)?.closest("[data-widget]")?.id,await at(...args));
  assert.equal(await hit("adjust",0,0),"under");
  assert.equal(await hit("adjust",90),"under");
  assert.equal(await hit("adjust",180),"adjust");
  assert.equal(await hit("adjust",180,127),"adjust");
  // Test a single canvas pixel at native or larger zoom. At fit-to-window
  // zoom its center may lie between physical pointer coordinates.
  await page.evaluate(()=>{window.ringZoom=zoom; zoom=2; resize();});
  await page.locator("#thick").scrollIntoViewIfNeeded();
  const thick=await page.locator("#thick").boundingBox();
  assert.deepEqual(await page.evaluate(({x,y,width:w,height:h})=>[.5,.25].map(u=>
    root.elementFromPoint(x+w*u,y+h/2)?.closest("[data-widget]")?.id==="thick"),thick),[false,true]);
  await page.evaluate(()=>{zoom=window.ringZoom; resize();});
  const color=part=>slide.locator('[data-part="'+part+'"]').evaluate(e=>getComputedStyle(e).backgroundColor);
  assert.equal(await color("track"),"rgb(18, 52, 86)");
  assert.equal(await color("fill"),"rgb(224, 80, 48)");
  const gesture=(kind)=>page.waitForResponse(r=>r.url().endsWith("/actions/preview") && r.request().postDataJSON().event===kind);
  const tap=gesture("tap");
  await page.mouse.click(...await at("adjust",180));
  assert.equal((await tap).request().postDataJSON().widget,"adjust");
  await point("adjust",180);await page.mouse.down();
  await point("adjust",270);
  const bubble=page.locator('[data-part="bubble"]');
  await page.waitForFunction(()=>root.querySelector('[data-part="bubble"]')?.textContent==="23°C");
  assert.equal(await color("fill"),"rgb(0, 255, 255)");
  const bar=await slide.boundingBox(),k=await knob.boundingBox(),tip=await bubble.boundingBox();
  assert.ok(Math.abs(k.width*280/bar.width-30)<1);
  assert.ok(Math.abs(k.x+k.width/2-tip.x-tip.width/2)<1);
  assert.ok(Math.abs(k.x+k.width/2-bar.x-bar.width/2)<1);
  await point("adjust",110);assert.equal(await slide.getAttribute("aria-valuenow"),"16");
  await point("adjust",70);assert.equal(await slide.getAttribute("aria-valuenow"),"30");
  const write=gesture("slide");
  await page.mouse.up();
  assert.deepEqual((await write).request().postDataJSON().slider,{phase:3,from:230,value:300});
  assert.equal(await bubble.count(),0);
  await point("full",345);await page.mouse.down();
  await point("full",10);
  assert.equal(await page.locator("#full").getAttribute("aria-valuenow"),"100");
  const end=await at("full",0,112),tip2=await bubble.boundingBox();
  assert.ok(Math.abs(tip2.x+tip2.width/2-end[0])<1);
  await point("full",350);
  // Travel saturates at 360°. Return by 20° from the saturated endpoint.
  assert.ok(Math.abs(+await page.locator("#full").getAttribute("aria-valuenow")-94)<=1);
  await page.mouse.up();
  await point("reversedRing",45);await page.mouse.down();
  await point("reversedRing",135);await page.mouse.up();
  assert.ok(Math.abs(+await page.locator("#reversedRing").getAttribute("aria-valuenow")-25)<=1);
  await page.selectOption("#visMode","off");
  await page.selectOption("#visMode","auto");
  const meter=page.locator('#meter [data-part="fill"]');
  const first=await meter.evaluate(e=>e.style.clipPath);
  await page.waitForTimeout(450);
  assert.notEqual(await meter.evaluate(e=>e.style.clipPath),first);
  await page.reload();
  console.log("Circular slider geometry, gesture ownership, gap, seam, bubble, reverse and growth OK");
}
async function testEntitySelector(){
  await page.waitForSelector("#addRoot");
  await page.evaluate(()=>{
    const node=(id,x,yaml)=>({uid:id,id,type:"label",yaml:"x: "+x+"\ny: 20\nwidth: 310\nheight: 64\n"+yaml});
    doc.children=[
      node("source_js",10,`variables: {initial: none}
entity: |
  [[[
    // Preserve the line break when editing this template.
    return cssVar("--selected-device",variables.initial);
  ]]]
text: '[[[return entity?.entity_id ?? "missing";]]]'
styles:
  text:
    color: '[[[return entity===undefined?"#ff0000":"#0000ff";]]]'`),
      node("source_var",350,`entity: var(--selected-device, none)
text: '[[[return entity?.entity_id ?? "missing";]]]'
tap_action:
  action: set-css-variable
  variable: --selected-device
  value: '[[[ return entity ? "none" : "panel.datetime"; ]]]'`),
    ];
    selected="source_js";raw=false;update();
  });
  const text=async id=>page.waitForFunction(id=>["source_js","source_var"].every(k=>root.getElementById(k)?.textContent.includes(id)),id);
  await text("missing");
  const unbound = () => page.waitForFunction(()=>getComputedStyle(root.getElementById("source_js")).color==="rgb(255, 0, 0)");
  await unbound();
  await page.click("#props");
  assert.match(await page.locator('textarea[name="entity"]').first().inputValue(),/\n\s*return cssVar/);
  assert.match(await page.locator('textarea[name="entity"]').first().getAttribute("title"),/none/);
  await page.click("#preview");
  await page.waitForFunction(()=>live && !$("previewDevices").disabled);
  await text("missing");
  await unbound();
  await page.click("#source_var");
  await text("panel.datetime");
  await page.waitForFunction(()=>getComputedStyle(root.getElementById("source_js")).color==="rgb(0, 0, 255)");
  await page.click("#source_var");
  await text("missing");
  await unbound();
  await page.click("#source_var");
  await text("panel.datetime");
  await page.click("#preview");
  console.log("Dynamic widget entity, none, rebind, multiline properties and preview OK");
}
async function testSwipeEndInside(){
  // Place the nested rules across the signed/unsigned and low/high mask
  // boundaries. Initial path filtering must not renumber either one.
  const padding=Array.from({length:31},(_,i)=>
    "  - {id: unused_"+i+", priority: 20, within: other, gesture: swipe_up, action: {action: none}}").join("\n");
  const rules=`gestures:
  - id: parent_page
    gesture: swipe_right
    within: outer_panel
    require_end_inside: true
    action: {action: set-css-variable, variable: --winner, value: parent}
  - id: child_page
    gesture: swipe_right
    within: inner_panel
    priority: 10
    require_end_inside: true
    action: {action: set-css-variable, variable: --winner, value: child}
${padding}`;
  await page.click("#gestures");
  await page.fill("#gesturesYaml",rules);
  await page.click("#gesturesSave");
  await page.waitForSelector("#gesturesDialog",{state:"hidden"});
  await page.evaluate(()=>{
    const node=(id,yaml,children=[])=>({id,uid:id,type:"blank",yaml,children});
    const child=node("inner_panel","x: 40\ny: 60\nwidth: 320\nheight: 120\ntap_action: {action: set-css-variable, variable: --winner, value: tap}");
    doc.children=[node("outer_panel","x: 40\ny: 20\nwidth: 780\nheight: 300",[child])];
    doc.popups=[];selected="inner_panel";raw=false;update();
  });
  await page.click("#preview");
  await page.waitForFunction(()=>preview?.swipes?.rules.length===33 && !$("previewDevices").disabled);
  const child=page.locator("#inner_panel");
  const drag=async (fraction,resize=false)=>{
    const r=await child.boundingBox(),y=r.y+r.height/2;
    await page.mouse.move(r.x+r.width*.1,y);
    await page.mouse.down();
    if(resize)await child.evaluate(el=>el.style.setProperty("width","180px","important"));
    await page.mouse.move(r.x+r.width*fraction,y,{steps:4});
    await page.mouse.up();
  };
  for(const [end,resize,winner,mask] of [
    [.8,false,"child",[2147483648,1]],
    [1.25,false,"parent",[0,1]],
    [.8,false,"child",[2147483648,1]],
    [.8,true,"parent",[0,1]],
  ]){
    const pending=page.waitForResponse(r=>r.url().endsWith("/actions/preview"));
    await drag(end,resize);
    const response=await pending;
    assert.equal(response.status(),200);
    assert.deepEqual(response.request().postDataJSON().swipe.endInside,mask);
    await page.waitForFunction(v=>previewSession.values?.["--winner"]===v,winner);
  }
  const sent=[];
  const track=req=>{if(req.url().endsWith("/actions/preview"))sent.push(req.postDataJSON().event)};
  page.on("request",track);
  await drag(4.5);
  await page.waitForTimeout(80);
  page.off("request",track);
  assert.deepEqual(sent,[]);
  await page.click("#preview");
  await page.click("#gestures");
  await page.fill("#gesturesYaml","gestures: []");
  await page.click("#gesturesSave");
  await page.waitForSelector("#gesturesDialog",{state:"hidden"});
  console.log("Nested swipe release bounds, mask indexing, resize and cancellation OK");
}
async function testSwitch(){
  await page.click("#gestures");
  assert.equal(await page.locator("#automation + #gestures").count(),1);
  const rules=`gestures:
  - id: swipe_switch
    gesture: swipe_right
    target: switch_1
    min_distance: 32
    condition: {template: '[[[ return trigger.widget.type === "switch"; ]]]'}
    action:
      - action: set-css-variable
        variable: --test-swipe
        value: '[[[ return trigger.gesture.direction; ]]]'
  - id: swipe_caption
    gesture: swipe_left
    within: stats
    action:
      - action: set-css-variable
        variable: --test-section
        value: device`;
  await page.fill("#gesturesYaml",rules);
  assert.equal(await page.locator("#gesturesDialog .fold-child").count(),2);
  assert.notEqual(await page.locator("#gesturesYaml").evaluate(el=>getComputedStyle(el).userSelect),"none");
  await page.keyboard.press("Control+s");
  await page.waitForSelector("#gesturesDialog",{state:"hidden"});
  await page.click("#gestures");
  assert.equal(await page.inputValue("#gesturesYaml"),rules);
  await page.click("#gesturesCancel");
  await page.selectOption("#widgetType","switch");
  await page.click("#add");
  const sw=page.locator("#switch_1");
  await sw.waitFor();
  assert.equal(await sw.locator('[data-part="knob"]').evaluate(k=>k.offsetWidth),32);
  assert.equal(await page.locator('[name="styles.track"]').count(),1);
  assert.equal(await page.locator('[name="sync_timeout"]').inputValue(),"3000");
  await page.evaluate(()=>change(()=>doc.children.push({
    type:"blank",id:"stats",uid:"stats",yaml:"x: 60\ny: 220\nwidth: 600\nheight: 300",
    children:[{type:"label",id:"caption",uid:"caption",children:[],
      yaml:"x: 20\ny: 20\nwidth: 520\nheight: 60\ntext: Swipe across this long line of plain text without selecting it"},
      {type:"slider",id:"locked_slider",uid:"locked_slider",children:[],
       yaml:"x: 20\ny: 100\nwidth: 520\nheight: 50\nmode: readwrite\ndisabled: true"},
      {type:"buttonmatrix",id:"locked_matrix",uid:"locked_matrix",children:[],
       yaml:"x: 20\ny: 170\nwidth: 520\nheight: 60\ndisabled: true\nrows: [[{id: a, text: A}, {id: b, text: B}]]"}]
  })));
  await page.click("#preview");
  await page.waitForSelector('#status:text("实时预览")');
  const caption=page.locator("#caption span[data-mode]");
  const dragText=async()=>{
    const r=await caption.boundingBox();
    await page.mouse.move(r.x+r.width*.6,r.y+r.height*.5);
    await page.mouse.down();
    await page.mouse.move(r.x+r.width*.05,r.y+r.height*.5,{steps:6});
    assert.deepEqual(await caption.evaluate(el=>[getComputedStyle(el).userSelect,
      (el.getRootNode().getSelection?.()??document.getSelection()).toString()]),["none",""]);
    await page.mouse.up();
  };
  await dragText();
  await page.waitForFunction(()=>previewSession.values?.["--test-section"]==="device");
  for(const id of ["locked_slider","locked_matrix"]){
    const node=page.locator("#"+id);
    assert.equal(await node.getAttribute("aria-disabled"),"true");
    const r=await node.boundingBox();
    const pending=page.waitForResponse(r=>r.url().endsWith("/actions/preview"));
    await page.mouse.move(r.x+r.width*.8,r.y+r.height*.5);
    await page.mouse.down();
    await page.mouse.move(r.x+r.width*.2,r.y+r.height*.5,{steps:5});
    await page.mouse.up();
    const response=await pending,req=response.request().postDataJSON();
    assert.equal(response.status(),200);
    assert.equal(req.event,"swipe");
    assert.equal(req.swipe.hit,id);
    assert.equal(req.swipe.widget,"stats");
    assert.equal(req.swipe.item,0);
  }
  console.log("Disabled matrix and slider delegate swipes to parent OK");
  const pos=await sw.boundingBox();
  await page.mouse.move(pos.x+pos.width*.2,pos.y+pos.height*.5);
  await page.mouse.down();
  await page.mouse.move(pos.x+pos.width*1.4,pos.y+pos.height*.5,{steps:5});
  await page.mouse.up();
  await page.waitForFunction(()=>previewSession.values?.["--test-swipe"]==="right");
  assert.equal(await sw.getAttribute("aria-checked"),"false");
  await page.click("#gestures");
  await page.fill("#gesturesYaml","gestures: []");
  await page.click("#gesturesSave");
  await page.waitForFunction(()=>preview.swipes.rules.length===0);
  await dragText();
  await sw.click();
  assert.equal(await sw.getAttribute("aria-checked"),"true");
  await page.waitForTimeout(220);
  assert.equal(await sw.locator('[data-part="knob"]').evaluate(k=>getComputedStyle(k).transform),"matrix(1, 0, 0, 1, 32, 0)");
  assert.deepEqual(await sw.evaluate(async d=>{
    const frame=()=>new Promise(requestAnimationFrame), knob=d.querySelector('[data-part="knob"]');
    d.style.display="none";
    await frame(); await frame();
    d.style.display="";
    await frame(); await frame();
    return [getComputedStyle(knob).transform,knob.getAnimations().length];
  }),["matrix(1, 0, 0, 1, 32, 0)",0]);
  await page.click("#preview");
  await page.click("#yaml");
  assert.match(await page.inputValue("#fields textarea"),/sync_timeout: 3000/);
  await page.fill("#fields textarea",`width: 80
height: 40
checked: '[[[ return false; ]]]'
sync_timeout: 380
anim_duration: 100
styles:
  container:
    default: {background: '#112233'}
    checked: {background: '#445566'}
  track:
    default: {background: '#ff0000'}
    checked: {background: 'var(--switch-test, #00ff00)'}
  knob:
    default: {padding: '[[[ return -5; ]]]'}
    checked: {background: '#ffff00'}`);
  await page.waitForFunction(()=>root.getElementById("switch_1")?.offsetWidth===80);
  await page.waitForFunction(()=>root.querySelector('#switch_1 [data-part="knob"]')?.offsetWidth===30);
  await page.click("#preview");
  await page.waitForSelector('#status:text("实时预览")');
  await sw.click();
  const update=(p,v)=>sw.evaluate((d,[p,v])=>d.widgetUpdate("",p,v),[p,v]);
  await update("checked",false);
  assert.equal(await sw.getAttribute("aria-checked"),"true");
  assert.deepEqual(await sw.evaluate(d=>[d,...d.querySelectorAll("[data-part]")].map(el=>getComputedStyle(el).backgroundColor)),
    ["rgb(68, 85, 102)","rgb(0, 255, 0)","rgb(255, 255, 0)"]);
  await page.waitForFunction(()=>root.getElementById("switch_1").getAttribute("aria-checked")==="false");
  await sw.click();
  await update("checked",true);
  assert.equal(await sw.getAttribute("data-pending"),null);
  await update("disabled",true);
  await sw.click({force:true});
  assert.equal(await sw.getAttribute("aria-checked"),"true");
  await page.reload();
}
async function testVerticalGeometry(){
  await page.waitForSelector("#widgetType option",{state:"attached"});
  const layout=JSON.parse(readFileSync("../tests/vertical.json","utf8"));
  layout.children.push({uid:"compactTitle",id:"compactTitle",type:"label",
    yaml:"x: 260\ny: 10\nwidth: 160\nheight: 37\ntext: 全屋自动化\nstyle: {container: {padding: 0px, align-content: center}, text: {font-family: bold, font-size: 30px, color: white}}"});
  await page.evaluate(layout=>{doc=layout;zoom=1;update()},layout);
  for(const preview of [false,true]){
    if(preview){
      await page.click("#preview");
      await page.waitForSelector('#status:text("实时预览")');
    }
    await page.waitForFunction(()=>root.querySelector("#title span[data-mode]")?.textContent==="Pwrby LVGL");
    const positions=await page.evaluate(async()=>{
      await document.fonts.ready;
      const y=el=>el.getBoundingClientRect().top-root.host.getBoundingClientRect().top;
      return ["title","rule","row","name","value"].map(id=>{
        const el=root.getElementById(id);
        const content=el.querySelector(":scope > span[data-mode],:scope > svg > polyline");
        return [y(el),content?y(content):null];
      });
    });
    // Windows Chromium uses OS/2 Win metrics. Linux remains a separate
    // browser regression target and must not define the board baseline.
    const win=await page.evaluate(()=>navigator.platform.startsWith("Win"));
    const nameTop=win?353.5:355.5;
    assert.deepEqual(positions,[[220,win?224:227],[350,350.5],[350,null],[350,nameTop],[350,nameTop]]);
    const metrics=await page.evaluate(()=>{
      const sample=(id,selector)=>{
        const host=root.getElementById(id),run=host.querySelector(selector);
        const rect=run.getBoundingClientRect();
        return [rect.top-host.getBoundingClientRect().top,rect.height];
      };
      return [sample("glyphs","[data-run=text]"),sample("glyphs","[data-run=text2]"),
              sample("two_lines","[data-run=text]"),sample("wrapped_text","span[data-mode]"),
              sample("six_lines","[data-run=text]")];
    });
    assert.deepEqual(metrics,[[6.75,37.5],[-0.75,52.5],[12.5,75],win?[17,66]:[21,58],[12.5,225]]);
    const compact=await page.evaluate(async()=>{
      const host=root.getElementById("compactTitle"),span=host.querySelector("span[data-mode]");
      const offsets=[];
      for(const [w,h] of [[160,37],[160,30],[80,30],[160,64]]){
        host.style.width=w+"px";
        host.style.height=h+"px";
        await new Promise(done=>requestAnimationFrame(()=>requestAnimationFrame(done)));
        const dy=span.getBoundingClientRect().top-host.getBoundingClientRect().top;
        const half=(host.clientHeight-span.offsetHeight)/2;
        offsets.push([dy,w===80?0:half<0?Math.floor(half):half]);
      }
      return offsets;
    });
    for(const [actual,expected] of compact)assert.equal(actual,expected);
    if(win)assert.equal(compact[0][0],-2);
  }
  await page.reload();
}
async function testLine(){
  await page.selectOption("#widgetType","line");
  await page.click("#add");
  const line=page.locator("#line_1 polyline").first();
  await line.waitFor();
  assert.deepEqual(await page.locator("#line_1 polyline").evaluateAll(nodes=>nodes.map(el=>el.getAttribute("points"))),["4,48 40,12","40,12 80,42","80,42 116,6"]);
  await page.fill('[name="points.1.y"]',"24");
  await page.locator('[name="points.1.y"]').blur();
  await page.waitForFunction(()=>root.querySelector("polyline")?.getAttribute("points")==="4,48 40,24");
  await page.fill('[name="styles.line.stroke"]',"#ff2200");
  await page.locator('[name="styles.line.stroke"]').blur();
  await page.waitForFunction(()=>getComputedStyle(root.querySelector("polyline")).stroke==="rgb(255, 34, 0)");
  await page.getByRole("button",{name:"添加坐标点"}).click();
  await page.waitForFunction(()=>root.querySelectorAll("polyline").length===4);
  await page.getByRole("button",{name:"在点 1 后插入"}).click();
  assert.equal(await page.inputValue('[name="points.1.x"]'),"22");
  for(let i=6;i>2;i--) await page.getByRole("button",{name:"删除点 "+i,exact:true}).click();
  assert(await page.getByRole("button",{name:"删除点 1",exact:true}).isDisabled());
  await page.fill('[name="points.1.y"]',"48");
  await page.locator('[name="points.1.y"]').blur();
  await page.waitForFunction(()=>root.querySelectorAll("polyline").length===1 && root.querySelector("polyline").style.translate==="0px 0.5px");
  await page.fill('[name="styles.line.stroke-width"]',"2px");
  await page.locator('[name="styles.line.stroke-width"]').blur();
  await page.waitForFunction(()=>root.querySelector("polyline").style.translate==="none");
  await page.click("#yaml");
  await page.fill("#fields textarea",`fitWidth: true
fitHeight: true
points:
  - {x: 5, y: 20}
  - {x: 10, y: 30}
  - {x: 20, y: 12}
  - {x: '[[[ return 72; ]]]', y: 15}
styles:
  line: {stroke: 'var(--accent, #008800)', stroke-width: 5px, stroke-linecap: round}`);
  await page.waitForFunction(()=>root.querySelector("polyline:last-child")?.getAttribute("points")==="20,12 72,15");
  assert.equal(await line.evaluate(el=>el.style.translate),"none");
  assert.deepEqual(await line.evaluate(el=>[el.parentNode.parentNode.offsetWidth,el.parentNode.parentNode.offsetHeight,getComputedStyle(el).strokeWidth]),[72,30,"5px"]);
  await page.click("#preview");
  await page.waitForSelector('#status:text("实时预览")');
  await page.waitForFunction(()=>root.querySelector("polyline:last-child")?.getAttribute("points")==="20,12 72,15");
  await page.reload();
}
async function testLineChart(){
  await page.selectOption("#widgetType","line_chart");
  await page.click("#add");
  await page.waitForFunction(()=>root.querySelectorAll("#line_chart_1 .chart-name:not([hidden])").length===7);
  assert.equal(await page.locator("#line_chart_1 .chart-state:not([hidden])").count(),6);
  for(const [key,value] of [["padding_top","15%"],["padding_bottom","3"],["step","5"]]){
    const input=page.locator('[name="range.'+key+'"]');
    await input.fill(value);
    await input.blur();
  }
  await page.fill('[name="styles.line.width"]',"4px");
  await page.locator('[name="styles.line.width"]').blur();
  await page.click("#yaml");
  const chartYaml=await page.inputValue("#fields textarea");
  assert.match(chartYaml, /width: 4px/);
  assert.match(chartYaml, /range:\s+padding_top: ['"]?15%/);
  assert.match(chartYaml, /padding_bottom: ['"]?3/);
  assert.match(chartYaml, /step: ['"]?5/);
  await page.fill("#fields textarea",`width: 240
height: 140
min: 0
max: 10
extra_styles: ".chart-text { text-decoration: underline }"
styles:
  container: {padding: 20px}
  line: {width: 4, color: '#dd0000', line_3: {color: '#0000dd'}}
points:
  - {value: 5, value_line_3: 8}
  - value: '[[[ return variables.point_index + 4; ]]]'
    value_line_3: 8
    styles: {line_3: {color: '#ff00dd'}}
  - {value: 5, value_line_3: 8}
  - {value: null}
  - {value: 1}`);
  const pixels=()=>page.waitForFunction(()=>{
    const c=root.querySelector("#line_chart_1 canvas");
    if(!c||c.clientWidth!==240)return false;
    const p=(x,y)=>c.getContext("2d").getImageData(x*c.width/240,y*c.height/140,1,1).data;
    return p(45,70)[0]===221 && p(95,40)[0]===255 && !p(170,90)[3] && p(220,110)[0]===221;
  });
  await pixels();
  await page.click("#preview");
  await page.waitForSelector('#status:text("实时预览")');
  await pixels();
  await page.click("#preview");
  await page.click("#yaml");
  await page.fill("#fields textarea",`width: 240
height: 240
range:
  padding_top: 15%
  padding_bottom: 3
  step: '[[[ return 5; ]]]'
styles:
  container: {padding: 20px}
  line: {width: 4, color: '#dd0000', line_2: {color: '#0000dd'}}
points:
  - &sample {value: 12, value_line_2: 22}
  - *sample`);
  // 12..22 -> 9..23.5 -> 5..25. Both series use the same padded scale.
  const padded=()=>page.waitForFunction(()=>{
    const c=root.querySelector("#line_chart_1 canvas");
    if(!c||c.clientHeight!==240)return false;
    const at=y=>c.getContext("2d").getImageData(c.width/2,y*c.height/240,1,1).data;
    return at(150)[0]===221 && at(50)[2]===221 && !at(120)[3];
  });
  await padded();
  await page.click("#preview");
  await page.waitForSelector('#status:text("实时预览")');
  await padded();
  await page.click("#preview");
  await page.click("#yaml");
  await page.fill("#fields textarea",`width: 200
height: 160
min: 0
max: 10
show_state: true
extra_styles: ".chart-name { text-decoration: underline }"
styles:
  container: {padding: 16px}
  name: {transform: translateX(30px)}
points:
  - {name: Day, value: 5, state_display: '[[[ return variables.point_value.toFixed(2); ]]]'}`);
  await page.waitForFunction(()=>{
    const n=root.querySelector("#line_chart_1 .chart-name");
    return n?.textContent==="Day" && n.style.left==="130px" &&
      getComputedStyle(n).textDecorationLine==="underline" &&
      root.querySelector("#line_chart_1 .chart-state")?.textContent==="5.00";
  });
  await page.reload();
}
async function testFit(){
  await page.waitForSelector("#widgetType option",{state:"attached"});
  await page.click("#add");
  await page.click("#yaml");
  await page.fill("#fields textarea","fitWidth: true\nfitHeight: true\nstyle: {padding: 5px}");
  await page.click("#props");
  await page.click("#add");
  await page.click("#yaml");
  await page.fill("#fields textarea","x: 12\ny: 7\nwidth: 60\nheight: 40");
  await page.waitForFunction(()=>root.getElementById("box_1")?.offsetWidth===82 && root.getElementById("box_1").offsetHeight===57);
  await page.reload();
}
async function testFixedSlotDimensions() {
  await page.reload();
  await page.waitForSelector("#widgetType option",{state:"attached"});
  await page.evaluate(()=>{
    const box=(id,yaml,children=[])=>({uid:id,id,type:"blank",yaml,children});
    doc.children=[box("px_host","width: 460\nheight: 160\nlayoutMode: flex\nlayout: {slots: {columns: 3, compact: false}, column_gap: 6, row_gap: 5, align_items: center, justify_content: center}",[
      box("px_wide","width: 240\nheight: 30\nlayout_item: {grid_column: 2, grid_row: 1}"),
      box("px_last","width: 79\nheight: 20\nlayout_item: {grid_column: 3, grid_row: 2}"),
      box("px_span","layout_item: {grid_column: 1 / span 2, grid_row: 3, justify_self: stretch, align_self: stretch}"),
    ])];
    doc.css="";doc.cssTabs=[];doc.popups=[];selected="px_host";raw=false;update();
  });
  await page.waitForSelector("#px_host[data-guide]");
  const set = async (key,value)=>{
    const f=page.locator('[name="layout.slots.'+key+'"]');
    await f.fill(value);
    await f.blur();
  };
  const check=async()=>{
    await page.waitForFunction(()=>{
      const s=getComputedStyle(root.getElementById("px_host"));
      return s.gridTemplateColumns==="84px 218px 99px" && s.gridTemplateRows==="40px 40px 40px";
    });
    assert.deepEqual(await page.evaluate(()=>["px_wide","px_last","px_span"].map(id=>{
      const d=root.getElementById(id);
      return [d.offsetLeft,d.offsetTop,d.offsetWidth,d.offsetHeight];
    })),[[79,5,240,30],[324,55,79,20],[0,90,308,40]]);
  };
  await set("column_width","84 218 99");
  await set("row_height","40");
  await check();
  const saved=page.waitForResponse(r=>r.url().endsWith("/api/layout") && r.request().method()==="PUT");
  await page.click("#save");
  assert.ok((await saved).ok());
  await page.reload();
  await page.waitForSelector("#px_host[data-guide]");
  await check();
  await page.click("#preview");
  await page.waitForSelector("#previewTheme:enabled");
  await check();
  console.log("Fixed Flex pixel tracks, span, properties, save/reload and preview OK");
}

async function testMixedSlotDimensions() {
  await page.reload();
  await page.waitForSelector("#widgetType option",{state:"attached"});
  await page.evaluate(()=>{
    const box=(id,yaml,children=[])=>({uid:id,id,type:"blank",yaml,children});
    doc.children=[
      box("mixed","width: 421\nheight: 240\nstyles: {container: {padding: 10px}}\nlayoutMode: flex\nlayout: {slots: {columns: 3, rows: 3, compact: false, column_width: [84, 1fr, 99], row_height: [auto, 1fr, 2fr]}, row_gap: 5}",[
        box("mix_top","width: 60\nheight: 30\nlayout_item: {grid_column: 1, grid_row: 1}"),
        box("mix_wide","width: 300\nheight: 20\nlayout_item: {grid_column: 2, grid_row: 1}"),
        box("mix_fill","layout_item: {grid_column: 2, grid_row: 2, justify_self: stretch, align_self: stretch}"),
        box("mix_last","width: 79\nheight: 20\nlayout_item: {grid_column: 3, grid_row: 3}")
      ]),
      box("mix_second","x: 450\nwidth: 400\nheight: 180\nlayoutMode: flex\nlayout: {slots: {columns: 4, rows: 3, compact: false, column_width: [auto, 2fr, 1fr, 40px], row_height: [30, auto, 1fr]}, column_gap: 10}",[
        box("mix_measure","width: 60\nheight: 33\nlayout_item: {grid_column: 1, grid_row: 2}"),
        box("mix_part","layout_item: {grid_column: 3, grid_row: 3, justify_self: stretch, align_self: stretch}"),
        box("mix_span","width: 250\nheight: 20\nlayout_item: {grid_column: 1 / span 2, grid_row: 1}")
      ])
    ];
    doc.css="";doc.cssTabs=[];doc.popups=[];selected="mixed";raw=false;update();
  });
  const check=async (id,expected)=>page.waitForFunction(([id,expected])=>{
    const d=root.getElementById(id);
    return d && [d.offsetLeft,d.offsetTop,d.offsetWidth,d.offsetHeight].every((v,i)=>v===expected[i]);
  },[id,expected],{timeout:4000});
  const initial=async()=>{
    await check("mix_fill",[94,45,218,60]);
    await check("mix_last",[312,110,79,20]);
    await check("mix_part",[260,63,90,117]);
  };
  await page.waitForSelector("#mixed[data-guide]");
  await initial();
  const cols=page.locator('[name="layout.slots.column_width"]');
  const rows=page.locator('[name="layout.slots.row_height"]');
  assert.equal(await cols.inputValue(),"84 1fr 99");
  assert.equal(await rows.inputValue(),"auto 1fr 2fr");
  await cols.fill("84px 1fr 109");
  await cols.blur();
  await check("mix_fill",[94,45,208,60]);
  await rows.fill("auto 2fr 1fr");
  await rows.blur();
  await check("mix_fill",[94,45,208,120]);
  await cols.fill("84 1fr 99");
  await cols.blur();
  await check("mix_fill",[94,45,218,120]);
  await rows.fill("auto 1fr 2fr");
  await rows.blur();
  await initial();
  const saved=page.waitForResponse(r=>r.url().endsWith("/api/layout") && r.request().method()==="PUT");
  await page.click("#save");
  assert.ok((await saved).ok());
  await page.reload();
  await page.waitForSelector("#mixed[data-guide]");
  await initial();
  await page.click("#preview");
  await page.waitForSelector("#previewTheme:enabled");
  await initial();
  await page.evaluate(()=>{
    root.getElementById("mixed").style.width="521px";
    root.getElementById("mix_top").style.height="45px";
    preview.show(preview.nodes.get("mix_measure"),false);
  });
  await check("mix_fill",[94,60,318,55]);
  await check("mix_last",[412,120,79,20]);
  await check("mix_part",[240,30,110,150]);
  console.log("Mixed Flex pixel/fr/auto tracks, property fields, span, resize, visibility, reload and preview OK");
}

async function testAdaptiveRows() {
  await page.reload();
  await page.waitForSelector("#widgetType option",{state:"attached"});
  await page.evaluate(()=>{
    const box=(id,yaml,children=[])=>({uid:id,id,type:"blank",yaml,children});
    doc.children=[box("adaptive_rows","width: 421\nheight: 393\nstyles: {container: {padding: 10px}}\nlayoutMode: flex\nlayout: {slots: {columns: 3, rows: 9, compact: false, column_width: '60 1fr 60'}, align_items: center, justify_content: center}",[
      box("title_bar","width: 406\nheight: 70\nlayout_item: {grid_column: 1 / span 3, grid_row: 1}"),
      box("rank_meter","width: 275\nheight: 30\nlayout_item: {grid_column: 2, grid_row: 2}"),
      box("rank_value","width: 60\nheight: 40\nlayout_item: {grid_column: 3, grid_row: 2}"),
      box("row_span","width: 10\nheight: 170\nlayout_item: {grid_column: 1, grid_row: 2 / span 2}"),
      box("row_fill","height: 100\nlayout_item: {grid_column: 2, grid_row: 3, align_self: stretch}"),
      box("excluded","x: 10\ny: 5\nheight: 300")
    ])];
    doc.css="";doc.cssTabs=[];doc.popups=[];selected="adaptive_rows";raw=false;update();
  });
  await page.waitForSelector("#adaptive_rows[data-guide]");
  const check=(bar,fill)=>page.waitForFunction(([bar,fill])=>{
    const d=root.getElementById("rank_meter"), f=root.getElementById("row_fill");
    return d && f && d.offsetLeft===73 && Math.abs(d.offsetTop-10-bar)<=1 && Math.abs(f.offsetTop-10-fill)<=1;
  },[bar,fill],{timeout:4000});
  const initial=async()=>{
    await check(75,110);
    assert.equal(await page.locator("#title_bar").evaluate(d=>d.offsetTop),10);
    assert.equal(await page.locator("#row_fill").evaluate(d=>d.offsetHeight),38);
  };
  await initial();
  const field=page.locator('[name="layout.slots.row_height"]');
  await field.fill("1fr");
  await field.blur();
  await check(47,83);
  await field.fill("");
  await field.blur();
  await initial();
  await page.click("#preview");
  await page.waitForSelector("#previewTheme:enabled");
  await initial();
  await page.evaluate(()=>{
    const host=root.getElementById("adaptive_rows"), header=root.getElementById("title_bar");
    host.style.rowGap="2px";
    header.style.marginTop="6px";
    header.style.marginBottom="4px";
    host.syncSlotTracks();
  });
  await check(87,124);
  await page.evaluate(()=>root.getElementById("title_bar").style.height="94px");
  await check(111,148);
  await page.evaluate(()=>preview.show(preview.nodes.get("title_bar"),false));
  await check(47,84);
  await page.evaluate(()=>{
    preview.show(preview.nodes.get("title_bar"),true);
    root.getElementById("adaptive_rows").style.height="220px";
  });
  await check(111,148);
  await page.evaluate(()=>root.getElementById("adaptive_rows").style.height="1026px");
  await check(152,224);
  assert.equal(await page.locator("#row_fill").evaluate(d=>d.offsetHeight),110);
  console.log("Adaptive row heights, explicit columns, spans, margins, shrink, visibility and preview OK");
}

async function testFixedColumnWidths() {
  await page.reload();
  await page.waitForSelector("#widgetType option",{state:"attached"});
  await page.evaluate(()=>{
    const node=(id,yaml,type="blank")=>({uid:id,id,type,yaml});
    const host=node("rank","x: 0\ny: 281\nwidth: 421\nheight: 393\nstyles: {container: {padding: 10px, border-radius: 20px}}\nlayoutMode: flex\nlayout: {slots: {columns: 3, rows: 9, compact: false}, columns: '3', rows: '5', justify_content: center, align_items: center}");
    host.children=[
      node("name1","width: 84\nheight: 35\ntext: 'name'\nstyle: {text: {text-align: left}, container: {align-content: center, justify-content: center}}\nlayout_item: {grid_column: 1, grid_row: 2}","label"),
      node("meter","width: 218\nheight: 37\nmode: readonly\nvalue: 45\nlayout_item: {grid_column: 2, grid_row: 2}","slider"),
      node("value1","width: 99\nheight: 40\ntext: '8.88kwh'\nstyle: {text: {text-align: right}, container: {align-content: center, justify-content: center}}\nlayout_item: {grid_column: 3, grid_row: 2}","label"),
      node("meter2","width: 218\nheight: 37\nmode: readonly\nvalue: 45\nlayout_item: {grid_column: 2, grid_row: 3}","slider")
    ];
    doc.children=[host];doc.css="";doc.cssTabs=[];doc.popups=[];selected="rank";raw=false;update();
  });
  const check = async (tracks, offsets) => {
    await page.waitForFunction(([tracks, offsets])=>{
      const host=root.getElementById("rank");
      if (!host || getComputedStyle(host).gridTemplateColumns !== tracks) return false;
      return ["name1","meter","value1","meter2"].every((id,i)=>{
        const d=root.getElementById(id);
        return offsets[i] == null || Math.abs(d.offsetLeft-offsets[i])<=1;
      });
    },[tracks,offsets]);
  };
  const initial = () => check("84px 218px 99px",[10,94,312,94]);
  await page.waitForSelector("#rank[data-guide]");
  await initial();
  await page.click("#preview");
  await page.waitForSelector("#previewTheme:enabled");
  await initial();
  await page.evaluate(()=>root.getElementById("rank").style.width="520px");
  await check("141px 218px 141px",[38,151,390,151]);
  await page.evaluate(()=>root.getElementById("meter2").style.width="260px");
  await check("120px 260px 120px",[28,151,400,130]);
  await page.evaluate(()=>preview.show(preview.nodes.get("meter2"),false));
  await check("141px 218px 141px",[38,151,390]);
  await page.evaluate(()=>{
    root.getElementById("rank").style.columnGap="10px";
    root.getElementById("meter").style.marginLeft="10px";
    root.getElementById("rank").syncSlotTracks();
  });
  await check("126px 228px 126px",[31,156,397]);
  await page.evaluate(()=>root.getElementById("rank").style.width="320px");
  await check("84px 228px 99px",[10,114,342]);
  await page.evaluate(()=>preview.show(preview.nodes.get("meter2"),true));
  await check("84px 260px 99px",[10,130,374,104]);
  console.log("Fixed Flex column widths, alignment, resize, margins and visibility OK");
}

async function testCanvasStability() {
  await page.reload();
  await page.waitForSelector("#widgetType option",{state:"attached"});
  await page.evaluate(()=>{
    const node=(id,yaml,children=[])=>({uid:id,id,type:"blank",yaml,children});
    doc.children=[
      node("flow_box","x: 10\ny: 10\nwidth: 500\nheight: 200\nlayoutMode: flex\nlayout: {gap: 10}",[node("flow_child","width: 90\nheight: 60")]),
      node("grid_box","x: 600\ny: 10\nwidth: 400\nheight: 200\nlayoutMode: grid\nlayout: {columns: 3, rows: 2}",[node("grid_child","width: 60\nheight: 50")]),
      node("plain_box","x: 20\ny: 230\nwidth: 100\nheight: 100")
    ];
    doc.css="";doc.cssTabs=[];doc.popups=[];selected="flow_box";raw=false;update();
  });
  await page.waitForSelector("#flow_box[data-guide]");
  await page.waitForSelector('#layoutHint:text("Flex")');
  const size=page.viewportSize();
  // Width-limited and height-limited fit, then a manually zoomed, scrolled view.
  const runs=[size,{width:1660,height:620},{width:1120,height:640}];
  for (const [i,dims] of runs.entries()) {
    await page.setViewportSize(dims);
    if (i===2) {
      await page.evaluate(()=>{ zoom=1; resize(); $("view").scrollTo(120,130); });
    }
    await page.evaluate(async ()=>{
      const frame=()=>new Promise(resolve=>requestAnimationFrame(resolve));
      await frame(); await frame(); await frame();
      window.framesSeen=[];
      const tick=()=>{
        const v=$("view"), b=$("frame").getBoundingClientRect();
        const state=[b.x,b.y,b.width,b.height,v.clientHeight,v.scrollTop,v.scrollLeft,scale];
        if (!framesSeen.length || framesSeen.at(-1).some((v,i)=>v!==state[i])) framesSeen.push(state);
        window.watchFrame=requestAnimationFrame(tick);
      };
      tick();
    });
    const select=async id=>{
      await page.click('#tree [data-id="'+id+'"] .tree-item');
      await page.waitForSelector("#"+id+'[data-guide="focus"]');
    };
    const edit=async (name,value)=>{
      const field=page.locator('[name="'+name+'"]');
      await page.evaluate(()=>window.previousNode=root.getElementById(current().n.id));
      await field.fill(value);
      await field.blur();
      await page.waitForFunction(()=>!previousNode.isConnected);
    };
    await edit("layout.gap",i%2===0?"15":"10");
    await select("flow_child");
    await edit("width",i%2===0?"92":"90");
    await select("grid_box");
    await edit("layout.gap",i%2===0?"12":"10");
    await select("grid_child");
    await edit("width",i%2===0?"62":"60");
    await page.evaluate(()=>status("跨格范围超出预设行列，".repeat(24),true));
    await page.waitForFunction(()=>$("status").scrollHeight > $("status").clientHeight);
    await select("plain_box");
    await select("flow_box");
    await page.waitForSelector('#layoutHint:text("Flex")');
    const frames=await page.evaluate(()=>{cancelAnimationFrame(watchFrame);return framesSeen;});
    assert.equal(frames.length,1,"Unexpected frame movement: "+JSON.stringify(frames.slice(0,6)));
    if(i===2) assert.deepEqual(frames[0].slice(5,7),[130,120]);
    console.log("Canvas stable",dims,frames[0]);
  }
  await page.setViewportSize(size);
}

async function testFixedFlexSpans() {
  await page.reload();
  await page.waitForSelector("#widgetType option",{state:"attached"});
  await page.evaluate(()=>{
    const box=(id,yaml,children=[])=>({uid:id,id,type:"blank",yaml,children});
    const panel=(id,x,slots,items)=>box(id,
      `x: ${x}\ny: 10\nwidth: 320\nheight: 150\nlayoutMode: flex\nlayout: {gap: 10, slots: {compact: false, ${slots}}}`,items);
    const fill="justify_self: stretch, align_self: stretch";
    doc.children=[
      panel("span_host",10,"rows: 2, columns: 3",[
        box("wide","width: 50\nheight: 20\nlayout_item: {grid_column: 1, grid_row: 1, "+fill+"}"),
        box("little","width: 50\nheight: 20\nlayout_item: {grid_column: 1, grid_row: 2}"),
        box("edge","width: 40\nheight: 30\nlayout_item: {grid_column: 3, grid_row: 1, "+fill+"}"),
      ]),
      panel("span_alt",350,"rows: 2",[
        box("fitted","fitWidth: true\nheight: 25\nlayout_item: {grid_column: 1 / 3, grid_row: 2, "+fill+"}",
          [box("inner","x: 0\ny: 0\nwidth: 25\nheight: 20")]),
        box("tall","width: 35\nheight: 25\nlayout_item: {grid_column: 3, grid_row: 1 / span 2, "+fill+"}"),
      ]),
    ];
    doc.popups=[];doc.css="";doc.cssTabs=[];
    selected="wide";raw=false;update();
  });
  const el=id=>page.locator("#"+id);
  const rect=id=>el(id).evaluate(d=>[d.offsetLeft,d.offsetTop,d.offsetWidth,d.offsetHeight]);
  const select=async id=>{
    await page.click('#tree [data-id="'+id+'"] .tree-item');
    await page.waitForSelector("#"+id+'[data-guide="focus"]');
  };
  const expectRect=async (id, expected)=>{
    await page.waitForFunction(([id, expected])=>{
      const d=root.getElementById(id);
      return d && [d.offsetLeft,d.offsetTop,d.offsetWidth,d.offsetHeight].every((v,i)=>v===expected[i]);
    },[id,expected]).catch(async err=>{assert.deepEqual(await rect(id),expected,id);throw err;});
  };
  const edit=async(name,value)=>{
    const field=page.locator('[name="'+name+'"]');
    await field.fill(String(value));
    await field.blur();
  };
  const drag=async (id,host,x,y)=>{
    const [a,b]=await Promise.all([el(id).boundingBox(),el(host).boundingBox()]);
    await page.mouse.move(a.x+15,a.y+10);
    await page.mouse.down();
    await page.mouse.move(b.x+b.width*x,b.y+b.height*y,{steps:9});
    await page.mouse.up();
  };
  await page.waitForSelector("#wide[data-guide]");
  await expectRect("fitted",[0,80,210,70]);
  await expectRect("tall",[220,0,100,150]);
  await edit("span_column",2);
  await expectRect("wide",[0,0,210,70]);
  assert.equal(await page.inputValue('[name="layout_item.grid_column"]'),"1");
  assert.equal(await page.inputValue('[name="span_column"]'),"2");
  const config=()=>page.evaluate(()=>doc.children[0].children.map(n=>n.yaml));
  const before=await config();
  await edit("span_row",2);
  assert.deepEqual(await config(),before);
  assert.match(await el("status").innerText(),/占用|重叠/);
  await select("edge");
  await edit("span_row",2);
  await expectRect("edge",[220,0,100,150]);
  await drag("wide","span_host",.15,.72);
  await expectRect("wide",[0,80,210,70]);
  await expectRect("little",[0,0,50,20]);
  await page.click("#undo");
  await expectRect("wide",[0,0,210,70]);
  await page.click("#redo");
  await expectRect("wide",[0,80,210,70]);
  await select("wide");
  const swapped=await config();
  await page.click("#copy");
  assert.match(await el("status").innerText(),/连续空槽/);
  assert.deepEqual(await config(),swapped);
  assert.equal(await page.inputValue('[name="layout_item.grid_column"]'),"1");
  await edit("layout_item.grid_column",2);
  assert.deepEqual(await config(),swapped);
  assert.equal(await page.inputValue('[name="layout_item.grid_column"]'),"1");
  await select("edge");
  await edit("span_row",1);
  await expectRect("edge",[220,0,100,70]);
  await drag("wide","span_host",.52,.72);
  await expectRect("wide",[110,80,210,70]);
  await page.click("#preview");
  await page.waitForSelector("#previewTheme:enabled");
  await expectRect("wide",[110,80,210,70]);
  await expectRect("fitted",[0,80,210,70]);
  await page.click("#preview");
  await page.waitForSelector("#wide[data-guide]");
  const saved=page.waitForResponse(r=>r.url().endsWith("/api/layout")&&r.request().method()==="PUT");
  await page.click("#save");
  assert.ok((await saved).ok());
  await page.reload();
  await page.waitForSelector("#wide[data-guide]");
  await expectRect("wide",[110,80,210,70]);
  await select("wide");
  assert.equal(await page.inputValue('[name="span_column"]'),"2");
  await drag("wide","span_alt",.98,.25);
  await page.waitForSelector("#span_alt > #wide");
  await page.waitForFunction(()=>root.getElementById("wide").style.gridColumnStart==="4");
  assert.equal(await el("wide").evaluate(d=>d.style.gridColumnEnd),"span 2");
  await select("wide");
  await page.click("#copy");
  const copy=await page.evaluate(()=>current().n.id);
  await page.waitForSelector("#span_alt > #"+copy);
  assert.equal(await el(copy).evaluate(d=>d.style.gridColumnEnd),"span 2");
  console.log("Fixed Flex spans, swap, conflicts, expansion, copy, preview and reload OK");
}

async function testFixedFlexSlots() {
  await page.reload();
  await page.waitForSelector("#widgetType option",{state:"attached"});
  await page.evaluate(()=>{
    const box=(id,yaml,children=[])=>({uid:id,id,type:"blank",yaml,children});
    doc.children=[
      box("presets","x: 10\ny: 10\nwidth: 340\nheight: 170\nlayoutMode: flex\nlayout: {gap: 10, slots: {rows: 2, columns: 3}}\nstyle: {padding: 10px}",
        ["card_a","card_b","card_c"].map(id=>box(id,"width: 60\nheight: 30"+(id==="card_c"?"\nlayoutMode: flex":"")))),
      box("preset_alt","x: 380\ny: 10\nwidth: 320\nheight: 150\nlayoutMode: flex\nlayout: {gap: 10, slots: {rows: 2, compact: false}}",
        ["alt_a","alt_b","alt_c"].map(id=>box(id,"width: 40\nheight: 20")))
    ];
    doc.popups=[];doc.css="#presets {display:flex !important}";doc.cssTabs=[];
    selected="presets";raw=false;update();
  });
  const el=id=>page.locator("#"+id);
  const select=async id=>{
    await page.click('#tree [data-id="'+id+'"] .tree-item');
    await page.waitForSelector("#"+id+'[data-guide="focus"]');
  };
  const at=id=>el(id).evaluate(d=>[d.offsetLeft,d.offsetTop]);
  const drag=async(id,x,y)=>{
    const [a,b]=await Promise.all([el(id).boundingBox(),el("presets").boundingBox()]);
    await page.mouse.move(a.x+a.width*.25,a.y+a.height*.25);
    await page.mouse.down();
    await page.mouse.move(b.x+b.width*x,b.y+b.height*y,{steps:8});
    await el(id).evaluate(d=>window.dragged=d);
    await page.mouse.up();
    await page.waitForFunction(()=>!window.dragged.isConnected);
  };
  const toggle=page.locator('[name="layout.slots.compact"]');
  await page.waitForSelector("#card_c[data-guide]");
  assert.equal(await toggle.isChecked(),true);
  await toggle.uncheck();
  await page.waitForFunction(()=>root.getElementById("presets")?.fixedFlex);
  assert.equal(await page.inputValue("[name=layoutMode]"),"flex");
  assert.deepEqual(await at("card_c"),[230,10]);
  assert.deepEqual(await at("alt_b"),[0,80]);
  assert.deepEqual(await at("alt_c"),[165,0]);
  await drag("card_c",.82,.74);
  assert.deepEqual(await at("card_c"),[230,90]);
  assert.deepEqual(await at("card_b"),[120,10]);
  assert.equal(await page.inputValue('[name="layout_item.grid_row"]'),"2");
  assert.equal(await page.inputValue('[name="layout_item.grid_column"]'),"3");
  await page.click("#undo");
  await page.waitForFunction(()=>root.getElementById("card_c").offsetTop===10);
  await page.click("#redo");
  await page.waitForFunction(()=>root.getElementById("card_c").offsetTop===90);
  await drag("card_a",.49,.72);
  assert.deepEqual(await at("card_a"),[120,90]);
  assert.deepEqual(await at("card_b"),[120,10]);
  // Dropping onto a sibling with its own Flex layout must exchange slots.
  await drag("card_a",.73,.62);
  assert.deepEqual(await at("card_a"),[230,90]);
  assert.deepEqual(await at("card_c"),[120,90]);
  await page.click("#preview");
  await page.waitForSelector("#previewTheme:enabled");
  await page.waitForFunction(()=>preview.nodes.get("presets")?.occupies);
  await page.evaluate(()=>{
    const panel=preview.nodes.get("presets");
    preview.show(panel,false);
    preview.show(panel,true);
  });
  assert.equal(await el("presets").evaluate(d=>getComputedStyle(d).display),"grid");
  assert.deepEqual(await at("card_a"),[230,90]);
  assert.deepEqual(await at("card_b"),[120,10]);
  await page.click("#preview");
  await page.waitForSelector("#card_a[data-guide]");
  const saved=page.waitForResponse(r=>r.url().endsWith("/api/layout")&&r.request().method()==="PUT");
  await page.click("#save");
  assert.ok((await saved).ok());
  await page.reload();
  await page.waitForSelector("#card_a[data-guide]");
  assert.deepEqual(await at("card_a"),[230,90]);
  assert.deepEqual(await at("card_b"),[120,10]);
  assert.deepEqual(await at("card_c"),[120,90]);
  const setSlot=async (axis,value)=>{
    const field=page.locator('[name="layout_item.grid_'+axis+'"]');
    await field.fill(String(value));
    await field.blur();
  };
  await select("card_a");
  await setSlot("column",2);
  await page.waitForFunction(()=>root.getElementById("card_a").offsetLeft===120);
  assert.deepEqual(await at("card_c"),[230,90]);
  await setSlot("row",1);
  await page.waitForFunction(()=>root.getElementById("card_a").offsetTop===10);
  assert.deepEqual(await at("card_b"),[120,90]);
  await page.click("#copy");
  const copy=await page.evaluate(()=>current().n.id);
  await page.waitForSelector("#"+copy+"[data-guide]");
  assert.deepEqual(await at(copy),[10,10]);
  assert.deepEqual(await at("card_a"),[120,10]);
  await select("alt_a");
  await page.click("#del");
  await page.waitForSelector("#alt_a",{state:"detached"});
  assert.deepEqual(await at("alt_b"),[0,80]);
  assert.deepEqual(await at("alt_c"),[165,0]);
  await drag("alt_b",.15,.74);
  await page.waitForSelector("#presets > #alt_b");
  assert.deepEqual(await at("alt_b"),[10,90]);
  assert.deepEqual(await at("alt_c"),[165,0]);
  await select("card_b");
  await page.click("#copy");
  await page.waitForSelector("#presets > div[data-uid]:nth-of-type(6)");
  await select("presets");
  await page.click("#add");
  assert.match(await el("status").innerText(),/Flex 槽位已满/);
  await toggle.check();
  await page.waitForFunction(()=>root.getElementById("presets")?.flexSlots?.columns===3);
  const packed=await el("presets").evaluate(d=>[...d.children].filter(c=>c.dataset.uid).map(c=>c.offsetTop));
  assert.deepEqual(packed,[10,10,10,50,50,50]);
  // With only rows specified the right edge exposes a new column.
  await select("preset_alt");
  const itemRect=await el("alt_c").boundingBox(), hostRect=await el("preset_alt").boundingBox();
  await page.mouse.move(itemRect.x+itemRect.width/3,itemRect.y+itemRect.height/3);
  await page.mouse.down();
  await page.mouse.move(hostRect.x+hostRect.width-2,hostRect.y+hostRect.height*.7,{steps:8});
  await page.mouse.up();
  await page.waitForFunction(()=>root.getElementById("alt_c").style.gridColumnStart==="3");
  assert.deepEqual(await at("alt_c"),[220,80]);
  console.log("Fixed Flex slots, swap, undo, preview, save/reload, deletion and compact toggle OK");
}
async function testFlexSlots() {
  await page.reload();
  await page.waitForSelector("#widgetType option",{state:"attached"});
  await page.evaluate(()=>{
    const box=(id,yaml,children=[])=>({uid:id,id,type:"blank",yaml,children});
    const panel=(id,x,layout,ids)=>box(id,"x: "+x+"\ny: 10\nwidth: 300\nheight: 160\nlayoutMode: flex\nlayout: {gap: 5, "+layout+"}",
      ids.map(k=>box(k,"width: 70\nheight: 40")));
    doc.children=[
      panel("target_panel",10,"slots: {rows: 2, columns: 3}",["alpha","beta","gamma","delta"]),
      panel("vertical_panel",330,"slots: {rows: 2}",["va","vb","vc","vd"]),
      panel("reverse_panel",650,"direction: row-reverse, slots: {columns: 2}",["ra","rb","rc"]),
      box("spare","x: 10\ny: 210\nwidth: 55\nheight: 40")
    ];
    doc.children[0].children.push(box("pin","x: 220\ny: 5\nwidth: 35\nheight: 40"));
    selected="target_panel";raw=false;update();
  });
  const el=id=>page.locator("#"+id);
  const coords=id=>el(id).evaluate(d=>[d.offsetLeft,d.offsetTop]);
  const ids=()=>el("target_panel").evaluate(d=>[...d.children].filter(c=>c.dataset.uid && c.style.position==="relative").map(c=>c.id));
  const drag=async(id,dest,x,y)=>{
    const [a,b]=await Promise.all([el(id).boundingBox(),el(dest).boundingBox()]);
    await page.mouse.move(a.x+a.width*.25,a.y+a.height*.25);
    await page.mouse.down();
    await page.mouse.move(b.x+b.width*x,b.y+b.height*y,{steps:6});
    await el(id).evaluate(d=>window.dragged=d);
    await page.mouse.up();
    await page.waitForFunction(()=>!window.dragged.isConnected);
  };
  await page.waitForSelector("#target_panel[data-guide]");
  await page.waitForSelector('#layoutHint:text("3 列")');
  assert.equal(await page.inputValue('[name="layout.slots.rows"]'),"2");
  assert.equal(await page.inputValue('[name="layout.slots.columns"]'),"3");
  assert.deepEqual(await coords("delta"),[0,45]);
  assert.deepEqual(await coords("pin"),[220,5]);
  assert.deepEqual(await coords("vc"),[75,0]);
  assert.deepEqual(await coords("ra"),[0,45]);
  // Check both the canvas and the hit map against measured, zoomed DOM boxes.
  const guides=async (id,source)=>page.evaluate(async ([id,source])=>{
    LayoutEditor.refresh();
    await new Promise(requestAnimationFrame);
    await new Promise(requestAnimationFrame);
    const host=root.getElementById(id), a=host.getBoundingClientRect();
    const ctx=document.getElementById("layoutOverlay").getContext("2d");
    const orig=ctx.strokeRect, drawn=[];
    const local=(x,y,w,h)=>[x-a.x,y-a.y,w,h].map(v=>Math.round(v/scale));
    ctx.strokeRect=function(x,y,w,h) {
      if (this.strokeStyle==="#38afed") drawn.push(local(x-.5,y-.5,w+1,h+1));
      return orig.call(this,x,y,w,h);
    };
    LayoutEditor.schedule();
    await new Promise(requestAnimationFrame);
    ctx.strokeRect=orig;
    const hit=(x,y)=>LayoutEditor.hoverAt(root.getElementById(source),{clientX:x,clientY:y})?.slot;
    const hits=[...host.children].filter(d=>d.dataset.uid && d.style.position==="relative").map(d=>{
      const r=d.getBoundingClientRect();
      return [hit(r.left+r.width*.55,r.top+r.height*.55),local(r.x,r.y,r.width,r.height)];
    });
    const centers=drawn.map(([x,y,w,h])=>hit(a.left+(x+w/2)*scale,a.top+(y+h/2)*scale));
    LayoutEditor.refresh();
    await new Promise(requestAnimationFrame);
    await new Promise(requestAnimationFrame);
    return {drawn,hits,centers};
  },[id,source]);
  const checkGuides=async (id,source,expected)=>{
    const {drawn,hits,centers}=await guides(id,source);
    assert.ok(drawn.length);
    assert.deepEqual(centers,drawn.map((_,i)=>i));
    if (expected) assert.deepEqual(drawn,expected);
    for(const [slot,r] of hits) assert.deepEqual(drawn[slot],r);
  };
  await checkGuides("target_panel","spare",[
    [0,0,70,40],[75,0,70,40],[150,0,70,40],
    [0,45,70,40],[75,45,70,40],[150,45,70,40]
  ]);
  await page.click("#plus");
  await checkGuides("target_panel","spare");
  await page.click("#zoom");
  await checkGuides("target_panel","spare");
  await el("alpha").evaluate(d=>{d.style.width="105px";d.style.height="54px";});
  await checkGuides("target_panel","spare",[
    [0,0,105,54],[110,0,70,40],[185,0,70,40],
    [0,59,70,40],[75,59,70,40],[150,59,70,40]
  ]);
  await el("alpha").evaluate(d=>{d.style.width="70px";d.style.height="40px";});
  await drag("alpha","target_panel",.83,.73);
  assert.deepEqual(await ids(),["beta","gamma","delta","alpha"]);
  assert.deepEqual(await coords("alpha"),[0,45]);
  await page.click("#undo");
  await page.waitForFunction(()=>root.getElementById("alpha").offsetTop===0);
  await drag("spare","target_panel",.39,.16);
  assert.deepEqual(await ids(),["alpha","spare","beta","gamma","delta"]);
  await page.click('#tree [data-id="va"] .tree-item');
  await page.waitForSelector('#va[data-guide="focus"]');
  const panelRect=await el("target_panel").boundingBox();
  await page.locator('#tree [data-id="va"] .tree-item').dragTo(el("target_panel"),{
    targetPosition:{x:panelRect.width*.85,y:panelRect.height*.75}
  });
  await page.waitForSelector("#target_panel > #va");
  assert.deepEqual(await ids(),["alpha","spare","beta","gamma","delta","va"]);
  await page.click('#tree [data-id="target_panel"] .tree-item');
  await page.click("#add");
  assert.match(await el("status").innerText(),/Flex 槽位已满/);
  assert.equal((await ids()).length,6);
  await page.click('#tree [data-id="alpha"] .tree-item');
  await page.waitForSelector('#alpha[data-guide="focus"]');
  await page.click("#copy");
  assert.match(await el("status").innerText(),/Flex 槽位已满/);
  assert.equal(await page.evaluate(()=>doc.children[0].children.length),7);
  await page.click('#tree [data-id="target_panel"] .tree-item');
  await page.waitForSelector('#target_panel[data-guide="focus"]');
  await page.click("#preview");
  await page.waitForSelector("#previewTheme:enabled");
  await page.waitForFunction(()=>preview.nodes.get("va")?.occupies);
  assert.deepEqual(await coords("va"),[150,45]);
  assert.deepEqual(await coords("vc"),[0,45]);
  assert.deepEqual(await coords("ra"),[0,45]);
  await page.evaluate(()=>preview.show(preview.nodes.get("alpha"),false));
  assert.deepEqual(await coords("gamma"),[135,0]);
  await page.evaluate(()=>preview.show(preview.nodes.get("alpha"),true));
  assert.deepEqual(await coords("gamma"),[0,45]);
  await page.click("#preview");
  await page.waitForSelector("#target_panel[data-guide]");
  const change=async (key,value)=>{
    const field=page.locator('[name="layout.slots.'+key+'"]');
    await field.fill(value);
    await field.blur();
  };
  await change("columns","");
  await page.waitForFunction(()=>root.getElementById("target_panel").flexSlots?.columns===0);
  assert.deepEqual(await coords("beta"),[75,0]);
  await change("rows","");
  await page.waitForFunction(()=>!root.getElementById("target_panel").flexSlots);
  await change("columns","2");
  await page.waitForFunction(()=>root.getElementById("target_panel").flexSlots?.columns===2);
  assert.deepEqual(await coords("delta"),[0,90]);
  await page.evaluate(()=>{
    const panel=doc.children[0];
    panel.yaml="x: 10\ny: 10\nwidth: 300\nheight: 160\nlayoutMode: flex\nlayout: {gap: 5, slots: {rows: 2, columns: 3}}\nstyle: {padding: 10px}";
    panel.children=panel.children.slice(0,1);
    panel.children[0].yaml="width: 72\nheight: 34\nlayout_item: {margin_left: 4, margin_right: 2, margin_top: 3, margin_bottom: 1}";
    update();
  });
  await page.waitForFunction(()=>root.getElementById("alpha").offsetWidth===72);
  await checkGuides("target_panel","vb",[
    [14,13,72,34],[97,13,72,34],[180,13,72,34],
    [14,56,72,34],[97,56,72,34],[180,56,72,34]
  ]);
  await page.evaluate(()=>{
    doc.children[0].children[0].yaml="width: 72\nheight: 34\nlayout_item: {flex_grow: 1}";
    update();
  });
  await page.waitForFunction(()=>root.getElementById("alpha").offsetWidth===280);
  await checkGuides("target_panel","vb");
  for (const id of ["vertical_panel","reverse_panel"]) {
    await page.click('#tree [data-id="'+id+'"] .tree-item');
    await page.waitForSelector("#"+id+'[data-guide="focus"]');
    await checkGuides(id,"alpha");
  }
  await page.evaluate(()=>{
    const panel=doc.children[1];
    panel.yaml="x: 330\ny: 10\nwidth: 300\nheight: 90\noverflow_y: auto\nlayoutMode: flex\nlayout: {gap: 5, slots: {columns: 1}}";
    selected=panel.uid;
    update();
  });
  await page.waitForFunction(()=>root.getElementById("vertical_panel").flexSlots?.columns===1);
  await el("vertical_panel").evaluate(d=>d.scrollTop=d.scrollHeight);
  await page.waitForFunction(()=>root.getElementById("vertical_panel").scrollTop>0);
  await page.evaluate(()=>{
    const item=root.getElementById("vd"), r=item.getBoundingClientRect();
    const plan=LayoutEditor.hoverAt(root.getElementById("vb"),{clientX:r.x+r.width/2,clientY:r.y+r.height/2});
    if(plan?.slot!==2 || Math.abs(plan.marker.y-r.y)>.1) throw Error("scrolled Flex target drift");
    LayoutEditor.refresh();
  });
  await page.reload();
  await page.waitForSelector("#widgetType option",{state:"attached"});
  console.log("Flex slots, measured guides, compaction, capacity, reverse, expansion and preview OK");
}
async function testLayoutTools() {
  await page.reload();
  await page.waitForSelector("#widgetType option",{state:"attached"});
  await page.evaluate(()=>{
    const node=(id,yaml,children=[])=>({uid:id,id,type:"blank",yaml,children});
    doc.children=[
      node("flex_panel","x: 10\ny: 10\nwidth: 450\nheight: 150\nlayoutMode: flex\nlayout: {gap: 10, wrap: nowrap}\nstyle: {padding: 10px}",[
        node("first_item","width: 80\nheight: 60\nlayout_item: {order: 1, margin_left: 10}"),
        node("last_item","width: 80\nheight: 60\nlayout_item: {order: 2}"),
        node("loose","x: 310\ny: 90\nwidth: 60\nheight: 40")]),
      node("grid_panel",'x: 500\ny: 10\nwidth: 450\nheight: 210\nlayoutMode: grid\nlayout: {columns: 3, rows: 2, gap: 10}\nstyle: {padding: 10px, grid-template-areas: \'"title title ." "left right ."\'}',[
        node("title_cell","width: 55\nheight: 50\nstyle: {grid-area: title}"),
        node("left_cell","width: 55\nheight: 50\nstyle: {grid-area: left}"),
        node("right_cell","width: 55\nheight: 50\nstyle: {grid-area: right}")])
    ];
    selected="first_item";raw=false;update();
  });
  const node=id=>page.locator("#"+id);
  const children=id=>node(id).evaluate(d=>[...d.children].filter(c=>c.dataset.uid).map(c=>c.id));
  const drag=async (id,dest,x,y)=>{
    await page.waitForFunction(()=>!canvasDrag);
    const [a,b]=await Promise.all([node(id).boundingBox(),node(dest).boundingBox()]);
    await page.mouse.move(a.x+a.width*.25,a.y+a.height*.25);
    await page.mouse.down();
    await page.mouse.move(b.x+b.width*x,b.y+b.height*y,{steps:6});
    await node(id).evaluate(d=>window.dragged=d);
    await page.mouse.up();
    await page.waitForFunction(()=>!window.dragged.isConnected);
  };
  await page.waitForSelector("#layoutOverlay:visible");
  await page.waitForSelector('#layoutHint:text("Flex")');
  assert.equal(await node("first_item").evaluate(d=>d.offsetLeft),20);
  await page.click("#layoutGuides");
  await page.waitForSelector("#layoutOverlay",{state:"hidden"});
  await page.click("#layoutGuides");
  await drag("first_item","last_item",.85,.4);
  assert.deepEqual(await children("flex_panel"),["last_item","first_item","loose"]);
  assert.deepEqual(await page.evaluate(()=>doc.children[0].children.map(c=>c.id)),["last_item","first_item","loose"]);
  await page.click("#undo");
  await page.waitForFunction(()=>root.getElementById("flex_panel").firstElementChild.id==="first_item");
  await page.click("#redo");
  await page.waitForFunction(()=>root.getElementById("flex_panel").firstElementChild.id==="last_item");
  await page.fill('[name="layout_item.margin_left"]',"0");
  await page.locator('[name="layout_item.margin_left"]').blur();
  await page.fill('[name="layout_item.flex_grow"]',"2");
  await page.locator('[name="layout_item.flex_grow"]').blur();
  await page.waitForFunction(()=>root.getElementById("first_item").offsetWidth===340);
  await page.selectOption('[name=placement]',"absolute");
  await page.waitForFunction(()=>root.getElementById("first_item").style.position==="absolute");
  await page.selectOption('[name=placement]',"auto");
  await page.waitForFunction(()=>root.getElementById("first_item").offsetWidth===340);
  await page.click("#plus");
  await drag("left_cell","right_cell",.4,.5);
  assert.equal(await page.evaluate(()=>cfg(current().n).style["grid-area"]),"right");
  assert.equal(await node("right_cell").evaluate(d=>d.style.gridColumnStart),"1");
  assert.deepEqual(await children("grid_panel"),["title_cell","right_cell","left_cell"]);
  await page.click("#up");
  await page.waitForFunction(()=>root.getElementById("left_cell").style.gridColumnStart==="1");
  assert.deepEqual(await children("grid_panel"),["title_cell","left_cell","right_cell"]);
  await page.click("#undo");
  await page.waitForFunction(()=>root.getElementById("left_cell").style.gridColumnStart==="2");
  await drag("left_cell","grid_panel",.82,.77);
  assert.equal(await node("left_cell").evaluate(d=>d.style.gridColumnStart),"3");
  await page.waitForSelector('#layoutHint:text("Grid")');
  assert.equal(await page.locator("#gridNames option").count(),3);
  await page.fill('[name="layout_item.grid_column"]',"2");
  await page.locator('[name="layout_item.grid_column"]').blur();
  await page.waitForFunction(()=>root.getElementById("left_cell").style.gridColumnStart==="2");
  await page.fill("[name=span_column]","2");
  await page.locator("[name=span_column]").blur();
  await page.waitForFunction(()=>root.getElementById("left_cell").style.gridColumnEnd==="span 2");
  await page.click("#undo");
  await page.waitForFunction(()=>root.getElementById("left_cell").style.gridColumnEnd==="span 1");
  await page.click("#undo");
  await page.waitForFunction(()=>root.getElementById("left_cell").style.gridColumnStart==="3");
  await drag("last_item","grid_panel",.82,.24);
  assert.ok((await children("grid_panel")).includes("last_item"));
  await drag("first_item","grid_panel",.82,.24);
  assert.ok((await children("flex_panel")).includes("first_item"));
  await drag("last_item","flex_panel",.12,.28);
  assert.equal((await children("flex_panel"))[0],"last_item");
  await page.click("#preview");
  await page.waitForSelector('#first_item:not([data-guide])');
  assert.equal(await node("layoutOverlay").isVisible(),false);
  assert.equal(await node("layoutGuides").isVisible(),false);
  assert.equal(await node("first_item").evaluate(d=>d.offsetWidth),340);
  assert.equal(await node("left_cell").evaluate(d=>d.style.gridColumnStart),"3");
  await page.click("#preview");
  await page.waitForSelector("#left_cell[data-guide]");
  await page.click('#tree [data-id="grid_panel"] .tree-item');
  await page.click("#add");
  await page.waitForSelector("#grid_panel > #box_1");
  await page.click('#tree [data-id="grid_panel"] .tree-item');
  await page.click("#add");
  await page.waitForSelector("#grid_panel > #box_2");
  await page.click('#tree [data-id="grid_panel"] .tree-item');
  await page.click("#add");
  assert.match(await node("status").innerText(),/网格已满/);
  assert.equal(await page.evaluate(()=>doc.children[1].children.length),5);
  await page.evaluate(()=>{
    const panel=doc.children[0];
    panel.yaml="x: 10\ny: 10\nwidth: 210\nheight: 125\nlayoutMode: flex\nlayout: {direction: row-reverse, wrap: wrap, gap: 10}";
    panel.children=["one","two","three"].map(id=>({id,uid:id,type:"blank",yaml:"width: 80\nheight: 50"}));
    selected="flex_panel";update();
  });
  await page.waitForSelector("#three");
  assert.deepEqual(await node("three").evaluate(d=>[d.offsetLeft,d.offsetTop]),[0,0]);
  assert.deepEqual(await node("one").evaluate(d=>[d.offsetLeft,d.offsetTop]),[0,60]);
  await drag("one","three",.1,.3);
  assert.deepEqual(await children("flex_panel"),["two","three","one"]);
  await page.click("#undo");
  await page.waitForFunction(()=>root.getElementById("one").offsetTop===60);
  await page.click('#tree [data-id="two"] .tree-item');
  await page.waitForSelector('#two[data-guide="focus"]');
  await page.locator('#tree [data-id="two"] .tree-item').dragTo(node("three"),{targetPosition:{x:3,y:6}});
  await page.waitForFunction(()=>root.getElementById("two").offsetLeft===0);
  assert.deepEqual(await children("flex_panel"),["one","three","two"]);
  await page.evaluate(()=>{
    const panel=doc.children[0];
    panel.yaml="x: 10\ny: 10\nwidth: 450\nheight: 150\nlayoutMode: flex\nlayout: {gap: 10, wrap: nowrap}\nstyle: {padding: 10px}";
    const [a,b,c]=panel.children;
    a.yaml+="\nlayout_item: {margin_left: 10, margin_right: 5, margin_top: 4, margin_bottom: 3}";
    b.yaml+="\nlayout_item: {flex_grow: 1}";
    c.yaml+="\nlayout_item: {flex_grow: 2}";
    update();
  });
  await page.waitForFunction(()=>root.getElementById("three").offsetWidth===105);
  assert.deepEqual(await node("two").evaluate(d=>[d.offsetLeft,d.offsetWidth]),[230,210]);
  await page.reload();
  await page.waitForSelector("#widgetType option",{state:"attached"});
  console.log("Layout guides, reorder, swap, cross-container move and preview OK");
}
async function testLayout(){
  await page.waitForSelector("#widgetType option",{state:"attached"});
  await page.click("#add");
  await page.selectOption("[name=layoutMode]","grid");
  await page.fill('[name="layout.columns"]',"60px 1fr");
  await page.locator('[name="layout.columns"]').blur();
  await page.click("#yaml");
  await page.fill("#fields textarea","width: 380\nheight: 200\nlayoutMode: grid\nlayout: {columns: '60px 1fr', gap: 10}\nstyle: {padding: 10px}");
  await page.click("#props");
  await page.fill('[name="style.grid-template-areas"]','"icon title"\n"icon value"');
  await page.locator('[name="style.grid-template-areas"]').blur();
  await page.click("#add");
  assert.equal(await page.inputValue('[name=x]'),"");
  await page.fill('[name="style.grid-area"]',"title");
  await page.locator('[name="style.grid-area"]').blur();
  await page.waitForFunction(()=>root.getElementById("box_2")?.offsetLeft===80 && root.getElementById("box_2").style.gridRow==="1 / span 1");
  await page.fill('[name=width]',"50%");
  await page.locator('[name=width]').blur();
  await page.waitForFunction(()=>root.getElementById("box_2")?.offsetWidth===180);
  const b=await page.locator("#box_2").boundingBox();
  await page.mouse.move(b.x+6,b.y+6);
  await page.keyboard.down("Alt");
  await page.mouse.down();
  await page.mouse.move(b.x+25,b.y+23,{steps:3});
  await page.mouse.up();
  await page.keyboard.up("Alt");
  await page.waitForFunction(()=> {
    const child=root.getElementById("box_2");
    return child?.style.position==="absolute" && child.offsetLeft>80 &&
      child.offsetLeft===Number(document.querySelector("[name=x]").value)+10;
  });
  await page.click('button:text("恢复自动排布")');
  await page.waitForFunction(()=>root.getElementById("box_2")?.offsetLeft===80);
  await page.fill('[name=x]',"0");
  await page.locator('[name=x]').blur();
  await page.waitForFunction(()=>root.getElementById("box_2")?.offsetLeft===10);
  await page.click('button:text("恢复自动排布")');
  await page.click('#tree [data-id="box_1"] .tree-item');
  await page.selectOption('[name=layoutMode]',"flex");
  await page.waitForFunction(()=>root.getElementById("box_1")?.style.display==="flex");
  await page.reload();
  await page.waitForSelector("#widgetType option",{state:"attached"});
}
async function testEditorTheme(){
  await page.emulateMedia({colorScheme:"light"});
  const theme = page.locator("#editorTheme");
  const expectTheme = value=>page.waitForFunction(v=>document.documentElement.dataset.editorTheme===v,value);
  await expectTheme("light");
  const stage=()=>page.locator("#stage").evaluate(e=>getComputedStyle(e).color);
  const original=await stage();
  await page.emulateMedia({colorScheme:"dark"});
  await expectTheme("dark");
  assert.equal(await stage(),original);
  await theme.click();
  await expectTheme("light");
  await page.reload();
  await expectTheme("light");
  assert.equal(await theme.getAttribute("data-mode"),"light");
  await theme.click();
  await expectTheme("dark");
  await theme.click();
  assert.equal(await theme.getAttribute("data-mode"),"auto");
  await page.emulateMedia({colorScheme:"light"});
  await expectTheme("light");
}
async function testPreviewTheme(){
  const toggle=page.locator("#previewTheme");
  assert.equal(await toggle.isVisible(),false);
  await page.click("#css");
  await page.fill("#sheet",`:root[data-theme="light"] { --demo-theme: #ddeeff; --demo-ink: #112233; }
:root[data-theme="dark"] { --demo-theme: #112233; --demo-ink: #ddeeff; }
#label_1 { letter-spacing: [[[ if(entity?.state==="dark"){return 2;} return 1; ]]]; }`);
  await page.click("#apply");
  await page.click("#automation");
  page.once("dialog", d=>d.accept("执行链"));
  await page.click("#automationExample");
  assert.match(await page.inputValue("#automationYaml"), /- if:[\s\S]*delay: 300ms/);
  await page.click("#automationCancel");
  await page.click("#automation");
  await page.fill("#automationYaml", "automations:\n  - entity: panel.backlight\n    on_value:\n      - if: {condition: {entity: panel.backlight}, then: [{action: none}]}");
  await page.click("#automationSave");
  await page.waitForSelector('#automationError:text("缺少 state")');
  await page.fill("#automationYaml",`automations:
  - id: theme_sync
    entity: panel.theme_current
    trigger_on_initial_state: true
    on_value:
      - if:
          condition: {entity: panel.theme_current, state: dark}
          then:
            - action: js
              code: '[[[ setCssGroup("theme", "dark"); ]]]'
          else:
            - action: js
              code: '[[[ setCssGroup("theme", "light"); ]]]'
  - id: preview_action_sync
    variable: --tapped
    scope: session
    on_value:
      then:
        - condition: {variable: --tapped, value: "yes"}
        - set_css_variable: {variable: --preview-done, value: "ok"}`);
  await page.click("#automationSave");
  await page.waitForSelector("#automationDialog",{state:"hidden"});
  await page.selectOption("#widgetType","label");
  await page.click("#add");
  const show=page.locator('[name="show_container"]');
  const template='[[[\n  return states["panel.backlight"]?.state === "on";\n]]]';
  await show.fill(template.slice(0,-3));
  assert.equal(await show.getAttribute("aria-invalid"),"true");
  await show.fill(template);
  assert.equal(await show.getAttribute("aria-invalid"),"false");
  await show.blur();
  await page.click("#yaml");
  assert.match(await page.inputValue("#fields textarea"), /show_container:[\s\S]*panel\.backlight/);
  const yaml=page.locator("#fields textarea");
  const nestedYaml="styles:\n  container:\n    padding: 4px\n  items:\n    layout:\n      display: grid\nrows:\n  - - id: home\n      text: Home\n    - id: next\n      text: Next\nwidth: 217\nshow_container: |\n  [[[\n    return {a: 1};\n  ]]]";
  await yaml.fill(nestedYaml);
  const foldButton=label=>page.locator('#fields [aria-label="'+label+'"]');
  assert.equal(await page.locator("#fields .fold-child").count(),4);
  await foldButton("折叠 styles.items").click();
  await foldButton("折叠 rows.项 1").click();
  assert.equal(await yaml.inputValue(),nestedYaml.replace("\n    layout:\n      display: grid","").replace("\n      text: Home",""));
  await foldButton("折叠 styles").click();
  assert.equal(await foldButton("展开 styles.items").count(),0);
  await yaml.evaluate(t=>{t.focus();const i=t.value.indexOf("217")+3;t.setSelectionRange(i,i);});
  await yaml.press("0");
  await foldButton("展开 styles").click();
  await foldButton("展开 styles.items").click();
  await foldButton("展开 rows.项 1").click();
  assert.equal(await yaml.inputValue(),nestedYaml.replace("217","2170"));
  const originalYaml="style:\n  color: '#ffffff'\n  # keep\nwidth: 217\nshow_container: |\n  [[[\n    return true;\n  ]]]";
  await yaml.fill(originalYaml);
  await page.click('#fields [aria-label="折叠 style"]');
  assert.equal(await yaml.inputValue(),"style:\nwidth: 217\nshow_container: |\n  [[[\n    return true;\n  ]]]");
  await yaml.evaluate(t=>{
    t.focus();
    const pos=t.value.indexOf("217")+2;
    t.setSelectionRange(pos,pos+1);
  });
  await yaml.press("8");
  await page.click('#fields [aria-label="展开 style"]');
  assert.equal(await yaml.inputValue(),originalYaml.replace("217","218"));
  await yaml.fill("- action: delay\n  duration: 200\n- action: delay\n  duration: 100");
  await page.click('#fields [aria-label="折叠 项 1"]');
  assert.equal(await yaml.inputValue(),"- action: delay\n- action: delay\n  duration: 100");
  await yaml.evaluate(t=>{ t.focus(); t.setSelectionRange(15,15); });
  await yaml.press("Backspace");
  assert.match(await yaml.inputValue(),/duration: 200/);
  await yaml.fill(originalYaml.replace("217","218"));
  await page.click('#fields [aria-label="全部折叠"]');
  assert.equal(await yaml.inputValue(),"style:\nwidth: 218\nshow_container: |");
  await page.click("#props");
  await page.click("#yaml");
  await page.click('#fields [aria-label="全部展开"]');
  assert.equal(await yaml.inputValue(),originalYaml.replace("217","218"));
  await page.fill("#fields textarea", "width: 217\nshow_container: false\nstyle: {opacity: 0.8, display: none}");
  await page.waitForFunction(()=> {
    const node=root.getElementById("label_1");
    return node?.offsetWidth===217 && getComputedStyle(node).opacity==="0.8";
  });
  await page.fill("#fields textarea",`width: 220
height: 50
text: '[[[ return theme.name + "/" + states["panel.theme_current"].state; ]]]'
entity: panel.theme_current
tap_action:
  - if:
      condition: {template: '[[[ return theme.name === entity.state; ]]]'}
      then:
        - set_css_variable: {variable: --tapped, value: "yes"}
        - wait_until:
            condition: {variable: --preview-done, value: ok}
            timeout: 2s
        - set_css_variable: {variable: --chain-end, value: done}
styles:
  container:
    background-color: 'var(--demo-theme, #ffffff)'
    padding: '[[[ return entity.state==="dark" ? "2px 4px" : "3px 6px"; ]]]'
  text:
    color: |-
      [[[
        if(entity?.state==="dark"){return "var(--demo-ink)";}
        return cssVar("--demo-ink");
      ]]]
    font-size: '[[[ return entity.state==="dark" ? 20 : 16; ]]]'`);
  await page.click("#preview");
  await page.waitForSelector("#previewTheme:enabled");
  const original=(await toggle.innerText()).includes("浅色")?"dark":"light";
  const other=original==="dark"?"light":"dark";
  const check=async theme=>page.waitForFunction(t=>{
    const el=root.getElementById("label_1");
    return el?.querySelector("span[data-mode]")?.textContent===t+"/"+t &&
      getComputedStyle(el).fontSize===(t==="dark"?"20px":"16px") &&
      getComputedStyle(el).letterSpacing===(t==="dark"?"2px":"1px") &&
      getComputedStyle(el).paddingLeft===(t==="dark"?"4px":"6px") &&
      getComputedStyle(el).color===(t==="dark"?"rgb(221, 238, 255)":"rgb(17, 34, 51)") &&
      getComputedStyle(el).backgroundColor===(t==="dark"?"rgb(17, 34, 51)":"rgb(221, 238, 255)");
  },theme);
  await check(original);
  await toggle.click();
  await check(other);
  await page.click("#label_1");
  await page.waitForFunction(()=>document.querySelector("#stage").style.getPropertyValue("--chain-end").trim()==="done");
  await page.click("#preview");
  assert.equal(await toggle.isVisible(),false);
  await page.click("#preview");
  await page.waitForSelector("#previewTheme:enabled");
  await check(other);
  assert.equal(await page.locator("#stage").evaluate(s=>s.style.getPropertyValue("--chain-end").trim()), "done");
  await page.click("#previewReset");
  await page.waitForSelector("#previewTheme:enabled");
  await check(original);
  assert.equal(await page.locator("#stage").evaluate(s=>s.style.getPropertyValue("--chain-end")), "");
  await page.reload();
  await page.waitForSelector("#widgetType option",{state:"attached"});
}
async function checkInspectorScroll(name,value) {
  const input=page.locator('[name="'+name+'"]');
  const top=await input.evaluate(e=>{
    e.focus({preventScroll:true});
    e.scrollIntoView({block:"center",behavior:"instant"});
    return document.getElementById("fields").scrollTop;
  });
  assert.ok(top>100,name);
  await input.selectOption(value);
  await page.waitForFunction(([key,val])=>document.querySelector('[name="'+key+'"]')?.value===val,[name,value]);
  assert.equal(await page.locator("#fields").evaluate(f=>f.scrollTop),top,name+" scroll");
  assert.equal(await input.evaluate(e=>e===document.activeElement),true,name+" focus");
  return top;
}
async function testIncrementalEditing() {
  await page.waitForFunction(()=>!!editBase && !editFlight);
  const result=await page.evaluate(async()=>{
    const idle=async()=>{
      const start=performance.now();
      while(editFlight || mountedEdit?.token!==seq) {
        if(performance.now()-start>3500)throw Error($("status").textContent);
        await new Promise(r=>requestAnimationFrame(r));
      }
    };
    $("widgetType").value="label";
    $("addRoot").click();
    await idle();
    const a=current().n, host=root.getElementById(a.id),row=treeView.nodes.get(a.uid).row;
    $("addRoot").click();
    await idle();
    const b=current().n,version=editBase.version;
    choose(a);choose(b);
    const silent=!editFlight && version===editBase.version;
    $("yaml").click();
    const input=$("fields").querySelector("textarea");
    for(const text of ["draft","latest"]){
      input.value="width: 120\ntext: "+text;
      input.dispatchEvent(new Event("input",{bubbles:true}));
    }
    await idle();
    const label=()=>root.getElementById(b.id).textContent;
    const latest=label();
    $("undo").click();await idle();
    const previous=label();
    $("redo").click();await idle();
    const same=host===root.getElementById(a.id)&&row===treeView.nodes.get(a.uid).row;
    // Model an evicted base. A full retry must restore this edit.
    const session=editBase.session;
    editBase.version++;
    current().n.yaml="text: restored";update();await idle();
    if (!editBase.frame.capacity?.widgets?.[a.id]?.static) throw Error("missing capacity data");
    $("sceneCapacity").click();
    $("capacitySearch").value=a.id;
    $("capacitySearch").dispatchEvent(new Event("input"));
    $("capacityRank").querySelector("button").click();
    if(current().n.id!==a.id || $("capacityDialog").open) throw Error("capacity navigation");
    return [silent,same,latest,previous,session!==editBase.session,label()];
  });
  assert.deepEqual(result,[true,true,"latest","draft",true,"restored"]);
}

async function testSizeTransitions(){
  await page.waitForSelector("#addRoot");
  await page.evaluate(()=>{
    const car="{carousel: {interval: 550, duration: 200, messages: [Hi, LongerCaption]}}";
    doc.css=":root{--extent:80px}";doc.cssTabs=[];
    const add=(id,type,yaml)=>({uid:id,id,type,yaml});
    doc.children=[
      add("sz","blank","width: var(--extent)\nheight: '[[[ return 40; ]]]'\nstyle: {transition: 'width 300ms linear, height 400ms linear 30ms'}"),
      add("caption","label","x: 150\ny: 100\nwidth: auto\nheight: 45\ntext: "+car+"\nstyles: {container: {transition: width 200ms linear}}"),
      add("badge","button","x: 50%\ny: 185\nwidth: auto\nheight: 50\nstyle: {transform: translateX(-50%), transition: width 200ms linear}\ntext: icon\ntext2: "+car+"\nstyles:\n  layout: {display: grid, grid-template-columns: 30px 1fr, grid-template-rows: 1fr, grid-template-areas: '\"text text2\"'}")
    ];
    selected="badge";raw=false;update();
  });
  await page.waitForFunction(()=>root.querySelector("#badge [data-carousel]")?.textContent==="Hi");
  assert.equal(await page.locator('[name="style.transition"]').inputValue(),"width 200ms linear");
  await page.click("#preview");
  await page.waitForSelector("#status:text('实时预览')");
  const result=await page.evaluate(async()=>{
    const box=root.getElementById("sz");
    const initial=[box.offsetWidth,box.offsetHeight,box.getAnimations().length];
    const prop=box.style.height.match(/--hmi-js-\d+/)[0];
    box.style.setProperty("--extent","160px");
    applyBindings({["sz/"+prop]:{value:"100px"}},new Map());
    for(const a of box.getAnimations()){
      const t=a.effect.getTiming();
      a.pause();a.currentTime=t.delay+t.duration/2;
    }
    const mid=[box.offsetWidth,box.offsetHeight];
    for(const a of box.getAnimations())a.finish();
    const end=[box.offsetWidth,box.offsetHeight];
    const sizes={},start=performance.now();
    while(performance.now()-start<1750){
      for(const id of ["caption","badge"]){
        const d=root.getElementById(id), slot=d.querySelector("[data-carousel]");
        const s=sizes[id]??={grow:[],exit:[],shrink:[],error:0};
        const w=d.offsetWidth;
        if(id==="badge"){
          const box=d.getBoundingClientRect(),host=$("stage").getBoundingClientRect();
          s.error=Math.max(s.error,Math.abs((box.left+box.right-host.left-host.right)/2));
        }
        if(slot.firstElementChild.textContent==="LongerCaption")s.grow.push(w);
        else if(slot.childElementCount>1)s.exit.push(w);
        else if(s.exit.length)s.shrink.push(w);
      }
      await new Promise(requestAnimationFrame);
    }
    return {initial,mid,end,sizes};
  });
  console.log("Size transitions",JSON.stringify(result));
  assert.deepEqual(result.initial,[80,40,0]);
  assert.deepEqual(result.mid,[120,70]);
  assert.deepEqual(result.end,[160,100]);
  for(const [id,s] of Object.entries(result.sizes)){
    assert.ok(s.error<1,id+" lost center");
    assert.ok(new Set(s.grow).size>=3&&new Set(s.shrink).size>=3,id+" no interpolation");
    assert.ok(s.exit.length&&s.exit.every(w=>w===Math.max(...s.grow)),id+" early shrink");
    assert.ok(s.grow.every((v,i)=>!i||v>=s.grow[i-1])&&s.shrink.every((v,i)=>!i||v<=s.shrink[i-1]),id+" wrong direction");
  }
}

async function testTextCarousel(){
  await page.waitForSelector("#addRoot");
  await page.evaluate(()=>{
    const car="{carousel: {interval: 450, duration: 200, messages: [Hi, {text: SKIP, show: false}, LongerCaption]}}";
    const add=(id,type,x,yaml)=>({uid:id,id,type,yaml:"height: 80\ny: 10\nx: "+x+"\n"+yaml});
    doc.children=[
      add("ct","label",5,"width: auto\ntext: "+car),
      add("cb","button",200,"show_container: {carousel: text2, min_messages: 2}\nwidth: auto\ntext: icon\ntext2: "+car+"\nstyles:\n  layout: {display: grid, grid-template-columns: 30px 1fr, grid-template-rows: 1fr, grid-template-areas: '\"text text2\"'}"),
      add("cm","buttonmatrix",470,"width: 240\nrows: [[{id: a, text: "+car+"}]]"),
      add("cd","dynamic_buttonmatrix",740,"width: 200\nentity: panel.wifi_scan\nitems_path: entity.attributes.networks\nmax_rows: 2\ncommon_row: {text: "+car+"}"),
      add("ci","textarea",980,"width: 220\nplaceholder: "+car)
    ];
    selected="ct";raw=false;update();
  });
  await page.waitForFunction(()=>root.querySelector('#ct [data-carousel]')?.textContent==='Hi');
  assert.equal(await page.locator('[name=text_source]').inputValue(),'carousel');
  await page.click('#preview');
  await page.waitForSelector("#status:text('实时预览')");
  const values=await page.evaluate(async()=>{
    const out={};
    const start=performance.now();
    while(performance.now()-start<1600){
      for(const id of ["ct","cb","cm","cd","ci"]){
        const el=root.getElementById(id),slot=el?.querySelector("[data-carousel]"),s=slot?.firstElementChild;
        const v=out[id]??={texts:[],anim:false,widths:{},exitWidths:[]};
        if(!s)continue;
        const val=s.textContent;
        if(v.texts.at(-1)!==val)v.texts.push(val);
        v.anim||=s.getAnimations().length>0;
        v.widths[val]=el.offsetWidth;
        if(val==="Hi"&&s.nextElementSibling?.textContent==="LongerCaption"&&s.getAnimations().length)
          v.exitWidths.push(el.offsetWidth);
        if(id==="cb"&&!el.textContent.includes("icon"))throw Error("lost static sibling");
      }
      await new Promise(requestAnimationFrame);
    }
    return out;
  });
  console.log("Carousel preview",JSON.stringify(values));
  for(const [id,v] of Object.entries(values)){
    assert.ok(v.texts.includes("Hi")&&v.texts.includes("LongerCaption")&&!v.texts.includes("SKIP")&&v.anim,id);
    if(id==="ct"||id==="cb"){
      assert.ok(v.widths.LongerCaption>v.widths.Hi,id);
      assert.ok(v.exitWidths.length>0&&v.exitWidths.every(w=>w>=v.widths.LongerCaption),id+" clipped during exit");
    }
  }
}

async function testBackgroundLoops(){
  await page.waitForSelector("#addRoot");
  await page.evaluate(()=>{
    const add=(id,type,x,yaml)=>({uid:id,id,type,yaml:"width: 160\nheight: 100\ny: 10\nx: "+x+"\n"+yaml});
    doc.css=":root{--ac-fill:#00ff00}";doc.cssTabs=[];
    doc.children=[
      add("clock","label",5,'entity: panel.datetime\ntext: \'[[[return String(entity.state);]]]\'' ),
      add("ago","label",940,'entity: panel.theme_current\ntext: \'[[[return helpers.timeAgo(entity.last_changed);]]]\''),
      add("remaining","label",1110,'entity: timer.test\ntext: \'[[[return helpers.timerRemaining(entity);]]]\''),
      add("timer","button",190,"checkable: true\nchecked: true\ntext: T\nstyles:\n  container:\n    default: {background: red, transition: background 100ms linear}\n    checked: {background: var(--ac-fill), animation: breathe 600ms ease-in-out infinite}"),
      add("glow","blank",370,"style: {background: 'linear-gradient(136deg, red, blue)', animation: pulse 600ms linear infinite}"),
      add("blink","buttonmatrix",550,"rows: [[{id: x, text: X}, {id: y, text: Y, styles: {container: {default: {animation: none}}}}]]\nstyles: {items: {container: {default: {animation: blink 600ms infinite, background: red}}}}"),
      add("rows","dynamic_buttonmatrix",730,"entity: panel.wifi_scan\nitems_path: entity.attributes.networks\nmax_rows: 2\ncommon_row: {text: OK}\nstyles: {items: {text: {default: {animation: breathe 600ms linear infinite, background: blue}}}}")
    ];
    selected="glow";raw=false;update();
  });
  await page.waitForFunction(()=>root.getElementById("glow")?.style.animationName==="pulse");
  await page.waitForFunction(()=>root.getElementById("ago")?.textContent.includes("刚刚") && editBase?.refreshAt>0);
  const remainingVisible=()=>/^01:[0-5]\d$/.test(root.getElementById("remaining")?.textContent.trim());
  await page.waitForFunction(remainingVisible);
  assert.ok(await page.evaluate(()=>editBase.frame.resolved["remaining/text"].dependencies.includes("@minute")));
  const base=await page.evaluate(()=>{editBase.refreshAt=performance.now()+10;armEditClock();return editBase.version});
  await page.waitForFunction(v=>editBase.version>v && editBase.refreshAt>performance.now(),base);
  assert.equal(await page.locator('[name="style.animation"]').inputValue(),"pulse 600ms linear infinite");
  assert.equal(await page.evaluate(()=>root.getElementById("glow").getAnimations().length),0);
  await page.click("#preview");
  await page.waitForSelector("#status:text('实时预览')");
  await page.waitForFunction(()=>root.getElementById("ago")?.textContent.includes("刚刚"));
  await page.waitForFunction(remainingVisible);
  console.log("timeAgo and timerRemaining editor minute refresh and live preview OK");
  const samples=await page.evaluate(async()=>{
    const d=root.querySelector("#timer button"),g=root.getElementById("glow"),clock=root.getElementById("clock");
    const keys=root.querySelectorAll("#blink button");
    const a=new Set(),b=new Set(),c=new Set(),time=new Set();
    const start=performance.now();
    while(performance.now()-start<1350){
      await new Promise(requestAnimationFrame);
      a.add(getComputedStyle(d).backgroundColor);
      b.add(getComputedStyle(g).backgroundImage);
      c.add(getComputedStyle(keys[0]).backgroundColor);
      time.add(clock.textContent);
    }
    return [[...a],b.size,[...c],getComputedStyle(keys[1]).backgroundColor,[...time],[...root.querySelectorAll("#rows [style*='breathe']")].filter(el=>el.getAnimations().length).length];
  });
  console.log("loop backgrounds + clock",samples.map(x=>Array.isArray(x)&&x.length>8?x.length:x));
  assert.ok(samples[0].length>6 && samples[1]>6 && samples[2].length===2);
  assert.equal(samples[3],"rgb(255, 0, 0)");
  assert.ok(samples[4].length>=2 && samples[4].every(s=>/^\d{10}$/.test(s)));
  assert.equal(samples[5],2);
  await page.click("#stage #timer button");
  await page.waitForFunction(()=>{
    const b=root.querySelector("#timer button");
    return b.ariaPressed==="false" && getComputedStyle(b).backgroundColor==="rgb(255, 0, 0)" && !b.getAnimations().length;
  });
}

async function testImageTint(){
  await page.click("#assets");
  await page.fill("#assetYaml","resources:\n  still: {path: still.svg}\n  spin: {path: spin.svg}\n  red: {path: red.svg}\n  hot: {path: hot.svg}\n  cold: {path: cold.svg}\n  pair: {path: pair.gif}\n  three: {path: three.webp}\n  tiles: {path: tiles.webp, type: sprite, frame_width: 2, frame_height: 2, frame_count: 4, fps: 10}");
  await page.click("#assetApply");
  await page.waitForSelector("#assetDialog",{state:"hidden"});
  await page.evaluate(()=>{
    const add=(id,type,x,yaml)=>({uid:id,id,type,yaml:"width: 140\nheight: 130\ny: 10\nx: "+x+"\n"+yaml});
    doc.css=":root {--dx: 965px;--dy: 10px;--offset: translateX(0px);--ink: #247ade80;--wall:linear-gradient(136deg,red,red);--alpha:1;}";doc.cssTabs=[];
    doc.children=[
      add("pic","image",10,"src: still\nstyle: {image-color: var(--ink), transition: image-color 400ms linear}"),
      add("btn","button",170,"image: {src: still}\nstyles: {image: {default: {image-color: red, transition: background-image 600ms linear}, pressed: {image-color: none}}}"),
      add("keys","buttonmatrix",330,"rows: [[{id: a, checkable: true, image: {src: still}, styles: {image: {default: {image-color: yellow}}}}]]\nstyles: {items: {image: {default: {image-color: red, transition: background-image 600ms linear}, checked: {image-color: cyan}}}}"),
      add("list","dynamic_buttonmatrix",490,"entity: panel.wifi_scan\nitems_path: entity.attributes.networks\nmax_rows: 2\ncommon_row: {image: {src: still}}\nstyles:\n  items:\n    image:\n      default:\n        transition: background-image 600ms linear\n        image-color: '[[[ return item.signal > 60 ? \"#ff00ff\" : \"#00ffff\"; ]]]'"),
      add("swap","image",965,"src: still\nstyle:\n  left: var(--dx)\n  top: var(--dy)\n  transform: '[[[ return cssVar(\"--offset\"); ]]]'\n  transition: background-image 500ms linear, transform 500ms linear, left 400ms linear, top 300ms linear"),
      add("wall","blank",810,"style: {background: var(--wall), opacity: var(--alpha), transition: 'background 400ms linear, opacity 400ms linear'}"),
      add("spin","image",650,"src: spin\nstyle: {image-color: red}")
    ];
    selected="pic";raw=false;update();
  });
  const check=async()=>{
    await page.waitForFunction(()=>root.querySelectorAll("[data-svg-tint]").length===5,null,{timeout:5000});
    assert.deepEqual(await page.evaluate(()=>["pic","btn","keys","list","spin"].map(id=>{
      const el=root.getElementById(id);
      return (el.hasAttribute("data-svg-tint")?[el]:[...el.querySelectorAll("[data-svg-tint]")]).map(d=>{
        const css=getComputedStyle(d,"::before");
        return css.maskImage.includes("url(")?css.backgroundColor:"missing";
      });
    })),[["rgba(36, 122, 222, 0.5)"],["rgb(255, 0, 0)"],["rgb(255, 255, 0)"],["rgb(255, 0, 255)","rgb(0, 255, 255)"],[]]);
  };
  await check();
  const input=page.locator('[name="style.image-color"]');
  await input.fill("none");await input.blur();
  await page.waitForFunction(()=>!root.getElementById("pic")?.hasAttribute("data-svg-tint") && root.getElementById("pic")?.style.backgroundImage.includes("url("));
  await input.fill("var(--ink)");await input.blur();
  await check();
  await page.click("#preview");
  await page.waitForSelector("#status:text('实时预览')");
  await check();
  await page.waitForFunction(()=>root.getElementById("swap").style.backgroundImage.includes("url("));
  const geometry=await page.evaluate(()=>{
    const d=root.getElementById("swap");
    const prop=d.style.transform.match(/--hmi-js-\d+/)?.[0];
    const read=()=>{
      const s=getComputedStyle(d), m=new DOMMatrix(s.transform);
      return [parseFloat(s.left),parseFloat(s.top),m.m41,m.m42];
    };
    const start=read(), initial=d.getAnimations().filter(a=>a.transitionProperty).length;
    d.style.setProperty("--dx","865px");
    d.style.setProperty("--dy","50px");
    applyBindings({["swap/"+prop]:{value:"translate(-20px, 30px)"}},new Map());
    const times={};
    for(const a of d.getAnimations()){
      if(!a.transitionProperty)continue;
      const duration=a.effect.getTiming().duration;
      times[a.transitionProperty]=duration;
      a.pause();a.currentTime=duration/2;
    }
    const mid=read();
    for(const a of d.getAnimations())if(a.transitionProperty)a.finish();
    return {start,initial,mid,end:read(),times};
  });
  console.log("Position transition",geometry);
  assert.deepEqual(geometry,{start:[965,10,0,0],initial:0,mid:[915,30,-10,15],end:[865,50,-20,30],times:{transform:500,left:400,top:300}});
  await page.evaluate(()=>{
    const d=root.getElementById("swap");
    const prop=d.style.transform.match(/--hmi-js-\d+/)[0];
    applyBindings({"swap/bg_resource":{value:"red"},["swap/"+prop]:{value:"translateY(-10px)"}},new Map());
  });
  await page.waitForFunction(()=>{
    const c=root.querySelector("#swap canvas[data-crossfade]");
    if(!c)return false;
    const [r,g,b,a]=c.getContext("2d").getImageData(60,60,1,1).data;
    const m=new DOMMatrix(getComputedStyle(root.getElementById("swap")).transform);
    return r>15&&b>15&&g<4&&a>=254&&m.m42<30&&m.m42>-10;
  });
  await page.waitForFunction(()=>!root.querySelector("#swap canvas")&&root.getElementById("swap").style.backgroundImage.includes(resourceManifest.red.hash));
  const swap=src=>page.evaluate(v=>applyBindings({"swap/bg_resource":{value:v}},new Map()),src);
  const blending=()=>page.waitForFunction(()=>{
    const c=root.querySelector("#swap canvas[data-crossfade]");
    if(!c)return false;
    const [r,g,b,a]=c.getContext("2d").getImageData(70,65,1,1).data;
    return r>20&&b>20&&g<4&&a>=254;
  });
  const settled=()=>page.waitForFunction(()=>root.querySelector("#swap canvas:not([data-crossfade])"));
  await swap("cold");await blending();await settled();
  await swap("hot");await blending();
  // Reverse before the first mix completes. Both players must still be moving.
  const time=await page.evaluate(()=>StyleMotion.previous(root.getElementById("swap")).time);
  await swap("cold");
  await page.waitForFunction(()=>StyleMotion.previous(root.getElementById("swap"))?.source.includes(resourceManifest.hot.hash));
  assert.ok(time>400);
  await settled();
  await swap("hot");await blending();
  await swap("still");await swap("red");
  await page.waitForFunction(()=>!root.querySelector("#swap canvas")&&root.getElementById("swap").style.backgroundImage.includes(resourceManifest.red.hash));
  await swap("cold");await blending();await settled();
  await swap("red");await blending();
  await page.waitForFunction(()=>!root.querySelector("#swap canvas")&&root.getElementById("swap").style.backgroundImage.includes(resourceManifest.red.hash));
  for(const src of ["three","tiles","pair"]){
    await swap(src);
    await page.waitForFunction(()=>root.querySelector("#swap canvas[data-crossfade]"));
    await settled();
  }
  await swap("red");await page.waitForFunction(()=>!root.querySelector("#swap canvas"));
  console.log("Still/movie, movie/movie, reverse, latest, WebP, sprite and GIF OK");
  // Failed requests must leave the last successful image in place.
  await page.route("**/api/editor/resources/*",route=>route.abort(),{times:1});
  await page.evaluate(()=>{
    const d=root.getElementById("swap");
    d.dataset.fit="cover";
    applyBindings({"swap/bg_resource":{value:"still"}},new Map());
  });
  await page.waitForFunction(()=>document.getElementById("status").textContent.includes("SVG 加载失败"));
  assert.ok(await page.evaluate(()=>root.getElementById("swap").style.backgroundImage.includes(resourceManifest.red.hash)));
  const mid=await page.evaluate(async()=>{
    const d=root.getElementById("wall"),pic=root.getElementById("pic");
    await new Promise(r=>requestAnimationFrame(r));
    variables({"--wall":"linear-gradient(200deg,blue,blue)","--alpha":"0","--ink":"#ff0000"});
    applyBindings({"pic/image_tint":{value:0xffff0000}},new Map());
    await new Promise(r=>setTimeout(r,180));
    const s=getComputedStyle(d), canvas=pic.querySelector("[data-crossfade]");
    return [s.backgroundImage,+s.opacity,canvas&&Array.from(canvas.getContext("2d").getImageData(40,40,1,1).data),s.transitionProperty];
  });
  console.log("Style transition mid",mid);
  assert.ok(mid[1]>0&&mid[1]<1&&mid[2]&&mid[2][0]>36&&mid[2][0]<255);
  assert.ok(mid[0].includes("gradient")&&!/136deg|200deg/.test(mid[0]));
  await page.waitForFunction(()=>getComputedStyle(root.getElementById("wall")).backgroundImage.includes("200deg")&&!root.querySelector("#pic [data-crossfade]"));
  await page.evaluate(()=>applyBindings({"pic/image_tint":{value:0x80247ade}},new Map()));
  await check();
  for (const src of ["spin","still"]) {
    await page.evaluate(v=>applyBindings({"pic/bg_resource":{value:v}},new Map()),src);
    await page.waitForFunction(id=>{
      const pic=root.getElementById("pic");
      return id==="spin" ? pic.querySelector("canvas") && !pic.hasAttribute("data-svg-tint") :
        !pic.querySelector("canvas") && pic.hasAttribute("data-svg-tint");
    },src,{timeout:3000});
  }
  await page.locator("#btn button").hover();
  await page.mouse.down();
  await page.waitForFunction(()=>!root.querySelector("#btn [data-svg-tint]"),null,{timeout:3000});
  await page.mouse.up();
  await check();
  await page.locator("#keys button").click();
  await page.waitForFunction(()=>root.querySelector("#keys [data-svg-tint]")?.style.getPropertyValue("--hmi-icon-color")==="#00ffffff");
  const keysSwap=src=>page.evaluate(v=>{
    const updates={};
    for(const id of ["btn","keys","list"])
      for(const button of root.querySelectorAll("#"+id+" [data-key]"))
        if(button.getClientRects().length)updates[id+"/bg_resource/"+button.dataset.key]={value:v};
    const errors=new Map();
    applyBindings(updates,errors);
    if(Object.keys(updates).length!==4||errors.size)throw Error(JSON.stringify([updates,[...errors]]));
  },src);
  for(const src of ["hot","cold","still"]){
    await keysSwap(src);
    await page.waitForFunction(()=>root.querySelectorAll("button canvas[data-crossfade]").length===4);
    await page.waitForFunction(()=>!root.querySelector("button canvas[data-crossfade]"));
    assert.equal(await page.evaluate(()=>root.querySelectorAll("button canvas").length),src==="still"?0:4);
  }
  console.log("Button, fixed and dynamic matrix movie transitions OK");
  await page.click("#preview");
  await testImageLoops();
}

async function testImageLoops(){
  await page.evaluate(()=>{
    const add=(id,type,x,yaml)=>({uid:id,id,type,yaml:"width: 140\nheight: 130\ny: 10\nx: "+x+"\n"+yaml});
    doc.css=":root{--loop:pulse 400ms linear infinite;--bg-loop:none} #sheet{animation:var(--bg-loop)}";doc.cssTabs=[];
    doc.children=[
      add("pic","image",10,'src: still\nstyle: {image-animation: var(--loop), background: "linear-gradient(136deg,red,blue)", transition: background-image 300ms linear}'),
      add("btn","button",170,'image: {src: still}\nstyles:\n  container:\n    default: {background: red, animation: \'[[[ return cssVar("--bg-loop"); ]]]\'}\n  image:\n    default: {image-color: red, image-animation: \'[[[ return "var(--loop)"; ]]]\'}\n    pressed: {image-animation: none}'),
      add("keys","buttonmatrix",330,'rows: [[{id: a, checkable: true, image: {src: still}, styles: {image: {default: {image-animation: blink 400ms infinite}}}}]]\nstyles: {items: {image: {default: {image-animation: var(--loop)}, checked: {image-animation: none}}}}'),
      add("list","dynamic_buttonmatrix",490,'entity: panel.wifi_scan\nitems_path: entity.attributes.networks\nmax_rows: 2\ncommon_row: {image: {src: spin}}\nstyles:\n  items:\n    image:\n      default:\n        background: blue\n        image-animation: \'[[[ return item.signal > 60 ? "breathe 400ms linear infinite" : "none"; ]]]\'\n        animation: \'[[[ return index === 1 ? "blink 400ms infinite" : "none"; ]]]\''),
      add("sheet","blank",650,"style: {background-color: red}"),
      add("start","button",810,'text: start\ntap_action: {action: set-css-variable, variable: --bg-loop, value: breathe 400ms linear infinite}'),
      add("stop","button",970,'text: stop\ntap_action: {action: set-css-variable, variable: --loop, value: none}')
    ];
    selected="pic";raw=false;update();
  });
  await page.waitForFunction(()=>root.querySelectorAll("#list canvas").length===2);
  assert.equal(await page.locator('[name="style.image-animation"]').inputValue(),"var(--loop)");
  assert.equal(await page.evaluate(()=>root.querySelectorAll('[style*="--hmi-image-alpha"]').length),0);
  await page.click("#preview");
  await page.waitForSelector("#status:text('实时预览')");
  await page.waitForFunction(()=>root.querySelectorAll("#list canvas").length===2 && root.querySelector("#btn [data-svg-tint]") && root.querySelector("#pic[data-still-layer]") && getComputedStyle(root.getElementById("pic"),"::before").backgroundImage.includes("url("));
  const result=await page.evaluate(async()=>{
    const pic=root.getElementById("pic"), icon=root.querySelector("#btn [data-svg-tint]"), key=root.querySelector("#keys [data-asset]");
    const [a,b]=root.querySelectorAll("#list canvas"),samples=Array.from({length:7},()=>new Set());
    const start=performance.now();
    while(performance.now()-start<900){
      await new Promise(requestAnimationFrame);
      [getComputedStyle(pic,"::before").opacity,getComputedStyle(icon,"::before").opacity,
        getComputedStyle(key,"::before").opacity,getComputedStyle(a).opacity,getComputedStyle(b).opacity,
        getComputedStyle(pic).backgroundImage,getComputedStyle(b.closest("[data-part-box]")).backgroundColor]
        .forEach((v,i)=>samples[i].add(v));
    }
    return samples.map(s=>[...s]);
  });
  assert.ok(result[0].length>6 && result[1].length>6 && result[3].length>6);
  assert.deepEqual(result[2].sort(),["0","1"]);
  assert.ok(Math.min(...result[3])>=.5);
  assert.deepEqual(result[4],["1"]);
  assert.ok(result[5].length===1 && result[5][0].includes("136deg"));
  assert.equal(result[6].length,2);
  await page.locator("#keys button").click();
  await page.waitForFunction(()=>!root.querySelector("#keys [data-asset]").style.getPropertyValue("--hmi-image-alpha"));
  await page.locator("#btn button").hover();
  await page.mouse.down();
  await page.waitForFunction(()=>!root.querySelector("#btn [data-svg-tint]").style.getPropertyValue("--hmi-image-alpha"));
  await page.mouse.up();
  await page.waitForFunction(()=>root.querySelector("#btn [data-svg-tint]").style.getPropertyValue("--hmi-image-alpha"));
  await page.locator("#start button").click();
  await page.waitForFunction(()=>["#sheet","#btn button"].every(s=>root.querySelector(s).getAnimations().length));
  await page.evaluate(()=>applyBindings({"pic/bg_resource":{value:"spin"}},new Map()));
  await page.waitForFunction(()=>+getComputedStyle(root.querySelector("#pic canvas[data-crossfade]")||document.body).opacity<.9);
  await page.waitForFunction(()=>root.querySelector("#pic canvas:not([data-crossfade])"));
  await page.selectOption("#visMode","off");
  await page.waitForFunction(()=>!root.getElementById("pic").style.getPropertyValue("--hmi-image-alpha"));
  await page.selectOption("#visMode","auto");
  await page.waitForFunction(()=>+getComputedStyle(root.querySelector("#pic canvas")).opacity<.9);
  await page.locator("#stop button").click();
  await page.waitForFunction(()=>!root.getElementById("pic").style.getPropertyValue("--hmi-image-alpha") && !root.querySelector("#btn [data-svg-tint]").style.getPropertyValue("--hmi-image-alpha"));
  assert.equal(await page.evaluate(()=>getComputedStyle(root.getElementById("pic")).backgroundImage),result[5][0]);
  console.log("Image loops on still, tint, movie and crossfade, dynamic background and state overrides OK");
}

async function testObjectMatrix() {
  await page.selectOption("#widgetType","dynamic_buttonmatrix");
  await page.click("#add");
  await page.getByText("数组或对象路径",{exact:true}).first().waitFor();
  await page.click("#yaml");
  const example=readFileSync("editor/dynamic_buttonmatrix/README.md","utf8").split("```yaml").at(-1).split("```")[0];
  await page.fill("#fields textarea",example + `
tap_action:
  action: set_css_variable
  variable: --picked
  value: '[[[ return trigger.button.key + "-" + trigger.button.to.item.ip; ]]]'`);
  const buttons=page.locator("#dynamic_buttonmatrix_1 button:visible");
  async function checkRows(){
    await buttons.filter({hasText:"Rack"}).waitFor();
    assert.equal(await buttons.count(),2);
    for (const [i,key,host,ip] of [[0,"设备2","Rack","192.0.2.2"],[1,"设备10","Room","192.0.2.10"]]){
      const b=buttons.nth(i);
      const parts=["text","text2","text3"].map(k=>b.locator('[data-run="'+k+'"]'));
      assert.deepEqual(await Promise.all(parts.map(p=>p.textContent())),[key,host,ip]);
      const [a,h,v]=await Promise.all(parts.map(p=>p.boundingBox()));
      assert.ok(a.x<h.x && Math.abs(h.x-v.x)<1 && h.y<v.y && a.y>h.y && a.y<v.y);
    }
  }
  await checkRows();
  await page.click("#preview");
  await page.waitForSelector("#status:text('实时预览')");
  await checkRows();
  await buttons.first().click();
  await page.waitForFunction(()=>document.getElementById("stage").style.getPropertyValue("--picked").trim()==="设备2-192.0.2.2");
  await page.click("#preview");
  await page.click("#yaml");
  await page.fill("#fields textarea",example.split("common_row:")[0]+`
common_row:
  text: '[[[ return item.hostname; ]]]'
  line:
    points: [{x: 0, y: 0}, {x: '[[[ return 21 + index; ]]]', y: 0}, {x: 32, y: 10}]
styles:
  items:
    layout: {display: flex, gap: 6px}
    line:
      default: {stroke: '[[[ return index ? "#11ee22" : "#ee2211"; ]]]', stroke-width: 3px}`);
  async function checkLines(){
    await page.waitForFunction(()=>root.querySelector('#dynamic_buttonmatrix_1 [data-key="1"] polyline')?.getAttribute("points")==="0,0 22,0");
    assert.equal(await buttons.first().locator("[data-run=line]").evaluate(el=>getComputedStyle(el).stroke),"rgb(238, 34, 17)");
  }
  await checkLines();
  await page.click("#preview");
  await page.waitForSelector("#status:text('实时预览')");
  await checkLines();
  await page.click("#preview");
  console.log("Object matrix grid + preview key action OK");
}

async function testImplicitOptimistic(){
  for(const kind of ["button","buttonmatrix","dynamic_buttonmatrix","roller","dropdown"]){
    await page.reload();
    await page.selectOption("#widgetType",kind);
    await page.click("#add");
    const enabled=page.locator("[name=optimistic]");
    const timeout=page.locator("[name=sync_timeout]");
    const edit=async ms=>{await timeout.fill(ms);await timeout.blur();};
    assert.equal(await enabled.isChecked(),false,kind);
    assert.equal(await timeout.inputValue(),"",kind);
    await edit("3000");
    assert.equal(await enabled.isChecked(),true,kind);
    await edit("");
    assert.equal(await enabled.isChecked(),false,kind);
    await edit("650");
    await page.click("#yaml");
    const yaml=page.locator("#fields textarea");
    assert.match(await yaml.inputValue(),/sync_timeout: 650/);
    assert.doesNotMatch(await yaml.inputValue(),/optimistic:/);
    await page.click("#props");
    assert.equal(await enabled.isChecked(),true,kind);
    await enabled.uncheck();
    await edit("550");
    assert.equal(await enabled.isChecked(),false,kind);
    await page.click("#yaml");
    assert.match(await yaml.inputValue(),/optimistic: false/);
    if(kind==="button"){
      await yaml.fill("text: Lamp\ncheckable: true\nchecked: '[[[ return false; ]]]'\nsync_timeout: 450");
      const lamp=page.locator("#button_1 button").filter({hasText:"Lamp"});
      await lamp.waitFor();
      await page.click("#preview");
      await page.waitForSelector("#status:text('实时预览')");
      await lamp.click();
      assert.equal(await lamp.getAttribute("aria-pressed"),"true");
      await page.waitForSelector('#button_1 button[aria-pressed="false"]');
      await page.click("#preview");
    }
  }
  console.log("Implicit optimistic selection and explicit opt-out OK");
}

async function testOptimisticMatrix(){
  for(const dynamic of [false,true])for(const single of [true,false]){
    await page.reload();
    const kind=dynamic?"dynamic_buttonmatrix":"buttonmatrix", id=kind+"_1";
    await page.selectOption("#widgetType",kind);
    await page.click("#add");
    assert.equal(await page.isChecked("[name=optimistic]"),false);
    await page.check("[name=optimistic]");
    await page.fill("[name=sync_timeout]","700");
    await page.locator("[name=sync_timeout]").blur();
    await page.click("#yaml");
    const yaml=page.locator("#fields textarea");
    assert.match(await yaml.inputValue(),/optimistic: true/);
    assert.match(await yaml.inputValue(),/sync_timeout: 700/);
    const config=[
      "sync_timeout: 700","one_checked: "+single,
      "tap_action: {action: set_css_variable, variable: --matrix-result, value: '[[[ return trigger.button.id + String(trigger.button.checked); ]]]'}",
      single?'checked_button: \'[[[ return "0"; ]]]\'':"",
      "hold_trigger_time: 250","hold_action: {action: delay, duration: 1}",
      dynamic?"entity: panel.wifi_scan\nrow_height: 60\ncommon_row: {text: '[[[ return item.ssid; ]]]'"+(single?"":", checked: '[[[ return item.signal > 60; ]]]'")+"}":
        "rows: [["+[0,1].map(i=>"{id: '"+i+"', text: Key"+i+(single?"":", checked: '[[[ return "+(!i)+"; ]]]'")+"}").join(", ")+"]]",
    ].join("\n");
    await yaml.fill(config);
    const buttons=page.locator("#"+id+" button:visible");
    await buttons.filter({hasText:dynamic?"Lobby":"Key0"}).waitFor();
    await page.click("#preview");
    await page.waitForSelector("#status:text('实时预览')");
    const states=()=>buttons.evaluateAll(all=>all.map(el=>el.getAttribute("aria-pressed")));
    const feedback=(key,prop,value)=>page.evaluate(([id,key,prop,value])=>
      root.getElementById(id).widgetUpdate(key,prop,value,new Map(),""),[id,key,prop,value]);
    assert.deepEqual(await states(),["true","false"]);
    if(!dynamic && single){
      const b=await buttons.nth(1).boundingBox();
      await page.mouse.move(b.x+10,b.y+10);
      await page.mouse.down();
      await page.waitForTimeout(300);
      await page.mouse.up();
      assert.deepEqual(await states(),["true","false"]);
      await page.mouse.down();
      await page.mouse.move(b.x+b.width-10,b.y+10);
      await page.mouse.up();
      assert.deepEqual(await states(),["true","false"]);
    }
    await buttons.nth(1).click();
    assert.deepEqual(await states(),[String(!single),"true"]);
    await page.waitForFunction(()=>$("stage").style.getPropertyValue("--matrix-result").trim()==="1true");
    if(single){
      await feedback("","checked_button","0");
      assert.deepEqual(await states(),["false","true"]);
      await buttons.first().click();
      await feedback("","checked_button","1");
      assert.deepEqual(await states(),["true","false"]);
    }else{
      await buttons.first().click();
      await feedback("1","checked",true);
      await feedback("0","checked",true);
      assert.deepEqual(await states(),["false","true"]);
    }
    await page.waitForTimeout(760);
    assert.deepEqual(await states(),single?["false","true"]:["true","true"]);
    if(dynamic){
      await buttons.first().click();
      await feedback("0","text","Replacement");
      assert.deepEqual(await states(),single?["false","true"]:["true","true"]);
    }
    await page.click("#preview");
  }
  console.log("Optimistic fixed/list single/multiple selection, actions and timeout OK");
}

async function testFixedMatrixScroll() {
  await page.selectOption("#widgetType","buttonmatrix");
  await page.click("#add");
  const matrix=page.locator("#buttonmatrix_1");
  await matrix.waitFor();
  const height=page.locator("[name=row_height]");
  assert.equal(await height.inputValue(),"");
  assert.equal(await page.inputValue("[name=overflow_y]"),"auto");
  await height.fill("88");
  await height.blur();
  await page.waitForFunction(()=>root.querySelector("#buttonmatrix_1 button")?.offsetHeight===88);
  await page.selectOption("[name=overflow_y]","hidden");
  await page.waitForFunction(()=>getComputedStyle(root.getElementById("buttonmatrix_1")).overflowY==="hidden");
  await page.click("#yaml");
  const yaml=page.locator("#fields textarea");
  assert.match(await yaml.inputValue(),/row_height: 88/);
  assert.match(await yaml.inputValue(),/overflow_y: hidden/);
  const config=`width: 320
height: 140
row_height: 60
one_checked: true
show_scrollbar: '[[[ return true; ]]]'
styles:
  scrollbar: {width: '[[[ return 6; ]]]', padding: 4px 2px, border-radius: 3px, background-color: 'var(--bar-color, #2376ab)', opacity: 0.5}
  container: {padding: 6px, row-gap: 8px, column-gap: 8px}
  items:
    layout: {display: grid, grid-template-columns: 1fr 1fr, grid-template-rows: 1fr}
transition: {checked: {effect: [fade, scale], duration: 300}}
tap_action: {action: delay, duration: 1}
rows:
  - [{id: a, text: A, checkable: true}, {id: b, text: B, checkable: true, width: 2}]
  - [{id: c, text: C, checkable: true}]
  - [{id: d, text: D, checkable: true}, {id: e, text: E, text2: extra, checkable: true}]`;
  await yaml.fill(config);
  const check=async()=>{
    await matrix.locator("[data-key=e]").waitFor();
    await page.waitForFunction(()=>root.querySelector("#buttonmatrix_1 [data-key=a]")?.offsetHeight===60);
    assert.deepEqual(await matrix.evaluate(d=>{
      const buttons=[...d.querySelectorAll("button")], css=getComputedStyle(d);
      d.scrollTop=500;
      const result=[css.overflowX,css.overflowY,d.scrollTop,buttons.map(b=>b.offsetHeight),
        buttons[1].offsetLeft-buttons[0].offsetWidth,buttons[2].offsetWidth];
      d.scrollTop=0;
      return result;
    }),["hidden","auto",68,[60,60,60,60,60],8,308]);
    const bar=matrix.locator(":scope > [data-scrollbar=y]");
    await bar.waitFor();
    assert.deepEqual(await bar.evaluate(b=>{
      const s=getComputedStyle(b);
      return [b.offsetLeft,b.offsetWidth,b.offsetHeight,s.borderRadius,s.backgroundColor,Math.round(Number(s.opacity)*255),s.pointerEvents];
    }),[312,6,88,"3px","rgb(35, 118, 171)",128,"none"]);
    await matrix.evaluate(d=>d.scrollTop=68);
    await page.waitForFunction(()=>root.querySelector("#buttonmatrix_1 > [data-scrollbar=y]")?.offsetTop===116);
    await matrix.evaluate(d=>d.scrollTop=0);
    await page.waitForFunction(()=>root.querySelector("#buttonmatrix_1 > [data-scrollbar=y]")?.offsetTop===4);
  };
  await check();
  await page.click("#preview");
  await page.waitForSelector("#status:text('实时预览')");
  await check();
  const rect=await matrix.boundingBox();
  let actions=0;
  const watch=r=>{if(r.url().endsWith("/actions/preview"))actions++;};
  page.on("request",watch);
  await page.mouse.move(rect.x+rect.width/2,rect.y+rect.height*.8);
  await page.mouse.down();
  await page.mouse.move(rect.x+rect.width/2,rect.y+rect.height*.15,{steps:8});
  await page.mouse.up();
  assert.equal(await matrix.evaluate(d=>d.scrollTop),68);
  assert.equal(await matrix.locator('[aria-pressed=true]').count(),0);
  const request=page.waitForRequest(r=>r.url().endsWith("/actions/preview"));
  await matrix.locator("[data-key=e]").click();
  assert.equal((await request).postDataJSON().item,5);
  assert.equal(actions,1);
  page.off("request",watch);
  assert.equal(await matrix.locator("[data-key=e]").getAttribute("aria-pressed"),"true");
  await matrix.locator("[data-indicator]").waitFor();
  await page.click("#preview");
  await page.click("#yaml");
  await yaml.fill(config+"\nfitHeight: true");
  await page.waitForFunction(()=>root.getElementById("buttonmatrix_1")?.offsetHeight===208);
  await page.click("#props");
  await height.fill("");
  await height.blur();
  await page.waitForFunction(()=>root.querySelector("#buttonmatrix_1 button")?.offsetHeight!==60);
  assert.equal(await page.evaluate(()=>cfg(current().n).row_height),undefined);
  await page.click("#yaml");
  const mixed=`width: 320
height: 140
row_height: [38, 96, 54]
column_width: [[80, 1fr], [1fr, 2fr, 60], [1fr]]
one_checked: true
transition: {checked: {effect: [move, scale, fade], duration: 300}}
tap_action: {action: delay, duration: 1}
styles:
  container: {padding: 6px, row-gap: 8px, column-gap: 8px}
  items:
    layout: {display: flex}
rows:
  - [{id: a, text: A, checkable: true}, {id: b, text: B, checkable: true}]
  - [{id: c, text: C, checkable: true}, {id: d, text: D, checkable: true}, {id: e, text: E, checkable: true}]
  - [{id: f, text: F, checkable: true}]`;
  await yaml.fill(mixed.replace("id: b, text: B, checkable: true","id: b, text: B, checkable: true, line: {direction: horizontal, length: 58}, styles: {line: {default: {stroke: '#ef1111'}, checked: {stroke: '#18ef00', stroke-width: 4px}}}"));
  const checkTracks=async()=>{
    await page.waitForFunction(()=>root.querySelector("#buttonmatrix_1 [data-key=f]")?.offsetHeight===54);
    assert.deepEqual(await matrix.evaluate(d=>{
      d.scrollTop=999;
      const sizes=[d.scrollTop,...Array.from(d.querySelectorAll("button"),b=>[b.offsetWidth,b.offsetHeight])];
      d.scrollTop=0;
      return sizes;
    }),[76,[80,38],[220,38],[77,96],[155,96],[60,96],[308,54]]);
  };
  await checkTracks();
  await page.click("#preview");
  await page.waitForSelector("#status:text('实时预览')");
  await checkTracks();
  const line=matrix.locator('[data-key=b] [data-run=line]');
  assert.deepEqual(await line.evaluate(el=>[el.offsetWidth,el.offsetHeight,getComputedStyle(el).stroke]),[58,1,"rgb(239, 17, 17)"]);
  await matrix.locator("[data-key=b]").click();
  await page.waitForFunction(()=>root.querySelector("#buttonmatrix_1 [data-key=b] [data-run=line]")?.offsetHeight===4);
  assert.equal(await line.evaluate(el=>getComputedStyle(el).stroke),"rgb(24, 239, 0)");
  await matrix.locator("[data-key=d]").click();
  await matrix.evaluate(d=>d.scrollTop=76);
  await matrix.locator("[data-key=f]").click();
  assert.equal(await matrix.locator("[data-key=f]").getAttribute("aria-pressed"),"true");
  await matrix.locator("[data-indicator]").first().waitFor();
  await page.click("#preview");
  await page.click("#props");
  const widths=page.locator("[name=column_width]");
  assert.equal(await height.inputValue(),"[38, 96, 54]");
  assert.equal(await widths.inputValue(),"[[80, 1fr], [1fr, 2fr, 60], [1fr]]");
  const tool=label=>page.locator("#fields .matrix-tools").getByRole("button",{name:label,exact:true}).click();
  const dimensions=()=>page.evaluate(()=>{const c=cfg(current().n);return [c.row_height,c.column_width]});
  await tool("a");
  await tool("复制行");
  assert.deepEqual((await dimensions())[0],[38,38,96,54]);
  await tool("下移行");
  assert.deepEqual(await dimensions(),[[38,96,38,54],[[80,"1fr"],["1fr","2fr",60],[80,"1fr"],["1fr"]]]);
  await tool("删除行");
  await checkTracks();
  await height.fill("[40, 70, 58]");
  await height.blur();
  await page.waitForFunction(()=>root.querySelector("#buttonmatrix_1 [data-key=d]")?.offsetHeight===70);
  await widths.fill("[[50, 1fr], [1fr, 1fr, 80], [1fr]]");
  await widths.blur();
  await page.waitForFunction(()=>root.querySelector("#buttonmatrix_1 [data-key=c]")?.offsetWidth===106);
  await page.click("#yaml");
  await yaml.fill(`width: 320
height: 120
column_width: [80, 1fr]
styles: {container: {padding: 6px, row-gap: 8px, column-gap: 8px}}
rows:
  - [{id: a, text: A}, {id: b, text: B}]
  - [{id: c, text: C}, {id: d, text: D}]`);
  await page.waitForFunction(()=>root.querySelector("#buttonmatrix_1 [data-key=d]")?.offsetWidth===220);
  assert.equal(await matrix.locator("[data-key=c]").evaluate(b=>b.offsetHeight),50);
  await page.click("#props");
  await tool("a");
  await tool("＋ 键");
  assert.deepEqual((await dimensions())[1],[[80,"1fr","1fr"],[80,"1fr"]]);
  await tool("删除键");
  await widths.fill("[80, 135]");
  await widths.blur();
  await height.fill("[32, 66]");
  await height.blur();
  await page.locator("[name=fitWidth]").check();
  await page.locator("[name=fitHeight]").check();
  await page.waitForFunction(()=>{const d=root.getElementById("buttonmatrix_1");return d?.offsetHeight===118 && d.offsetWidth===235});
  console.log("Fixed matrix viewport and independent tracks OK");
}
async function testMatrix() {
  if(process.env.HMI_RESOURCE_IMPORT){
    await page.click("#assets");
    await page.fill("#assetYaml","resources:\n  still: {path: still.svg}\n  spin: {path: spin.svg}\n  mdi: {path: mdi.ttf}\n  body: {path: HarmonyOS_Sans_SC_Regular.ttf}");
    await page.click('#assetDialog [aria-label="折叠 resources"]');
    await page.click("#assetApply");
    await page.waitForSelector("#assetDialog",{state:"hidden"});
  }
  await page.selectOption("#widgetType","buttonmatrix");
  await page.click("#add");
  const matrix=page.locator("#buttonmatrix_1");
  await matrix.waitFor();
  assert.equal(await matrix.locator("button").count(),4);
  assert.equal(await page.isChecked("[name=reset_on_hide]"),false);
  await page.click("#yaml");
  const fitYaml=page.locator("#fields textarea");
  const initialMatrix=await fitYaml.inputValue();
  await fitYaml.fill(`fitWidth: true
fitHeight: true
styles:
  container: {padding: 5px, row-gap: 6px, column-gap: 4px}
  items:
    layout: {display: grid, grid-template-columns: 40px, grid-template-rows: 30px 20px, row-gap: 2px}
    container: {default: {padding: 3px 5px}}
rows:
  - - {id: a, text: A, text2: B}
    - {id: b, text: C, width: 2}
  - - {id: c, text: D}`);
  await page.waitForFunction(()=>root.getElementById("buttonmatrix_1")?.offsetWidth===164 && root.getElementById("buttonmatrix_1").offsetHeight===132);
  await fitYaml.fill("fitHeight: true\nwidth: 230\nrows: [[{id: a, text: Hello}]]");
  await page.waitForFunction(()=>{const m=root.getElementById("buttonmatrix_1");return m?.offsetWidth===230 && m.offsetHeight>0 && m.offsetHeight<80});
  await fitYaml.fill("fitWidth: true\nheight: 88\nrows: [[{id: a, text: Hi}]]");
  await page.waitForFunction(()=>{const m=root.getElementById("buttonmatrix_1");return m?.offsetHeight===88 && m.offsetWidth>0 && m.offsetWidth<80});
  await matrix.evaluate(d=>d.widgetUpdate("a","text","A much longer value",new Map(),""));
  await page.waitForFunction(()=>root.getElementById("buttonmatrix_1")?.offsetWidth>80);
  await fitYaml.fill(initialMatrix);
  await page.click("#props");
  await page.waitForFunction(()=>root.getElementById("buttonmatrix_1")?.querySelectorAll("button").length===4);
  if(process.env.HMI_RESOURCE_IMPORT){
    await page.selectOption("[name=key_image_src]","still");
    await matrix.locator("[data-key=a] [data-asset]").waitFor();
    await page.fill("[name=key_image_width]","27");
    await page.locator("[name=key_image_width]").blur();
    await page.waitForFunction(()=>root.querySelector("[data-key=a] [data-asset]")?.offsetWidth===27);
    await page.click("#yaml");
    const config=page.locator("#fields textarea");
    const beforeLayout=await config.inputValue();
    await config.fill(`width: 200
fitHeight: true
styles:
  items:
    layout: {display: flex, flex-wrap: wrap, row-gap: 5px}
rows: [[{id: a, text: Hello, image: {src: still, width: 50, height: 50}}]]`);
    await page.waitForFunction(()=>root.getElementById("buttonmatrix_1")?.offsetHeight===50);
    await matrix.evaluate(d=>d.style.width="60px");
    await page.waitForFunction(()=>root.getElementById("buttonmatrix_1")?.offsetHeight>55);
    await matrix.evaluate(d=>d.style.width="200px");
    await page.waitForFunction(()=>root.getElementById("buttonmatrix_1")?.offsetHeight===50);
    await config.fill(`fitWidth: true
fitHeight: true
styles:
  container: {padding: 5px, row-gap: 8px}
  items: {container: {default: {padding: 2px 3px}}}
rows:
  - - {id: a, image: {src: still, width: 50, height: 50}}
  - - {id: b, image: {src: spin, width: 30, height: 40}}`);
    await page.waitForFunction(()=>{const m=root.getElementById("buttonmatrix_1");return m?.offsetWidth===66 && m.offsetHeight===126});
    await config.fill(`width: 320
height: 120
styles:
  items:
    layout:
      display: grid
      grid-template-columns: 80px 1fr 40px
      grid-template-areas: |
        "img label counter"
        "img value unit"
    container:
      default: {padding: 0px, padding-left: 6px, padding-right: 4px, border-radius: 10px, background-color: transparent}
      checked: {background-color: 'var(--bt-pressed-bg, #654321)'}
    image:
      default: {justify-self: start, align-self: start, margin: 1px 2px 3px 4px, opacity: 0.25}
      checked: {opacity: 0.5}
    text:
      default: {font-family: body, font-size: 17px, color: '#00ff00', justify-self: start}
      checked: {color: '#ff0000'}
    text4:
      default: {color: '#654321', font-size: 13px, background-color: '#221133', padding: 1px}
    text3:
      default: {color: '#123456', font-size: 11px}
    text2:
      default: {font-family: 'var(--face, body)', font-size: 12px, color: 'var(--num, #0000ff)', align-self: end, margin-bottom: 3px}
rows:
  - - id: a
      image: {src: still, width: 20}
      text: '[[[ return "Room"; ]]]'
      text2: '[[[ return "23 C"; ]]]'
      text3: Unit
      text4: '[[[ return "42"; ]]]'
      checkable: true
      checked: true
      styles:
        container: {default: {padding-left: 8px, padding-top: 3px, padding-bottom: 5px}}
        image: {checked: {opacity: 0.75}}
        text: {default: {font-family: mdi, font-size: 21px, color: '#ffff00'}}
        text2: {checked: {letter-spacing: 2px}}
        text3: {checked: {color: '#ff0088'}}
        text4: {checked: {color: '#00ff88', background-color: '#332211'}}
      layout_item:
        padding-left: 8px
        image: {grid-area: img, left: 2px, top: 4px}
        text: {grid-area: label, margin-left: 2px}
        text2: {grid-area: value, right: 3px}
        text3: unit
        text4: counter
    - id: b
      text: Pure
      styles:
        text: {default: {margin-left: 5px}}
      layout_item: {text: label}`);
    await page.waitForFunction(()=>root.querySelector("[data-key=a] [data-asset]")?.offsetLeft===14 &&
      root.querySelector("[data-key=b] span span")?.offsetLeft>80);
    await page.click("#props");
    await page.locator('[name="styles.items.layout"]').waitFor({state:"attached"});
    await matrix.getByText("23 C").waitFor();
    const run = (key,part) => matrix.locator("[data-key="+key+"] [data-run="+part+"]");
    assert.equal(await matrix.locator("[data-key=a] [data-asset]").evaluate(el=>el.offsetTop),8);
    assert.equal(await run("a","text").evaluate(el=>el.offsetLeft),90);
    assert.equal(await run("b","text").evaluate(el=>el.offsetLeft),91);
    assert.equal(await run("a","text2").evaluate(el=>el.offsetParent.clientHeight-el.offsetTop-el.offsetHeight),8);
    const metrics = el=>{const s=getComputedStyle(el);return [s.fontSize,s.color,s.letterSpacing]};
    assert.deepEqual(await run("a","text").evaluate(metrics),["21px","rgb(255, 0, 0)","normal"]);
    assert.deepEqual(await run("a","text2").evaluate(metrics),["12px","rgb(0, 0, 255)","2px"]);
    assert.deepEqual(await run("b","text").evaluate(metrics),["17px","rgb(0, 255, 0)","normal"]);
    assert.deepEqual(await run("a","text3").evaluate(metrics),["11px","rgb(255, 0, 136)","normal"]);
    assert.deepEqual(await run("a","text4").evaluate(metrics),["13px","rgb(0, 255, 136)","normal"]);
    assert.equal(await run("a","text4").textContent(),"42");
    assert.equal(await run("a","text4").evaluate(n=>getComputedStyle(n).backgroundColor),"rgb(51, 34, 17)");
    assert.equal(await run("b","text4").count(),0);
    assert.match(await page.inputValue('[name="styles.items.text4"]'),/13px/);
    assert.match(await page.inputValue('[name="key_text4"]'),/42/);
    assert.match(await page.inputValue('[name="styles.items.text3"]'),/11px/);
    assert.match(await page.inputValue('[name="styles.items.text2"]'),/12px/);
    assert.match(await page.inputValue('[name="key_styles"]'),/21px/);
    assert.equal(await matrix.locator("[data-key=a]").evaluate(el=>getComputedStyle(el).backgroundColor),"rgb(101, 67, 33)");
    assert.equal(await matrix.locator("[data-key=b]").evaluate(el=>getComputedStyle(el).borderRadius),"10px");
    assert.equal(await matrix.locator("[data-key=a] [data-asset]").evaluate(el=>getComputedStyle(el).opacity),"0.75");
    const face=el=>getComputedStyle(el).fontFamily;
    assert.match(await run("a","text").evaluate(face),/hmi_/);
    assert.match(await run("a","text2").evaluate(face),/hmi_/);
    assert.notEqual(await run("a","text").evaluate(face),await run("a","text2").evaluate(face));
    assert.equal(await run("b","text").evaluate(face),await run("a","text2").evaluate(face));
    const localStyles=page.locator('[name="key_styles"]');
    await localStyles.fill("text:\n  checked: {color: '#112233'}");
    await localStyles.blur();
    await page.waitForFunction(()=>getComputedStyle(root.querySelector("[data-key=a] [data-run=text]")).color==="rgb(17, 34, 51)");
    await page.locator('[name="key_layout_item"]').waitFor({state:"attached"});
    await page.click("#yaml");
    await config.fill(beforeLayout);
    await page.click("#props");
    await page.selectOption("[name=key_image_src]","spin");
    await matrix.locator("[data-key=a] canvas").waitFor();
    await checkInspectorScroll("key_animation_playing","false");
    await page.waitForFunction(()=>document.querySelector("[name=key_image]").value.includes("playing: false"));
    await page.click("#yaml");
    const yaml=page.locator("#fields textarea");
    await yaml.fill((await yaml.inputValue())+"\n"+"# scroll\n".repeat(80));
    await yaml.evaluate(e=>{e.scrollTop=200});
    await page.click("#props");
    await page.click("#yaml");
    assert.equal(await yaml.evaluate(e=>e.scrollTop),200);
    await page.click("#props");
  }
  await page.getByRole("button",{name:"复制键",exact:true}).click();
  await page.waitForFunction(()=>root.getElementById("buttonmatrix_1")?.querySelectorAll("button").length===5);
  await page.fill("[name=key_id]","custom");
  await page.locator("[name=key_id]").blur();
  await matrix.locator("[data-key=custom]").waitFor();
  await page.selectOption("[name=value_changed_action_type]", "choose");
  assert.match(await page.inputValue("[name=value_changed_action]"), /choose:[\s\S]*cases:/);
  await page.selectOption("[name=value_changed_action_type]", "");
  await page.click("#yaml");
  await page.fill("#fields textarea", `width: 301
height: 120
reset_on_hide: true
one_checked: true
transition:
  checked: {effect: [move, scale], duration: 550, scale: 0.85, easing: ease-out}
style: {column-gap: 3px}
checked_button: b
tap_action:
  - condition: {template: '[[[ return trigger.button.id !== "c"; ]]]'}
  - set_css_variable: {variable: --matrix-key, value: '[[[ const b=trigger.button; return b.checked && b.from?.id==="b" && b.from.text==="Beta" && b.to.text==="Alpha" && trigger.widget.id==="buttonmatrix_1" ? b.id : "bad"; ]]]'}
rows:
  - - {id: a, text: '[[[ return "Alpha"; ]]]', checkable: true, styles: {container: {checked: {background-color: '#123456'}}, text: {checked: {color: '#ffee00'}}}}
    - {id: b, text: '[[[ return "Beta"; ]]]', checkable: true, width: 2, styles: {container: {checked: {background-color: '#234567'}}}}
    - {id: third, text: Z}
  - - {id: c, text: '<b>X</b>', disabled: true, styles: {text: {disabled: {color: '#cccccc'}}}}`);
  await matrix.getByText("Alpha").waitFor();
  assert.deepEqual(await matrix.locator("section:first-of-type button").evaluateAll(nodes=>nodes.map(b=>b.offsetWidth)),[73,148,74]);
  assert.equal(await matrix.locator("b").count(),0);
  assert.equal(await matrix.locator("[data-key=b]").evaluate(b=>getComputedStyle(b).backgroundColor),"rgb(35, 69, 103)");
  await page.click("#preview");
  await page.waitForSelector("#status:text('实时预览')");
  assert.equal(await matrix.locator("[data-key=a]").evaluate(b=>b.offsetHeight),58);
  await matrix.locator("[data-key=a]").click();
  const mark=matrix.locator("[data-indicator]");
  await page.waitForFunction(()=> {
    const n=root.querySelector("[data-indicator]");
    return n && n.offsetLeft>0 && n.offsetLeft<76 && n.offsetWidth<148 && n.style.transform!=="scale(1)";
  });
  await matrix.locator("[data-key=b]").click();
  assert.equal(await mark.count(),1);
  await matrix.locator("[data-key=a]").click();
  await mark.waitFor({state:"detached"});
  assert.equal(await matrix.locator("[data-key=a]").evaluate(b=>getComputedStyle(b).backgroundColor),"rgb(18, 52, 86)");
  await page.waitForFunction(()=>document.getElementById("stage").style.getPropertyValue("--matrix-key").trim()==="a");
  assert.equal(await matrix.locator("[data-key=a]").getAttribute("aria-pressed"),"true");
  assert.equal(await matrix.locator("[data-key=a] [data-run=text]").evaluate(e=>getComputedStyle(e).color),"rgb(255, 238, 0)");
  assert.equal(await matrix.locator("[data-key=c] [data-run=text]").evaluate(e=>getComputedStyle(e).color),"rgb(204, 204, 204)");
  assert.equal(await matrix.locator("[data-key=b]").getAttribute("aria-pressed"),"false");
  await page.selectOption("#visMode","off");
  await matrix.waitFor({state:"hidden"});
  await page.selectOption("#visMode","auto");
  await matrix.waitFor();
  assert.equal(await matrix.locator('[aria-pressed="true"]').count(),0);
  assert.equal(await mark.count(),0);
  await page.reload();
  await page.waitForSelector("#widgetType option",{state:"attached"});
}
async function testResumePreview() {
  const setRules=async automations=>assert.ok((await page.request.put(url+"/api/automation",{data:{automations}})).ok());
  await setRules([{id:"startup",scope:"session",entity:"panel.theme_current",trigger_on_initial_state:true,
    on_value:[{action:"set-css-variable",variable:"--section",value:"home"},
      {action:"set-css-variable",variable:"--startup",value:"ready"}]}]);
  await page.waitForSelector("#widgetType option",{state:"attached"});
  await page.evaluate(()=>{
    const box=(id,yaml,children=[])=>({type:"blank",uid:id,id,yaml,children});
    doc.children=[
      box("home","action_role: page"),
      box("settings","action_role: page\nwidth: 380\nheight: 200\noverflow_y: auto\nenterDelay: 160\nenterEffect: fade\nenterDuration: 80",[
        box("network",`width: 300
height: 600
show_container: '[[[ return cssVar("--section", "home") === "network"; ]]]'
tap_action:
  - action: set-css-variable
    variable: --section
    value: about
  - action: navigate
    navigation_path: home`)
      ])
    ];
    choose(doc.children[1].children[0]);
  });
  const enter=async()=>{
    await page.click("#preview");
    await page.waitForSelector("#previewTheme:enabled");
  };
  const exit=async()=>{
    await page.click("#preview");
    await page.waitForSelector("#settings[data-guide]");
  };
  const css=async (name,value)=>page.waitForFunction(([k,v])=>document.getElementById("stage").style.getPropertyValue(k).trim()===v,[name,value]);
  await page.waitForSelector("#network");
  const scroll=()=>page.locator("#settings").evaluate(d=>d.scrollTop);
  await page.locator("#settings").evaluate(d=>d.scrollTop=75);
  await enter();
  await css("--startup","ready");
  await css("--section","network");
  await page.waitForFunction(()=>root.getElementById("settings").scrollTop===75 && !preview.active.size);
  assert.equal(await scroll(),75);
  assert.ok(await page.isHidden("#home"));
  await page.click("#network",{position:{x:15,y:100}});
  await css("--section","about");
  await page.waitForSelector("#home");
  await exit();
  assert.equal(await scroll(),75);
  assert.equal(await page.evaluate(()=>selected),"network");
  await enter();
  await page.waitForSelector("#home");
  await css("--section","about");
  await page.click("#previewReset");
  await page.waitForSelector("#previewTheme:enabled");
  await css("--section","home");
  assert.ok(await page.isVisible("#home"));
  await exit();
  await page.click('#tree [data-id="settings"] .tree-item');
  await enter();
  await page.waitForSelector("#settings");
  assert.ok(await page.isHidden("#home"));
  await setRules([]);
  await page.reload();
  await page.waitForSelector("#widgetType option",{state:"attached"});
  console.log("Preview resume OK");
}
async function testDragRace() {
  await page.selectOption("#widgetType","blank");
  await page.click("#addRoot");
  await page.waitForSelector("#box_1");
  await page.click("#add");
  const box = page.locator("#box_1 > #box_2");
  await box.waitFor();
  const previewURL = "**/api/styles/preview";
  for (const sizing of [false,true]) {
    // Release the previous edit's response after the next pointermove.
    let release, ready;
    const gate = new Promise(resolve=>release=resolve);
    const waiting = new Promise(resolve=>ready=resolve);
    await page.route(previewURL, async route=>{
      const response = await route.fetch();
      ready();
      await gate;
      await route.fulfill({response});
    },{times:1});
    await page.evaluate(()=>{ window.pendingFrame=render(seq); });
    await waiting;
    const b = await box.boundingBox();
    const start = await box.evaluate(d=>{
      window.dragTarget=d;
      return [d.offsetLeft,d.offsetTop,d.offsetWidth,d.offsetHeight,scale,back.length];
    });
    const x=b.x+(sizing?b.width-9*start[4]:5), y=b.y+(sizing?b.height-9*start[4]:5);
    await page.mouse.move(x,y);
    await page.mouse.down();
    await page.mouse.move(x+9,y+7);
    release();
    await page.evaluate(()=>window.pendingFrame);
    assert.ok(await page.evaluate(()=>window.dragTarget.isConnected),"previous render detached active drag target");
    await page.mouse.move(x+18,y+14);
    await box.evaluate(d=>syncBoxSizes(d.parentElement));
    const expected=start.slice(0,4);
    expected[sizing?2:0]+=Math.round(18/start[4]);
    expected[sizing?3:1]+=Math.round(14/start[4]);
    const geometry=()=>box.evaluate(d=>[d.offsetLeft,d.offsetTop,d.offsetWidth,d.offsetHeight]);
    assert.deepEqual(await geometry(),expected);
    await page.mouse.up();
    await page.waitForFunction(()=>!window.dragTarget.isConnected);
    assert.deepEqual(await geometry(),expected);
    assert.equal(await page.evaluate(()=>back.length),start[5]+1);
  }
  await page.reload();
  await page.waitForSelector("#widgetType option",{state:"attached"});
  console.log("Canvas drag race OK");
}
async function testTree() {
  const row = (id) => page.locator('#tree .tree-row[data-id="' + id + '"]');
  const item = (id) => row(id).locator(".tree-item");
  const eye = (id) => row(id).locator(".tree-eye");
  const fold = (id) => row(id).locator(".tree-fold");
  const ids = () =>
    page
      .locator("#tree .tree-row")
      .evaluateAll((rows) => rows.map((r) => r.dataset.id));
  const move = async (from, to, y = 17) => {
    await item(from).dragTo(row(to), { targetPosition: { x: 70, y } });
  };
  const create = async (type, id, child = false) => {
    await page.selectOption("#widgetType", type);
    await page.click(child ? "#add" : "#addRoot");
    await page.waitForSelector("#" + id);
  };
  await create("blank", "box_1");
  await create("blank", "box_2", true);
  await create("label", "label_1", true);
  await create("label", "label_2", true);
  await page.waitForSelector("#box_2 > #label_2");
  await page.click("#undo");
  await page.waitForSelector("#label_2",{state:"detached"});
  await create("image", "image_1");
  const paths = await page
    .locator(".tree-item path")
    .evaluateAll((paths) => paths.map((path) => path.getAttribute("d")));
  assert.equal(new Set(paths).size, 3);
  const before = await page.evaluate(() => [JSON.stringify(doc), back.length]);
  await eye("label_1").click();
  await eye("box_1").click();
  assert.equal(await eye("box_2").isDisabled(), true);
  assert.equal(await page.locator("#box_1").isVisible(), false);
  await fold("box_1").click();
  assert.deepEqual(await ids(), ["box_1", "image_1"]);
  const search = page.locator("#treeSearch");
  await search.fill("no_such_widget");
  assert.match(await page.innerText("#treeSearchStatus"), /未找到/);
  await search.press("Escape");
  assert.equal(await search.inputValue(), "");
  await search.fill("LABEL_1");
  assert.deepEqual(await ids(), ["box_1", "image_1"]);
  await search.press("Enter");
  assert.equal(await page.isVisible("#treeSearchPanel"), false);
  assert.equal(await page.locator('#tree .tree-row[data-id="label_1"] .tree-item.active').count(), 1);
  assert.equal(await eye("label_1").isDisabled(), true);
  await fold("box_1").click();
  await eye("box_1").click();
  assert.equal(await page.locator("#box_2").isVisible(), true);
  assert.equal(await page.locator("#label_1").isVisible(), false);
  await fold("box_1").click();
  assert.deepEqual(
    await page.evaluate(() => [JSON.stringify(doc), back.length]),
    before,
  );
  await page.click("#preview");
  await page.waitForSelector("#label_1");
  assert.equal(await page.locator(".tree-eye").count(), 0);
  await page.click("#preview");
  await page.waitForSelector("#label_1[data-tree-hidden]", {
    state: "attached",
  });
  await eye("label_1").click();
  await move("box_1", "box_2");
  assert.deepEqual(
    await page.evaluate(() => [JSON.stringify(doc), back.length]),
    before,
  );
  await move("image_1", "box_1", 2);
  assert.deepEqual(await ids(), ["image_1", "box_1", "box_2", "label_1"]);
  await page.waitForSelector("#image_1:first-of-type");
  const rect = await page.locator("#image_1").boundingBox();
  await fold("box_1").click();
  await move("image_1", "box_1");
  await page.waitForSelector("#box_1 > #image_1");
  const after = await page.locator("#image_1").boundingBox();
  assert.ok(Math.abs(rect.x - after.x) < 1 && Math.abs(rect.y - after.y) < 1);
  assert.deepEqual(await ids(), ["box_1", "box_2", "label_1", "image_1"]);
  await move("image_1", "label_1", 3);
  await page.waitForSelector("#box_2 > #image_1");
  assert.deepEqual(await page.evaluate(()=>[cfg(current().n).x,cfg(current().n).y]),[0,0]);
  assert.deepEqual(await ids(), ["box_1", "box_2", "image_1", "label_1"]);
  await move("image_1", "label_1", 29);
  assert.deepEqual(await ids(), ["box_1", "box_2", "label_1", "image_1"]);
  await page.click("#undo");
  assert.deepEqual(await ids(), ["box_1", "box_2", "image_1", "label_1"]);
  await page.click("#redo");
  await item("image_1").dragTo(page.locator("#tree"), {
    targetPosition: { x: 60, y: 205 },
  });
  await page.waitForSelector("#image_1");
  await page.waitForSelector("#box_1 #image_1", { state: "detached" });
  assert.deepEqual(await page.evaluate(() => doc.children.map((n) => n.id)), [
    "box_1",
    "image_1",
  ]);
  // A clipped right edge is corrected independently of the in-bounds Y.
  await page.click("#yaml");
  await page.fill("#fields textarea","x: 600\ny: 52\nwidth: 80\nheight: 40");
  await page.waitForFunction(()=>root.getElementById("image_1")?.offsetLeft===600);
  await page.click("#props");
  const reparent = page.locator("#fields label").filter({hasText:"父容器"}).locator("select");
  await reparent.selectOption(await row("box_1").getAttribute("data-uid"));
  await page.waitForSelector("#box_1 > #image_1");
  assert.deepEqual(await page.evaluate(()=>[cfg(current().n).x,cfg(current().n).y]),[240,20]);
  await page.click("#undo");
  await page.waitForSelector("#box_1 #image_1", {state:"detached"});
  assert.deepEqual(await page.evaluate(()=>[cfg(current().n).x,cfg(current().n).y]),[600,52]);
  await item("box_2").click();
  await page.selectOption("[name=layoutMode]","flex");
  await page.waitForFunction(()=>getComputedStyle(root.getElementById("box_2")).display==="flex");
  await move("image_1","box_2");
  await page.waitForSelector("#box_2 > #image_1");
  assert.equal(await page.evaluate(()=>{const c=cfg(current().n);return !("x" in c || "y" in c)}),true);
  await page.click("#undo");
  await item("image_1").click();
  await page.selectOption("[name=layer]", "bottom");
  await page.waitForSelector('#image_1[data-layer="bottom"]');
  await move("image_1", "box_1");
  assert.deepEqual(await page.evaluate(() => doc.children.map((n) => n.id)), [
    "box_1",
    "image_1",
  ]);
  await page.reload();
  await page.waitForSelector("#widgetType option", { state: "attached" });
  assert.deepEqual(await ids(), []);
}

async function testMatrixPages(){
  await page.click("#gestures");
  await page.fill("#gesturesYaml",`gestures:
  - id: nav_forward
    gesture: swipe_left
    within: nav_panel
    action: {action: set-css-variable, variable: --nav-page, value: wind}
  - id: nav_back
    gesture: swipe_right
    within: nav_panel
    action: {action: set-css-variable, variable: --nav-page, value: view}`);
  await page.click("#gesturesSave");
  await page.waitForSelector("#gesturesDialog",{state:"hidden"});
  await page.evaluate(()=>{
    const node=(id,type,yaml,children=[])=>({id,uid:id,type,yaml,children});
    const pages=["timer","mode","wind","view"].map(k=>node("tab_"+k,"blank",`x: 10
y: 90
width: 420
height: 220
visibilityMode: exclusive
visibilityGroup: tabs
enterEffect: left
exitEffect: left
enterDuration: 200
exitDuration: 200
mixDuration: 200
enterDistance: 420
exitDistance: 420
show_container: {variable: --nav-page, equals: ${k}}`));
    const nav=node("tabs_bar","buttonmatrix",`x: 10
y: 10
width: 420
height: 60
one_checked: true
checked_button: var(--nav-page)
tap_action: {action: set-css-variable, variable: --nav-page, value: '[[[ return trigger.button.id; ]]]'}
rows: [[{id: view,text: A,checkable: true},{id: wind,text: B,checkable: true},{id: mode,text: C,checkable: true},{id: timer,text: D,checkable: true}]]`);
    doc.children=[node("nav_panel","blank","width: 480\nheight: 360\nx: 0\ny: 0",[...pages,nav])];
    doc.css=":root{--nav-page:view;}";doc.cssTabs=[];doc.popups=[];selected="tabs_bar";raw=false;update();
  });
  await page.fill("[name=page_group]","tabs");
  await page.locator("[name=page_group]").blur();
  assert.equal(await page.evaluate(()=>cfg(current().n).page_group),"tabs");
  await page.click("#preview");
  await page.waitForSelector('#status:text("实时预览")');
  const end = key=>page.waitForFunction(k=>preview.nodes.get("tab_"+k)?.target && !preview.active.size &&
    root.querySelector('#tabs_bar [data-key="'+k+'"]')?.getAttribute("aria-pressed")==="true",key);
  await end("view");
  const swipe = async sign=>{
    const r=await page.locator("#nav_panel").boundingBox();
    const x=r.x+r.width*.5, y=r.y+r.height*.55;
    await page.mouse.move(x+sign*r.width*.3,y);
    await page.mouse.down();
    await page.mouse.move(x-sign*r.width*.3,y,{steps:4});
    await page.mouse.up();
  };
  const directions = async (a,b,sign)=>{
    await end(b);
    assert.deepEqual(await page.evaluate(([a,b])=>{
      const old=preview.nodes.get("tab_"+a),next=preview.nodes.get("tab_"+b);
      return [old.to[0],next.from[0],old.start===next.start];
    },[a,b]),[-sign*420,sign*420,true]);
  };
  await swipe(1);
  await directions("view","wind",1);
  await swipe(-1);
  await directions("wind","view",-1);
  await page.click('#tabs_bar [data-key="timer"]');
  await directions("view","timer",1);
  await page.click('#tabs_bar [data-key="mode"]');
  await directions("timer","mode",-1);
  await page.click("#preview");
  await page.click("#gestures");
  await page.fill("#gesturesYaml","gestures: []");
  await page.click("#gesturesSave");
  await page.waitForSelector("#gesturesDialog",{state:"hidden"});
  console.log("Fixed matrix auto direction, swipes and direct clicks OK");
}
