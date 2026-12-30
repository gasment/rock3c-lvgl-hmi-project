"""Build the static editor from the gateway editor and an explicit offline allowlist."""
import hashlib
import json
import os
import re
import shutil
import subprocess
import tempfile
import zipfile
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
WEB = ROOT / "backend/web"
SRC = HERE / "src"
DIST = HERE / "dist"
ARCHIVE = HERE / "offline-editor-netlify.zip"
WASM = ROOT / ".cache/offline-core/editor.wasm"
SCRIPTS = ("projects.js", "diagnostics.js", "ha-delta.js", "subscriptions.js", "sources.js", "actions.js", "offline.js")
STYLES = ("projects.css", "sources.css", "diagnostics.css", "offline.css")


def once(text, old, new):
    if text.count(old) != 1:
        raise ValueError(f"Editor integration point changed: {old!r}")
    return text.replace(old, new)


def editor_html():
    html = (WEB / "editor.html").read_text(encoding="utf8")
    for key, value in (("EditorName", "离线版"), ("DeviceName", "离线版"), ("DeviceID", "offline")):
        html = html.replace("{{." + key + "}}", value)
    if "{{." in html:
        raise ValueError("Editor page contains unresolved template fields")
    html = once(html, '<a href="/#overview">‹ 概览</a>',
                '<button id="projects" type="button">项目</button>')
    html = once(html, '<small id="rev">',
                '<button id="sources" type="button">数据源</button><small id="rev">')
    html = html.replace("保存并应用", "保存到本地").replace("保存并启用", "保存")
    html = once(html, '<small id="rev">','<button id="offlineHelp" title="离线使用说明">帮助</button><small id="rev">')
    html = once(html, '　·　1280 × 800</span>', '　·　<button id="canvasSize" title="设置画布尺寸">1280 × 800</button></span>')
    html = html.replace("开启后，控件可实际操作本机和 Home Assistant 设备。",
                        "仅在 HA 实时模式下允许控件操作 Home Assistant 设备。")
    html = html.replace("字体和图片原文件需在设备上另行准备", "请在项目中导入对应的资源文件")
    html = html.replace("路径相对 /home/rock3c-lvgl-hmi-assets/，控件仅引用 ID。",
                        "路径相对于项目的资源根目录，控件仅引用 ID。")
    html = once(html, "此处仅管理加密数字密码键盘。PIN 独立保存，立即生效。仅在可信连接下设置。删除或重设需要管理员密码。",
                "数字密码只能在板端编辑器设置。离线预览不读取或保存 PIN。")
    start = html.index('<form id="pinForm"')
    end = html.index('</form>', start)
    pin = html[start:end].replace('<form ', '<form hidden inert style="display:none" ')
    pin = re.sub(r'<(input|button)\b', r'<\1 disabled', pin)
    html = html[:start] + pin + html[end:]
    extra = ['<link rel="icon" href="/icon.svg" type="image/svg+xml">',
             '<link rel="manifest" href="/manifest.webmanifest">']
    extra += [f'<link rel="stylesheet" href="/editor/{file}">' for file in STYLES]
    extra += [f'<script defer src="/editor/{file}"></script>' for file in SCRIPTS]
    tag = '<script defer src="/editor/workspace.js"></script>'
    return once(html, tag, "\n    ".join([*extra, tag]))


def adapt(name, js):
    if name == "workspace.js":
        if js.count("fetch(") != 3:
            raise ValueError("Audit new workspace API calls before packaging")
        js = js.replace("fetch(", "Offline.request(")
        js = once(js, 'const assetUrl = (a) => "/api/editor/resources/" + a.hash;',
                  'const assetUrl = (a) => OfflineProjects.url(a.hash);')
        js = once(js, 'function fontName(a) {',
                  'function fontName(a) {\n  if(!a || a.hash?.startsWith("missing-")) return "sans-serif";')
        js = once(js, "start().catch(", "Offline.boot().then(start).catch(")
        sig = "function update(refresh = true, reveal = false, typing = false) {"
        js = once(js, sig, sig + "\n  Offline.dirty();")
        js = js.replace("控件可操作本机和 Home Assistant 设备", "控件可操作 Home Assistant 设备")
        js = js.replace("，可在概览查看面板状态", "，已写入本地项目").replace("自动化已保存并启用","自动化已保存 · 预览时模拟运行")
        js = once(js, "if(!errors.length && savedToken===seq)return;", "if(Offline.warning())errors.unshift(Offline.warning());\n  if(!errors.length && savedToken===seq)return;")
        js = once(js, 'const v = $("view");\n  scale =', 'const v = $("view"), {width,height}=Offline.canvas();\n  $("stage").style.width=width+"px";\n  $("stage").style.height=height+"px";\n  scale =')
        js = once(js, '右为正",1280],["offset_y","垂直偏移 px · 下为正",800', '右为正",Offline.canvas().width],["offset_y","垂直偏移 px · 下为正",Offline.canvas().height')
        for a,b in (('/ 1280','/ width'),('/ 800','/ height'),('1280 * scale','width * scale'),('800 * scale','height * scale'),('scale = Math.max(0.1, scale);','scale = Math.max(0.01, scale);')):
            js = once(js,a,b)
        js = once(js, 'const compiled = resourceTabs.read();','const compiled = resourceTabs.read();\n    OfflineProjects.manifest(compiled.resources,true);')
    elif name=='gestures.js':
        js=once(js,'x<1280&&y>=0&&y<800','x<stage.clientWidth&&y>=0&&y<stage.clientHeight')
        js=once(js,'right:1279-x,top:y,bottom:799-y','right:stage.clientWidth-1-x,top:y,bottom:stage.clientHeight-1-y')
        js=js.replace("手势已保存并启用","手势已保存到本地")
    elif name=='keyboard.js':
        js=once(js,'788 - this.spec.limit','Offline.canvas().height - 12 - this.spec.limit')
    elif name == "movie.js":
        js = once(js, "const request = fetch(url)",
                  "const request = OfflineProjects.movie(url) || fetch(url)")
        js = once(js, 'const url = source + "?w=" + d.clientWidth + "&h=" + d.clientHeight +\n'
                  '      "&fit=" + Math.max(0, fit) + "&pos=" + (101*x+y);',
                  'const url = OfflineProjects.vectorUrl(source, d.clientWidth, d.clientHeight, fit, x, y);')
    elif name == "model-widget.js":
        js = once(js, "if(!asset?.model){", 'if(!asset?.model || asset.hash?.startsWith("missing-")){')
    return js


def stage(dest):
    html = editor_html()
    (dest / "index.html").write_text(html, encoding="utf8")
    editor = dest / "editor"
    editor.mkdir()
    for name in re.findall(r'(?:src|href)="/editor/([\w.\-]+\.(?:css|js))"', html):
        if name in (*SCRIPTS, *STYLES):
            src = SRC / name
        elif name in ("model-viewer.js", "model-widget.js"):
            src = ROOT / "backend/editor/model_3d" / name.removeprefix("model-")
        else:
            src = WEB / name
        (editor / name).write_text(adapt(name, src.read_text(encoding="utf8")), encoding="utf8")
    for name in ("roller-tick.wav", "js-yaml-LICENSE.txt"):
        shutil.copyfile(WEB / name, editor / name)
    for name in ("worker.js", "icon.svg", "manifest.webmanifest", "_headers"):
        shutil.copyfile(SRC / name, dest / name)
    shutil.copyfile(WASM, dest / "editor.wasm")
    go = ROOT / ".tools/usr/lib/go-1.26/bin/go"
    goroot = subprocess.check_output([str(go) if go.is_file() else "go", "env", "GOROOT"], text=True).strip()
    shutil.copyfile(Path(goroot) / "lib/wasm/wasm_exec.js", dest / "wasm_exec.js")
    env = {**os.environ, "GOOS":"js", "GOARCH":"wasm", "CGO_ENABLED":"0"}
    env.setdefault("GOCACHE", str(ROOT / ".cache/go-build"))
    env.setdefault("GOMODCACHE", str(ROOT / ".cache/go-mod"))
    deps = subprocess.check_output([str(Path(goroot)/"bin/go"), "list", "-deps", "-f",
        "{{if .Module}}{{.Module.Dir}}{{end}}", "./.cache/offline-core"], cwd=ROOT, env=env, text=True)
    license_file = Path(goroot)/"LICENSE"
    if not license_file.is_file():
        license_file = Path(goroot).parents[1]/"share/doc/golang-1.26-go/copyright"
    notices = ["Go\n"+license_file.read_text()]
    for module in sorted(set(deps.splitlines())):
        if not module or Path(module)==ROOT:
            continue
        for f in sorted(Path(module).glob("LICENSE*")):
            if f.is_file():
                notices.append(Path(module).name+"\n"+f.read_text())
    (dest / "licenses.txt").write_text("\n\n".join(notices), encoding="utf8")
    sw = (SRC / "sw.js").read_text(encoding="utf8")
    version = hashlib.sha256(sw.encode())
    files = []
    for path in sorted(dest.rglob("*")):
        if path.is_file():
            absolute = "/" + path.relative_to(dest).as_posix()
            version.update(absolute.encode() + b"\x00" + hashlib.sha256(path.read_bytes()).digest())
            if path.name != "_headers":
                files.append(absolute)
    key = version.hexdigest()[:16]
    if "__VERSION__" not in sw or "__FILES__" not in sw:
        raise ValueError("Service worker manifest placeholders missing")
    sw = sw.replace("__VERSION__", key).replace("__FILES__", json.dumps(files))
    (dest / "sw.js").write_text(sw, encoding="utf8")
    print(f"Static site {key}, {len(files)} offline entries")


def build():
    # Start with an empty staging tree. No project snapshots, local tests, or
    # unrelated files left in an old dist/ are included in the Netlify upload.
    with tempfile.TemporaryDirectory(dir=HERE, prefix=".site-") as tmp:
        root = Path(tmp) / "public"
        root.mkdir()
        stage(root)
        archive = Path(tmp) / ARCHIVE.name
        with zipfile.ZipFile(archive, "w", zipfile.ZIP_DEFLATED) as z:
            for path in sorted(root.rglob("*")):
                if path.is_file():
                    z.write(path, path.relative_to(root).as_posix())
        if DIST.exists():
            DIST.rename(Path(tmp) / "old")
        root.rename(DIST)
        archive.replace(ARCHIVE)
    print(f"{ARCHIVE.name} ({ARCHIVE.stat().st_size:,} bytes)")


if __name__ == "__main__":
    build()

